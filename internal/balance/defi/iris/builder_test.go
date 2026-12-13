package iris

import (
	"context"
	"errors"
	"testing"

	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

// TestBuilderResidualAbsorbsImbalance pins the direction of the residual line.
// imbalance() is debit − credit: when the debits are ahead the residual has to
// be a CREDIT on the residual account. The direction was inverted once, which
// doubled the gap instead of closing it and made the ledger reject the batch
// ("disbalance ... debit X != credit Y" with Y = X − 2·gap).
func TestBuilderResidualAbsorbsImbalance(t *testing.T) {
	b := &builder{
		tx: Tx{ChainID: testChainID, BlockNumber: 9, BlockTimestamp: baseTime, TxHash: "0xtest"},
		ev: Event{LogIndex: 1},
	}
	b.add("step", "desc", AccDonation,
		ln(AccTreasury, ledger.Asset(tokenDebt), true, v(100)),
		ln(AccVenueDebt, ledger.Asset(tokenDebt), false, v(60)))

	if len(b.entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(b.entries))
	}
	entry := b.entries[0]
	if d := imbalance(entry.Lines); d.Sign() != 0 {
		t.Fatalf("residual did not absorb the imbalance: debit-credit = %s", d)
	}

	residual := findLine(entry, AccDonation)
	if residual == nil {
		t.Fatal("no residual line on the residual account")
	}
	if residual.IsDebit {
		t.Error("the debits were ahead: the residual must be a credit")
	}
	if residual.Amount.Cmp(v(40)) != 0 {
		t.Errorf("residual amount = %s, want 40", residual.Amount)
	}
}

// TestBuilderResidualDebitWhenCreditsAhead is the mirrored case.
func TestBuilderResidualDebitWhenCreditsAhead(t *testing.T) {
	b := &builder{
		tx: Tx{ChainID: testChainID, BlockNumber: 9, BlockTimestamp: baseTime, TxHash: "0xtest"},
		ev: Event{LogIndex: 2},
	}
	b.add("step", "desc", AccSettlement,
		ln(AccTreasury, ledger.Asset(tokenDebt), true, v(60)),
		ln(AccVenueDebt, ledger.Asset(tokenDebt), false, v(100)))

	if len(b.entries) != 1 {
		t.Fatalf("entries = %d, want 1", len(b.entries))
	}
	entry := b.entries[0]
	if d := imbalance(entry.Lines); d.Sign() != 0 {
		t.Fatalf("residual did not absorb the imbalance: debit-credit = %s", d)
	}
	residual := findLine(entry, AccSettlement)
	if residual == nil {
		t.Fatal("no residual line on the residual account")
	}
	if !residual.IsDebit {
		t.Error("the credits were ahead: the residual must be a debit")
	}
	if residual.Amount.Cmp(v(40)) != 0 {
		t.Errorf("residual amount = %s, want 40", residual.Amount)
	}
}

// findLine returns the first line booked on acc (nil when absent).
func findLine(e ledger.Entry, acc ledger.AccountCode) *ledger.Line {
	for i := range e.Lines {
		if e.Lines[i].Account == acc {
			return &e.Lines[i]
		}
	}
	return nil
}

// TestRebaseConsumesClaimable: the contract emits the Claimable of a bond
// write-off BEFORE the Rebase event (Iris.sol:879 calls _claimable, 889 emits
// Rebase), so by the time the handler runs the claim is already staged as
// pending — it must be consumed there, or the transaction ends with an
// unconsumed claimable and the whole batch is rejected. The reverse order must
// keep working too: it is what the booked list exists for.
func TestRebaseConsumesClaimable(t *testing.T) {
	build := func(claimFirst bool) Tx {
		claim := Event{
			Kind: KindClaimable,
			Payload: &ClaimablePayload{
				Token: tokenDebt, Account: borrower, Amount: v(20),
			},
		}
		rebase := Event{
			Kind: KindRebase, Pod: podAddr,
			Payload: &RebasePayload{
				NewCollateral: v(1000), NewDebt: v(500), NewFixedLeg: v(0), NewBond: v(40),
				VenueCollateral: v(1000), VenueDebt: v(500), BadDebt: v(0),
			},
		}
		var events []Event
		if claimFirst {
			claim.LogIndex, rebase.LogIndex = 0, 1
			events = []Event{claim, rebase}
		} else {
			claim.LogIndex, rebase.LogIndex = 1, 0
			events = []Event{rebase, claim}
		}
		return Tx{
			ChainID: testChainID, BlockNumber: 2, BlockTimestamp: baseTime + 100,
			TxHash: "0xrebase", Events: events,
		}
	}

	for _, tc := range []struct {
		name       string
		claimFirst bool
	}{
		{"claimable before rebase (contract order)", true},
		{"claimable after rebase", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			f.doTake(t, takeTx(1, baseTime)) // bond 60, bondRequirement 50

			f.process(t, build(tc.claimFirst))

			if got := f.store.Claimable(tokenDebt, borrower); got.Cmp(v(20)) != 0 {
				t.Errorf("claimable[%s] = %s, want the slashed 20", borrower, got)
			}
			_, pos, ok := f.store.Pod(podAddr)
			if !ok {
				t.Fatal("pod was lost by the rebase")
			}
			if pos.Bond.Cmp(v(40)) != 0 {
				t.Errorf("bond = %s, want 40 (20 slashed)", pos.Bond)
			}
			if pos.BondRequirement.Cmp(v(50)) != 0 {
				t.Errorf("bondRequirement = %s, want 50 (the write-off does not touch it)", pos.BondRequirement)
			}
		})
	}
}

// TestProcessTxCloseWithoutClaimableFails: _settleLegs emits a Claimable for
// every non-zero split it makes (Iris.sol:961-967), so a close transaction
// without them means those logs never reached the replay — the usual cause is
// position_events written before Claim/Claimable were stored. The processor
// must refuse the close instead of absorbing the solver/fee split into
// Donation, and it must book nothing while doing so.
func TestProcessTxCloseWithoutClaimableFails(t *testing.T) {
	f := newFixture(t)
	f.doTake(t, takeTx(1, baseTime))
	// Accrue first: the settlement only has a split to hand out once the legs
	// are non-zero (net = fixed − floating > 0), which is exactly when
	// _settleLegs emits its Claimable logs.
	f.process(t, accrueTx(2, baseTime+yearSec, 50, 25, 30))
	entriesBefore := f.engine.LastEntryID()

	tx := repayTx(3, baseTime+yearSec)
	tx.Events = tx.Events[len(tx.Events)-1:] // only the Repay, no Claimable logs

	err := f.proc.ProcessTx(context.Background(), tx)
	if !errors.Is(err, ErrMissingClaimable) {
		t.Fatalf("ProcessTx() = %v, want %v", err, ErrMissingClaimable)
	}
	if got := f.engine.LastEntryID(); got != entriesBefore {
		t.Fatalf("journal = %d entries, want %d — a refused close must book nothing",
			got, entriesBefore)
	}
	_, pos, ok := f.store.Pod(podAddr)
	if !ok {
		t.Fatal("pod was lost by the refused close")
	}
	if pos.Debt.Cmp(v(500)) != 0 {
		t.Fatalf("debt after the refused close = %s, want the take amount 500", pos.Debt)
	}
}
