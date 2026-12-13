package indexer

import (
	"context"
	"encoding/json"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/elishazesdev/irisscan/internal/provider/venue"

	"github.com/elishazesdev/irisscan/internal/calc"
	"github.com/elishazesdev/irisscan/internal/provider/multicall"

	"github.com/elishazesdev/irisscan/internal/config"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
)

func hfxFiles(t *testing.T) []string {
	t.Helper()
	names, err := filepath.Glob("testdata/getPosition_*.json")
	require.NoError(t, err)
	require.Len(t, names, 3, "expected exactly three getPosition fixtures")
	return names
}

func hfxLoad(t *testing.T, name string) hfxFixture {
	t.Helper()
	raw, err := os.ReadFile(name)
	require.NoError(t, err)
	var fx hfxFixture
	require.NoError(t, json.Unmarshal(raw, &fx))
	return fx
}

type hfxRunner struct {
	bySelector map[string]string
}

func newHFxRunner(t *testing.T, fx hfxFixture) *hfxRunner {
	t.Helper()
	r := &hfxRunner{bySelector: map[string]string{}}
	for _, c := range fx.Calls {
		data := strings.TrimPrefix(c.Data, "0x")
		require.GreaterOrEqual(t, len(data), 8, "call %s has no selector", c.Label)
		r.bySelector[strings.ToLower(data[:8])] = c.Result
	}
	require.Len(t, r.bySelector, len(fx.Calls), "selectors must be distinct")
	return r
}

func (r *hfxRunner) Aggregate3(_ context.Context, calls []multicall.Call, _ *big.Int) ([]multicall.Result, error) {
	out := make([]multicall.Result, len(calls))
	for i, c := range calls {
		if len(c.CallData) < 4 {
			out[i] = multicall.Result{Success: false}
			continue
		}
		res, ok := r.bySelector[strings.ToLower(hex4(c.CallData))]
		if !ok {
			out[i] = multicall.Result{Success: false}
			continue
		}
		out[i] = multicall.Result{Success: true, Data: common.FromHex(res)}
	}
	return out, nil
}

func hex4(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 8)
	for i, c := range b[:4] {
		out[i*2] = digits[c>>4]
		out[i*2+1] = digits[c&0x0f]
	}
	return string(out)
}

func hfxRegistry(t *testing.T) *venue.Registry {
	t.Helper()
	reg, err := venue.NewRegistry([]config.VenueConfig{
		{ID: 0, Name: "aave_v3", Version: "v3",
			Adapter: "0xe6bb75633eeb251c44569fc8cad3916f5F2cEC2A",
			Market:  "0x87870Bca3F3fD6335C3F4ce8392D69350B4fA4E2"},
		{ID: 1, Name: "morpho_blue", Version: "v1",
			Adapter: "0xD64667D3162c49149cF455780d1e002664232F67",
			Market:  "0xBBBBBbbBBb9cC5e90e3b3Af64bdAF62C37EEFFCb"},
		{ID: 2, Name: "sparklend", Version: "v1",
			Adapter: "0xc3B4fA92abE5522B2cf28Ce2a0a3B388626f9cfD",
			Market:  "0xC13e21B648A5Ee794902342038FF3aDAB66BE987"},
	})
	require.NoError(t, err)
	return reg
}

func hfxWorker(t *testing.T, store HealthStore, runner CallRunner, fx hfxFixture, buf *strings.Builder) *Worker {
	t.Helper()
	w, err := NewWorker(WorkerConfig{
		ChainID: 1,
		Iris:    common.HexToAddress("0x77310475712D7a127D694B3e9D186d9f4a423bd9"),
		Blm:     common.HexToAddress("0xB0ffB27D9D7f160d588c669329F807e58aDd4eeF"),
		Venues:  hfxRegistry(t),
	}, store, runner,
		mockHeaders{hdr: &types.Header{
			Number: new(big.Int).SetUint64(fx.Block), Time: fx.BlockTimestamp,
		}},
		&mockHealthSource{m: map[string]bool{}},
		slog.New(slog.NewTextHandler(bufWriter{buf}, nil)))
	require.NoError(t, err, "NewWorker")
	return w
}

func hfxPodRow(fx hfxFixture) models.PodUpsert {
	vd := fx.VenueData
	return models.PodUpsert{
		ChainID: 1, Pod: fx.Pod,
		CollateralToken: fx.CollateralToken, DebtToken: fx.DebtToken,
		VenueID: workerVenueID(fx.VenueID), VenueData: &vd,
		Status: "active",
	}
}

func hfxFixtureResult(t *testing.T, fx hfxFixture, label string) multicall.Result {
	t.Helper()
	for _, c := range fx.Calls {
		if c.Label == label {
			return multicall.Result{Success: true, Data: common.FromHex(c.Result)}
		}
	}
	t.Fatalf("fixture has no call %q", label)
	return multicall.Result{}
}

func hfxDecode(t *testing.T, fx hfxFixture) healthPosition {
	t.Helper()
	pos, err := multicall.DecodeResult[healthPosition](
		hfxRegistry(t).IrisABI(), "getPosition", hfxFixtureResult(t, fx, "Iris.getPosition"))
	require.NoError(t, err, "decode fixture getPosition")
	return pos
}

func TestPodHealthMatchesGetPosition(t *testing.T) {
	for _, name := range hfxFiles(t) {
		fx := hfxLoad(t, name)
		t.Run(fx.Pod, func(t *testing.T) {
			r := require.New(t)

			var logBuf strings.Builder
			store := &mockHealthStore{pods: []models.PodUpsert{hfxPodRow(fx)}}
			w := hfxWorker(t, store, newHFxRunner(t, fx), fx, &logBuf)

			r.NoError(w.cycle(context.Background()), "cycle: %s", logBuf.String())
			r.Len(store.rows, 1, "pod_health rows: %s", logBuf.String())
			row := store.rows[0]

			// --- the six getPosition fields --------------------------------
			chain := hfxDecode(t, fx)
			r.Equal(fx.Reference.Collateral, row.Collateral, "collateral")
			r.Equal(fx.Reference.Debt, row.Debt, "debt")
			r.Equal(fx.Reference.Bond, row.Bond, "bond")
			r.Equal(fx.Reference.BondRequirement, row.BondRequirement, "bondRequirement")
			r.Equal(fx.Reference.CollateralIndex, row.CollateralIndex, "collateralIndex")
			r.Equal(fx.Reference.DebtIndex, row.DebtIndex, "debtIndex")

			// The fixture itself must decode to the same chain values: the
			// reference is not allowed to drift away from the raw bytes.
			r.Equal(fx.Reference.Collateral, chain.Collateral.String(), "fixture collateral")
			r.Equal(fx.Reference.Debt, chain.Debt.String(), "fixture debt")
			r.Equal(fx.Reference.Bond, chain.Bond.String(), "fixture bond")
			r.Equal(fx.Reference.BondRequirement, chain.BondRequirement.String(), "fixture bondRequirement")

			r.Equal(int64(fx.Block), row.BlockNumber, "snapshot is pinned to the fixture block")
			r.Equal(fx.Reference.LiquidatableAt, row.LiquidatableAt, "liquidatableAt")
			r.Equal(fx.Reference.Candidate, row.Candidate, "candidate")

			// --- venue derivations from the SAME inputs --------------------
			r.Len(store.venue, 1, "venue_state_latest rows")
			v := store.venue[0]

			price := hfxBigInt(t, fx, "adapter.price")
			lltv := hfxBigInt(t, fx, "adapter.lltv")
			venueColl, venueDebt := hfxPositionAssets(t, fx)
			risk := calc.VenueRisk{Collateral: venueColl, Debt: venueDebt, Price: price, Lltv: lltv}

			wantHF := calc.VenueHF(risk)
			wantLiq := calc.VenueLiquidationPrice(risk)
			r.Equal(hfxStr(wantHF), hfxPtrStr(v.VenueHF), "venue_hf recomputed from the fixture inputs")
			r.Equal(hfxStr(wantLiq), hfxPtrStr(v.VenueLiquidationPrice),
				"venue_liquidation_price recomputed from the fixture inputs")
			r.Equal(fx.Reference.VenueHF, hfxPtrStr(v.VenueHF), "venue_hf vs production row")
			r.Equal(fx.Reference.VenueLiquidationPrice, hfxPtrStr(v.VenueLiquidationPrice),
				"venue_liquidation_price vs production row")

			// NULL, never zero: a pod with no venue debt has no ratio at all.
			if fx.Reference.VenueHF == "" {
				r.Nil(v.VenueHF, "venue_hf must be NULL, not 0")
			}
			if fx.Reference.VenueLiquidationPrice == "" {
				r.Nil(v.VenueLiquidationPrice, "venue_liquidation_price must be NULL, not 0")
			}
		})
	}
}

func hfxBigInt(t *testing.T, fx hfxFixture, label string) *big.Int {
	t.Helper()
	reg := hfxRegistry(t)
	method := label[strings.Index(label, ".")+1:]
	var res multicall.Result
	if strings.HasPrefix(label, "Iris.") {
		res = hfxFixtureResult(t, fx, label)
		v, err := multicall.DecodeResult[*big.Int](reg.IrisABI(), method, res)
		require.NoErrorf(t, err, "decode %s", label)
		return v
	}
	ven, ok := reg.ByID(uint8(fx.VenueID))
	require.True(t, ok)
	res = hfxFixtureResult(t, fx, label)
	v, err := multicall.DecodeResult[*big.Int](ven.ABI, method, res)
	require.NoErrorf(t, err, "decode %s", label)
	return v
}

func hfxPositionAssets(t *testing.T, fx hfxFixture) (collateral, debt *big.Int) {
	t.Helper()
	ven, ok := hfxRegistry(t).ByID(uint8(fx.VenueID))
	require.True(t, ok)
	out, err := multicall.DecodeResults(ven.ABI, "positionAssets",
		hfxFixtureResult(t, fx, "adapter.positionAssets"))
	require.NoError(t, err)
	require.Len(t, out, 2)
	collateral, ok1 := out[0].(*big.Int)
	debt, ok2 := out[1].(*big.Int)
	require.True(t, ok1 && ok2, "positionAssets outputs are %T/%T", out[0], out[1])
	return collateral, debt
}

func hfxStr(v *big.Int) string {
	if v == nil {
		return ""
	}
	return v.String()
}

func hfxPtrStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func TestPodHealthPartialAnswerIsNull(t *testing.T) {
	r := require.New(t)
	var logBuf strings.Builder
	fx := hfxLoad(t, hfxFiles(t)[0])
	truncated := fx
	truncated.Calls = nil
	for _, c := range fx.Calls {
		if c.Label == "Iris.getPosition" {
			c.Result = c.Result[:len(c.Result)-64] // cut one word off the struct
		}
		truncated.Calls = append(truncated.Calls, c)
	}
	store := &mockHealthStore{pods: []models.PodUpsert{hfxPodRow(fx)}}
	w := hfxWorker(t, store, newHFxRunner(t, truncated), fx, &logBuf)

	r.NoError(w.cycle(context.Background()))
	r.Empty(store.rows, "a truncated getPosition must not produce a row of zeros")
	r.Contains(logBuf.String(), "decode getPosition", "the skip must be logged")
}

func TestVenueHFNullIsNotZero(t *testing.T) {
	r := require.New(t)
	risk := calc.VenueRisk{
		Collateral: big.NewInt(1), Debt: big.NewInt(0),
		Price: big.NewInt(1), Lltv: big.NewInt(1),
	}
	r.Nil(calc.VenueHF(risk), "venue_hf with zero debt must be nil (NULL), not 0")
	r.Nil(calc.VenueLiquidationPrice(risk),
		"venue_liquidation_price with zero debt must be nil (NULL), not 0")
}

type hfxCall struct {
	Label  string `json:"label"`
	Target string `json:"target"`
	Data   string `json:"data"`
	Result string `json:"result"`
}

type hfxFixture struct {
	Pod             string       `json:"pod"`
	Block           uint64       `json:"block"`
	BlockTimestamp  uint64       `json:"blockTimestamp"`
	VenueID         int16        `json:"venueId"`
	Adapter         string       `json:"adapter"`
	CollateralToken string       `json:"collateralToken"`
	DebtToken       string       `json:"debtToken"`
	VenueData       string       `json:"venueData"`
	Calls           []hfxCall    `json:"calls"`
	Reference       hfxReference `json:"reference"`
}

type hfxReference struct {
	Collateral            string `json:"collateral"`
	Debt                  string `json:"debt"`
	Bond                  string `json:"bond"`
	BondRequirement       string `json:"bondRequirement"`
	CollateralIndex       string `json:"collateralIndex"`
	DebtIndex             string `json:"debtIndex"`
	VenueHF               string `json:"venueHF"`
	VenueLiquidationPrice string `json:"venueLiquidationPrice"`
	Candidate             bool   `json:"candidate"`
	LiquidatableAt        int64  `json:"liquidatableAt"`
}

func hfxReferenceFor(pod string) hfxReference {
	switch pod {
	case "0x6e1367212479d7ca9f20ddb78e75494187312a05":
		return hfxReference{
			Collateral: "10387800250000000000", Debt: "9611550000", Bond: "72196196",
			BondRequirement:       "72196196",
			CollateralIndex:       "1000000000000000000000000000",
			DebtIndex:             "1178597408742345546933377882",
			VenueHF:               "1716439780552484863",
			VenueLiquidationPrice: "1076790023615031865134392949",
			Candidate:             false, LiquidatableAt: 1803987912,
		}
	case "0xffb7144d3536e49ca6fb76c3d1e3b48989dd637e":
		return hfxReference{
			Collateral: "4662830000000000", Debt: "3460000", Bond: "288",
			BondRequirement:       "288",
			CollateralIndex:       "1001469666331904821500160053",
			DebtIndex:             "1263054068699225780609668348",
			VenueHF:               "2042283612490550543",
			VenueLiquidationPrice: "905752146633071644551972159",
			Candidate:             false, LiquidatableAt: 1796886756,
		}
	case "0xa384e23198d7070659aafb0f07233f8f594a2ac6":
		return hfxReference{
			Collateral: "507901673231880", Debt: "0", Bond: "1404",
			BondRequirement: "0",
			CollateralIndex: "1001469666331904821500160053",
			DebtIndex:       "1263054068699225780609668348",
			VenueHF:         "", VenueLiquidationPrice: "",
			Candidate: true, LiquidatableAt: 1794658656,
		}
	}
	return hfxReference{}
}
