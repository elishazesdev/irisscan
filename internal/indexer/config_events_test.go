package indexer

import (
	"context"
	"errors"
	"math/big"
	"testing"

	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/elishazesdev/irisscan/internal/provider/venue"
)

func TestFeeAtOrdersByBlockThenLogIndex(t *testing.T) {
	store := &fakeStore{feeEras: []models.FeeEra{
		{ChainID: 1, EffectiveFromBlock: 100, EffectiveFromLogIndex: 0, FeeBP: 1000},
		{ChainID: 1, EffectiveFromBlock: 100, EffectiveFromLogIndex: 5, FeeBP: 2000},
		{ChainID: 1, EffectiveFromBlock: 200, EffectiveFromLogIndex: 0, FeeBP: 500},
	}}

	cases := []struct {
		name     string
		block    int64
		logIndex int32
		wantBP   int32
		wantOK   bool
	}{
		{"before the first era", 99, 999, 0, false},
		{"same block, earlier log", 100, 3, 1000, true},
		{"same block, exactly the era", 100, 0, 1000, true},
		{"same block, after the second setFee", 100, 7, 2000, true},
		{"later block wins over logIndex", 150, 0, 2000, true},
		{"last era", 250, 0, 500, true},
	}
	for _, c := range cases {
		era, ok, err := store.FeeAt(context.Background(), 1, c.block, c.logIndex)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if ok != c.wantOK {
			t.Errorf("%s: ok = %v, want %v", c.name, ok, c.wantOK)
		}
		if ok && era.FeeBP != c.wantBP {
			t.Errorf("%s: fee_bp = %d, want %d", c.name, era.FeeBP, c.wantBP)
		}
	}
}

func TestTakeFeeComesFromFeeErasNotSubgraph(t *testing.T) {
	r := NewReducer(true)
	r.FeeLookup = func(models.EventRow) (string, error) {
		return "100000000000000000", nil // 10% in WAD, from fee_eras
	}
	lookupCalled := false
	r.StaticsLookup = func(pod string) (*TakeArgs, error) {
		lookupCalled = true
		a := defaultTakeArgs(pod)
		a.Borrower = "0x9999999999999999999999999999999999999999" // would betray the fallback
		return &a, nil
	}

	row := takeRow(t, podA, 100, 3, 500, func(a *TakeArgs) { a.Fee = "" })
	pod, err := r.Apply(nil, row)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if lookupCalled {
		t.Error("StaticsLookup was called although fee_eras covered the Take")
	}
	if pod.Fee != "100000000000000000" {
		t.Errorf("fee = %q, want the fee_eras value", pod.Fee)
	}
	if pod.FeeSource != models.FeeSourceEvent {
		t.Errorf("fee_source = %q, want %q", pod.FeeSource, models.FeeSourceEvent)
	}
	if pod.Borrower != borrowerA {
		t.Errorf("borrower = %q, want the EVENT value %q", pod.Borrower, borrowerA)
	}
}

func TestTakeFeeFallsBackToSubgraph(t *testing.T) {
	r := NewReducer(true)
	r.FeeLookup = func(models.EventRow) (string, error) { return "", errors.New("no fee era") }
	r.StaticsLookup = func(pod string) (*TakeArgs, error) {
		a := defaultTakeArgs(pod)
		a.Fee = "20000000000000000" // 2% from the subgraph
		return &a, nil
	}

	row := takeRow(t, podA, 100, 3, 500, func(a *TakeArgs) { a.Fee = "" })
	pod, err := r.Apply(nil, row)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if pod.FeeSource != models.FeeSourceSubgraph {
		t.Errorf("fee_source = %q, want %q", pod.FeeSource, models.FeeSourceSubgraph)
	}
	if pod.Fee != "20000000000000000" {
		t.Errorf("fee = %q, want the subgraph fallback", pod.Fee)
	}
}

func TestRouteEventsSplitsBuckets(t *testing.T) {
	podEv := models.EventRow{Kind: "Take", Pod: podA}
	claim := models.EventRow{Kind: "Claim", Pod: ""}
	setFee := models.EventRow{Kind: "SetFee", Pod: "", Topic0: "0x00172ddf"}
	enableData := models.EventRow{Kind: "EnableData", Pod: ""}
	unknown := models.EventRow{Kind: KindUnrouted, Pod: "", Topic0: "0xdead"}

	pod, config, unrouted := RouteEvents([]models.EventRow{podEv, claim, setFee, enableData, unknown})
	if len(pod) != 2 {
		t.Errorf("pod bucket = %d rows, want 2 (Take + Claim)", len(pod))
	}
	if len(config) != 2 {
		t.Errorf("config bucket = %d rows, want 2 (SetFee + EnableData)", len(config))
	}
	if len(unrouted) != 1 || unrouted[0].Topic0 != "0xdead" {
		t.Errorf("unrouted bucket = %+v, want the unknown topic0 row", unrouted)
	}
	if !IsConfigEventKind("SetFee") || IsConfigEventKind("Take") {
		t.Error("IsConfigEventKind must know the configuration vocabulary only")
	}
}

func TestResolveLltvPrefersMarketDataAndFlagsMismatch(t *testing.T) {
	adapter := big.NewInt(860000000000000000)
	same := venue.MarketInfo{Lltv: strPtr("860000000000000000")}
	diff := venue.MarketInfo{Lltv: strPtr("850000000000000000")}
	none := venue.MarketInfo{}

	got, src, mismatch := resolveLltv(same, adapter)
	if got.String() != "860000000000000000" || src != models.LltvSourceMarketData || mismatch {
		t.Errorf("match case: %s/%s/mismatch=%v", got, src, mismatch)
	}

	got, src, mismatch = resolveLltv(diff, adapter)
	if got.String() != "850000000000000000" || src != models.LltvSourceMarketData || !mismatch {
		t.Errorf("mismatch case: %s/%s/mismatch=%v, want market_data + mismatch", got, src, mismatch)
	}

	got, src, mismatch = resolveLltv(none, adapter)
	if got.Cmp(adapter) != 0 || src != models.LltvSourceAdapterCall || mismatch {
		t.Errorf("adapter case: %s/%s/mismatch=%v, want adapter_call", got, src, mismatch)
	}

	// No market data and no adapter answer → nothing was read, so nothing may
	// be reported as a value.
	if got, _, _ := resolveLltv(none, nil); got != nil {
		t.Errorf("no source at all = %s, want nil", got)
	}
}
