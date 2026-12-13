package models

import "time"

// LltvSource names where a venue LLTV came from. Both values are read from the
// chain on every cycle; neither is ever a constant of ours.
const (
	// LltvSourceAdapterCall = IVenueAdapter.lltv(collateralToken, debtToken, data).
	LltvSourceAdapterCall = "adapter_call"
	// LltvSourceMarketData = the 5th word of position.data (Morpho MarketParams.lltv).
	LltvSourceMarketData = "market_data"
)

// Fee provenance of pods.fee (column pods.fee_source).
const (
	// FeeSourceEvent = resolved from the indexer's own fee_eras (SetFee timeline).
	FeeSourceEvent = "event"
	// FeeSourceSubgraph = explicit fallback when no era covers the Take yet.
	FeeSourceSubgraph = "subgraph"
)

// VenueStateLatest is the freshest sampled state of ONE pod's lending venue —
// latest-only (PK chain_id, pod), written by the health worker from the same
// aggregate3 that fills pod_health.
//
// Provenance of every number is explicit: LltvSource says which call produced
// the threshold, BlockNumber/BlockTs pin the snapshot, FormulaVersion names the
// formulas behind the derived fields. Nil pointers are "not sampled", never 0.
type VenueStateLatest struct {
	ChainID     int32
	Pod         string
	BlockNumber int64
	BlockTs     int64

	VenueID int16
	Adapter string

	// Lltv is the collateral liquidation threshold (NOT bond_lltv).
	Lltv       *string
	LltvSource *string
	// LltvMismatch is true when market_data and adapter_call disagreed.
	LltvMismatch bool

	Price      *string
	PriceScale *string

	// VenueDebt / VenueCollateral come from IVenueAdapter.positionAssets —
	// the venue's own balances, which include accrued floating interest and
	// therefore differ from the IRIS principal (pods.debt).
	VenueDebt       *string
	VenueCollateral *string

	CollateralIndex *string
	DebtIndex       *string

	// Derived (WAD ratios and adapter-scale price), nil when the inputs are
	// missing.
	VenueHF               *string
	VenueLiquidationPrice *string
	IrisHF                *string

	// ABSENT by design: IVenueAdapter exposes no ltv()/apy()/utilization().
	BorrowApy   *string
	Utilization *string

	FormulaVersion string
	UpdatedAt      time.Time
}

// MarketRegistry is one enabled venue market, keyed by keccak256(data):
// Morpho carries (loanToken, collateralToken, oracle, irm, lltv) inside data,
// Aave/Spark use data = 0x, so their key is keccak256("") and covers every
// pair of the pool. Enabled mirrors Iris.isDataEnabled(data_hash).
type MarketRegistry struct {
	ChainID          int32
	DataHash         string
	VenueID          int16
	LoanToken        *string
	CollateralToken  *string
	Oracle           *string
	Irm              *string
	Lltv             *string
	Enabled          *bool
	EnabledCheckedAt *int64
	FirstSeenBlock   int64
}

// ConfigEvent is one protocol-level log (SetFee, SetVenueAdapter, EnableData,
// ...) routed by topic0 instead of being dropped. Append-only.
type ConfigEvent struct {
	ChainID     int32
	BlockNumber int64
	LogIndex    int32
	BlockTs     int64
	TxHash      []byte // 32
	Kind        string
	Payload     []byte // jsonb
	Topic0      string
}

// FeeEra is one protocol-fee epoch: from (block, logIndex) of a SetFee event
// onwards, the protocol fee equals FeeBP (contract units, WAD / BP).
type FeeEra struct {
	ChainID               int32
	EffectiveFromBlock    int64
	EffectiveFromLogIndex int32
	FeeBP                 int32
}

// UnroutedEvent is a log whose topic0 the decoder does not know — kept raw so
// a protocol upgrade can never silently drop events.
type UnroutedEvent struct {
	ChainID     int32
	BlockNumber int64
	LogIndex    int32
	Topic0      string
	Raw         []byte // jsonb
}
