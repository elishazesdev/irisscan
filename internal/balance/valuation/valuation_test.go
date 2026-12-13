package valuation

import (
	"context"
	"errors"
	"math/big"
	"reflect"
	"testing"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

const (
	accCash       ledger.AccountCode = "cash"
	accCollateral ledger.AccountCode = "collateral"
	accCapital    ledger.AccountCode = "capital"
	accConversion ledger.AccountCode = "conversion"
	accMarkAsset  ledger.AccountCode = "mark-asset"
	accMarkEquity ledger.AccountCode = "mark-equity"

	weth  = ledger.Asset("WETH")
	weeth = ledger.Asset("weETH")
	usd   = ledger.Asset("USD")
)

var seedTs = time.Date(2024, 5, 1, 12, 0, 0, 0, time.UTC)

func testChart() ledger.Chart {
	return ledger.Chart{
		{Code: accCash, Type: ledger.TypeAsset},
		{Code: accCollateral, Type: ledger.TypeAsset},
		{Code: accCapital, Type: ledger.TypeEquity},
		{Code: accConversion, Type: ledger.TypeEquity, AllowNegative: true},
		{Code: accMarkAsset, Type: ledger.TypeAsset, AllowNegative: true},
		{Code: accMarkEquity, Type: ledger.TypeEquity, AllowNegative: true},
	}
}

func testConfig() Config {
	return Config{
		Numeraire:          usd,
		Source:             "test:vault",
		Scope:              []ledger.AccountCode{accConversion},
		MarkAsset:          accMarkAsset,
		MarkEquity:         accMarkEquity,
		ConversionAccounts: []ledger.AccountCode{accConversion},
	}
}

// testPricer prices 1 WETH = 2000 USD, 1 weETH = 2100 USD; the numeraire is
// the identity (price = WAD, decimals = 18).
func testPricer() StaticPricer {
	return StaticPricer{Prices: map[ledger.Asset]Price{
		weth:  {Value: WadPrice(2000), Decimals: 18},
		weeth: {Value: WadPrice(2100), Decimals: 18},
		usd:   {Value: WadPrice(1), Decimals: 18},
	}}
}

// oneToken is 10^18 — the natural unit of the test tokens.
func oneToken() *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil)
}

func line(acc ledger.AccountCode, asset ledger.Asset, isDebit bool, amount *big.Int) ledger.Line {
	return ledger.Line{Account: acc, Asset: asset, IsDebit: isDebit, Amount: amount}
}

func mustPost(t *testing.T, e *ledger.Engine, entry ledger.Entry) int {
	t.Helper()
	id, err := e.Post(context.Background(), entry)
	if err != nil {
		t.Fatalf("Post(%q) error: %v", entry.IdempotencyKey, err)
	}
	return id
}

// seed books the same position in every fixture:
//
//  1. deposit 1 WETH                    -> cash +1, capital +1
//  2. convert 1 WETH into 1 weETH       -> collateral +1 weETH,
//     conversion { -1 WETH, +1 weETH }, cash 0
//
// At the test prices the conversion position is worth 2100 - 2000 = +100 USD.
func seed(t *testing.T, e *ledger.Engine) {
	t.Helper()
	mustPost(t, e, ledger.Entry{
		IdempotencyKey: "seed:1", Desc: "deposit 1 WETH", Ts: seedTs,
		Lines: []ledger.Line{
			line(accCash, weth, true, oneToken()),
			line(accCapital, weth, false, oneToken()),
		},
	})
	mustPost(t, e, ledger.Entry{
		IdempotencyKey: "seed:2", Desc: "convert 1 WETH into 1 weETH", Ts: seedTs,
		Lines: []ledger.Line{
			line(accCollateral, weeth, true, oneToken()),
			line(accConversion, weeth, false, oneToken()),
			line(accConversion, weth, true, oneToken()),
			line(accCash, weth, false, oneToken()),
		},
	})
}

func newFixture(t *testing.T, pricer Pricer) (*ledger.Engine, *Valuation) {
	t.Helper()
	engine, err := ledger.New(testChart())
	if err != nil {
		t.Fatalf("ledger.New() error: %v", err)
	}
	v, err := New(engine, pricer, testConfig())
	if err != nil {
		t.Fatalf("valuation.New() error: %v", err)
	}
	seed(t, engine)
	return engine, v
}

func assertWad(t *testing.T, name string, got, want *big.Int) {
	t.Helper()
	if got == nil || got.Cmp(want) != 0 {
		t.Fatalf("%s = %s, want %s", name, got, want)
	}
}

func TestNewValidation(t *testing.T) {
	if _, err := New(nil, testPricer(), testConfig()); !errors.Is(err, ErrConfig) {
		t.Fatalf("New(nil engine) = %v, want %v", err, ErrConfig)
	}
	if _, err := New(nil, nil, testConfig()); !errors.Is(err, ErrConfig) {
		t.Fatalf("New(nil pricer) = %v, want %v", err, ErrConfig)
	}
	cfg := testConfig()
	cfg.Numeraire = ""
	if _, err := New(nil, testPricer(), cfg); !errors.Is(err, ErrConfig) {
		t.Fatalf("New(no numeraire) = %v, want %v", err, ErrConfig)
	}
}

func TestReport(t *testing.T) {
	_, v := newFixture(t, testPricer())

	rep, err := v.Report(context.Background(), seedTs)
	if err != nil {
		t.Fatalf("Report() error: %v", err)
	}

	if rep.Numeraire != usd || !rep.Ts.Equal(seedTs) || rep.Ts.Location() != time.UTC {
		t.Fatalf("report meta: numeraire=%s ts=%s", rep.Numeraire, rep.Ts)
	}
	assertWad(t, "Assets", rep.Assets, WadPrice(2100)) // 1 weETH @ 2100
	assertWad(t, "Liabilities", rep.Liabilities, WadPrice(0))
	assertWad(t, "Equity", rep.Equity, WadPrice(2100)) // 1 WETH @ 2000 + conversion +100
	assertWad(t, "NAV", rep.NAV, WadPrice(2100))
	assertWad(t, "Residual", rep.Residual, WadPrice(0))
	assertWad(t, "Conversion", rep.Conversion, WadPrice(100))
	assertWad(t, "Booked", rep.Booked, WadPrice(0))

	// The zeroed cash cell is not part of the trial balance: 4 positions,
	// sorted by (account, asset).
	wantOrder := []ledger.AccountCode{accCapital, accCollateral, accConversion, accConversion}
	if len(rep.Positions) != len(wantOrder) {
		t.Fatalf("positions = %d, want %d: %+v", len(rep.Positions), len(wantOrder), rep.Positions)
	}
	for i, want := range wantOrder {
		if rep.Positions[i].Account != want {
			t.Fatalf("position %d = %s, want %s (order must be deterministic)", i, rep.Positions[i].Account, want)
		}
	}

	// Balances stay in token units, values are WAD numeraire.
	pos, ok := rep.Position(accConversion, weth)
	if !ok {
		t.Fatal("conversion/WETH position not found")
	}
	if pos.Balance.Cmp(new(big.Int).Neg(oneToken())) != 0 {
		t.Fatalf("conversion/WETH balance = %s, want -1e18", pos.Balance)
	}
	assertWad(t, "position price", pos.Price, WadPrice(2000))
	assertWad(t, "position value", pos.Value, WadPrice(-2000))
	if pos.Memo {
		t.Fatal("conversion must not be a memo account")
	}
}

// The same state and the same block timestamp must give a byte-for-byte
// identical report.
func TestReportDeterministic(t *testing.T) {
	_, v := newFixture(t, testPricer())

	first, err := v.Report(context.Background(), seedTs)
	if err != nil {
		t.Fatalf("Report() error: %v", err)
	}
	second, err := v.Report(context.Background(), seedTs)
	if err != nil {
		t.Fatalf("Report() error: %v", err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("reports differ:\n%+v\n%+v", first, second)
	}
}

func TestReportTimestampRules(t *testing.T) {
	_, v := newFixture(t, testPricer())

	t.Run("explicit timestamp is normalized to UTC", func(t *testing.T) {
		zone := time.FixedZone("UTC+3", 3*3600)
		local := time.Date(2024, 5, 1, 15, 0, 0, 0, zone)
		rep, err := v.Report(context.Background(), local)
		if err != nil {
			t.Fatalf("Report() error: %v", err)
		}
		if rep.Ts.Location() != time.UTC || !rep.Ts.Equal(local) {
			t.Fatalf("Ts = %s (%s), want the same instant in UTC", rep.Ts, rep.Ts.Location())
		}
	})

	t.Run("zero falls back to now", func(t *testing.T) {
		before := time.Now().UTC().Add(-time.Second)
		rep, err := v.Report(context.Background(), time.Time{})
		if err != nil {
			t.Fatalf("Report() error: %v", err)
		}
		if rep.Ts.IsZero() || rep.Ts.Before(before) || rep.Ts.Location() != time.UTC {
			t.Fatalf("Ts = %s, want now in UTC", rep.Ts)
		}
	})
}

// failingPricer delegates to a static table but fails for one asset.
type failingPricer struct {
	StaticPricer
	failFor ledger.Asset
	err     error
}

func (p failingPricer) Price(ctx context.Context, asset ledger.Asset, ts time.Time) (*big.Int, error) {
	if asset == p.failFor {
		return nil, p.err
	}
	return p.StaticPricer.Price(ctx, asset, ts)
}

// A pricer failure surfaces both sentinels (ErrNoPrice and the oracle's own
// error) and never touches the engine.
func TestReportPriserFailure(t *testing.T) {
	oracleDown := errors.New("oracle is down")
	pricer := failingPricer{StaticPricer: testPricer(), failFor: weeth, err: oracleDown}
	engine, v := newFixture(t, pricer)

	beforeEntries := engine.LastEntryID()
	beforeBalances := engine.TrialBalance()

	if _, err := v.Report(context.Background(), seedTs); !errors.Is(err, ErrNoPrice) {
		t.Fatalf("Report() = %v, want %v", err, ErrNoPrice)
	} else if !errors.Is(err, oracleDown) {
		t.Fatalf("Report() = %v, want the oracle error preserved", err)
	}

	if got := engine.LastEntryID(); got != beforeEntries {
		t.Fatalf("journal changed on a read-only failure: %d != %d", got, beforeEntries)
	}
	if !reflect.DeepEqual(engine.TrialBalance(), beforeBalances) {
		t.Fatal("balances changed on a read-only failure")
	}
}

func TestReportCancelledContext(t *testing.T) {
	_, v := newFixture(t, testPricer())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := v.Report(ctx, seedTs); !errors.Is(err, context.Canceled) {
		t.Fatalf("Report() = %v, want %v", err, context.Canceled)
	}
}

// Config.Balances lets a business layer (iris) hand time-adjusted balances to
// the report without mutating the engine: e.g. legs that only accrue on-chain
// are virtually accrued to the requested blockTimestamp.
func TestBalancesHook(t *testing.T) {
	engine, v := newFixture(t, testPricer())
	called := false
	v.cfg.Balances = func(ctx context.Context, ts time.Time) (ledger.TrialBalance, error) {
		called = true
		if !ts.Equal(seedTs) {
			t.Fatalf("hook ts = %s, want %s", ts, seedTs)
		}
		tb := engine.TrialBalance()
		// virtual accrual: capital/WETH grows from 1e18 to 1.5e18
		tb[accCapital][weth] = new(big.Int).Mul(big.NewInt(15), new(big.Int).Exp(big.NewInt(10), big.NewInt(17), nil))
		return tb, nil
	}

	rep, err := v.Report(context.Background(), seedTs)
	if err != nil {
		t.Fatalf("Report() error: %v", err)
	}
	if !called {
		t.Fatal("balances hook was not used")
	}
	// 1.5 WETH @ 2000 + conversion 100 = 3100
	assertWad(t, "Equity via hook", rep.Equity, WadPrice(3100))
	// the hook must not mutate the engine
	if got := engine.Balance(accCapital, weth); got.Cmp(oneToken()) != 0 {
		t.Fatalf("engine balance changed by the hook: %s", got)
	}

	// A failing hook surfaces as an error.
	v.cfg.Balances = func(context.Context, time.Time) (ledger.TrialBalance, error) {
		return nil, errors.New("store unavailable")
	}
	if _, err := v.Report(context.Background(), seedTs); err == nil {
		t.Fatal("Report() with a failing hook = nil, want error")
	}
}
