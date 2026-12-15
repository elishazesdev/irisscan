package calc

import "testing"

func TestFormatUnitsShort(t *testing.T) {
	cases := []struct {
		raw      string
		decimals int
		unit     string
		want     string
	}{
		{"507901673231880", 18, "wstETH", "0.00050790"},
		{"50081836", 18, "wstETH", "50 081 836 wei"},
		{"10387800250000000000", 18, "wstETH", "10.3878"},
		{"3008", 8, "WBTC", "0.00003008"},
		{"9611550000", 6, "USDC", "9611.55"},
	}
	for _, tc := range cases {
		if got := FormatUnitsShort(tc.raw, tc.decimals); got != tc.want {
			t.Errorf("FormatUnitsShort(%q, %d) /* %s */ = %q, want %q",
				tc.raw, tc.decimals, tc.unit, got, tc.want)
		}
	}
}

func TestFormatUnitsShortCapsLength(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		decimals int
	}{
		{"10904372962979734152", 18}, // 10.904372962979734152 → 11 chars
		{"507901673231880", 18},
		{"50081836", 18},
		{"10387800250000000000", 18},
		{"3008", 8},
		{"9611550000", 6},
		{"72196196", 6},
		{"1301314835", 18},
		{"123456789012345", 1},
	} {
		got := FormatUnitsShort(tc.raw, tc.decimals)
		if len(got) > 20 {
			t.Errorf("FormatUnitsShort(%q, %d) = %q is %d chars, want <= 20",
				tc.raw, tc.decimals, got, len(got))
		}
	}
}

func TestFormatUnitsShortEdgeCases(t *testing.T) {
	for _, tc := range []struct {
		raw      string
		decimals int
		want     string
	}{
		{"", 18, ""},                 // nothing in, nothing out
		{"0", 6, "0 wei"},            // zero is reported as the raw value, not as 0
		{"1", 0, "1"},                // no division → no cap
		{"-1000000", 6, "-1"},        // sign survives
		{"0000", 6, "0 wei"},         // leading zeros collapse
		{"1000000", 6, "1"},          // whole number stays whole
		{"72196196", 6, "72.196196"}, // exactly at the budget → untouched
	} {
		if got := FormatUnitsShort(tc.raw, tc.decimals); got != tc.want {
			t.Errorf("FormatUnitsShort(%q, %d) = %q, want %q", tc.raw, tc.decimals, got, tc.want)
		}
	}
}

func TestFormatUnitsKeepsFullPrecision(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		dec  int
		want string
	}{
		{"1301314835", 18, "0.000000001301314835"},
		{"623822299", 18, "0.000000000623822299"},
		{"9611550000", 6, "9611.55"},
		{"10387800250000000000", 18, "10.38780025"},
	} {
		if got := FormatUnits(tc.raw, tc.dec); got != tc.want {
			t.Errorf("FormatUnits(%q, %d) = %q, want %q", tc.raw, tc.dec, got, tc.want)
		}
	}
}
