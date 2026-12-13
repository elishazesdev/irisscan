package iris

import (
	"context"
	"fmt"
	"time"

	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

// Reorg rolls back every log with BlockNumber >= fromBlock to the state before
// those blocks and reverses the ledger entries they produced, in one atomic
// batch:
//
//  1. build reversals for all indexed entry ids (BuildReversal with the reorg
//     timestamp and event, so the audit trail shows why they were undone);
//  2. PostBatch them — if anything fails, neither the ledger nor the store has
//     changed;
//  3. only after the batch succeeded, restore the pods/claimables via the
//     per-event undo records.
//
// For a deep reorg past the kept undo window the alternative is
// ledger.Snapshot() + Restore() with a replay of the canonical chain.
func (p *Processor) Reorg(ctx context.Context, fromBlock uint64, reorgTs time.Time, reason string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if reason == "" {
		reason = "reorg"
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	ids := p.store.entryIDsFrom(fromBlock)
	if len(ids) == 0 {
		return 0, nil
	}
	// Undo the journal LIFO: entryIDsFrom returns ascending ids, but reversing
	// them in descending order lands the balances exactly on the intermediate
	// states the forward run passed through, so no account can transiently go
	// negative while the batch is staged. Ascending order fails on real data:
	// a fixed-leg credit is reversed before the repayment that consumed it and
	// 2400_Iris_Fixed_Leg_Payable dips below zero ("account balance cannot be
	// negative").
	for i, j := 0, len(ids)-1; i < j; i, j = i+1, j-1 {
		ids[i], ids[j] = ids[j], ids[i]
	}
	reorgTs = normalizeTS(reorgTs)
	ref := ledger.EventRef{
		Source:    fmt.Sprintf("%d:iris", p.chainID),
		Block:     fromBlock,
		EventType: "Reorg",
	}

	reversals := make([]ledger.Entry, 0, len(ids))
	for _, id := range ids {
		key := fmt.Sprintf("%d:iris:reorg:%d:%d", p.chainID, fromBlock, id)
		reversal, err := p.engine.BuildReversal(id, key, reason,
			ledger.WithTimestamp(reorgTs), ledger.WithEvent(ref))
		if err != nil {
			return 0, fmt.Errorf("iris: build reversal for entry %d: %w", id, err)
		}
		reversals = append(reversals, reversal)
	}

	revIDs, err := p.engine.PostBatch(ctx, reversals)
	if err != nil {
		return 0, fmt.Errorf("iris: post reorg reversals: %w", err)
	}
	// The ledger batch is durable: now restore the per-pod state. rollback
	// reports the pod of every undone entry, which is what lets the reversals be
	// indexed under the same pods — without that link the audit chain
	// "reversal -> original" never reaches pod_entries.
	origPods := p.store.rollback(fromBlock)
	for i := range revIDs {
		if i >= len(ids) {
			break // PostBatch returned fewer ids than entries; nothing to pair
		}
		pod, ok := origPods[ids[i]]
		if !ok || pod == "" {
			continue // pod-less Claim/Claimable entries belong to no pod
		}
		p.store.reversals[pod] = append(p.store.reversals[pod], revIDs[i])
	}
	return len(reversals), nil
}
