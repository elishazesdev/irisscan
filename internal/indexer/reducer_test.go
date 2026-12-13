package indexer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

const (
	testChain   = int32(1)
	podA        = "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	borrowerA   = "0xbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	solverA     = "0xcccccccccccccccccccccccccccccccccccccccc"
	collateralA = "0xdddddddddddddddddddddddddddddddddddddddd"
	debtTokA    = "0xeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
)

func addrFill(r rune) string {
	return "0x" + strings.Repeat(string(r), 40)
}

func sp(s string) *string {
	return &s
}

func ip(v int16) *int16 {
	return &v
}

func defaultTakeArgs(pod string) TakeArgs {
	return TakeArgs{
		Pod: pod, Borrower: borrowerA, Solver: solverA,
		CollateralToken: collateralA, DebtToken: debtTokA,
		Maturity: "2000", Duration: "1000", OverduePeriod: "100",
		FixedRate: "50000000000000000", OverdueRate: "100000000000000000",
		BondLltv: "900000000000000000", Fee: "10000000000000000", VenueBitmap: "7",
	}
}

func takeRow(t *testing.T, pod string, block int64, logIdx int32, ts int64, mut func(*TakeArgs)) models.EventRow {
	t.Helper()
	a := defaultTakeArgs(pod)
	if mut != nil {
		mut(&a)
	}
	payload, err := json.Marshal(a)
	if err != nil {
		t.Fatalf("marshal take: %v", err)
	}
	return models.EventRow{
		ChainID: testChain, BlockNumber: block, LogIndex: logIdx,
		BlockHash: make([]byte, 32), TxHash: make([]byte, 32),
		Emitter: "iris", Pod: a.Pod, Kind: "Take", Timestamp: ts, Payload: payload,
	}
}

func dynRow(kind, pod string, block int64, logIdx int32, ts int64) models.EventRow {
	return models.EventRow{
		ChainID: testChain, BlockNumber: block, LogIndex: logIdx,
		BlockHash: make([]byte, 32), TxHash: make([]byte, 32),
		Emitter: "iris", Pod: pod, Kind: kind, Timestamp: ts,
	}
}

func TestTakeCreatesPod(t *testing.T) {
	r := NewReducer(true)
	row := takeRow(t, podA, 100, 3, 500, nil)
	row.Debt = sp("1000000")
	row.Bond = sp("500000")
	row.VenueID = ip(2)

	p, err := r.Apply(nil, row)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if p.Pod != podA || p.Borrower != borrowerA || p.Solver != solverA {
		t.Errorf("statics wrong: %+v", p)
	}
	if p.CollateralToken != collateralA || p.DebtToken != debtTokA {
		t.Errorf("tokens wrong: %s / %s", p.CollateralToken, p.DebtToken)
	}
	if p.Maturity != 2000 || p.Duration != 1000 || p.OverduePeriod != 100 {
		t.Errorf("time fields: %d / %d / %d", p.Maturity, p.Duration, p.OverduePeriod)
	}
	if p.OpenedBlock != 100 || p.OpenedLogIndex != 3 || len(p.OpenedTx) != 32 {
		t.Errorf("opened: %d/%d tx=%d", p.OpenedBlock, p.OpenedLogIndex, len(p.OpenedTx))
	}
	if p.Debt != "1000000" || p.Bond != "500000" {
		t.Errorf("dynamic: debt=%s bond=%s", p.Debt, p.Bond)
	}
	if p.VenueID == nil || *p.VenueID != 2 {
		t.Errorf("venueId: %v", p.VenueID)
	}
	if p.StateBlock != 100 || p.LastUpdate != 500 {
		t.Errorf("state: block=%d ts=%d", p.StateBlock, p.LastUpdate)
	}
	if p.Status != string(models.PositionActive) {
		t.Errorf("status = %q, want active", p.Status)
	}
}

func TestTakeWithoutDynamicIsActive(t *testing.T) {
	r := NewReducer(true)
	p, err := r.Apply(nil, takeRow(t, podA, 1, 0, 100, nil))
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if p.Status != string(models.PositionActive) {
		t.Errorf("status = %q, want active (unknown dynamic ≠ resolved)", p.Status)
	}
}

func TestTakeNormalizesAddresses(t *testing.T) {
	r := NewReducer(true)
	upper := strings.ToUpper(addrFill('a')) // "0XAAA..."
	row := takeRow(t, podA, 1, 0, 100, func(a *TakeArgs) {
		a.Pod = upper
		a.Borrower = strings.ToUpper(addrFill('b'))
	})
	row.Pod = upper

	p, err := r.Apply(nil, row)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if p.Pod != podA {
		t.Errorf("pod = %s, want %s", p.Pod, podA)
	}
	if p.Borrower != addrFill('b') {
		t.Errorf("borrower = %s, want lowercase", p.Borrower)
	}
}

func TestTakeIdempotent(t *testing.T) {
	r := NewReducer(true)
	row := takeRow(t, podA, 10, 0, 100, nil)
	first, err := r.Apply(nil, row)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := r.Apply(first, row) // duplicate of the same event
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Errorf("take not idempotent:\n%+v\n%+v", first, second)
	}
}

func TestTakeConflictDetected(t *testing.T) {
	r := NewReducer(true)
	first, err := r.Apply(nil, takeRow(t, podA, 10, 0, 100, nil))
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	conflict := takeRow(t, podA, 20, 0, 200, func(a *TakeArgs) {
		a.Borrower = addrFill('f')
	})
	if _, err := r.Apply(first, conflict); err == nil || !strings.Contains(err.Error(), "conflicting Take") {
		t.Errorf("want conflicting Take error, got %v", err)
	}
}

func TestTakeOutOfOrderDetected(t *testing.T) {
	r := NewReducer(true)
	state, err := r.Apply(nil, takeRow(t, podA, 10, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	dyn := dynRow("accrue", podA, 20, 0, 200)
	dyn.Debt = sp("1")
	state, err = r.Apply(state, dyn)
	if err != nil {
		t.Fatalf("accrue: %v", err)
	}
	late := takeRow(t, podA, 15, 0, 150, nil) // block 15 < state 20
	if _, err := r.Apply(state, late); err == nil || !strings.Contains(err.Error(), "out-of-order") {
		t.Errorf("want out-of-order error, got %v", err)
	}
}

func TestTakeMissingPayloadWithoutLookup(t *testing.T) {
	r := NewReducer(true)
	row := takeRow(t, podA, 1, 0, 100, nil)
	row.Payload = nil
	_, err := r.Apply(nil, row)
	if err == nil || !strings.Contains(err.Error(), "empty payload") ||
		!strings.Contains(err.Error(), "StaticsLookup") {
		t.Errorf("want payload+lookup hint, got %v", err)
	}
}

func TestTakeStaticsLookupFallback(t *testing.T) {
	r := NewReducer(true)
	r.StaticsLookup = func(pod string) (*TakeArgs, error) {
		a := defaultTakeArgs(pod)
		return &a, nil
	}
	row := takeRow(t, podA, 1, 0, 100, nil)
	row.Payload = nil

	p, err := r.Apply(nil, row)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if p.Borrower != borrowerA || p.Maturity != 2000 {
		t.Errorf("statics from lookup not applied: %+v", p)
	}
}

func TestOverlayKeepsStatics(t *testing.T) {
	r := NewReducer(true)
	base, err := r.Apply(nil, takeRow(t, podA, 10, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}

	repay := dynRow("Repay", podA, 30, 5, 300) // mixed-case Kind must work too
	repay.Debt = sp("0")
	repay.Bond = sp("0")

	p, err := r.Apply(base, repay)
	if err != nil {
		t.Fatalf("repay: %v", err)
	}
	if p.Borrower != borrowerA || p.Maturity != 2000 || p.OpenedBlock != 10 {
		t.Errorf("statics damaged by dynamic event: %+v", p)
	}
	if p.Debt != "0" || p.Bond != "0" {
		t.Errorf("dynamic not applied: debt=%s bond=%s", p.Debt, p.Bond)
	}
	if p.StateBlock != 30 || p.LastUpdate != 300 {
		t.Errorf("state not bumped: %d/%d", p.StateBlock, p.LastUpdate)
	}
	if p.Status != string(models.PositionActive) {
		t.Errorf("status = %q, want active", p.Status)
	}
}

func TestStatusTransitions(t *testing.T) {
	r := NewReducer(true)
	p, err := r.Apply(nil, takeRow(t, podA, 1, 0, 500, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	p.Debt = *sp("1000")
	if p.Status != string(models.PositionActive) {
		t.Fatalf("status = %q, want active", p.Status)
	}

	// maturity=2000, overdue=100 → overdue 2100
	steps := []struct {
		ts   int64
		want string
	}{
		{2100, string(models.PositionOverdue)},
		{2101, string(models.PositionLiquidatable)},
	}
	for _, s := range steps {
		ev := dynRow("accrue", podA, 100, 0, s.ts)
		ev.Debt = sp("1000")
		p, err = r.Apply(p, ev)
		if err != nil {
			t.Fatalf("accrue@%d: %v", s.ts, err)
		}
		if p.Status != s.want {
			t.Errorf("ts=%d: status=%q, want %q", s.ts, p.Status, s.want)
		}
	}

	// escape: everything zeroed -> resolved
	esc := dynRow("escape", podA, 200, 0, 2200)
	esc.Collateral, esc.Debt, esc.Bond = sp("0"), sp("0"), sp("0")
	esc.BondRequirement, esc.FixedLeg, esc.Surplus = sp("0"), sp("0"), sp("0")
	p, err = r.Apply(p, esc)
	if err != nil {
		t.Fatalf("escape: %v", err)
	}
	if p.Status != string(models.PositionResolved) {
		t.Errorf("status = %q, want resolved", p.Status)
	}
}

func TestStrictRejectsEventWithoutTake(t *testing.T) {
	r := NewReducer(true)
	ev := dynRow("repay", podA, 5, 0, 100)
	if _, err := r.Apply(nil, ev); err == nil || !strings.Contains(err.Error(), "without a preceding Take") {
		t.Errorf("want missing-Take error, got %v", err)
	}
}

func TestLenientStubHealedByTake(t *testing.T) {
	r := NewReducer(true)
	r.AllowPreTake = true

	// SupplyCollateral at block 5, log 0 — before Take
	supply := dynRow("supplycollateral", podA, 5, 0, 100)
	supply.Collateral = sp("1000")
	stub, err := r.Apply(nil, supply)
	if err != nil {
		t.Fatalf("supply: %v", err)
	}
	if stub.OpenedBlock != 0 {
		t.Errorf("stub must have OpenedBlock=0, got %d", stub.OpenedBlock)
	}

	// Take in the same block, log 1, WITHOUT dynamic fields
	healed, err := r.Apply(stub, takeRow(t, podA, 5, 1, 100, nil))
	if err != nil {
		t.Fatalf("heal take: %v", err)
	}
	if healed.Borrower != borrowerA || healed.OpenedBlock != 5 {
		t.Errorf("statics not healed: %+v", healed)
	}
	if healed.Collateral != "1000" {
		t.Errorf("pre-take dynamic lost: collateral=%q", healed.Collateral)
	}
	if healed.Status != string(models.PositionActive) {
		t.Errorf("status = %q, want active", healed.Status)
	}
}

func TestLenientStubWithoutStrict(t *testing.T) {
	r := NewReducer(false)
	ev := dynRow("liquidate", podA, 7, 0, 100)
	ev.Debt = sp("50")

	p, err := r.Apply(nil, ev)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if p.OpenedBlock != 0 || p.Borrower != "" {
		t.Errorf("expected stub (OpenedBlock=0, empty statics), got %+v", p)
	}
	if p.Status != string(models.PositionLiquidatable) {
		t.Errorf("status = %q, want liquidatable", p.Status)
	}
}

func TestInvalidDecimalRejected(t *testing.T) {
	r := NewReducer(true)
	base, err := r.Apply(nil, takeRow(t, podA, 1, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	ev := dynRow("accrue", podA, 2, 0, 200)
	ev.Debt = sp("12x")
	if _, err := r.Apply(base, ev); err == nil || !strings.Contains(err.Error(), "debt") {
		t.Errorf("want debt validation error, got %v", err)
	}
}

func TestUnknownKindRejected(t *testing.T) {
	r := NewReducer(true)
	ev := dynRow("Swap", podA, 1, 0, 100)
	if _, err := r.Apply(nil, ev); err == nil || !strings.Contains(err.Error(), "unknown event kind") {
		t.Errorf("want unknown kind error, got %v", err)
	}
}

func TestRejectsEmptyPodAndZeroTimestamp(t *testing.T) {
	r := NewReducer(true)
	if _, err := r.Apply(nil, dynRow("repay", "", 1, 0, 100)); err == nil {
		t.Error("want empty pod error")
	}
	if _, err := r.Apply(nil, dynRow("repay", podA, 1, 0, 0)); err == nil {
		t.Error("want zero timestamp error")
	}
}

func TestReduceChunkOrderingRejected(t *testing.T) {
	r := NewReducer(true)
	events := []models.EventRow{
		takeRow(t, podA, 10, 0, 100, nil),
		takeRow(t, podA, 5, 0, 50, nil),
	}
	if _, err := r.ReduceChunk(nil, events); err == nil || !strings.Contains(err.Error(), "out of order") {
		t.Errorf("want ordering error, got %v", err)
	}
}

func TestChunkMatchesFolder(t *testing.T) {
	chain := []models.EventRow{
		takeRow(t, podA, 10, 0, 500, nil),
		func() models.EventRow {
			ev := dynRow("supplycollateral", podA, 12, 1, 520)
			ev.Collateral = sp("100")
			return ev
		}(),
		func() models.EventRow {
			ev := dynRow("accrue", podA, 30, 0, 2100)
			ev.Debt = sp("1000")
			return ev
		}(),
	}

	viaChunk, err := NewReducer(true).ReduceChunk(nil, chain)
	if err != nil {
		t.Fatalf("ReduceChunk: %v", err)
	}

	folder := NewReducer(true).Folder()
	var last *models.PodUpsert
	for _, ev := range chain {
		last, err = folder(ev)
		if err != nil {
			t.Fatalf("folder: %v", err)
		}
	}

	got, ok := viaChunk[podA]
	if !ok {
		t.Fatal("pod missing from chunk result")
	}
	if !reflect.DeepEqual(got, *last) {
		t.Errorf("chunk vs folder mismatch:\nchunk:  %+v\nfolder: %+v", got, *last)
	}
}

func TestReduceChunkPicksUpPrevState(t *testing.T) {
	r := NewReducer(true)
	base, err := r.Apply(nil, takeRow(t, podA, 1, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}

	repay := dynRow("repay", podA, 50, 0, 500)
	repay.Debt = sp("0")
	repay.Bond = sp("0")

	out, err := r.ReduceChunk(map[string]models.PodUpsert{podA: *base}, []models.EventRow{repay})
	if err != nil {
		t.Fatalf("ReduceChunk: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("touched = %d, want 1", len(out))
	}
	if out[podA].Borrower != borrowerA {
		t.Errorf("statics lost: %+v", out[podA])
	}
}

func TestApplyResultContract(t *testing.T) {
	r := NewReducer(true)

	badPayload := takeRow(t, podA, 1, 0, 100, nil)
	badPayload.Payload = []byte("{oops")

	// The payload names another pod while the log row keeps podA.
	mismatched := takeRow(t, podA, 1, 0, 100, func(a *TakeArgs) {
		a.Pod = addrFill('f')
	})
	mismatched.Pod = podA

	cases := []struct {
		name  string
		state *models.PodUpsert
		ev    models.EventRow
	}{
		{"empty pod", nil, dynRow("repay", "", 1, 0, 100)},
		{"whitespace pod", nil, dynRow("repay", "   ", 1, 0, 100)},
		{"zero timestamp", nil, dynRow("repay", podA, 1, 0, 0)},
		{"negative timestamp", nil, dynRow("repay", podA, 1, 0, -5)},
		{"unknown kind", nil, dynRow("Swap", podA, 1, 0, 100)},
		{"strict missing Take", nil, dynRow("repay", podA, 1, 0, 100)},
		{"malformed take payload", nil, badPayload},
		{"payload pod mismatch", nil, mismatched},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			next, err := r.Apply(tc.state, tc.ev)
			if err == nil {
				t.Fatal("Apply succeeded, want error")
			}
			if next != nil {
				t.Errorf("next = %+v, want nil alongside the error", next)
			}
		})
	}

	next, err := r.Apply(nil, takeRow(t, podA, 1, 0, 100, nil))
	if err != nil || next == nil {
		t.Fatalf("valid Take: next=%v err=%v, want (snapshot, nil)", next, err)
	}
}
func TestTakeOutOfOrderWinsOverConflict(t *testing.T) {
	r := NewReducer(true)
	state, err := r.Apply(nil, takeRow(t, podA, 10, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	dyn := dynRow("accrue", podA, 20, 0, 200)
	dyn.Debt = sp("1")
	state, err = r.Apply(state, dyn)
	if err != nil {
		t.Fatalf("accrue: %v", err)
	}

	late := takeRow(t, podA, 15, 0, 150, func(a *TakeArgs) {
		a.Borrower = addrFill('f') // also a static conflict — must not win
	})
	_, err = r.Apply(state, late)
	if err == nil {
		t.Fatal("out-of-order Take accepted")
	}
	if !strings.Contains(err.Error(), "out-of-order") {
		t.Errorf("err = %q, want out-of-order (not a conflict)", err)
	}
	if strings.Contains(err.Error(), "conflicting") {
		t.Errorf("err = %q, must not report a conflict before ordering", err)
	}
}

func TestStubHealRejectsOutOfOrderTake(t *testing.T) {
	r := NewReducer(true)
	r.AllowPreTake = true

	supply := dynRow("supplycollateral", podA, 10, 0, 200)
	supply.Collateral = sp("1000")
	stub, err := r.Apply(nil, supply)
	if err != nil {
		t.Fatalf("supply: %v", err)
	}

	_, err = r.Apply(stub, takeRow(t, podA, 5, 0, 150, nil))
	if err == nil || !strings.Contains(err.Error(), "out-of-order") {
		t.Errorf("want out-of-order error for the stub-heal path, got %v", err)
	}
}

func TestResolvedRequiresKnownZeros(t *testing.T) {
	r := NewReducer(true)

	// Take carries no dynamic data; repay zeroes two fields only.
	base, err := r.Apply(nil, takeRow(t, podA, 10, 0, 500, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	repay := dynRow("repay", podA, 20, 0, 600)
	repay.Debt, repay.Bond = sp("0"), sp("0")
	p, err := r.Apply(base, repay)
	if err != nil {
		t.Fatalf("repay: %v", err)
	}
	if p.Status == string(models.PositionResolved) {
		t.Errorf("status = resolved although collateral/bondRequirement/fixedLeg/surplus were never observed")
	}
	if p.Status != string(models.PositionActive) {
		t.Errorf("status = %q, want active (ts=600 <= maturity=2000)", p.Status)
	}

	// Explicit zeros everywhere -> resolved, even non-canonical "00".
	esc := dynRow("escape", podA, 30, 0, 700)
	esc.Collateral, esc.Debt, esc.Bond = sp("00"), sp("0"), sp("0")
	esc.BondRequirement, esc.FixedLeg, esc.Surplus = sp("0"), sp("00"), sp("0")
	p, err = r.Apply(p, esc)
	if err != nil {
		t.Fatalf("escape: %v", err)
	}
	if p.Status != string(models.PositionResolved) {
		t.Errorf("status = %q, want resolved (all balances are explicit zeros)", p.Status)
	}
}

func TestStatusBoundaries(t *testing.T) {
	r := NewReducer(true)
	p, err := r.Apply(nil, takeRow(t, podA, 1, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}

	steps := []struct {
		ts   int64
		want string
	}{
		{1999, string(models.PositionActive)},
		{2000, string(models.PositionActive)}, // maturity itself
		{2001, string(models.PositionOverdue)},
		{2100, string(models.PositionOverdue)}, // maturity + overduePeriod
		{2101, string(models.PositionLiquidatable)},
	}
	for _, s := range steps {
		ev := dynRow("accrue", podA, 100, 0, s.ts)
		ev.Debt = sp("1") // keep the balance set non-resolved
		p, err = r.Apply(p, ev)
		if err != nil {
			t.Fatalf("accrue@%d: %v", s.ts, err)
		}
		if p.Status != s.want {
			t.Errorf("ts=%d: status = %q, want %q", s.ts, p.Status, s.want)
		}
	}
}

func TestStatusGuardAfterDeadline(t *testing.T) {
	// maturity=2000, overdue=100 → deadline 2100; ts=2101 is past it.
	cases := []struct {
		name string
		mut  func(*models.EventRow)
		want string
	}{
		{
			name: "debt>0 → liquidatable",
			mut: func(ev *models.EventRow) {
				ev.Collateral, ev.Debt, ev.Bond = sp("5"), sp("1000"), sp("0")
				ev.BondRequirement, ev.FixedLeg, ev.Surplus = sp("0"), sp("0"), sp("0")
			},
			want: string(models.PositionLiquidatable),
		},
		{
			name: "все 4 guard-поля 0 (guard ложен) → overdue",
			mut: func(ev *models.EventRow) {
				ev.Collateral, ev.Debt, ev.Bond = sp("5"), sp("0"), sp("0")
				ev.BondRequirement, ev.FixedLeg, ev.Surplus = sp("0"), sp("0"), sp("0")
			},
			want: string(models.PositionOverdue),
		},
		{
			name: "surplus>0 → liquidatable",
			mut: func(ev *models.EventRow) {
				ev.Collateral, ev.Debt, ev.Bond = sp("5"), sp("0"), sp("0")
				ev.BondRequirement, ev.FixedLeg, ev.Surplus = sp("0"), sp("0"), sp("777")
			},
			want: string(models.PositionLiquidatable),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := NewReducer(true)
			p, err := r.Apply(nil, takeRow(t, podA, 1, 0, 100, nil))
			if err != nil {
				t.Fatalf("take: %v", err)
			}
			ev := dynRow("accrue", podA, 100, 0, 2101)
			tc.mut(&ev)
			p, err = r.Apply(p, ev)
			if err != nil {
				t.Fatalf("accrue@2101: %v", err)
			}
			if p.Status != tc.want {
				t.Errorf("status = %q, want %q", p.Status, tc.want)
			}
		})
	}
}

func TestSettleZeroesGuardTerms(t *testing.T) {
	r := NewReducer(true)
	p, err := r.Apply(nil, takeRow(t, podA, 1, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	// Accrue at ts=100 (before maturity=2000): debt=1000, fixedLeg=2662.
	acc := dynRow("accrue", podA, 10, 0, 100)
	acc.Debt, acc.FixedLeg = sp("1000"), sp("2662")
	p, err = r.Apply(p, acc)
	if err != nil {
		t.Fatalf("accrue: %v", err)
	}
	if p.Status != string(models.PositionActive) {
		t.Fatalf("status after accrue = %q, want active", p.Status)
	}

	// Repay at ts=2101 (past maturity+overdue=2100): settles the debt and
	// zeroes the guard terms → statusAt guard is false → overdue.
	rep := dynRow("repay", podA, 20, 0, 2101)
	rep.Payload = []byte(`{"caller":"0x1111111111111111111111111111111111111111","pod":"` + podA + `","repaid":"1000","badBond":"0"}`)
	p, err = r.Apply(p, rep)
	if err != nil {
		t.Fatalf("repay: %v", err)
	}
	if p.Debt != "0" {
		t.Errorf("debt after repay = %q, want 0", p.Debt)
	}
	if p.FixedLeg != "0" || p.BondRequirement != "0" || p.Surplus != "0" {
		t.Errorf("guard terms after repay = fixedLeg=%q bondReq=%q surplus=%q, want all 0",
			p.FixedLeg, p.BondRequirement, p.Surplus)
	}
	if p.Status != string(models.PositionOverdue) {
		t.Errorf("status = %q, want overdue (settled, guard false)", p.Status)
	}
}

func TestTakeBeyondMaturityStaysActive(t *testing.T) {
	r := NewReducer(true)
	p, err := r.Apply(nil, takeRow(t, podA, 1, 0, 3000, nil)) // ts > maturity+overdue
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	if p.Status != string(models.PositionActive) {
		t.Errorf("status = %q, want active (Take with unknown dynamic)", p.Status)
	}
}

func TestStrictAllowPreTakeOnlyForPreTakeKinds(t *testing.T) {
	r := NewReducer(true)
	r.AllowPreTake = true

	for _, kind := range []string{"supplycollateral", "supplybond"} {
		ev := dynRow(kind, podA, 5, 0, 100)
		if _, err := r.Apply(nil, ev); err != nil {
			t.Errorf("%s before Take must be allowed with AllowPreTake, got %v", kind, err)
		}
	}

	ev := dynRow("repay", podA, 6, 0, 100)
	if _, err := r.Apply(nil, ev); err == nil || !strings.Contains(err.Error(), "without a preceding Take") {
		t.Errorf("repay before Take must still be rejected, got %v", err)
	}
}

func TestTakePayloadPodMismatch(t *testing.T) {
	r := NewReducer(true)
	row := takeRow(t, podA, 1, 0, 100, func(a *TakeArgs) {
		a.Pod = addrFill('f')
	})
	row.Pod = podA // the log row keeps the real pod; only the payload differs
	_, err := r.Apply(nil, row)
	if err == nil || !strings.Contains(err.Error(), "Take payload pod") {
		t.Errorf("want payload/log pod mismatch, got %v", err)
	}
}

func TestTakeMalformedJSONPayload(t *testing.T) {
	r := NewReducer(true)
	row := takeRow(t, podA, 1, 0, 100, nil)
	row.Payload = []byte("{oops")
	_, err := r.Apply(nil, row)
	if err == nil || !strings.Contains(err.Error(), "payload unmarshal") {
		t.Errorf("want payload unmarshal error, got %v", err)
	}
}

func TestTakeInvalidFieldsListed(t *testing.T) {
	r := NewReducer(true)
	row := takeRow(t, podA, 1, 0, 100, func(a *TakeArgs) {
		a.Borrower = "xyz"  // not an address
		a.FixedRate = "1.5" // not an unsigned decimal
	})
	_, err := r.Apply(nil, row)
	if err == nil {
		t.Fatal("invalid Take fields accepted")
	}
	for _, want := range []string{"borrower", "fixedRate"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %q, want it to mention %q", err, want)
		}
	}
}

func TestStaticsLookupNilResult(t *testing.T) {
	r := NewReducer(true)
	r.StaticsLookup = func(string) (*TakeArgs, error) { return nil, nil }

	row := takeRow(t, podA, 1, 0, 100, nil)
	row.Payload = nil
	_, err := r.Apply(nil, row)
	if err == nil {
		t.Fatal("nil StaticsLookup result accepted")
	}
	if !strings.Contains(err.Error(), "StaticsLookup: nil result") {
		t.Errorf("err = %q, want it to report the nil lookup result", err)
	}
}

func TestStaticsLookupErrorPropagated(t *testing.T) {
	r := NewReducer(true)
	r.StaticsLookup = func(string) (*TakeArgs, error) { return nil, errors.New("boom") }

	row := takeRow(t, podA, 1, 0, 100, nil)
	row.Payload = nil
	_, err := r.Apply(nil, row)
	if err == nil || !strings.Contains(err.Error(), "StaticsLookup: boom") {
		t.Errorf("want lookup error in the aggregate, got %v", err)
	}
}

func TestStaticsLookupInvalidResult(t *testing.T) {
	r := NewReducer(true)
	r.StaticsLookup = func(pod string) (*TakeArgs, error) {
		a := defaultTakeArgs(pod)
		a.Solver = "not-an-address"
		return &a, nil
	}

	row := takeRow(t, podA, 1, 0, 100, nil)
	row.Payload = nil
	_, err := r.Apply(nil, row)
	if err == nil || !strings.Contains(err.Error(), "StaticsLookup:") ||
		!strings.Contains(err.Error(), "solver") {
		t.Errorf("want invalid lookup statics in the aggregate, got %v", err)
	}
}

func TestStaticsLookupFillsEmptyPod(t *testing.T) {
	r := NewReducer(true)
	r.StaticsLookup = func(pod string) (*TakeArgs, error) {
		a := defaultTakeArgs(pod)
		a.Pod = ""
		return &a, nil
	}

	row := takeRow(t, podA, 1, 0, 100, nil)
	row.Payload = nil
	p, err := r.Apply(nil, row)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if p.Pod != podA {
		t.Errorf("pod = %s, want %s (filled from the log row)", p.Pod, podA)
	}
}

func TestTakeNumericRangeChecks(t *testing.T) {
	tests := []struct {
		name string
		mut  func(*TakeArgs)
		want string
	}{
		{"maturity zero", func(a *TakeArgs) { a.Maturity = "0" }, "maturity must be > 0"},
		{"maturity out of int64", func(a *TakeArgs) { a.Maturity = "99999999999999999999999" }, "maturity: out of range"},
		{"duration zero", func(a *TakeArgs) { a.Duration = "0" }, "duration out of int32 range"},
		{"duration above int32", func(a *TakeArgs) { a.Duration = "2147483648" }, "duration out of int32 range"},
		{"overdue above int32", func(a *TakeArgs) { a.OverduePeriod = "2147483648" }, "overduePeriod out of int32 range"},
		{"duration not decimal", func(a *TakeArgs) { a.Duration = "10s" }, "duration"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := NewReducer(true)
			_, err := r.Apply(nil, takeRow(t, podA, 1, 0, 100, tc.mut))
			if err == nil {
				t.Fatal("invalid numeric field accepted")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %q, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestApplyDoesNotMutateInputState(t *testing.T) {
	r := NewReducer(true)
	state, err := r.Apply(nil, takeRow(t, podA, 10, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	state.VenueID = ip(3)
	state.VenueData = sp("0xbeef")
	before := *state

	ev := dynRow("refinance", podA, 20, 0, 200)
	ev.Debt = sp("42")
	ev.VenueID = ip(1)
	ev.Data = sp("0xfeed")
	next, err := r.Apply(state, ev)
	if err != nil {
		t.Fatalf("refinance: %v", err)
	}

	if !reflect.DeepEqual(*state, before) {
		t.Errorf("input state mutated:\nbefore: %+v\nafter:  %+v", before, *state)
	}
	if next == state {
		t.Error("Apply returned the input pointer instead of a copy")
	}
	// The overlay must allocate fresh pointers, not alias the input.
	if next.VenueID == state.VenueID {
		t.Error("result VenueID aliases the input state")
	}
}

func TestStubHealClonesPointers(t *testing.T) {
	r := NewReducer(true)
	r.AllowPreTake = true

	supply := dynRow("supplycollateral", podA, 5, 0, 100)
	supply.Collateral = sp("1000")
	supply.VenueID = ip(2)
	supply.Data = sp("0xcafe")
	stub, err := r.Apply(nil, supply)
	if err != nil {
		t.Fatalf("supply: %v", err)
	}

	healed, err := r.Apply(stub, takeRow(t, podA, 5, 1, 100, nil))
	if err != nil {
		t.Fatalf("heal take: %v", err)
	}
	if healed.VenueID == nil || *healed.VenueID != 2 {
		t.Fatalf("venueId not carried over: %v", healed.VenueID)
	}
	if healed.VenueID == stub.VenueID {
		t.Error("healed VenueID aliases the stub")
	}
	if healed.VenueData == stub.VenueData {
		t.Error("healed VenueData aliases the stub")
	}

	// Mutating the healed snapshot must not leak into the stub.
	*healed.VenueID = 9
	if *stub.VenueID != 2 {
		t.Errorf("stub VenueID changed to %d through the healed alias", *stub.VenueID)
	}
}

func TestDynamicEventIdempotent(t *testing.T) {
	r := NewReducer(true)
	base, err := r.Apply(nil, takeRow(t, podA, 10, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}

	ev := dynRow("refinance", podA, 30, 7, 300)
	ev.CollateralIndex, ev.DebtIndex = sp("11"), sp("12")
	ev.VenueID, ev.Data = ip(1), sp("0xdead")

	first, err := r.Apply(base, ev)
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := r.Apply(first, ev)
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Errorf("dynamic event not idempotent:\n%+v\n%+v", first, second)
	}
}

func TestAccrueAccumulatesDeltas(t *testing.T) {
	r := NewReducer(true)
	p, err := r.Apply(nil, takeRow(t, podA, 10, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}

	first := dynRow("accrue", podA, 30, 0, 300)
	first.FixedLeg, first.FloatingLeg, first.Surplus = sp("5"), sp("3"), sp("2")
	if p, err = r.Apply(p, first); err != nil {
		t.Fatalf("accrue #1: %v", err)
	}

	second := dynRow("accrue", podA, 40, 0, 400)
	second.FixedLeg, second.FloatingLeg, second.Surplus = sp("7"), sp("1"), sp("0")
	if p, err = r.Apply(p, second); err != nil {
		t.Fatalf("accrue #2: %v", err)
	}

	for _, tc := range []struct {
		name, got, want string
	}{
		{"fixedLeg", p.FixedLeg, "12"},      // 5 + 7
		{"floatingLeg", p.FloatingLeg, "4"}, // 3 + 1
		{"surplus", p.Surplus, "2"},         // 2 + 0
	} {
		if tc.got != tc.want {
			t.Errorf("%s after two accruals = %q, want %q", tc.name, tc.got, tc.want)
		}
	}
}

func TestOverlayPartialFieldsPreserved(t *testing.T) {
	r := NewReducer(true)
	base, err := r.Apply(nil, takeRow(t, podA, 10, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}

	supply := dynRow("supplycollateral", podA, 20, 0, 200)
	supply.Collateral, supply.Debt = sp("500"), sp("77")
	base, err = r.Apply(base, supply)
	if err != nil {
		t.Fatalf("supply: %v", err)
	}

	withdraw := dynRow("withdrawcollateral", podA, 30, 0, 300)
	withdraw.Collateral = sp("100") // only collateral changes
	p, err := r.Apply(base, withdraw)
	if err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	if p.Collateral != "100" {
		t.Errorf("collateral = %s, want 100", p.Collateral)
	}
	if p.Debt != "77" {
		t.Errorf("debt = %s, want 77 (must survive a partial overlay)", p.Debt)
	}
}

func TestKindIsTrimmedAndLowercased(t *testing.T) {
	r := NewReducer(true)
	base, err := r.Apply(nil, takeRow(t, podA, 10, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}

	ev := dynRow("  RePaY  ", podA, 20, 0, 200)
	ev.Debt = sp("0")
	p, err := r.Apply(base, ev)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if p.Debt != "0" {
		t.Errorf("debt = %s, want 0 (kind must be normalized before dispatch)", p.Debt)
	}
}

func TestNewReducerDefaults(t *testing.T) {
	r := NewReducer(true)
	if !r.strict {
		t.Error("strict = false, want true")
	}
	if r.AllowPreTake {
		t.Error("AllowPreTake = true by default, want false")
	}
	if r.StaticsLookup != nil {
		t.Error("StaticsLookup is set by default, want nil")
	}
}

func TestReduceChunkDoesNotMutatePrev(t *testing.T) {
	r := NewReducer(true)
	base, err := r.Apply(nil, takeRow(t, podA, 1, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	prev := map[string]models.PodUpsert{podA: *base}
	before := map[string]models.PodUpsert{podA: *base}

	repay := dynRow("repay", podA, 50, 0, 500)
	repay.Debt = sp("0")
	out, err := r.ReduceChunk(prev, []models.EventRow{repay})
	if err != nil {
		t.Fatalf("ReduceChunk: %v", err)
	}

	if !reflect.DeepEqual(prev, before) {
		t.Errorf("prev mutated:\nbefore: %+v\nafter:  %+v", before, prev)
	}
	if _, ok := out[podA]; !ok {
		t.Error("touched pod missing from the result")
	}
	if out[podA].Debt != "0" {
		t.Errorf("result debt = %q, want 0", out[podA].Debt)
	}
}

func TestReduceChunkOnlyReturnsTouchedPods(t *testing.T) {
	r := NewReducer(true)
	untouched, err := r.Apply(nil, takeRow(t, podA, 1, 0, 100, nil))
	if err != nil {
		t.Fatalf("take: %v", err)
	}
	prev := map[string]models.PodUpsert{podA: *untouched}

	podB := addrFill('b')
	events := []models.EventRow{
		takeRow(t, podB, 60, 0, 600, nil), // globally sorted stream
	}
	out, err := r.ReduceChunk(prev, events)
	if err != nil {
		t.Fatalf("ReduceChunk: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("touched = %d, want 1", len(out))
	}
	if _, ok := out[podB]; !ok {
		t.Errorf("result holds the wrong pod: %v", out)
	}
}

func TestReduceChunkInterleavedPods(t *testing.T) {
	r := NewReducer(true)
	podB := addrFill('b')
	events := []models.EventRow{
		takeRow(t, podA, 10, 0, 100, nil),
		takeRow(t, podB, 10, 1, 100, nil),
		dynRow("accrue", podA, 20, 0, 200),
		dynRow("accrue", podB, 21, 0, 210),
	}
	events[2].Debt = sp("1")
	events[3].Debt = sp("2")

	out, err := r.ReduceChunk(nil, events)
	if err != nil {
		t.Fatalf("ReduceChunk: %v", err)
	}
	if len(out) != 2 {
		t.Fatalf("touched = %d, want 2", len(out))
	}
	if out[podA].StateBlock != 20 || out[podB].StateBlock != 21 {
		t.Errorf("state blocks = %d/%d, want 20/21", out[podA].StateBlock, out[podB].StateBlock)
	}
}

func TestReduceChunkOrderIsGlobalAcrossPods(t *testing.T) {
	r := NewReducer(true)
	events := []models.EventRow{
		takeRow(t, podA, 10, 0, 100, nil),
		takeRow(t, addrFill('b'), 5, 0, 50, nil),
	}
	if _, err := r.ReduceChunk(nil, events); err == nil || !strings.Contains(err.Error(), "out of order") {
		t.Errorf("want cross-pod ordering error, got %v", err)
	}
}

func TestReduceChunkDuplicateEventAllowed(t *testing.T) {
	r := NewReducer(true)
	row := takeRow(t, podA, 10, 0, 100, nil)
	out, err := r.ReduceChunk(nil, []models.EventRow{row, row})
	if err != nil {
		t.Fatalf("duplicate delivery must be idempotent, got %v", err)
	}
	if len(out) != 1 {
		t.Errorf("touched = %d, want 1", len(out))
	}
}

func TestReduceChunkErrorIncludesPosition(t *testing.T) {
	r := NewReducer(true)
	events := []models.EventRow{
		takeRow(t, podA, 10, 0, 100, nil),
		dynRow("Swap", podA, 11, 3, 110),
	}
	_, err := r.ReduceChunk(nil, events)
	if err == nil {
		t.Fatal("ReduceChunk accepted an unknown kind")
	}
	for _, want := range []string{"Swap", "11/3", podA} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("err = %q, want it to contain %q", err, want)
		}
	}
}

func TestFolderInstancesIndependent(t *testing.T) {
	f1 := NewReducer(true).Folder()
	f2 := NewReducer(true).Folder()

	if _, err := f1(takeRow(t, podA, 10, 0, 100, nil)); err != nil {
		t.Fatalf("folder1 take: %v", err)
	}

	// folder2 has not seen the Take: strict mode must reject the dynamic event.
	ev := dynRow("repay", podA, 20, 0, 200)
	ev.Debt = sp("0")
	if _, err := f2(ev); err == nil || !strings.Contains(err.Error(), "without a preceding Take") {
		t.Errorf("folder2 must not see folder1 state, got %v", err)
	}

	// folder1 continues from its own state.
	if _, err := f1(ev); err != nil {
		t.Errorf("folder1 repay: %v", err)
	}
}

func testABI() []byte {
	return []byte(`[
	  {"type":"event","name":"Take","anonymous":false,"inputs":[
	    {"name":"pod","type":"address","indexed":false},
	    {"name":"borrower","type":"address","indexed":false},
	    {"name":"solver","type":"address","indexed":false},
	    {"name":"collateralToken","type":"address","indexed":false},
	    {"name":"debtToken","type":"address","indexed":false},
	    {"name":"maturity","type":"uint256","indexed":false},
	    {"name":"duration","type":"uint256","indexed":false},
	    {"name":"overduePeriod","type":"uint256","indexed":false},
	    {"name":"fixedRate","type":"uint256","indexed":false},
	    {"name":"overdueRate","type":"uint256","indexed":false},
	    {"name":"bondLltv","type":"uint256","indexed":false},
	    {"name":"fee","type":"uint256","indexed":false},
	    {"name":"venueBitmap","type":"uint256","indexed":false}
	  ]},
	  {"type":"event","name":"Accrue","anonymous":false,"inputs":[
	    {"name":"pod","type":"address","indexed":false},
	    {"name":"collateral","type":"uint256","indexed":false},
	    {"name":"debt","type":"uint256","indexed":false},
	    {"name":"bond","type":"uint256","indexed":false},
	    {"name":"bondRequirement","type":"uint256","indexed":false},
	    {"name":"collateralIndex","type":"uint256","indexed":false},
	    {"name":"debtIndex","type":"uint256","indexed":false},
	    {"name":"fixedLeg","type":"uint256","indexed":false},
	    {"name":"floatingLeg","type":"uint256","indexed":false},
	    {"name":"surplus","type":"uint256","indexed":false},
	    {"name":"venueId","type":"uint8","indexed":false},
	    {"name":"data","type":"bytes","indexed":false}
	  ]},
	  {"type":"event","name":"SupplyCollateral","anonymous":false,"inputs":[
	    {"name":"pod","type":"address","indexed":true},
	    {"name":"collateral","type":"uint256","indexed":false}
	  ]},
	  {"type":"event","name":"Ping","anonymous":false,"inputs":[
	    {"name":"nonce","type":"uint256","indexed":false}
	  ]}
	]`)
}

var irisAddr = common.HexToAddress("0x77310475712D7a127D694B3e9D186d9f4a423bd9")

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestDecoder(t *testing.T, ts TimestampSource, tweak ...func(*DecoderConfig)) (*Decoder, abi.ABI) {
	t.Helper()
	parsed, err := abi.JSON(bytes.NewReader(testABI()))
	if err != nil {
		t.Fatalf("parse test abi: %v", err)
	}
	cfg := DecoderConfig{
		ChainId: testChain,
		ABIJson: testABI(),
		Roles:   map[string]string{strings.ToLower(irisAddr.Hex()): RoleIris},
		Logger:  discardLogger(),
	}
	for _, tw := range tweak {
		tw(&cfg)
	}
	d, err := NewDecoder(cfg, ts)
	if err != nil {
		t.Fatalf("NewDecoder: %v", err)
	}
	return d, parsed
}

func makeLog(t *testing.T, ev abi.Event, addr common.Address, block uint64, index uint32, topics []common.Hash, packedArgs ...any) *types.Log {
	t.Helper()
	var data []byte
	if nonIdx := ev.Inputs.NonIndexed(); len(nonIdx) > 0 {
		b, err := nonIdx.Pack(packedArgs...)
		if err != nil {
			t.Fatalf("pack %s data: %v", ev.Name, err)
		}
		data = b
	}
	return &types.Log{
		Address:     addr,
		Topics:      topics,
		Data:        data,
		BlockNumber: block,
		BlockHash:   common.HexToHash("0xb1"),
		TxHash:      common.HexToHash("0xt1"),
		Index:       uint(index),
	}
}

func addrTopic(a common.Address) common.Hash { return common.BytesToHash(a.Bytes()) }

func TestDecodeTake(t *testing.T) {
	mem := NewMemTimestamps(map[uint64]int64{100: 1_700_000_000})
	d, parsed := newTestDecoder(t, mem)
	ev := parsed.Events["Take"]

	pod := common.HexToAddress(podA)
	lg := makeLog(t, ev, irisAddr, 100, 0, []common.Hash{ev.ID},
		pod,                              // pod
		common.HexToAddress(borrowerA),   // borrower
		common.HexToAddress(solverA),     // solver
		common.HexToAddress(collateralA), // collateralToken
		common.HexToAddress(debtTokA),    // debtToken
		big.NewInt(4_102_444_800),        // maturity (2100-01-01)
		big.NewInt(31_536_000),           // duration
		big.NewInt(86_400),               // overduePeriod
		big.NewInt(5e16),                 // fixedRate
		big.NewInt(1e17),                 // overdueRate
		big.NewInt(9e17),                 // bondLltv
		big.NewInt(1e16),                 // fee
		big.NewInt(7),                    // venueBitmap
	)

	rows, err := d.DecodeLogs(context.Background(), []*types.Log{lg})
	if err != nil {
		t.Fatalf("DecodeLogs: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	r := rows[0]

	if r.Kind != "Take" || r.Pod != podA || r.Emitter != RoleIris {
		t.Errorf("kind/pod/emitter: %q / %q / %q", r.Kind, r.Pod, r.Emitter)
	}
	if r.Timestamp != 1_700_000_000 || r.BlockNumber != 100 || r.LogIndex != 0 {
		t.Errorf("stamp: ts=%d block=%d idx=%d", r.Timestamp, r.BlockNumber, r.LogIndex)
	}
	if len(r.BlockHash) != 32 || len(r.TxHash) != 32 {
		t.Errorf("hashes: block=%d tx=%d", len(r.BlockHash), len(r.TxHash))
	}

	var take TakeArgs
	if err := json.Unmarshal(r.Payload, &take); err != nil {
		t.Fatalf("payload unmarshal: %v", err)
	}
	if take.Pod != podA || take.Borrower != borrowerA || take.Solver != solverA {
		t.Errorf("take addresses: %+v", take)
	}
	if take.CollateralToken != collateralA || take.DebtToken != debtTokA {
		t.Errorf("take tokens: %s / %s", take.CollateralToken, take.DebtToken)
	}
	if take.Maturity != "4102444800" || take.Duration != "31536000" || take.OverduePeriod != "86400" {
		t.Errorf("take time: %s / %s / %s", take.Maturity, take.Duration, take.OverduePeriod)
	}
	if take.BondLltv != "900000000000000000" || take.VenueBitmap != "7" {
		t.Errorf("take rates/bitmap: %+v", take)
	}
	if bad := validateTake(&take); len(bad) > 0 {
		t.Errorf("reducer.validateTake отклонил decode-payload: %v", bad)
	}
}

func TestDecodeAccrue(t *testing.T) {
	mem := NewMemTimestamps(map[uint64]int64{110: 1_700_000_600})
	d, parsed := newTestDecoder(t, mem)
	ev := parsed.Events["Accrue"]

	pod := common.HexToAddress(podA)
	lg := makeLog(t, ev, irisAddr, 110, 7, []common.Hash{ev.ID},
		pod,
		big.NewInt(100), // collateral
		big.NewInt(200), // debt
		big.NewInt(300), // bond
		big.NewInt(1),   // bondRequirement
		big.NewInt(10),  // collateralIndex
		big.NewInt(11),  // debtIndex
		big.NewInt(12),  // fixedLeg
		big.NewInt(13),  // floatingLeg
		big.NewInt(0),   // surplus
		uint8(2),        // venueId (uint8 -> uint8 in toGoType)
		[]byte{0xde, 0xad, 0xbe, 0xef},
	)

	rows, err := d.DecodeLogs(context.Background(), []*types.Log{lg})
	if err != nil {
		t.Fatalf("DecodeLogs: %v", err)
	}
	r := rows[0]

	wantStr := func(got *string, name, want string) {
		t.Helper()
		if got == nil || *got != want {
			t.Errorf("%s = %v, want %q", name, got, want)
		}
	}
	wantStr(r.Collateral, "collateral", "100")
	wantStr(r.Debt, "debt", "200")
	wantStr(r.Bond, "bond", "300")
	wantStr(r.BondRequirement, "bondRequirement", "1")
	wantStr(r.CollateralIndex, "collateralIndex", "10")
	wantStr(r.DebtIndex, "debtIndex", "11")
	wantStr(r.FixedLeg, "fixedLeg", "12")
	wantStr(r.FloatingLeg, "floatingLeg", "13")
	wantStr(r.Surplus, "surplus", "0")
	wantStr(r.Data, "data", "0xdeadbeef")

	if r.VenueID == nil || *r.VenueID != 2 {
		t.Errorf("venueId = %v, want 2", r.VenueID)
	}
	if r.Timestamp != 1_700_000_600 {
		t.Errorf("timestamp = %d", r.Timestamp)
	}
	if !bytes.Contains(r.Payload, []byte(`"debt":"200"`)) {
		t.Errorf("raw payload не отнормализован: %s", r.Payload)
	}
}

func TestDecodeIndexedPod(t *testing.T) {
	mem := NewMemTimestamps(map[uint64]int64{50: 1_700_000_100})
	d, parsed := newTestDecoder(t, mem)
	ev := parsed.Events["SupplyCollateral"]

	pod := common.HexToAddress(podA)
	lg := makeLog(t, ev, irisAddr, 50, 0,
		[]common.Hash{ev.ID, addrTopic(pod)}, // pod indexed
		big.NewInt(777),
	)

	rows, err := d.DecodeLogs(context.Background(), []*types.Log{lg})
	if err != nil {
		t.Fatalf("DecodeLogs: %v", err)
	}
	r := rows[0]
	if r.Pod != podA {
		t.Errorf("pod = %q, want %q (из topic1)", r.Pod, podA)
	}
	if r.Collateral == nil || *r.Collateral != "777" {
		t.Errorf("collateral = %v, want 777", r.Collateral)
	}
}

func TestDecodeUnknownTopicBecomesUnrouted(t *testing.T) {
	mem := NewMemTimestamps(map[uint64]int64{10: 1})
	d, _ := newTestDecoder(t, mem)

	lg := &types.Log{
		Address:     irisAddr,
		Topics:      []common.Hash{common.HexToHash("0xdead")},
		BlockNumber: 10,
		Index:       0,
		TxHash:      common.HexToHash("0xabc"),
		Data:        []byte{1, 2, 3},
	}
	rows, err := d.DecodeLogs(context.Background(), []*types.Log{lg})
	if err != nil {
		t.Fatalf("DecodeLogs: unknown topic0 must not fail the chunk, got %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1 unrouted row", len(rows))
	}
	r := rows[0]
	if r.Kind != KindUnrouted {
		t.Errorf("kind = %q, want %q", r.Kind, KindUnrouted)
	}
	if r.Topic0 != "0x000000000000000000000000000000000000000000000000000000000000dead" {
		t.Errorf("topic0 = %q, want the lowercase log topic0", r.Topic0)
	}
	if !strings.Contains(string(r.Payload), "0x010203") {
		t.Errorf("payload must keep the raw data, got %s", r.Payload)
	}
	if r.BlockNumber != 10 || r.LogIndex != 0 {
		t.Errorf("position = %d/%d, want 10/0", r.BlockNumber, r.LogIndex)
	}
}

func TestDecodeUnknownTopicSkipAlsoKeepsTheRow(t *testing.T) {
	mem := NewMemTimestamps(map[uint64]int64{10: 1})
	d, _ := newTestDecoder(t, mem, func(c *DecoderConfig) { c.Unknown = UnknownSkip })

	lg := &types.Log{
		Address:     irisAddr,
		Topics:      []common.Hash{common.HexToHash("0xdead")},
		BlockNumber: 10,
		Index:       0,
	}
	rows, err := d.DecodeLogs(context.Background(), []*types.Log{lg})
	if err != nil {
		t.Fatalf("DecodeLogs: %v", err)
	}
	if len(rows) != 1 || rows[0].Kind != KindUnrouted {
		t.Fatalf("rows = %d (kind %q), want one unrouted row", len(rows), rows[0].Kind)
	}
}

func TestDecodePodlessEventAllowlisted(t *testing.T) {
	mem := NewMemTimestamps(map[uint64]int64{10: 1})
	d, parsed := newTestDecoder(t, mem)
	ev := parsed.Events["Ping"]

	lg := makeLog(t, ev, irisAddr, 10, 0, []common.Hash{ev.ID}, big.NewInt(1))
	rows, err := d.DecodeLogs(context.Background(), []*types.Log{lg})
	if err != nil {
		t.Fatalf("DecodeLogs: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(rows))
	}
	if rows[0].Pod != "" {
		t.Errorf("pod = %q, want empty (pod-less allowlisted event)", rows[0].Pod)
	}
	podRows, protocol := FilterPodEvents(rows)
	if len(podRows) != 0 || len(protocol) != 1 {
		t.Errorf("FilterPodEvents = (%d, %d), want (0, 1): pod-less событие не про поды",
			len(podRows), len(protocol))
	}
}

func TestDecodePodlessAllowlistBeatsAssumeEmitter(t *testing.T) {
	mem := NewMemTimestamps(map[uint64]int64{10: 1})
	unknownEmitter := common.HexToAddress("0x1111111111111111111111111111111111111111")
	d, parsed := newTestDecoder(t, mem, func(c *DecoderConfig) {
		c.AssumeEmitterPod = true
	})
	ev := parsed.Events["Ping"]

	lg := makeLog(t, ev, unknownEmitter, 10, 0, []common.Hash{ev.ID}, big.NewInt(1))
	rows, err := d.DecodeLogs(context.Background(), []*types.Log{lg})
	if err != nil {
		t.Fatalf("DecodeLogs: %v", err)
	}
	if rows[0].Pod != "" {
		t.Errorf("pod = %q, want empty: allowlist beats AssumeEmitterPod", rows[0].Pod)
	}
}

func TestDecodeMissingTimestamp(t *testing.T) {
	mem := NewMemTimestamps(map[uint64]int64{})
	d, parsed := newTestDecoder(t, mem)
	ev := parsed.Events["Ping"]

	lg := makeLog(t, ev, irisAddr, 10, 0, []common.Hash{ev.ID}, big.NewInt(1))
	_, err := d.DecodeLogs(context.Background(), []*types.Log{lg})
	if err == nil || !strings.Contains(err.Error(), "timestamp") {
		t.Errorf("want timestamp error, got %v", err)
	}
}

func TestDecodeRemovedLogRejected(t *testing.T) {
	mem := NewMemTimestamps(map[uint64]int64{10: 1})
	d, parsed := newTestDecoder(t, mem)
	ev := parsed.Events["Ping"]

	lg := makeLog(t, ev, irisAddr, 10, 0, []common.Hash{ev.ID}, big.NewInt(1))
	lg.Removed = true
	_, err := d.DecodeLogs(context.Background(), []*types.Log{lg})
	if err == nil || !strings.Contains(err.Error(), "removed") {
		t.Errorf("want removed error, got %v", err)
	}
}

func TestDecodeSortsRows(t *testing.T) {
	mem := NewMemTimestamps(map[uint64]int64{20: 2, 10: 1})
	d, parsed := newTestDecoder(t, mem)
	ev := parsed.Events["Ping"]

	// intentionally out of order: block 20 first, then block 10
	lg20 := makeLog(t, ev, irisAddr, 20, 0, []common.Hash{ev.ID}, big.NewInt(2))
	lg10 := makeLog(t, ev, irisAddr, 10, 5, []common.Hash{ev.ID}, big.NewInt(1))

	rows, err := d.DecodeLogs(context.Background(), []*types.Log{lg20, lg10})
	if err != nil {
		t.Fatalf("DecodeLogs: %v", err)
	}
	if len(rows) != 2 || rows[0].BlockNumber != 10 || rows[1].BlockNumber != 20 {
		t.Errorf("order: %d, %d — want 10, 20", rows[0].BlockNumber, rows[1].BlockNumber)
	}
}

func TestDecodeThenReduce(t *testing.T) {
	mem := NewMemTimestamps(map[uint64]int64{
		100: 1_700_000_000, // Take
		110: 1_700_000_600, // Accrue
	})
	d, parsed := newTestDecoder(t, mem)

	pod := common.HexToAddress(podA)
	takeEv := parsed.Events["Take"]
	takeLog := makeLog(t, takeEv, irisAddr, 100, 0, []common.Hash{takeEv.ID},
		pod,
		common.HexToAddress(borrowerA),
		common.HexToAddress(solverA),
		common.HexToAddress(collateralA),
		common.HexToAddress(debtTokA),
		big.NewInt(4_102_444_800), // maturity 2100-01-01 > ts -> active
		big.NewInt(31_536_000),
		big.NewInt(86_400),
		big.NewInt(5e16),
		big.NewInt(1e17),
		big.NewInt(9e17),
		big.NewInt(1e16),
		big.NewInt(7),
	)

	accrueEv := parsed.Events["Accrue"]
	accrueLog := makeLog(t, accrueEv, irisAddr, 110, 3, []common.Hash{accrueEv.ID},
		pod,
		big.NewInt(1000), big.NewInt(500), big.NewInt(250), big.NewInt(1),
		big.NewInt(10), big.NewInt(11), big.NewInt(12), big.NewInt(13), big.NewInt(0),
		uint8(0),
		[]byte{0x01},
	)

	rows, err := d.DecodeLogs(context.Background(), []*types.Log{takeLog, accrueLog})
	if err != nil {
		t.Fatalf("DecodeLogs: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}

	r := NewReducer(true)
	state, err := r.Apply(nil, rows[0]) // Take
	if err != nil {
		t.Fatalf("reduce take: %v", err)
	}
	if state.Borrower != borrowerA || state.Maturity != 4_102_444_800 || state.OpenedBlock != 100 {
		t.Errorf("statics from decode-payload: %+v", state)
	}
	if state.Status != string(models.PositionActive) {
		t.Errorf("status = %q, want active", state.Status)
	}

	state, err = r.Apply(state, rows[1]) // Accrue
	if err != nil {
		t.Fatalf("reduce accrue: %v", err)
	}
	if state.Debt != "500" || state.Bond != "250" || state.Collateral != "1000" {
		t.Errorf("dynamics: %+v", state)
	}
	if state.StateBlock != 110 || state.LastUpdate != 1_700_000_600 {
		t.Errorf("state block/ts: %d / %d", state.StateBlock, state.LastUpdate)
	}
	if state.Borrower != borrowerA {
		t.Errorf("statics damaged: %q", state.Borrower)
	}

	pods := CollectPods(rows)
	if len(pods) != 1 || pods[0] != podA {
		t.Errorf("CollectPods = %v, want [%s]", pods, podA)
	}
}

func TestDecodeThenReduceChunk(t *testing.T) {
	mem := NewMemTimestamps(map[uint64]int64{100: 1_700_000_000})
	d, parsed := newTestDecoder(t, mem)

	pod := common.HexToAddress(podA)
	takeEv := parsed.Events["Take"]
	takeLog := makeLog(t, takeEv, irisAddr, 100, 0, []common.Hash{takeEv.ID},
		pod,
		common.HexToAddress(borrowerA),
		common.HexToAddress(solverA),
		common.HexToAddress(collateralA),
		common.HexToAddress(debtTokA),
		big.NewInt(4_102_444_800), big.NewInt(31_536_000), big.NewInt(86_400),
		big.NewInt(5e16), big.NewInt(1e17), big.NewInt(9e17), big.NewInt(1e16), big.NewInt(7),
	)

	rows, err := d.DecodeLogs(context.Background(), []*types.Log{takeLog})
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	// prev from the DB: the pod does not exist yet
	prev := map[string]models.PodUpsert{}
	out, err := NewReducer(true).ReduceChunk(prev, rows)
	if err != nil {
		t.Fatalf("ReduceChunk: %v", err)
	}
	if len(out) != 1 {
		t.Fatalf("touched = %d, want 1", len(out))
	}
	if out[podA].Borrower != borrowerA {
		t.Errorf("upsert: %+v", out[podA])
	}
}

func TestRepayDeltaDebt(t *testing.T) {
	var buf bytes.Buffer
	r := NewReducer(true)
	r.Logger = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))

	state := models.PodUpsert{ChainID: testChain, Pod: podA, Debt: "1000", OpenedBlock: 10}
	ev := func(repaid string) models.EventRow {
		return models.EventRow{
			ChainID: testChain, BlockNumber: 11, LogIndex: 0,
			BlockHash: make([]byte, 32), TxHash: make([]byte, 32),
			Emitter: "iris", Pod: podA, Kind: "Repay", Timestamp: 100,
			Payload: []byte(`{"caller":"0x1111111111111111111111111111111111111111","pod":"` +
				podA + `","repaid":"` + repaid + `","badBond":"0"}`),
		}
	}

	next, err := r.Apply(&state, ev("400"))
	if err != nil {
		t.Fatalf("Apply repaid=400: %v", err)
	}
	if next.Debt != "600" {
		t.Errorf("debt = %q, want 600", next.Debt)
	}
	if state.Debt != "1000" {
		t.Errorf("input state mutated: debt = %q", state.Debt)
	}

	clamped, err := r.Apply(&state, ev("1500"))
	if err != nil {
		t.Fatalf("Apply repaid=1500: %v", err)
	}
	if clamped.Debt != "0" {
		t.Errorf("debt = %q, want 0 (clamped)", clamped.Debt)
	}
	if !strings.Contains(buf.String(), "clamping to zero") {
		t.Errorf("WARN not logged, buffer: %q", buf.String())
	}

	if _, err := r.Apply(&state, ev("-5")); err == nil || !strings.Contains(err.Error(), "unsigned") {
		t.Errorf("want negative delta error, got %v", err)
	}
}

func TestDeltaEvents(t *testing.T) {
	base := func() models.PodUpsert {
		return models.PodUpsert{
			ChainID: testChain, Pod: podA,
			Debt: "1000", Collateral: "500", Bond: "200",
			OpenedBlock: 10,
		}
	}
	cases := []struct {
		name, kind, payload string
		wantDebt            string
		wantColl            string
		wantBond            string
	}{
		{"supply+", "SupplyCollateral", `{"amount":"30"}`, "1000", "530", "200"},
		{"withdraw-", "WithdrawCollateral", `{"amount":"30"}`, "1000", "470", "200"},
		{"supplybond+", "SupplyBond", `{"amount":"40"}`, "1000", "500", "240"},
		{"withdrawbond-", "WithdrawBond", `{"amount":"50"}`, "1000", "500", "150"},
		{"liquidate2deltas", "Liquidate", `{"repaid":"400","seized":"100"}`, "600", "400", "200"},
		{"repay", "Repay", `{"repaid":"400"}`, "600", "500", "200"},
		{"missingArg", "WithdrawBond", `{"receiver":"0x1111111111111111111111111111111111111111"}`, "1000", "500", "200"},
		{"emptyPayload", "SupplyCollateral", "", "1000", "500", "200"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := NewReducer(true)
			st := base()
			ev := dynRow(tc.kind, podA, 11, 0, 100)
			if tc.payload != "" {
				ev.Payload = []byte(tc.payload)
			}
			next, err := r.Apply(&st, ev)
			if err != nil {
				t.Fatalf("Apply %s: %v", tc.kind, err)
			}
			if next.Debt != tc.wantDebt || next.Collateral != tc.wantColl || next.Bond != tc.wantBond {
				t.Errorf("got debt=%s coll=%s bond=%s, want %s/%s/%s",
					next.Debt, next.Collateral, next.Bond, tc.wantDebt, tc.wantColl, tc.wantBond)
			}
			if st.Debt != "1000" || st.Collateral != "500" || st.Bond != "200" {
				t.Errorf("input state mutated: %+v", st)
			}
		})
	}
}

func TestDeltaClampAndNegative(t *testing.T) {
	var buf bytes.Buffer
	r := NewReducer(true)
	r.Logger = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))

	st := models.PodUpsert{ChainID: testChain, Pod: podA, Collateral: "100", OpenedBlock: 10}
	ev := dynRow("WithdrawCollateral", podA, 11, 0, 100)
	ev.Payload = []byte(`{"amount":"150"}`)
	next, err := r.Apply(&st, ev)
	if err != nil {
		t.Fatalf("Apply clamp: %v", err)
	}
	if next.Collateral != "0" {
		t.Errorf("collateral = %q, want 0 (clamped)", next.Collateral)
	}
	if !strings.Contains(buf.String(), "clamping to zero") {
		t.Errorf("WARN not logged: %q", buf.String())
	}

	evNeg := dynRow("SupplyBond", podA, 12, 0, 110)
	evNeg.Payload = []byte(`{"amount":"-5"}`)
	if _, err := r.Apply(&st, evNeg); err == nil || !strings.Contains(err.Error(), "unsigned") {
		t.Errorf("want negative delta error, got %v", err)
	}
}

func TestFolderMatchesReduceChunkOnDeltaChain(t *testing.T) {
	take := takeRow(t, podA, 10, 0, 100, nil)

	supply := dynRow("SupplyCollateral", podA, 11, 0, 110)
	supply.Payload = []byte(`{"amount":"30"}`)
	supply.Debt = sp("500")
	supply.Bond = sp("100")

	repay := dynRow("Repay", podA, 12, 0, 120)
	repay.Payload = []byte(`{"repaid":"200"}`)

	withdraw := dynRow("WithdrawBond", podA, 13, 0, 130)
	withdraw.Payload = []byte(`{"amount":"30"}`)

	rows := []models.EventRow{take, supply, repay, withdraw}

	chunkReducer := NewReducer(true)
	touched, err := chunkReducer.ReduceChunk(map[string]models.PodUpsert{}, rows)
	if err != nil {
		t.Fatalf("ReduceChunk: %v", err)
	}
	folder := NewReducer(true).Folder()
	var last *models.PodUpsert
	for _, ev := range rows {
		if last, err = folder(ev); err != nil {
			t.Fatalf("folder %s: %v", ev.Kind, err)
		}
	}

	got, ok := touched[podA]
	if !ok {
		t.Fatalf("pod %s not touched", podA)
	}
	if !reflect.DeepEqual(got, *last) {
		t.Errorf("ReduceChunk vs Folder mismatch:\n chunk:  %+v\n folder: %+v", got, *last)
	}
	if got.Collateral != "30" || got.Debt != "300" || got.Bond != "70" {
		t.Errorf("state = coll=%s debt=%s bond=%s, want 30/300/70",
			got.Collateral, got.Debt, got.Bond)
	}
}
