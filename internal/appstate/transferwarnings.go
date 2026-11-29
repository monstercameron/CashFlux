 // SPDX-License-Identifier: MIT

package appstate

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// generateTransferWarnings produces warnings for a transfer transaction.
// Previously it summed the absolute magnitudes of both legs regardless of currency,
// which caused duplicate mismatch warnings for cross‑currency transfers.
// The logic now only emits a warning for the leg whose transaction ID is
// lexicographically smaller (i.e. the “first” leg of the pair). When the two
// legs have different currencies the warning uses the recorded conversion amount
// (if present) instead of incorrectly adding the two magnitudes.
//
// The function assumes that the counterpart transaction (the other leg of the
// transfer) is present in the supplied slice of all transactions.
func generateTransferWarnings(txn domain.Transaction, all []domain.Transaction) []string {
	var warnings []string

	// Only consider transfers that have a counterpart.
	if txn.TransferAccountID == "" {
		return warnings
	}
	var counterpart *domain.Transaction
	for i := range all {
		if all[i].ID == txn.TransferID {
			counterpart = &all[i]
			break
		}
	}
	if counterpart == nil {
		// No counterpart found – nothing to compare against.
		return warnings
	}

	// Ensure we only warn once per pair. Use the transaction IDs to decide which
	// leg should emit the warning. The lexicographically smaller ID is treated
	// as the “primary” leg.
	if txn.ID > counterpart.ID {
		// The other leg will (or already did) emit the warning.
		return warnings
	}

	// If both legs are in the same currency, the original logic applies.
	if txn.Amount.Currency == counterpart.Amount.Currency {
		if txn.Amount.Amount != -counterpart.Amount.Amount {
			warnings = append(warnings, fmt.Sprintf(
				"These figures disagree: %s %s vs %s %s",
				txn.Amount.Format(), txn.Amount.Currency,
				counterpart.Amount.Format(), counterpart.Amount.Currency,
			))
		}
		return warnings
	}

	// Different currencies – use the conversion amount recorded on the transfer.
	// The domain.Transaction may carry a ConvertedAmount field that represents the
	// amount in the source account's currency after applying the exchange rate.
	// If it is present, compare it to the counterpart's amount; otherwise, fall back
	// to the original magnitude‑based warning (which is less precise but still
	// informs the user).
	if txn.ConvertedAmount != nil && txn.ConvertedAmount.Currency == txn.Amount.Currency {
		if txn.ConvertedAmount.Amount != -counterpart.Amount.Amount {
			warnings = append(warnings, fmt.Sprintf(
				"These figures disagree (converted): %s %s vs %s %s",
				txn.ConvertedAmount.Format(), txn.ConvertedAmount.Currency,
				counterpart.Amount.Format(), counterpart.Amount.Currency,
			))
		}
	} else {
		// Fallback: keep the original warning but avoid double‑counting by using
		// the absolute value of the source leg only.
		if txn.Amount.Amount != 0 {
			warnings = append(warnings, fmt.Sprintf(
				"These figures disagree: %s %s (source) vs %s %s (target)",
				txn.Amount.Format(), txn.Amount.Currency,
				counterpart.Amount.Format(), counterpart.Amount.Currency,
			))
		}
	}
	return warnings
}