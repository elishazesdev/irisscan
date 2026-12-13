package indexer

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// ErrNoTimestamp - source don't known block timestamp.
var ErrNoTimestamp = errors.New("no block timestamp")

// TimestampSource returns block unix-time. Cach - on source side:
// backfill call unique blocks chunk.
type TimestampSource interface {
	BlockTime(ctx context.Context, blockNumber *big.Int) (uint64, error)
}

type HeaderBackend interface {
	// HeaderByNumber fetches a block header by number; used for block hashes
	// and timestamps.
	HeaderByNumber(ctx context.Context, blockNumber *big.Int) (*types.Header, error)
}

// maxTimestampCache bounds HeaderTimestamps.cache. The cache is keyed by
// block, and a long-running indexer meets a new block on every event, so an
// unbounded map would grow for the whole life of the process. Reaching the
// ceiling clears it in one step: a timestamp is cheap to re-read (one
// eth_getBlockByNumber) and a chunk only ever asks for blocks it has not
// decoded yet.
const maxTimestampCache = 4096

// HeaderTimestamps serves block unix-times from headers, caching every
// fetched header time up to maxTimestampCache entries.
type HeaderTimestamps struct {
	backend HeaderBackend

	mu    sync.Mutex
	cache map[uint64]uint64
}

// NewHeaderTimestamps wraps a HeaderBackend with a per-block time cache.
func NewHeaderTimestamps(b HeaderBackend) *HeaderTimestamps {
	return &HeaderTimestamps{
		backend: b,
		cache:   make(map[uint64]uint64),
	}
}

// BlockTime returns the block's unix-time, fetching and caching the header
// on a cache miss.
func (h *HeaderTimestamps) BlockTime(ctx context.Context, blockNumber *big.Int) (uint64, error) {
	h.mu.Lock()
	if ts, ok := h.cache[blockNumber.Uint64()]; ok {
		h.mu.Unlock()
		return ts, nil
	}
	h.mu.Unlock()

	hdr, err := h.backend.HeaderByNumber(ctx, blockNumber)
	if err != nil {
		return 0, fmt.Errorf("header: %d: %w", blockNumber.Uint64(), err)
	}
	if hdr == nil {
		return 0, fmt.Errorf("header %d: nil response", blockNumber.Uint64())
	}
	ts := uint64(hdr.Time)

	h.mu.Lock()
	if len(h.cache) >= maxTimestampCache {
		h.cache = make(map[uint64]uint64, maxTimestampCache)
	}
	h.cache[blockNumber.Uint64()] = ts
	h.mu.Unlock()
	return ts, nil
}

// MemTimestamps serves block unix-times from an in-memory map.
type MemTimestamps struct {
	mu sync.Mutex
	m  map[uint64]int64
}

// NewMemTimestamps copies m into a timestamp source, so later mutations of m
// do not affect it.
func NewMemTimestamps(m map[uint64]int64) *MemTimestamps {
	cp := make(map[uint64]int64, len(m))
	for k, v := range m {
		cp[k] = v
	}

	return &MemTimestamps{m: cp}
}

// Set records the unix-time of a block.
func (t *MemTimestamps) Set(n uint64, ts int64) {
	t.mu.Lock()
	t.m[n] = ts
	t.mu.Unlock()
}

// BlockTime returns the recorded unix-time, or ErrNoTimestamp when the block
// is unknown.
func (t *MemTimestamps) BlockTime(ctx context.Context, blockNumber *big.Int) (uint64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	ts, ok := t.m[blockNumber.Uint64()]
	if !ok {
		return 0, fmt.Errorf("%w: block %d", ErrNoTimestamp, blockNumber.Uint64())
	}
	return uint64(ts), nil
}

// Roles addresses (field 'position_events.emmiter').
const (
	RoleIris    = "iris"
	RolePod     = "pod"
	RoleBLM     = "blm"
	RoleAdapter = "adapter"
	RoleUnknown = "unknown"
)

// UnknownPolicy - what can we do with abi within topic0.
type UnknownPolicy int

const (
	// UnknownError makes an unknown topic0 a fatal decode error.
	UnknownError UnknownPolicy = iota
	// UnknownSkip drops unknown topics with a warning.
	UnknownSkip
)

// DecoderConfig holds the decoder tunables: ABI sources, emitter roles,
// unknown-topic policy and the podless allowlist.
type DecoderConfig struct {
	ChainId  int32
	ABIJson  []byte
	ExtraABI [][]byte
	Roles    map[string]string

	AssumeEmitterPod bool

	// PodlessEvents lists event names that may legally go WITHOUT a pod
	// (fallback to the heuristic). By default any ABI event without a pod field
	// enters the allowlist automatically (see AddABI): config events
	// (SetOwner, SetFee, ...) and Claim* are not tied to a pod.
	PodlessEvents []string

	Unknown UnknownPolicy
	Logger  *slog.Logger
}

// Decoder turns raw logs into models.EventRow using the registered ABIs.
type Decoder struct {
	chainId          int32
	unknown          UnknownPolicy
	assumeEmitterPod bool
	ts               TimestampSource
	logger           *slog.Logger

	events map[common.Hash]abi.Event
	argIdx map[common.Hash]map[string]string // topic0 -> lower(argName) -> orig(argName)
	roles  map[string]string                 // lower(addr) -> role

	// podless — events allowed to go without a pod (allowlist): the heuristic
	// "ABI without a pod field" ∪ the explicit DecoderConfig.PodlessEvents.
	podless      map[common.Hash]bool
	podlessNames map[string]struct{} // lower(name) from PodlessEvents
}

// NewDecoder validates cfg, loads the main and extra ABIs and returns a
// ready decoder.
func NewDecoder(cfg DecoderConfig, ts TimestampSource) (*Decoder, error) {
	if ts == nil {
		return nil, fmt.Errorf("decoder: nil TimestampSource")
	}
	if len(cfg.ABIJson) == 0 {
		return nil, fmt.Errorf("decoder: empty abi json")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}

	d := &Decoder{
		chainId:          cfg.ChainId,
		unknown:          cfg.Unknown,
		assumeEmitterPod: cfg.AssumeEmitterPod,
		ts:               ts,
		logger:           cfg.Logger,
		events:           make(map[common.Hash]abi.Event, 10),
		argIdx:           make(map[common.Hash]map[string]string, 16),
		roles:            normalizeRoles(cfg.Roles),
		podless:          make(map[common.Hash]bool, 16),
		podlessNames:     make(map[string]struct{}, len(cfg.PodlessEvents)),
	}
	for _, name := range cfg.PodlessEvents {
		d.podlessNames[strings.ToLower(strings.TrimSpace(name))] = struct{}{}
	}
	if err := d.AddABI(cfg.ABIJson); err != nil {
		return nil, err
	}

	for i, raw := range cfg.ExtraABI {
		if err := d.AddABI(raw); err != nil {
			return nil, fmt.Errorf("extra abi #%d: %w", i, err)
		}
	}

	return d, nil
}

// AddABI registers every non-anonymous event of raw and extends the podless
// allowlist.
func (d *Decoder) AddABI(raw []byte) error {
	parsed, err := abi.JSON(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("parse abi: %w", err)
	}

	for _, ev := range parsed.Events {
		if ev.Anonymous {
			return fmt.Errorf("event %s anonymous: topic0 doesn't exists, log not decoded", ev.Name)
		}
		d.events[ev.ID] = ev

		// Allowlist heuristic: an event without a pod field — config/protocol
		// (SetOwner, EnableData, Claim*, SetParams BLM, ...) — may legally go
		// with an empty pod. An explicit PodlessEvents extends the list (fallback).
		hasPod := false
		idx := make(map[string]string, len(ev.Inputs))
		for _, in := range ev.Inputs {
			idx[strings.ToLower(in.Name)] = in.Name
			if strings.EqualFold(in.Name, "pod") {
				hasPod = true
			}
			// Nested tuple field names (Quote): pick() must find
			// borrower/solver/... inside the event structure.
			addTupleArgNames(idx, &in.Type)
		}
		if !hasPod {
			d.podless[ev.ID] = true
		}
		if _, ok := d.podlessNames[strings.ToLower(ev.Name)]; ok {
			d.podless[ev.ID] = true
		}
		d.argIdx[ev.ID] = idx
	}
	return nil
}

// addTupleArgNames registers the names of all nested fields of a tuple
// argument (recursively) so the candidate tables find Quote fields at the top
// level.
func addTupleArgNames(idx map[string]string, t *abi.Type) {
	if t.TupleType == nil {
		return
	}
	for i, raw := range t.TupleRawNames {
		idx[strings.ToLower(raw)] = raw
		if i < len(t.TupleElems) {
			addTupleArgNames(idx, t.TupleElems[i])
		}
	}
}

// Topics returns the sorted hex topic0 hashes of all registered events.
func (d *Decoder) Topics() []string {
	out := make([]string, 0, len(d.events))
	for id := range d.events {
		out = append(out, id.Hex())
	}
	sort.Strings(out)
	return out
}

// DecodeLogs converts raw logs into event rows sorted by (block, logIndex).
// A log whose topic0 is not in the ABI becomes an unrouted row (KindUnrouted)
// instead of an error — see the branch below.
func (d *Decoder) DecodeLogs(ctx context.Context, logs []*types.Log) ([]models.EventRow, error) {
	rows := make([]models.EventRow, 0, len(logs))
	warned := make(map[common.Hash]struct{}, 4)

	for _, lg := range logs {
		if lg == nil {
			continue
		}
		if lg.Removed {
			return nil, fmt.Errorf("log @%d/%d marked removed: reorg during reading",
				lg.BlockNumber, lg.Index)
		}
		if len(lg.Topics) == 0 {
			continue
		}
		if lg.Index > 0x7fffffff {
			return nil, fmt.Errorf("log index %d overflow int32 @block %d", lg.Index, lg.BlockNumber)
		}

		ev, ok := d.events[lg.Topics[0]]
		if !ok {
			// Unknown topic0: keep it (unrouted_events) and alert. Dropping it
			// silently would break the "events are never lost" invariant; failing
			// the chunk would let a future protocol upgrade stop the indexer.
			// The policy only picks the log level.
			row, uerr := d.unroutedRow(ctx, lg)
			if uerr != nil {
				return nil, uerr
			}
			if _, seen := warned[lg.Topics[0]]; !seen {
				warned[lg.Topics[0]] = struct{}{}
				attrs := []any{
					slog.String("topic0", lg.Topics[0].Hex()),
					slog.Uint64("block", lg.BlockNumber),
					slog.String("address", strings.ToLower(lg.Address.Hex())),
					slog.String("alert", "unrouted_event"),
				}
				if d.unknown == UnknownSkip {
					d.logger.Debug("unknown topic0 kept as unrouted", attrs...)
				} else {
					d.logger.Warn("unknown topic0 kept as unrouted — extend the ABI", attrs...)
				}
			}
			rows = append(rows, row)
			continue
		}

		args := make(map[string]any, len(ev.Inputs))
		var indexed abi.Arguments
		for _, arg := range ev.Inputs {
			if arg.Indexed {
				indexed = append(indexed, arg)
			}
		}
		if len(indexed) != len(lg.Topics)-1 {
			return nil, fmt.Errorf("%s: indexed count mismatch: abi=%d topics=%d @%d/%d",
				ev.Name, len(indexed), len(lg.Topics)-1, lg.BlockNumber, lg.Index)
		}
		if len(indexed) > 0 {
			if err := abi.ParseTopicsIntoMap(args, indexed, lg.Topics[1:]); err != nil {
				return nil, fmt.Errorf("%s: parse topics @%d/%d: %w", ev.Name, lg.BlockNumber, lg.Index, err)
			}
		}
		if nonIdx := ev.Inputs.NonIndexed(); len(nonIdx) > 0 {
			if err := nonIdx.UnpackIntoMap(args, lg.Data); err != nil {
				return nil, fmt.Errorf("%s: unpack data @%d/%d: %w", ev.Name, lg.BlockNumber, lg.Index, err)
			}
		}
		if err := flattenTupleArgs(args); err != nil {
			return nil, fmt.Errorf("%s: flatten tuple args @%d/%d: %w", ev.Name, lg.BlockNumber, lg.Index, err)
		}

		// --- timestamp ------------------------------------------------------
		ts, err := d.ts.BlockTime(ctx, new(big.Int).SetInt64(int64(lg.BlockNumber)))
		if err != nil {
			return nil, fmt.Errorf("%s: timestamp @block %d: %w", ev.Name, lg.BlockNumber, err)
		}
		if ts <= 0 {
			return nil, fmt.Errorf("%s: block %d has non-positive timestamp %d", ev.Name, lg.BlockNumber, ts)
		}

		row, err := d.buildRow(lg, ev, args, int64(ts))
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}

	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].BlockNumber != rows[j].BlockNumber {
			return rows[i].BlockNumber < rows[j].BlockNumber
		}
		return rows[i].LogIndex < rows[j].LogIndex
	})
	return rows, nil
}

func (d *Decoder) role(a common.Address) string {
	if r, ok := d.roles[strings.ToLower(a.Hex())]; ok {
		return r
	}
	if d.assumeEmitterPod {
		return RolePod
	}
	return RoleUnknown
}

// buildRow assembles one EventRow: pod resolution, emitter role, the
// candidate-picked amount fields and the payload (a typed TakeArgs JSON for
// Take, rawJSON otherwise).
func (d *Decoder) buildRow(lg *types.Log, ev abi.Event, args map[string]any, ts int64) (models.EventRow, error) {
	idx := d.argIdx[ev.ID]

	pod, err := d.resolvePod(ev, idx, args, lg)
	if err != nil {
		return models.EventRow{}, err
	}

	row := models.EventRow{
		ChainID:     d.chainId,
		BlockNumber: int64(lg.BlockNumber),
		LogIndex:    int32(lg.Index),
		BlockHash:   clone32(lg.BlockHash),
		TxHash:      clone32(lg.TxHash),
		Emitter:     d.role(lg.Address),
		Pod:         pod,
		Kind:        ev.Name,
		Timestamp:   ts,
		Topic0:      strings.ToLower(lg.Topics[0].Hex()),
	}

	for _, f := range []struct {
		name  string
		cands []string
		dst   **string
	}{
		{"collateral", cCollateral, &row.Collateral},
		{"debt", cDebt, &row.Debt},
		{"bond", cBond, &row.Bond},
		{"bondRequirement", cBondReq, &row.BondRequirement},
		{"collateralIndex", cColIdx, &row.CollateralIndex},
		{"debtIndex", cDebtIdx, &row.DebtIndex},
		{"fixedLeg", cFixedLeg, &row.FixedLeg},
		{"floatingLeg", cFloatingLeg, &row.FloatingLeg},
		{"surplus", cSurplus, &row.Surplus},
	} {
		v, ok := pick(args, idx, f.cands)
		if !ok {
			continue
		}
		s, err := asDec(v)
		if err != nil {
			return models.EventRow{}, fieldErr(ev, f.name, v, err)
		}
		*f.dst = &s
	}

	if v, ok := pick(args, idx, cVenueID); ok {
		n, err := asInt16(v)
		if err != nil {
			return models.EventRow{}, fieldErr(ev, "venueId", v, err)
		}
		row.VenueID = &n
	}
	if v, ok := pick(args, idx, cData); ok {
		s, err := asStr(v)
		if err != nil {
			return models.EventRow{}, fieldErr(ev, "data", v, err)
		}
		row.Data = &s
	}

	if strings.EqualFold(ev.Name, "Take") {
		b, err := d.takePayload(ev, idx, args, ts)
		if err != nil {
			return models.EventRow{}, err
		}
		row.Payload = b
	} else {
		row.Payload = rawJSON(args)
	}

	return row, nil
}

// unroutedRow builds the raw row of a log whose topic0 the decoder does not
// know. Everything the log carries is preserved verbatim so a future ABI can
// be added without re-reading the chain.
func (d *Decoder) unroutedRow(ctx context.Context, lg *types.Log) (models.EventRow, error) {
	ts, err := d.ts.BlockTime(ctx, new(big.Int).SetUint64(lg.BlockNumber))
	if err != nil {
		return models.EventRow{}, fmt.Errorf("unrouted @%d: block time: %w", lg.BlockNumber, err)
	}
	topics := make([]string, 0, len(lg.Topics))
	for _, t := range lg.Topics {
		topics = append(topics, strings.ToLower(t.Hex()))
	}
	payload, err := json.Marshal(map[string]any{
		"address":     strings.ToLower(lg.Address.Hex()),
		"topics":      topics,
		"data":        "0x" + hex.EncodeToString(lg.Data),
		"blockNumber": lg.BlockNumber,
		"txHash":      strings.ToLower(lg.TxHash.Hex()),
		"logIndex":    lg.Index,
	})
	if err != nil {
		return models.EventRow{}, fmt.Errorf("unrouted @%d: marshal: %w", lg.BlockNumber, err)
	}
	return models.EventRow{
		ChainID:     d.chainId,
		BlockNumber: int64(lg.BlockNumber),
		LogIndex:    int32(lg.Index),
		BlockHash:   clone32(lg.BlockHash),
		TxHash:      clone32(lg.TxHash),
		Emitter:     d.role(lg.Address),
		Kind:        KindUnrouted,
		Timestamp:   int64(ts),
		Topic0:      strings.ToLower(lg.Topics[0].Hex()),
		Payload:     payload,
	}, nil
}

// resolvePod determines the pod of an event: the podless allowlist first,
// then the pod argument, then the emitter address.
func (d *Decoder) resolvePod(ev abi.Event, idx map[string]string, args map[string]any, lg *types.Log) (string, error) {
	// The allowlist (heuristic "ABI without a pod field" ∪ PodlessEvents) takes
	// priority over everything, including AssumeEmitterPod: a config event must
	// not get pod = the emitter address (otherwise SetOwner would create a fake
	// pod from the Iris address). The row is created with an empty pod;
	// FilterPodEvents filters it out before the reducer.
	if d.podless[ev.ID] {
		return "", nil
	}
	if v, ok := pick(args, idx, cPod); ok {
		s, err := asAddress(v)
		if err != nil {
			return "", fieldErr(ev, "pod", v, err)
		}
		return s, nil
	}
	if d.role(lg.Address) == RolePod {
		return strings.ToLower(lg.Address.Hex()), nil
	}
	if d.assumeEmitterPod {
		return strings.ToLower(lg.Address.Hex()), nil
	}
	return "", fmt.Errorf("%s: not found arg pod, emitent %s role %q (keys ABI: %v). ",
		ev.Name, strings.ToLower(lg.Address.Hex()), d.role(lg.Address), sortedKeys(idx))
}

// takePayload builds the JSON TakeArgs payload of a Take event, collecting
// every missing or malformed field into one warning instead of failing.
func (d *Decoder) takePayload(ev abi.Event, idx map[string]string, args map[string]any, ts int64) ([]byte, error) {
	var t TakeArgs
	var problems []string

	addr := func(name string, cands []string, dst *string) {
		v, ok := pick(args, idx, cands)
		if !ok {
			problems = append(problems, name+" dont exists")
			return
		}
		s, err := asAddress(v)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", name, err))
			return
		}
		*dst = s
	}
	dec := func(name string, cands []string, dst *string) {
		v, ok := pick(args, idx, cands)
		if !ok {
			problems = append(problems, name+" отсутствует")
			return
		}
		s, err := asDec(v)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", name, err))
			return
		}
		*dst = s
	}

	addr("pod", cPod, &t.Pod)
	addr("caller", cCaller, &t.Caller)
	addr("borrower", cBorrower, &t.Borrower)
	addr("solver", cSolver, &t.Solver)
	addr("collateralToken", cCollToken, &t.CollateralToken)
	addr("debtToken", cDebtToken, &t.DebtToken)

	// The rest of the signed quote. The pods snapshot never reads it, but
	// storing it lets a consumer rebuild the full Quote from the row alone —
	// analytics calls Blm.bondRequirement(quote) without re-reading the log.
	addr("receiver", cReceiver, &t.Receiver)
	addr("blm", cBlm, &t.Blm)
	dec("deadline", cDeadline, &t.Deadline)
	dec("nonce", cNonce, &t.Nonce)

	// duration is needed both on its own and to derive maturity.
	dec("duration", cDuration, &t.Duration)

	// maturity: the real Take event carries no such argument — we derive
	// maturity = event blockTimestamp + duration (see the dry-run report).
	// A missing duration in that case is an error.
	if v, ok := pick(args, idx, cMaturity); ok {
		s, err := asDec(v)
		if err != nil {
			problems = append(problems, fmt.Sprintf("maturity: %v", err))
		} else {
			t.Maturity = s
		}
	} else if t.Duration != "" {
		dur, ok := new(big.Int).SetString(t.Duration, 10)
		if !ok {
			problems = append(problems, fmt.Sprintf("maturity: duration не число: %q", t.Duration))
		} else {
			t.Maturity = new(big.Int).Add(big.NewInt(ts), dur).String()
		}
	} else {
		problems = append(problems, "maturity отсутствует и не выводится: нет duration")
	}

	dec("overduePeriod", cOverduePeriod, &t.OverduePeriod)
	dec("fixedRate", cFixedRate, &t.FixedRate)
	dec("overdueRate", cOverdueRate, &t.OverdueRate)
	dec("bondLltv", cBondLltv, &t.BondLltv)
	dec("venueBitmap", cVenueBitmap, &t.VenueBitmap)

	// fee is ABSENT from the event (it is Iris state) — this is acceptable and
	// is NOT a decoder problem: the reducer recovers fee via StaticsLookup
	// (GraphQL loanById.fee). A parsing error, however, is a problem.
	if v, ok := pick(args, idx, cFee); ok {
		s, err := asDec(v)
		if err != nil {
			problems = append(problems, fmt.Sprintf("fee: %v", err))
		} else {
			t.Fee = s
		}
	}

	if len(problems) > 0 {
		d.logger.Warn("Take: not full stat from ABI (reducer try StaticsLookup)",
			slog.String("event", ev.Name),
			slog.String("pod", t.Pod),
			slog.Any("problems", problems),
		)
	}

	b, err := json.Marshal(t)
	if err != nil {
		return nil, fmt.Errorf("marshal Take payload: %w", err)
	}
	return b, nil
}

var (
	cPod           = []string{"pod", "podAddress"}
	cCaller        = []string{"caller", "sender", "origin"}
	cBorrower      = []string{"borrower"}
	cSolver        = []string{"solver"}
	cCollToken     = []string{"collateralToken", "collToken"}
	cDebtToken     = []string{"debtToken"}
	cMaturity      = []string{"maturity"}
	cDuration      = []string{"duration", "tenor"}
	cOverduePeriod = []string{"overduePeriod"}
	cFixedRate     = []string{"fixedRate"}
	cOverdueRate   = []string{"overdueRate"}
	cBondLltv      = []string{"bondLltv", "bondLLTV", "lltv"}
	cFee           = []string{"fee", "protocolFee"}
	cVenueBitmap   = []string{"venueBitmap", "venues"}
	cReceiver      = []string{"receiver"}
	cBlm           = []string{"blm"}
	cDeadline      = []string{"deadline"}
	cNonce         = []string{"nonce"}

	// new*-field aliases — per ABI (Iris.abi.json): Accrue carries
	// newCollateralIndex/newDebtIndex, Refinance — newVenueId + new indices,
	// Rebase — newCollateral/newDebt/newFixedLeg/newBond. The old and new*
	// names never appear in the same event (verified against the ABI), so
	// candidate order does not matter. venueCollateral/venueDebt/badDebt from
	// Rebase and badBond from Repay are NOT added: they are external
	// quantities/deltas, not absolute pod fields (see the matrix in reducer.go).
	cCollateral  = []string{"collateral", "collateralAmount", "collateralBalance", "newCollateral"}
	cDebt        = []string{"debt", "debtAmount", "debtBalance", "newDebt"}
	cBond        = []string{"bond", "bondAmount", "bondBalance", "newBond"}
	cBondReq     = []string{"bondRequirement", "requiredBond", "minBond"}
	cColIdx      = []string{"collateralIndex", "newCollateralIndex"}
	cDebtIdx     = []string{"debtIndex", "newDebtIndex"}
	cFixedLeg    = []string{"fixedLeg", "fixedAccrued", "newFixedLeg"}
	cFloatingLeg = []string{"floatingLeg", "floatingAccrued"}
	cSurplus     = []string{"surplus"}
	cVenueID     = []string{"venueId", "venueID", "newVenueId"}
	cData        = []string{"data", "venueData", "marketData"}
)

// flattenTupleArgs merges the fields of nested tuple arguments (from
// unpacking struct{...}-like structs/slices) into the shared argument map so
// pick() sees Quote fields (borrower, solver, ...) as top-level arguments.
// Overwrite protection: a top-level field takes priority over a nested one and
// is never overwritten; a name conflict between two NESTED fields is an error
// carrying both source paths (ambiguous mapping).
func flattenTupleArgs(args map[string]any) error {
	top := make(map[string]struct{}, len(args))
	for k := range args {
		top[strings.ToLower(k)] = struct{}{}
	}

	type nestedVal struct {
		path string
		name string
		val  any
	}
	merged := make(map[string]nestedVal)

	record := func(name string, val any, path string) error {
		lower := strings.ToLower(name)
		if _, exists := top[lower]; exists {
			return nil // top-level field takes priority over the nested one
		}
		if prev, ok := merged[lower]; ok {
			return fmt.Errorf("conflicting nested field %q: %s and %s", name, prev.path, path)
		}
		merged[lower] = nestedVal{path: path, name: name, val: val}
		return nil
	}

	var walk func(v any, path string) error
	walk = func(v any, path string) error {
		if v == nil {
			return nil
		}
		switch x := v.(type) {
		case map[string]any:
			for name, val := range x {
				p := path + "." + name
				if err := record(name, val, p); err != nil {
					return err
				}
				if err := walk(val, p); err != nil {
					return err
				}
			}
			return nil
		case []any:
			for i, val := range x {
				if err := walk(val, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
			return nil
		default:
			rv := reflect.ValueOf(v)
			switch rv.Kind() {
			case reflect.Struct:
				rt := rv.Type()
				for i := 0; i < rt.NumField(); i++ {
					f := rt.Field(i)
					if !f.IsExported() {
						continue
					}
					// Field name comes from the json tag (abi generates json:"<abiName>").
					name := f.Tag.Get("json")
					if c := strings.IndexByte(name, ','); c >= 0 {
						name = name[:c]
					}
					if name == "" {
						name = f.Name
					}
					fv := rv.Field(i).Interface()
					p := path + "." + name
					if err := record(name, fv, p); err != nil {
						return err
					}
					if err := walk(fv, p); err != nil {
						return err
					}
				}
				return nil
			case reflect.Slice, reflect.Array:
				// []byte / address — scalar values, not tuple containers.
				if rv.Type().Elem().Kind() == reflect.Uint8 {
					return nil
				}
				for i := 0; i < rv.Len(); i++ {
					if err := walk(rv.Index(i).Interface(), fmt.Sprintf("%s[%d]", path, i)); err != nil {
						return err
					}
				}
				return nil
			}
			return nil
		}
	}

	// Walk only top-level values: nested keys added to args below must not be
	// walked again.
	topKeys := make([]string, 0, len(args))
	for k := range args {
		topKeys = append(topKeys, k)
	}
	for _, k := range topKeys {
		if err := walk(args[k], k); err != nil {
			return err
		}
	}
	for _, nv := range merged {
		args[nv.name] = nv.val
	}
	return nil
}

func pick(args map[string]any, idx map[string]string, cands []string) (any, bool) {
	for _, c := range cands {
		if orig, ok := idx[strings.ToLower(c)]; ok {
			if v, ok := args[orig]; ok && v != nil {
				return v, true
			}
		}
	}
	return nil, false
}

func asAddress(v any) (string, error) {
	switch x := v.(type) {
	case common.Address:
		return strings.ToLower(x.Hex()), nil
	case string:
		s := strings.TrimSpace(x)
		if err := models.ValidateAddress(s); err != nil {
			return "", err
		}
		return strings.ToLower(s), nil
	default:
		return "", fmt.Errorf("expected address, got %T", v)
	}
}

// asDec -> unsigned decimal string (uint8..uint256 from toGoType).
func asDec(v any) (string, error) {
	switch x := v.(type) {
	case *big.Int:
		if x == nil {
			return "", fmt.Errorf("nil *big.Int")
		}
		if x.Sign() < 0 {
			return "", fmt.Errorf("negative value: %s", x)
		}
		return x.String(), nil
	case uint8:
		return strconv.FormatUint(uint64(x), 10), nil
	case uint16:
		return strconv.FormatUint(uint64(x), 10), nil
	case uint32:
		return strconv.FormatUint(uint64(x), 10), nil
	case uint64:
		return strconv.FormatUint(x, 10), nil
	case int8:
		if x < 0 {
			return "", fmt.Errorf("negative value: %d", x)
		}
		return strconv.FormatInt(int64(x), 10), nil
	case int16:
		if x < 0 {
			return "", fmt.Errorf("negative value: %d", x)
		}
		return strconv.FormatInt(int64(x), 10), nil
	case int32:
		if x < 0 {
			return "", fmt.Errorf("negative value: %d", x)
		}
		return strconv.FormatInt(int64(x), 10), nil
	case int64:
		if x < 0 {
			return "", fmt.Errorf("negative value: %d", x)
		}
		return strconv.FormatInt(x, 10), nil
	default:
		return "", fmt.Errorf("expected uint/int, got %T", v)
	}
}

func asInt16(v any) (int16, error) {
	s, err := asDec(v)
	if err != nil {
		return 0, err
	}
	n, err := strconv.ParseInt(s, 10, 16)
	if err != nil {
		return 0, fmt.Errorf("value outside int16: %s", s)
	}
	return int16(n), nil
}

func asStr(v any) (string, error) {
	switch x := v.(type) {
	case string:
		return x, nil
	case []byte:
		return "0x" + hex.EncodeToString(x), nil
	case common.Hash:
		return strings.ToLower(x.Hex()), nil
	case [32]uint8:
		return "0x" + hex.EncodeToString(x[:]), nil
	default:
		return "", fmt.Errorf("expected string/bytes, got %T", v)
	}
}

func fieldErr(ev abi.Event, name string, v any, err error) error {
	return fmt.Errorf("%s: field %q: %w (type %T, value %v)", ev.Name, name, err, v, v)
}

func clone32(h common.Hash) []byte {
	b := make([]byte, 32)
	copy(b, h[:])
	return b
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// CollectPods returns the unique non-empty pods of rows — the LoadPods
// argument for a live chunk.
func CollectPods(rows []models.EventRow) []string {
	seen := make(map[string]struct{}, len(rows))
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.Pod == "" {
			continue
		}
		if _, ok := seen[r.Pod]; ok {
			continue
		}
		seen[r.Pod] = struct{}{}
		out = append(out, r.Pod)
	}
	return out
}

func normalizeRoles(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for addr, role := range in {
		out[strings.ToLower(strings.TrimSpace(addr))] = strings.ToLower(strings.TrimSpace(role))
	}
	return out
}

func normalizeJSON(v any) any {
	switch x := v.(type) {
	case *big.Int:
		if x == nil {
			return nil
		}
		return x.String()
	case common.Address:
		return strings.ToLower(x.Hex())
	case common.Hash:
		return strings.ToLower(x.Hex())
	case []byte:
		return "0x" + hex.EncodeToString(x)
	case [32]uint8:
		return "0x" + hex.EncodeToString(x[:])
	case string, bool, uint8, uint16, uint32, uint64, int8, int16, int32, int64:
		return x
	default:
		return v
	}
}

func rawJSON(args map[string]any) []byte {
	m := make(map[string]any, len(args))
	for k, v := range args {
		m[k] = normalizeJSON(v)
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return b
}
