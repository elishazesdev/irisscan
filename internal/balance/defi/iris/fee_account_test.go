package iris

// V6.1/V6.2 — where the fee recipient's share of a split is booked.

import (
	"testing"

	"github.com/elishazesdev/irisscan/internal/balance/ledger"
)

// TestFeeAccountFor pins the three outcomes of the block-aware resolver.
func TestFeeAccountFor(t *testing.T) {
	const recipient = "0x6811c4463c3b725fa1314e50855405a241028c49"

	if got := feeAccountFor(""); got != AccClaimablePool {
		t.Errorf(`feeAccountFor("") = %q, want %q — no recipient at the block keeps everything in the pool`,
			got, AccClaimablePool)
	}
	if got := feeAccountFor(recipient); got != AccFeeRecipientPayable {
		t.Errorf("feeAccountFor(%q) = %q, want %q — accrued but not claimed",
			recipient, got, AccFeeRecipientPayable)
	}

	if feeRecipientIsProtocolIncome {
		t.Error("feeRecipientIsProtocolIncome = true, but SetFeeRecipient (0x6811c446…28c49) " +
			"differs from SetOwner (0x75e7b524…a638c): the share is a LIABILITY, never income")
	}
	if AccFeeRecipientPayable != "2150_Iris_Fee_Recipient_Payable" {
		t.Errorf("AccFeeRecipientPayable = %q", AccFeeRecipientPayable)
	}
}

// TestChartCarriesTheFeePayable: the new account must be in the chart with the
// liability type, or the ledger would reject the posting.
func TestChartCarriesTheFeePayable(t *testing.T) {
	found := false
	for _, spec := range Chart() {
		if spec.Code != AccFeeRecipientPayable {
			continue
		}
		found = true
		if spec.Type != ledger.TypeLiability {
			t.Errorf("%s has type %q, want %q", spec.Code, spec.Type, ledger.TypeLiability)
		}
		if spec.AllowNegative {
			t.Errorf("%s must not allow a negative balance: it is money owed, not cash", spec.Code)
		}
	}
	if !found {
		t.Fatal("Chart() has no 2150_Iris_Fee_Recipient_Payable")
	}
}
