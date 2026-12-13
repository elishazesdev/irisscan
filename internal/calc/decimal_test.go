package calc

import (
	"testing"
)

func TestFormatUnits_Basic(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		decimals int
		want     string
	}{
		{"USDC 6 decimals - basic", "3850000", 6, "3.85"},
		{"USDC 6 decimals - whole", "1000000", 6, "1"},
		{"USDC 6 decimals - small", "100000", 6, "0.1"},
		{"USDC 6 decimals - zero", "0", 6, "0"},
		{"WETH 18 decimals - whole", "1000000000000000000", 18, "1"},
		{"WETH 18 decimals - half", "500000000000000000", 18, "0.5"},
		{"WETH 18 decimals - small", "100000000000000000", 18, "0.1"},
		{"WBTC 8 decimals", "100000000", 8, "1"},
		{"WBTC 8 decimals - fraction", "38500000", 8, "0.385"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FormatUnits(tc.raw, tc.decimals)
			if got != tc.want {
				t.Errorf("FormatUnits(%q, %d) = %q, want %q", tc.raw, tc.decimals, got, tc.want)
			}
		})
	}
}

func TestFormatUnits_Negative(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		decimals int
		want     string
	}{
		{"negative USDC", "-3850000", 6, "-3.85"},
		{"negative WETH", "-1000000000000000000", 18, "-1"},
		{"negative small", "-100000", 6, "-0.1"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FormatUnits(tc.raw, tc.decimals)
			if got != tc.want {
				t.Errorf("FormatUnits(%q, %d) = %q, want %q", tc.raw, tc.decimals, got, tc.want)
			}
		})
	}
}

func TestFormatUnits_EdgeCases(t *testing.T) {
	tests := []struct {
		name     string
		raw      string
		decimals int
		want     string
	}{
		{"decimals=0 returns raw", "1234567", 0, "1234567"},
		{"decimals=negative returns raw", "1234567", -1, "1234567"},
		{"leading zeros in raw", "0001234567", 6, "1.234567"},
		{"raw shorter than decimals", "123", 6, "0.000123"},
		{"raw exactly decimals", "1000000", 6, "1"},
		{"all zeros", "000000", 6, "0"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FormatUnits(tc.raw, tc.decimals)
			if got != tc.want {
				t.Errorf("FormatUnits(%q, %d) = %q, want %q", tc.raw, tc.decimals, got, tc.want)
			}
		})
	}
}

func TestAbbreviate_Basic(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"thousands", "1234", "1.23K"},
		{"thousands round", "1500", "1.5K"},
		{"millions", "1500000", "1.5M"},
		{"millions exact", "1000000", "1M"},
		{"billions", "2500000000", "2.5B"},
		{"trillions", "1000000000000", "1T"},
		{"small no suffix", "999", "999"},
		{"exactly 1000", "1000", "1K"},
		{"exactly 1000000", "1000000", "1M"},
		{"exactly 1000000000", "1000000000", "1B"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Abbreviate(tc.raw)
			if got != tc.want {
				t.Errorf("Abbreviate(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestAbbreviate_Negative(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"negative thousands", "-1234", "-1.23K"},
		{"negative millions", "-1500000", "-1.5M"},
		{"negative billions", "-2500000000", "-2.5B"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Abbreviate(tc.raw)
			if got != tc.want {
				t.Errorf("Abbreviate(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestAbbreviate_EdgeCases(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"zero", "0", "0"},
		{"leading zeros", "0001234", "1.23K"},
		{"just under thousand", "999", "999"},
		{"just over thousand", "1001", "1K"},
		{"many digits", "123456789012345", "123T"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Abbreviate(tc.raw)
			if got != tc.want {
				t.Errorf("Abbreviate(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}

func TestAbbreviate_Precision(t *testing.T) {
	// Test that we get 3 significant digits of precision
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{"123456 -> 123K", "123456", "123K"},
		{"1234567 -> 1.23M", "1234567", "1.23M"},
		{"12345678 -> 12.3M", "12345678", "12.3M"},
		{"123456789 -> 123M", "123456789", "123M"},
		{"1234567890 -> 1.23B", "1234567890", "1.23B"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := Abbreviate(tc.raw)
			if got != tc.want {
				t.Errorf("Abbreviate(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}
