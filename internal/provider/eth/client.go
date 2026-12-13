// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package eth is the execution-layer client: a round-robin pool of HTTP RPC
// providers with per-provider cooldown and failover, a separate websocket
// pool for head/log subscriptions, Multicall3 batching and startup
// verification of the configured contract addresses.
package eth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"sort"
	"time"

	"github.com/elishazesdev/irisscan/internal/config"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// Client is the execution-layer client: an HTTP RPC pool, an optional
// websocket pool for subscriptions and the Multicall3 helper.
type Client struct {
	EthClient
	wsClient  EthClient
	cfg       *config.Config
	multicall *multicall3
}

// ErrNoWSProviders is returned by Subscribe* when the config carries no
// usable websocket endpoints.
var ErrNoWSProviders = errors.New("no websocket rpc providers available")

// subscriptionBuffer decouples the rpc reader from the consumer so a slow
// consumer does not stall the websocket connection immediately.
const subscriptionBuffer = 32

// New dials and chain-id-verifies the configured RPC providers, builds the
// Multicall3 helper and (optionally) the websocket pool. Unhealthy ws
// endpoints only disable subscriptions; unhealthy http endpoints fail fast.
func New(ctx context.Context, cfg *config.Config, lg *slog.Logger, mws ...Middleware) (*Client, error) {
	if lg == nil {
		lg = slog.Default()
	}

	perProviderMW := func(label string) []Middleware {
		return []Middleware{
			// wait=true: the budget is OURS, so a call over the limit queues for a
			// token instead of being rejected. A rejection is indistinguishable
			// from a provider failure for the pool — it marks a 30s cooldown, and
			// with every provider cooling the next eth_blockNumber kills the
			// engine. Pacing costs latency; rejecting costs an outage.
			WithRateLimit(15, 30, true),
			WithLogger(lg, label),
		}
	}

	httpPool, err := newPool(
		ctx,
		cfg.Network.RPCUrls,
		cfg.Network.ChainId,
		cfg.Network.RequestTimeout,
		cfg.Network.RPCCooldown,
		lg,
		perProviderMW,
	)
	if err != nil {
		return nil, fmt.Errorf("init rpc pool: %w", err)
	}

	poolMiddlewares := []Middleware{
		WithCache(CacheConfig{
			BlockNumberTTL: 4 * time.Second,
			HeaderTTL:      30 * time.Minute,
			CodeTTL:        1 * time.Hour,
			MaxEntries:     4096,
		}),
	}
	poolMiddlewares = append(poolMiddlewares, mws...)

	defaultClient := &Client{
		EthClient: Chain(httpPool, poolMiddlewares...),
		cfg:       cfg,
	}

	mc, err := newMulticall3(defaultClient, common.HexToAddress(cfg.Contracts.Multicall3))
	if err != nil {
		defaultClient.EthClient.Close()
		return nil, fmt.Errorf("init multicall3: %w", err)
	}
	defaultClient.multicall = mc

	// Websocket endpoints are optional: without them plain RPC calls keep
	// working and only subscriptions become unavailable.
	if len(cfg.Network.WSRPCUrls) > 0 {
		wsPool, wsErr := newPool(
			ctx,
			cfg.Network.WSRPCUrls,
			cfg.Network.ChainId,
			cfg.Network.RequestTimeout,
			cfg.Network.RPCCooldown,
			lg,
			func(label string) []Middleware {
				return []Middleware{WithLogger(lg, "ws:"+label)}
			},
		)
		if wsErr != nil {
			lg.WarnContext(ctx, "ethpool websocket providers unavailable, subscriptions disabled",
				"error", wsErr)
		} else {
			defaultClient.wsClient = wsPool
		}
	}

	return defaultClient, nil
}

// Close closes the pooled RPC connections.
func (c *Client) Close() {
	c.EthClient.Close()
	if c.wsClient != nil {
		c.wsClient.Close()
	}
}

// SubscribeNewHead streams new block headers over a websocket endpoint.
// The caller owns both the channel (drain it!) and the subscription
// (unsubscribe when done). If the connection drops, sub.Err() fires and the
// caller is responsible for re-subscribing.
func (c *Client) SubscribeNewHead(ctx context.Context) (<-chan *types.Header, ethereum.Subscription, error) {
	if c.wsClient == nil {
		return nil, nil, ErrNoWSProviders
	}

	ch := make(chan *types.Header, subscriptionBuffer)
	sub, err := c.wsClient.SubscribeNewHead(ctx, ch)
	if err != nil {
		return nil, nil, fmt.Errorf("subscribe new head: %w", err)
	}
	return ch, sub, nil
}

// SubscribeFilterLogs streams logs matching q over a websocket endpoint.
func (c *Client) SubscribeFilterLogs(ctx context.Context, q ethereum.FilterQuery) (<-chan types.Log, ethereum.Subscription, error) {
	if c.wsClient == nil {
		return nil, nil, ErrNoWSProviders
	}

	ch := make(chan types.Log, subscriptionBuffer)
	sub, err := c.wsClient.SubscribeFilterLogs(ctx, q, ch)
	if err != nil {
		return nil, nil, fmt.Errorf("subscribe filter logs: %w", err)
	}
	return ch, sub, nil
}

// CodeAt returns the contract code stored at addr (eth_getCode); nil means
// the latest block.
// func (c *Client) CodeAt(ctx context.Context, addr common.Address, blockNumber *big.Int) ([]byte, error) {
// 	return do(ctx, c.pool, func(ctx context.Context, c EthClient) ([]byte, error) {
// 		return c.CodeAt(ctx, addr, blockNumber)
// 	})
// }

// HeaderByNumber fetches a block header (eth_getBlockByNumber); it satisfies
// indexer.HeaderBackend so the decoder can resolve block timestamps. nil means
// the latest block.
// func (c *Client) HeaderByNumber(ctx context.Context, blockNumber *big.Int) (*types.Header, error) {
// 	return do(ctx, c.pool, func(ctx context.Context, c EthClient) (*types.Header, error) {
// 		return c.HeaderByNumber(ctx, blockNumber)
// 	})
// }

// CallContract runs eth_call through the HTTP RPC pool; nil means the latest
// block.
//
//	func (c *Client) CallContract(ctx context.Context, msg ethereum.CallMsg, blockNumber *big.Int) ([]byte, error) {
//		return do(ctx, c.pool, func(ctx context.Context, c EthClient) ([]byte, error) {
//			return c.CallContract(ctx, msg, blockNumber)
//		})
//	}
//
// // FilterLogs returns the logs matching q (eth_getLogs) through the HTTP RPC
// // pool.
//
//	func (c *Client) FilterLogs(ctx context.Context, q ethereum.FilterQuery) ([]types.Log, error) {
//		return do(ctx, c.pool, func(ctx context.Context, c EthClient) ([]types.Log, error) {
//			return c.FilterLogs(ctx, q)
//		})
//	}
//
// // BlockNumber returns the current head block number (eth_blockNumber).
//
//	func (c *Client) BlockNumber(ctx context.Context) (uint64, error) {
//		return do(ctx, c.pool, func(ctx context.Context, c EthClient) (uint64, error) {
//			return c.BlockNumber(ctx)
//		})
//	}
//
// VerifyContractsCode checks through eth_getCode that bytecode has been deployed at all addresses in the config.
// blockNumber == nil means checking on the latest block.
func (c *Client) VerifyContractsCode(ctx context.Context, blockNumber *big.Int) error {
	addrs, err := c.cfg.ContractAddresses()
	if err != nil {
		return err
	}

	names := make([]string, 0, len(addrs))
	for name := range addrs {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		addr := addrs[name]
		code, err := c.CodeAt(ctx, addr, blockNumber)
		if err != nil {
			return fmt.Errorf("eth_getCode failed for %s (%s): %w", name, addr.Hex(), err)
		}
		if len(code) == 0 {
			return fmt.Errorf("no bytecode deployed at %s (%s)", name, addr.Hex())
		}
	}

	return nil
}
