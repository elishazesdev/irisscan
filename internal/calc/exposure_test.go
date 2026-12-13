package calc

import (
	"math/big"
	"testing"
)

// TestExposureOf pins the four-way split of exposure_state. The two pods the
// specification names are asserted with their real balances.
func TestExposureOf(t *testing.T) {
	cases := []struct {
		name                string
		debt, bond, surplus string
		want                ExposureState
	}{
		// 0xa384: debt 0, bond 1404, surplus 50 081 836.
		// NOTE: the specification's 4.4 example says dust_only for this pod,
		// which contradicts its own 4.1 rule (debt = 0 ∧ bond > 0 →
		// bond_pending) and its own exposure split, where 0xa384 is one of the
		// "10 bond only". The rule is implemented as written; see the
		// report.
		{"0xa384 bond+surplus", "0", "1404", "50081836", ExposureBondPending},
		// 0x77b2: debt 0, bond 3844, surplus 0.
		{"0x77b2 bond only", "0", "3844", "0", ExposureBondPending},

		{"debt outstanding", "9611550000", "72196196", "1301314835", ExposureDebtOutstanding},
		{"debt wins over bond", "1", "999", "999", ExposureDebtOutstanding},
		{"dust only", "0", "0", "42", ExposureDustOnly},
		{"resolved", "0", "0", "0", ExposureResolved},
		{"empty reads as zero", "", "", "", ExposureResolved},
	}
	for _, tc := range cases {
		if got := ExposureOf(tc.debt, tc.bond, tc.surplus); got != tc.want {
			t.Errorf("%s: ExposureOf(%q, %q, %q) = %q, want %q",
				tc.name, tc.debt, tc.bond, tc.surplus, got, tc.want)
		}
	}
}

// TestExposureNeverDebtOutstandingWithoutDebt is the rule the specification
// calls out: debt = 0 must never be reported as debt_outstanding, whatever
// pods.status says.
func TestExposureNeverDebtOutstandingWithoutDebt(t *testing.T) {
	for _, c := range []struct{ debt, bond, surplus string }{
		{"0", "0", "0"},
		{"0", "1404", "0"},
		{"0", "0", "50081836"},
		{"0", "1404", "50081836"},
	} {
		if got := ExposureOf(c.debt, c.bond, c.surplus); got == ExposureDebtOutstanding {
			t.Errorf("ExposureOf(%q, %q, %q) = debt_outstanding with debt = 0",
				c.debt, c.bond, c.surplus)
		}
	}
}

// TestOverdueDebt: only debt>0 past the deadline feeds the risk metrics.
func TestOverdueDebt(t *testing.T) {
	const liquidatableAt = 1_795_004_460

	if OverdueDebt("0", liquidatableAt, liquidatableAt+10_000) {
		t.Error("overdue_debt = true with debt = 0")
	}
	if !OverdueDebt("5000000", liquidatableAt, liquidatableAt) {
		t.Error("overdue_debt = false: debt>0 and now == liquidatableAt must count")
	}
	if !OverdueDebt("5000000", liquidatableAt, liquidatableAt+1) {
		t.Error("overdue_debt = false: debt>0 and now > liquidatableAt must count")
	}
	if OverdueDebt("5000000", liquidatableAt, liquidatableAt-1) {
		t.Error("overdue_debt = true before the deadline")
	}
}

// amounts builds a PodAmounts from the six balances (tokens left empty — the
// guard does not read them).
func amounts(collateral, debt, bond, bondReq, fixedLeg, surplus string) PodAmounts {
	return PodAmounts{
		Collateral: collateral, Debt: debt, Bond: bond,
		BondRequirement: bondReq, FixedLeg: fixedLeg, Surplus: surplus,
	}
}

// TestCandidateGuard pins the ≠0 flags of the named pods and the display
// order the CANDIDATE block prints.
func TestCandidateGuard(t *testing.T) {
	flags := func(members []GuardMember) map[string]bool {
		out := map[string]bool{}
		for _, m := range members {
			out[m.Name] = m.NonZero
		}
		return out
	}

	// 0x77b2: only the bond is left.
	got := flags(CandidateGuard(amounts("999444440628197", "0", "3844", "0", "0", "0")))
	for name, want := range map[string]bool{
		"bond": true, "bond_requirement": false, "debt": false,
		"fixed_leg": false, "surplus": false, "collateral": true,
	} {
		if got[name] != want {
			t.Errorf("0x77b2 guard[%s] = %v, want %v (all: %v)", name, got[name], want, got)
		}
	}

	// 0xa384: bond, surplus AND collateral are non-zero (see TestExposureOf
	// for the note on the specification's {surplus} example).
	got = flags(CandidateGuard(amounts("507901673231880", "0", "1404", "0", "0", "50081836")))
	for name, want := range map[string]bool{
		"bond": true, "bond_requirement": false, "debt": false,
		"fixed_leg": false, "surplus": true, "collateral": true,
	} {
		if got[name] != want {
			t.Errorf("0xa384 guard[%s] = %v, want %v (all: %v)", name, got[name], want, got)
		}
	}

	// 0x7bbc: fixedLeg is the member that keeps it open besides bond/collateral.
	got = flags(CandidateGuard(amounts("3008", "0", "33721", "0", "4620", "0")))
	for name, want := range map[string]bool{
		"fixed_leg": true, "bond": true, "collateral": true,
		"debt": false, "surplus": false, "bond_requirement": false,
	} {
		if got[name] != want {
			t.Errorf("0x7bbc guard[%s] = %v, want %v (all: %v)", name, got[name], want, got)
		}
	}

	// Order is fixed so the UI prints the members deterministically.
	members := CandidateGuard(amounts("1", "2", "3", "4", "5", "6"))
	wantOrder := []string{"debt", "surplus", "fixed_leg", "bond", "bond_requirement", "collateral"}
	if len(members) != len(wantOrder) {
		t.Fatalf("guard has %d members, want %d", len(members), len(wantOrder))
	}
	for i, m := range members {
		if m.Name != wantOrder[i] {
			t.Errorf("guard[%d] = %q, want %q", i, m.Name, wantOrder[i])
		}
	}
}

// TestPendingWithdrawal: a debt-free pod lists what can be taken out; a pod
// with venue debt lists nothing.
func TestPendingWithdrawal(t *testing.T) {
	// 0xa384: collateral + surplus (collateral token) and the bond (debt token).
	got := PendingWithdrawal(PodAmounts{
		Collateral: "507901673231880", Debt: "0", Bond: "1404", Surplus: "50081836",
		CollateralToken: "0x7f39c581f595b53c5cb19bd0b3f8da6c935e2ca0",
		DebtToken:       "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48",
	})
	want := []WithdrawalItem{
		{"collateral", "507901673231880", "0x7f39c581f595b53c5cb19bd0b3f8da6c935e2ca0"},
		{"surplus", "50081836", "0x7f39c581f595b53c5cb19bd0b3f8da6c935e2ca0"},
		{"bond", "1404", "0xa0b86991c6218b36c1d19d4a2e9eb0ce3606eb48"},
	}
	if len(got) != len(want) {
		t.Fatalf("pending_withdrawal = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("pending_withdrawal[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}

	// 0x7bbc: collateral, the residual fixed leg and the bond — no surplus.
	got = PendingWithdrawal(PodAmounts{
		Collateral: "3008", Debt: "0", Bond: "33721", FixedLeg: "4620",
		CollateralToken: "0x2260fac5e5542a773aa44fbcfedf7c193bc2c599",
		DebtToken:       "0xdac17f958d2ee523a2206206994597c13d831ec7",
	})
	if len(got) != 3 {
		t.Fatalf("0x7bbc pending_withdrawal = %v, want 3 items", got)
	}
	if got[1].Member != "fixed_leg" || got[1].Amount != "4620" {
		t.Errorf("0x7bbc[1] = %+v, want fixed_leg 4620", got[1])
	}

	// With venue debt nothing is free to take.
	if got := PendingWithdrawal(amounts("100", "500", "10", "0", "0", "0")); got != nil {
		t.Errorf("pending_withdrawal with debt = %v, want nil", got)
	}
	// Debt-free but empty: nothing to list either.
	if got := PendingWithdrawal(amounts("0", "0", "0", "0", "0", "0")); got != nil {
		t.Errorf("pending_withdrawal of an empty pod = %v, want nil", got)
	}
}

// TestBondHFNullIsNotACandidate: an unknown health factor is not a reason —
// "no data" must never be read as "risky".
func TestBondHFNullIsNotACandidate(t *testing.T) {
	in := HealthInput{
		BondHealthFactor: nil, // NULL
		NoDrawdown:       false,
		LiquidatableAt:   0, // deadline not reached
		VenueLiquidated:  nil,
		Debt:             big.NewInt(0),
		FixedLeg:         big.NewInt(0),
		BondRequirement:  big.NewInt(0),
		Surplus:          big.NewInt(0),
		Now:              1_000_000,
	}
	cand, reasons := IsLiquidationCandidate(in)
	if cand {
		t.Errorf("candidate = true with bond_hf = NULL and no other reason: %v", reasons)
	}
	for _, r := range reasons {
		if r == ReasonBondHF {
			t.Errorf("bond_hf reason fired from a NULL health factor: %v", reasons)
		}
	}
}
