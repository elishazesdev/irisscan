// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package iris integrates one Iris core deployment into the balance engine.
//
// The viewpoint is fixed: we track a single Vault's slice of
// pods (Config.Vault), not the whole protocol, and the ledger holds one
// aggregate account per monetary field of the on-chain Position/Claimable, so
// "sum of all pods in the positions store == ledger balances" holds by
// construction.
//
// The engine never converts between tokens: every posting is balanced per
// asset, which is why collateral (collateral token) and debt (debt token) of
// one operation are booked as separate balanced groups.
package iris

import "github.com/elishazesdev/irisscan/internal/balance/ledger"

// Aggregate accounts of the Iris slice: one account per monetary field of the
// on-chain Position, plus the module's treasury and the protocol results.
//
// Mirror pairs (1200/2100, 1210/2110, 1300/2400) always move together and
// contribute zero to the accounting equation: they record who owns what
// without touching capital.
const (
	// Assets.
	AccTreasury           ledger.AccountCode = "1100_Iris_Treasury"             // any token, AllowNegative: cash of the module
	AccCollateralAtVenue  ledger.AccountCode = "1200_Iris_Collateral_At_Venue"  // == Σ pos.collateral
	AccSurplusAtVenue     ledger.AccountCode = "1210_Iris_Surplus_At_Venue"     // == Σ pos.surplus
	AccFixedLegReceivable ledger.AccountCode = "1300_Iris_Fixed_Leg_Receivable" // mirror of 2400

	// Liabilities.
	AccDueToBorrowers ledger.AccountCode = "2100_Iris_Due_To_Borrowers" // mirror of 1200
	AccDueToSolvers   ledger.AccountCode = "2110_Iris_Due_To_Solvers"   // mirror of 1210
	AccClaimablePool  ledger.AccountCode = "2120_Iris_Claimable_Pool"   // == Σ claimable
	// AccFeeRecipientPayable is what the protocol OWES its fee recipient: the
	// fee half of every _settleLegs split, accrued but not claimed. It is a
	// LIABILITY, not income — the money is still in the pool (Claim = 0).
	//
	// V6.1: SetFeeRecipient (block 26354444) set 0x6811c446…28c49 while
	// SetOwner (block 26354479) is 0x75e7b524…a638c — DIFFERENT addresses, so
	// the recipient is not the protocol owner and its share is a payable.
	// Had they matched, the share would be equity income on 3100_Iris_Fees.
	AccFeeRecipientPayable ledger.AccountCode = "2150_Iris_Fee_Recipient_Payable"
	AccBondPool            ledger.AccountCode = "2200_Iris_Bond_Pool"         // == Σ pos.bond
	AccVenueDebt           ledger.AccountCode = "2300_Iris_Venue_Debt"        // == Σ pos.debt
	AccFloatingLeg         ledger.AccountCode = "2310_Iris_Floating_Leg"      // == Σ pos.floatingLeg
	AccFixedLegPayable     ledger.AccountCode = "2400_Iris_Fixed_Leg_Payable" // == Σ pos.fixedLeg

	// Equity (contra accounts, they are debited from zero).
	AccFees          ledger.AccountCode = "3100_Iris_Fees"
	AccBadDebt       ledger.AccountCode = "3110_Iris_Bad_Debt"
	AccDonation      ledger.AccountCode = "3120_Iris_Donation"
	AccVenueInterest ledger.AccountCode = "3130_Iris_Venue_Interest"
	AccSettlement    ledger.AccountCode = "3140_Iris_Settlement"
)

// Chart returns the aggregate chart of the indexed Iris slice.
//
// bondRequirement is deliberately NOT an aggregate: it is a withdrawal floor
// per pod, not a sum, and is checked by the per-pod invariant instead.
// Indices, lastUpdate, venueId and data are not monetary.
func Chart() ledger.Chart {
	return ledger.Chart{
		{Code: AccTreasury, Name: "Казначейство Iris-модуля", Type: ledger.TypeAsset, AllowNegative: true},
		{Code: AccCollateralAtVenue, Name: "Залог в venue через Pod'ы", Type: ledger.TypeAsset},
		{Code: AccSurplusAtVenue, Name: "Избыток залога (surplus) в venue", Type: ledger.TypeAsset},
		{Code: AccFixedLegReceivable, Name: "Начисленный fixed leg к получению", Type: ledger.TypeAsset, AllowNegative: true},

		{Code: AccDueToBorrowers, Name: "Обязательства перед заёмщиками (залог)", Type: ledger.TypeLiability},
		{Code: AccDueToSolvers, Name: "Обязательства перед solver'ами (surplus)", Type: ledger.TypeLiability},
		{Code: AccClaimablePool, Name: "Пул claimable", Type: ledger.TypeLiability},
		{Code: AccFeeRecipientPayable, Name: "Комиссия получателю (начислено, не востребовано)", Type: ledger.TypeLiability},
		{Code: AccBondPool, Name: "Пул бондов", Type: ledger.TypeLiability},
		{Code: AccVenueDebt, Name: "Долг venue (principal)", Type: ledger.TypeLiability},
		{Code: AccFloatingLeg, Name: "Начисленный floating leg", Type: ledger.TypeLiability},
		{Code: AccFixedLegPayable, Name: "Начисленный fixed leg к уплате", Type: ledger.TypeLiability},

		{Code: AccFees, Name: "Комиссии протокола", Type: ledger.TypeEquity, AllowNegative: true},
		{Code: AccBadDebt, Name: "Признанный недобор venue (bad debt)", Type: ledger.TypeEquity, AllowNegative: true},
		{Code: AccDonation, Name: "Пожертвования и невостребованные остатки", Type: ledger.TypeEquity, AllowNegative: true},
		{Code: AccVenueInterest, Name: "Расход по floating leg venue", Type: ledger.TypeEquity, AllowNegative: true},
		{Code: AccSettlement, Name: "Расчёты с venue (результат ребаса/эвакуации)", Type: ledger.TypeEquity, AllowNegative: true},
	}
}
