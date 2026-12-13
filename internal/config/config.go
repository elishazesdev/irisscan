// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package config loads and validates the yaml configuration — embedded into
// the binary or read from disk: network endpoints (http execution + ws
// subscription), GraphQL tuning, contract addresses and venue metadata.
// Environment variables are expanded before parsing, so secrets stay out of
// the committed file.
package config

import (
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"gopkg.in/yaml.v3"
)

// PostgresConfig holds the PostgreSQL connection settings (yaml key "postgres").
type PostgresConfig struct {
	Host           string `yaml:"host"`
	Port           int    `yaml:"port"`
	User           string `yaml:"user"`
	Password       string `yaml:"password"`
	Database       string `yaml:"database"`
	SSLMode        string `yaml:"ssl_mode"`           // disable, require, verify-ca, verify-full
	ConnectTimeout int    `yaml:"connection_timeout"` // seconds; 0 as default
}

// ForkConfig holds settings for the local mainnet fork used by the
// integration tests (integration/): the upstream node the fork is created
// from and the block it is pinned to. It is not read by the production code
// path.
type ForkConfig struct {
	// URL is the full upstream RPC endpoint passed to anvil --fork-url.
	URL string `yaml:"url"`
	// ApiKey is a shortcut used when URL is empty: the Infura mainnet endpoint
	// is built as https://mainnet.infura.io/v3/<api_key>.
	ApiKey string `yaml:"api_key"`
	// Block pins the fork head. It must be >= indexer.end_block +
	// indexer.confirmations, otherwise the backfill target collapses to
	// head-confirmations and the run indexes nothing.
	Block uint64 `yaml:"block"`
}

// UpstreamURL returns the endpoint the fork is created from, or "" when the
// section carries neither a URL nor a key.
func (f ForkConfig) UpstreamURL() string {
	if f.URL != "" {
		return f.URL
	}
	if f.ApiKey != "" {
		return "https://mainnet.infura.io/v3/" + f.ApiKey
	}
	return ""
}

// IndexerConfig holds the backfill parameters (see internal/indexer/backfill.go).
type IndexerConfig struct {
	// ChunkSize is the eth_getLogs chunk size; 0 -> 2000 (DefaultChunkSize).
	ChunkSize uint64 `yaml:"chunk_size"`
	// Confirmations is the safe-head offset from the chain head; 0 -> 12.
	Confirmations uint64 `yaml:"confirmations"`
	// EndBlock is the explicit upper bound of the backfill; 0 = production
	// live mode (catch up to head-confirmations + polling). Set via the
	// environment for short dev runs.
	EndBlock uint64 `yaml:"end_block"`
	// PollInterval is the pause of the live loop; 0 -> 6s (defaultPollInterval).
	PollInterval time.Duration `yaml:"poll_interval"`
	// HealthInterval is the health worker tick. nil (key missing / empty
	// ${ENV}) → 60s (default in Parse); an explicit 0 → worker DISABLED
	// (live only). The pointer distinguishes "no key" from "0 = off".
	HealthInterval *time.Duration `yaml:"health_interval"`
	// HealthSnapshotInterval is how often a pod_health snapshot is written;
	// 0 → 60s. Candidates are written regardless (see worker.cycle).
	HealthSnapshotInterval time.Duration `yaml:"health_snapshot_interval"`
	// MulticallBatchSize is the number of pods per aggregate3; 0 → 20.
	MulticallBatchSize int `yaml:"multicall_batch_size"`
	// MaxBondHealthFactor is the candidate threshold (HF <= threshold); 0 → 1.05.
	MaxBondHealthFactor float64 `yaml:"max_bond_health_factor"`
	// PodHealthRetentionDays is how long pod_health snapshots are kept before
	// the health worker prunes them. nil (key missing) → 7 (default in Parse);
	// an explicit 0 → pruning DISABLED (keep forever). The pointer distinguishes
	// "no key" from "0 = off", mirroring HealthInterval.
	PodHealthRetentionDays *int `yaml:"pod_health_retention_days"`
	// HealthRetentionInterval is how often the worker runs the prune inside its
	// cycle (measured from the previous prune, not a separate goroutine); 0 → 1h.
	HealthRetentionInterval time.Duration `yaml:"health_retention_interval"`
}

// TokenConfig holds the token metadata (address, symbol, decimals).
type TokenConfig struct {
	Address  string `yaml:"address"`
	Symbol   string `yaml:"symbol"`
	Decimals int    `yaml:"decimals"`
}

// Config is the root of the yaml configuration (config.mainnet.yaml).
type Config struct {
	ServiceName string            `yaml:"service_name"`
	Network     NetworkConfig     `yaml:"network"`
	GraphQL     GraphQLConfig     `yaml:"graphql"`
	Contracts   ContractsConfig   `yaml:"contracts"`
	Venues      []VenueConfig     `yaml:"venues"`
	Tokens      []TokenConfig     `yaml:"tokens"`
	Indexer     IndexerConfig     `yaml:"indexer"`
	Venue       VenueReaderConfig `yaml:"venue"`
	Postgres    PostgresConfig    `yaml:"postgres"`
	API         APIConfig         `yaml:"api"`
	Fork        ForkConfig        `yaml:"fork"`
}

// VenueReaderConfig holds the on-chain venue reader tunables (yaml key
// "venue"), read by venue.NewReader. The defaults are NOT applied here: they
// live with the reader (venue.Config.applyDefaults), so a zero value in yaml
// still means "use the documented default" and there is exactly one place that
// knows what that default is.
type VenueReaderConfig struct {
	// BatchSize is how many pods one aggregate3 chunk covers; 0 -> 20.
	BatchSize int `yaml:"batch_size"`
	// CacheTTL is how long a venue-state entry counts as fresh; 0 -> 30s.
	CacheTTL time.Duration `yaml:"cache_ttl"`
	// RefreshInterval is the minimum spacing between two refreshes of one
	// cache key; 0 -> 1m.
	RefreshInterval time.Duration `yaml:"refresh_interval"`
	// StaleAfter is the hard age limit of a servable entry; 0 -> 5m.
	StaleAfter time.Duration `yaml:"stale_after"`
	// RetryAttempts is how often one aggregate3 is retried; 0 -> 3.
	RetryAttempts int `yaml:"retry_attempts"`
	// RetryBackoff is the base retry delay, doubled per attempt; 0 -> 200ms.
	RetryBackoff time.Duration `yaml:"retry_backoff"`
}

// APIConfig holds the read-only REST API settings (yaml key "api"). The API
// serves GET /v1/* from PostgreSQL only — it never touches RPC.
type APIConfig struct {
	ServerName string `yaml:"server_name"`
	SecretKey  string `yaml:"secret_key"`
	// Enabled turns the HTTP server on. nil (key missing) → true (default in
	// Parse); an explicit false → disabled. The pointer distinguishes "no key"
	// from "false".
	Enabled *bool `yaml:"enabled"`
	// Address is the listen address; "" → 127.0.0.1:8080 (localhost only — for
	// production behind a reverse proxy set 0.0.0.0:PORT).
	Address string `yaml:"address"`
	// RateLimitRPS is the per-IP token-bucket refill rate (x/time/rate).
	// nil → 10 (default); an explicit 0 → rate limiting DISABLED.
	RateLimitRPS *float64 `yaml:"rate_limit_rps"`
	// RateLimitBurst is the token-bucket burst; nil → 20.
	RateLimitBurst *int `yaml:"rate_limit_burst"`
	// CORSOrigins lists allowed Origin values; a "*" entry allows any origin
	// and must be an explicit opt-in. Empty (the default) → no CORS headers at
	// all: the SSR site is same-origin and needs none, while a defaulted "*"
	// would reflect every origin.
	CORSOrigins []string `yaml:"cors_origins"`
	// TrustedProxies lists the reverse proxies in front of the API (plain IPs
	// or CIDRs) whose X-Forwarded-For is honored when resolving the client IP.
	// Empty (default) → trust nobody: the client IP is the TCP peer. Behind a
	// local nginx this MUST be e.g. ["127.0.0.1/32"], otherwise every visitor
	// arrives under the proxy's address and shares ONE rate-limit bucket.
	TrustedProxies []string `yaml:"trusted_proxies"`
	// TrustedPlatform names an edge header that carries the real client IP and
	// the edge overwrites on arrival (e.g. "CF-Connecting-IP" behind
	// Cloudflare). Empty (default) → unused. gin honors this header
	// unconditionally, before any proxy check — set it only when the edge
	// strips client-supplied values AND the origin is not reachable directly.
	TrustedPlatform string `yaml:"trusted_platform"`
	// AllowNoOrigin lets a non-browser client (neither Origin nor Referer) send
	// non-safe methods past the CSRF origin check. false (default) → denied:
	// the site is browser-facing, and absence of Origin is not a proof of
	// good intent.
	AllowNoOrigin bool `yaml:"allow_no_origin"`
	// MaxConcurrent caps in-flight requests (a semaphore; over-cap gets 503);
	// 0 → 1024 (default in Parse), negative → disabled.
	MaxConcurrent int `yaml:"max_concurrent"`
	// SSEMaxConnectionsPerIP caps concurrent GET /v1/stream connections from a
	// single client IP; 0 → 16 (default in Parse). It bounds one client's
	// share of sse_max_connections, which a single address could otherwise
	// consume entirely.
	SSEMaxConnectionsPerIP int `yaml:"sse_max_connections_per_ip"`
	// ReadTimeout bounds header reads; 0 → 10s.
	ReadTimeout time.Duration `yaml:"read_timeout"`
	// WriteTimeout bounds response writes; 0 → 30s. The long-lived SSE stream
	// opts out per connection (see internal/api sse.go), everything else —
	// HTML pages, JSON, static assets — is bounded by it.
	WriteTimeout time.Duration `yaml:"write_timeout"`
	// IdleTimeout bounds keep-alive idle connections; 0 → 60s.
	IdleTimeout time.Duration `yaml:"idle_timeout"`
	// ShutdownTimeout bounds http.Server.Shutdown on SIGTERM; 0 → 5s.
	ShutdownTimeout time.Duration `yaml:"shutdown_timeout"`
	// SSEInterval is the tick period of GET /v1/stream. nil → 2s (default in
	// Parse); an explicit 0 → the SSE endpoint is disabled (404). The pointer
	// distinguishes "no key" from "0 = off", mirroring RateLimitRPS.
	SSEInterval *time.Duration `yaml:"sse_interval"`
	// SSEMaxConnections caps concurrent GET /v1/stream connections; 0 → 256.
	// The cap bounds the cost of long-lived streams that the per-request rate
	// limiter cannot (it spends one token at connect time).
	SSEMaxConnections int `yaml:"sse_max_connections"`
}

// NetworkConfig holds the chain connection settings (yaml key "network").
type NetworkConfig struct {
	Name    string `yaml:"name"`
	ChainId uint64 `yaml:"chain_id"`
	// RPCUrls are the execution endpoints (http/https) for request/response calls.
	RPCUrls []string `yaml:"rpc_urls"`
	// WSRPCUrls are the websocket endpoints (ws/wss) used to subscribe to
	// new heads and contract events. Optional: without them subscriptions
	// are disabled, plain RPC calls keep working.
	WSRPCUrls      []string      `yaml:"ws_rpc_urls"`
	StartBlock     uint64        `yaml:"start_block"`
	RequestTimeout time.Duration `yaml:"request_timeout"`
	RPCCooldown    time.Duration `yaml:"rpc_cooldown"`
}

// GraphQLConfig holds the GraphQL API client settings (yaml key "graphql").
type GraphQLConfig struct {
	Endpoint          string        `yaml:"endpoint"`
	RequestsPerSecond int           `yaml:"requests_per_second"`
	Burst             int           `yaml:"burst"`
	MaxRetries        int           `yaml:"max_retries"`
	Timeout           time.Duration `yaml:"timeout"`
}

// ContractsConfig holds the deployed contract addresses (yaml key "contracts").
type ContractsConfig struct {
	IrisCore       string `yaml:"iris_core"`
	PodImpl        string `yaml:"pod_impl"`
	Blm            string `yaml:"blm"`
	WhitelistBlm   string `yaml:"whitelist_blm"`
	Timelock       string `yaml:"timelock"`
	Bundler3       string `yaml:"bundler3"`
	GeneralAdapter string `yaml:"general_adapter"`
	Multicall3     string `yaml:"multicall3"`
}

// VenueConfig describes one lending venue (list entry under the yaml key
// "venues").
type VenueConfig struct {
	ID            uint8               `yaml:"id"`
	Name          string              `yaml:"name"`
	Version       string              `yaml:"version"`
	Adapter       string              `yaml:"adapter"`
	Market        string              `yaml:"market"`
	MorphoMarkets []MorphoMarketEntry `yaml:"morpho_markets,omitempty"`
}

// MorphoMarketEntry maps a Morpho market to its pair, LLTV and id.
type MorphoMarketEntry struct {
	Pair string `yaml:"pair"`
	LLTV string `yaml:"lltv"`
	ID   string `yaml:"id"`
}

// Load reads the yaml file from disk and parses it.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	return Parse(raw)
}

// Parse decodes the yaml config from raw bytes. Environment variables are
// expanded before parsing, so the config can be embedded into the binary with
// ${VAR} placeholders for secrets.
func Parse(raw []byte) (*Config, error) {
	expanded := os.ExpandEnv(string(raw))

	var cfg Config
	if err := yaml.Unmarshal([]byte(expanded), &cfg); err != nil {
		return nil, fmt.Errorf("unmarshal yaml: %w", err)
	}

	rpcURLs, err := validURLs(cfg.Network.RPCUrls, "network.rpc_urls", "http", "https")
	if err != nil {
		return nil, err
	}
	if len(rpcURLs) == 0 {
		return nil, fmt.Errorf("network.rpc_urls is empty")
	}
	cfg.Network.RPCUrls = rpcURLs

	wsURLs, err := validURLs(cfg.Network.WSRPCUrls, "network.ws_rpc_urls", "ws", "wss")
	if err != nil {
		return nil, err
	}
	cfg.Network.WSRPCUrls = wsURLs

	if cfg.Network.RequestTimeout == 0 {
		cfg.Network.RequestTimeout = 10 * time.Second
	}
	if cfg.Network.RPCCooldown == 0 {
		cfg.Network.RPCCooldown = 30 * time.Second
	}
	if cfg.GraphQL.Endpoint == "" {
		cfg.GraphQL.Endpoint = "https://api.iris.credit/graphql"
	}
	if cfg.GraphQL.Timeout == 0 {
		cfg.GraphQL.Timeout = 15 * time.Second
	}
	if cfg.Indexer.PollInterval == 0 {
		cfg.Indexer.PollInterval = 6 * time.Second
	}
	if cfg.Indexer.HealthInterval == nil {
		d := 60 * time.Second
		cfg.Indexer.HealthInterval = &d
	}
	if cfg.Indexer.HealthSnapshotInterval == 0 {
		cfg.Indexer.HealthSnapshotInterval = 60 * time.Second
	}
	if cfg.Indexer.MulticallBatchSize == 0 {
		cfg.Indexer.MulticallBatchSize = 20
	}
	if cfg.Indexer.MaxBondHealthFactor == 0 {
		cfg.Indexer.MaxBondHealthFactor = 1.05
	}
	if cfg.Indexer.PodHealthRetentionDays == nil {
		d := 7
		cfg.Indexer.PodHealthRetentionDays = &d
	}
	if cfg.Indexer.HealthRetentionInterval == 0 {
		cfg.Indexer.HealthRetentionInterval = time.Hour
	}
	if cfg.API.Enabled == nil {
		t := true
		cfg.API.Enabled = &t
	}
	if cfg.API.Address == "" {
		cfg.API.Address = "127.0.0.1:8080"
	}
	if cfg.API.RateLimitRPS == nil {
		v := 10.0
		cfg.API.RateLimitRPS = &v
	}
	if cfg.API.RateLimitBurst == nil {
		v := 20
		cfg.API.RateLimitBurst = &v
	}
	// CORSOrigins is deliberately NOT defaulted: empty means "no CORS
	// headers", and "*" may only come from the config file itself.
	if cfg.API.MaxConcurrent == 0 {
		cfg.API.MaxConcurrent = 1024
	}
	if cfg.API.SSEMaxConnectionsPerIP == 0 {
		cfg.API.SSEMaxConnectionsPerIP = 16
	}
	if cfg.API.ReadTimeout == 0 {
		cfg.API.ReadTimeout = 10 * time.Second
	}
	if cfg.API.WriteTimeout == 0 {
		cfg.API.WriteTimeout = 30 * time.Second
	}
	if cfg.API.IdleTimeout == 0 {
		cfg.API.IdleTimeout = 60 * time.Second
	}
	if cfg.API.ShutdownTimeout == 0 {
		cfg.API.ShutdownTimeout = 5 * time.Second
	}
	if cfg.API.SSEInterval == nil {
		d := 2 * time.Second
		cfg.API.SSEInterval = &d
	}
	if cfg.API.SSEMaxConnections == 0 {
		cfg.API.SSEMaxConnections = 256
	}
	if cfg.Network.ChainId != 1 {
		return nil, fmt.Errorf("expected ethereum mainnet (chain_id=1), got %d", cfg.Network.ChainId)
	}

	return &cfg, nil
}

// validURLs drops blank entries (e.g. unset ${ENV} placeholders) and checks
// that every remaining url uses one of the allowed schemes, so a websocket
// endpoint never lands in the execution pool and vice versa.
func validURLs(urls []string, field string, schemes ...string) ([]string, error) {
	filtered := make([]string, 0, len(urls))
	for _, raw := range urls {
		u := strings.TrimSpace(raw)
		if u == "" {
			continue
		}
		parsed, err := url.Parse(u)
		if err != nil {
			return nil, fmt.Errorf("%s: invalid url %q: %w", field, u, err)
		}
		if !slices.Contains(schemes, parsed.Scheme) {
			return nil, fmt.Errorf("%s: url %q has scheme %q, want %s",
				field, u, parsed.Scheme, strings.Join(schemes, "|"))
		}
		filtered = append(filtered, u)
	}
	return filtered, nil
}

// ContractAddresses returns a named list of all contracts to validate the presence of on-chain code.
func (c *Config) ContractAddresses() (map[string]common.Address, error) {
	raw := map[string]string{
		"iris_core":       c.Contracts.IrisCore,
		"pod_impl":        c.Contracts.PodImpl,
		"blm":             c.Contracts.Blm,
		"whitelist_blm":   c.Contracts.WhitelistBlm,
		"timelock":        c.Contracts.Timelock,
		"bundler3":        c.Contracts.Bundler3,
		"general_adapter": c.Contracts.GeneralAdapter,
		"multicall3":      c.Contracts.Multicall3,
	}

	for _, v := range c.Venues {
		raw[fmt.Sprintf("venue_%d_%s_adapter", v.ID, v.Name)] = v.Adapter
		raw[fmt.Sprintf("venue_%d_%s_market", v.ID, v.Name)] = v.Market
	}
	for _, t := range c.Tokens {
		raw["token_"+t.Symbol] = t.Address
	}

	out := make(map[string]common.Address, len(raw))
	for name, hexAddr := range raw {
		if !common.IsHexAddress(hexAddr) {
			return nil, fmt.Errorf("invalid address for %s: %q", name, hexAddr)
		}
		out[name] = common.HexToAddress(hexAddr)
	}
	return out, nil
}
