package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"

	"github.com/elishazesdev/irisscan/internal/calc"
	"github.com/elishazesdev/irisscan/internal/config"
	"github.com/elishazesdev/irisscan/internal/models"
	"github.com/elishazesdev/irisscan/internal/provider/eth"
	irisapi "github.com/elishazesdev/irisscan/internal/provider/graphql"
	"github.com/elishazesdev/irisscan/internal/provider/multicall"
	"github.com/elishazesdev/irisscan/internal/provider/venue"
	"github.com/elishazesdev/irisscan/internal/storage/postgres"

	"log/slog"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

var callNames = venue.AllCallLabels()

// chainPosition is the unpacked Position (IIris.sol:18-31): field order and
// types must match the ABI components (uint128 → *big.Int).
type chainPosition struct {
	Collateral      *big.Int `json:"collateral"`
	Debt            *big.Int `json:"debt"`
	Bond            *big.Int `json:"bond"`
	BondRequirement *big.Int `json:"bondRequirement"`
	CollateralIndex *big.Int `json:"collateralIndex"`
	DebtIndex       *big.Int `json:"debtIndex"`
	FixedLeg        *big.Int `json:"fixedLeg"`
	FloatingLeg     *big.Int `json:"floatingLeg"`
	Surplus         *big.Int `json:"surplus"`
	LastUpdate      uint32   `json:"lastUpdate"`
	VenueID         uint8    `json:"venueId"`
	Data            []byte   `json:"data"`
}

// chainLoan is the unpacked Loan (IIris.sol:4-16).
type chainLoan struct {
	Borrower        common.Address `json:"borrower"`
	Solver          common.Address `json:"solver"`
	CollateralToken common.Address `json:"collateralToken"`
	DebtToken       common.Address `json:"debtToken"`
	VenueBitmap     *big.Int       `json:"venueBitmap"` // uint128
	Maturity        uint32         `json:"maturity"`
	OverduePeriod   uint32         `json:"overduePeriod"`
	FixedRate       uint16         `json:"fixedRate"`
	OverdueRate     uint16         `json:"overdueRate"`
	BondLltv        uint16         `json:"bondLltv"`
	Fee             uint16         `json:"fee"`
}

// isNonArchiveErr reports that the node refused a historical eth_call (a
// non-archive node).
func isNonArchiveErr(err error) bool {
	if err == nil {
		return false
	}
	var ce *multicall.CallError
	if errors.As(err, &ce) {
		return false // a subcall revert is not an archive-access problem
	}
	m := strings.ToLower(err.Error())
	for _, s := range []string{"missing trie node", "not found", "header not found"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

// subgraphBlock returns the subgraph's indexed head block from _meta.status.
func subgraphBlock(ctx context.Context, gql *irisapi.Client) (int64, error) {
	var resp struct {
		Meta struct {
			Status map[string]struct {
				Block struct {
					Number models.JSONInt64 `json:"number"`
				} `json:"block"`
			} `json:"status"`
		} `json:"_meta"`
	}
	if err := gql.RawQuery(ctx, `query { _meta { status } }`, nil, &resp); err != nil {
		return 0, err
	}
	for _, st := range resp.Meta.Status {
		return int64(st.Block.Number), nil
	}
	return 0, fmt.Errorf("_meta.status is empty")
}

func fmtBig(x *big.Int) string {
	if x == nil {
		return "—"
	}
	return x.String()
}

func fmtFloat(x *float64) string {
	if x == nil {
		return "n/a"
	}
	if math.IsInf(*x, 1) {
		return "+Inf"
	}
	return fmt.Sprintf("%.4f", *x)
}

// numDelta returns chain minus DB for numeric fields; "=" when they match.
func numDelta(chainVal, dbVal string) string {
	a, ok1 := new(big.Int).SetString(chainVal, 10)
	b, ok2 := new(big.Int).SetString(dbVal, 10)
	if !ok1 || !ok2 {
		return "—"
	}
	d := new(big.Int).Sub(a, b)
	if d.Sign() == 0 {
		return "="
	}
	return d.String()
}

// runHealthCheck loads the pod baseline from the DB, fetches chain state with
// one multicall3 aggregate3, recomputes the accrual with calc and prints the
// chain vs DB vs GraphQL comparison.
func runHealthCheck(ctx context.Context, cfg *config.Config, lg *slog.Logger, podFlag string) error {
	ethClient, err := eth.New(ctx, cfg, lg)
	if err != nil {
		return fmt.Errorf("init eth client: %w", err)
	}
	defer ethClient.Close()

	dsn, err := postgresDSN(cfg.Postgres)
	if err != nil {
		return err
	}
	store, err := postgres.NewByDSN(ctx, dsn)
	if err != nil {
		return fmt.Errorf("init database conn: %w", err)
	}
	chainID := int32(cfg.Network.ChainId)

	// (a) baseline from our own DB.
	pod := models.NormalizeAddress(podFlag)
	if pod == "" {
		latest, err := store.LatestPodWithDebt(ctx, chainID)
		if err != nil {
			return fmt.Errorf("default pod from db: %w", err)
		}
		if latest == nil {
			return fmt.Errorf("no pod with debt in db: run backfill first or pass -pod")
		}
		pod = latest.Pod
	}
	rows, err := store.LoadPods(ctx, chainID, []string{pod})
	if err != nil {
		return fmt.Errorf("load pod %s: %w", pod, err)
	}
	row, ok := rows[pod]
	if !ok {
		return fmt.Errorf("pod %s not found in db (run backfill first or pass another -pod)", pod)
	}

	// Contract ABIs and the venue come from the shared registry — the same one
	// the health worker uses, so neither the ABI file names nor the venue-name
	// switch exist in this file anymore.
	reg, err := venue.NewRegistry(cfg.Venues)
	if err != nil {
		return err
	}
	irisABI := reg.IrisABI()
	ven, err := reg.VenueOf(row)
	if err != nil {
		return err
	}
	adapterABI := ven.ABI

	irisAddr := common.HexToAddress(cfg.Contracts.IrisCore)
	blmAddr := common.HexToAddress(cfg.Contracts.Blm)
	debtToken := common.HexToAddress(row.DebtToken)

	// (b) batch: the formula's dependency closure (see the comment at the top of
	// the file). The six pod-view calls and the two Blm calls are packed by the
	// registry; venue.Batch keeps the list deduplicated and Expand maps the
	// results back onto the call order below.
	batch := venue.NewBatch()
	podCalls, err := reg.PodViewCalls(irisAddr, ven, venue.PodStateFromRow(row, ven))
	if err != nil {
		return err
	}
	blmCalls, err := reg.BlmCalls(blmAddr, debtToken)
	if err != nil {
		return err
	}
	for _, c := range podCalls {
		batch.Add(c)
	}
	for _, c := range blmCalls {
		batch.Add(c)
	}

	mc, err := multicall.New(ethClient, common.HexToAddress(cfg.Contracts.Multicall3))
	if err != nil {
		return fmt.Errorf("init multicall3: %w", err)
	}

	// GraphQL is diagnostics only: a down GraphQL must not fail the calculation.
	gqlClient, gqlErr := irisapi.New(
		irisapi.WithEndpoint(cfg.GraphQL.Endpoint),
		irisapi.WithRequestsPerSecond(cfg.GraphQL.RequestsPerSecond),
		irisapi.WithBurst(cfg.GraphQL.Burst),
		irisapi.WithMaxRetries(cfg.GraphQL.MaxRetries),
		irisapi.WithHttpTimeout(cfg.GraphQL.Timeout),
		irisapi.WithLogger(lg),
	)
	if gqlErr != nil {
		lg.Warn("graphql init failed — сравнение с сабграфом пропущено", "error", gqlErr)
		gqlClient = nil
	}

	// Block for eth_call: the subgraph head (if available) → otherwise latest.
	var subHead int64
	blockNote := "latest"
	if gqlClient != nil {
		if b, err := subgraphBlock(ctx, gqlClient); err != nil {
			lg.Warn("graphql _meta недоступен — беру latest", "error", err)
		} else {
			subHead = b
		}
	}
	var hdr *types.Header
	if subHead > 0 {
		h, err := ethClient.HeaderByNumber(ctx, big.NewInt(subHead))
		if err != nil {
			lg.Warn("заголовок сабграф-блока недоступен — беру latest", "block", subHead, "error", err)
		} else {
			hdr = h
			blockNote = fmt.Sprintf("блок сабграфа %d", subHead)
		}
	}
	if hdr == nil {
		h, err := ethClient.HeaderByNumber(ctx, nil)
		if err != nil {
			return fmt.Errorf("latest header: %w", err)
		}
		hdr = h
		if subHead > 0 {
			blockNote = fmt.Sprintf("latest (заголовок блока сабграфа %d недоступен)", subHead)
		}
	}
	callBlock := hdr.Number
	now := uint64(hdr.Time)

	results, err := mc.Aggregate3(ctx, batch.Calls(), callBlock)
	if err != nil && isNonArchiveErr(err) {
		lg.Warn("historical eth_call недоступен, переключаюсь на latest",
			"block", callBlock, "error", err)
		blockNote = fmt.Sprintf("latest (historical eth_call на блоке %d недоступен; сабграф: %s)",
			callBlock, blockNote)
		h, herr := ethClient.HeaderByNumber(ctx, nil)
		if herr != nil {
			return fmt.Errorf("latest header after fallback: %w", herr)
		}
		hdr = h
		callBlock, now = hdr.Number, uint64(hdr.Time)
		results, err = mc.Aggregate3(ctx, batch.Calls(), callBlock)
	}
	if err != nil {
		var ce *multicall.CallError
		if errors.As(err, &ce) && ce.Index < len(callNames) {
			return fmt.Errorf("%s (call %d): %w", callNames[ce.Index], ce.Index, err)
		}
		return fmt.Errorf("multicall aggregate3: %w", err)
	}
	// Deduplication is invisible from here on: the results are indexed by the
	// logical call order documented at the top of the file.
	results = batch.Expand(results)

	// Decode the results (each with its own ABI; the view-function name appears in errors).
	pos, err := multicall.DecodeResult[chainPosition](irisABI, "getPosition", results[0])
	if err != nil {
		return fmt.Errorf("%s: %w", callNames[0], err)
	}
	loan, err := multicall.DecodeResult[chainLoan](irisABI, "getLoan", results[1])
	if err != nil {
		return fmt.Errorf("%s: %w", callNames[1], err)
	}
	accrueOut, err := multicall.DecodeResults(irisABI, "accrueLegsView", results[2])
	if err != nil {
		return fmt.Errorf("%s: %w", callNames[2], err)
	}
	indicesOut, err := multicall.DecodeResults(adapterABI, "indices", results[3])
	if err != nil {
		return fmt.Errorf("%s: %w", callNames[3], err)
	}
	if len(accrueOut) != 5 || len(indicesOut) != 2 {
		return fmt.Errorf("unexpected outputs: accrueLegsView=%d indices=%d", len(accrueOut), len(indicesOut))
	}
	priceOut, err := multicall.DecodeResult[*big.Int](adapterABI, "price", results[4])
	if err != nil {
		return fmt.Errorf("%s: %w", callNames[4], err)
	}
	lltvOut, err := multicall.DecodeResult[*big.Int](adapterABI, "lltv", results[5])
	if err != nil {
		return fmt.Errorf("%s: %w", callNames[5], err)
	}
	blmParams, err := reg.DecodeBlm(results[7], results[8])
	if err != nil {
		return fmt.Errorf("Blm: %w", err)
	}
	slopeOut, interceptOut := blmParams.Slope, blmParams.Intercept
	accrueIdx := [2]*big.Int{accrueOut[0].(*big.Int), accrueOut[1].(*big.Int)}
	accrueLegs := [3]*big.Int{accrueOut[2].(*big.Int), accrueOut[3].(*big.Int), accrueOut[4].(*big.Int)}
	freshIdx := [2]*big.Int{indicesOut[0].(*big.Int), indicesOut[1].(*big.Int)}

	// (c) calculation.
	view, err := calc.AccrueLegsView(
		calc.PositionState{
			Collateral: pos.Collateral, Debt: pos.Debt, Bond: pos.Bond,
			BondRequirement: pos.BondRequirement, CollateralIndex: pos.CollateralIndex,
			DebtIndex: pos.DebtIndex, FixedLeg: pos.FixedLeg, FloatingLeg: pos.FloatingLeg,
			Surplus: pos.Surplus, LastUpdate: uint64(pos.LastUpdate),
		},
		calc.LoanParams{
			Maturity: uint64(loan.Maturity), OverduePeriod: uint64(loan.OverduePeriod),
			FixedRate: uint64(loan.FixedRate), OverdueRate: uint64(loan.OverdueRate),
			BondLltv: uint64(loan.BondLltv),
		},
		calc.VenueIndices{CollateralIndex: freshIdx[0], DebtIndex: freshIdx[1]},
		now,
	)
	if err != nil {
		return fmt.Errorf("calc.AccrueLegsView: %w", err)
	}

	// (d) GraphQL: the comparison is diagnostics; a down GraphQL = WARN, not fatal.
	var gqlPos *models.Position
	var gqlHealth *models.PositionHealth
	if gqlClient != nil {
		if p, err := gqlClient.PositionById(ctx, pod); err != nil {
			lg.Warn("graphql position недоступен — колонка GraphQL будет пустой", "error", err)
		} else {
			gqlPos = p
		}
		if hs, err := gqlClient.AllPositionHealths(ctx, irisapi.MaxGraphQLLimit); err != nil {
			lg.Warn("graphql positionHealths недоступен — колонка GraphQL будет пустой", "error", err)
		} else {
			for i := range hs {
				if models.NormalizeAddress(hs[i].Pod) == pod {
					gqlHealth = &hs[i]
					break
				}
			}
		}
	}

	// (e) print the report.
	fmt.Printf("=== health-check pod %s ===\n", pod)
	fmt.Printf("chain: block %d (ts %d), %s | сабграф head: %s\n",
		callBlock, now, blockNote, subgraphBlockStr(subHead, gqlClient != nil && gqlErr == nil))
	fmt.Printf("DB baseline: status=%s last_update=%d opened_block=%d venue=%s(%d)\n",
		row.Status, row.LastUpdate, row.OpenedBlock, ven.Name, *row.VenueID)
	fmt.Printf("multicall3: 9 view-вызовов одним eth_call (call list — в комментарии пакета)\n")
	fmt.Printf("adapter: %s price=%s lltv=%s | Blm slope=%s intercept=%s\n",
		ven.Adapter, fmtBig(priceOut), fmtBig(lltvOut), fmtBig(slopeOut), fmtBig(interceptOut))

	fmt.Println("\n--- контракт (accrueLegsView) vs наш calc ---")
	fmt.Printf("contract: collIdx=%s debtIdx=%s fixed=%s floating=%s surplus=%s\n",
		fmtBig(accrueIdx[0]), fmtBig(accrueIdx[1]), fmtBig(accrueLegs[0]), fmtBig(accrueLegs[1]), fmtBig(accrueLegs[2]))
	fmt.Printf("calc:     collIdx=%s debtIdx=%s fixed=%s floating=%s surplus=%s\n",
		fmtBig(view.CollateralIndex), fmtBig(view.DebtIndex), fmtBig(view.FixedLeg),
		fmtBig(view.FloatingLeg), fmtBig(view.Surplus))
	mismatches := []string{}
	if view.CollateralIndex.Cmp(accrueIdx[0]) != 0 {
		mismatches = append(mismatches, "collateralIndex")
	}
	if view.DebtIndex.Cmp(accrueIdx[1]) != 0 {
		mismatches = append(mismatches, "debtIndex")
	}
	if view.FixedLeg.Cmp(accrueLegs[0]) != 0 {
		mismatches = append(mismatches, "fixedLeg")
	}
	if view.FloatingLeg.Cmp(accrueLegs[1]) != 0 {
		mismatches = append(mismatches, "floatingLeg")
	}
	if view.Surplus.Cmp(accrueLegs[2]) != 0 {
		mismatches = append(mismatches, "surplus")
	}
	if len(mismatches) == 0 {
		fmt.Println("verdict: MATCH — calc совпадает с контрактным view на том же блоке")
	} else {
		fmt.Printf("verdict: MISMATCH по полям %v (блоки/отставание — см. выше)\n", mismatches)
	}

	fmt.Println("\n--- поле | chain (наше) | БД (pods) | GraphQL | Δ(chain−БД) ---")
	type trow struct {
		field, chain, db, gql string
		delta                 string
	}
	dbLiquidatable := fmt.Sprint(int64(row.Maturity) + int64(row.OverduePeriod) + 1) // models.go:251
	dbVenue := "—"
	if row.VenueID != nil {
		dbVenue = fmt.Sprint(*row.VenueID)
	}
	gp := func(f func(*models.Position) string) string {
		if gqlPos == nil {
			return "—"
		}
		return f(gqlPos)
	}
	ghf, gli := "—", "—"
	if gqlHealth != nil {
		ghf = fmtFloat(gqlHealth.BondHealthFactor)
		gli = fmt.Sprint(int64(gqlHealth.LiquidatableAt))
	}
	table := []trow{
		{"collateral", fmtBig(pos.Collateral), row.Collateral, gp(func(p *models.Position) string { return p.Collateral }), numDelta(fmtBig(pos.Collateral), row.Collateral)},
		{"debt", fmtBig(pos.Debt), row.Debt, gp(func(p *models.Position) string { return p.Debt }), numDelta(fmtBig(pos.Debt), row.Debt)},
		{"bond", fmtBig(pos.Bond), row.Bond, gp(func(p *models.Position) string { return p.Bond }), numDelta(fmtBig(pos.Bond), row.Bond)},
		{"bondRequirement", fmtBig(pos.BondRequirement), row.BondRequirement, gp(func(p *models.Position) string { return p.BondRequirement }), numDelta(fmtBig(pos.BondRequirement), row.BondRequirement)},
		{"fixedLeg(accrued)", fmtBig(view.FixedLeg), row.FixedLeg, gp(func(p *models.Position) string { return p.FixedLeg }), numDelta(fmtBig(view.FixedLeg), row.FixedLeg)},
		{"floatingLeg(accrued)", fmtBig(view.FloatingLeg), row.FloatingLeg, gp(func(p *models.Position) string { return p.FloatingLeg }), numDelta(fmtBig(view.FloatingLeg), row.FloatingLeg)},
		{"surplus(accrued)", fmtBig(view.Surplus), row.Surplus, gp(func(p *models.Position) string { return p.Surplus }), numDelta(fmtBig(view.Surplus), row.Surplus)},
		{"collateralIndex", fmtBig(view.CollateralIndex), row.CollateralIndex, gp(func(p *models.Position) string { return p.CollateralIndex }), numDelta(fmtBig(view.CollateralIndex), row.CollateralIndex)},
		{"debtIndex", fmtBig(view.DebtIndex), row.DebtIndex, gp(func(p *models.Position) string { return p.DebtIndex }), numDelta(fmtBig(view.DebtIndex), row.DebtIndex)},
		{"venueId", fmt.Sprint(pos.VenueID), dbVenue, gp(func(p *models.Position) string { return fmt.Sprint(p.VenueId) }), numDelta(fmt.Sprint(pos.VenueID), dbVenue)},
		{"lastUpdate", fmt.Sprint(pos.LastUpdate), fmt.Sprint(row.LastUpdate), gp(func(p *models.Position) string { return p.LastUpdate }), numDelta(fmt.Sprint(pos.LastUpdate), fmt.Sprint(row.LastUpdate))},
		{"bondHealthFactor*", fmtFloat(view.BondHealthFactor), "—", ghf, "—"},
		{"liquidatableAt", fmt.Sprint(view.LiquidatableAt), dbLiquidatable, gli, numDelta(fmt.Sprint(view.LiquidatableAt), dbLiquidatable)},
	}
	for _, r := range table {
		fmt.Printf("%-20s | %-30s | %-30s | %-30s | %s\n", r.field, r.chain, r.db, r.gql, r.delta)
	}
	fmt.Println("* bondHealthFactor — НАША оценка (bondLltv/drawdown, аналог positionHealths); БД поле не хранит")
	fmt.Println("готово: exit 0 (read-only, без транзакций и Commit)")
	return nil
}

func subgraphBlockStr(b int64, gqlOK bool) string {
	if !gqlOK {
		return "недоступен"
	}
	if b == 0 {
		return "н/д"
	}
	return fmt.Sprint(b)
}
