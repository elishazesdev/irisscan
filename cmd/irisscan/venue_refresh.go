package main

import (
	"context"
	"math/big"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/defi/iris"
	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/elishazesdev/irisscan/internal/provider/venue"
	"github.com/elishazesdev/irisscan/internal/storage/postgres"

	"github.com/ethereum/go-ethereum/common"
)

type podSource interface {
	AllNonResolved(ctx context.Context, chainID int32) ([]models.PodUpsert, error)
}

var _ podSource = (*postgres.Database)(nil)

func (a *app) startVenueRefresh(ctx context.Context) <-chan struct{} {
	loopCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	a.venueStop = cancel
	a.venueDone = done
	go a.venueRefreshLoop(loopCtx, done)
	return done
}

func (a *app) venueRefreshLoop(ctx context.Context, done chan struct{}) {
	defer close(done)

	interval := a.venue.Config().RefreshInterval
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		// A pass runs before the first tick so a freshly started process does
		// not serve every card from its per-pod fallback.
		a.venueRefreshPass(ctx, a.store)

		select {
		case <-ctx.Done():
			a.logger.Info("venue refresh stopped", "interval", interval)
			return
		case <-ticker.C:
		}
	}
}

func (a *app) venueRefreshPass(ctx context.Context, src podSource) {
	// A panic anywhere below must degrade this pass only — the loop keeps
	// ticking and the indexer keeps running.
	defer func() {
		if rec := recover(); rec != nil {
			a.logger.Error("venue refresh panic", "panic", rec)
		}
	}()
	if ctx.Err() != nil {
		return
	}

	started := time.Now()
	hdr, err := a.eth.HeaderByNumber(ctx, nil)
	if err != nil {
		a.logger.Warn("venue refresh: head header", "error", err)
		return
	}
	rows, err := src.AllNonResolved(ctx, int32(a.cfg.Network.ChainId))
	if err != nil {
		a.logger.Warn("venue refresh: load pods", "error", err)
		return
	}

	pods := make([]venue.PodState, 0, len(rows))
	for _, row := range rows {
		ven, verr := a.venues.VenueOf(row)
		if verr != nil {
			// Not an error for the pass: the pod simply has no adapter to read.
			a.logger.Debug("venue refresh: pod skipped", "pod", row.Pod, "error", verr)
			continue
		}
		pods = append(pods, venue.PodStateFromRow(row, ven))
	}

	// Refresh pins the reader to hdr.Number, which is what makes every later
	// Indices read (the card, the valuation) agree on one block.
	errs := a.venue.Refresh(ctx, hdr.Number.Int64(), pods)
	for _, e := range errs {
		a.logger.Warn("venue refresh: item failed",
			"pod", e.Pod, "venue_id", e.VenueID, "call", e.Call, "error", e.Err)
	}
	a.logger.Info("venue refresh",
		"block", hdr.Number.Int64(),
		"pods", len(pods),
		"errors", len(errs),
		"elapsed", time.Since(started).Round(time.Millisecond))
}

type venueOracle struct {
	reader *venue.Reader
}

func (o venueOracle) FreshIndices(ctx context.Context, row models.PodUpsert) (*big.Int, *big.Int, int64, bool) {
	if o.reader == nil || row.VenueID == nil {
		return nil, nil, 0, false
	}
	// Only the fields venue.PodStateFromIris reads: the two tokens identify the
	// market, venueID/venueData are the adapter's arguments.
	loan := iris.Loan{CollateralToken: row.CollateralToken, DebtToken: row.DebtToken}
	pos := iris.Position{VenueID: uint8(*row.VenueID)}
	if row.VenueData != nil && *row.VenueData != "" {
		pos.Data = common.FromHex(*row.VenueData)
	}
	collateralIndex, debtIndex, err := o.reader.Indices(ctx, row.Pod, loan, pos, time.Now())
	if err != nil {
		return nil, nil, 0, false
	}
	return collateralIndex, debtIndex, o.reader.Head(), true
}
