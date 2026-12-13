package ledger

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"sync"
	"time"
)

// All rejection reasons are exported sentinels so callers (and tests of
// business packages) can classify errors with errors.Is. Contextual detail is
// added via fmt.Errorf("%w: ...").
var (
	ErrIdempotencyKeyRequired = errors.New("idempotency key is required")
	ErrDuplicateEvent         = errors.New("duplicate idempotency key")
	ErrEmptyLines             = errors.New("entry must contain at least 2 lines")
	ErrInvalidAmount          = errors.New("line amount must be non-nil and positive")
	ErrEmptyAsset             = errors.New("line asset cannot be empty")
	ErrAccountNotFound        = errors.New("account not found")
	ErrEntryNotFound          = errors.New("entry not found")
	ErrNegativeDisallowed     = errors.New("account balance cannot be negative")
	ErrDisbalance             = errors.New("disbalance for asset")
	ErrAccountingEquation     = errors.New("accounting equation violated")
	ErrAlreadyReversed        = errors.New("entry already reversed")
	ErrReversalOfReversal     = errors.New("a reversing entry cannot be reversed")
	ErrLinesNotInverted       = errors.New("reversal must mirror the reversed entry with inverted direction")
	ErrReasonRequired         = errors.New("reversal reason is required")
	ErrBatchEmpty             = errors.New("batch must contain at least 1 entry")
	ErrSnapshotIDs            = errors.New("snapshot entry ids must be contiguous starting at 1")
)

// accAsset identifies one balance cell: an account holds one balance per asset.
type accAsset struct {
	acc   AccountCode
	asset Asset
}

// Engine is a concurrency-safe multi-commodity double-entry ledger.
//
// It holds no global mutable state outside of its own maps: all inputs are
// deep-copied on the way in and all outputs are deep-copied on the way out.
//
// Ordering contract: the journal is ordered by ID (posting order). Timestamps
// are event times (block timestamps) and are NOT guaranteed to be monotonic —
// a backfill or a correction can carry an earlier Ts than its predecessor.
// Consumers that need time order must sort by Ts themselves; consumers that
// need a stable cursor should use EntriesSince.
type Engine struct {
	mu sync.RWMutex

	chart           Chart
	accounts        map[AccountCode]*account
	journal         []Entry
	seenKeys        map[string]int // idempotencyKey -> Entry.ID
	reversedEntries map[int]int    // reversed Entry.ID -> reversal Entry.ID
}

// New builds an engine from a validated chart. The chart itself is validated
// first (empty codes, duplicate codes, unknown account types) and then copied,
// so later mutation of the caller's slice cannot affect the engine.
func New(chart Chart) (*Engine, error) {
	if err := chart.Validate(); err != nil {
		return nil, err
	}
	e := &Engine{
		chart:           append(Chart(nil), chart...),
		accounts:        make(map[AccountCode]*account, len(chart)),
		journal:         make([]Entry, 0),
		seenKeys:        make(map[string]int),
		reversedEntries: make(map[int]int),
	}
	for _, spec := range e.chart {
		e.accounts[spec.Code] = &account{
			spec:     spec,
			balances: make(map[Asset]*big.Int),
		}
	}
	return e, nil
}

// pending is the staging area of one atomic unit of work (a single Post, a
// PostBatch, a Restore). Validation reads from it, mutation happens only in
// commit: if anything fails, the engine is left byte-for-byte unchanged and
// no idempotency key is consumed.
type pending struct {
	staged   map[accAsset]*big.Int // cumulative new balances (copy-on-write cells)
	entries  []Entry               // deep-copied entries with IDs assigned
	keys     map[string]int        // pending idempotencyKey -> id
	reversed map[int]int           // pending original id -> reversal id
}

func (e *Engine) begin() *pending {
	return &pending{
		staged:   make(map[accAsset]*big.Int),
		entries:  make([]Entry, 0, 1),
		keys:     make(map[string]int),
		reversed: make(map[int]int),
	}
}

// Post atomically books one entry.
//
// Validation order: context, idempotency, line shape, per-asset
// Debit == Credit, staged balances, negative-balance policy. Nothing is
// written until every check has passed, so a rejected entry leaves no trace at
// all (the idempotency key is not consumed either).
//
// entry.Ts is the event time: for on-chain backfills callers should pass the
// block timestamp so that a re-run of history produces a deterministic
// journal; time.Now().UTC() is only the fallback. Timestamps are normalized to
// UTC on save.
//
// Amounts are never converted between assets and zero amounts are rejected
// (ErrInvalidAmount): a business layer that can legitimately compute a 0-wei
// accrual (small dt, two events in the same block) must skip such lines or the
// whole entry before calling Post.
func (e *Engine) Post(ctx context.Context, entry Entry) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	p := e.begin()
	id, err := e.stage(p, entry)
	if err != nil {
		return 0, err
	}
	e.commit(p)
	return id, nil
}

// PostBatch books a group of entries atomically: either all of them are
// applied or none of them is. Entries are validated in order and each one sees
// the staged balances of the previous ones, so a batch can chain dependent
// postings (repay principal + accrue interest + fee in one transaction, or
// reverse a past revaluation + book a new one).
//
// An entry inside a batch may reverse a committed entry — or an entry staged
// earlier in the same batch — by setting ReversesEntryID (see BuildReversal).
// Entries are staged in order, so a reversal can only target an earlier id.
//
// On error the returned slice is nil and the engine is untouched.
func (e *Engine) PostBatch(ctx context.Context, entries []Entry) ([]int, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return nil, ErrBatchEmpty
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	p := e.begin()
	ids := make([]int, 0, len(entries))
	for i, entry := range entries {
		id, err := e.stage(p, entry)
		if err != nil {
			return nil, fmt.Errorf("batch entry %d: %w", i, err)
		}
		ids = append(ids, id)
	}
	e.commit(p)
	return ids, nil
}

// stage validates one entry against the engine plus everything already staged
// and records its effect in p. It never mutates the engine. Callers must hold
// e.mu for writing.
func (e *Engine) stage(p *pending, entry Entry) (int, error) {
	// 1. Metadata and idempotency (engine-wide and within this batch).
	if entry.IdempotencyKey == "" {
		return 0, ErrIdempotencyKeyRequired
	}
	if _, exists := e.seenKeys[entry.IdempotencyKey]; exists {
		return 0, fmt.Errorf("%w: %s", ErrDuplicateEvent, entry.IdempotencyKey)
	}
	if _, exists := p.keys[entry.IdempotencyKey]; exists {
		return 0, fmt.Errorf("%w: %s (used twice in the same batch)", ErrDuplicateEvent, entry.IdempotencyKey)
	}
	if len(entry.Lines) < 2 {
		return 0, ErrEmptyLines
	}

	// 2. A manual reversal must really mirror the entry it claims to reverse,
	// otherwise any account/amount could be laundered through ReversesEntryID.
	if entry.ReversesEntryID != nil {
		target, err := e.reversalTarget(*entry.ReversesEntryID, p)
		if err != nil {
			return 0, err
		}
		if err := mirrorsLines(target.Lines, entry.Lines); err != nil {
			return 0, err
		}
	}

	// 3. Line validation and Debit == Credit per asset.
	debits := make(map[Asset]*big.Int)
	credits := make(map[Asset]*big.Int)

	for i, l := range entry.Lines {
		if l.Account == "" {
			return 0, fmt.Errorf("line %d: %w", i, ErrEmptyAccountCode)
		}
		if l.Asset == "" {
			return 0, fmt.Errorf("line %d: %w", i, ErrEmptyAsset)
		}
		if l.Amount == nil || l.Amount.Sign() <= 0 {
			return 0, fmt.Errorf("line %d: %w", i, ErrInvalidAmount)
		}
		if _, ok := e.accounts[l.Account]; !ok {
			return 0, fmt.Errorf("line %d: %w: %s", i, ErrAccountNotFound, l.Account)
		}
		totals := credits
		if l.IsDebit {
			totals = debits
		}
		if totals[l.Asset] == nil {
			totals[l.Asset] = new(big.Int)
		}
		totals[l.Asset].Add(totals[l.Asset], l.Amount)
	}

	affectedAssets := sortedAssets(debits, credits)
	for _, asset := range affectedAssets {
		d := debits[asset]
		if d == nil {
			d = new(big.Int)
		}
		c := credits[asset]
		if c == nil {
			c = new(big.Int)
		}
		if d.Cmp(c) != 0 {
			return 0, fmt.Errorf("%w %s (%s): debit %s != credit %s",
				ErrDisbalance, asset, entry.Desc, d.String(), c.String())
		}
	}

	// 4. Stage new balances for the affected account/asset cells only
	// (copy-on-write: a cell is copied once per batch, then reused).
	touched := make(map[accAsset]struct{}, len(entry.Lines))
	for _, l := range entry.Lines {
		key := accAsset{l.Account, l.Asset}
		touched[key] = struct{}{}

		cur, ok := p.staged[key]
		if !ok {
			cur = new(big.Int)
			if existing := e.accounts[l.Account].balances[l.Asset]; existing != nil {
				cur.Set(existing)
			}
			p.staged[key] = cur
		}
		if e.accounts[l.Account].spec.Type == TypeAsset {
			if l.IsDebit {
				cur.Add(cur, l.Amount)
			} else {
				cur.Sub(cur, l.Amount)
			}
		} else {
			if l.IsDebit {
				cur.Sub(cur, l.Amount)
			} else {
				cur.Add(cur, l.Amount)
			}
		}
	}

	// 5. Negative-balance policy, only for the cells this entry moved.
	for _, key := range sortedAccAssets(touched) {
		bal := p.staged[key]
		if bal.Sign() < 0 && !e.accounts[key.acc].spec.AllowNegative {
			return 0, fmt.Errorf("%w: account %s asset %s would become %s",
				ErrNegativeDisallowed, key.acc, key.asset, bal.String())
		}
	}

	// NOTE: Assets == Liabilities + Equity is intentionally NOT re-checked here.
	// Every entry balances Debit == Credit per asset, balances start at zero
	// and the sign rule follows the account type, so the equation holds by
	// induction and re-summing all accounts on every Post would make posting
	// O(accounts x assets). Use VerifyAccountingEquation for audits.

	id := len(e.journal) + len(p.entries) + 1
	ts := entry.Ts
	if ts.IsZero() {
		ts = time.Now().UTC()
	} else {
		ts = ts.UTC() // normalize the location, journal must not mix zones
	}

	saved := entry.clone()
	saved.ID = id
	saved.Ts = ts
	if saved.Lines == nil {
		saved.Lines = []Line{}
	}

	p.entries = append(p.entries, saved)
	p.keys[entry.IdempotencyKey] = id
	if entry.ReversesEntryID != nil {
		p.reversed[*entry.ReversesEntryID] = id
	}
	return id, nil
}

// commit applies a fully staged batch. Callers must hold e.mu for writing.
func (e *Engine) commit(p *pending) {
	for key, bal := range p.staged {
		e.accounts[key.acc].balances[key.asset] = bal
	}
	e.journal = append(e.journal, p.entries...)
	for key, id := range p.keys {
		e.seenKeys[key] = id
	}
	for originalID, reversalID := range p.reversed {
		e.reversedEntries[originalID] = reversalID
		// The original entry's state has been undone, so its idempotency key
		// becomes available again: this is what lets a reorg replay the
		// canonical chain (the same event re-included in a new block must be
		// bookable once more). The reversal's own key stays taken.
		if originalID >= 1 && originalID <= len(e.journal) {
			delete(e.seenKeys, e.journal[originalID-1].IdempotencyKey)
		}
	}
}

// reversalTarget reports whether targetID may still be reversed, considering
// entries already committed and entries staged in the current batch (a batch
// may reverse an entry it staged earlier; Restore relies on that).
func (e *Engine) reversalTarget(targetID int, p *pending) (Entry, error) {
	target, ok := e.entryIncludingPending(targetID, p)
	if !ok {
		return Entry{}, fmt.Errorf("%w: %d", ErrEntryNotFound, targetID)
	}
	if reversalID, done := e.reversedEntries[targetID]; done {
		return Entry{}, fmt.Errorf("%w: entry %d already reversed by entry %d",
			ErrAlreadyReversed, targetID, reversalID)
	}
	if p != nil {
		if reversalID, done := p.reversed[targetID]; done {
			return Entry{}, fmt.Errorf("%w: entry %d already reversed by entry %d in this batch",
				ErrAlreadyReversed, targetID, reversalID)
		}
	}
	if target.ReversesEntryID != nil {
		// A reversal of a reversal would re-apply the original effect while
		// ReversalOf keeps pointing at the first reversal, breaking the audit
		// chain. Corrections after a reversal are ordinary new entries.
		return Entry{}, fmt.Errorf("%w: entry %d reverses entry %d",
			ErrReversalOfReversal, targetID, *target.ReversesEntryID)
	}
	return target, nil
}

// mirrorsLines checks that given is an exact permutation of the target lines
// with every direction flipped: same accounts, assets and amounts.
func mirrorsLines(target, given []Line) error {
	if len(target) != len(given) {
		return fmt.Errorf("%w: %d lines for a %d-line entry", ErrLinesNotInverted, len(given), len(target))
	}

	type mirrorKey struct {
		acc     AccountCode
		asset   Asset
		isDebit bool
		amount  string
	}

	remaining := make(map[mirrorKey]int, len(given))
	for _, l := range given {
		if l.Amount == nil {
			return fmt.Errorf("%w: nil amount", ErrLinesNotInverted)
		}
		remaining[mirrorKey{l.Account, l.Asset, l.IsDebit, l.Amount.String()}]++
	}
	for _, l := range target {
		if l.Amount == nil {
			return fmt.Errorf("%w: reversed entry has a nil amount", ErrLinesNotInverted)
		}
		key := mirrorKey{l.Account, l.Asset, !l.IsDebit, l.Amount.String()}
		if remaining[key] == 0 {
			return fmt.Errorf("%w: no mirrored line for %s %s debit=%t amount=%s",
				ErrLinesNotInverted, l.Account, l.Asset, !l.IsDebit, l.Amount.String())
		}
		remaining[key]--
	}
	return nil
}

// ReverseOption customizes a reversing entry produced by BuildReversal/Reverse.
type ReverseOption func(*reverseConfig)

type reverseConfig struct {
	ts    time.Time
	event EventRef
}

// WithTimestamp sets the reversal's timestamp, normally the block timestamp of
// the correcting event, so that Valuation and historical backfills stay
// deterministic. If omitted (or zero) the engine falls back to
// time.Now().UTC(), like Post does.
func WithTimestamp(ts time.Time) ReverseOption {
	return func(c *reverseConfig) { c.ts = ts }
}

// WithEvent sets the event that caused the reversal.
//
// A reversal deliberately does NOT inherit the reversed entry's EventRef: its
// block, tx hash and log index belong to the original event, and copying them
// would make the reversal audit back to the wrong block. If the correction
// comes from on-chain, pass the correcting event here; if it is manual, leave
// the event empty.
func WithEvent(ref EventRef) ReverseOption {
	return func(c *reverseConfig) { c.event = ref }
}

// BuildReversal constructs (without booking) the entry that reverses targetID:
// the same lines with flipped IsDebit, linked through ReversesEntryID, with
// idempotencyKey and reason recorded. It is read-only, so the result may be
// passed to Post or included in a PostBatch — the engine re-validates it at
// posting time against the then-current state.
func (e *Engine) BuildReversal(targetID int, idempotencyKey, reason string, opts ...ReverseOption) (Entry, error) {
	if idempotencyKey == "" {
		return Entry{}, ErrIdempotencyKeyRequired
	}
	if reason == "" {
		return Entry{}, ErrReasonRequired
	}

	var cfg reverseConfig
	for _, opt := range opts {
		opt(&cfg)
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	if _, exists := e.seenKeys[idempotencyKey]; exists {
		return Entry{}, fmt.Errorf("%w: %s", ErrDuplicateEvent, idempotencyKey)
	}
	target, err := e.reversalTarget(targetID, nil)
	if err != nil {
		return Entry{}, err
	}

	lines := make([]Line, len(target.Lines))
	for i, l := range target.Lines {
		lines[i] = l.clone()
		lines[i].IsDebit = !l.IsDebit
	}

	id := targetID
	return Entry{
		Ts:              cfg.ts,
		IdempotencyKey:  idempotencyKey,
		Event:           cfg.event,
		Desc:            fmt.Sprintf("reversal of entry %d: %s", targetID, reason),
		ReversesEntryID: &id,
		Lines:           lines,
	}, nil
}

// Reverse posts a correcting entry instead of mutating history: every line of
// the target entry is booked again with the opposite IsDebit and the new entry
// references the original via ReversesEntryID.
//
// One entry can be reversed only once and a reversing entry can never be
// reversed itself (ErrReversalOfReversal); concurrent double reversals are
// serialized by the engine mutex and the second one fails with
// ErrAlreadyReversed. reason is mandatory: it becomes part of the audit trail.
//
// Pass WithTimestamp/WithEvent to bind the reversal to the correcting event;
// otherwise the timestamp falls back to time.Now().UTC() and the event is left
// empty (it never inherits the original's event).
func (e *Engine) Reverse(ctx context.Context, targetID int, idempotencyKey, reason string, opts ...ReverseOption) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	entry, err := e.BuildReversal(targetID, idempotencyKey, reason, opts...)
	if err != nil {
		return 0, err
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	p := e.begin()
	id, err := e.stage(p, entry)
	if err != nil {
		return 0, err
	}
	e.commit(p)
	return id, nil
}

// Balance returns a copy of the balance of acc in asset (zero if the cell was
// never touched). The returned value never aliases engine state.
func (e *Engine) Balance(acc AccountCode, asset Asset) *big.Int {
	e.mu.RLock()
	defer e.mu.RUnlock()

	a, ok := e.accounts[acc]
	if !ok {
		return new(big.Int)
	}
	bal := a.balances[asset]
	if bal == nil {
		return new(big.Int)
	}
	return new(big.Int).Set(bal)
}

// Balances returns a copy of all non-zero balances of one account.
func (e *Engine) Balances(acc AccountCode) map[Asset]*big.Int {
	e.mu.RLock()
	defer e.mu.RUnlock()

	out := make(map[Asset]*big.Int)
	a, ok := e.accounts[acc]
	if !ok {
		return out
	}
	for asset, bal := range a.balances {
		if bal == nil || bal.Sign() == 0 {
			continue
		}
		out[asset] = new(big.Int).Set(bal)
	}
	return out
}

// TrialBalance is a snapshot of all non-zero balance cells, keyed by account
// and then by asset. Values are copies: mutating them does not affect the
// engine.
type TrialBalance map[AccountCode]map[Asset]*big.Int

// TrialBalance returns a copy of every non-zero balance cell — the cheap way
// for Valuation/NAV to read the whole position without probing (AccountCode,
// Asset) pairs one by one.
func (e *Engine) TrialBalance() TrialBalance {
	e.mu.RLock()
	defer e.mu.RUnlock()

	out := make(TrialBalance, len(e.accounts))
	for code, a := range e.accounts {
		for asset, bal := range a.balances {
			if bal == nil || bal.Sign() == 0 {
				continue
			}
			cells, ok := out[code]
			if !ok {
				cells = make(map[Asset]*big.Int)
				out[code] = cells
			}
			cells[asset] = new(big.Int).Set(bal)
		}
	}
	return out
}

// Journal returns a deep copy of the whole journal in posting (ID) order.
func (e *Engine) Journal() []Entry {
	e.mu.RLock()
	defer e.mu.RUnlock()

	out := make([]Entry, len(e.journal))
	for i, entry := range e.journal {
		out[i] = entry.clone()
	}
	return out
}

// EntriesSince returns a deep copy of every entry with ID > id, in posting
// order. It is the incremental cursor for period processing: remember the last
// processed id and pay only for what appeared since.
func (e *Engine) EntriesSince(id int) []Entry {
	e.mu.RLock()
	defer e.mu.RUnlock()

	start := id
	if start < 0 {
		start = 0
	}
	if start > len(e.journal) {
		start = len(e.journal)
	}

	out := make([]Entry, 0, len(e.journal)-start)
	for i := start; i < len(e.journal); i++ {
		out = append(out, e.journal[i].clone())
	}
	return out
}

// EntriesFrom returns a deep copy of every entry whose Ts is not before ts.
// The result is ordered by ID, not by Ts: timestamps are event times and may
// be non-monotonic, so sort by Ts if the consumer needs chronological order.
func (e *Engine) EntriesFrom(ts time.Time) []Entry {
	e.mu.RLock()
	defer e.mu.RUnlock()

	out := make([]Entry, 0)
	for _, entry := range e.journal {
		if !entry.Ts.Before(ts) {
			out = append(out, entry.clone())
		}
	}
	return out
}

// LastEntryID returns the id of the newest entry (0 for an empty journal) —
// a cheap cursor for incremental consumers.
func (e *Engine) LastEntryID() int {
	e.mu.RLock()
	defer e.mu.RUnlock()

	return len(e.journal)
}

// EntryByID returns a deep copy of one entry.
func (e *Engine) EntryByID(id int) (Entry, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	entry, ok := e.entryLocked(id)
	if !ok {
		return Entry{}, false
	}
	return entry.clone(), true
}

// ReversalOf returns the id of the entry that reversed the given entry.
func (e *Engine) ReversalOf(id int) (int, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	reversalID, ok := e.reversedEntries[id]
	return reversalID, ok
}

// Accounts returns a copy of the chart the engine was built with.
func (e *Engine) Accounts() []AccountSpec {
	e.mu.RLock()
	defer e.mu.RUnlock()

	out := make([]AccountSpec, len(e.chart))
	copy(out, e.chart)
	return out
}

// Totals sums the balances of one asset over assets, liabilities and equity.
func (e *Engine) Totals(asset Asset) (assets, liabilities, equity *big.Int) {
	e.mu.RLock()
	defer e.mu.RUnlock()

	return e.totalsLocked(asset)
}

// VerifyAccountingEquation checks Assets == Liabilities + Equity for every
// asset the engine has ever seen. Post does not run this check (the equation
// holds by induction per asset); call it explicitly for audits, after a
// Restore, or in tests.
func (e *Engine) VerifyAccountingEquation() error {
	e.mu.RLock()
	defer e.mu.RUnlock()

	for _, asset := range e.allAssetsLocked() {
		assets, liab, equity := e.totalsLocked(asset)
		rhs := new(big.Int).Add(liab, equity)
		if assets.Cmp(rhs) != 0 {
			return fmt.Errorf("%w for asset %s: assets (%s) != liabilities (%s) + equity (%s)",
				ErrAccountingEquation, asset, assets.String(), liab.String(), equity.String())
		}
	}
	return nil
}

// Snapshot is a portable copy of the engine state. The journal is the single
// source of truth: balances, idempotency keys and reversal links are derived
// from it on Restore. The engine never touches disk or a database — encoding,
// storing and fetching snapshots is the caller's job.
type Snapshot struct {
	Entries []Entry
}

// Snapshot returns a deep copy of the current journal.
func (e *Engine) Snapshot() Snapshot {
	e.mu.RLock()
	defer e.mu.RUnlock()

	entries := make([]Entry, len(e.journal))
	for i, entry := range e.journal {
		entries[i] = entry.clone()
	}
	return Snapshot{Entries: entries}
}

// Restore replaces the engine state with the given snapshot: journal,
// balances, seenKeys and reversedEntries are all rebuilt from s.Entries by
// replaying them through the same validation as Post. Entries must have
// contiguous ids starting at 1.
//
// Restore is atomic: the snapshot is fully validated first (contiguous ids,
// valid lines, balanced per asset, non-negative policy, well-formed reversal
// links) and the engine is only swapped in afterwards, so a corrupt snapshot
// returns an error and leaves the current state untouched.
func (e *Engine) Restore(s Snapshot) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	scratch, err := New(e.chart)
	if err != nil {
		return err
	}
	p := scratch.begin()
	for i, entry := range s.Entries {
		want := i + 1
		if entry.ID != want {
			return fmt.Errorf("%w: entry %d has id %d, want %d", ErrSnapshotIDs, i, entry.ID, want)
		}
		if _, err := scratch.stage(p, entry); err != nil {
			return fmt.Errorf("snapshot entry %d: %w", entry.ID, err)
		}
	}
	scratch.commit(p)

	// Everything above mutated only the scratch engine.
	e.journal = scratch.journal
	e.accounts = scratch.accounts
	e.seenKeys = scratch.seenKeys
	e.reversedEntries = scratch.reversedEntries
	return nil
}

func (e *Engine) entryLocked(id int) (Entry, bool) {
	return e.entryIncludingPending(id, nil)
}

// entryIncludingPending resolves an id against the committed journal and,
// if given, against the entries staged in the current batch (which will get
// ids len(journal)+1 ... len(journal)+len(pending.entries)).
func (e *Engine) entryIncludingPending(id int, p *pending) (Entry, bool) {
	if id >= 1 && id <= len(e.journal) {
		return e.journal[id-1], true
	}
	if p != nil {
		idx := id - len(e.journal) - 1
		if idx >= 0 && idx < len(p.entries) {
			return p.entries[idx], true
		}
	}
	return Entry{}, false
}

func (e *Engine) totalsLocked(asset Asset) (assets, liabilities, equity *big.Int) {
	assets = new(big.Int)
	liabilities = new(big.Int)
	equity = new(big.Int)

	for _, acc := range e.accounts {
		bal := acc.balances[asset]
		if bal == nil {
			continue
		}
		switch acc.spec.Type {
		case TypeAsset:
			assets.Add(assets, bal)
		case TypeLiability:
			liabilities.Add(liabilities, bal)
		case TypeEquity:
			equity.Add(equity, bal)
		}
	}
	return
}

func (e *Engine) allAssetsLocked() []Asset {
	set := make(map[Asset]struct{})
	for _, acc := range e.accounts {
		for asset := range acc.balances {
			set[asset] = struct{}{}
		}
	}
	return sortedAssetSet(set)
}

// sortedAssets returns the union of the given sets in deterministic order, so
// that error messages and totals do not depend on map iteration order.
func sortedAssets(sets ...map[Asset]*big.Int) []Asset {
	set := make(map[Asset]struct{})
	for _, s := range sets {
		for asset := range s {
			set[asset] = struct{}{}
		}
	}
	return sortedAssetSet(set)
}

func sortedAssetSet(set map[Asset]struct{}) []Asset {
	out := make([]Asset, 0, len(set))
	for asset := range set {
		out = append(out, asset)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// sortedAccAssets returns map keys in deterministic order for stable errors.
func sortedAccAssets(set map[accAsset]struct{}) []accAsset {
	out := make([]accAsset, 0, len(set))
	for key := range set {
		out = append(out, key)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].acc != out[j].acc {
			return out[i].acc < out[j].acc
		}
		return out[i].asset < out[j].asset
	})
	return out
}
