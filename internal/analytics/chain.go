package analytics

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/elishazesdev/irisscan/internal/indexer"
	"github.com/elishazesdev/irisscan/internal/models"
	irisabi "github.com/elishazesdev/irisscan/internal/provider/abi/iris-core-abi"
	"github.com/elishazesdev/irisscan/internal/provider/multicall"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// SameTx reports whether two ordered event rows belong to the same
// transaction. Rows arrive in (block, logIndex) order, so a change of block or
// transaction hash closes the current group.
func SameTx(a, b models.EventRow) bool {
	return a.BlockNumber == b.BlockNumber && string(a.TxHash) == string(b.TxHash)
}

// enrichBatchSize bounds one aggregate3 round trip — the same 20-call budget
// the health worker uses. Two calls (getLoan + bondRequirement) per pod, so one
// round trip covers ten pods.
const enrichBatchSize = 20

const (
	// enrichRetryAttempts / enrichRetryBackoff bound the retry of ONE aggregate3
	// round trip: a transient RPC failure or provider cooldown must not fail the
	// batch (and with it the indexer). The backoff doubles per attempt.
	enrichRetryAttempts = 3
	enrichRetryBackoff  = 200 * time.Millisecond
)

// withRetry runs fn up to enrichRetryAttempts times with an exponential
// backoff, returning the last error. It stops early when ctx is canceled — a
// shutdown must not be delayed by the backoff.
func withRetry(ctx context.Context, fn func() error) error {
	var err error
	for attempt := 0; attempt < enrichRetryAttempts; attempt++ {
		if err = fn(); err == nil {
			return nil
		}
		if ctx.Err() != nil || attempt == enrichRetryAttempts-1 {
			break
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(enrichRetryBackoff << attempt):
		}
	}
	return err
}

// ChainEnricher resolves TakeInfo against the real chain — the "real
// blockchain" half of the analytics layer. It is the only part of the layer
// that talks to a node: the event stream itself arrives through the feed.
//
// Both values are take-time values on purpose:
//
//   - fee comes from Iris.getLoan (immutable after Take);
//   - bondRequirement is recomputed from the very quote the borrower signed
//     (Blm.bondRequirement(quote), Iris.sol:443) — reading the current
//     getPosition() would return 0 for a loan that has since settled, and the
//     replay refuses to book a Take with a zero bond requirement.
//
// Cost: the whole quote is stored in the row (indexer.TakeArgs), so a batch
// costs ONE aggregate3 round trip instead of three RPC calls per pod — a
// per-pod burst starves the shared RPC pool's local budget, which the pool
// turns into a provider cooldown and, with one provider already cooling, into
// a dead indexer.
type ChainEnricher struct {
	eth      ChainBackend
	irisAddr common.Address
	mc       *multicall.Client
	filterer *irisabi.IrisFilterer
	irisABI  abi.ABI
	blmABI   abi.ABI
	takeID   common.Hash

	mu    sync.Mutex
	cache map[string]TakeInfo
}

// maxEnrichCache bounds ChainEnricher.cache. Reaching it evicts everything in
// one step: the entries are cheap to re-derive (one aggregate3 round trip per
// batch) and a FIFO ring would only postpone the same re-warm.
const maxEnrichCache = 4096

// cacheKey identifies one resolved Take: the pod plus the block its quote was
// read at. Two Takes of the same pod at different blocks are different values.
func cacheKey(row models.EventRow) string {
	return fmt.Sprintf("%s@%d", models.NormalizeAddress(row.Pod), row.BlockNumber)
}

type ChainBackend interface {
	bind.ContractCaller
	FilterLogs(ctx context.Context, q ethereum.FilterQuery) ([]types.Log, error)
}

type filtererAdapter struct{ ChainBackend }

func (filtererAdapter) SubscribeFilterLogs(context.Context, ethereum.FilterQuery, chan<- types.Log) (ethereum.Subscription, error) {
	return nil, errors.New("analytics: SubscribeFilterLogs is not supported")
}

// chainLoan is the unpacked Loan of Iris.getLoan (IIris.sol:4-16) — the shape
// multicall.DecodeResult converts into.
type chainLoan struct {
	Borrower        common.Address `json:"borrower"`
	Solver          common.Address `json:"solver"`
	CollateralToken common.Address `json:"collateralToken"`
	DebtToken       common.Address `json:"debtToken"`
	VenueBitmap     *big.Int       `json:"venueBitmap"`
	Maturity        uint32         `json:"maturity"`
	OverduePeriod   uint32         `json:"overduePeriod"`
	FixedRate       uint16         `json:"fixedRate"`
	OverdueRate     uint16         `json:"overdueRate"`
	BondLltv        uint16         `json:"bondLltv"`
	Fee             uint16         `json:"fee"`
}

// NewChainEnricher binds the enricher to the iris-core deployment and the
// Multicall3 helper (zero address → batching is disabled and every batch runs
// as individual calls, which only tests should do).
func NewChainEnricher(eth ChainBackend, irisAddr, multicall3 common.Address) (*ChainEnricher, error) {
	filterer, err := irisabi.NewIrisFilterer(irisAddr, filtererAdapter{eth})
	if err != nil {
		return nil, fmt.Errorf("bind iris filterer: %w", err)
	}
	irisRaw, err := irisabi.ABIFiles.ReadFile("Iris.abi.json")
	if err != nil {
		return nil, fmt.Errorf("read Iris.abi.json: %w", err)
	}
	irisABI, err := abi.JSON(strings.NewReader(string(irisRaw)))
	if err != nil {
		return nil, fmt.Errorf("parse Iris.abi.json: %w", err)
	}
	blmRaw, err := irisabi.ABIFiles.ReadFile("Blm.abi.json")
	if err != nil {
		return nil, fmt.Errorf("read Blm.abi.json: %w", err)
	}
	blmABI, err := abi.JSON(strings.NewReader(string(blmRaw)))
	if err != nil {
		return nil, fmt.Errorf("parse Blm.abi.json: %w", err)
	}
	take, ok := irisABI.Events["Take"]
	if !ok {
		return nil, fmt.Errorf("Iris.abi.json has no Take event")
	}

	var mc *multicall.Client
	if multicall3 != (common.Address{}) {
		if mc, err = multicall.New(eth, multicall3); err != nil {
			return nil, fmt.Errorf("bind multicall3: %w", err)
		}
	}

	return &ChainEnricher{
		eth:      eth,
		irisAddr: irisAddr,
		mc:       mc,
		filterer: filterer,
		irisABI:  irisABI,
		blmABI:   blmABI,
		takeID:   take.ID,
		cache:    make(map[string]TakeInfo),
	}, nil
}

// Prewarm resolves every uncached Take of the batch in as few round trips as
// possible: one aggregate3 per enrichBatchSize calls, no per-pod eth_getLogs.
// The service calls it once per batch, so a bootstrap of N pods costs
// ceil(2N/20) RPC calls instead of 3N.
func (e *ChainEnricher) Prewarm(ctx context.Context, rows []models.EventRow) error {
	type job struct {
		key   string // cache key: (pod, take block)
		pod   string // normalized pod, for messages and the getLoan target
		quote irisabi.Quote
	}

	var jobs []job
	for _, row := range rows {
		if row.Kind != "Take" {
			continue
		}
		key := cacheKey(row)
		if _, cached := e.fromCache(key); cached {
			continue
		}
		quote, err := e.quoteFor(ctx, row)
		if err != nil {
			return err
		}
		jobs = append(jobs, job{key: key, pod: models.NormalizeAddress(row.Pod), quote: quote})
	}
	if len(jobs) == 0 {
		return nil
	}

	// Two view calls per pod; the results are paired back per job afterwards.
	type partial struct {
		pod         string
		fee         *uint16
		requirement *big.Int
	}
	byKey := make(map[string]*partial, len(jobs))
	calls := make([]multicall.Call, 0, 2*len(jobs))
	owner := make([]string, 0, 2*len(jobs))
	isFee := make([]bool, 0, 2*len(jobs))

	for _, j := range jobs {
		byKey[j.key] = &partial{pod: j.pod}

		feeCall, err := multicall.Pack(e.irisABI, e.irisAddr, "getLoan", common.HexToAddress(j.pod))
		if err != nil {
			return fmt.Errorf("pack getLoan(%s): %w", j.pod, err)
		}
		calls, owner, isFee = append(calls, feeCall), append(owner, j.key), append(isFee, true)

		reqCall, err := multicall.Pack(e.blmABI, j.quote.Blm, "bondRequirement", j.quote)
		if err != nil {
			return fmt.Errorf("pack bondRequirement(%s): %w", j.pod, err)
		}
		calls, owner, isFee = append(calls, reqCall), append(owner, j.key), append(isFee, false)
	}

	for start := 0; start < len(calls); start += enrichBatchSize {
		end := start + enrichBatchSize
		if end > len(calls) {
			end = len(calls)
		}
		results, err := e.aggregate(ctx, calls[start:end])
		if err != nil {
			return err
		}
		for i, res := range results {
			key, fee := owner[start+i], isFee[start+i]
			p := byKey[key]
			if fee {
				loan, err := multicall.DecodeResult[chainLoan](e.irisABI, "getLoan", res)
				if err != nil {
					return fmt.Errorf("getLoan(%s): %w", p.pod, err)
				}
				v := loan.Fee
				p.fee = &v
				continue
			}
			requirement, err := multicall.DecodeResult[*big.Int](e.blmABI, "bondRequirement", res)
			if err != nil {
				return fmt.Errorf("bondRequirement(%s): %w", p.pod, err)
			}
			p.requirement = requirement
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	for key, p := range byKey {
		if p.fee == nil || p.requirement == nil {
			return fmt.Errorf("enrich %s: incomplete batch (fee=%v, bondRequirement=%v)",
				p.pod, p.fee != nil, p.requirement != nil)
		}
		if p.requirement.Sign() == 0 {
			return fmt.Errorf("Blm.bondRequirement returned 0 for pod %s", p.pod)
		}
		e.cache[key] = TakeInfo{Fee: *p.fee, BondRequirement: p.requirement}
	}
	if len(e.cache) > maxEnrichCache {
		e.cache = make(map[string]TakeInfo, maxEnrichCache)
	}
	return nil
}

// TakeInfo resolves (and caches) fee + bondRequirement for one Take row. A
// cache miss runs the batch path for that single row, so the code has exactly
// one round-trip strategy.
func (e *ChainEnricher) TakeInfo(ctx context.Context, row models.EventRow) (TakeInfo, error) {
	key := cacheKey(row)
	if info, ok := e.fromCache(key); ok {
		return info, nil
	}
	if err := e.Prewarm(ctx, []models.EventRow{row}); err != nil {
		return TakeInfo{}, err
	}
	info, ok := e.fromCache(key)
	if !ok {
		return TakeInfo{}, fmt.Errorf("enrich %s: not resolved", models.NormalizeAddress(row.Pod))
	}
	return info, nil
}

// fromCache looks a resolved Take up by its (pod, take block) key.
func (e *ChainEnricher) fromCache(key string) (TakeInfo, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	info, ok := e.cache[key]
	return info, ok
}

// aggregate runs one multicall round trip with retries; without a bound
// Multicall3 the calls run one by one (tests / misconfiguration). A transient
// RPC failure is retried with backoff — only a persistent one is reported, and
// the caller (Service.Apply) dead-letters the affected rows instead of stopping
// the indexer.
func (e *ChainEnricher) aggregate(ctx context.Context, calls []multicall.Call) ([]multicall.Result, error) {
	if e.mc == nil {
		var out []multicall.Result
		err := withRetry(ctx, func() error {
			out = make([]multicall.Result, 0, len(calls))
			for _, c := range calls {
				raw, cerr := e.eth.CallContract(ctx, ethereum.CallMsg{To: &c.Target, Data: c.CallData}, nil)
				if cerr != nil {
					return fmt.Errorf("eth_call %s: %w", c.Target.Hex(), cerr)
				}
				out = append(out, multicall.Result{Success: true, Data: raw})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
		return out, nil
	}

	var results []multicall.Result
	if err := withRetry(ctx, func() error {
		r, err := e.mc.Aggregate3(ctx, calls, nil)
		if err != nil {
			return fmt.Errorf("enrich aggregate3: %w", err)
		}
		results = r
		return nil
	}); err != nil {
		return nil, err
	}
	return results, nil
}

// quoteFor rebuilds the signed quote of a Take row. Rows written by the current
// decoder carry the whole quote; rows from before that change have no blm in
// the payload and fall back to re-reading the log — the only path that still
// costs an eth_getLogs per pod.
func (e *ChainEnricher) quoteFor(ctx context.Context, row models.EventRow) (irisabi.Quote, error) {
	var a indexer.TakeArgs
	if err := json.Unmarshal(row.Payload, &a); err != nil {
		return irisabi.Quote{}, fmt.Errorf("take args for %s: %w", row.Pod, err)
	}
	if a.Blm == "" {
		return e.takeQuoteFromChain(ctx, row)
	}
	if row.Collateral == nil || row.Debt == nil || row.Bond == nil || row.VenueID == nil || row.Data == nil {
		return irisabi.Quote{}, fmt.Errorf("take %s without quote amounts", row.Pod)
	}
	data, err := hex.DecodeString(strings.TrimPrefix(*row.Data, "0x"))
	if err != nil {
		return irisabi.Quote{}, fmt.Errorf("take %s quote data: %w", row.Pod, err)
	}

	return irisabi.Quote{
		Borrower:        common.HexToAddress(a.Borrower),
		Solver:          common.HexToAddress(a.Solver),
		Receiver:        common.HexToAddress(a.Receiver),
		Blm:             common.HexToAddress(a.Blm),
		CollateralToken: common.HexToAddress(a.CollateralToken),
		DebtToken:       common.HexToAddress(a.DebtToken),
		Collateral:      decOrZero(*row.Collateral),
		Debt:            decOrZero(*row.Debt),
		FixedRate:       decOrZero(a.FixedRate),
		Duration:        decOrZero(a.Duration),
		OverdueRate:     decOrZero(a.OverdueRate),
		OverduePeriod:   decOrZero(a.OverduePeriod),
		Bond:            decOrZero(*row.Bond),
		BondLltv:        decOrZero(a.BondLltv),
		VenueBitmap:     decOrZero(a.VenueBitmap),
		VenueId:         big.NewInt(int64(*row.VenueID)),
		Deadline:        decOrZero(a.Deadline),
		Nonce:           decOrZero(a.Nonce),
		Data:            data,
	}, nil
}

// takeQuoteFromChain is the legacy path: recover the Take log of this row and
// parse the quote out of it (one eth_getLogs in a single block).
func (e *ChainEnricher) takeQuoteFromChain(ctx context.Context, row models.EventRow) (irisabi.Quote, error) {
	block := new(big.Int).SetInt64(row.BlockNumber)
	logs, err := e.eth.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: block,
		ToBlock:   block,
		Addresses: []common.Address{e.irisAddr},
		Topics: [][]common.Hash{
			{e.takeID},
			nil,
			{common.HexToHash(models.NormalizeAddress(row.Pod))},
		},
	})
	if err != nil {
		return irisabi.Quote{}, fmt.Errorf("eth_getLogs Take @%d: %w", row.BlockNumber, err)
	}
	if len(logs) != 1 {
		return irisabi.Quote{}, fmt.Errorf("want exactly one Take for %s @%d, got %d",
			row.Pod, row.BlockNumber, len(logs))
	}
	parsed, err := e.filterer.ParseTake(logs[0])
	if err != nil {
		return irisabi.Quote{}, fmt.Errorf("parse Take @%d: %w", row.BlockNumber, err)
	}
	return parsed.Quote, nil
}

func decOrZero(s string) *big.Int {
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return new(big.Int)
	}
	return v
}

var _ TakeEnricher = (*ChainEnricher)(nil)
