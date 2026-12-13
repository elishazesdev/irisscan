package main

// The ONE place production decides analytics.Config — in particular
// FeeRecipientAt (V6.2/V7.1).
//
// It exists as a named function so the wiring is testable: a test that calls
// newAnalyticsConfig with the real config_events reader proves the resolver is
// non-nil on the same path the binary takes, instead of injecting its own
// closure and proving nothing.

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/elishazesdev/irisscan/internal/analytics"
)

func newAnalyticsConfig(
	ctx context.Context,
	chainID int32,
	sink analytics.Sink,
	src analytics.FeeRecipientSource,
	enricher analytics.TakeEnricher,
	logger *slog.Logger,
) (analytics.Config, error) {
	feeRecipientAt, err := analytics.NewFeeRecipientAt(ctx, src, chainID)
	if err != nil {
		return analytics.Config{}, fmt.Errorf("init fee recipient timeline: %w", err)
	}
	return analytics.Config{
		ChainID:        chainID,
		Sink:           sink,
		Enricher:       enricher,
		FeeRecipientAt: feeRecipientAt,
		Logger:         logger,
	}, nil
}
