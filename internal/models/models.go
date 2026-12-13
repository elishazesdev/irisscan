// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package models defines the data structures shared across the indexer, the
// GraphQL client and storage: the sync cursor, raw event rows, pod snapshots,
// loans, positions, tokens and the position status rules.
package models

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Cursor is the persisted sync position of the indexer: chain, last ingested
// block and its hash.
type Cursor struct {
	ChainID   int32
	LastBlock int64
	Hash      []byte // 32 bytes
}

// EventRow — row position_events (21 columns, order as in DDL).
// Nullable numerics are pointers: nil → NULL, otherwise the decimal string "123...".
type EventRow struct {
	ChainID     int32
	BlockNumber int64
	LogIndex    int32
	BlockHash   []byte // 32
	TxHash      []byte // 32
	Emitter     string // iris | pod | adapter
	Pod         string
	Kind        string // Take, Repay, KindUnrouted, ...
	Timestamp   int64

	// Topic0 is the lowercase topic0 of the log — ROUTING metadata, not a
	// position_events column: it decides config_events vs unrouted_events and
	// is stored in those tables instead.
	Topic0 string

	Collateral      *string
	Debt            *string
	Bond            *string
	BondRequirement *string
	CollateralIndex *string
	DebtIndex       *string
	FixedLeg        *string
	FloatingLeg     *string
	Surplus         *string

	VenueID *int16
	Data    *string
	Payload []byte
}

// PodUpsert — pod snapshot: static (NOT NULL) + dynamics.
type PodUpsert struct {
	ChainID int32
	Pod     string

	// static
	Borrower        string
	Solver          string
	CollateralToken string
	DebtToken       string
	Maturity        int64
	Duration        int32
	OverduePeriod   int32
	FixedRate       string
	OverdueRate     string
	BondLltv        string
	Fee             string
	// FeeSource is the provenance of Fee: FeeSourceEvent (fee_eras, the SetFee
	// timeline) or FeeSourceSubgraph (explicit fallback). Empty for rows written
	// before migration 0004.
	FeeSource      string
	VenueBitmap    string
	OpenedBlock    int64
	OpenedLogIndex int32
	OpenedTx       []byte // 32

	// dynamic
	Status          string // active|overdue|liquidatable|resolved
	Collateral      string
	Debt            string
	Bond            string
	BondRequirement string
	FixedLeg        string
	FloatingLeg     string
	Surplus         string
	CollateralIndex string
	DebtIndex       string
	VenueID         *int16
	VenueData       *string
	LastUpdate      int64
	StateBlock      int64
}

// Loan is a loan's terms as returned by the GraphQL API (1-to-1 with
// Position).
//
// Real structure in iris-core contract:
//
//	struct Loan {
//	    address borrower;
//	    address solver;
//	    address collateralToken;
//	    address debtToken;
//	    uint128 venueBitmap;
//	    uint32 maturity;
//	    uint32 overduePeriod;
//	    uint16 fixedRate;
//	    uint16 overdueRate;
//	    uint16 bondLltv;
//	    uint16 fee;
//	}
type Loan struct {
	Borrower        string `json:"borrower"`
	Solver          string `json:"solver"`
	CollateralToken Token  `json:"collateralToken"`
	DebtToken       Token  `json:"debtToken"`
	// Bitmask of allowed venues (bit n = venue n).
	VenueBitmap   string    `json:"venueBitmap,omitempty"`
	Maturity      JSONInt64 `json:"maturity"` // Unix timestamp
	OverduePeriod JSONInt64 `json:"overduePeriod"`
	FixedRate     string    `json:"fixedRate"`   // BigInt string (WAD 1e18)
	OverdueRate   string    `json:"overdueRate"` // BigInt string (WAD 1e18)
	BondLltv      string    `json:"bondLltv"`    // BigInt string (WAD 1e18)
	// Protocol fee snapshotted at open (WAD 1e18).
	Fee string `json:"fee,omitempty"`

	ChainId  int       `json:"chainId"`  // added as identifier, not part of real struct
	Pod      string    `json:"pod"`      // identifier, not part of real structure
	Duration JSONInt64 `json:"duration"` // not part of real structure
	// Populated when querying via loans/loan.
	Position *Position `json:"position,omitempty"` // not part of real structure
}

// StartTimestamp computes the unix timestamp when the loan was opened (maturity - duration).
func (l *Loan) StartTimestamp() int64 {
	return int64(l.Maturity) - int64(l.Duration)
}

// StartTime returns the loan start (StartTimestamp) as a time.Time.
func (l *Loan) StartTime() time.Time {
	return time.Unix(l.StartTimestamp(), 0)
}

// Status determines the loan status at now; it uses the attached Position when
// present and falls back to maturity/overdue timing otherwise.
func (l *Loan) Status(now int64) PositionStatus {
	if l.Position == nil {
		if now <= int64(l.Maturity) {
			return PositionActive
		}
		if now <= int64(l.Maturity)+int64(l.OverduePeriod) {
			return PositionOverdue
		}
		return PositionLiquidatable
	}
	return evalStatus(
		l.Position.BondRequirement,
		l.Position.Debt,
		l.Position.FixedLeg,
		l.Position.Surplus,
		int64(l.Maturity),
		int64(l.OverduePeriod),
		now,
	)
}

// Position represents the mutable state of a pod (1-to-1 with Loan).
// Note: IRIS retains resolved positions with zeroed balances.
//
// Real structure in iris-core contract:
//
//	struct Position {
//	    uint128 collateral;
//	    uint128 debt;
//	    uint128 bond;
//	    uint128 bondRequirement;
//	    uint128 collateralIndex;
//	    uint128 debtIndex;
//	    uint128 fixedLeg;
//	    uint128 floatingLeg;
//	    uint128 surplus;
//	    uint32 lastUpdate;
//	    uint8 venueId;
//	    bytes data;
//	}
type Position struct {
	Collateral      string `json:"collateral"`      // BigInt string in collateral token decimals
	Debt            string `json:"debt"`            // BigInt string in debt token decimals
	Bond            string `json:"bond"`            // BigInt string in debt token decimals
	BondRequirement string `json:"bondRequirement"` // BigInt string
	CollateralIndex string `json:"collateralIndex,omitempty"`
	DebtIndex       string `json:"debtIndex,omitempty"`
	FixedLeg        string `json:"fixedLeg"`
	FloatingLeg     string `json:"floatingLeg"`
	Surplus         string `json:"surplus"`
	LastUpdate      string `json:"lastUpdate"`
	VenueId         int    `json:"venueId"`
	// Raw market blob for current venue.
	Data string `json:"data,omitempty"`
	// Timestamp of the last accrual/action

	ChainId      int           `json:"chainId"` // as identifier, not part of real struct
	Pod          string        `json:"pod"`     // as identifier, not part of real struct
	Loan         Loan          `json:"loan"`
	VenueAdapter *VenueAdapter `json:"venueAdapter,omitempty"`
}

// PositionStatus is the lifecycle status of a position.
type PositionStatus string

// Position lifecycle statuses as computed by evalStatus.
const (
	PositionResolved     PositionStatus = "resolved"
	PositionActive       PositionStatus = "active"
	PositionOverdue      PositionStatus = "overdue"
	PositionLiquidatable PositionStatus = "liquidatable"
)

// Status determines the current status by IRIS rules.
func (p *Position) Status(now int64) PositionStatus {
	return evalStatus(
		p.BondRequirement,
		p.Debt,
		p.FixedLeg,
		p.Surplus,
		int64(p.Loan.Maturity),
		int64(p.Loan.OverduePeriod),
		now,
	)
}

func evalStatus(bondReq, debt, fixedLeg, surplus string, maturity, overduePeriod, now int64) PositionStatus {
	if isZeroBigIntStr(bondReq) &&
		isZeroBigIntStr(debt) &&
		isZeroBigIntStr(fixedLeg) &&
		isZeroBigIntStr(surplus) {
		return PositionResolved
	}

	if now <= maturity {
		return PositionActive
	}
	if now <= maturity+overduePeriod {
		return PositionOverdue
	}
	return PositionLiquidatable
}

func isZeroBigIntStr(s string) bool {
	return s == "" || s == "0"
}

// PositionEventKind enumerates all IRIS lifecycle event types.
type PositionEventKind string

const (
	EventKindTake               PositionEventKind = "Take"               // Loan opened / borrowed
	EventKindRepay              PositionEventKind = "Repay"              // Borrower repayment
	EventKindLiquidate          PositionEventKind = "Liquidate"          // Overdue loan liquidation
	EventKindSupplyCollateral   PositionEventKind = "SupplyCollateral"   // Collateral added
	EventKindWithdrawCollateral PositionEventKind = "WithdrawCollateral" // Collateral withdrawn
	EventKindSupplyBond         PositionEventKind = "SupplyBond"         // Solver bond added
	EventKindWithdrawBond       PositionEventKind = "WithdrawBond"       // Solver bond withdrawn
	EventKindLiquidateBond      PositionEventKind = "LiquidateBond"      // Solver bond liquidated due to drawdown
	EventKindRefinance          PositionEventKind = "Refinance"          // Migration between lending venues
	EventKindRebase             PositionEventKind = "Rebase"             // State sync after external venue liquidation
	EventKindEscape             PositionEventKind = "Escape"             // Final exit after resolution
	EventKindAccrue             PositionEventKind = "Accrue"             // Manual/triggered leg accrual
)

// PositionEvent represents the state of a position immediately after an on-chain IRIS event.
type PositionEvent struct {
	ChainId         int               `json:"chainId"`
	Pod             string            `json:"pod"`
	Kind            PositionEventKind `json:"kind"`
	BlockNumber     JSONInt64         `json:"blockNumber"`
	LogIndex        int               `json:"logIndex"`
	Timestamp       JSONInt64         `json:"timestamp"`
	Collateral      string            `json:"collateral"`
	Debt            string            `json:"debt"`
	Bond            string            `json:"bond"`
	BondRequirement string            `json:"bondRequirement,omitempty"`
	CollateralIndex string            `json:"collateralIndex,omitempty"`
	DebtIndex       string            `json:"debtIndex"`
	FixedLeg        string            `json:"fixedLeg"`
	FloatingLeg     string            `json:"floatingLeg"`
	Surplus         string            `json:"surplus"`
	LastUpdate      JSONInt64         `json:"lastUpdate"`
	VenueID         int               `json:"venueId"`
	Data            string            `json:"data"`
}

// PositionHealth holds server-side liquidatability estimates for open loans (polled every ~25 blocks).
type PositionHealth struct {
	ChainID          int       `json:"chainId,omitempty"`
	Pod              string    `json:"pod"`
	LiquidatableAt   JSONInt64 `json:"liquidatableAt"`   // maturity + overduePeriod + 1
	BondHealthFactor *float64  `json:"bondHealthFactor"` // bondLltv / drawdown (< 1.0 means bond is liquidatable; nil if no drawdown)
	VenueLiquidated  bool      `json:"venueLiquidated"`  // true if underlying venue (Aave/Spark/Morpho) liquidated the pod
	UpdatedAt        JSONInt64 `json:"updatedAt"`        // Block timestamp of the last poll
}

// PodHealth is a snapshot of pod state taken from the CHAIN (multicall+calc),
// migration 0002.
// Do not confuse it with pods: those are an event-based snapshot, here the
// values are live (bondRequirement/fixedLeg/... cannot be obtained from logs).
// NULL semantics: BondHealthFactor nil = unknown OR +Inf (no drawdown);
// VenueLiquidated nil = unknown (GraphQL lied).
type PodHealth struct {
	ChainID          int32
	Pod              string
	BlockNumber      int64     // chain block the snapshot was taken at
	SnapshotAt       time.Time // write time (primary key)
	Collateral       string
	Debt             string
	Bond             string
	BondRequirement  string
	FixedLeg         string
	FloatingLeg      string
	Surplus          string
	CollateralIndex  string
	DebtIndex        string
	BondHealthFactor *float64 // numeric(30,10); nil → NULL
	// BondDrawdown is the raw WAD drawdown (Iris.sol:732). It is persisted so
	// that a NULL BondHealthFactor can be told apart from "healthy, no drawdown"
	// (nil = no obligation, 0 = floatingLeg <= fixedLeg).
	BondDrawdown *string
	// BondHF is the canon-named twin of BondHealthFactor (same value, same
	// source: bondLltv / drawdown); both are served, the old JSON key stays.
	BondHF           *float64
	LiquidatableAt   int64
	VenueLiquidated  *bool // NULL = unknown
	Candidate        bool
	CandidateReasons []string // text[] (calc.Reason*)
}

// ExposureSplit is the pod count per exposure bucket — the summary line the
// UI must print instead of a bare status count (V4.3.3). It is derived from
// the balances, not from pods.status, so it cannot repeat a lifecycle marker
// as if it were a risk reading.
//
//	Debt     — debt > 0
//	BondOnly — debt = 0 ∧ bond > 0
//	Empty    — debt = 0 ∧ bond = 0 ∧ surplus = 0
//
// Debt + BondOnly + Empty == the pod count: a pod with debt = 0, bond = 0 and
// surplus > 0 would be dust, which the current dataset does not contain.
type ExposureSplit struct {
	Debt     int64 `json:"debt"`
	BondOnly int64 `json:"bond_only"`
	Empty    int64 `json:"empty"`
}

// StatusCounts aggregates the numbers behind GET /v1/status: the persisted
// sync cursor, the log-ingestion progress (max indexed event block) and the
// row counts. LastEventBlock is the head of indexed logs — the API never
// queries the chain, so this stands in for the "how far did we get" signal.
type StatusCounts struct {
	CursorBlock     int64     // sync_cursor.last_block
	CursorUpdatedAt time.Time // sync_cursor.updated_at
	LastEventBlock  int64     // max(position_events.block_number); 0 when no events
	Events          int64     // count(position_events)
	Pods            int64     // count(pods)
}

// FeeRecipientChange is one SetFeeRecipient from config_events: the block it
// took effect at and the new recipient (lowercase 0x…).
type FeeRecipientChange struct {
	Block   uint64
	Address string
}

// FeeRecipientLookup turns the SetFeeRecipient timeline into a block-aware
// resolver: the address of the LAST change at or before the given block.
//
// An empty string means "no recipient is configured at that block" — before
// the first SetFeeRecipient, or with an empty timeline. Callers must treat it
// as "keep everything in the claimable pool" and never as "zero".
//
// The timeline is sorted once; the resolver itself is a linear scan that
// stops at the first change past the block, which is O(1) for the single
// change mainnet has ever seen.
func FeeRecipientLookup(timeline []FeeRecipientChange) func(block uint64) string {
	sorted := append([]FeeRecipientChange(nil), timeline...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Block < sorted[j].Block })
	return func(block uint64) string {
		addr := ""
		for _, c := range sorted {
			if c.Block > block {
				break
			}
			addr = c.Address
		}
		return addr
	}
}

// BlmParam holds bond lock module curve parameters per debt token.
type BlmParam struct {
	Slope     string `json:"slope"`     // WAD 1e18
	Intercept string `json:"intercept"` // WAD 1e18
	Blm       struct {
		Address string `json:"address"`
	} `json:"blm"`
	Token Token `json:"token"`
}

// Token describes an ERC-20 token: on-chain metadata plus the quoted USD
// price.
type Token struct {
	ChainId  int      `json:"chainId,omitempty"`
	Address  string   `json:"address"`
	Name     string   `json:"name,omitempty"`
	Symbol   string   `json:"symbol"`
	Decimals int      `json:"decimals"`
	LogoUri  string   `json:"logoURI,omitempty"`
	PriceUsd *float64 `json:"priceUsd"`
}

// VenueAdapter points a position at its current lending venue adapter.
type VenueAdapter struct {
	VenueId int    `json:"venueId,omitempty"`
	Adapter string `json:"adapter"`
}

// JSONInt64 is an int64 that unmarshals from a JSON number or a quoted
// decimal string.
type JSONInt64 int64

// UnmarshalJSON parses the value, tolerating surrounding quotes.
func (n *JSONInt64) UnmarshalJSON(data []byte) error {
	value := strings.Trim(string(data), `"`)
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return fmt.Errorf("parse int64 %q: %w", value, err)
	}
	*n = JSONInt64(parsed)
	return nil
}

// Time returns n as a unix time.Time.
func (n JSONInt64) Time() time.Time {
	return time.Unix(int64(n), 0)
}

// NormalizeAddress trims surrounding whitespace and lowercases the address.
func NormalizeAddress(addr string) string {
	return strings.ToLower(strings.TrimSpace(addr))
}

// ValidateAddress checks for the 0x prefix and exactly 40 hex characters.
func ValidateAddress(s string) error {
	s = strings.TrimSpace(s)
	if len(s) != 42 {
		return fmt.Errorf("want 0x+40 hex, got len %d", len(s))
	}
	if !strings.EqualFold(s[:2], "0x") {
		return fmt.Errorf("want 0x prefix, got %q", s[:2])
	}
	for _, c := range s[2:] {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return fmt.Errorf("invalid hex char %q", c)
		}
	}
	return nil
}
