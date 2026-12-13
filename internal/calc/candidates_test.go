package calc

import (
	"math/big"
	"reflect"
	"testing"
)

func rat(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		panic("bad rat " + s)
	}
	return r
}

func boolPtr(b bool) *bool { return &b }

// TestIsLiquidationCandidate is the table of the stage-A criteria:
// the HF threshold inclusive (1.04/1.05 fires, 1.06 does not at max=1.05);
// now == liquidatableAt inclusive (checked against models.evalStatus in the
// function's comment); venue nil/unknown != true; reason combinations.
func TestIsLiquidationCandidate(t *testing.T) {
	const lat = 1_800_000_000 // liquidatableAt

	cases := []struct {
		name    string
		in      HealthInput
		want    bool
		reasons []string
	}{
		{
			name: "hf 1.04 <= 1.05 → bond_hf",
			in:   HealthInput{BondHealthFactor: rat("1.04"), LiquidatableAt: lat, Now: lat - 100},
			want: true, reasons: []string{ReasonBondHF},
		},
		{
			name: "hf 1.05 == max → bond_hf (включительно)",
			in:   HealthInput{BondHealthFactor: rat("1.05"), LiquidatableAt: lat, Now: lat - 100},
			want: true, reasons: []string{ReasonBondHF},
		},
		{
			name: "hf 1.06 > 1.05 → не кандидат",
			in:   HealthInput{BondHealthFactor: rat("1.06"), LiquidatableAt: lat, Now: lat - 100},
			want: false,
		},
		{
			name: "now == liquidatableAt → past_liquidatable_at (включительно)",
			in:   HealthInput{BondHealthFactor: rat("1.8"), LiquidatableAt: lat, Now: lat, Debt: big.NewInt(1)},
			want: true, reasons: []string{ReasonPastLiquidatable},
		},
		{
			name: "now == liquidatableAt-1 → не кандидат",
			in:   HealthInput{BondHealthFactor: rat("1.8"), LiquidatableAt: lat, Now: lat - 1},
			want: false,
		},
		{
			name: "venue=true → venue_liquidated",
			in:   HealthInput{BondHealthFactor: rat("1.8"), LiquidatableAt: lat, Now: lat - 1, VenueLiquidated: boolPtr(true)},
			want: true, reasons: []string{ReasonVenueLiquidated},
		},
		{
			name: "venue=false → не кандидат",
			in:   HealthInput{BondHealthFactor: rat("1.8"), LiquidatableAt: lat, Now: lat - 1, VenueLiquidated: boolPtr(false)},
			want: false,
		},
		{
			name: "venue=nil (unknown, GraphQL лёг) → причина не срабатывает",
			in:   HealthInput{BondHealthFactor: rat("1.8"), LiquidatableAt: lat, Now: lat - 1, VenueLiquidated: nil},
			want: false,
		},
		{
			name: "HF=nil (неизвестно) → причина не срабатывает, но отличимо от 0",
			in:   HealthInput{BondHealthFactor: nil, LiquidatableAt: lat, Now: lat - 1},
			want: false,
		},
		{
			name: "HF=nil + просрочка → кандидат только по сроку",
			in:   HealthInput{BondHealthFactor: nil, LiquidatableAt: lat, Now: lat + 5, Debt: big.NewInt(1)},
			want: true, reasons: []string{ReasonPastLiquidatable},
		},
		{
			name: "NoDrawdown (Iris.sol:728, известно-здоровое) → HF-причина не срабатывает",
			in:   HealthInput{NoDrawdown: true, LiquidatableAt: lat, Now: lat - 1},
			want: false,
		},
		{
			name: "все причины сразу",
			in: HealthInput{
				BondHealthFactor: rat("0.5"), LiquidatableAt: lat, Now: lat,
				VenueLiquidated: boolPtr(true), Debt: big.NewInt(1),
			},
			want:    true,
			reasons: []string{ReasonBondHF, ReasonPastLiquidatable, ReasonVenueLiquidated},
		},
		{
			name: "HF ok + просрочка → комбинация",
			in:   HealthInput{BondHealthFactor: rat("1.8"), LiquidatableAt: lat, Now: lat, VenueLiquidated: boolPtr(false), Debt: big.NewInt(1)},
			want: true, reasons: []string{ReasonPastLiquidatable},
		},
		{
			name:    "кастомный порог max=1.1: hf 1.08 → срабатывает",
			in:      HealthInput{BondHealthFactor: rat("1.08"), MaxBondHealthFactor: rat("1.1"), LiquidatableAt: lat, Now: lat - 1},
			want:    true,
			reasons: []string{ReasonBondHF},
		},
		{
			name: "liquidatableAt=0 (нет срока) → причина не срабатывает",
			in:   HealthInput{BondHealthFactor: rat("1.8"), LiquidatableAt: 0, Now: 9e18},
			want: false,
		},
		// --- Iris.sol:528 guard (stage A) ---
		{
			name: "guard: все 4 поля 0 + срок вышел → НЕ кандидат (6 фейковых подов)",
			in: HealthInput{
				LiquidatableAt: lat, Now: lat,
				Debt: big.NewInt(0), FixedLeg: big.NewInt(0),
				BondRequirement: big.NewInt(0), Surplus: big.NewInt(0),
			},
			want: false,
		},
		{
			name: "guard: surplus>0 + срок вышел → кандидат (под 0xa384e2)",
			in: HealthInput{
				LiquidatableAt: lat, Now: lat,
				Debt: big.NewInt(0), FixedLeg: big.NewInt(0),
				BondRequirement: big.NewInt(0), Surplus: big.NewInt(50081836),
			},
			want: true, reasons: []string{ReasonPastLiquidatable},
		},
		{
			name: "guard: debt>0 + срок вышел → кандидат",
			in: HealthInput{
				LiquidatableAt: lat, Now: lat,
				Debt: big.NewInt(1), FixedLeg: big.NewInt(0),
				BondRequirement: big.NewInt(0), Surplus: big.NewInt(0),
			},
			want: true, reasons: []string{ReasonPastLiquidatable},
		},
		{
			name: "guard: fixedLeg>0 + срок вышел → кандидат",
			in: HealthInput{
				LiquidatableAt: lat, Now: lat,
				Debt: big.NewInt(0), FixedLeg: big.NewInt(7),
				BondRequirement: big.NewInt(0), Surplus: big.NewInt(0),
			},
			want: true, reasons: []string{ReasonPastLiquidatable},
		},
		{
			name: "guard: bondRequirement>0 + срок вышел → кандидат",
			in: HealthInput{
				LiquidatableAt: lat, Now: lat,
				Debt: big.NewInt(0), FixedLeg: big.NewInt(0),
				BondRequirement: big.NewInt(9), Surplus: big.NewInt(0),
			},
			want: true, reasons: []string{ReasonPastLiquidatable},
		},
		{
			name: "guard: часть unknown + известные нули + срок вышел → НЕ срабатывает",
			in: HealthInput{
				LiquidatableAt: lat, Now: lat,
				Debt: big.NewInt(0), FixedLeg: nil,
				BondRequirement: big.NewInt(0), Surplus: big.NewInt(0),
			},
			want: false,
		},
		{
			name: "guard: unknown + одно известное ненулевое + срок вышел → срабатывает",
			in: HealthInput{
				LiquidatableAt: lat, Now: lat,
				Debt: nil, FixedLeg: nil,
				BondRequirement: big.NewInt(0), Surplus: big.NewInt(3),
			},
			want: true, reasons: []string{ReasonPastLiquidatable},
		},
		{
			name: "guard: все 4 поля 0, но срок НЕ вышел → не срабатывает",
			in: HealthInput{
				LiquidatableAt: lat, Now: lat - 1,
				Debt: big.NewInt(0), FixedLeg: big.NewInt(0),
				BondRequirement: big.NewInt(0), Surplus: big.NewInt(0),
			},
			want: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, reasons := IsLiquidationCandidate(tc.in)
			if got != tc.want {
				t.Errorf("candidate = %v, want %v (reasons %v)", got, tc.want, reasons)
			}
			if tc.reasons == nil {
				if len(reasons) != 0 {
					t.Errorf("reasons = %v, want none", reasons)
				}
				return
			}
			if !reflect.DeepEqual(reasons, tc.reasons) {
				t.Errorf("reasons = %v, want %v", reasons, tc.reasons)
			}
		})
	}
}
