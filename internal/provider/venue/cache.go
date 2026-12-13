package venue

import (
	"encoding/hex"
	"math/big"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

// BlmCache holds Blm.slope/intercept per debt token. Both are constant for a
// debt token, so a cycle reads each token once instead of once per pod.
// It is safe for concurrent use.
type BlmCache struct {
	mu sync.Mutex
	m  map[common.Address]BlmParams
}

// NewBlmCache returns an empty bond-threshold cache.
func NewBlmCache() *BlmCache {
	return &BlmCache{m: make(map[common.Address]BlmParams)}
}

// Get returns the cached threshold of a debt token.
func (c *BlmCache) Get(token common.Address) (BlmParams, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p, ok := c.m[token]
	return p, ok
}

// Put stores the threshold of a debt token.
func (c *BlmCache) Put(token common.Address, p BlmParams) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[token] = p
}

// VenueState is one adapter read at one block: the fresh indices the valuation
// needs plus the two informational values (price, LLTV). Price and LLTV are
// nil when the sub-call reverted — a failed informational call degrades that
// field, never the whole read.
type VenueState struct {
	VenueID         uint8
	Block           int64
	CollateralIndex *big.Int
	DebtIndex       *big.Int
	Price           *big.Int
	LLTV            *big.Int
}

// stateKey identifies one venue-state read. Block is part of the key, so a
// pinned block can never be served from an entry cached at another block —
// that is the block-based invalidation a wall-clock TTL alone cannot give.
type stateKey struct {
	VenueID uint8
	Adapter common.Address
	Market  string
	Block   int64
}

// marketIdentity is the market half of the key: everything the adapter call
// depends on besides the block — the collateral/debt pair and the pod's
// venueData blob (for Morpho that is the market id, for Aave/Spark it is
// usually empty). Two pods that hit the same adapter with the same arguments
// share one entry; anything else gets its own, so two markets of one venue
// can never be served from each other's state.
func marketIdentity(s PodState) string {
	return strings.ToLower(s.CollateralToken) + "|" +
		strings.ToLower(s.DebtToken) + "|" +
		hex.EncodeToString(s.VenueData)
}

// stateEntry is a cached read plus the two timestamps the freshness policy
// needs: when it succeeded and when a refresh was last attempted (an attempt
// that failed must still throttle the next one).
type stateEntry struct {
	state     VenueState
	fetchedAt time.Time
	attemptAt time.Time
}

// stateCache is the TTL cache of venue state, keyed by (venueID, adapter,
// market, block). It is safe for concurrent use.
type stateCache struct {
	mu sync.Mutex
	m  map[stateKey]stateEntry
}

// newStateCache returns an empty state cache.
func newStateCache() *stateCache {
	return &stateCache{m: make(map[stateKey]stateEntry)}
}

// get returns the entry cached for key.
func (c *stateCache) get(key stateKey) (stateEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	return e, ok
}

// put stores a successful read.
func (c *stateCache) put(key stateKey, state VenueState, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[key] = stateEntry{state: state, fetchedAt: now, attemptAt: now}
}

// markAttempt records that a refresh of an EXISTING entry was started at now,
// whether it succeeds or not, so a failing RPC cannot turn into a tight retry
// loop around a value that is still servable. A miss has no value to protect
// and is not throttled — there is nothing to serve until a fetch succeeds.
func (c *stateCache) markAttempt(key stateKey, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok {
		return
	}
	e.attemptAt = now
	c.m[key] = e
}

// retainHead drops every entry cached for a block other than head. Reads are
// always keyed by the pinned head (venueState, fetchState), so such an entry
// can never be served again — keeping it would grow the map by one key per
// head move, without bound. Entries of the retained head are untouched.
func (c *stateCache) retainHead(head int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.m {
		if k.Block != head {
			delete(c.m, k)
		}
	}
}

// len reports the number of cached entries (tests and diagnostics).
func (c *stateCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.m)
}
