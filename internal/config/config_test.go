package config

import (
	"strings"
	"testing"
	"time"
)

const validYAML = `
service_name: "irisscan"
network:
  name: ethereum-mainnet
  chain_id: 1
  start_block: 26348673
  rpc_urls:
    - https://rpc.example.com
    - ${EXTRA_RPC_URL}
  ws_rpc_urls:
    - wss://ws.example.com
graphql:
  endpoint: https://api.iris.credit/graphql
  max_retries: 3
contracts:
  iris_core: "0x77310475712D7a127D694B3e9D186d9f4a423bd9"
  multicall3: "0xcA11bde05977b3631167028862bE2a173976CA11"
`

func fullContracts() ContractsConfig {
	return ContractsConfig{
		IrisCore:       "0x77310475712D7a127D694B3e9D186d9f4a423bd9",
		PodImpl:        "0x31737b24DfE3eb77ee12a6eA764980dE36E03811",
		Blm:            "0xB0ffB27D9D7f160d588c669329F807e58aDd4eeF",
		WhitelistBlm:   "0xA5eaa1F8124bf8BD66e9E08FfB757B9bf936581a",
		Timelock:       "0x75E7B524FCb597946E60e90A569a443D502a638c",
		Bundler3:       "0x0Da86735035c5ffC94E87D4ECFfbd49cE5952924",
		GeneralAdapter: "0x51a068Af81de4cd7D34D99a43ce7FBCfcEF7C49F",
		Multicall3:     "0xcA11bde05977b3631167028862bE2a173976CA11",
	}
}

func TestParse_DefaultsAndEnvExpansion(t *testing.T) {
	t.Setenv("EXTRA_RPC_URL", "https://extra.example.com")

	cfg, err := Parse([]byte(validYAML))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	wantURLs := []string{"https://rpc.example.com", "https://extra.example.com"}
	if len(cfg.Network.RPCUrls) != len(wantURLs) {
		t.Fatalf("rpc_urls = %v, want %v", cfg.Network.RPCUrls, wantURLs)
	}
	for i, want := range wantURLs {
		if cfg.Network.RPCUrls[i] != want {
			t.Errorf("rpc_urls[%d] = %q, want %q", i, cfg.Network.RPCUrls[i], want)
		}
	}
	if len(cfg.Network.WSRPCUrls) != 1 || cfg.Network.WSRPCUrls[0] != "wss://ws.example.com" {
		t.Errorf("ws_rpc_urls = %v, want [wss://ws.example.com]", cfg.Network.WSRPCUrls)
	}
	if cfg.Network.StartBlock != 26348673 {
		t.Errorf("start_block = %d, want 26348673", cfg.Network.StartBlock)
	}
	if cfg.Network.RequestTimeout != 10*time.Second {
		t.Errorf("request_timeout = %v, want default 10s", cfg.Network.RequestTimeout)
	}
	if cfg.Network.RPCCooldown != 30*time.Second {
		t.Errorf("rpc_cooldown = %v, want default 30s", cfg.Network.RPCCooldown)
	}
	if cfg.GraphQL.Timeout != 15*time.Second {
		t.Errorf("graphql.timeout = %v, want default 15s", cfg.GraphQL.Timeout)
	}
	if cfg.GraphQL.MaxRetries != 3 {
		t.Errorf("graphql.max_retries = %d, want 3", cfg.GraphQL.MaxRetries)
	}
}

// TestParse_DropsUnsetEnvPlaceholder: an unset ${VAR} expands to an empty
// string and must be filtered out instead of failing scheme validation.
func TestParse_DropsUnsetEnvPlaceholder(t *testing.T) {
	t.Setenv("EXTRA_RPC_URL", "")

	cfg, err := Parse([]byte(validYAML))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(cfg.Network.RPCUrls) != 1 {
		t.Errorf("rpc_urls = %v, want the empty placeholder dropped", cfg.Network.RPCUrls)
	}
}

func TestParse_RejectsBadConfigs(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want string
	}{
		{
			name: "empty rpc urls",
			yaml: "network:\n  chain_id: 1\n  rpc_urls: []\n",
			want: "network.rpc_urls is empty",
		},
		{
			name: "wrong chain id",
			yaml: "network:\n  chain_id: 5\n  rpc_urls: [\"https://rpc.example.com\"]\n",
			want: "expected ethereum mainnet",
		},
		{
			name: "websocket url in the execution pool",
			yaml: "network:\n  chain_id: 1\n  rpc_urls: [\"wss://ws.example.com\"]\n",
			want: "network.rpc_urls",
		},
		{
			name: "http url in the subscription pool",
			yaml: "network:\n  chain_id: 1\n  rpc_urls: [\"https://rpc.example.com\"]\n  ws_rpc_urls: [\"https://rpc.example.com\"]\n",
			want: "network.ws_rpc_urls",
		},
		{
			name: "malformed url",
			yaml: "network:\n  chain_id: 1\n  rpc_urls: [\"://missing-scheme\"]\n",
			want: "invalid url",
		},
		{
			name: "broken yaml",
			yaml: "network: [\n",
			want: "unmarshal yaml",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse([]byte(tc.yaml))
			if err == nil {
				t.Fatal("Parse succeeded, want error")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %q, want it to contain %q", err, tc.want)
			}
		})
	}
}

// TestParse_APIKeysAndDefaults pins the API write bound and the SSE
// connection cap: the yaml keys parse when present and the sane defaults
// apply when they are missing.
func TestParse_APIKeysAndDefaults(t *testing.T) {
	const base = "network:\n  chain_id: 1\n  rpc_urls: [\"https://rpc.example.com\"]\n"

	explicit, err := Parse([]byte("api:\n  write_timeout: 5s\n  sse_max_connections: 7\n" + base))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if explicit.API.WriteTimeout != 5*time.Second {
		t.Errorf("write_timeout = %v, want 5s", explicit.API.WriteTimeout)
	}
	if explicit.API.SSEMaxConnections != 7 {
		t.Errorf("sse_max_connections = %d, want 7", explicit.API.SSEMaxConnections)
	}

	defaults, err := Parse([]byte(base))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if defaults.API.WriteTimeout != 30*time.Second {
		t.Errorf("write_timeout = %v, want default 30s", defaults.API.WriteTimeout)
	}
	if defaults.API.SSEMaxConnections != 256 {
		t.Errorf("sse_max_connections = %d, want default 256", defaults.API.SSEMaxConnections)
	}
	// The hardening defaults: a bounded in-flight cap, a bounded per-IP
	// stream share, and NO CORS wildcard — empty means no CORS headers at all.
	if defaults.API.MaxConcurrent != 1024 {
		t.Errorf("max_concurrent = %d, want default 1024", defaults.API.MaxConcurrent)
	}
	if defaults.API.SSEMaxConnectionsPerIP != 16 {
		t.Errorf("sse_max_connections_per_ip = %d, want default 16", defaults.API.SSEMaxConnectionsPerIP)
	}
	if len(defaults.API.CORSOrigins) != 0 {
		t.Errorf("cors_origins = %v, want empty (no wildcard default)", defaults.API.CORSOrigins)
	}
	if len(defaults.API.TrustedProxies) != 0 {
		t.Errorf("trusted_proxies = %v, want empty (trust nobody by default)", defaults.API.TrustedProxies)
	}
	if defaults.API.AllowNoOrigin {
		t.Error("allow_no_origin = true, want false (fail closed)")
	}
}

// TestParse_TrustedProxiesAndConcurrency: the proxy allowlist and the
// concurrency/stream caps parse verbatim when present — TrustedProxies must
// not gain any implicit entries (empty stays empty: trust nobody).
func TestParse_TrustedProxiesAndConcurrency(t *testing.T) {
	const base = "network:\n  chain_id: 1\n  rpc_urls: [\"https://rpc.example.com\"]\n"
	yaml := "api:\n" +
		"  trusted_proxies: [\"127.0.0.1/32\", \"10.0.0.0/8\"]\n" +
		"  trusted_platform: CF-Connecting-IP\n" +
		"  allow_no_origin: true\n" +
		"  max_concurrent: 64\n" +
		"  sse_max_connections_per_ip: 4\n" + base

	cfg, err := Parse([]byte(yaml))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(cfg.API.TrustedProxies) != 2 || cfg.API.TrustedProxies[0] != "127.0.0.1/32" {
		t.Errorf("trusted_proxies = %v, want [127.0.0.1/32 10.0.0.0/8]", cfg.API.TrustedProxies)
	}
	if cfg.API.TrustedPlatform != "CF-Connecting-IP" {
		t.Errorf("trusted_platform = %q, want CF-Connecting-IP", cfg.API.TrustedPlatform)
	}
	if !cfg.API.AllowNoOrigin {
		t.Error("allow_no_origin = false, want true")
	}
	if cfg.API.MaxConcurrent != 64 {
		t.Errorf("max_concurrent = %d, want 64", cfg.API.MaxConcurrent)
	}
	if cfg.API.SSEMaxConnectionsPerIP != 4 {
		t.Errorf("sse_max_connections_per_ip = %d, want 4", cfg.API.SSEMaxConnectionsPerIP)
	}
}

// TestParse_VenueReaderSection: the venue reader tunables are plain yaml
// keys; Parse passes them through untouched — the defaults live with the
// reader (venue.Config.applyDefaults), so an absent section stays zero.
func TestParse_VenueReaderSection(t *testing.T) {
	const base = "network:\n  chain_id: 1\n  rpc_urls: [\"https://rpc.example.com\"]\n"

	explicit, err := Parse([]byte("venue:\n  batch_size: 7\n  cache_ttl: 10s\n" +
		"  refresh_interval: 30s\n  stale_after: 2m\n  retry_attempts: 5\n  retry_backoff: 50ms\n" + base))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := VenueReaderConfig{
		BatchSize:       7,
		CacheTTL:        10 * time.Second,
		RefreshInterval: 30 * time.Second,
		StaleAfter:      2 * time.Minute,
		RetryAttempts:   5,
		RetryBackoff:    50 * time.Millisecond,
	}
	if explicit.Venue != want {
		t.Errorf("venue = %+v, want %+v", explicit.Venue, want)
	}

	absent, err := Parse([]byte(base))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if absent.Venue != (VenueReaderConfig{}) {
		t.Errorf("venue = %+v, want the zero value (defaults are the reader's)", absent.Venue)
	}
}

func TestParse_GraphQLDefaults(t *testing.T) {
	cfg, err := Parse([]byte("network:\n  chain_id: 1\n  rpc_urls: [\"https://rpc.example.com\"]\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.GraphQL.Endpoint != "https://api.iris.credit/graphql" {
		t.Errorf("endpoint = %q, want the default IRIS API", cfg.GraphQL.Endpoint)
	}
	if cfg.GraphQL.Timeout != 15*time.Second {
		t.Errorf("timeout = %v, want 15s", cfg.GraphQL.Timeout)
	}
}

func TestLoad_MissingFile(t *testing.T) {
	if _, err := Load("no-such-config.yaml"); err == nil || !strings.Contains(err.Error(), "read config") {
		t.Fatalf("Load(missing) err = %v, want read config failure", err)
	}
}

func TestContractAddresses(t *testing.T) {
	cfg := &Config{
		Contracts: fullContracts(),
		Venues: []VenueConfig{
			{ID: 0, Name: "aave_v3", Adapter: "0xe6bb75633eeb251c44569fc8cad3916f5F2cEC2A", Market: "0x87870Bca3F3fD6335C3F4ce8392D69350B4fA4E2"},
			{ID: 2, Name: "sparklend", Adapter: "0xc3B4fA92abE5522B2cf28Ce2a0a3B388626f9cfD", Market: "0xC13e21B648A5Ee794902342038FF3aDAB66BE987"},
		},
		Tokens: []TokenConfig{{Address: "0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48", Symbol: "USDC", Decimals: 6}},
	}

	addrs, err := cfg.ContractAddresses()
	if err != nil {
		t.Fatalf("ContractAddresses: %v", err)
	}
	if want := 8 + 4 + 1; len(addrs) != want {
		t.Errorf("got %d addresses, want %d", len(addrs), want)
	}
	for _, name := range []string{
		"iris_core",
		"multicall3",
		"venue_0_aave_v3_adapter",
		"venue_0_aave_v3_market",
		"venue_2_sparklend_adapter",
		"venue_2_sparklend_market",
		"token_USDC",
	} {
		if _, ok := addrs[name]; !ok {
			t.Errorf("missing %q in the address map", name)
		}
	}
}

func TestContractAddresses_InvalidAddress(t *testing.T) {
	cfg := &Config{
		Contracts: fullContracts(),
		Tokens:    []TokenConfig{{Address: "0x123", Symbol: "BROKEN", Decimals: 18}},
	}

	_, err := cfg.ContractAddresses()
	if err == nil {
		t.Fatal("ContractAddresses accepted a broken address")
	}
	if !strings.Contains(err.Error(), "invalid address for token_BROKEN") {
		t.Errorf("err = %q, want it to name the broken entry", err)
	}
}
