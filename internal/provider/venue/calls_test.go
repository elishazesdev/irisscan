package venue

import (
	"bytes"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestPodViewCallsPacksTheDocumentedList(t *testing.T) {
	reg := testRegistry(t)
	ven, ok := reg.ByID(0)
	if !ok {
		t.Fatal("venue 0 missing")
	}
	irisAddr := common.HexToAddress(testIrisAddr)
	state := testWorkerRow()
	pod := common.HexToAddress(state.Pod)

	calls, err := reg.PodViewCalls(irisAddr, ven, PodStateFromRow(state, ven))
	if err != nil {
		t.Fatalf("PodViewCalls: %v", err)
	}
	if len(calls) != len(PodViewLabels) {
		t.Fatalf("packed %d calls, want %d", len(calls), len(PodViewLabels))
	}

	irisABI, adapterABI := reg.IrisABI(), ven.ABI
	expect := []struct {
		label  string
		target common.Address
		method string
		isIris bool
	}{
		{"Iris.getPosition", irisAddr, "getPosition", true},
		{"Iris.getLoan", irisAddr, "getLoan", true},
		{"Iris.accrueLegsView", irisAddr, "accrueLegsView", true},
		{"adapter.indices", ven.Adapter, "indices", false},
		{"adapter.price", ven.Adapter, "price", false},
		{"adapter.lltv", ven.Adapter, "lltv", false},
	}
	for i, e := range expect {
		c := calls[i]
		if PodViewLabels[i] != e.label {
			t.Errorf("call %d label = %q, want %q", i, PodViewLabels[i], e.label)
		}
		if c.Target != e.target {
			t.Errorf("call %d (%s) target = %s, want %s", i, e.label, c.Target, e.target)
		}
		if !c.AllowFailure {
			t.Errorf("call %d (%s) AllowFailure = false, want true", i, e.label)
		}
		a := adapterABI
		if e.isIris {
			a = irisABI
		}
		m, ok := a.Methods[e.method]
		if !ok {
			t.Fatalf("%s ABI misses %s", e.label, e.method)
		}
		if !bytes.Equal(c.CallData[:4], m.ID) {
			t.Errorf("call %d (%s) selector = %x, want %x", i, e.label, c.CallData[:4], m.ID)
		}
		// The three Iris calls are keyed by the pod address.
		if e.isIris && !bytes.Equal(c.CallData[4+12:4+32], pod.Bytes()) {
			t.Errorf("call %d (%s) does not target pod %s", i, e.label, pod)
		}
	}
}

func TestVenueCallsIdenticalForSameMarket(t *testing.T) {
	reg := testRegistry(t)
	ven, _ := reg.ByID(0)

	a, err := reg.VenueCalls(ven, testPodState("0xaaa", testCollToken, testDebtToken, testVenueDataHex))
	if err != nil {
		t.Fatalf("VenueCalls: %v", err)
	}
	b, err := reg.VenueCalls(ven, testPodState("0xbbb", testCollToken, testDebtToken, testVenueDataHex))
	if err != nil {
		t.Fatalf("VenueCalls: %v", err)
	}
	if len(a) != 3 || len(b) != 3 {
		t.Fatalf("packed %d and %d calls, want 3 and 3", len(a), len(b))
	}
	for i := range a {
		if dedupKey(a[i]) != dedupKey(b[i]) {
			t.Errorf("call %d differs between two pods of the same market", i)
		}
		if !a[i].AllowFailure {
			t.Errorf("call %d AllowFailure = false, want true", i)
		}
	}

	// a different venueData (another Morpho market) must NOT collide.
	c, err := reg.VenueCalls(ven, testPodState("0xccc", testCollToken, testDebtToken, "0x02"))
	if err != nil {
		t.Fatalf("VenueCalls: %v", err)
	}
	if dedupKey(c[0]) == dedupKey(a[0]) {
		t.Error("two markets of one venue must produce different calldata")
	}
}

func TestBlmCallsPacksSlopeThenIntercept(t *testing.T) {
	reg := testRegistry(t)
	blm := common.HexToAddress(testBlmAddr)
	debt := common.HexToAddress(testDebtToken)

	calls, err := reg.BlmCalls(blm, debt)
	if err != nil {
		t.Fatalf("BlmCalls: %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("packed %d calls, want 2", len(calls))
	}
	for i, label := range BlmLabels {
		m, ok := reg.BlmABI().Methods[label[len("Blm."):]]
		if !ok {
			t.Fatalf("Blm ABI misses %s", label)
		}
		if !bytes.Equal(calls[i].CallData[:4], m.ID) {
			t.Errorf("call %d selector = %x, want %x (%s)", i, calls[i].CallData[:4], m.ID, label)
		}
		if calls[i].Target != blm {
			t.Errorf("call %d target = %s, want %s", i, calls[i].Target, blm)
		}
		if !calls[i].AllowFailure {
			t.Errorf("call %d AllowFailure = false, want true", i)
		}
	}
}

func TestAllCallLabelsIsPodViewPlusBlm(t *testing.T) {
	all := AllCallLabels()
	if len(all) != len(PodViewLabels)+len(BlmLabels) {
		t.Fatalf("AllCallLabels() = %d labels, want %d", len(all), len(PodViewLabels)+len(BlmLabels))
	}
	for i, l := range PodViewLabels {
		if all[i] != l {
			t.Errorf("label %d = %q, want %q", i, all[i], l)
		}
	}
	for i, l := range BlmLabels {
		if all[len(PodViewLabels)+i] != l {
			t.Errorf("label %d = %q, want %q", len(PodViewLabels)+i, all[i], l)
		}
	}
}

func TestPodStateFromRowDecodesVenueData(t *testing.T) {
	reg := testRegistry(t)
	ven, _ := reg.ByID(0)

	row := testWorkerRow()
	state := PodStateFromRow(row, ven)
	if state.VenueID != 0 {
		t.Errorf("VenueID = %d, want 0 (the resolved venue)", state.VenueID)
	}
	if got := common.Bytes2Hex(state.VenueData); got != "0000000000000000000000000000000000000000000000000000000000000001" {
		t.Errorf("VenueData = %x, want the decoded column", state.VenueData)
	}

	row.VenueData = nil
	if got := PodStateFromRow(row, ven).VenueData; got != nil {
		t.Errorf("VenueData = %x, want nil for an empty column", got)
	}
	empty := ""
	row.VenueData = &empty
	if got := PodStateFromRow(row, ven).VenueData; got != nil {
		t.Errorf("VenueData = %x, want nil for an empty string", got)
	}
}
