package calc

import (
	"math"
	"math/big"
	"math/rand"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// TestWadToPercent_Valid checks well-known conversions with hand-computed
// expectations. Since WadToPercent rounds exactly once (Rat -> float64) and
// Go rounds float constants to the nearest float64 as well, exact equality
// (==) is expected here; no epsilon is needed.
func TestWadToPercent_Valid(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want float64
	}{
		{"zero", "0", 0},
		{"negative zero", "-0", 0}, // -0 == 0 in Go float comparison
		{"explicit plus sign", "+10000000000000000", 1},
		{"leading zeros", "0001000000000000000000", 100},

		{"1e18 is 100%", "1000000000000000000", 100},
		{"1.5e18 is 150%", "1500000000000000000", 150},
		{"1e20 is 10000%", "100000000000000000000", 10000},
		{"5e16 is 5%", "50000000000000000", 5},
		{"1e16 is 1%", "10000000000000000", 1},
		{"1e15 is 0.1%", "1000000000000000", 0.1},

		{"negative 1%", "-10000000000000000", -1},
		{"negative 100%", "-1000000000000000000", -100},

		// Smallest non-zero WAD unit (1 wei) is 1e-16 percent.
		{"1 wei", "1", 1e-16},
		{"-1 wei", "-1", -1e-16},

		// 18 significant digits: would be at risk with 64-bit big.Float
		// mantissas combined with a second rounding step.
		{"many digits", "123456789012345678", 12.3456789012345678},

		// 2^53+1 is not representable as float64; the quotient must still be
		// the nearest float64 to the exact rational value.
		{"above 2^53", "9007199254740993", 0.9007199254740993},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := WadToPercent(tc.in)
			if err != nil {
				t.Fatalf("WadToPercent(%q) unexpected error: %v", tc.in, err)
			}
			if got != tc.want {
				t.Errorf("WadToPercent(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

// TestWadToPercent_Invalid ensures malformed input yields an error and a
// zero value (never a silently "valid" 0%).
func TestWadToPercent_Invalid(t *testing.T) {
	tests := []struct {
		name string
		in   string
	}{
		{"empty", ""},
		{"only sign plus", "+"},
		{"only sign minus", "-"},
		{"letters", "abc"},
		{"decimal point", "1.5"},
		{"trailing dot", "1."},
		{"scientific notation", "1e18"},
		{"hex", "0x10"},
		{"leading space", " 1"},
		{"trailing space", "1 "},
		{"newline", "1\n"},
		{"double minus", "--1"},
		{"sign in the middle", "1-1"},
		{"underscore separator", "1_000"},
		{"comma separator", "1,000"},
		{"Inf", "Inf"},
		{"+Inf", "+Inf"},
		{"NaN", "NaN"},
		{"unicode digits", "١٢٣"}, // Arabic-Indic digits must not be accepted
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := WadToPercent(tc.in)
			if err == nil {
				t.Fatalf("WadToPercent(%q) = %v, want error", tc.in, got)
			}
			if got != 0 {
				t.Errorf("WadToPercent(%q) returned %v alongside an error, want 0", tc.in, got)
			}
		})
	}
}

// TestWadToPercent_Uint256Max verifies that the largest uint256 (a realistic
// upper bound for on-chain values) converts without precision loss in the
// parsing step.
func TestWadToPercent_Uint256Max(t *testing.T) {
	max := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	in := max.String()

	got, err := WadToPercent(in)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Oracle: decimal string shifted by 16 places, correctly rounded by strconv.
	want, perr := strconv.ParseFloat(in+"e-16", 64)
	if perr != nil {
		t.Fatalf("oracle failed: %v", perr)
	}
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}

	// Sanity check on the magnitude: (2^256-1)/1e16 ≈ 1.1579e61.
	if got < 1.157e61 || got > 1.158e61 {
		t.Errorf("magnitude out of expected range: %v", got)
	}
}

// TestWadToPercent_Int256Min checks the most negative int256 (signed WAD
// values are common for PnL, funding rates, etc.).
func TestWadToPercent_Int256Min(t *testing.T) {
	min := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 255))
	in := min.String()

	got, err := WadToPercent(in)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want, perr := strconv.ParseFloat(in+"e-16", 64)
	if perr != nil {
		t.Fatalf("oracle failed: %v", perr)
	}
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
	if got >= 0 {
		t.Errorf("expected a negative result, got %v", got)
	}
}

// TestWadToPercent_Overflow checks that values whose percentage does not fit
// into float64 produce an error instead of returning ±Inf.
func TestWadToPercent_Overflow(t *testing.T) {
	// 1 followed by 400 zeros: ~1e400 / 1e16 = 1e384 > math.MaxFloat64 (~1.8e308).
	huge := "1" + strings.Repeat("0", 400)

	for _, in := range []string{huge, "-" + huge} {
		got, err := WadToPercent(in)
		if err == nil {
			t.Errorf("WadToPercent(1e400 variant) = %v, want error", got)
			continue
		}
		if got != 0 || math.IsInf(got, 0) {
			t.Errorf("expected 0 alongside error, got %v", got)
		}
	}
}

// TestWadToPercent_RandomAgainstOracle compares the implementation with the
// strconv-based oracle on many random integers of different sizes and signs.
// A fixed seed keeps the test deterministic.
func TestWadToPercent_RandomAgainstOracle(t *testing.T) {
	rng := rand.New(rand.NewSource(42))

	for i := 0; i < 5000; i++ {
		// Random bit length between 1 and 256, random sign.
		bits := rng.Intn(256) + 1
		n := new(big.Int).Rand(rng, new(big.Int).Lsh(big.NewInt(1), uint(bits)))
		if rng.Intn(2) == 0 {
			n.Neg(n)
		}
		in := n.String()

		got, err := WadToPercent(in)
		if err != nil {
			t.Fatalf("WadToPercent(%q) unexpected error: %v", in, err)
		}
		want, perr := strconv.ParseFloat(in+"e-16", 64)
		if perr != nil {
			t.Fatalf("oracle failed for %q: %v", in, perr)
		}
		if got != want {
			t.Fatalf("WadToPercent(%q) = %v, want %v", in, got, want)
		}
	}
}

// TestWadToPercent_Monotonic checks a basic property: converting a larger WAD
// value never yields a smaller percentage.
func TestWadToPercent_Monotonic(t *testing.T) {
	values := []string{
		"-1000000000000000000", "-1", "0", "1",
		"9007199254740993", "10000000000000000",
		"1000000000000000000", "100000000000000000000000000",
	}

	prev := math.Inf(-1)
	for _, in := range values {
		got, err := WadToPercent(in)
		if err != nil {
			t.Fatalf("WadToPercent(%q) unexpected error: %v", in, err)
		}
		if got < prev {
			t.Errorf("not monotonic at %q: %v < %v", in, got, prev)
		}
		prev = got
	}
}

// TestWadToPercent_DoesNotMutateDivisor guards the shared package-level
// divisor: callers must never be able to change it by side effect.
func TestWadToPercent_DoesNotMutateDivisor(t *testing.T) {
	for i := 0; i < 100; i++ {
		_, _ = WadToPercent("1000000000000000000")
		_, _ = WadToPercent("-42")
		_, _ = WadToPercent("garbage")
	}
	if got := percentDivisor.String(); got != "10000000000000000" {
		t.Fatalf("percentDivisor was mutated: %s", got)
	}
}

// TestWadToPercent_Concurrent exercises the shared divisor from many
// goroutines. Run with `go test -race` to detect data races.
func TestWadToPercent_Concurrent(t *testing.T) {
	const goroutines = 32
	const iterations = 500

	var wg sync.WaitGroup
	errCh := make(chan string, goroutines)

	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				got, err := WadToPercent("1000000000000000000")
				if err != nil || got != 100 {
					errCh <- "unexpected result in goroutine"
					return
				}
			}
		}()
	}

	wg.Wait()
	close(errCh)
	for msg := range errCh {
		t.Error(msg)
	}
}

// FuzzWadToPercent checks invariants on arbitrary strings:
//  1. it never panics;
//  2. on success, the result equals the strconv-based oracle;
//  3. on error, the returned value is 0.
//
// Run with: go test -fuzz=FuzzWadToPercent -fuzztime=30s
func FuzzWadToPercent(f *testing.F) {
	seeds := []string{
		"0", "1", "-1", "1000000000000000000", "-1000000000000000000",
		"", "abc", "1.5", "1e18", "0x10", "+5", "9007199254740993",
		strings.Repeat("9", 80), "-" + strings.Repeat("9", 80),
		"1" + strings.Repeat("0", 400),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, s string) {
		got, err := WadToPercent(s)
		if err != nil {
			if got != 0 {
				t.Fatalf("WadToPercent(%q) returned %v with error %v", s, got, err)
			}
			return
		}

		// On success the input must be a plain decimal integer, so the
		// oracle's "<s>e-16" form is a valid float literal.
		want, perr := strconv.ParseFloat(s+"e-16", 64)
		if perr != nil {
			t.Fatalf("WadToPercent(%q) succeeded but oracle failed: %v", s, perr)
		}
		if got != want {
			t.Fatalf("WadToPercent(%q) = %v, want %v", s, got, want)
		}
	})
}

// BenchmarkWadToPercent measures the cost of a typical conversion.
func BenchmarkWadToPercent(b *testing.B) {
	const in = "123456789012345678901234567890"
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		_, _ = WadToPercent(in)
	}
}
