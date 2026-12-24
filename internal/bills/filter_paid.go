package bills

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// FilterPaid removes upcoming bills whose occurrence has already been settled —
// either explicitly marked paid (isPaid returns true) or satisfied by a posted
// transaction/transfer leg on that liability account within [due-3d, due+1d]
// matching the bill's amount magnitude (#205).
func FilterPaid(upcoming []Bill, isPaid func(Bill) bool, txns []domain.Transaction) []Bill {
	out := make([]Bill, 0, len(upcoming))
	for _, b := range upcoming {
		if isPaid != nil && isPaid(b) {
			continue
		}
		if hasPostedLiabilityPayment(b, txns) {
			continue
		}
		out = append(out, b)
	}
	return out
}

func hasPostedLiabilityPayment(b Bill, txns []domain.Transaction) bool {
	if b.AccountID == "" || b.Amount.Amount <= 0 || b.DueDate.IsZero() {
		return false
	}
	if _, isRec := RecurringIDFromAccount(b.AccountID); isRec {
		return false
	}
	dueDay := time.Date(b.DueDate.Year(), b.DueDate.Month(), b.DueDate.Day(), 0, 0, 0, 0, time.UTC)
	winStart := dueDay.AddDate(0, 0, -3)
	winEnd := dueDay.AddDate(0, 0, 1)
	for _, t := range txns {
		if t.AccountID != b.AccountID || !t.IsTransfer() { // a purchase for the same amount pays nothing
			continue
		}
		td := time.Date(t.Date.Year(), t.Date.Month(), t.Date.Day(), 0, 0, 0, 0, time.UTC)
		if td.Before(winStart) || td.After(winEnd) {
			continue
		}
		mag := t.Amount.Amount
		if mag < 0 {
			mag = -mag
		}
		if mag == b.Amount.Amount {
			return true
		}
	}
	return false
}
