package main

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
