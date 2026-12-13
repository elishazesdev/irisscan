package eth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/config"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
)

func testConfig(rpcURLs ...string) *config.Config {
	return &config.Config{
		Network: config.NetworkConfig{
			Name:           "test-mainnet",
			ChainId:        1,
			RPCUrls:        rpcURLs,
			RequestTimeout: 2 * time.Second,
			RPCCooldown:    time.Minute,
		},
		Contracts: config.ContractsConfig{
			IrisCore:       "0x77310475712D7a127D694B3e9D186d9f4a423bd9",
			PodImpl:        "0x31737b24DfE3eb77ee12a6eA764980dE36E03811",
			Blm:            "0xB0ffB27D9D7f160d588c669329F807e58aDd4eeF",
			WhitelistBlm:   "0xA5eaa1F8124bf8BD66e9E08FfB757B9bf936581a",
			Timelock:       "0x75E7B524FCb597946E60e90A569a443D502a638c",
			Bundler3:       "0x0Da86735035c5ffC94E87D4ECFfbd49cE5952924",
			GeneralAdapter: "0x51a068Af81de4cd7D34D99a43ce7FBCfcEF7C49F",
			Multicall3:     multicall3Address,
		},
		Venues: []config.VenueConfig{{
			ID:      0,
			Name:    "aave_v3",
			Version: "v3",
			Adapter: "0xe6bb75633eeb251c44569fc8cad3916f5F2cEC2A",
			Market:  "0x87870Bca3F3fD6335C3F4ce8392D69350B4fA4E2",
		}},
		Tokens: []config.TokenConfig{{Address: "0xA0b86991c6218b36c1d19D4a2e9Eb0cE3606eB48", Symbol: "USDC", Decimals: 6}},
	}
}

func codeServer(t *testing.T, codeFor func(addr common.Address) []byte) *testRPC {
	t.Helper()
	return newTestRPC(t, func(method string, params json.RawMessage) (any, *jsonRPCError) {
		switch method {
		case "eth_chainId":
			return hexutil.Uint64(1), nil
		case "eth_getCode":
			var p []json.RawMessage
			if err := json.Unmarshal(params, &p); err != nil || len(p) < 1 {
				return nil, &jsonRPCError{Code: -32602, Message: "invalid eth_getCode params"}
			}
			var addr common.Address
			if err := json.Unmarshal(p[0], &addr); err != nil {
				return nil, &jsonRPCError{Code: -32602, Message: "invalid address: " + err.Error()}
			}
			return hexutil.Bytes(codeFor(addr)), nil
		}
		return nil, &jsonRPCError{Code: -32601, Message: "method not found: " + method}
	})
}

func TestNew_AndVerifyContractsCode(t *testing.T) {
	srv := codeServer(t, func(common.Address) []byte { return []byte{0x60, 0x80} })
	cfg := testConfig(srv.URL())

	client, err := New(context.Background(), cfg, discardLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(client.Close)

	if client.multicall == nil {
		t.Fatal("multicall3 was not initialized")
	}

	if err := client.VerifyContractsCode(context.Background(), nil); err != nil {
		t.Fatalf("VerifyContractsCode: %v", err)
	}

	addrs, err := cfg.ContractAddresses()
	if err != nil {
		t.Fatalf("ContractAddresses: %v", err)
	}

	reqs := srv.requestsFor("eth_getCode")
	if len(reqs) != len(addrs) {
		t.Errorf("eth_getCode called %d times, want %d (one per configured address)", len(reqs), len(addrs))
	}

	seen := make(map[common.Address]bool, len(reqs))
	for _, r := range reqs {
		var p []json.RawMessage
		if err := json.Unmarshal(r.Params, &p); err != nil || len(p) != 2 {
			t.Errorf("eth_getCode params = %s, want [address, block]", r.Params)
			continue
		}
		var addr common.Address
		if err := json.Unmarshal(p[0], &addr); err != nil {
			t.Errorf("eth_getCode address param = %s: %v", p[0], err)
			continue
		}
		seen[addr] = true

		var block string
		if err := json.Unmarshal(p[1], &block); err != nil || block != "latest" {
			t.Errorf("eth_getCode block param = %s, want \"latest\"", p[1])
		}
	}
	for name, addr := range addrs {
		if !seen[addr] {
			t.Errorf("%s (%s) was never checked", name, addr.Hex())
		}
	}
}

func TestVerifyContractsCode_MissingBytecode(t *testing.T) {
	empty := common.HexToAddress("0x75E7B524FCb597946E60e90A569a443D502a638c") // timelock
	srv := codeServer(t, func(addr common.Address) []byte {
		if addr == empty {
			return nil // nothing deployed
		}
		return []byte{0x60}
	})

	client, err := New(context.Background(), testConfig(srv.URL()), discardLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(client.Close)

	err = client.VerifyContractsCode(context.Background(), nil)
	if err == nil {
		t.Fatal("VerifyContractsCode passed although one address has no code")
	}
	if !strings.Contains(err.Error(), "no bytecode deployed at") {
		t.Errorf("err = %q, want it to contain %q", err, "no bytecode deployed at")
	}
	if !strings.Contains(err.Error(), "timelock") {
		t.Errorf("err = %q, want it to name the contract", err)
	}
	if !strings.Contains(err.Error(), empty.Hex()) {
		t.Errorf("err = %q, want it to contain the address %s", err, empty.Hex())
	}
}

func TestVerifyContractsCode_RPCError(t *testing.T) {
	srv := newTestRPC(t, func(method string, _ json.RawMessage) (any, *jsonRPCError) {
		switch method {
		case "eth_chainId":
			return hexutil.Uint64(1), nil
		case "eth_getCode":
			return nil, &jsonRPCError{Code: -32000, Message: "node is pruning state"}
		}
		return nil, &jsonRPCError{Code: -32601, Message: "method not found: " + method}
	})

	client, err := New(context.Background(), testConfig(srv.URL()), discardLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(client.Close)

	err = client.VerifyContractsCode(context.Background(), nil)
	if err == nil {
		t.Fatal("VerifyContractsCode passed although the node returned errors")
	}
	if !strings.Contains(err.Error(), "eth_getCode failed for") {
		t.Errorf("err = %q, want it to contain %q", err, "eth_getCode failed for")
	}
	if !strings.Contains(err.Error(), "node is pruning state") {
		t.Errorf("err = %q, want the root cause preserved", err)
	}
}

func TestVerifyContractsCode_InvalidConfigAddress(t *testing.T) {
	srv := codeServer(t, func(common.Address) []byte { return []byte{0x60} })
	cfg := testConfig(srv.URL())
	cfg.Tokens = append(cfg.Tokens, config.TokenConfig{Address: "0x123", Symbol: "BROKEN", Decimals: 18}) // not a 20-byte address

	client, err := New(context.Background(), cfg, discardLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(client.Close)

	err = client.VerifyContractsCode(context.Background(), nil)
	if err == nil {
		t.Fatal("VerifyContractsCode passed although the config holds a broken address")
	}
	if !strings.Contains(err.Error(), "invalid address for token_BROKEN") {
		t.Errorf("err = %q, want it to name the broken entry", err)
	}
	if n := len(srv.requestsFor("eth_getCode")); n != 0 {
		t.Errorf("eth_getCode called %d times, want 0 (config must be validated first)", n)
	}
}

func TestVerifyContractsCode_CanceledContext(t *testing.T) {
	srv := codeServer(t, func(common.Address) []byte { return []byte{0x60} })

	client, err := New(context.Background(), testConfig(srv.URL()), discardLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(client.Close)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err = client.VerifyContractsCode(ctx, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
}

func TestNew_RejectsWrongChainID(t *testing.T) {
	srv := chainIDServer(t, 10)

	_, err := New(context.Background(), testConfig(srv.URL()), discardLogger())
	if err == nil {
		t.Fatal("New accepted a wrong-chain rpc endpoint")
	}
	if !strings.Contains(err.Error(), "init rpc pool") {
		t.Errorf("err = %q, want it to contain %q", err, "init rpc pool")
	}
}

func TestNew_NilLoggerFallsBackToDefault(t *testing.T) {
	srv := chainIDServer(t, 1)

	client, err := New(context.Background(), testConfig(srv.URL()), nil)
	if err != nil {
		t.Fatalf("New with nil logger: %v", err)
	}
	t.Cleanup(client.Close)
}

func TestClient_BlockNumberAndCodeAt(t *testing.T) {
	const wantBlock = 26348673

	srv := newTestRPC(t, func(method string, _ json.RawMessage) (any, *jsonRPCError) {
		switch method {
		case "eth_chainId":
			return hexutil.Uint64(1), nil
		case "eth_blockNumber":
			return hexutil.Uint64(wantBlock), nil
		case "eth_getCode":
			return hexutil.Bytes{0x60, 0x80, 0x60, 0x40}, nil
		}
		return nil, &jsonRPCError{Code: -32601, Message: "method not found: " + method}
	})

	client, err := New(context.Background(), testConfig(srv.URL()), discardLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(client.Close)

	got, err := client.BlockNumber(context.Background())
	if err != nil {
		t.Fatalf("BlockNumber: %v", err)
	}
	if got != wantBlock {
		t.Errorf("BlockNumber() = %d, want %d", got, wantBlock)
	}

	addr := common.HexToAddress("0x77310475712D7a127D694B3e9D186d9f4a423bd9")
	code, err := client.CodeAt(context.Background(), addr, big.NewInt(100))
	if err != nil {
		t.Fatalf("CodeAt: %v", err)
	}
	if want := []byte{0x60, 0x80, 0x60, 0x40}; !bytes.Equal(code, want) {
		t.Errorf("code = %x, want %x", code, want)
	}

	reqs := srv.requestsFor("eth_getCode")
	if len(reqs) != 1 {
		t.Fatalf("eth_getCode called %d times, want 1", len(reqs))
	}
	var p []json.RawMessage
	if err := json.Unmarshal(reqs[0].Params, &p); err != nil || len(p) != 2 {
		t.Fatalf("params = %s", reqs[0].Params)
	}
	var block string
	if err := json.Unmarshal(p[1], &block); err != nil || block != "0x64" {
		t.Errorf("block param = %s, want 0x64 (100)", p[1])
	}
}

func TestSubscribe_WithoutWSProviders(t *testing.T) {
	srv := chainIDServer(t, 1)

	client, err := New(context.Background(), testConfig(srv.URL()), discardLogger())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(client.Close)

	if _, _, err := client.SubscribeNewHead(context.Background()); !errors.Is(err, ErrNoWSProviders) {
		t.Errorf("SubscribeNewHead err = %v, want ErrNoWSProviders", err)
	}
	if _, _, err := client.SubscribeFilterLogs(context.Background(), ethereum.FilterQuery{}); !errors.Is(err, ErrNoWSProviders) {
		t.Errorf("SubscribeFilterLogs err = %v, want ErrNoWSProviders", err)
	}
}

func TestNew_UnhealthyWSProvidersAreNotFatal(t *testing.T) {
	srv := chainIDServer(t, 1)
	cfg := testConfig(srv.URL())
	cfg.Network.WSRPCUrls = []string{"wss://127.0.0.1:1"} // nothing listens there

	rec := new(logRecorder)
	client, err := New(context.Background(), cfg, slog.New(rec))
	if err != nil {
		t.Fatalf("ws failures must not break the http pool: %v", err)
	}
	t.Cleanup(client.Close)

	if client.wsClient != nil {
		t.Error("wsPool must stay nil when no ws provider is healthy")
	}
	if _, ok := rec.find("ethpool websocket providers unavailable, subscriptions disabled"); !ok {
		t.Error("no warning about the unavailable ws providers")
	}
	if _, _, err := client.SubscribeNewHead(context.Background()); !errors.Is(err, ErrNoWSProviders) {
		t.Errorf("SubscribeNewHead err = %v, want ErrNoWSProviders", err)
	}
}
