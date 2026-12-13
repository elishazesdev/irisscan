package calc

import (
	"math/big"
	"testing"
)

// bi is the shared decimal-literal helper of this package's tests
// (calc_test.go).
//
// --- fixtures read from the chain -------------------------------------------
//
// Pod 0x6e1367212479d7ca9f20ddb78e75494187312a05, block 26585805 (the read
// block of its passport), venue 1 = Morpho Blue, adapter
// 0xD64667D3162c49149cF455780d1e002664232F67:
//
//	adapter.price(coll, debt, data)          = 1818893226084639553511239420
//	adapter.lltv(coll, debt, data)           = 860000000000000000
//	adapter.positionAssets(pod, coll, debt)  = (10387800251301314835, 9618259301)
//
// The expected values below are the SDK passport's own numbers for that pod,
// so the test proves the Go port reproduces them bit for bit.
const (
	fxCollateral = "10387800251301314835"
	fxPrice      = "1818893226084639553511239420"
	fxLltv       = "860000000000000000"
	fxFVenueDebt = "9618259301"

	fxVenueHF   = "1689401072531970408"          // passport venue.healthFactor
	fxVenueLiqP = "1076649740316502094358805026" // passport venue.liquidationPrice
)

func fxRisk() VenueRisk {
	return VenueRisk{
		Collateral: bi(fxCollateral),
		Debt:       bi(fxFVenueDebt),
		Price:      bi(fxPrice),
		Lltv:       bi(fxLltv),
	}
}

// TestVenueHFReproducesPassport: HF = collateral*price/1e36*lltv/1e18*1e18/debt
// must equal the SDK's venue.healthFactor exactly (§1.3, exact inputs).
func TestVenueHFReproducesPassport(t *testing.T) {
	got := VenueHF(fxRisk())
	if got == nil {
		t.Fatal("VenueHF = nil, want the passport value")
	}
	if got.String() != fxVenueHF {
		t.Errorf("venue_hf = %s, want %s", got, fxVenueHF)
	}
	// The rounded check of §1.3 (10.3878 * 1818.78 * 0.86 / 9618.1837 = 1.6893)
	// must agree with the exact one to 3 significant digits.
	approx := new(big.Float).Quo(new(big.Float).SetInt(got), new(big.Float).SetInt(wad))
	if f, _ := approx.Float64(); f < 1.689 || f > 1.690 {
		t.Errorf("venue_hf = %v, want ≈1.6893 (§1.3)", f)
	}
}

// TestVenueLiquidationPriceReproducesPassport: P = debt*1e36/(coll*lltv/1e18),
// rounded up, must equal the SDK's venue.liquidationPrice exactly.
func TestVenueLiquidationPriceReproducesPassport(t *testing.T) {
	got := VenueLiquidationPrice(fxRisk())
	if got == nil {
		t.Fatal("VenueLiquidationPrice = nil, want the passport value")
	}
	if got.String() != fxVenueLiqP {
		t.Errorf("venue_liquidation_price = %s, want %s", got, fxVenueLiqP)
	}
}

// TestVenueHealthyMatchesHF: isHealthy is the boolean form of the same ratio —
// healthy iff hf >= 1e18.
func TestVenueHealthyMatchesHF(t *testing.T) {
	r := fxRisk()
	ok := VenueHealthy(r)
	if ok == nil || !*ok {
		t.Fatalf("VenueHealthy = %v, want true (hf > 1)", ok)
	}
	// Double the venue debt → the position no longer fits the LLTV limit.
	r.Debt = new(big.Int).Mul(r.Debt, big.NewInt(2))
	if hf := VenueHF(r); hf.Cmp(wad) >= 0 {
		t.Fatalf("venue_hf = %s, want < 1e18 after doubling the debt", hf)
	}
	if ok := VenueHealthy(r); ok == nil || *ok {
		t.Fatalf("VenueHealthy = %v, want false", ok)
	}
}

// TestVenueDerivativesAreNilWithoutInputs: "not sampled" must never become 0 —
// a zero here would be indistinguishable from a real measurement.
func TestVenueDerivativesAreNilWithoutInputs(t *testing.T) {
	cases := []struct {
		name string
		r    VenueRisk
	}{
		{"no price", VenueRisk{Collateral: bi("1"), Debt: bi("1"), Lltv: bi(fxLltv)}},
		{"no lltv", VenueRisk{Collateral: bi("1"), Debt: bi("1"), Price: bi(fxPrice)}},
		{"no debt", VenueRisk{Collateral: bi("1"), Price: bi(fxPrice), Lltv: bi(fxLltv)}},
		{"zero venue debt", VenueRisk{Collateral: bi("1"), Debt: big.NewInt(0), Price: bi(fxPrice), Lltv: bi(fxLltv)}},
	}
	for _, c := range cases {
		if VenueHF(c.r) != nil {
			t.Errorf("%s: VenueHF = %v, want nil", c.name, VenueHF(c.r))
		}
		if VenueLiquidationPrice(c.r) != nil {
			t.Errorf("%s: VenueLiquidationPrice = %v, want nil", c.name, VenueLiquidationPrice(c.r))
		}
	}
	if VenueHealthy(cases[0].r) != nil {
		t.Error("VenueHealthy without a price must be nil, not false")
	}
}

// TestIrisRequiredCollateralMatchesIrisSol ports Iris.sol:625-632 with hand
// numbers:
//
//	t = (maturity + overduePeriod) - now = 1000 + 100 - 500 = 600
//	overdueWindow = min(t, overduePeriod) = 100
//	num   = 600 * 1000(BP) * 1e14 + 100 * 0(BP) * 1e14 = 6e19
//	residual = 31536000000 * 6e19 / (31536000 * 1e18) = 60000
//	exposure = max(0 + 60000, max(0, 0 - 0)) = 60000
//	required = 31536000000 + 60000
func TestIrisRequiredCollateralMatchesIrisSol(t *testing.T) {
	r := IrisRisk{
		Debt:          bi("31536000000"),
		Collateral:    bi("1000000000000000000"),
		FixedLeg:      big.NewInt(0),
		FloatingLeg:   big.NewInt(0),
		Bond:          big.NewInt(0),
		Maturity:      1000,
		OverduePeriod: 100,
		FixedRate:     1000,
		OverdueRate:   0,
		Now:           500,
		Price:         bi("1000000000000000000000000000000000000"),
		Lltv:          bi("500000000000000000"),
	}
	got := IrisRequiredCollateral(r)
	if got.String() != "31536060000" {
		t.Fatalf("required = %s, want 31536060000", got)
	}
	// maxDebt = 1e18 * 1e36/1e36 * 0.5e18/1e18 = 5e17 → iris_hf = 5e35/required
	hf := IrisHF(r)
	if hf == nil || hf.String() != "15854865826612455709432313" {
		t.Fatalf("iris_hf = %s, want 15854865826612455709432313", hf)
	}
}

// TestIrisRequiredCollateralUsesTheLargerExposure: the contract takes
// max(fixedLeg + residual, floatingLeg - bond) — the two are never summed
// (Iris.sol:632).
func TestIrisRequiredCollateralUsesTheLargerExposure(t *testing.T) {
	r := IrisRisk{
		Debt:          bi("31536000000"),
		Collateral:    bi("1000000000000000000"),
		FixedLeg:      big.NewInt(1000),
		FloatingLeg:   big.NewInt(900000),
		Bond:          big.NewInt(500000),
		Maturity:      1000,
		OverduePeriod: 100,
		FixedRate:     1000,
		OverdueRate:   0,
		Now:           500,
		Price:         bi("1000000000000000000000000000000000000"),
		Lltv:          bi("500000000000000000"),
	}
	// fixedLeg + residual = 61000 < floatingLeg - bond = 400000
	got := IrisRequiredCollateral(r)
	if got.String() != "31536400000" {
		t.Fatalf("required = %s, want 31536400000 (exposure 400000, not 61000)", got)
	}
}

// TestIrisHFIsNilWithoutExposure: required == 0 means nothing is at risk —
// the contract's require holds trivially and x/0 is not a number.
func TestIrisHFIsNilWithoutExposure(t *testing.T) {
	r := IrisRisk{
		Debt: big.NewInt(0), FixedLeg: big.NewInt(0), FloatingLeg: big.NewInt(0),
		Bond: big.NewInt(0), Collateral: bi("1"),
		Price: bi(fxPrice), Lltv: bi(fxLltv),
	}
	if got := IrisRequiredCollateral(r); got == nil || got.Sign() != 0 {
		t.Fatalf("required = %v, want 0", got)
	}
	if got := IrisHF(r); got != nil {
		t.Errorf("iris_hf = %s, want nil (no exposure)", got)
	}
	// A missing price must not silently become 0 either.
	r.Price = nil
	if got := IrisHF(r); got != nil {
		t.Errorf("iris_hf without a price = %s, want nil", got)
	}
}
