//go:build integration

package integration

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan"
	"github.com/elishazesdev/irisscan/internal/config"
	"github.com/elishazesdev/irisscan/internal/indexer"
	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/elishazesdev/irisscan/internal/provider/graphql"
	"github.com/elishazesdev/irisscan/internal/storage/postgres"

	irisabi "github.com/elishazesdev/irisscan/internal/provider/abi/iris-core-abi"

	irisapi "github.com/elishazesdev/irisscan/internal/provider/graphql"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	testpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	forkImage    = "ghcr.io/foundry-rs/foundry:latest"
	pgImage      = "postgres:16-alpine"
	pgPassword   = "irisscan-integration"
	containerTmo = 3 * time.Minute
	bootTmo      = 5 * time.Minute
)

type Env struct {
	Cfg   *config.Config
	Anvil *AnvilControl
	Pool  *pgxpool.Pool
	Store *postgres.Database
	Stub  *GraphQLStub
	GQL   *irisapi.Client

	pg *testpostgres.PostgresContainer
}

//go:embed test.config.yaml
var testConfigYAML []byte

func migrationsFS() fs.FS {
	sub, err := fs.Sub(irisscan.FS, "migrations")
	if err != nil {
		log.Fatalf("integration: migrations fs: %v", err)
	}
	return sub
}

var EnvChain *Env

func Boot() (teardown func(), err error) {
	os.Setenv("POSTGRES_PASSWORD", pgPassword)

	cfg, err := config.Parse(testConfigYAML)
	if err != nil {
		return nil, fmt.Errorf("parse test config: %w", err)
	}
	if cfg.Fork.Block == 0 {
		return nil, fmt.Errorf("fork.block must be set")
	}
	if cfg.Fork.UpstreamURL() == "" {
		u := os.Getenv("RPC_URL")
		if len(u) != 0 {
			cfg.Fork.ApiKey = u
		} else {
			return nil, fmt.Errorf("fork.apikey must be set")
		}
	}
	if cfg.Indexer.EndBlock == 0 {
		return nil, fmt.Errorf("indexer.end_block must be set")
	}
	if cfg.Fork.Block < cfg.Indexer.EndBlock+cfg.Indexer.Confirmations {
		return nil, fmt.Errorf("fork.block %d must be >= end_block %d + confirmations %d",
			cfg.Fork.Block, cfg.Indexer.EndBlock, cfg.Indexer.Confirmations)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)

	anvil, err := startAnvilContainer(ctx, cfg.Fork.Block, cfg.Fork.UpstreamURL())
	if err != nil {
		cancel()
		return nil, fmt.Errorf("start anvil: %w", err)
	}

	pool, pgContainer, err := startTestPostgres(ctx, cfg.Postgres.DSN)
	if err != nil {
		_ = anvil.Close(context.Background())
		cancel()
		return nil, fmt.Errorf("start postgres: %w", err)
	}

	stub, err := newGraphQLStub(cfg, anvil.Eth)
	if err != nil {
		_ = anvil.Close(context.Background())
		_ = pgContainer.Terminate(context.Background())
		cancel()
		return nil, fmt.Errorf("start graphql stub: %w", err)
	}

	gql, err := irisapi.New(
		irisapi.WithEndpoint(stub.URL()),
		irisapi.WithRequestsPerSecond(1000),
		irisapi.WithBurst(1000),
		irisapi.WithMaxRetries(0),
		irisapi.WithHttpTimeout(30*time.Second),
		irisapi.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))),
	)
	if err != nil {
		stub.Close()
		_ = anvil.Close(context.Background())
		_ = pgContainer.Terminate(context.Background())
		cancel()
		return nil, fmt.Errorf("build graphql client: %w", err)
	}

	EnvChain = &Env{
		Cfg:   cfg,
		Anvil: anvil,
		Pool:  pool,
		Store: postgres.New(pool),
		pg:    pgContainer,
		Stub:  stub,
		GQL:   gql,
	}

	return func() {
		cancel()
		stub.Close()
		pool.Close()
		if err := anvil.Close(context.Background()); err != nil {
			log.Printf("integration: WARN stop anvil: %v", err)
		}
		if err := pgContainer.Terminate(context.Background()); err != nil {
			log.Printf("integration: WARN stop postgres: %v", err)
		}
		EnvChain = nil
	}, nil
}

func startTestPostgres(ctx context.Context, dsn string) (*pgxpool.Pool, *testpostgres.PostgresContainer, error) {
	bootCtx, cancelBoot := context.WithTimeout(ctx, bootTmo)
	defer cancelBoot()

	migrationDir, migrationPaths, err := writeEmbeddedMigrations()
	if err != nil {
		return nil, nil, err
	}
	defer os.RemoveAll(migrationDir)

	c, err := testpostgres.Run(bootCtx, pgImage,
		testpostgres.WithDatabase("test"),
		testpostgres.WithUsername("test"),
		testpostgres.WithPassword("test"),
		testpostgres.BasicWaitStrategies(),
		testpostgres.WithInitScripts(migrationPaths...),
	)
	if err != nil {
		return nil, nil, fmt.Errorf("run postgres: %w", err)
	}

	dsn, err = c.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		_ = c.Terminate(ctx)
		return nil, nil, fmt.Errorf("get postgres connection string: %w", err)
	}

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		_ = c.Terminate(ctx)
		return nil, nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		_ = c.Terminate(ctx)
		return nil, nil, fmt.Errorf("ping postgres: %w", err)
	}

	// Fail early and legibly if a migration did not land: the backfill would
	// otherwise surface it as an opaque "relation does not exist".
	var regclass *string
	if err := pool.QueryRow(ctx, "SELECT to_regclass('pods')").Scan(&regclass); err != nil {
		pool.Close()
		_ = c.Terminate(ctx)
		return nil, nil, fmt.Errorf("check pods table: %w", err)
	}
	if regclass == nil {
		pool.Close()
		_ = c.Terminate(ctx)
		return nil, nil, fmt.Errorf("migrations not applied: table pods is missing")
	}

	return pool, c, nil
}

func writeEmbeddedMigrations() (dir string, paths []string, err error) {
	entries, err := fs.ReadDir(irisscan.MigrationFiles, "migrations")
	if err != nil {
		return "", nil, fmt.Errorf("read embedded migrations: %w", err)
	}

	dir, err = os.MkdirTemp("", "irisscan-migrations-*")
	if err != nil {
		return "", nil, fmt.Errorf("create migrations temp dir: %w", err)
	}

	cleanup := func(err error) (string, []string, error) {
		_ = os.RemoveAll(dir)
		return "", nil, err
	}

	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".up.sql") {
			continue
		}

		data, err := fs.ReadFile(irisscan.MigrationFiles, path.Join("migrations", name))
		if err != nil {
			return cleanup(fmt.Errorf("read embedded migration %s: %w", name, err))
		}

		filePath := filepath.Join(dir, name)
		if err := os.WriteFile(filePath, data, 0o600); err != nil {
			return cleanup(fmt.Errorf("write migration %s: %w", name, err))
		}

		paths = append(paths, filePath)
	}

	if len(paths) == 0 {
		return cleanup(fmt.Errorf("no .up.sql migrations found in embedded migration/"))
	}
	sort.Strings(paths)

	return dir, paths, nil
}

func GetEnvChain(t *testing.T) *Env {
	if EnvChain == nil {
		t.Fatal("env chain is nil")
	}

	return EnvChain
}

func (e *Env) ResetStore(t *testing.T) {
	t.Helper()

	ctx := context.Background()
	_, err := e.Pool.Exec(ctx,
		"TRUNCATE TABLE pod_health, position_events, pods, sync_cursor RESTART IDENTITY CASCADE")
	if err != nil {
		t.Fatalf("reset store: %v", err)
	}
}

func (e *Env) ChainID() int32 {
	return int32(e.Cfg.Network.ChainId)
}

type AnvilControl struct {
	forkURL      string
	mu           sync.Mutex
	container    testcontainers.Container
	RPC          *rpc.Client
	Eth          *ethclient.Client
	HTTPEndpoint string
}

func startAnvilContainer(ctx context.Context, forkBlock uint64, upstreamURL string) (*AnvilControl, error) {
	forkURL := upstreamURL

	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = os.TempDir()
	}
	hostCacheDir := filepath.Join(homeDir, ".foundry", "cache")
	if err := os.MkdirAll(hostCacheDir, 0o755); err != nil {
		return nil, fmt.Errorf("create foundry cache dir: %w", err)
	}

	args := []string{
		"--host", "0.0.0.0",
		"--port", "8545",
		"--fork-url", forkURL,
		"--fork-block-number", fmt.Sprintf("%d", forkBlock),
		"--compute-units-per-second", "1000",
		"--retries", "5",
		"--no-rate-limit",
	}

	bootCtx, cancelBoot := context.WithTimeout(ctx, bootTmo)
	defer cancelBoot()

	c, err := testcontainers.Run(bootCtx, forkImage,
		testcontainers.WithEntrypoint("anvil"),
		testcontainers.WithCmd(args...),
		testcontainers.WithExposedPorts("8545/tcp"),
		testcontainers.WithConfigModifier(func(cfg *container.Config) {
			cfg.User = "0:0"
		}),
		testcontainers.WithHostConfigModifier(func(hostCfg *container.HostConfig) {
			hostCfg.Binds = []string{fmt.Sprintf("%s:/root/.foundry/cache", hostCacheDir)}
		}),
		testcontainers.WithWaitStrategy(
			wait.ForAll(
				wait.ForLog("Listening on 0.0.0.0:8545"),
				wait.ForListeningPort("8545/tcp"),
			).WithDeadline(containerTmo),
		),
	)
	if err != nil {
		if c != nil {
			DumpContainerLogs(ctx, c, "anvil")
		}
		return nil, fmt.Errorf("run anvil: %w", err)
	}

	endpoint, err := c.Endpoint(ctx, "http")
	if err != nil {
		return nil, fmt.Errorf("anvil http endpoint: %w", err)
	}

	rpcClient, err := rpc.DialContext(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("dial anvil rpc: %w", err)
	}

	// The whole suite assumes a mainnet fork: config enforces chain_id == 1,
	// and every address below only exists there.
	chainID, err := ethclient.NewClient(rpcClient).ChainID(ctx)
	if err != nil {
		return nil, fmt.Errorf("anvil eth_chainId: %w", err)
	}
	if chainID.Uint64() != 1 {
		return nil, fmt.Errorf("fork chain id %d, want 1", chainID.Uint64())
	}

	return &AnvilControl{
		container:    c,
		RPC:          rpcClient,
		Eth:          ethclient.NewClient(rpcClient),
		HTTPEndpoint: endpoint,
		forkURL:      forkURL,
	}, nil
}

func (a *AnvilControl) Close(ctx context.Context) error {
	if a.RPC != nil {
		a.RPC.Close()
	}
	if a.container != nil {
		return a.container.Terminate(ctx)
	}
	return nil
}

func (a *AnvilControl) Isolate(t *testing.T) {
	t.Helper()

	a.mu.Lock()
	ctx := context.Background()

	var snapshotID string
	if err := a.RPC.CallContext(ctx, &snapshotID, "evm_snapshot"); err != nil {
		a.mu.Unlock()
		t.Fatalf("evm_snapshot: %v", err)
	}

	t.Cleanup(func() {
		defer a.mu.Unlock()

		var reverted bool
		err := a.RPC.CallContext(ctx, &reverted, "evm_revert", snapshotID)
		if err != nil || !reverted {
			t.Fatalf("evm_revert %s (err: %v): dirty state left behind", snapshotID, err)
		}
	})
}

func (a *AnvilControl) TimeTravel(t *testing.T, duration time.Duration) {
	t.Helper()
	ctx := context.Background()

	if err := a.RPC.CallContext(ctx, nil, "evm_increaseTime", uint64(duration.Seconds())); err != nil {
		t.Fatalf("evm_increaseTime: %v", err)
	}
	if err := a.RPC.CallContext(ctx, nil, "evm_mine"); err != nil {
		t.Fatalf("evm_mine: %v", err)
	}
}

func (a *AnvilControl) SetBalance(t *testing.T, addr common.Address, wei *big.Int) {
	t.Helper()
	if err := a.RPC.CallContext(context.Background(), nil, "anvil_setBalance",
		addr.Hex(), fmt.Sprintf("0x%x", wei)); err != nil {
		t.Fatalf("anvil_setBalance: %v", err)
	}
}

func (a *AnvilControl) Snapshot(ctx context.Context) (string, error) {
	var id string
	err := a.RPC.CallContext(ctx, &id, "evm_snapshot")
	return id, err
}

func TakeLogForPod(t *testing.T, pod string) types.Log {
	t.Helper()
	ctx := context.Background()

	env := GetEnvChain(t)

	logs, err := filterLogsChunked(
		ctx,
		env.Anvil.Eth,
		ethereum.FilterQuery{
			FromBlock: new(big.Int).SetUint64(GetEnvChain(t).Cfg.Network.StartBlock),
			ToBlock:   new(big.Int).SetUint64(GetEnvChain(t).Cfg.Indexer.EndBlock),
			Addresses: []common.Address{common.HexToAddress(GetEnvChain(t).Cfg.Contracts.IrisCore)},
			Topics: [][]common.Hash{
				{TakeEventID(t)},
				nil,
				{common.HexToHash(pod)},
			},
		},
		10_000,
	)

	require.NoError(t, err, "eth_getLogs Take for %s", pod)
	require.Lenf(t, logs, 1, "want exactly one Take for %s, got %d", pod, len(logs))
	return logs[0]
}

type capturedRequest struct {
	Method string
	Header http.Header
	Body   string
}

type requestLog struct {
	mu   sync.Mutex
	reqs []capturedRequest
}

func (l *requestLog) Add(r *http.Request, body string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.reqs = append(l.reqs, capturedRequest{
		Method: r.Method,
		Header: r.Header.Clone(),
		Body:   body,
	})
}

func (l *requestLog) All() []capturedRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]capturedRequest, len(l.reqs))
	copy(out, l.reqs)
	return out
}

func (l *requestLog) Count() int { return len(l.All()) }

func (l *requestLog) DecodeAll(t *testing.T) []graphql.GraphQLRequest {
	t.Helper()
	captured := l.All()
	out := make([]graphql.GraphQLRequest, 0, len(captured))
	for i, c := range captured {
		var req graphql.GraphQLRequest
		if err := json.Unmarshal([]byte(c.Body), &req); err != nil {
			t.Fatalf("request #%d: decode body %q: %v", i+1, c.Body, err)
		}
		out = append(out, req)
	}
	return out
}

type serverReply struct {
	status  int
	body    string
	headers map[string]string
}

func jsonReply(body string) *serverReply {
	return &serverReply{status: http.StatusOK, body: body}
}

func graphqlServer(t *testing.T, fn func(n int, req graphql.GraphQLRequest) *serverReply) (*httptest.Server, *requestLog) {
	t.Helper()

	log := new(requestLog)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		log.Add(r, string(body))

		var req graphql.GraphQLRequest
		_ = json.Unmarshal(body, &req)

		reply := fn(log.Count(), req)
		if reply == nil {
			http.Error(w, "no reply configured", http.StatusInternalServerError)
			return
		}
		for k, v := range reply.headers {
			w.Header().Set(k, v)
		}
		w.WriteHeader(reply.status)
		_, _ = io.WriteString(w, reply.body)
	}))
	t.Cleanup(srv.Close)

	return srv, log
}

// wadScale converts a uint16 basis-point value read from Iris.getLoan into the
// 1e18 WAD the GraphQL schema exposes. Verified against the live subgraph for
// pod 0x2d4f5498d5ef6069c7e97062d846e5053ce633ff:
//
//	chain fixedRate  451 -> "45100000000000000"
//	chain bondLltv  9000 -> "900000000000000000"
//	chain fee      1000 -> "100000000000000000"
var wadScale = new(big.Int).Exp(big.NewInt(10), big.NewInt(14), nil)

func ToWad(v uint16) string {
	return new(big.Int).Mul(big.NewInt(int64(v)), wadScale).String()
}

const erc20ABIJSON = `[
  {"type":"function","name":"symbol","inputs":[],"outputs":[{"name":"","type":"string"}],"stateMutability":"view"},
  {"type":"function","name":"decimals","inputs":[],"outputs":[{"name":"","type":"uint8"}],"stateMutability":"view"}
]`

var erc20ABI = mustERC20ABI()

func mustERC20ABI() abi.ABI {
	parsed, err := abi.JSON(strings.NewReader(erc20ABIJSON))
	if err != nil {
		panic(fmt.Sprintf("parse erc20 abi: %v", err))
	}
	return parsed
}

type GraphQLStub struct {
	srv *httptest.Server
	log *requestLog

	eth      *ethclient.Client
	cfg      *config.Config
	iris     *irisabi.IrisCaller
	filterer *irisabi.IrisFilterer
	irisAddr common.Address
	takeID   common.Hash

	tokens map[string]models.Token

	mu     sync.Mutex
	takes  map[string]irisabi.Quote
	loaded bool
}

func newGraphQLStub(cfg *config.Config, eth *ethclient.Client) (*GraphQLStub, error) {
	irisAddr := common.HexToAddress(cfg.Contracts.IrisCore)

	caller, err := irisabi.NewIrisCaller(irisAddr, eth)
	if err != nil {
		return nil, fmt.Errorf("bind iris caller: %w", err)
	}
	filterer, err := irisabi.NewIrisFilterer(irisAddr, eth)
	if err != nil {
		return nil, fmt.Errorf("bind iris filterer: %w", err)
	}

	s := &GraphQLStub{
		log:      new(requestLog),
		eth:      eth,
		cfg:      cfg,
		iris:     caller,
		filterer: filterer,
		irisAddr: irisAddr,
		takeID:   TakeEventIDOrPanic(),
		tokens:   make(map[string]models.Token, len(cfg.Tokens)),
	}
	for _, tok := range cfg.Tokens {
		s.tokens[models.NormalizeAddress(tok.Address)] = models.Token{
			ChainId:  1,
			Address:  models.NormalizeAddress(tok.Address),
			Symbol:   tok.Symbol,
			Decimals: tok.Decimals,
		}
	}

	s.srv = httptest.NewServer(http.HandlerFunc(s.serveHTTP))
	return s, nil
}

func (s *GraphQLStub) URL() string {
	return s.srv.URL
}

func (s *GraphQLStub) Log() *requestLog {
	return s.log
}

func (s *GraphQLStub) Close() { s.srv.Close() }

func (s *GraphQLStub) serveHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.log.Add(r, string(body))

	var req graphql.GraphQLRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeGraphQLError(w, fmt.Sprintf("bad request body: %v", err))
		return
	}

	data, err := s.dispatch(r.Context(), req)
	if err != nil {
		writeGraphQLError(w, err.Error())
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = io.WriteString(w, `{"data":`+data+`}`)
}

func (s *GraphQLStub) dispatch(ctx context.Context, req graphql.GraphQLRequest) (string, error) {
	switch {
	case strings.Contains(req.Query, "_meta"):
		return s.resolveMeta(ctx)
	case strings.Contains(req.Query, "__typename"):
		return `{"__typename":"Query"}`, nil
	case strings.Contains(req.Query, "loan(chainId:"):
		pod, _ := req.Variables["pod"].(string)
		loan, err := s.resolveLoan(ctx, pod)
		if err != nil {
			return "", err
		}
		if loan == nil {
			return `{"loan":null}`, nil // maps to domain.ErrGraphQLNotFound
		}
		return marshalData("loan", loan)
	default:
		return "", fmt.Errorf("graphql stub: operation not implemented: %s", oneLine(req.Query))
	}
}

func (s *GraphQLStub) resolveMeta(ctx context.Context) (string, error) {
	head, err := s.eth.BlockNumber(ctx)
	if err != nil {
		return "", fmt.Errorf("graphql stub: eth_blockNumber: %w", err)
	}
	return fmt.Sprintf(`{"_meta":{"status":"synced","block":{"number":%d}}}`, head), nil
}

func (s *GraphQLStub) resolveLoan(ctx context.Context, pod string) (*models.Loan, error) {
	key := models.NormalizeAddress(pod)
	if key == "" {
		return nil, fmt.Errorf("graphql stub: empty pod argument")
	}
	addr := common.HexToAddress(key)

	quote, ok, err := s.takeQuote(ctx, addr)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, nil
	}

	terms, err := s.iris.GetLoan(&bind.CallOpts{Context: ctx}, addr)
	if err != nil {
		return nil, fmt.Errorf("graphql stub: Iris.getLoan(%s): %w", key, err)
	}

	return &models.Loan{
		ChainId:         1, // default, hardcoded
		Pod:             key,
		Borrower:        models.NormalizeAddress(terms.Borrower.Hex()),
		Solver:          models.NormalizeAddress(terms.Solver.Hex()),
		VenueBitmap:     terms.VenueBitmap.String(),
		Fee:             ToWad(terms.Fee),
		FixedRate:       ToWad(terms.FixedRate),
		OverdueRate:     ToWad(terms.OverdueRate),
		BondLltv:        ToWad(terms.BondLltv),
		Maturity:        models.JSONInt64(terms.Maturity),
		Duration:        models.JSONInt64(quote.Duration.Int64()),
		OverduePeriod:   models.JSONInt64(terms.OverduePeriod),
		CollateralToken: s.token(ctx, terms.CollateralToken),
		DebtToken:       s.token(ctx, terms.DebtToken),
	}, nil
}

func (s *GraphQLStub) takeQuote(ctx context.Context, pod common.Address) (irisabi.Quote, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.loaded {
		if err := s.loadTakes(ctx); err != nil {
			return irisabi.Quote{}, false, err
		}
	}
	q, ok := s.takes[models.NormalizeAddress(pod.Hex())]
	return q, ok, nil
}

func (s *GraphQLStub) loadTakes(ctx context.Context) error {
	from := s.cfg.Network.StartBlock
	to := s.cfg.Indexer.EndBlock
	if to == 0 {
		return fmt.Errorf("graphql stub: indexer.end_block is not set, cannot find Take events")
	}

	env := EnvChain

	logs, err := filterLogsChunked(
		ctx,
		env.Anvil.Eth,
		ethereum.FilterQuery{
			FromBlock: new(big.Int).SetUint64(from),
			ToBlock:   new(big.Int).SetUint64(to),
			Addresses: []common.Address{s.irisAddr},
			Topics:    [][]common.Hash{{s.takeID}},
		},
		10_000,
	)
	if err != nil {
		return fmt.Errorf("graphql stub: eth_getLogs Take %d..%d: %w", from, to, err)
	}

	s.takes = make(map[string]irisabi.Quote, len(logs))
	for i := range logs {
		ev, err := s.filterer.ParseTake(logs[i])
		if err != nil {
			return fmt.Errorf("graphql stub: parse Take at block %d: %w", logs[i].BlockNumber, err)
		}
		s.takes[models.NormalizeAddress(ev.Pod.Hex())] = ev.Quote
	}
	s.loaded = true
	return nil
}

func (s *GraphQLStub) token(ctx context.Context, addr common.Address) models.Token {
	key := models.NormalizeAddress(addr.Hex())
	if t, ok := s.tokens[key]; ok {
		return t
	}

	out := models.Token{ChainId: 1, Address: key}
	if sym := s.erc20String(ctx, addr, "symbol"); sym != "" {
		out.Symbol = sym
	}
	if dec, ok := s.erc20Uint(ctx, addr, "decimals"); ok {
		out.Decimals = int(dec)
	}
	return out
}

func (s *GraphQLStub) erc20Call(ctx context.Context, addr common.Address, method string) []any {
	data, err := erc20ABI.Pack(method)
	if err != nil {
		return nil
	}
	raw, err := s.eth.CallContract(ctx, ethereum.CallMsg{To: &addr, Data: data}, nil)
	if err != nil {
		return nil
	}
	vals, err := erc20ABI.Unpack(method, raw)
	if err != nil {
		return nil
	}
	return vals
}

func (s *GraphQLStub) erc20String(ctx context.Context, addr common.Address, method string) string {
	vals := s.erc20Call(ctx, addr, method)
	if len(vals) == 0 {
		return ""
	}
	v, _ := vals[0].(string)
	return v
}

func (s *GraphQLStub) erc20Uint(ctx context.Context, addr common.Address, method string) (uint8, bool) {
	vals := s.erc20Call(ctx, addr, method)
	if len(vals) == 0 {
		return 0, false
	}
	v, ok := vals[0].(uint8)
	return v, ok
}

func marshalData(field string, v any) (string, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("graphql stub: marshal %s: %w", field, err)
	}
	return fmt.Sprintf("{%q:%s}", field, raw), nil
}

func writeGraphQLError(w http.ResponseWriter, msg string) {
	body, _ := json.Marshal(map[string]any{
		"errors": []map[string]string{{"message": msg}},
	})
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func TakeEventIDOrPanic() common.Hash {
	parsed, err := IrisABI()
	if err != nil {
		panic(err)
	}
	ev, ok := parsed.Events["Take"]
	if !ok {
		panic("Iris.abi.json has no Take event")
	}
	return ev.ID
}

func IrisABI() (abi.ABI, error) {
	raw, err := irisabi.ABIFiles.ReadFile("Iris.abi.json")
	if err != nil {
		return abi.ABI{}, fmt.Errorf("read Iris.abi.json: %w", err)
	}
	return abi.JSON(bytes.NewReader(raw))
}

func NewTestBackfill(t *testing.T) *indexer.Backfill {
	t.Helper()

	decoder := NewTestDecoder(t, GetEnvChain(t).Cfg, indexer.NewHeaderTimestamps(GetEnvChain(t).Anvil.Eth))

	reducer := indexer.NewReducer(true)
	reducer.StaticsLookup = indexer.NewLoanStaticsLookup(context.Background(), GetEnvChain(t).GQL.LoanById)

	return indexer.NewBackfill(indexer.BackfillConfig{
		ChainID:       GetEnvChain(t).ChainID(),
		DeployBlock:   GetEnvChain(t).Cfg.Network.StartBlock,
		EndBlock:      GetEnvChain(t).Cfg.Indexer.EndBlock,
		ChunkSize:     GetEnvChain(t).Cfg.Indexer.ChunkSize,
		Confirmations: GetEnvChain(t).Cfg.Indexer.Confirmations,
		Addresses:     ProtocolAddresses(GetEnvChain(t).Cfg),
	},
		GetEnvChain(t).Anvil.Eth, // LogFetcher
		GetEnvChain(t).Anvil.Eth, // HeadBackend
		GetEnvChain(t).Anvil.Eth, // HeaderBackend
		decoder, reducer, GetEnvChain(t).Store, slog.Default())
}

func ChainTakePods(t *testing.T) map[string]struct{} {
	t.Helper()
	ctx := context.Background()

	env := GetEnvChain(t)

	logs, err := filterLogsChunked(
		ctx,
		env.Anvil.Eth,
		ethereum.FilterQuery{
			FromBlock: new(big.Int).SetUint64(env.Cfg.Network.StartBlock),
			ToBlock:   new(big.Int).SetUint64(env.Cfg.Indexer.EndBlock),
			Addresses: []common.Address{
				common.HexToAddress(env.Cfg.Contracts.IrisCore),
			},
			Topics: [][]common.Hash{{TakeEventID(t)}},
		},
		10_000,
	)
	require.NoError(t, err, "eth_getLogs Take on the fork")

	pods := make(map[string]struct{}, len(logs))
	for i, l := range logs {
		require.Lenf(t, l.Topics, 3, "Take #%d: want [sig, caller, pod] topics", i)
		pod := models.NormalizeAddress(common.BytesToAddress(l.Topics[2].Bytes()).Hex())
		pods[pod] = struct{}{}
	}
	return pods
}

func CountPods(t *testing.T) int64 {
	t.Helper()
	sc, err := EnvChain.Store.StatusCounts(context.Background(), GetEnvChain(t).ChainID())
	require.NoError(t, err, "status counts")
	return sc.Pods
}

var protocolABIFiles = []string{
	"Iris.abi.json",
	"Pod.abi.json",
	"Blm.abi.json",
	"WhitelistBlm.abi.json",
	"AaveV3Adapter.abi.json",
	"MorphoBlueAdapter.abi.json",
	"Bundler3.abi.json",
	"EthereumGeneralAdapter1.abi.json",
}

func ProtocolABIRaw() (primary []byte, extras [][]byte, err error) {
	for i, name := range protocolABIFiles {
		raw, readErr := irisabi.ABIFiles.ReadFile(name)
		if readErr != nil {
			return nil, nil, fmt.Errorf("read embedded abi %s: %w", name, readErr)
		}
		if i == 0 {
			primary = raw
			continue
		}
		extras = append(extras, raw)
	}
	return primary, extras, nil
}

func MustIRISABI(t *testing.T) abi.ABI {
	t.Helper()

	parsed, err := IrisABI()
	if err != nil {
		t.Fatalf("Iris.abi.json: %v", err)
	}
	return parsed
}

func TakeEventID(t *testing.T) common.Hash {
	t.Helper()

	ev, ok := MustIRISABI(t).Events["Take"]
	if !ok {
		t.Fatal("Iris.abi.json has no Take event")
	}
	return ev.ID
}

func ProtocolAddresses(cfg *config.Config) []common.Address {
	addrs := []common.Address{
		common.HexToAddress(cfg.Contracts.IrisCore),
		common.HexToAddress(cfg.Contracts.PodImpl),
		common.HexToAddress(cfg.Contracts.Blm),
		common.HexToAddress(cfg.Contracts.WhitelistBlm),
		common.HexToAddress(cfg.Contracts.Bundler3),
		common.HexToAddress(cfg.Contracts.GeneralAdapter),
	}
	for _, v := range cfg.Venues {
		addrs = append(addrs, common.HexToAddress(v.Adapter))
	}
	return addrs
}

func ProtocolRoles(cfg *config.Config) map[string]string {
	roles := map[string]string{
		cfg.Contracts.IrisCore:       indexer.RoleIris,
		cfg.Contracts.PodImpl:        indexer.RolePod,
		cfg.Contracts.Blm:            indexer.RoleBLM,
		cfg.Contracts.WhitelistBlm:   indexer.RoleBLM,
		cfg.Contracts.GeneralAdapter: indexer.RoleAdapter,
	}
	for _, v := range cfg.Venues {
		roles[v.Adapter] = indexer.RoleAdapter
	}
	return roles
}

func NewTestDecoder(t *testing.T, cfg *config.Config, ts indexer.TimestampSource) *indexer.Decoder {
	t.Helper()

	primary, extras, err := ProtocolABIRaw()
	if err != nil {
		t.Fatalf("load protocol ABIs: %v", err)
	}

	decoder, err := indexer.NewDecoder(indexer.DecoderConfig{
		ChainId:          int32(cfg.Network.ChainId),
		ABIJson:          primary,
		ExtraABI:         extras,
		Roles:            ProtocolRoles(cfg),
		AssumeEmitterPod: false,
		Unknown:          indexer.UnknownError,
	}, ts)
	if err != nil {
		t.Fatalf("build decoder: %v", err)
	}
	return decoder
}

func DumpContainerLogs(ctx context.Context, c testcontainers.Container, name string) {
	logs, err := c.Logs(ctx)
	if err != nil {
		return
	}
	defer logs.Close()
	b, _ := io.ReadAll(logs)
	log.Printf("%s container logs\n%s\n", name, string(b))
}

type logFilterer interface {
	FilterLogs(ctx context.Context, q ethereum.FilterQuery) ([]types.Log, error)
}

func filterLogsChunked(
	ctx context.Context,
	client logFilterer,
	q ethereum.FilterQuery,
	chunkSize uint64,
) ([]types.Log, error) {
	if chunkSize == 0 {
		return nil, fmt.Errorf("chunkSize must be greater than zero")
	}
	if q.FromBlock == nil || q.ToBlock == nil {
		return nil, fmt.Errorf("FromBlock and ToBlock must be set")
	}
	if q.FromBlock.Sign() < 0 || q.ToBlock.Sign() < 0 {
		return nil, fmt.Errorf("block numbers must not be negative")
	}
	if q.FromBlock.Cmp(q.ToBlock) > 0 {
		return nil, fmt.Errorf("FromBlock is greater than ToBlock")
	}

	var all []types.Log
	from := new(big.Int).Set(q.FromBlock)
	end := new(big.Int).Set(q.ToBlock)
	maxSpan := new(big.Int).SetUint64(chunkSize - 1)

	for from.Cmp(end) <= 0 {
		to := new(big.Int).Add(from, maxSpan)
		if to.Cmp(end) > 0 {
			to.Set(end)
		}

		chunkQuery := q
		chunkQuery.FromBlock = new(big.Int).Set(from)
		chunkQuery.ToBlock = new(big.Int).Set(to)

		logs, err := client.FilterLogs(ctx, chunkQuery)
		if err != nil {
			return nil, fmt.Errorf("eth_getLogs blocks %s-%s: %w", from, to, err)
		}
		all = append(all, logs...)

		from = new(big.Int).Add(to, big.NewInt(1))
	}

	return all, nil
}
