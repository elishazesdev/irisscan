package venue

import (
	"strings"
	"testing"

	"github.com/elishazesdev/irisscan/internal/config"

	"github.com/ethereum/go-ethereum/common"
)

func TestAdapterABIFileIsTheSingleVenueRegistry(t *testing.T) {
	cases := []struct {
		venue string
		want  string
	}{
		{"aave_v3", "AaveV3Adapter.abi.json"},
		{"sparklend", "AaveV3Adapter.abi.json"}, // shares the Aave adapter
		{"morpho_blue", "MorphoBlueAdapter.abi.json"},
	}
	for _, tc := range cases {
		got, err := AdapterABIFile(tc.venue)
		if err != nil {
			t.Errorf("AdapterABIFile(%q): %v", tc.venue, err)
			continue
		}
		if got != tc.want {
			t.Errorf("AdapterABIFile(%q) = %q, want %q", tc.venue, got, tc.want)
		}
	}
}

func TestAdapterABIFileUnknownVenue(t *testing.T) {
	if _, err := AdapterABIFile("no_such_venue"); err == nil {
		t.Fatal("AdapterABIFile(unknown) = nil error, want a failure naming the venue")
	} else if !strings.Contains(err.Error(), "no_such_venue") {
		t.Errorf("error must name the venue: %v", err)
	}
}

func TestAdapterABIName(t *testing.T) {
	cases := map[string]string{
		"aave_v3":   "AaveV3Adapter.abi.json",
		"my_venue":  "MyVenueAdapter.abi.json",
		"sparklend": "SparklendAdapter.abi.json",
		"":          "Adapter.abi.json",
	}
	for in, want := range cases {
		if got := adapterABIName(in); got != want {
			t.Errorf("adapterABIName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewRegistry(t *testing.T) {
	reg := testRegistry(t)

	if len(reg.All()) != 2 {
		t.Fatalf("All() = %d venues, want 2", len(reg.All()))
	}
	for _, id := range []uint8{0, 2} {
		if _, ok := reg.ByID(id); !ok {
			t.Errorf("ByID(%d) not found", id)
		}
	}
	if _, ok := reg.ByID(7); ok {
		t.Error("ByID(7) must miss: no such venue is configured")
	}

	// The Iris/Blm ABIs come from the registry, so no call site loads them.
	for _, m := range []string{"getPosition", "getLoan", "accrueLegsView"} {
		if _, ok := reg.IrisABI().Methods[m]; !ok {
			t.Errorf("Iris ABI misses %s", m)
		}
	}
	for _, m := range []string{"slope", "intercept"} {
		if _, ok := reg.BlmABI().Methods[m]; !ok {
			t.Errorf("Blm ABI misses %s", m)
		}
	}
	// The adapter ABI is the one the venue name selected.
	if _, ok := reg.All()[1].ABI.Methods["indices"]; !ok {
		t.Error("morpho adapter ABI misses indices")
	}
}

func TestNewRegistryRejectsBadConfig(t *testing.T) {
	cases := []struct {
		name   string
		venues []config.VenueConfig
		want   string
	}{
		{
			name:   "duplicate id",
			venues: []config.VenueConfig{{ID: 1, Name: "aave_v3", Adapter: testAaveAdapter}, {ID: 1, Name: "morpho_blue", Adapter: testMorphoAddr}},
			want:   "configured twice",
		},
		{
			name:   "empty adapter address",
			venues: []config.VenueConfig{{ID: 1, Name: "aave_v3"}},
			want:   "adapter address is empty",
		},
		{
			name:   "unknown venue name",
			venues: []config.VenueConfig{{ID: 1, Name: "no_such_venue", Adapter: testAaveAdapter}},
			want:   "no adapter ABI",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := NewRegistry(tc.venues)
			if err == nil {
				t.Fatal("NewRegistry = nil error, want a failure")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q, want it to contain %q", err, tc.want)
			}
		})
	}
}

func TestVenueOf(t *testing.T) {
	reg := testRegistry(t)

	row := testWorkerRow()
	v, err := reg.VenueOf(row)
	if err != nil {
		t.Fatalf("VenueOf: %v", err)
	}
	if v.ID != 0 || v.Adapter.String() != common.HexToAddress(testAaveAdapter).String() {
		t.Errorf("venue = %+v, want id 0 / %s", v, testAaveAdapter)
	}

	row.VenueID = nil
	if _, err := reg.VenueOf(row); err == nil || !strings.Contains(err.Error(), "venue_id is empty") {
		t.Errorf("nil venue_id: err = %v, want 'venue_id is empty'", err)
	}

	id := int16(9)
	row.VenueID = &id
	if _, err := reg.VenueOf(row); err == nil || !strings.Contains(err.Error(), "not in the config") {
		t.Errorf("unknown venue id: err = %v, want 'not in the config'", err)
	}
}
