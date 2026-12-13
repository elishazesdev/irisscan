package api

import (
	"strings"
	"testing"
)

// TestIndex27RendersTheRatio: a venue index is pinned to 1e27 by both
// adapters, so the readable form is the ratio — never the 28-digit integer.
func TestIndex27RendersTheRatio(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"1178154633091623675788661474", "1.178154"},
		{"1000000000000000000000000000", "1"},
		{"1010000000000000000000000000", "1.01"},
		{"500000000000000000000000000", "0.5"},
		{"0", "0"},
		{"", "—"},
		{"  ", "—"},
	} {
		if got := index27(tc.in); got != tc.want {
			t.Errorf("index27(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// TestShortRefElidesTheTxHash: the idempotency key is ~95 characters; only the
// 66-hex tx hash is elided, everything else stays readable.
func TestShortRefElidesTheTxHash(t *testing.T) {
	full := "1:iris:0x" + strings.Repeat("ab", 32) + ":263:take:collateral"
	got := shortRef(full)

	if !strings.Contains(got, "…") {
		t.Fatalf("shortRef(%q) = %q, want an elision", full, got)
	}
	if len(got) >= len(full)-20 {
		t.Fatalf("shortRef(%q) = %q, barely shorter than the original", full, got)
	}
	for _, want := range []string{"1:iris:", ":263:take:collateral"} {
		if !strings.Contains(got, want) {
			t.Errorf("shortRef lost %q: %s", want, got)
		}
	}

	// A key without a hash is cut in the middle instead of being mangled.
	long := strings.Repeat("x", 80)
	if got := shortRef(long); !strings.Contains(got, "…") || len(got) >= len(long) {
		t.Errorf("shortRef(%q) = %q, want a middle elision", long, got)
	}
	if got := shortRef(""); got != "—" {
		t.Errorf("shortRef(\"\") = %q, want —", got)
	}
}
