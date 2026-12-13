// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/elishazesdev/irisscan/internal/config"
	"github.com/elishazesdev/irisscan/internal/models"

	"github.com/gin-contrib/sessions"
	"github.com/gin-contrib/sessions/cookie"
	"github.com/gin-gonic/gin"
)

// Store is the read-only data access behind the v1 endpoints. It is
// implemented by *postgres.Database. Every method filters by chainID. List
// methods take the decoded keyset of the previous page (hasCursor=false means
// first page) and return hasMore, from which the handler derives next_cursor.
type Store interface {
	StatusCounts(ctx context.Context, chainID int32) (models.StatusCounts, error)
	ListPods(ctx context.Context, chainID int32, status string, limit int, hasCursor bool, afterStateBlock int64, afterPod string) ([]models.PodUpsert, bool, error)
	GetPod(ctx context.Context, chainID int32, pod string) (*models.PodUpsert, *models.PodHealth, error)
	// PodByIdFull is the single read behind the HTML loan card: snapshot +
	// computed analytics + ledger postings. nil, nil when the pod is unknown.
	PodByIdFull(ctx context.Context, chainID int32, pod string) (*models.PodCard, error)
	ListPodEvents(ctx context.Context, chainID int32, pod string, limit int, hasCursor bool, afterBlock int64, afterLogIndex int32) ([]models.EventRow, bool, error)
	LatestPodHealth(ctx context.Context, chainID int32, candidateOnly bool, limit int, hasCursor bool, afterPod string) ([]models.PodHealth, bool, error)
	PodHealthHistory(ctx context.Context, chainID int32, pod string, from, to *int64, limit int) ([]models.PodHealth, error)
	// StatusBreakdown is HTML/SSE-only (the capacity bar and the SSE tick
	// payload); the JSON /v1 handlers must NOT call it. PodHealthByPods serves
	// both the HTML registry and the JSON list, which needs the last snapshot
	// for bond_requirement (T4).
	StatusBreakdown(ctx context.Context, chainID int32) (map[string]int64, error)
	// ExposureSplit is the HTML-only balance split behind the summary line
	// "N with debt · M bond only · K empty" (V4.3.3); the JSON /v1
	// handlers must NOT call it.
	ExposureSplit(ctx context.Context, chainID int32) (models.ExposureSplit, error)
	PodHealthByPods(ctx context.Context, chainID int32, pods []string) (map[string]models.PodHealth, error)

	// Venue/market reads behind GET /v1/pods (T2/T5): the latest venue snapshot
	// per pod, one market row by its data hash, and the replayed analytics card
	// (the fallback source of bond_requirement).
	VenueStateByPods(ctx context.Context, chainID int32, pods []string) (map[string]models.VenueStateLatest, error)
	MarketByHash(ctx context.Context, chainID int32, dataHash string) (*models.MarketRegistry, error)
	PodAnalyticsByPods(ctx context.Context, chainID int32, pods []string) (map[string]models.PodAnalytics, error)
}

// VenueIndices is the read-only slice of the venue oracle the loan card needs.
// It is declared here, on the consumer side, so api_test.go can fake it the way
// it fakes Store — the package never imports the reader.
//
// A nil oracle, or ok=false, means "no value": the template renders "—". The
// card never shows a number that was not actually read.
type VenueIndices interface {
	// FreshIndices reads adapter.indices for one pod at the reader's pinned
	// block. block is 0 when the value could not be read.
	FreshIndices(ctx context.Context, row models.PodUpsert) (collateralIndex, debtIndex *big.Int, block int64, ok bool)
}

type Mode string

const (
	ModeDebug   Mode = "debug"
	ModeRelease Mode = "release"
	ModeTest    Mode = "test"
)

// Config holds the HTTP server settings. Field semantics mirror
// config.APIConfig (yaml key "api"), but this type is owned by package api so
// the API stays independent of the config package.
type Config struct {
	ServerName string
	// Address is the listen address, e.g. "127.0.0.1:8080".
	Address string
	// Mode is the gin run mode: "debug" | "release" | "test". Empty or an
	// unknown value falls back to "release" (quiet route registration); the
	// dev/prod split in cmd/irisscan sets it from -env. It is applied before
	// the routes are registered so [GIN-debug] lines never pollute tests.
	Mode string
	// SecretKey is a crucial element in protecting a website (sessions_store).
	// Cannot be empty or simple in production.
	SecretKey string
	// RateLimitRPS is the per-IP token-bucket refill rate; 0 = disabled.
	// Unlike config.APIConfig.RateLimitRPS this is a plain float64: 0 is the
	// "off" sentinel, no pointer needed.
	RateLimitRPS float64
	// RateLimitBurst is the per-IP token-bucket burst; used only when
	// RateLimitRPS > 0 (must be positive, otherwise every request is denied).
	RateLimitBurst int
	// CORSOrigins lists allowed Origin values; a "*" entry allows any origin.
	// Empty → no CORS headers are emitted at all (the site is same-origin).
	CORSOrigins []string
	// TrustedProxies is the reverse-proxy allowlist (plain IPs or CIDRs) gin
	// resolves the client IP against; empty → trust nobody, the client IP is
	// the TCP peer. See config.APIConfig.TrustedProxies for the topology.
	TrustedProxies []string
	// TrustedPlatform names an edge header gin prefers over X-Forwarded-For
	// (e.g. gin.PlatformCloudflare); empty → unused. gin reads it
	// unconditionally, so it is only safe behind an edge that overwrites it.
	TrustedPlatform string
	// AllowNoOrigin lets a non-browser client (neither Origin nor Referer)
	// pass the CSRF origin check on non-safe methods; false → denied.
	AllowNoOrigin bool
	// ReadTimeout bounds header reads on the underlying http.Server.
	ReadTimeout time.Duration
	// IdleTimeout bounds keep-alive idle connections.
	IdleTimeout time.Duration
	// ShutdownTimeout bounds http.Server.Shutdown after the context is
	// cancelled; <= 0 falls back to 5s.
	ShutdownTimeout time.Duration
	// SSEInterval is the tick period of GET /v1/stream; <= 0 disables the
	// endpoint (404). Mapped from config.APIConfig.SSEInterval in main.
	SSEInterval time.Duration
	// SSEHeartbeat is the period of the `: ping` comment frames that keep
	// proxies from dropping an idle stream; <= 0 → 15s (default in New). A
	// heartbeat is sent only when nothing else was written in the period.
	SSEHeartbeat time.Duration
	// SSEMaxConnections caps concurrent GET /v1/stream connections;
	// <= 0 → 256 (default in New). An over-cap client is rejected with a 503
	// JSON error before any stream header is written.
	SSEMaxConnections int
	// SSEMaxConnectionsPerIP caps concurrent streams per client address;
	// <= 0 → 16 (default in New). One IP can otherwise take the whole
	// SSEMaxConnections budget and lock everyone else out of the live feed.
	SSEMaxConnectionsPerIP int
	// MaxConcurrent caps in-flight requests through a semaphore; <= 0 → 1024
	// (default in New). An over-cap request gets 503 before any handler runs.
	MaxConcurrent int
	// WriteTimeout bounds response writes on the underlying http.Server;
	// <= 0 → 30s (default in New). The SSE handler clears the deadline for the
	// life of the stream and re-arms it around every write, so a long-lived
	// stream is never killed by it.
	WriteTimeout time.Duration
	// Tokens holds token metadata (address, symbol, decimals) for the
	// amount / amountWithTicker / amountAbbrev template functions.
	Tokens []config.TokenConfig
	// HealthSnapshotInterval is indexer.health_snapshot_interval: the cadence
	// the health worker writes pod_health at. The card's observation sessions
	// split on a gap greater than 2× this value; <= 0 falls back to 60s.
	HealthSnapshotInterval time.Duration
}

// deps are the read-only dependencies every handler group is built on. A
// handler holds *deps — never the *Server — so it can read data, render
// templates and log, but cannot reach the engine, the middleware chain or the
// listen loop. The engine stays private to Server.
type deps struct {
	store     Store
	oracle    VenueIndices // may be nil: the card then renders "—"
	cfg       Config
	chainID   int32
	logger    *slog.Logger
	startedAt time.Time
	web       *web // templates + /static asset FS (web.go); never nil
	// stats counts request outcomes: per-request Info lines are sampled under
	// a flood (logRequest), the counters keep the volume visible instead.
	stats *reqStats
}

// Server owns the HTTP side of the API: the *gin.Engine built by New, the
// middleware chain (recover → request log → security headers → CORS → rate
// limit → session) and the listen loop. All request handling lives in the
// handler structs (handlers_*.go, sse.go) that share the embedded deps.
type Server struct {
	*deps
	limiters *ipLimiters // nil when Config.RateLimitRPS <= 0
	// semaphore is the in-flight request cap of concurrencyLimit: one token
	// per running request, capacity Config.MaxConcurrent.
	semaphore chan struct{}
	engine    *gin.Engine
}

// Page-limit defaults and caps shared by the list endpoints.
const (
	defaultListLimit    = 50
	maxListLimit        = 200
	defaultHistoryLimit = 200
	maxHistoryLimit     = 1000
)

// Bounds applied in New when the matching Config field is zero: the SSE
// connection cap, the heartbeat period and the server-wide write bound.
const (
	defaultSSEMaxConnections      = 256
	defaultSSEMaxConnectionsPerIP = 16
	defaultSSEHeartbeat           = 15 * time.Second
	defaultWriteTimeout           = 30 * time.Second
	// defaultMaxConcurrent bounds in-flight requests; it sits well above
	// defaultSSEMaxConnections so open streams (which hold a slot for their
	// whole life) can never starve ordinary page/JSON requests.
	defaultMaxConcurrent = 1024
	// defaultSnapshotInterval mirrors indexer.health_snapshot_interval.
	defaultSnapshotInterval = 60 * time.Second
)

// net/http hardening applied in httpServer regardless of config: slowloris
// dies at ReadHeaderTimeout (headers only — the body bound stays ReadTimeout)
// and header floods die at MaxHeaderBytes (net/http answers 431 itself).
// 16 KiB is far above any legitimate cookie+URL of this site.
const (
	defaultReadHeaderTimeout = 5 * time.Second
	defaultMaxHeaderBytes    = 16 << 10
)

// statsInterval is the cadence of the aggregated request-statistics line in
// ListenAndServe: one Info record per interval instead of one per flood
// request (logRequest samples per-request lines by status class).
const statsInterval = time.Minute

// New builds the routes, the rate limiter (nil when RateLimitRPS <= 0) and the
// presentation layer, and returns a ready Server. A nil logger falls back to
// slog.Default(); a nil oracle is allowed and only costs the card its fresh
// venue indices (it renders "—").
func New(store Store, oracle VenueIndices, cfg Config, chainID int32, logger *slog.Logger) *Server {
	if logger == nil {
		logger = slog.Default()
	}
	if len(cfg.ServerName) == 0 {
		panic("api: validate config: server_name cannot be empty")
	}
	mode := parseMode(cfg.Mode)
	if cfg.HealthSnapshotInterval <= 0 {
		cfg.HealthSnapshotInterval = defaultSnapshotInterval
	}
	if cfg.SSEMaxConnections <= 0 {
		cfg.SSEMaxConnections = defaultSSEMaxConnections
	}
	if cfg.SSEMaxConnectionsPerIP <= 0 {
		cfg.SSEMaxConnectionsPerIP = defaultSSEMaxConnectionsPerIP
	}
	if cfg.MaxConcurrent <= 0 {
		cfg.MaxConcurrent = defaultMaxConcurrent
	}
	if cfg.SSEHeartbeat <= 0 {
		cfg.SSEHeartbeat = defaultSSEHeartbeat
	}
	if cfg.WriteTimeout <= 0 {
		cfg.WriteTimeout = defaultWriteTimeout
	}

	s := &Server{deps: &deps{
		store:     store,
		oracle:    oracle,
		cfg:       cfg,
		chainID:   chainID,
		logger:    logger,
		startedAt: time.Now(),
		stats:     &reqStats{},
	}}
	s.semaphore = make(chan struct{}, cfg.MaxConcurrent)
	if cfg.RateLimitRPS > 0 {
		s.limiters = newIPLimiters(cfg.RateLimitRPS, cfg.RateLimitBurst)
	}

	// Presentation layer (render hook): release mode parses the embedded
	// templates once, right here, so a broken build fails before the server
	// listens; dev only wires the disk loader. New cannot return an error —
	// its signature is pinned by the JSON test suite — so a release-mode
	// parse failure aborts the process instead.
	w, err := newWeb(cfg, logger)
	if err != nil {
		panic(fmt.Sprintf("api: init web templates: %v", err))
	}
	s.web = w

	gin.SetMode(cfg.ginMode())
	s.engine = gin.New()
	// Trust ONLY the configured reverse proxies: gin trusts every proxy by
	// default, which would let any client forge X-Forwarded-For — spoof the
	// client IP we log AND hop between rate-limit buckets. An invalid list is
	// a startup misconfiguration: warn loudly (a silent fallback would hide
	// the shared-bucket DoS this warning exists for) and trust nobody.
	if err := s.engine.SetTrustedProxies(cfg.TrustedProxies); err != nil {
		logger.Warn("api: invalid trusted_proxies — trusting no proxy",
			"err", err, "trusted_proxies", cfg.TrustedProxies,
			"hint", "behind a reverse proxy every client then shares one rate-limit bucket")
		if err := s.engine.SetTrustedProxies(nil); err != nil {
			panic(fmt.Sprintf("api: trusted proxies: %v", err))
		}
	}
	if cfg.TrustedPlatform != "" {
		// gin consults this header BEFORE any proxy check — it is honored from
		// any TCP peer. Only safe when the edge overwrites it on arrival and
		// direct origin access is blocked; warn so a forgotten firewall rule
		// stays visible.
		logger.Warn("api: trusted_platform header is honored from any client",
			"trusted_platform", cfg.TrustedPlatform,
			"hint", "set only when the edge (e.g. Cloudflare) overwrites the header and the origin is not reachable directly")
		s.engine.TrustedPlatform = cfg.TrustedPlatform
	}
	// The documented production topology is nginx on the same host (the
	// default address is loopback): with no trusted proxy every visitor is
	// the proxy's address, i.e. ONE rate-limit bucket for the whole site.
	// Fail loudly at startup instead of degrading silently.
	if len(cfg.TrustedProxies) == 0 && mode == ModeRelease && cfg.RateLimitRPS > 0 && loopbackBind(cfg.Address) {
		logger.Warn("api: reverse proxy in front is not in trusted_proxies — all clients share one rate-limit bucket",
			"address", cfg.Address,
			"hint", "set api.trusted_proxies to the proxy CIDR (e.g. 127.0.0.1/32)")
	}
	// Handlers render with the plain c.HTML(status, name, data) call; the
	// render itself is the presentation layer (web.go), not gin's default
	// template set.
	s.engine.HTMLRender = htmlRender{web: w}

	sessionStore, err := setupSessionStore(mode, cfg.SecretKey)
	if err != nil {
		panic(fmt.Sprintf("api: init session store: %v", err))
	}

	// Outermost-first: recover → request log → security headers → CORS →
	// cache policy → method guard (405) → CSRF origin guard → rate limit →
	// concurrency cap → session cookie → routes. cacheControl wraps the guards
	// and the load-shed middlewares so their 403/405/429/503 answers are
	// marked no-store as well. The method and CSRF guards are no-ops on the
	// current GET surface: they exist so the first mutating route is a
	// conscious decision, not a silent fall-through.
	s.engine.Use(s.recoverPanic, s.logRequest, s.securityHeaders, s.cors,
		s.cacheControl, s.methodGuard, s.csrfGuard, s.rateLimit, s.concurrencyLimit,
		sessions.Sessions(cfg.ServerName, sessionStore))
	s.routes()
	return s
}

// ginMode maps Config.Mode onto a gin mode constant; an empty or unknown value
// is release so tests and default runs stay quiet.
func (cfg Config) ginMode() string {
	switch cfg.Mode {
	case gin.DebugMode, gin.TestMode:
		return cfg.Mode
	default:
		return gin.ReleaseMode
	}
}

// parseMode maps Config.Mode onto the session-store Mode. It mirrors ginMode —
// an empty or unknown value is release — so a misconfigured run fails closed
// (Secure cookies, strict secret validation) instead of panicking.
func parseMode(s string) Mode {
	switch s {
	case string(ModeDebug):
		return ModeDebug
	case string(ModeTest):
		return ModeTest
	default:
		return ModeRelease
	}
}

// Handler returns the middleware-wrapped engine (an http.Handler). Tests drive
// it via httptest without opening a socket.
func (s *Server) Handler() http.Handler {
	return s.engine
}

// routes registers the GET-only v1 endpoints and the HTML presentation layer.
// Every route goes through wrap, so handlers only return *ApiError and the
// wrapper decides between the HTML error page and the JSON error contract.
// NoRoute is the fallback so unknown routes answer with the 404 screen for
// browsers and the JSON error contract for API clients instead of gin's
// plain-text 404; non-GET methods never get this far — methodGuard answers
// 405 before the router is consulted.
func (s *Server) routes() {
	status := &StatusHandler{deps: s.deps}
	pods := &PodsHandler{deps: s.deps}
	health := &HealthHandler{deps: s.deps}
	pages := &MainHandler{deps: s.deps}
	// The single StreamHandler instance carries the shared single-flight tick
	// cache and both connection caps (global and per-IP) for all clients of
	// this server.
	stream := &StreamHandler{
		deps:    s.deps,
		ticks:   newTickCache(),
		slots:   make(chan struct{}, s.cfg.SSEMaxConnections),
		streams: newIPSlots(s.cfg.SSEMaxConnectionsPerIP),
	}

	// JSON /v1 contract.
	// for now available only in dev mode
	if s.cfg.ginMode() != string(ModeRelease) {
		s.engine.GET("/v1/status", s.wrap(status.HandleStatus))
		s.engine.GET("/v1/pods", s.wrap(pods.HandlePods))
		s.engine.GET("/v1/pods/:addr", s.wrap(pods.HandlePod))
		s.engine.GET("/v1/pods/:addr/health", s.wrap(pods.HandlePodHealth))
		s.engine.GET("/v1/pods/:addr/events", s.wrap(pods.HandlePodEvents))
		s.engine.GET("/v1/health", s.wrap(health.HandleHealth))
		s.engine.GET("/v1/health/:addr/history", s.wrap(health.HandleHealthHistory))
		s.engine.GET("/v1/liquidations", s.wrap(health.HandleLiquidations))
	}

	// HTML presentation layer (handlers_web.go, sse.go). The JSON /v1
	// contracts above stay byte-identical — none of these routes touch them,
	// and unknown paths still fall through to the JSON 404.
	s.engine.GET("/", s.wrap(pages.HandleMain))
	s.engine.GET("/main", s.wrap(pages.HandleMain)) // alias; "/" is canonical
	s.engine.GET("/partials/registry", s.wrap(pages.HandleRegistryPartial))

	s.engine.GET("/partials/rail", s.wrap(pages.HandleRailPartial))
	s.engine.GET("/partials/cards", s.wrap(pages.HandleCardsPartial))
	s.engine.GET("/v1/stream", s.wrap(stream.HandleStream))
	s.engine.GET("/pods/:addr", s.wrap(pages.HandlePodCard))

	s.engine.GET("/healthz", healthz)

	registerStatic(s.engine, s.web.static)
	s.engine.NoRoute(s.wrap(s.handleNotFound))
}

func healthz(c *gin.Context) {
	c.String(http.StatusOK, "ok")
}

// registerStatic serves the asset tree at /static from the same source the
// templates come from: the embedded irisscan.FS in release, the ./static
// directory in dev.
func registerStatic(engine *gin.Engine, static http.FileSystem) {
	engine.StaticFS("/static", static)
}

// handleNotFound answers unknown routes: the 404 screen when the client asked
// for a page, the JSON error contract otherwise. The rail is filled from the
// cursor so the screen does not render an empty status strip; a failed read
// falls back to the zero rail instead of turning a 404 into a 500.
func (d *deps) handleNotFound(c *gin.Context) *ApiError {
	err := notFound(msgRouteNotFound)
	if !wantsHTML(c) {
		return err
	}
	data := d.errorData("IRIS SCAN / 404")
	data["Path"] = c.Request.URL.Path
	if counts, e := d.store.StatusCounts(c.Request.Context(), d.chainID); e == nil {
		data["Rail"] = railFrom(counts)
	}
	return toHTMLApiError(err, notFoundPageFile, data)
}

// wantsHTML separates a browser navigation from an API call: only an explicit
// text/html Accept gets the page, so */* and application/json stay JSON.
func wantsHTML(c *gin.Context) bool {
	return strings.Contains(c.GetHeader("Accept"), "text/html")
}

// loopbackBind reports whether addr pins the listener to the loopback
// interface ("127.0.0.1:8080"); anything else — empty, a hostname, a
// wildcard — is treated as "not a local-proxy topology": the production
// topology behind nginx binds loopback, so only that shape is warned about.
func loopbackBind(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr // no port: the whole string is the host, if anything
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ListenAndServe runs the HTTP server on Config.Address until ctx is
// cancelled, then shuts down gracefully within Config.ShutdownTimeout and
// returns nil. A server-side failure (e.g. address in use) is returned as an
// error.
func (s *Server) ListenAndServe(ctx context.Context) error {
	srv := s.httpServer()
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	s.logger.Info("api listening on", "addr", s.cfg.Address)

	// Per-request Info lines are sampled under a flood (logRequest), so the
	// traffic picture lands here instead: one aggregate line per interval
	// keeps the volume visible at Info without a record per request.
	go func() {
		ticker := time.NewTicker(statsInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				st := s.stats
				s.logger.Info("api stats",
					"total", st.total.Load(),
					"2xx", st.ok2xx.Load(),
					"4xx", st.err4xx.Load(),
					"5xx", st.err5xx.Load(),
					"rejected", st.rejected.Load())
			}
		}
	}()

	select {
	case err := <-errCh:
		if err == http.ErrServerClosed {
			return nil
		}
		return fmt.Errorf("listen %s: %w", s.cfg.Address, err)
	case <-ctx.Done():
		timeout := s.cfg.ShutdownTimeout
		if timeout <= 0 {
			timeout = 5 * time.Second
		}
		shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown: %w", err)
		}
		<-errCh // http.ErrServerClosed from ListenAndServe
		s.logger.Info("api stopped", "addr", s.cfg.Address)
		return nil
	}
}

// httpServer builds the net/http front around the gin engine: the configured
// timeouts plus the two hardening bounds net/http owns — ReadHeaderTimeout
// (slowloris / stalled header streams die before routing) and MaxHeaderBytes
// (header floods get a 431 from the standard library). Kept as a separate
// constructor so tests can pin these fields without opening a socket.
func (s *Server) httpServer() *http.Server {
	return &http.Server{
		Addr:              s.cfg.Address,
		Handler:           s.engine,
		ReadTimeout:       s.cfg.ReadTimeout,
		WriteTimeout:      s.cfg.WriteTimeout,
		IdleTimeout:       s.cfg.IdleTimeout,
		ReadHeaderTimeout: defaultReadHeaderTimeout,
		MaxHeaderBytes:    defaultMaxHeaderBytes,
	}
}

// writeJSON writes v as the response body with the standard content type.
// It encodes into a buffer first so the bytes on the wire stay identical to
// the pre-gin implementation (trailing newline, HTML escaping) — the JSON
// contract is proven by the unchanged httptest suite — while a 200 gains a
// strong ETag: a shared cache (nginx/CDN) revalidates cheaply instead of
// re-running the query, and a client that already holds the ETag (sent back
// via If-None-Match) gets a bodyless 304.
func writeJSON(c *gin.Context, status int, v any) {
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(v)
	c.Header("Content-Type", contentTypeJSON)
	if status == http.StatusOK {
		sum := sha256.Sum256(buf.Bytes())
		etag := `"` + hex.EncodeToString(sum[:16]) + `"`
		c.Header("ETag", etag)
		if inm := c.GetHeader("If-None-Match"); inm == "*" || strings.Contains(inm, etag) {
			// A 304 must carry no body; Content-Type would describe one.
			c.Writer.Header().Del("Content-Type")
			c.Status(http.StatusNotModified)
			return
		}
	}
	c.Status(status)
	_, _ = c.Writer.Write(buf.Bytes())
}

// limitParam parses ?limit: empty → def, otherwise it must be an integer in
// [1, max] or the call fails with a 400-worthy error.
func limitParam(c *gin.Context, def, max int) (int, error) {
	raw := strings.TrimSpace(c.Query("limit"))
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 || n > max {
		return 0, fmt.Errorf("invalid limit %q: want 1..%d", raw, max)
	}
	return n, nil
}

// statusParam parses ?status: empty → "" (all pods), otherwise it must be one
// of the models.PositionStatus values.
func statusParam(c *gin.Context) (string, error) {
	raw := strings.TrimSpace(c.Query("status"))
	if raw == "" {
		return "", nil
	}
	switch raw {
	case "active", "overdue", "liquidatable", "resolved":
		return raw, nil
	}
	return "", fmt.Errorf("invalid status %q: want active|overdue|liquidatable|resolved", raw)
}

// boolParam parses ?name as a boolean (strconv.ParseBool); empty → def.
func boolParam(c *gin.Context, name string, def bool) (bool, error) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return def, nil
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("invalid %s %q: want true or false", name, raw)
	}
	return v, nil
}

// int64Param parses ?name as unix seconds; empty → (nil, nil) meaning
// unbounded, as PodHealthHistory expects.
func int64Param(c *gin.Context, name string) (*int64, error) {
	raw := strings.TrimSpace(c.Query(name))
	if raw == "" {
		return nil, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("invalid %s %q: want unix seconds", name, raw)
	}
	return &v, nil
}

// addrParam validates the :addr path value: normalized (trimmed, lowercased)
// first, then checked by models.ValidateAddress.
func addrParam(c *gin.Context) (string, error) {
	addr := models.NormalizeAddress(c.Param("addr"))
	if err := models.ValidateAddress(addr); err != nil {
		return "", fmt.Errorf("invalid address: %w", err)
	}
	return addr, nil
}

// setupSessionStore inits session store for global gin engine usage.
func setupSessionStore(mode Mode, secretKey string) (cookie.Store, error) {
	if len(secretKey) == 0 {
		return nil, fmt.Errorf("empty secret_key")
	}
	// The cookie store only HMAC-SIGNS the session cookie — it never encrypts
	// it — so the key is the whole cost of forgery: release demands a full 32
	// bytes (a random one, e.g. `openssl rand -base64 32`). Debug/test stay
	// lenient so local runs and the httptest suite are not blocked by a
	// throwaway key.
	if mode == ModeRelease && len(secretKey) < 32 {
		return nil, fmt.Errorf("the secret_key is too easy: release requires at least 32 bytes (cookies are HMAC-signed, not encrypted)")
	}

	// mode can be: "debug", "release" ,"test"
	store := cookie.NewStore([]byte(secretKey))
	store.Options(sessions.Options{
		Path:     "/",
		MaxAge:   int((24 * time.Hour).Seconds()),
		HttpOnly: true,
		Secure:   mode == ModeRelease,
		SameSite: http.SameSiteLaxMode,
	})

	return store, nil
}
