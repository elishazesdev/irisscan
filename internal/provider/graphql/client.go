// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package graphql is the IRIS GraphQL client (imported as irisapi).
//
// Every operation lives as a .graphql document compiled into the binary and
// served from an in-memory store (see queries.go) — no filesystem access at
// call time. The transport (doGraphQL) normalizes failures into domain
// sentinel errors (ErrNotFound, ErrRateLimited, ErrUnavailable,
// ErrValidation, ErrPagination) so callers switch on errors.Is instead of
// parsing messages.
//
// Covered domains:
//
//  1. New open loans (loans): stores immutable parameters in memory and Postgres
//     (pod, borrower, solver, collateralToken, debtToken, fixedRate,
//     overdueRate, maturity, overduePeriod, venueBitmap, bondLltv)
//
//  2. Baseline state of positions (positions and positionHealths) - collateral,
//     debt, bond, bondRequirement, fixedLeg, floatingLeg, lastUpdate, venueId, venueLiquidated
//
//  3. Bond curve parameters: blmParamss from Blm contract: slope, intercept
package graphql

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/elishazesdev/irisscan/internal/domain"
	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/elishazesdev/irisscan/pkg/bufpool"

	"golang.org/x/time/rate"
)

const (
	// DefaultChainID is the chain the client queries (1 = ethereum).
	DefaultChainID = 1
	// MaxGraphQLLimit caps the page size requested from the API.
	MaxGraphQLLimit = 1000
)

// GraphQLRequest is the JSON body of a GraphQL POST request.
type GraphQLRequest struct {
	Query     string                 `json:"query"`
	Variables map[string]interface{} `json:"variables,omitempty"`
}

// GraphQLResponse is the standard GraphQL envelope: a typed data payload
// plus any errors reported alongside it.
type GraphQLResponse[T any] struct {
	Data   *T             `json:"data"`
	Errors []GraphQLError `json:"errors,omitempty"`
}

type GraphQLError struct {
	Message string `json:"message"`
}

func (e GraphQLError) Error() string {
	return e.Message
}

// Page is one cursor-paginated page of a connection.
type Page[T any] struct {
	TotalCount int      `json:"totalCount"`
	Items      []T      `json:"items"`
	PageInfo   PageInfo `json:"pageInfo"`
}

// PageInfo carries the cursors marking a page of a paginated connection.
type PageInfo struct {
	HasNextPage     bool   `json:"hasNextPage"`
	HasPreviousPage bool   `json:"hasPreviousPage"`
	StartCursor     string `json:"startCursor"`
	EndCursor       string `json:"endCursor"`
}

// Client talks to the IRIS GraphQL endpoint with rate limiting, 429 retries
// and per-request traffic logging.
type Client struct {
	httpClient HttpClient
	cfg        *Config
	bufPool    *bufpool.Pool
	logger     *slog.Logger
}

type Config struct {
	Endpoint          string
	Logger            *slog.Logger
	Burst             int
	RequestsPerSecond int
	MaxRetries        int
	HttpTimeout       time.Duration
}

type Option func(c *Config)

// WithEndpoint sets the GraphQL endpoint URL.
func WithEndpoint(u string) Option {
	return func(c *Config) {
		c.Endpoint = u
	}
}

// WithMaxRetries sets how many times a 429 response is retried.
func WithMaxRetries(i int) Option {
	return func(c *Config) {
		c.MaxRetries = i
	}
}

// WithBurst sets the token bucket burst of the rate limiter.
func WithBurst(i int) Option {
	return func(c *Config) {
		c.Burst = i
	}
}

// WithRequestsPerSecond sets the sustained request rate of the limiter.
func WithRequestsPerSecond(i int) Option {
	return func(c *Config) {
		c.RequestsPerSecond = i
	}
}

// WithHttpTimeout sets the HTTP timeout of the transport.
func WithHttpTimeout(d time.Duration) Option {
	return func(c *Config) {
		c.HttpTimeout = d
	}
}

// WithLogger sets the client logger.
func WithLogger(lg *slog.Logger) Option {
	return func(c *Config) {
		c.Logger = lg
	}
}

func New(opts ...Option) (*Client, error) {
	cfg := new(Config)
	for _, opt := range opts {
		opt(cfg)
	}

	if len(cfg.Endpoint) == 0 {
		return nil, fmt.Errorf("empty endpoint")
	}
	if cfg.HttpTimeout <= 0 {
		cfg.HttpTimeout = 15 * time.Second
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}

	throttledClient := newThrottledClient(cfg.RequestsPerSecond, cfg.Burst, cfg.MaxRetries)
	throttledClient.Timeout = cfg.HttpTimeout

	return &Client{
		httpClient: newTrafficLoggingMiddleware(throttledClient, cfg.Logger),
		cfg:        cfg,
		bufPool:    bufpool.New(512*1024, 2*1024*1024),
		logger:     cfg.Logger,
	}, nil
}

type metaResponse struct {
	Meta *struct {
		Status json.RawMessage `json:"status"`
	} `json:"_meta"`
}

// Status returns the indexer status from _meta.status (e.g. "synced",
// "syncing"). A missing, null or empty status is reported as
// domain.ErrUnavailable; a non-string token is returned verbatim.
func (c *Client) Status(ctx context.Context) (string, error) {
	res, err := executeGQL[metaResponse](ctx, c, query("status"), nil)
	if err != nil {
		return "", err
	}
	if res.Meta == nil || len(res.Meta.Status) == 0 {
		return "", fmt.Errorf("%w: empty _meta.status", domain.ErrGraphQLUnavailable)
	}
	var s string
	if err := json.Unmarshal(res.Meta.Status, &s); err != nil {
		// Non-string token (number/object): expose it verbatim.
		return string(res.Meta.Status), nil
	}
	// json.Unmarshal accepts null as a no-op for strings, so an explicit
	// empty check is required to reject both `null` and `""`.
	if s == "" {
		return "", fmt.Errorf("%w: empty _meta.status", domain.ErrGraphQLUnavailable)
	}
	return s, nil
}

type pingResponse struct {
	Typename string `json:"__typename"`
}

// Ping is a cheap round-trip probe: it fails whenever the endpoint is
// unreachable or answers with a GraphQL error.
func (c *Client) Ping(ctx context.Context) error {
	_, err := executeGQL[pingResponse](ctx, c, query("ping"), nil)
	return err
}

type tokensResponse struct {
	Tokens Page[models.Token] `json:"tokens"`
}

// Tokens fetches the token registry (address, symbol, decimals, price).
func (c *Client) Tokens(ctx context.Context, limit int) ([]models.Token, error) {
	return fetchCursorPages(ctx, c, limit, query("tokens"), nil,
		func(r *tokensResponse) Page[models.Token] { return r.Tokens })
}

type venueAdaptersResponse struct {
	VenueAdapters Page[models.VenueAdapter] `json:"venueAdapters"`
}

// VenueAdapters fetches the venueId -> adapter mapping of the protocol.
func (c *Client) VenueAdapters(ctx context.Context, limit int) ([]models.VenueAdapter, error) {
	return fetchCursorPages(ctx, c, limit, query("venue_adapters"), nil,
		func(r *venueAdaptersResponse) Page[models.VenueAdapter] { return r.VenueAdapters })
}

// maxPodsPerQuery caps the address count of one positions_by_pods batch.
const maxPodsPerQuery = 256

// PositionsByPods is one batch query instead of N PositionById calls: it
// normalizes and deduplicates the addresses, drops blanks, chunks the rest
// at maxPodsPerQuery and concatenates the pages. Empty input sends nothing.
func (c *Client) PositionsByPods(ctx context.Context, pods []string) ([]models.Position, error) {
	seen := make(map[string]struct{}, len(pods))
	uniq := make([]string, 0, len(pods))
	for _, p := range pods {
		n := models.NormalizeAddress(p)
		if n == "" {
			continue // blank input is not a pod address
		}
		if _, dup := seen[n]; dup {
			continue
		}
		seen[n] = struct{}{}
		uniq = append(uniq, n)
	}
	if len(uniq) == 0 {
		return nil, nil
	}

	var out []models.Position
	for i := 0; i < len(uniq); i += maxPodsPerQuery {
		end := min(i+maxPodsPerQuery, len(uniq))
		items, err := fetchCursorPages(ctx, c, MaxGraphQLLimit, query("positions_by_pods"),
			map[string]interface{}{"pods": uniq[i:end]},
			func(r *positionsResponse) Page[models.Position] { return r.Positions })
		if err != nil {
			return nil, err
		}
		out = append(out, items...)
	}
	return out, nil
}

// LoansByParty fetches all loans where the address is the borrower or the
// solver; the address is normalized before it goes on the wire.
func (c *Client) LoansByParty(ctx context.Context, address string, limit int) ([]models.Loan, error) {
	return fetchCursorPages(ctx, c, limit, query("loans_by_party"),
		map[string]interface{}{"party": models.NormalizeAddress(address)},
		func(r *loansResponse) Page[models.Loan] { return r.Loans })
}

// RawQuery is the escape hatch for new schema fields without a client
// release: out must be a pointer to the destination value, or nil when only
// the transport check (status/envelope/errors) is needed.
func (c *Client) RawQuery(ctx context.Context, q string, vars map[string]any, out any) error {
	if out == nil {
		return doGraphQL(ctx, c, q, vars, func([]byte) error { return nil })
	}
	return doGraphQL(ctx, c, q, vars, func(data []byte) error {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("unmarshal data: %w", err)
		}
		return nil
	})
}

// TokensFromLoans collects unique tokens from already downloaded loans.
func TokensFromLoans(loans []models.Loan) []models.Token {
	seen := make(map[string]struct{}, len(loans)*2)
	out := make([]models.Token, 0, len(loans)*2)
	add := func(t models.Token) {
		key := models.NormalizeAddress(t.Address)
		if key == "" {
			return
		}
		if _, ok := seen[key]; ok {
			return
		}
		seen[key] = struct{}{}
		t.Address = key
		out = append(out, t)
	}
	for _, l := range loans {
		add(l.CollateralToken)
		add(l.DebtToken)
	}
	return out
}

// VenueAdaptersFromPositions collects unique (venueId → adapter)
// from positions where venueAdapter is already revealed.
func VenueAdaptersFromPositions(positions []models.Position) []models.VenueAdapter {
	seen := make(map[string]struct{}, 4)
	out := make([]models.VenueAdapter, 0, 4)
	for _, p := range positions {
		if p.VenueAdapter == nil || p.VenueAdapter.Adapter == "" {
			continue
		}
		key := fmt.Sprintf("%d:%s", p.VenueAdapter.VenueId, models.NormalizeAddress(p.VenueAdapter.Adapter))
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, *p.VenueAdapter)
	}
	return out
}

type loansResponse struct {
	Loans Page[models.Loan] `json:"loans"`
}

type singleLoanResponse struct {
	Loan *models.Loan `json:"loan"`
}

// Loans fetches loans of the default chain ordered by pod address.
func (c *Client) Loans(ctx context.Context, limit int) ([]models.Loan, error) {
	return fetchCursorPages(ctx, c, limit, query("loans"), nil, func(r *loansResponse) Page[models.Loan] {
		return r.Loans
	})
}

// LoanById fetches a single loan by its pod address (normalized before the
// query); a missing loan maps to domain.ErrNotFound.
func (c *Client) LoanById(ctx context.Context, pod string) (*models.Loan, error) {
	vars := map[string]interface{}{
		"chainId": DefaultChainID,
		"pod":     models.NormalizeAddress(pod),
	}
	res, err := executeGQL[singleLoanResponse](ctx, c, query("loan_by_id"), vars)
	if err != nil {
		return nil, err
	}
	if res.Loan == nil {
		return nil, fmt.Errorf("%w: loan not found for pod %s", domain.ErrGraphQLNotFound, pod)
	}
	return res.Loan, nil
}

type positionsResponse struct {
	Positions Page[models.Position] `json:"positions"`
}

type singlePositionResponse struct {
	Position *models.Position `json:"position"`
}

// AllOpenPositions fetches all currently open positions (where at least one balance > 0).
func (c *Client) AllOpenPositions(ctx context.Context, limit int) ([]models.Position, error) {
	return fetchCursorPages(ctx, c, limit,
		query("open_positions"), nil, func(r *positionsResponse) Page[models.Position] {
			return r.Positions
		})
}

// AllHistoricalPositions fetches all positions ever created (including resolved ones).
func (c *Client) AllHistoricalPositions(ctx context.Context, limit int) ([]models.Position, error) {
	return fetchCursorPages(ctx, c, limit, query("historical_positions"), nil, func(r *positionsResponse) Page[models.Position] {
		return r.Positions
	})
}

// PositionById fetches the current snapshot of a specific pod position (works for both open and resolved pods).
func (c *Client) PositionById(ctx context.Context, pod string) (*models.Position, error) {
	vars := map[string]interface{}{
		"chainId": DefaultChainID,
		"pod":     models.NormalizeAddress(pod),
	}
	res, err := executeGQL[singlePositionResponse](ctx, c, query("position_by_id"), vars)
	if err != nil {
		return nil, err
	}
	if res.Position == nil {
		return nil, fmt.Errorf("%w: position not found for pod %s", domain.ErrGraphQLNotFound, pod)
	}
	return res.Position, nil
}

type positionEventsResponse struct {
	PositionEvents Page[models.PositionEvent] `json:"positionEvents"`
}

// PositionEvents fetches the events of one pod, returned in chain order.
func (c *Client) PositionEvents(ctx context.Context, pod string, limit int) ([]models.PositionEvent, error) {
	extraVars := map[string]interface{}{
		"pod": models.NormalizeAddress(pod),
	}
	events, err := fetchCursorPages(ctx, c, limit, query("position_events_by_pod"), extraVars, func(r *positionEventsResponse) Page[models.PositionEvent] {
		return r.PositionEvents
	})
	if err != nil {
		return nil, err
	}
	sortPositionEvents(events)
	return events, nil
}

// Liquidations returns historical liquidation events across the protocol:
// - EventKindLiquidate (overdue loan liquidation)
// - EventKindLiquidateBond (solver bond liquidation)
// - EventKindRebase (recognition of external venue liquidation)
func (c *Client) Liquidations(ctx context.Context, limit int) ([]models.PositionEvent, error) {
	extraVars := map[string]interface{}{
		"kinds": []string{
			string(models.EventKindLiquidate),
			string(models.EventKindLiquidateBond),
			string(models.EventKindRebase),
		},
	}
	events, err := fetchCursorPages(ctx, c, limit, query("position_events_by_kinds"), extraVars, func(r *positionEventsResponse) Page[models.PositionEvent] {
		return r.PositionEvents
	})
	if err != nil {
		return nil, err
	}
	sortPositionEvents(events)
	return events, nil
}

// sortPositionEvents ensures deterministic chain order by (blockNumber, logIndex).
func sortPositionEvents(events []models.PositionEvent) {
	slices.SortFunc(events, func(a, b models.PositionEvent) int {
		if c := cmp.Compare(a.BlockNumber, b.BlockNumber); c != 0 {
			return c
		}
		return cmp.Compare(a.LogIndex, b.LogIndex)
	})
}

type positionHealthsResponse struct {
	PositionHealths Page[models.PositionHealth] `json:"positionHealths"`
}

// AllPositionHealths fetches health rows for all open loans in the protocol.
func (c *Client) AllPositionHealths(ctx context.Context, limit int) ([]models.PositionHealth, error) {
	return fetchCursorPages(ctx, c, limit, query("position_healths"), nil, func(r *positionHealthsResponse) Page[models.PositionHealth] {
		return r.PositionHealths
	})
}

// LiquidationCandidates returns open positions that match any of the 3 liquidation/action criteria:
//  1. Solver bond health factor <= maxBondHealthFactor (e.g., 1.05 for early warning, 1.0 for liquidatable)
//  2. Loan is past maturity + overduePeriod (liquidatableAt <= nowUnix)
//  3. Underlying venue liquidated the position (venueLiquidated == true, awaiting rebase)
func (c *Client) LiquidationCandidates(
	ctx context.Context,
	maxBondHealthFactor float64,
	nowUnix int64,
	limit int,
) ([]models.PositionHealth, error) {
	extraVars := map[string]interface{}{
		"maxBondHealthFactor": maxBondHealthFactor,
		"now":                 strconv.FormatInt(nowUnix, 10),
	}
	return fetchCursorPages(ctx, c, limit, query("liquidation_candidates"), extraVars, func(r *positionHealthsResponse) Page[models.PositionHealth] {
		return r.PositionHealths
	})
}

type blmParamsResponse struct {
	BlmParams Page[models.BlmParam] `json:"blmParamss"`
}

// BlmParams fetches Bond Lock Module curve parameters (slope & intercept per debt token).
func (c *Client) BlmParams(ctx context.Context, limit int) ([]models.BlmParam, error) {
	return fetchCursorPages(ctx, c, limit, query("blm_params"), nil, func(r *blmParamsResponse) Page[models.BlmParam] {
		return r.BlmParams
	})
}

// DefaultMaxPages caps cursor pagination so a misbehaving server that always
// claims hasNextPage cannot spin the client forever.
const DefaultMaxPages = 512

// fetchCursorPages walks a cursor-paginated connection and concatenates the
// items. It defends against pagination loops (duplicate cursors, non-empty
// pages promised but never delivered) and checks ctx between pages.
func fetchCursorPages[Resp any, Item any](
	ctx context.Context,
	c *Client,
	limit int,
	q string,
	extraVars map[string]interface{},
	extract func(*Resp) Page[Item],
) ([]Item, error) {
	limit = c.validLimit(limit)
	maxPages := DefaultMaxPages

	var (
		allItems    []Item
		afterCursor string
		seen        = make(map[string]struct{}, 8)
	)

	for page := 1; ; page++ {
		if page > maxPages {
			return nil, fmt.Errorf("%w: exceeded %d pages for %q", domain.ErrGraphQLPagination, maxPages, q)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		vars := make(map[string]interface{}, len(extraVars)+2)
		for k, v := range extraVars {
			vars[k] = v
		}
		vars["limit"] = limit
		if afterCursor != "" {
			vars["after"] = afterCursor
		}

		respData, err := executeGQL[Resp](ctx, c, q, vars)
		if err != nil {
			return nil, err
		}

		p := extract(respData)
		if allItems == nil && p.TotalCount > 0 {
			allItems = make([]Item, 0, min(p.TotalCount, limit*maxPages))
		}
		allItems = append(allItems, p.Items...)

		if !p.PageInfo.HasNextPage || p.PageInfo.EndCursor == "" {
			break
		}

		cur := p.PageInfo.EndCursor
		if _, dup := seen[cur]; dup {
			return nil, fmt.Errorf("%w: duplicate cursor %q in %q", domain.ErrGraphQLPagination, cur, q)
		}
		seen[cur] = struct{}{}
		afterCursor = cur

		if len(p.Items) == 0 {
			return nil, fmt.Errorf("%w: hasNextPage=true but empty page (cursor %q) in %q",
				domain.ErrGraphQLPagination, cur, q)
		}
	}

	return allItems, nil
}

// doGraphQL is the unified transport: marshal request → HTTP POST → status
// classification → envelope unpack → handle(data). handle receives the
// already-unpacked raw `data` payload and returns the decoding result;
// every failure is normalized into a domain sentinel error.
func doGraphQL(
	ctx context.Context,
	c *Client,
	q string,
	vars map[string]any,
	handle func(data []byte) error,
) error {
	bodyBytes, err := json.Marshal(GraphQLRequest{Query: q, Variables: vars})
	if err != nil {
		return fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.Endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "irisscan/0.1")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		return fmt.Errorf("%w: http do: %v", domain.ErrGraphQLUnavailable, err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			c.logger.ErrorContext(ctx, "failed close response body", slog.Any("error", err))
		}
	}()

	return c.bufPool.Execute(resp.Body, func(body []byte) error {
		if resp.StatusCode != http.StatusOK {
			return domain.GraphQLClassifyStatus(resp.StatusCode, truncate(string(body), 512))
		}
		if len(body) == 0 {
			return fmt.Errorf("%w: empty response body", domain.ErrGraphQLUnavailable)
		}

		var env struct {
			Data   json.RawMessage `json:"data"`
			Errors []GraphQLError  `json:"errors"`
		}
		if err := json.Unmarshal(body, &env); err != nil {
			return fmt.Errorf("%w: unmarshal envelope: %v", domain.ErrGraphQLUnavailable, err)
		}
		if len(env.Errors) > 0 {
			return domain.GraphQLClassifyMessage(env.Errors[0].Message)
		}
		if len(env.Data) == 0 || string(env.Data) == "null" {
			return fmt.Errorf("%w: empty data in graphql response", domain.ErrGraphQLUnavailable)
		}
		return handle(env.Data)
	})
}

// executeGQL runs a query and decodes the data payload into T.
func executeGQL[T any](ctx context.Context, c *Client, q string, vars map[string]any) (*T, error) {
	var out *T
	err := doGraphQL(ctx, c, q, vars, func(data []byte) error {
		var v T
		if err := json.Unmarshal(data, &v); err != nil {
			return fmt.Errorf("unmarshal data: %w", err)
		}
		out = &v
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// truncate bounds a body snippet to n bytes before it lands in an error,
// keeping huge error pages out of the logs.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}

// validLimit clamps the requested page size to [1, MaxGraphQLLimit].
func (c *Client) validLimit(l int) int {
	if l <= 0 {
		return 1
	}

	if l > MaxGraphQLLimit {
		return MaxGraphQLLimit
	}

	return l
}

// rateLimitThrottler wraps a standard RoundTripper with rate limiting and
// 429 retries.
type rateLimitThrottler struct {
	limiter    *rate.Limiter
	next       http.RoundTripper
	maxRetries int
}

// newThrottledClient builds an http.Client with a rate limiter and 429
// retries (defaults: 20 req/s, burst 1, no negative retry counts).
func newThrottledClient(reqsPerSec int, burst int, maxRetries int) *http.Client {
	if reqsPerSec <= 0 {
		reqsPerSec = 20
	}
	if burst <= 0 {
		burst = 1
	}
	if maxRetries < 0 {
		maxRetries = 0
	}

	return &http.Client{
		Transport: &rateLimitThrottler{
			limiter:    rate.NewLimiter(rate.Limit(reqsPerSec), burst),
			next:       http.DefaultTransport,
			maxRetries: maxRetries,
		},
	}
}

// RoundTrip waits for a rate limit token, retries 429 responses up to
// maxRetries honoring the reset headers, and passes other responses through.
func (t *rateLimitThrottler) RoundTrip(req *http.Request) (*http.Response, error) {
	var (
		resp *http.Response
		err  error
	)

	for i := 0; i <= t.maxRetries; i++ {
		if err := t.limiter.Wait(req.Context()); err != nil {
			return nil, err
		}

		// Restoring the request body for resubmission
		if i > 0 && req.GetBody != nil {
			req.Body, err = req.GetBody()
			if err != nil {
				return nil, fmt.Errorf("failed to reset request body: %w", err)
			}
		}

		resp, err = t.next.RoundTrip(req)
		if err != nil {
			return nil, err
		}

		// If not 429 return
		if resp.StatusCode != http.StatusTooManyRequests {
			return resp, nil
		}

		// Retries exhausted: hand the 429 back with an intact body so the
		// caller can read and report it (RoundTripper contract).
		if i == t.maxRetries {
			return resp, nil
		}

		// Drain and close before retrying so the connection can be reused.
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()

		waitDuration := parseResetDuration(resp.Header)

		select {
		case <-time.After(waitDuration):
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	}

	return resp, err
}

// parseResetDuration returns the backoff from Retry-After or RateLimit-Reset
// (plus 100ms), falling back to 1.1s.
func parseResetDuration(h http.Header) time.Duration {
	// Priority 1: standard Retry-After header
	if retryAfter := h.Get("Retry-After"); retryAfter != "" {
		if sec, err := strconv.Atoi(retryAfter); err == nil && sec > 0 {
			return time.Duration(sec)*time.Second + 100*time.Millisecond
		}
	}

	// Priority 2: RateLimit-Reset header (seconds until the window resets)
	if reset := h.Get("RateLimit-Reset"); reset != "" {
		if sec, err := strconv.Atoi(reset); err == nil && sec > 0 {
			return time.Duration(sec)*time.Second + 100*time.Millisecond
		}
	}

	// Fallback
	return 1100 * time.Millisecond
}
