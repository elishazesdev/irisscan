package venue

import (
	"context"
	"fmt"
	"log/slog"
	"math/big"
	"sync"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
	"github.com/elishazesdev/irisscan/internal/provider/multicall"

	"github.com/ethereum/go-ethereum/common"
)

const (
	// DefaultBatchSize is how many pods one aggregate3 chunk covers.
	DefaultBatchSize = 20
	// DefaultCacheTTL is how long a venue-state entry counts as fresh: inside
	// it the reader answers from memory without touching the node.
	DefaultCacheTTL = 30 * time.Second
	// DefaultRefreshInterval throttles refreshes of one key: between two
	// attempts the reader keeps serving the cached (but bounded) value.
	DefaultRefreshInterval = time.Minute
	// DefaultStaleAfter is the hard age limit — an entry older than this is
	// never served; the read must succeed or the caller gets an error.
	DefaultStaleAfter = 5 * time.Minute
	// DefaultRetryAttempts / DefaultRetryBackoff bound the retry of one
	// aggregate3: a transient RPC failure must not fail the whole read.
	DefaultRetryAttempts = 3
	DefaultRetryBackoff  = 200 * time.Millisecond
)

// Config holds the reader tunables. Every zero value
// selects its documented default in NewReader.
type Config struct {
	// BatchSize is how many pods one aggregate3 chunk covers; 0 -> 20.
	BatchSize int
	// CacheTTL is the fresh window of a venue-state entry; 0 -> 30s.
	CacheTTL time.Duration
	// RefreshInterval is the minimum spacing between two refreshes of one
	// key; 0 -> 1m.
	RefreshInterval time.Duration
	// StaleAfter is the hard age limit of a servable entry; 0 -> 5m.
	StaleAfter time.Duration
	// RetryAttempts is how often one aggregate3 is retried; 0 -> 3.
	RetryAttempts int
	// RetryBackoff is the base retry delay, doubled per attempt; 0 -> 200ms.
	RetryBackoff time.Duration
}

func (c Config) applyDefaults() Config {
	if c.BatchSize <= 0 {
		c.BatchSize = DefaultBatchSize
	}
	if c.CacheTTL <= 0 {
		c.CacheTTL = DefaultCacheTTL
	}
	if c.RefreshInterval <= 0 {
		c.RefreshInterval = DefaultRefreshInterval
	}
	if c.StaleAfter <= 0 {
		c.StaleAfter = DefaultStaleAfter
	}
	if c.RetryAttempts <= 0 {
		c.RetryAttempts = DefaultRetryAttempts
	}
	if c.RetryBackoff <= 0 {
		c.RetryBackoff = DefaultRetryBackoff
	}
	return c
}

type ItemError struct {
	Pod     string
	VenueID uint8
	Call    string
	Err     error
}

func (e *ItemError) Error() string {
	return fmt.Sprintf("venue read for pod %s (venue %d, %s): %v", e.Pod, e.VenueID, e.Call, e.Err)
}

func (e *ItemError) Unwrap() error { return e.Err }

// Reader reads lending-venue state (indices, price, LLTV and the bond
// threshold) through Multicall3.
type Reader struct {
	reg      *Registry
	mc       *multicall.Client
	irisAddr common.Address
	blmAddr  common.Address
	cfg      Config
	logger   *slog.Logger

	states *stateCache
	blm    *BlmCache

	// now is injectable so the freshness policy can be tested without sleeping.
	now func() time.Time

	mu   sync.RWMutex
	head int64 // pinned block; 0 = read at "latest"
}

// NewReader wires a Reader onto a registry and a Multicall3 client. A nil
// logger falls back to slog.Default(); a nil registry or client is an error —
// the reader has no useful degenerate mode.
func NewReader(
	reg *Registry,
	mc *multicall.Client,
	irisAddr, blmAddr common.Address,
	cfg Config,
	logger *slog.Logger,
) (*Reader, error) {
	if reg == nil {
		return nil, fmt.Errorf("venue: registry is required")
	}
	if mc == nil {
		return nil, fmt.Errorf("venue: multicall client is required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Reader{
		reg:      reg,
		mc:       mc,
		irisAddr: irisAddr,
		blmAddr:  blmAddr,
		cfg:      cfg.applyDefaults(),
		logger:   logger,
		states:   newStateCache(),
		blm:      NewBlmCache(),
		now:      time.Now,
	}, nil
}

func (r *Reader) Config() Config { return r.cfg }

// SetHead pins the block every subsequent read is executed at; 0 unpins ("latest"). The owner calls it once per cycle. Entries cached for another.
func (r *Reader) SetHead(block int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.head == block {
		return
	}
	r.head = block
	r.states.retainHead(block)
}

// putState caches a read, but only while its block still is the pinned head:
// an entry keyed by a head that has since moved is dead on arrival, and
// writing it would re-introduce exactly the unbounded growth SetHead prunes.
func (r *Reader) putState(key stateKey, state VenueState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if key.Block != r.head {
		return
	}
	r.states.put(key, state, r.now())
}

// Head returns the pinned block (0 = "latest").
func (r *Reader) Head() int64 {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.head
}

// Indices implements iris.IndicesProvider: it returns the fresh
// collateral/debt indices of one pod at the pinned block. It reads the cache
// first and only falls back to a single aggregate3 (three sub-calls, never
// three eth_calls) on a miss; the chunked path that fills the cache is
// Refresh.
func (r *Reader) Indices(
	ctx context.Context,
	pod string,
	loan iris.Loan,
	pos iris.Position,
	ts time.Time,
) (*big.Int, *big.Int, error) {
	state, err := r.venueState(ctx, PodStateFromIris(pod, loan, pos))
	if err != nil {
		return nil, nil, err
	}
	return state.CollateralIndex, state.DebtIndex, nil
}

// Refresh reads the venue state of every pod at one pinned block: one
// aggregate3 per chunk of Config.BatchSize pods, identical sub-calls
// deduplicated across the chunk, every sub-call executed at block. It also
// pins the reader to block, so the state it just read is what Indices serves
// afterwards. Failures come back as per-pod ItemErrors; the other pods of the
// chunk still refresh.
func (r *Reader) Refresh(ctx context.Context, block int64, pods []PodState) []*ItemError {
	r.SetHead(block)
	var errs []*ItemError
	for start := 0; start < len(pods); start += r.cfg.BatchSize {
		end := start + r.cfg.BatchSize
		if end > len(pods) {
			end = len(pods)
		}
		errs = append(errs, r.refreshChunk(ctx, block, pods[start:end])...)
	}
	return errs
}

// refreshChunk is one aggregate3 worth of pods: pack, dedup, one call, decode
// back per pod.
func (r *Reader) refreshChunk(ctx context.Context, block int64, pods []PodState) []*ItemError {
	var errs []*ItemError

	type placed struct {
		state PodState
		ven   Venue
		base  int
	}
	batch := NewBatch()
	kept := make([]placed, 0, len(pods))
	for _, s := range pods {
		v, ok := r.reg.ByID(s.VenueID)
		if !ok {
			errs = append(errs, &ItemError{Pod: s.Pod, VenueID: s.VenueID, Call: "registry",
				Err: fmt.Errorf("venue id %d is not in the config", s.VenueID)})
			continue
		}
		calls, err := r.reg.VenueCalls(v, s)
		if err != nil {
			errs = append(errs, &ItemError{Pod: s.Pod, VenueID: s.VenueID, Call: "pack", Err: err})
			continue
		}
		base := batch.Len()
		for _, c := range calls {
			batch.Add(c)
		}
		kept = append(kept, placed{state: s, ven: v, base: base})
	}
	if len(kept) == 0 {
		return errs
	}

	results, err := r.aggregate(ctx, batch.Calls(), blockPtr(block))
	if err != nil {
		for _, k := range kept {
			errs = append(errs, &ItemError{Pod: k.state.Pod, VenueID: k.state.VenueID,
				Call: "aggregate3", Err: err})
		}
		return errs
	}
	expanded := batch.Expand(results)

	for _, k := range kept {
		collateralIndex, debtIndex, derr := r.reg.DecodeIndices(k.ven, expanded[k.base])
		if derr != nil {
			errs = append(errs, &ItemError{Pod: k.state.Pod, VenueID: k.state.VenueID,
				Call: "adapter.indices", Err: derr})
			continue
		}
		st := VenueState{
			VenueID:         k.ven.ID,
			Block:           block,
			CollateralIndex: collateralIndex,
			DebtIndex:       debtIndex,
		}
		// price/lltv are informational: a revert degrades the field, not the read.
		if price, perr := multicall.DecodeResult[*big.Int](k.ven.ABI, "price", expanded[k.base+1]); perr == nil {
			st.Price = price
		}
		if lltv, lerr := multicall.DecodeResult[*big.Int](k.ven.ABI, "lltv", expanded[k.base+2]); lerr == nil {
			st.LLTV = lltv
		}
		r.putState(r.key(k.ven, k.state, block), st)
	}
	return errs
}

// Bond reads (and caches) the bond threshold of a debt token: one aggregate3
// with the two Blm sub-calls, retried like every other read.
func (r *Reader) Bond(ctx context.Context, debtToken common.Address) (BlmParams, error) {
	if p, ok := r.blm.Get(debtToken); ok {
		return p, nil
	}
	calls, err := r.reg.BlmCalls(r.blmAddr, debtToken)
	if err != nil {
		return BlmParams{}, &ItemError{Call: "pack", Err: err}
	}
	results, err := r.aggregate(ctx, calls, blockPtr(r.Head()))
	if err != nil {
		return BlmParams{}, &ItemError{Call: "aggregate3", Err: err}
	}
	p, err := r.reg.DecodeBlm(results[0], results[1])
	if err != nil {
		return BlmParams{}, &ItemError{Call: "Blm", Err: err}
	}
	r.blm.Put(debtToken, p)
	return p, nil
}

// venueState is the cache-first read behind Indices: fresh inside CacheTTL,
// bounded-stale (and throttled by RefreshInterval) up to StaleAfter, and a
// hard fetch beyond it.
func (r *Reader) venueState(ctx context.Context, s PodState) (VenueState, error) {
	v, ok := r.reg.ByID(s.VenueID)
	if !ok {
		return VenueState{}, &ItemError{Pod: s.Pod, VenueID: s.VenueID, Call: "registry",
			Err: fmt.Errorf("venue id %d is not in the config", s.VenueID)}
	}
	key := r.key(v, s, r.Head())
	now := r.now()

	if e, cached := r.states.get(key); cached {
		age := now.Sub(e.fetchedAt)
		switch {
		case age <= r.cfg.CacheTTL:
			return e.state, nil // fresh
		case age <= r.cfg.StaleAfter && now.Sub(e.attemptAt) < r.cfg.RefreshInterval:
			return e.state, nil // refresh throttled: serve the bounded-stale value
		}
		state, err := r.fetchState(ctx, v, s, key)
		if err != nil {
			if age <= r.cfg.StaleAfter {
				r.logger.Warn("venue state refresh failed, serving bounded-stale value",
					"pod", s.Pod, "venue_id", v.ID, "age", age, "error", err)
				return e.state, nil
			}
			return VenueState{}, err
		}
		return state, nil
	}
	return r.fetchState(ctx, v, s, key)
}

// fetchState issues the three adapter sub-calls of one pod at the key's block
// and caches what came back. A failed informational sub-call (price/lltv)
// degrades that field only; a failed indices sub-call fails this pod.
func (r *Reader) fetchState(ctx context.Context, v Venue, s PodState, key stateKey) (VenueState, error) {
	r.states.markAttempt(key, r.now())

	calls, err := r.reg.VenueCalls(v, s)
	if err != nil {
		return VenueState{}, &ItemError{Pod: s.Pod, VenueID: v.ID, Call: "pack", Err: err}
	}
	results, err := r.aggregate(ctx, calls, blockPtr(key.Block))
	if err != nil {
		return VenueState{}, &ItemError{Pod: s.Pod, VenueID: v.ID, Call: "aggregate3", Err: err}
	}
	collateralIndex, debtIndex, err := r.reg.DecodeIndices(v, results[0])
	if err != nil {
		return VenueState{}, &ItemError{Pod: s.Pod, VenueID: v.ID, Call: "adapter.indices", Err: err}
	}
	state := VenueState{
		VenueID:         v.ID,
		Block:           key.Block,
		CollateralIndex: collateralIndex,
		DebtIndex:       debtIndex,
	}
	if price, perr := multicall.DecodeResult[*big.Int](v.ABI, "price", results[1]); perr == nil {
		state.Price = price
	}
	if lltv, lerr := multicall.DecodeResult[*big.Int](v.ABI, "lltv", results[2]); lerr == nil {
		state.LLTV = lltv
	}
	r.putState(key, state)
	return state, nil
}

// key builds the cache key of one read: (venueID, adapter, market, block).
func (r *Reader) key(v Venue, s PodState, block int64) stateKey {
	return stateKey{
		VenueID: v.ID,
		Adapter: v.Adapter,
		Market:  marketIdentity(s),
		Block:   block,
	}
}

// aggregate runs one batch with retries: a transient RPC failure is retried
// with a doubling backoff, and only the last error is reported. ctx cancels
// both the call and the wait between attempts.
func (r *Reader) aggregate(ctx context.Context, calls []multicall.Call, block *big.Int) ([]multicall.Result, error) {
	var last error
	for attempt := 0; attempt < r.cfg.RetryAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(r.cfg.RetryBackoff << (attempt - 1)):
			}
		}
		results, err := r.mc.Aggregate3(ctx, calls, block)
		if err == nil {
			return results, nil
		}
		last = err
		if ctx.Err() != nil {
			return nil, err
		}
	}
	return nil, last
}

// blockPtr maps the pinned block onto the aggregate3 argument: 0 means
// "latest" (nil), everything else pins the whole batch to that block.
func blockPtr(block int64) *big.Int {
	if block <= 0 {
		return nil
	}
	return big.NewInt(block)
}

// static check: the reader is the production iris.IndicesProvider.
var _ iris.IndicesProvider = (*Reader)(nil)
