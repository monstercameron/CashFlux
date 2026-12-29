// SPDX-License-Identifier: MIT

package accounts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// giro is an account whose owner typed an amount under "How much is in it now?".
func giro(t *testing.T, start accounts.Start) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	f, api := household(t, ruled)
	draft := wallet()
	start.Now = true
	draft.Opening, draft.Start = money.Money{}, &start
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	return f, api
}

func walletHolds(t *testing.T, api accounts.API, when string, want int64) {
	t.Helper()
	if got, err := api.Balance(t.Context(), "wallet"); err != nil || got.Now != usd(want) {
		t.Errorf("%s the account holds %v, want %v: %v", when, got.Now, usd(want), err)
	}
}

// earlier is what the file of the bank has for the days before the account was added.
func earlier(f *kerneltest.Fixture, source domain.TxnSource) domain.Transaction {
	return domain.Transaction{ID: "earlier", AccountID: "wallet", Date: f.Clock.Now().AddDate(0, 0, -20), Payee: "Shop", Amount: usd(-70_00), Source: source}
}

// Somebody adds an account, types what the bank shows and imports the file of the last months. The bank still shows the
// same, but the account held 70.00 less, or was overdrawn, and "Last confirmed today" stood beside it.
func TestWhatIsInANewAccountNowStaysWhenOlderPaymentsCome(t *testing.T) {
	for _, source := range []domain.TxnSource{domain.TxnSourceImported, domain.TxnSourceManual} {
		f, api := giro(t, accounts.Start{Amount: usd(50_00)})
		writes(t, f, kernel.Transactions, earlier(f, source), true)
		walletHolds(t, api, "after an older payment", 50_00)

		writes(t, f, kernel.Transactions, domain.Transaction{ID: "coffee", AccountID: "wallet", Date: f.Clock.Now(), Payee: "Cafe", Amount: usd(-4_00)}, true)
		walletHolds(t, api, "after a payment of today", 46_00)
	}
}

// The form does not tell an empty field from a zero, and a file from the first day on adds up by itself.
func TestANewAccountWithoutAnAmountHoldsWhatItsPaymentsAddUpTo(t *testing.T) {
	f, api := giro(t, accounts.Start{Amount: usd(0)})
	paid := earlier(f, domain.TxnSourceImported)
	paid.Amount = usd(70_00)
	writes(t, f, kernel.Transactions, paid, true)
	walletHolds(t, api, "after its first payment", 70_00)
}

// The starting balance is what somebody said when they added the account, until older payments come. So who corrects a
// slip of the pen there says another balance, and afterwards only where the account began.
func TestTheStartingBalanceCanBeCorrected(t *testing.T) {
	f, api := giro(t, accounts.Start{Amount: usd(500_00)})
	begin := func(amount int64) {
		t.Helper()
		change := edit(t, api, "wallet")
		change.Start = &accounts.Start{Amount: usd(amount)}
		if _, err := api.Edit(t.Context(), change); err != nil {
			t.Fatal(err)
		}
	}
	begin(50_00)
	walletHolds(t, api, "with another starting balance", 50_00)
	writes(t, f, kernel.Transactions, earlier(f, domain.TxnSourceImported), true)
	walletHolds(t, api, "after an older payment", 50_00)
	begin(120_00)
	walletHolds(t, api, "with the starting balance of that time", 50_00)
	for _, row := range kerneltest.All(t, f, kernel.Transactions) {
		if row.AccountID == "wallet" && row.IsBalanceCheckpoint() {
			t.Errorf("a correction of %v is left, and nothing is missing", row.Amount)
		}
	}
	f, api = giro(t, accounts.Start{Amount: usd(500_00)})
	begin(0)
	writes(t, f, kernel.Transactions, earlier(f, domain.TxnSourceImported), true)
	walletHolds(t, api, "without a starting balance", -70_00)
}
