package venue

import (
	"github.com/elishazesdev/irisscan/internal/provider/multicall"
)

// Batch accumulates the sub-calls of ONE aggregate3 and deduplicates identical
// (target, calldata) pairs: pods sitting on the same venue market produce the
// same adapter.indices/price/lltv calldata, and pods sharing a debt token
// produce the same Blm.slope/intercept — the chunk pays for each of them once.
//
// Deduplication is invisible to the caller: Add returns a LOGICAL index and
// Expand maps the physical results back onto the logical order, so call sites
// slice the outcome exactly as if nothing had been collapsed.
type Batch struct {
	calls   []multicall.Call
	slot    map[string]int // target|calldata -> physical slot
	logical []int          // logical index -> physical slot
}

func NewBatch() *Batch {
	return &Batch{slot: make(map[string]int)}
}

// Add appends c unless an identical sub-call is already in the batch, and
// returns the logical index of the call. The key is the target address plus
// the full calldata, which encodes the method and every argument.
func (b *Batch) Add(c multicall.Call) int {
	key := dedupKey(c)
	logical := len(b.logical)
	if slot, dup := b.slot[key]; dup {
		b.logical = append(b.logical, slot)
		return logical
	}
	slot := len(b.calls)
	b.calls = append(b.calls, c)
	b.slot[key] = slot
	b.logical = append(b.logical, slot)
	return logical
}

func (b *Batch) Calls() []multicall.Call {
	return b.calls
}

func (b *Batch) Len() int {
	return len(b.logical)
}

// Expand maps the physical results of Aggregate3 back onto the logical order,
// so results[i] belongs to the i-th call that was Added. A deduplicated
// sub-call appears in every logical position that asked for it.
func (b *Batch) Expand(results []multicall.Result) []multicall.Result {
	out := make([]multicall.Result, len(b.logical))
	for i, slot := range b.logical {
		if slot < len(results) {
			out[i] = results[slot]
		}
	}
	return out
}

func dedupKey(c multicall.Call) string {
	return string(c.Target.Bytes()) + string(c.CallData)
}
