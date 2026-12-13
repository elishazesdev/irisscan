package analytics

// Production wiring of the block-aware fee recipient (V6.2 / V7.1).
//
// The resolver must come from config_events — the same table the indexer
// writes SetFeeRecipient into — and it must be built by ONE function so that
// the test and cmd/irisscan cannot drift apart. A test that injects its own
// closure proves nothing about the wiring; a test that calls this function
// proves exactly what production does.

import (
	"context"

	"github.com/elishazesdev/irisscan/internal/models"
)

// FeeRecipientSource is the config_events reader the wiring needs.
// *postgres.Database implements it.
type FeeRecipientSource interface {
	// FeeRecipientTimeline returns every SetFeeRecipient of the chain,
	// oldest first.
	FeeRecipientTimeline(ctx context.Context, chainID int32) ([]models.FeeRecipientChange, error)
}

// NewFeeRecipientAt builds the resolver production hands to
// iris.Config.FeeRecipientAt.
//
// Returns (nil, nil) when the chain has no SetFeeRecipient at all — the
// documented V6.2 fallback where every claimable stays in
// 2120_Iris_Claimable_Pool. Any other answer is a non-nil function that
// resolves the recipient for a block from config_events.
func NewFeeRecipientAt(ctx context.Context, src FeeRecipientSource, chainID int32) (func(uint64) string, error) {
	if src == nil {
		return nil, nil
	}
	timeline, err := src.FeeRecipientTimeline(ctx, chainID)
	if err != nil {
		return nil, err
	}
	if len(timeline) == 0 {
		return nil, nil
	}
	return models.FeeRecipientLookup(timeline), nil
}
