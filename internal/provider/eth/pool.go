package eth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
)

type provider struct {
	label         string // scheme://host without API-key
	client        EthClient
	cooldownUntil atomic.Int64
}

func (p *provider) inCooldown(now time.Time) bool {
	return now.UnixNano() < p.cooldownUntil.Load()
}

func (p *provider) markCooldown(d time.Duration) {
	p.cooldownUntil.Store(time.Now().Add(d).UnixNano())
}

type pool struct {
	providers      []*provider
	rr             atomic.Uint64
	requestTimeout time.Duration
	cooldown       time.Duration
	logger         *slog.Logger
}

type ProviderMiddlewareFactory func(label string) []Middleware

func newPool(
	ctx context.Context,
	urls []string,
	expectedChainId uint64,
	timeout, cooldown time.Duration,
	lg *slog.Logger,
	providerMWs ProviderMiddlewareFactory,
) (*pool, error) {
	if lg == nil {
		lg = slog.Default()
	}

	providers := make([]*provider, 0, len(urls))

	for _, rawUrl := range urls {
		label := sanitizeUrl(rawUrl)

		dialCtx, cancel := context.WithTimeout(ctx, timeout)
		rpcClient, err := rpc.DialContext(dialCtx, rawUrl)
		if err != nil {
			cancel()
			lg.WarnContext(ctx, "ethpool skip ethclient dial failed",
				"label", label,
				"error", err)
			continue
		}
		var c EthClient = ethclient.NewClient(rpcClient)

		chainId, err := c.ChainID(dialCtx)
		cancel()
		if err != nil {
			c.Close()
			lg.WarnContext(ctx, "ethpool skip ethclient chain_id call failed",
				"label", label,
				"error", err)
			continue
		}
		if chainId.Uint64() != expectedChainId {
			c.Close()
			lg.WarnContext(ctx, "ethpool skip ethclient wrong chain_id",
				"label", label,
				"got", chainId.Uint64(),
				"expected", expectedChainId)
			continue
		}

		if providerMWs != nil {
			c = Chain(c, providerMWs(label)...)
		}

		providers = append(providers, &provider{
			label:  label,
			client: c,
		})
	}

	if len(providers) == 0 {
		return nil, fmt.Errorf("no healthy rpc providers available out of %d configured", len(urls))
	}

	return &pool{
		providers:      providers,
		requestTimeout: timeout,
		cooldown:       cooldown,
		logger:         lg,
	}, nil
}

func (p *pool) Close() {
	for _, pr := range p.providers {
		pr.client.Close()
	}
}

func (p *pool) Size() int {
	return len(p.providers)
}

func (p *pool) ChainID(ctx context.Context) (*big.Int, error) {
	return do(ctx, p, func(ctx context.Context, c EthClient) (*big.Int, error) {
		return c.ChainID(ctx)
	})
}

func (p *pool) BlockNumber(ctx context.Context) (uint64, error) {
	return do(ctx, p, func(ctx context.Context, c EthClient) (uint64, error) {
		return c.BlockNumber(ctx)
	})
}

func (p *pool) HeaderByNumber(ctx context.Context, number *big.Int) (*types.Header, error) {
	return do(ctx, p, func(ctx context.Context, c EthClient) (*types.Header, error) {
		return c.HeaderByNumber(ctx, number)
	})
}

func (p *pool) CallContract(ctx context.Context, msg ethereum.CallMsg, blockNumber *big.Int) ([]byte, error) {
	return do(ctx, p, func(ctx context.Context, c EthClient) ([]byte, error) {
		return c.CallContract(ctx, msg, blockNumber)
	})
}

func (p *pool) CodeAt(ctx context.Context, addr common.Address, blockNumber *big.Int) ([]byte, error) {
	return do(ctx, p, func(ctx context.Context, c EthClient) ([]byte, error) {
		return c.CodeAt(ctx, addr, blockNumber)
	})
}

func (p *pool) FilterLogs(ctx context.Context, q ethereum.FilterQuery) ([]types.Log, error) {
	return do(ctx, p, func(ctx context.Context, c EthClient) ([]types.Log, error) {
		return c.FilterLogs(ctx, q)
	})
}

func (p *pool) SubscribeNewHead(ctx context.Context, ch chan<- *types.Header) (ethereum.Subscription, error) {
	return do(ctx, p, func(ctx context.Context, c EthClient) (ethereum.Subscription, error) {
		return c.SubscribeNewHead(ctx, ch)
	})
}

func (p *pool) SubscribeFilterLogs(ctx context.Context, q ethereum.FilterQuery, ch chan<- types.Log) (ethereum.Subscription, error) {
	return do(ctx, p, func(ctx context.Context, c EthClient) (ethereum.Subscription, error) {
		return c.SubscribeFilterLogs(ctx, q, ch)
	})
}

// do executes fn against the pool: it starts at a round-robin provider,
// skips providers in cooldown (unless everyone is cooling), rotates to the
// next provider on retryable errors and returns the last error when all of
// them failed. Non-retryable errors (reverts) surface immediately.
func do[T any](
	ctx context.Context,
	pool *pool,
	fn func(ctx context.Context, c EthClient) (T, error),
) (T, error) {
	var zero T

	n := len(pool.providers)
	if n == 0 {
		return zero, errors.New("no rpc providers in pool")
	}
	start := int((pool.rr.Add(1) - 1) % uint64(n))

	now := time.Now()
	skipCooldown := true
	allCooling := true

	for _, pr := range pool.providers {
		if !pr.inCooldown(now) {
			allCooling = false
			break
		}
	}
	if allCooling {
		skipCooldown = false
	}

	var lastErr error
	for i := 0; i < n; i++ {
		if ctx.Err() != nil {
			return zero, ctx.Err()
		}

		pr := pool.providers[(start+i)%n]
		if skipCooldown && pr.inCooldown(now) {
			continue
		}

		callCtx, cancel := context.WithTimeout(ctx, pool.requestTimeout)
		res, err := fn(callCtx, pr.client)
		cancel()

		if err == nil {
			return res, nil
		}

		if ctx.Err() != nil {
			return zero, ctx.Err()
		}

		if !isRetryableRPCError(err) {
			return zero, err
		}

		pr.markCooldown(pool.cooldown)
		lastErr = err
		pool.logger.InfoContext(ctx, "ethpool provider failed",
			"label", pr.label,
			"cooldown", pool.cooldown,
			"error", err)
	}

	if lastErr == nil {
		return zero, errors.New("all rpc providers skipped")
	}
	return zero, fmt.Errorf("all %d rpc providers failed, last error: %w", n, lastErr)
}

var status429 = regexp.MustCompile(`\b429\b`)

// isRetryableRPCError separates limits/timeouts/networks from the actual contract reverts.
func isRetryableRPCError(err error) bool {
	if err == nil {
		return false
	}

	if errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, io.EOF) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNREFUSED) {
		return true
	}

	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}

	var httpErr rpc.HTTPError
	if errors.As(err, &httpErr) {
		switch httpErr.StatusCode {
		case 403,
			// 403: the provider rejected the request by plan/policy (e.g.
			// eth_getLogs on a free tier). That is a per-provider condition,
			// not a revert of the call — rotate to the next provider.
			408, 429, 500, 502, 503, 504:
			return true
		}
	}

	var rpcErr rpc.Error
	if errors.As(err, &rpcErr) {
		switch rpcErr.ErrorCode() {
		case -32005, // limit exceeded
			-32016, // over rate limit
			-32097, // rate limit
			-32603: // internal error
			return true
		}
	}

	msg := strings.ToLower(err.Error())

	// "429" must match as a standalone token ("http status 429"), never as a
	// part of a block number or tx hash like "block 1429000".
	if status429.MatchString(msg) {
		return true
	}

	retryableSubstrings := []string{
		"too many requests",
		"rate limit",
		"ratelimit",
		"compute units",
		"throughput",
		"daily request count",
		"quota exceeded",
		"limit exceeded",
		"timeout",
		"deadline exceeded",
		"bad gateway",
		"service unavailable",
		"gateway timeout",
		"connection reset",
		"eof",
	}
	for _, s := range retryableSubstrings {
		if strings.Contains(msg, s) {
			return true
		}
	}

	return false
}

func sanitizeUrl(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || len(u.Host) == 0 {
		return "<invalid-rpc-url>"
	}

	return fmt.Sprintf("%s://%s", u.Scheme, u.Host)
}
