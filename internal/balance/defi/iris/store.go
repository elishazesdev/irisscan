package iris

import (
	"fmt"
	"math/big"
	"sort"
	"strings"

	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

// normalize lowercases addresses so pods/tokens/accounts compare consistently
// no matter whether the decoder emits checksummed or lowercase values.
func normalize(addr string) string {
	return strings.ToLower(addr)
}

// EventKey identifies one processed log: (blockNumber, logIndex) as required
// for reorg handling.
type EventKey struct {
	BlockNumber uint64
	LogIndex    uint
}

type podState struct {
	loan *Loan
	pos  *Position
}

type claimableCell struct {
	token   string
	account string
}

// claimMutation is an absolute replacement of one claimable cell: pre is the
// value before the event, post the value after it (nil/zero = cell removed).
type claimMutation struct {
	token   string
	account string
	pre     *big.Int
	post    *big.Int
}

// claimMutations merges pending Claimable deltas into absolute per-cell
// mutations (one cell can receive several claims inside one transaction).
func claimMutations(s *Store, claims []claimDelta) []claimMutation {
	if len(claims) == 0 {
		return nil
	}
	index := make(map[claimableCell]int, len(claims))
	out := make([]claimMutation, 0, len(claims))
	for _, c := range claims {
		cell := claimableCell{token: c.token, account: c.account}
		if i, ok := index[cell]; ok {
			out[i].post = new(big.Int).Add(out[i].post, c.amount)
			continue
		}
		index[cell] = len(out)
		out = append(out, claimMutation{
			token: c.token, account: c.account,
			pre:  s.Claimable(c.token, c.account),
			post: new(big.Int).Add(s.Claimable(c.token, c.account), c.amount),
		})
	}
	return out
}

// undoState is everything needed to restore the store to the state before one
// event was applied.
type undoState struct {
	pod        string
	hadPod     bool
	preLoan    *Loan
	prePos     *Position
	claimables map[claimableCell]*big.Int // nil = cell did not exist
}

// Store holds the per-pod detail layer: loans, positions, claimable balances,
// the (block, logIndex) -> ledger entry index for reorgs and per-event undo
// records. It is not safe for concurrent use; the Processor serializes access.
type Store struct {
	pods       map[string]*podState
	claimable  map[string]map[string]*big.Int // token -> account -> amount
	entryIndex map[EventKey][]int             // event -> ledger entry ids
	undos      map[EventKey]undoState
	// reversals accumulates the reversal entry ids booked by the last reorg,
	// keyed by the pod whose entries they undo. It is drained by the consumer
	// (analytics) right after Processor.Reorg, so the audit link
	// "reversal -> original" reaches pod_entries instead of dying in memory.
	reversals map[string][]int
}

// NewStore returns an empty store.
func NewStore() *Store {
	return &Store{
		pods:       make(map[string]*podState),
		claimable:  make(map[string]map[string]*big.Int),
		entryIndex: make(map[EventKey][]int),
		undos:      make(map[EventKey]undoState),
		reversals:  make(map[string][]int),
	}
}

// DrainReversals returns the reversal entry ids booked since the previous
// drain, keyed by pod, and clears the accumulator. Draining keeps the map
// bounded and makes the handover exactly-once.
func (s *Store) DrainReversals() map[string][]int {
	if len(s.reversals) == 0 {
		return nil
	}
	out := s.reversals
	s.reversals = make(map[string][]int)
	return out
}

// PruneEvents drops the undo records and the event index of every block below
// beforeBlock. Both are only needed for events the indexer can still re-read
// or roll back (the reorg window), so keeping the whole history in memory was
// unbounded growth. The caller must keep beforeBlock safely behind the head.
func (s *Store) PruneEvents(beforeBlock uint64) {
	for key := range s.entryIndex {
		if key.BlockNumber < beforeBlock {
			delete(s.entryIndex, key)
		}
	}
	for key := range s.undos {
		if key.BlockNumber < beforeBlock {
			delete(s.undos, key)
		}
	}
}

// Pod returns copies of the loan and position of a pod.
func (s *Store) Pod(pod string) (Loan, *Position, bool) {
	ps, ok := s.pods[normalize(pod)]
	if !ok {
		return Loan{}, nil, false
	}
	return ps.loan.clone(), ps.pos.clone(), true
}

// Claimable returns the tracked claimable of (token, account).
func (s *Store) Claimable(token, account string) *big.Int {
	byAccount := s.claimable[normalize(token)]
	if byAccount == nil {
		return new(big.Int)
	}
	v := byAccount[normalize(account)]
	if v == nil {
		return new(big.Int)
	}
	return new(big.Int).Set(v)
}

// EntryIDs returns the ledger entries produced for one log.
func (s *Store) EntryIDs(key EventKey) []int {
	return append([]int(nil), s.entryIndex[key]...)
}

// entryIDsFrom returns the deduplicated, ascending ids of every ledger entry
// produced by a log in a block >= fromBlock (reorg candidate set).
func (s *Store) entryIDsFrom(fromBlock uint64) []int {
	seen := make(map[int]struct{})
	ids := make([]int, 0)
	for key, entryIDs := range s.entryIndex {
		if key.BlockNumber < fromBlock {
			continue
		}
		for _, id := range entryIDs {
			if _, dup := seen[id]; !dup {
				seen[id] = struct{}{}
				ids = append(ids, id)
			}
		}
	}
	sort.Ints(ids)
	return ids
}

// Has reports whether a log was already processed (replay guard).
func (s *Store) Has(key EventKey) bool {
	_, ok := s.entryIndex[key]
	return ok
}

// Aggregates is Σ over all pods in the store — the convergence counterpart of
// the ledger's aggregate accounts. Collateral-side fields are summed in each
// pod's collateral token, debt-side fields in each pod's debt token.
type Aggregates struct {
	Collateral  map[ledger.Asset]*big.Int
	Surplus     map[ledger.Asset]*big.Int
	FixedLeg    map[ledger.Asset]*big.Int
	FloatingLeg map[ledger.Asset]*big.Int
	Bond        map[ledger.Asset]*big.Int
	Debt        map[ledger.Asset]*big.Int
	// Claimable is Σ claimable[token][*] per token.
	Claimable map[ledger.Asset]*big.Int
}

func newAggregates() Aggregates {
	return Aggregates{
		Collateral:  make(map[ledger.Asset]*big.Int),
		Surplus:     make(map[ledger.Asset]*big.Int),
		FixedLeg:    make(map[ledger.Asset]*big.Int),
		FloatingLeg: make(map[ledger.Asset]*big.Int),
		Bond:        make(map[ledger.Asset]*big.Int),
		Debt:        make(map[ledger.Asset]*big.Int),
		Claimable:   make(map[ledger.Asset]*big.Int),
	}
}

func addTo(m map[ledger.Asset]*big.Int, key ledger.Asset, v *big.Int) {
	if m[key] == nil {
		m[key] = new(big.Int)
	}
	m[key].Add(m[key], v)
}

// Aggregates sums every monetary field over all pods in the store.
func (s *Store) Aggregates() Aggregates {
	agg := newAggregates()
	pods := s.sortedPods()
	for _, pod := range pods {
		ps := s.pods[pod]
		collateral := normalize(ps.loan.CollateralToken)
		debt := normalize(ps.loan.DebtToken)
		addTo(agg.Collateral, ledger.Asset(collateral), ps.pos.Collateral)
		addTo(agg.Surplus, ledger.Asset(collateral), ps.pos.Surplus)
		addTo(agg.FixedLeg, ledger.Asset(debt), ps.pos.FixedLeg)
		addTo(agg.FloatingLeg, ledger.Asset(debt), ps.pos.FloatingLeg)
		addTo(agg.Bond, ledger.Asset(debt), ps.pos.Bond)
		addTo(agg.Debt, ledger.Asset(debt), ps.pos.Debt)
	}
	for token, byAccount := range s.claimable {
		for _, amount := range byAccount {
			addTo(agg.Claimable, ledger.Asset(normalize(token)), amount)
		}
	}
	return agg
}

func (s *Store) sortedPods() []string {
	pods := make([]string, 0, len(s.pods))
	for pod := range s.pods {
		pods = append(pods, pod)
	}
	sort.Strings(pods)
	return pods
}

// Pods returns the addresses of every pod the store holds, ascending. It is
// the exported view of the same set BalancesAt iterates, so a caller can
// prewarm its inputs for exactly the reads that are about to happen.
func (s *Store) Pods() []string { return s.sortedPods() }

// apply mutations of one event to the store. All values are already deep
// copies owned by the store.
func (s *Store) applySetPod(pod string, loan *Loan, pos *Position) {
	s.pods[normalize(pod)] = &podState{loan: loan, pos: pos}
}

func (s *Store) applyDeletePod(pod string) {
	delete(s.pods, normalize(pod))
}

func (s *Store) applyClaimable(token, account string, amount *big.Int) {
	t, a := normalize(token), normalize(account)
	if s.claimable[t] == nil {
		s.claimable[t] = make(map[string]*big.Int)
	}
	if amount == nil || amount.Sign() == 0 {
		delete(s.claimable[t], a)
		return
	}
	s.claimable[t][a] = new(big.Int).Set(amount)
}

func (s *Store) recordUndo(key EventKey, u undoState) {
	s.undos[key] = u
}

// applyMutation writes the planned state of one event into the store.
func (s *Store) applyMutation(pl planned) {
	if pl.touched {
		loan, pos := pl.setLoan, pl.setPos
		if existing, ok := s.pods[pl.pod]; ok {
			if loan == nil {
				loan = existing.loan
			}
			if pos == nil {
				pos = existing.pos
			}
		}
		s.applySetPod(pl.pod, loan, pos)
	}
	for _, c := range pl.claims {
		s.applyClaimable(c.token, c.account, c.post)
	}
}

// applyUndo restores the state captured before one event.
func (s *Store) applyUndo(u undoState) {
	if u.pod != "" {
		if u.hadPod {
			if u.prePos != nil {
				s.applySetPod(u.pod, u.preLoan, u.prePos)
			}
		} else {
			s.applyDeletePod(u.pod)
		}
	}
	for cell, pre := range u.claimables {
		s.applyClaimable(cell.token, cell.account, pre)
	}
}

func (s *Store) applyEntryIDs(key EventKey, ids []int) {
	s.entryIndex[key] = append([]int(nil), ids...)
}

// rollback restores every event with BlockNumber >= block in reverse order
// and reports which pod every undone ledger entry belonged to (entry id ->
// pod), so the caller can index the reversals it just booked under the same
// pods. Pod-less Claim/Claimable entries map to "".
func (s *Store) rollback(block uint64) map[int]string {
	keys := make([]EventKey, 0, len(s.entryIndex))
	for key := range s.entryIndex {
		if key.BlockNumber >= block {
			keys = append(keys, key)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].BlockNumber != keys[j].BlockNumber {
			return keys[i].BlockNumber > keys[j].BlockNumber
		}
		return keys[i].LogIndex > keys[j].LogIndex
	})

	seen := make(map[int]struct{})
	owner := make(map[int]string)
	for _, key := range keys {
		pod := s.undos[key].pod
		for _, id := range s.entryIndex[key] {
			if _, dup := seen[id]; !dup {
				seen[id] = struct{}{}
				owner[id] = pod
			}
		}
		u := s.undos[key]
		switch {
		case !u.hadPod:
			s.applyDeletePod(u.pod)
		case u.prePos != nil:
			s.applySetPod(u.pod, u.preLoan, u.prePos)
		}
		for cell, pre := range u.claimables {
			s.applyClaimable(cell.token, cell.account, pre)
		}
		delete(s.entryIndex, key)
		delete(s.undos, key)
	}
	return owner
}

func (s *Store) String() string {
	return fmt.Sprintf("Store{pods:%d, entries:%d}", len(s.pods), len(s.entryIndex))
}
