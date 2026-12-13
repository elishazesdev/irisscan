package indexer

import (
	"bytes"
	"context"
	"log/slog"
	"math/big"
	"strings"
	"testing"

	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/elishazesdev/irisscan/internal/provider/venue"

	"github.com/elishazesdev/irisscan/internal/calc"
	"github.com/elishazesdev/irisscan/internal/provider/multicall"

	"github.com/elishazesdev/irisscan/internal/config"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

type mockHealthStore struct {
	pods []models.PodUpsert
	rows []models.PodHealth

	venue   []models.VenueStateLatest
	markets []models.MarketRegistry
}

func (s *mockHealthStore) AllNonResolved(context.Context, int32) ([]models.PodUpsert, error) {
	return s.pods, nil
}

func (s *mockHealthStore) UpsertPodHealth(_ context.Context, rows []models.PodHealth) error {
	s.rows = append(s.rows, rows...)
	return nil
}

func (s *mockHealthStore) UpsertVenueState(_ context.Context, rows []models.VenueStateLatest) error {
	s.venue = append(s.venue, rows...)
	return nil
}

func (s *mockHealthStore) UpsertMarketRegistry(_ context.Context, rows []models.MarketRegistry) error {
	s.markets = append(s.markets, rows...)
	return nil
}

func (s *mockHealthStore) PrunePodHealth(context.Context, int) (int64, error) {
	return 0, nil
}

type mockHealthSource struct {
	m   map[string]bool
	err error
}

func (s *mockHealthSource) VenueLiquidatedByPod(context.Context) (map[string]bool, error) {
	return s.m, s.err
}

type mockHeaders struct{ hdr *types.Header }

func (m mockHeaders) HeaderByNumber(context.Context, *big.Int) (*types.Header, error) {
	return m.hdr, nil
}

type posTuple struct {
	Collateral      *big.Int
	Debt            *big.Int
	Bond            *big.Int
	BondRequirement *big.Int
	CollateralIndex *big.Int
	DebtIndex       *big.Int
	FixedLeg        *big.Int
	FloatingLeg     *big.Int
	Surplus         *big.Int
	LastUpdate      uint32
	VenueId         uint8
	Data            []byte
}

type loanTuple struct {
	Borrower        common.Address
	Solver          common.Address
	CollateralToken common.Address
	DebtToken       common.Address
	VenueBitmap     *big.Int
	Maturity        uint32
	OverduePeriod   uint32
	FixedRate       uint16
	OverdueRate     uint16
	BondLltv        uint16
	Fee             uint16
}

type mockRunner struct {
	irisABI, adapterABI, blmABI abi.ABI
	failPods                    map[string]bool
	posByPod                    map[string]posTuple
	loanByPod                   map[string]loanTuple
	cIdx, dIdx                  *big.Int
	fixed, floating, surplus    *big.Int
	price, lltv, slope, interc  *big.Int
	venueColl, venueDebt        *big.Int
}

func newMockRunner(t *testing.T) *mockRunner {
	t.Helper()
	read := func(name string) abi.ABI {
		a, err := venue.LoadABI(name)
		if err != nil {
			t.Fatalf("load %s: %v", name, err)
		}
		return a
	}
	one := func(s string) *big.Int { v, _ := new(big.Int).SetString(s, 10); return v }
	return &mockRunner{
		irisABI:    read("Iris.abi.json"),
		adapterABI: read("AaveV3Adapter.abi.json"),
		blmABI:     read("Blm.abi.json"),
		failPods:   map[string]bool{},
		posByPod:   map[string]posTuple{},
		loanByPod:  map[string]loanTuple{},
		cIdx:       one("1000000000000000000000000000"),
		dIdx:       one("1261242132424340767506249358"),
		fixed:      big.NewInt(3744),
		floating:   big.NewInt(3077),
		surplus:    big.NewInt(0),
		price:      one("596846746164415026339007556563822770688"),
		lltv:       big.NewInt(850000000000000000),
		slope:      big.NewInt(83460000000000),
		interc:     big.NewInt(0),
		venueColl:  one("10387800251301314835"),
		venueDebt:  one("9618259301"),
	}
}

func (m *mockRunner) Aggregate3(_ context.Context, calls []multicall.Call, _ *big.Int) ([]multicall.Result, error) {
	out := make([]multicall.Result, len(calls))
	for i, c := range calls {
		if len(c.CallData) < 4 {
			out[i] = multicall.Result{Success: false}
			continue
		}
		sel := c.CallData[:4]
		podKey := func() string {
			return strings.ToLower(common.BytesToAddress(c.CallData[4:36]).Hex())
		}
		switch {
		case bytes.Equal(sel, m.irisABI.Methods["getPosition"].ID):
			if m.failPods[podKey()] {
				out[i] = multicall.Result{Success: false}
				continue
			}
			packed, err := m.irisABI.Methods["getPosition"].Outputs.Pack(m.posByPod[podKey()])
			out[i] = multicall.Result{Success: err == nil, Data: packed}
		case bytes.Equal(sel, m.irisABI.Methods["getLoan"].ID):
			if m.failPods[podKey()] {
				out[i] = multicall.Result{Success: false}
				continue
			}
			packed, err := m.irisABI.Methods["getLoan"].Outputs.Pack(m.loanByPod[podKey()])
			out[i] = multicall.Result{Success: err == nil, Data: packed}
		case bytes.Equal(sel, m.irisABI.Methods["accrueLegsView"].ID):
			if m.failPods[podKey()] {
				out[i] = multicall.Result{Success: false}
				continue
			}
			packed, err := m.irisABI.Methods["accrueLegsView"].Outputs.Pack(m.cIdx, m.dIdx, m.fixed, m.floating, m.surplus)
			out[i] = multicall.Result{Success: err == nil, Data: packed}
		case bytes.Equal(sel, m.adapterABI.Methods["indices"].ID):
			packed, err := m.adapterABI.Methods["indices"].Outputs.Pack(m.cIdx, m.dIdx)
			out[i] = multicall.Result{Success: err == nil, Data: packed}
		case bytes.Equal(sel, m.adapterABI.Methods["price"].ID):
			packed, err := m.adapterABI.Methods["price"].Outputs.Pack(m.price)
			out[i] = multicall.Result{Success: err == nil, Data: packed}
		case bytes.Equal(sel, m.adapterABI.Methods["lltv"].ID):
			packed, err := m.adapterABI.Methods["lltv"].Outputs.Pack(m.lltv)
			out[i] = multicall.Result{Success: err == nil, Data: packed}
		case bytes.Equal(sel, m.adapterABI.Methods["positionAssets"].ID):
			packed, err := m.adapterABI.Methods["positionAssets"].Outputs.Pack(m.venueColl, m.venueDebt)
			out[i] = multicall.Result{Success: err == nil, Data: packed}
		case bytes.Equal(sel, m.blmABI.Methods["slope"].ID):
			packed, err := m.blmABI.Methods["slope"].Outputs.Pack(m.slope)
			out[i] = multicall.Result{Success: err == nil, Data: packed}
		case bytes.Equal(sel, m.blmABI.Methods["intercept"].ID):
			packed, err := m.blmABI.Methods["intercept"].Outputs.Pack(m.interc)
			out[i] = multicall.Result{Success: err == nil, Data: packed}
		default:
			out[i] = multicall.Result{Success: false}
		}
	}
	return out, nil
}

const (
	workerPodA = "0xaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	workerPodB = "0xbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func workerVenueID(v int16) *int16 { return &v }

func testWorkerPod(pod string, venueID int16) models.PodUpsert {
	return models.PodUpsert{
		ChainID: 1, Pod: pod,
		CollateralToken: "0xdddddddddddddddddddddddddddddddddddddddd",
		DebtToken:       "0xeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee",
		VenueID:         workerVenueID(venueID),
		Status:          "active",
	}
}

func newTestWorker(t *testing.T, store HealthStore, runner CallRunner, source HealthSource, buf *strings.Builder) *Worker {
	t.Helper()
	// The registry is the production path: it resolves the venue id to the
	// adapter address + ABI and owns the Iris/Blm ABIs.
	reg, err := venue.NewRegistry([]config.VenueConfig{{
		ID:      0,
		Name:    "aave_v3",
		Adapter: "0xe6bb75633eeb251c44569fc8cad3916f5F2cEC2A",
		Market:  "0x87870Bca3F3fD6335C3F4ce8a392D693B3fD4E9F",
	}})
	if err != nil {
		t.Fatalf("venue.NewRegistry: %v", err)
	}
	w, err := NewWorker(WorkerConfig{
		ChainID: 1,
		Iris:    common.HexToAddress("0x77310475712D7a127D694B3e9D186d9f4a423bd9"),
		Blm:     common.HexToAddress("0xB0ffB27D9D7f160d588c669329F807e58aDd4eeF"),
		Venues:  reg,
	}, store, runner,
		mockHeaders{hdr: &types.Header{Number: big.NewInt(1000), Time: 1700000000}},
		source,
		slog.New(slog.NewTextHandler(bufWriter{buf}, nil)))
	if err != nil {
		t.Fatalf("NewWorker: %v", err)
	}
	return w
}

type bufWriter struct {
	b *strings.Builder
}

func (w bufWriter) Write(p []byte) (int, error) {
	return w.b.Write(p)
}

func TestSplitBatches(t *testing.T) {
	mk := func(n int) []models.PodUpsert {
		out := make([]models.PodUpsert, n)
		for i := range out {
			out[i] = models.PodUpsert{Pod: "pod"}
		}
		return out
	}
	cases := []struct {
		n, size int
		want    []int
	}{
		{45, 20, []int{20, 20, 5}},
		{40, 20, []int{20, 20}},
		{7, 20, []int{7}},
		{0, 20, nil},
		{45, 0, []int{20, 20, 5}}, // size<=0 → default 20
	}
	for _, tc := range cases {
		got := splitBatches(mk(tc.n), tc.size)
		if len(got) != len(tc.want) {
			t.Errorf("split(%d, %d) = %d batches, want %d", tc.n, tc.size, len(got), len(tc.want))
			continue
		}
		for i, b := range got {
			if len(b) != tc.want[i] {
				t.Errorf("split(%d, %d)[%d] = %d, want %d", tc.n, tc.size, i, len(b), tc.want[i])
			}
		}
	}
}

func healthyPos(lastUpdate uint32) posTuple {
	return posTuple{
		Collateral: big.NewInt(28305), Debt: big.NewInt(3850000), Bond: big.NewInt(28918),
		BondRequirement: big.NewInt(28918),
		CollateralIndex: mustInt("1000000000000000000000000000"),
		DebtIndex:       mustInt("1261242132424340767506249358"),
		FixedLeg:        big.NewInt(3744), FloatingLeg: big.NewInt(3077), Surplus: big.NewInt(0),
		LastUpdate: lastUpdate, VenueId: 0,
	}
}

func mustInt(s string) *big.Int {
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		panic(s)
	}
	return v
}

func loanFuture() loanTuple {
	return loanTuple{
		Maturity: 2000000000, OverduePeriod: 100,
		FixedRate: 500, OverdueRate: 1000, BondLltv: 9000, Fee: 10,
		VenueBitmap: big.NewInt(7),
	}
}

func loanPast() loanTuple {
	l := loanFuture()
	l.Maturity = 100
	return l
}

func TestWorkerCycleDegradedGraphQL(t *testing.T) {
	var logBuf strings.Builder
	store := &mockHealthStore{pods: []models.PodUpsert{testWorkerPod(workerPodA, 0)}}
	runner := newMockRunner(t)
	runner.posByPod[workerPodA] = healthyPos(1699999999)
	runner.loanByPod[workerPodA] = loanFuture()

	w := newTestWorker(t, store, runner,
		&mockHealthSource{err: context.DeadlineExceeded}, &logBuf)

	if err := w.cycle(context.Background()); err != nil {
		t.Fatalf("cycle: %v", err)
	}
	if !strings.Contains(logBuf.String(), "degraded") {
		t.Errorf("нет WARN о degraded-режиме: %s", logBuf.String())
	}
	if len(store.rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(store.rows))
	}
	row := store.rows[0]
	if row.VenueLiquidated != nil {
		t.Errorf("venue_liquidated = %v, want NULL (unknown)", *row.VenueLiquidated)
	}
	if row.Candidate {
		t.Errorf("candidate = true (reasons %v), want false: venue-причина не сработала при unknown", row.CandidateReasons)
	}
	for _, r := range row.CandidateReasons {
		if r == calc.ReasonVenueLiquidated {
			t.Errorf("venue_liquidated причина сработала при unknown: %v", row.CandidateReasons)
		}
	}
	if row.BondHealthFactor != nil {
		t.Errorf("bond_health_factor = %v, want NULL (+Inf/NoDrawdown кейс)", *row.BondHealthFactor)
	}
	if row.BlockNumber != 1000 {
		t.Errorf("block_number = %d, want 1000", row.BlockNumber)
	}
}

func TestWorkerCycleOnePodFailDoesNotKillBatch(t *testing.T) {
	var logBuf strings.Builder
	store := &mockHealthStore{pods: []models.PodUpsert{
		testWorkerPod(workerPodA, 0),
		testWorkerPod(workerPodB, 0),
	}}
	runner := newMockRunner(t)
	runner.failPods[workerPodA] = true
	runner.posByPod[workerPodB] = healthyPos(1699999999)
	runner.loanByPod[workerPodB] = loanPast()

	w := newTestWorker(t, store, runner,
		&mockHealthSource{m: map[string]bool{workerPodB: true}}, &logBuf)

	if err := w.cycle(context.Background()); err != nil {
		t.Fatalf("cycle: %v", err)
	}
	log := logBuf.String()
	if !strings.Contains(log, "view call reverted") {
		t.Errorf("expected WARN revert: %s", log)
	}

	if !strings.Contains(log, "failed_calls=3") {
		t.Errorf("should contains failed_calls=3: %s", log)
	}
	if !strings.Contains(log, "pods_checked=2") {
		t.Errorf("should contains pods_checked=2: %s", log)
	}

	if len(store.rows) != 1 {
		t.Fatalf("rows = %d, want 1 (pod B only)", len(store.rows))
	}
	row := store.rows[0]
	if row.Pod != workerPodB {
		t.Errorf("row pod = %s, want %s", row.Pod, workerPodB)
	}
	if !row.Candidate {
		t.Fatalf("pod B: candidate = false, want true")
	}
	wantReasons := []string{calc.ReasonPastLiquidatable, calc.ReasonVenueLiquidated}
	if len(row.CandidateReasons) != 2 ||
		row.CandidateReasons[0] != wantReasons[0] || row.CandidateReasons[1] != wantReasons[1] {
		t.Errorf("reasons = %v, want %v", row.CandidateReasons, wantReasons)
	}
	if row.VenueLiquidated == nil || !*row.VenueLiquidated {
		t.Errorf("venue_liquidated = %v, want true", row.VenueLiquidated)
	}
	if !strings.Contains(log, "liquidation candidate") {
		t.Errorf("structured-log candidate expected: %s", log)
	}
}

func TestWorkerRunStopsOnCtx(t *testing.T) {
	var logBuf strings.Builder
	store := &mockHealthStore{}
	w := newTestWorker(t, store, newMockRunner(t), &mockHealthSource{}, &logBuf)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := w.Run(ctx); err != nil {
		t.Fatalf("Run(cancelled) = %v, want nil (graceful)", err)
	}
}
