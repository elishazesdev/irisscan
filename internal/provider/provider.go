// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package provider routes data access across interchangeable Sources: the
// Router tries them in order and falls back on retryable failures, while the
// Engine wires the indexing loop over a Source and a storage backend.
package provider

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/elishazesdev/irisscan/internal/domain"
	"github.com/elishazesdev/irisscan/internal/models"
)

// Source is everything the indexer knows: a GraphQL client, an RPC node or
// (later) a local cache — all implement this single interface.
type Source interface {
	Name() string
	Ping(ctx context.Context) error
	Status(ctx context.Context) (string, error)

	Loans(ctx context.Context, limit int) ([]models.Loan, error)
	LoanById(ctx context.Context, pod string) (*models.Loan, error)
	LoansByParty(ctx context.Context, address string, limit int) ([]models.Loan, error)

	AllOpenPositions(ctx context.Context, limit int) ([]models.Position, error)
	AllHistoricalPositions(ctx context.Context, limit int) ([]models.Position, error)
	PositionById(ctx context.Context, pod string) (*models.Position, error)
	PositionsByPods(ctx context.Context, pods []string) ([]models.Position, error)

	PositionEvents(ctx context.Context, pod string, limit int) ([]models.PositionEvent, error)
	Liquidations(ctx context.Context, limit int) ([]models.PositionEvent, error)
	AllPositionHealths(ctx context.Context, limit int) ([]models.PositionHealth, error)
	LiquidationCandidates(ctx context.Context, maxBondHealthFactor float64, nowUnix int64, limit int) ([]models.PositionHealth, error)

	BlmParams(ctx context.Context, limit int) ([]models.BlmParam, error)
	Tokens(ctx context.Context, limit int) ([]models.Token, error)
	VenueAdapters(ctx context.Context, limit int) ([]models.VenueAdapter, error)

	RawQuery(ctx context.Context, q string, vars map[string]any, out any) error
}

// Router tries the sources in order: the first success wins.
type Router struct {
	sources []Source
	log     *slog.Logger
}

func NewRouter(log *slog.Logger, sources ...Source) *Router {
	if log == nil {
		log = slog.Default()
	}
	return &Router{sources: sources, log: log}
}

// Do runs fn against the sources in order for side effects (no result
// value): the first success wins, non-retryable errors stop the chain.
func (r *Router) Do(ctx context.Context, op string, fn func(Source) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	var last error
	for _, s := range r.sources {
		err := fn(s)
		if err == nil {
			return nil
		}

		if !domain.GraphQLRetryable(err) {
			return err
		}

		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}

		last = err
		r.log.WarnContext(ctx, "source failed, falling back",
			slog.String("op", op),
			slog.String("source", s.Name()),
			slog.Any("err", err),
		)
	}
	return fmt.Errorf("%s: all sources failed: %w", op, last)
}

// Call is Do with a return value.
func Call[T any](
	ctx context.Context,
	r *Router,
	op string,
	fn func(Source) (T, error),
) (T, error) {
	var zero T
	out := zero
	err := r.Do(ctx, op, func(s Source) error {
		v, err := fn(s)
		if err != nil {
			return err
		}
		out = v
		return nil
	})
	if err != nil {
		return zero, err
	}
	return out, nil
}

// panicSource is a placeholder Source that panics when used.
type panicSource struct{ what string }

// Panic returns a Source stub that panics on any use, making a missing
// fallback loud instead of silent.
func Panic(what string) Source { return panicSource{what: what} }

func (p panicSource) fail() {
	panic("no fallback provider for " + p.what)
}

func (p panicSource) Name() string { return "panic-stub(" + p.what + ")" }

func (p panicSource) Ping(context.Context) error { p.fail(); return nil }

func (p panicSource) Status(context.Context) (string, error) { p.fail(); return "", nil }

func (p panicSource) Loans(context.Context, int) ([]models.Loan, error) { p.fail(); return nil, nil }

func (p panicSource) LoanById(context.Context, string) (*models.Loan, error) {
	p.fail()
	return nil, nil
}

func (p panicSource) LoansByParty(context.Context, string, int) ([]models.Loan, error) {
	p.fail()
	return nil, nil
}

func (p panicSource) AllOpenPositions(context.Context, int) ([]models.Position, error) {
	p.fail()
	return nil, nil
}

func (p panicSource) AllHistoricalPositions(context.Context, int) ([]models.Position, error) {
	p.fail()
	return nil, nil
}

func (p panicSource) PositionById(context.Context, string) (*models.Position, error) {
	p.fail()
	return nil, nil
}

func (p panicSource) PositionsByPods(context.Context, []string) ([]models.Position, error) {
	p.fail()
	return nil, nil
}

func (p panicSource) PositionEvents(context.Context, string, int) ([]models.PositionEvent, error) {
	p.fail()
	return nil, nil
}

func (p panicSource) Liquidations(context.Context, int) ([]models.PositionEvent, error) {
	p.fail()
	return nil, nil
}

func (p panicSource) AllPositionHealths(context.Context, int) ([]models.PositionHealth, error) {
	p.fail()
	return nil, nil
}

func (p panicSource) LiquidationCandidates(context.Context, float64, int64, int) ([]models.PositionHealth, error) {
	p.fail()
	return nil, nil
}

func (p panicSource) BlmParams(context.Context, int) ([]models.BlmParam, error) {
	p.fail()
	return nil, nil
}

func (p panicSource) Tokens(context.Context, int) ([]models.Token, error) { p.fail(); return nil, nil }

func (p panicSource) VenueAdapters(context.Context, int) ([]models.VenueAdapter, error) {
	p.fail()
	return nil, nil
}

func (p panicSource) RawQuery(context.Context, string, map[string]any, any) error {
	p.fail()
	return nil
}
