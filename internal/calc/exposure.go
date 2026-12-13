package calc

// Exposure reading of a pod (V4).
//
// pods.status is a LIFECYCLE marker frozen at the timestamp of the event that
// last touched the pod: it says which phase the loan was in when that event
// landed, and it never changes on its own. It therefore cannot answer the
// question the UI actually asks — "is there risk / what is left to do".
//
// exposure_state answers that question against the wall clock, from the three
// balances that define what a pod is waiting for. It is derived, never stored,
// so it can never drift from the balances it is derived from.

import "math/big"

// ExposureState is the wall-clock exposure of a pod.
type ExposureState string

const (
	// ExposureDebtOutstanding — the pod still owes venue debt.
	ExposureDebtOutstanding ExposureState = "debt_outstanding"
	// ExposureBondPending — no debt, but the solver's bond has not been
	// withdrawn yet: the pod is not closed until it is.
	ExposureBondPending ExposureState = "bond_pending"
	// ExposureDustOnly — no debt, no bond, only a surplus residue left in the
	// venue.
	ExposureDustOnly ExposureState = "dust_only"
	// ExposureResolved — every member is zero.
	ExposureResolved ExposureState = "resolved"
)

// ExposureOf classifies a pod's exposure right now.
//
//	debt > 0                      → debt_outstanding
//	debt = 0 ∧ bond > 0           → bond_pending
//	debt = 0 ∧ bond = 0 ∧ surplus > 0 → dust_only
//	all zero                      → resolved
//
// The rule that matters most: when debt is 0 the state is NEVER
// debt_outstanding, whatever pods.status says — a lifecycle marker left over
// from the event time must not be read as a risk signal.
//
// The four cases are exhaustive and mutually exclusive, so every pod lands in
// exactly one of them. The balances are the pods columns, which are NOT NULL
// DEFAULT 0; an empty string (never observed) is read as zero.
func ExposureOf(debt, bond, surplus string) ExposureState {
	switch {
	case decimalSign(debt) > 0:
		return ExposureDebtOutstanding
	case decimalSign(bond) > 0:
		return ExposureBondPending
	case decimalSign(surplus) > 0:
		return ExposureDustOnly
	default:
		return ExposureResolved
	}
}

// OverdueDebt is the ONLY signal that feeds the risk metrics and the posts:
// there is venue debt AND the liquidation deadline has passed. A pod with no
// debt is never overdue-debt, however its lifecycle marker reads.
//
// liquidatableAt is maturity + overduePeriod + 1 (models.PositionHealth), so
// now >= liquidatableAt is exactly "now > maturity+overduePeriod".
func OverdueDebt(debt string, liquidatableAt, now int64) bool {
	return decimalSign(debt) > 0 && now >= liquidatableAt
}

// GuardMember is one member of candidate_guard: its name, whether it is
// non-zero and its raw value (so the UI can print the number, not just a flag).
type GuardMember struct {
	Name    string `json:"name"`
	NonZero bool   `json:"non_zero"`
	Value   string `json:"value"`
}

// PodAmounts is the slice of a pod row the exposure reading is derived from:
// the six monetary balances plus the two tokens they are denominated in.
type PodAmounts struct {
	Collateral      string
	Debt            string
	Bond            string
	BondRequirement string
	FixedLeg        string
	Surplus         string
	CollateralToken string
	DebtToken       string
}

// GuardNames are the candidate_guard members in display order: what is owed
// first, then what is left over, then what is still locked.
var GuardNames = [...]string{
	"debt", "surplus", "fixed_leg", "bond", "bond_requirement", "collateral",
}

// CandidateGuard returns every guard member with a ≠0 flag each. The members
// that are set tell the reader WHY the pod is not closed — a pod can be a
// candidate at debt = 0 when surplus alone satisfies the Iris.sol:528 guard,
// and the block has to say so instead of implying there is debt.
//
// collateral is part of the list because it is what a debt-free pod is still
// holding: it is neither owed nor withdrawn yet.
func CandidateGuard(a PodAmounts) []GuardMember {
	values := map[string]string{
		"collateral":       a.Collateral,
		"debt":             a.Debt,
		"surplus":          a.Surplus,
		"fixed_leg":        a.FixedLeg,
		"bond":             a.Bond,
		"bond_requirement": a.BondRequirement,
	}
	out := make([]GuardMember, 0, len(GuardNames))
	for _, name := range GuardNames {
		v := values[name]
		out = append(out, GuardMember{
			Name:    name,
			NonZero: decimalSign(v) > 0,
			Value:   v,
		})
	}
	return out
}

// WithdrawalItem is one balance a debt-free pod still holds for somebody:
// what can be taken out right now.
type WithdrawalItem struct {
	Member string `json:"member"` // collateral | surplus | fixed_leg | bond
	Amount string `json:"amount"` // raw decimal
	Asset  string `json:"asset"`  // token the amount is denominated in
}

// withdrawalOrder is what a user reads first: what sits in the venue, then
// what the protocol owes them.
var withdrawalOrder = [...]struct {
	member string
	asset  func(PodAmounts) string
	amount func(PodAmounts) string
}{
	{"collateral", func(a PodAmounts) string { return a.CollateralToken }, func(a PodAmounts) string { return a.Collateral }},
	{"surplus", func(a PodAmounts) string { return a.CollateralToken }, func(a PodAmounts) string { return a.Surplus }},
	{"fixed_leg", func(a PodAmounts) string { return a.DebtToken }, func(a PodAmounts) string { return a.FixedLeg }},
	{"bond", func(a PodAmounts) string { return a.DebtToken }, func(a PodAmounts) string { return a.Bond }},
}

// PendingWithdrawal lists what a pod with NO venue debt still holds — the
// collateral, the residue and the solver's bond. It returns nil while debt > 0:
// with an open loan nothing is free to take, and advertising a withdrawal
// there would be wrong.
func PendingWithdrawal(a PodAmounts) []WithdrawalItem {
	if decimalSign(a.Debt) > 0 {
		return nil
	}
	out := make([]WithdrawalItem, 0, len(withdrawalOrder))
	for _, w := range withdrawalOrder {
		amount := w.amount(a)
		if decimalSign(amount) <= 0 {
			continue
		}
		out = append(out, WithdrawalItem{Member: w.member, Amount: amount, Asset: w.asset(a)})
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// GuardFlags flattens CandidateGuard into the name → ≠0 map the API serves.
func GuardFlags(members []GuardMember) map[string]bool {
	out := make(map[string]bool, len(members))
	for _, m := range members {
		out[m.Name] = m.NonZero
	}
	return out
}

// decimalSign reads a decimal balance: >0, 0 (including "" and anything that
// is not a number) or <0. Balances are never negative in pods, so <0 only
// guards against a malformed value being read as "non-zero but not positive".
func decimalSign(s string) int {
	if s == "" {
		return 0
	}
	v, ok := new(big.Int).SetString(s, 10)
	if !ok {
		return 0
	}
	return v.Sign()
}
