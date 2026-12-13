package eth

import (
	"context"
	"fmt"
	"log/slog"
	"math/big"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"golang.org/x/time/rate"
)

func WithLogger(lg *slog.Logger, providerLabel string) Middleware {
	return WithHook(func(ctx context.Context, method string, call func(ctx context.Context) error) error {
		start := time.Now()
		err := call(ctx)
		dur := time.Since(start)

		attrs := []any{
			"method", method,
			"duration", dur,
		}
		if len(providerLabel) != 0 {
			attrs = append(attrs, "provider", providerLabel)
		}

		if err != nil {
			lg.DebugContext(ctx, "rpc call failed", append(attrs, "error", err)...)
			return err
		}
		lg.DebugContext(ctx, "rpc call success", attrs...)
		return nil
	})
}

func WithRateLimit(rps float64, burst int, wait bool) Middleware {
	limiter := rate.NewLimiter(rate.Limit(rps), burst)

	return WithHook(func(ctx context.Context, method string, call func(ctx context.Context) error) error {
		if wait {
			if err := limiter.Wait(ctx); err != nil {
				return fmt.Errorf("rate limit wait (%s): %w", method, err)
			}
		} else {
			if !limiter.Allow() {
				return fmt.Errorf("local rate limit exceeded for %s", method)
			}
		}
		return call(ctx)
	})
}

type cacheEntry[T any] struct {
	val       T
	expiresAt time.Time
}

type ttlCache[K comparable, V any] struct {
	mu      sync.RWMutex
	items   map[K]cacheEntry[V]
	ttl     time.Duration
	maxSize int
}

func newTTLCache[K comparable, V any](ttl time.Duration, maxSize int) *ttlCache[K, V] {
	return &ttlCache[K, V]{
		items:   make(map[K]cacheEntry[V], maxSize),
		ttl:     ttl,
		maxSize: maxSize,
	}
}

func (c *ttlCache[K, V]) get(key K) (V, bool) {
	c.mu.RLock()
	item, ok := c.items[key]
	c.mu.RUnlock()

	if !ok || time.Now().After(item.expiresAt) {
		var zero V
		return zero, false
	}
	return item.val, true
}

func (c *ttlCache[K, V]) set(key K, val V) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.items) >= c.maxSize {
		now := time.Now()
		for k, v := range c.items {
			if now.After(v.expiresAt) {
				delete(c.items, k)
			}
		}
		if len(c.items) >= c.maxSize {
			for k := range c.items {
				delete(c.items, k)
				break
			}
		}
	}
	c.items[key] = cacheEntry[V]{
		val:       val,
		expiresAt: time.Now().Add(c.ttl),
	}
}

type CacheConfig struct {
	BlockNumberTTL time.Duration // def: 1-2s
	HeaderTTL      time.Duration // def: 30min
	CodeTTL        time.Duration // def: 1h
	MaxEntries     int           // def: 2048
}

func WithCache(cfg CacheConfig) Middleware {
	if cfg.MaxEntries <= 0 {
		cfg.MaxEntries = 1024
	}

	return func(next EthClient) EthClient {
		return &cacheMiddleware{
			EthClient: next,
			headers:   newTTLCache[uint64, *types.Header](cfg.HeaderTTL, cfg.MaxEntries),
			codes:     newTTLCache[codeCacheKey, []byte](cfg.CodeTTL, cfg.MaxEntries),
			blockNum:  newTTLCache[struct{}, uint64](cfg.BlockNumberTTL, 1),
		}
	}
}

type codeCacheKey struct {
	addr  common.Address
	block uint64
}

type cacheMiddleware struct {
	EthClient
	headers  *ttlCache[uint64, *types.Header]
	codes    *ttlCache[codeCacheKey, []byte]
	blockNum *ttlCache[struct{}, uint64]
}

func (m *cacheMiddleware) BlockNumber(ctx context.Context) (uint64, error) {
	if m.blockNum.ttl > 0 {
		if n, ok := m.blockNum.get(struct{}{}); ok {
			return n, nil
		}
	}

	n, err := m.EthClient.BlockNumber(ctx)
	if err == nil && m.blockNum.ttl > 0 {
		m.blockNum.set(struct{}{}, n)
	}

	return n, err
}

func (m *cacheMiddleware) HeaderByNumber(ctx context.Context, number *big.Int) (*types.Header, error) {
	if number != nil && m.headers.ttl > 0 {
		if bn, ok := m.isCacheableBlock(number); ok {
			if h, exists := m.headers.get(bn); exists {
				return h, nil
			}

			h, err := m.EthClient.HeaderByNumber(ctx, number)
			if err == nil && h != nil {
				m.headers.set(bn, h)
			}

			return h, err
		}
	}

	return m.EthClient.HeaderByNumber(ctx, number)
}

func (m *cacheMiddleware) CodeAt(ctx context.Context, contract common.Address, number *big.Int) ([]byte, error) {
	if m.codes.ttl <= 0 {
		return m.EthClient.CodeAt(ctx, contract, number)
	}

	bn, isSafeBlock := m.isCacheableBlock(number)
	if number != nil && !isSafeBlock {
		return m.EthClient.CodeAt(ctx, contract, number)
	}

	key := codeCacheKey{
		addr:  contract,
		block: bn,
	}

	if code, ok := m.codes.get(key); ok {
		return code, nil
	}

	code, err := m.EthClient.CodeAt(ctx, contract, number)
	if err == nil && len(code) > 0 {
		m.codes.set(key, code)
	}

	return code, err
}

const safeBlockDepth = 2

func (m *cacheMiddleware) isCacheableBlock(number *big.Int) (uint64, bool) {
	if number == nil || !number.IsUint64() {
		return 0, false
	}

	bn := number.Uint64()

	if m.blockNum.ttl > 0 {
		if latest, ok := m.blockNum.get(struct{}{}); ok {
			if latest >= safeBlockDepth && bn > latest-safeBlockDepth {
				return bn, false
			}
		}
	}

	return bn, true
}

type EthClient interface {
	ChainID(ctx context.Context) (*big.Int, error)
	CodeAt(ctx context.Context, addr common.Address, blockNumber *big.Int) ([]byte, error)
	HeaderByNumber(ctx context.Context, blockNumber *big.Int) (*types.Header, error)
	CallContract(ctx context.Context, msg ethereum.CallMsg, blockNumber *big.Int) ([]byte, error)
	FilterLogs(ctx context.Context, q ethereum.FilterQuery) ([]types.Log, error)
	BlockNumber(ctx context.Context) (uint64, error)
	SubscribeNewHead(ctx context.Context, ch chan<- *types.Header) (ethereum.Subscription, error)
	SubscribeFilterLogs(ctx context.Context, q ethereum.FilterQuery, ch chan<- types.Log) (ethereum.Subscription, error)
	Close()
}

type Middleware func(next EthClient) EthClient

func Chain(client EthClient, mws ...Middleware) EthClient {
	for i := len(mws) - 1; i >= 0; i-- {
		if mws[i] != nil {
			client = mws[i](client)
		}
	}

	return client
}

type HookFunc func(
	ctx context.Context,
	method string,
	call func(ctx context.Context) error,
) error

func WithHook(hook HookFunc) Middleware {
	return func(next EthClient) EthClient {
		return &hookClient{
			next: next,
			hook: hook,
		}
	}
}

type hookClient struct {
	next EthClient
	hook HookFunc
}

func runHook[T any](
	ctx context.Context,
	h HookFunc,
	method string,
	fn func(ctx context.Context) (T, error),
) (T, error) {
	var res T
	err := h(ctx, method, func(c context.Context) error {
		var callErr error
		res, callErr = fn(c)
		return callErr
	})

	return res, err
}

func (hc *hookClient) ChainID(ctx context.Context) (*big.Int, error) {
	return runHook(ctx, hc.hook, "eth_chainId", hc.next.ChainID)
}

func (hc *hookClient) BlockNumber(ctx context.Context) (uint64, error) {
	return runHook(ctx, hc.hook, "eth_blockNumber", hc.next.BlockNumber)
}

func (hc *hookClient) HeaderByNumber(ctx context.Context, number *big.Int) (*types.Header, error) {
	return runHook(ctx, hc.hook, "eth_getBlockByNumber", func(ctx context.Context) (*types.Header, error) {
		return hc.next.HeaderByNumber(ctx, number)
	})
}

func (hc *hookClient) CodeAt(ctx context.Context, account common.Address, blockNumber *big.Int) ([]byte, error) {
	return runHook(ctx, hc.hook, "eth_getCode", func(ctx context.Context) ([]byte, error) {
		return hc.next.CodeAt(ctx, account, blockNumber)
	})
}

func (hc *hookClient) CallContract(ctx context.Context, msg ethereum.CallMsg, number *big.Int) ([]byte, error) {
	return runHook(ctx, hc.hook, "eth_call", func(ctx context.Context) ([]byte, error) {
		return hc.next.CallContract(ctx, msg, number)
	})
}

func (hc *hookClient) FilterLogs(ctx context.Context, q ethereum.FilterQuery) ([]types.Log, error) {
	return runHook(ctx, hc.hook, "eth_getLogs", func(ctx context.Context) ([]types.Log, error) {
		return hc.next.FilterLogs(ctx, q)
	})
}

func (hc *hookClient) SubscribeNewHead(ctx context.Context, ch chan<- *types.Header) (ethereum.Subscription, error) {
	return runHook(ctx, hc.hook, "eth_subscribe_newHeads", func(ctx context.Context) (ethereum.Subscription, error) {
		return hc.next.SubscribeNewHead(ctx, ch)
	})
}

func (hc *hookClient) SubscribeFilterLogs(ctx context.Context, q ethereum.FilterQuery, ch chan<- types.Log) (ethereum.Subscription, error) {
	return runHook(ctx, hc.hook, "eth_subscribe_logs", func(ctx context.Context) (ethereum.Subscription, error) {
		return hc.next.SubscribeFilterLogs(ctx, q, ch)
	})
}

func (hc *hookClient) Close() {
	hc.next.Close()
}
