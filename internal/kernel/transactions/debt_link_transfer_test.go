// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestLinkedTransferToACard checks that a card's incoming total is identical with and without an old
// DebtPaymentLink naming both legs of a transfer to the card.
func TestLinkedTransferToACard(t *testing.T) {
	var in [2]int64
	for i := range in {
		f, api := household(t)
		out := spent("t-out", "", "", day(9), 75_00)
		out.TransferAccountID = "card"
		back := out
		back.ID, back.AccountID, back.TransferAccountID, back.Amount = "t-in", "card", "checking", usd(75_00)
		kerneltest.Seed(t, f, kernel.Transactions, out, back)
		if i == 1 {
			kerneltest.Seed(t, f, kernel.DebtPayments, domain.DebtPaymentLink{
				ID: "l", TransactionIDs: []string{"t-out", "t-in"}, DebtAccountID: "card",
			})
		}
		in[i] = page(t, api, transactions.View{AccountIDs: []string{"card"}}).Answer.In.Amount.Amount
	}
	if in[0] != in[1] {
		t.Errorf("came in %d cents without the link and %d with it", in[0], in[1])
	}
}
