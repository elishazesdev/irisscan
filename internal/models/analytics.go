package models

import "time"

// PodAnalytics is the computed card data of one pod: the ledger state replayed
// from the event stream plus the settlement metrics derived from it. It is
// written by internal/analytics (which owns the in-memory ledger) and read by
// the API — the handler never computes anything itself.
//
// The values mirror the iris business package one-to-one: the state columns
// are iris.Store.Pod, the metric columns are iris.SettleLegs/IsHealthyBond at
// LastUpdate. All amounts are unsigned decimals in the token's native
// decimals, exactly as the ledger keeps them.
type PodAnalytics struct {
	ChainID int32
	Pod     string

	// --- replayed state (iris.Store) ---------------------------------------
	Collateral      string
	Debt            string
	Bond            string
	BondRequirement string
	FixedLeg        string
	FloatingLeg     string
	Surplus         string
	CollateralIndex string
	DebtIndex       string
	LastUpdate      int64
	VenueID         *int16
	VenueData       *string

	// Residual is the fixed interest still due through maturity: the cost of
	// closing the loan early. Net = zeroFloorSub(settled fixed, floating).
	Residual              string
	Net                   string
	PerformanceFee        string
	SurplusFee            string
	ClaimSolverDebt       string
	ClaimFeeDebt          string
	ClaimSolverCollateral string
	ClaimFeeCollateral    string

	// BondHealthy is iris.IsHealthyBond — false means the bond is inside the
	// drawdown limit and can be liquidated (liquidateBond precondition).
	BondHealthy bool

	StateBlock int64
	EntryCount int
	UpdatedAt  time.Time
}

// PodEntryLine is one leg of a ledger posting, flattened for JSON storage.
type PodEntryLine struct {
	Account string `json:"account"`
	Asset   string `json:"asset"`
	IsDebit bool   `json:"is_debit"`
	Amount  string `json:"amount"`
}

// PodEntry is one ledger posting of a pod: the journal entry bound
// to the event that produced it, with its lines ready to render.
type PodEntry struct {
	ChainID         int32
	Pod             string
	EntryID         int
	BlockNumber     int64
	LogIndex        int32
	TxHash          []byte // 32
	EventType       string // the posting step, e.g. "take:collateral"
	Ts              time.Time
	IdempotencyKey  string
	Descr           string
	ReversesEntryID *int
	Lines           []PodEntryLine
}

// PodCard is everything GET /pods/:addr needs in one read: the indexed
// snapshot, the computed analytics and the ledger postings.
type PodCard struct {
	Pod       PodUpsert
	Analytics PodAnalytics
	// HasAnalytics distinguishes "the analytics layer has not written this pod
	// yet" from a genuine all-zero row — without it a caller could not tell an
	// uncomputed card from a computed one.
	HasAnalytics bool
	Entries      []PodEntry
}
