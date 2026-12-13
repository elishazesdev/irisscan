package venue

import (
	"fmt"
	"math/big"
	"strings"
	"sync"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
)

// MorphoMarketWords is the word count of Morpho Blue's MarketParams, the blob
// Iris stores as position.data for venueId = 1:
//
//	(loanToken, collateralToken, oracle, irm, lltv)
//
// Note the order: the LOAN token (= the borrower's debt token) comes FIRST,
// the collateral token second — the opposite of Iris's Loan struct. Source:
// iris-core/src/adapters/MorphoBlueAdapter.sol:139-142 (abi.decode(data,
// (MarketParams))).
const MorphoMarketWords = 5

// MorphoVenueID is the venue id whose position.data carries MarketParams.
// It comes from the protocol registry (config venues: 0 = aave_v3,
// 1 = morpho_blue, 2 = sparklend), not from a guess about the data.
const MorphoVenueID = 1

// MarketInfo is what the indexer can prove about one venue market from
// position.data alone — no extra RPC beyond Iris.isDataEnabled.
type MarketInfo struct {
	// DataHash = keccak256(position.data). For Aave/Spark data is empty, so the
	// hash is keccak256("") and covers every pair of the pool — that is the
	// key Iris.enableData uses (Iris.sol enableData(bytes32)).
	DataHash string
	VenueID  uint8

	// Morpho only; nil for Aave/Spark (their data carries no market).
	LoanToken       *string
	CollateralToken *string
	Oracle          *string
	Irm             *string
	Lltv            *string
}

func DataHash(data []byte) string {
	return crypto.Keccak256Hash(data).Hex()
}

// DecodeMarket turns position.data into the market identity of the pod.
// It never fails: an undecodable blob degrades to "hash only, no fields",
// because the hash is still the correct enable-key.
//
// tokens are the loan's collateral/debt tokens — used only to fill the
// informational columns for venues whose data is empty.
func DecodeMarket(venueID uint8, data []byte, collateralToken, debtToken string) MarketInfo {
	hash := DataHash(data)
	m := MarketInfo{DataHash: hash, VenueID: venueID}

	if venueID != MorphoVenueID || len(data) != MorphoMarketWords*32 {
		// Aave/Spark: data = 0x, "any pair of the pool". The loan tokens are
		// recorded for readability; oracle/irm/lltv stay nil — the adapter
		// reads them from the pool, they are not market-scoped here.
		if venueID != MorphoVenueID {
			m.LoanToken = strPtr(normalizeAddr(debtToken))
			m.CollateralToken = strPtr(normalizeAddr(collateralToken))
		}
		return m
	}

	words := make([]*big.Int, MorphoMarketWords)
	for i := 0; i < MorphoMarketWords; i++ {
		w := new(big.Int).SetBytes(data[i*32 : (i+1)*32])
		words[i] = w
	}
	m.LoanToken = strPtr(normalizeAddr(common.BigToAddress(words[0]).Hex()))
	m.CollateralToken = strPtr(normalizeAddr(common.BigToAddress(words[1]).Hex()))
	m.Oracle = strPtr(normalizeAddr(common.BigToAddress(words[2]).Hex()))
	m.Irm = strPtr(normalizeAddr(common.BigToAddress(words[3]).Hex()))
	m.Lltv = strPtr(words[4].String())
	return m
}

// MarketLltv returns the market's LLTV as a big.Int, or nil when the market
// carries none (Aave/Spark).
func (m MarketInfo) MarketLltv() *big.Int {
	if m.Lltv == nil {
		return nil
	}
	v, ok := new(big.Int).SetString(*m.Lltv, 10)
	if !ok {
		return nil
	}
	return v
}

func strPtr(s string) *string {
	return &s
}

func normalizeAddr(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

// EnabledEntry records one Iris.isDataEnabled answer together with the block it
// was checked at — provenance for market_registry.enabled.
type EnabledEntry struct {
	Enabled   bool
	CheckedAt int64
}

// EnabledCache is the forever-cache of Iris.isDataEnabled(dataHash): the flag
// is append-only on chain, so one answer per market is enough for the life of
// the process. EnableData invalidates it (see Invalidate) — the only thing that
// can flip a false into a true.
//
// Safe for concurrent use.
type EnabledCache struct {
	mu sync.Mutex
	m  map[string]EnabledEntry
}

// NewEnabledCache returns an empty cache.
func NewEnabledCache() *EnabledCache {
	return &EnabledCache{m: make(map[string]EnabledEntry)}
}

// Get returns the cached answer and whether it exists.
func (c *EnabledCache) Get(dataHash string) (EnabledEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[strings.ToLower(dataHash)]
	return e, ok
}

// Put stores an answer.
func (c *EnabledCache) Put(dataHash string, e EnabledEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[strings.ToLower(dataHash)] = e
}

// Invalidate drops every cached answer — called when config_events carries an
// EnableData, the only transition that can turn "disabled" into "enabled".
func (c *EnabledCache) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m = make(map[string]EnabledEntry, len(c.m))
}

// Pending returns the cached hashes so the caller can pack only the misses
// into the next aggregate3 (rule: one call per MARKET, never per pod).
func (c *EnabledCache) Pending(hashes []string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	seen := make(map[string]struct{}, len(hashes))
	for _, h := range hashes {
		k := strings.ToLower(h)
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		if _, ok := c.m[k]; !ok {
			out = append(out, k)
		}
	}
	return out
}

// ErrMarketDecode is kept for callers that want to log a malformed blob.
var ErrMarketDecode = fmt.Errorf("venue: market data decode failed")
