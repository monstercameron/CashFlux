// SPDX-License-Identifier: MIT

package accounts_test

import (
	"math"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// A new monthly payment is for the payment days from today on. One that was paid already on its day stays paid
// with the old payment, so that one still holds today.
func TestANewPaymentKeepsTheOneBefore(t *testing.T) {
	for name, c := range map[string]struct {
		dueDay int
		paid   bool
		until  time.Time
	}{
		"between two payment days":      {5, false, day(17)},
		"on the payment day":            {18, false, day(17)},
		"on the payment day, when paid": {18, true, day(18)},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t, func(config *kernel.Config) { config.Reactions = accounts.Reactions() })
			f.Clock.Set(day(18).Add(12 * time.Hour))
			loan := debt("loan", "A loan", domain.TypeLoan, domain.LiabilityNegativeOwed)
			loan.OpeningBalance, loan.MinPayment, loan.DueDayOfMonth = usd(-5_000_00), usd(500_00), c.dueDay
			cash := domain.Account{ID: "cash", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset,
				Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(2_000_00)}
			kerneltest.Seed(t, f, kernel.Accounts, loan, cash)
			if c.paid {
				kerneltest.Seed(t, f, kernel.Transactions,
					domain.Transaction{ID: "out", AccountID: "cash", TransferAccountID: "loan", Date: day(18), Desc: "Payment", Amount: usd(-500_00)},
					domain.Transaction{ID: "in", AccountID: "loan", TransferAccountID: "cash", Date: day(18), Desc: "Payment", Amount: usd(500_00)})
			}
			api := accounts.New(f.Kernel)
			form, err := api.Form(t.Context(), "loan")
			if err != nil {
				t.Fatal(err)
			}
			form.Edit.MinPayment = usd(600_00)
			if _, err := api.Edit(t.Context(), form.Edit); err != nil {
				t.Fatal(err)
			}
			saved, _ := domain.AccountByID(kerneltest.All(t, f, kernel.Accounts), "loan")
			past := saved.PastPayments
			if len(past) != 1 || past[0].Amount != usd(500_00) || !past[0].Until.Equal(c.until) {
				t.Errorf("the payments before are %+v, want one of $500.00 until %s", past, c.until)
			}
		})
	}
}

// Archiving a debt writes down which bills pay it that nobody linked, and leaves all others alone.
func TestArchivingADebtLinksItsBills(t *testing.T) {
	f := kerneltest.New(t)
	loan := debt("loan", "Harbor loan", domain.TypeLoan, domain.LiabilityNegativeOwed)
	loan.OpeningBalance, loan.MinPayment = usd(-5_000_00), usd(500_00)
	other := debt("other", "Garden loan", domain.TypeLoan, domain.LiabilityNegativeOwed)
	other.OpeningBalance, other.MinPayment = usd(-900_00), usd(90_00)
	kerneltest.Seed(t, f, kernel.Accounts, loan, other)
	bill := func(id, label string, minor int64) domain.Recurring {
		return domain.Recurring{ID: id, Label: label, Amount: usd(minor), Cadence: domain.CadenceMonthly, NextDue: day(20)}
	}
	said := bill("said", "Harbor payment", -500_00)
	said.PaysNoDebt = true
	linked := bill("linked", "Harbor extra", -20_00)
	linked.PaysAccountID = "other"
	kerneltest.Seed(t, f, kernel.Recurring, bill("known", "Harbor payment", -500_00), bill("garden", "Garden payment", -90_00),
		bill("rent", "Rent", -500_00), bill("pay", "Harbor wages", 500_00), said, linked)
	api := accounts.New(f.Kernel)
	receipt, err := api.SetArchived(t.Context(), "loan", true)
	if err != nil {
		t.Fatal(err)
	}
	links := func() map[string]string {
		out := map[string]string{}
		for _, item := range kerneltest.All(t, f, kernel.Recurring) {
			if item.PaysAccountID != "" {
				out[item.ID] = item.PaysAccountID
			}
		}
		return out
	}
	if got := links(); len(got) != 2 || got["known"] != "loan" || got["linked"] != "other" {
		t.Errorf("the links are %v", got)
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if got := links(); len(got) != 1 || got["linked"] != "other" {
		t.Errorf("after Undo the links are %v", got)
	}
}

// A transfer that no account can hold is refused where it is previewed, and not only when it is made.
func TestThePreviewOfATransferThatIsTooLargeSaysSo(t *testing.T) {
	f := kerneltest.New(t)
	full := domain.Account{ID: "full", Name: "Vault", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset,
		Type: domain.TypeSavings, Currency: "USD", OpeningBalance: usd(money.MaxKept)}
	cash := full
	cash.ID, cash.Name, cash.OpeningBalance = "cash", "Checking", usd(0)
	kerneltest.Seed(t, f, kernel.Accounts, full, cash)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "much", AccountID: "full", Date: day(1), Desc: "Much", Amount: usd(math.MaxInt64 - money.MaxKept - 1_00)})
	move := accounts.Transfer{ID: "move", FromAccountID: "cash", ToAccountID: "full", Amount: usd(2_00), Day: day(18)}
	_, err := accounts.New(f.Kernel).PreviewTransfer(t.Context(), move)
	if got := problemCodes(t, err); !slices.Equal(got, []string{"amount=" + accounts.ProblemTooLarge}) {
		t.Errorf("got %v", got)
	}
}
