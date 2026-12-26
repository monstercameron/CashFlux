// SPDX-License-Identifier: MIT

package recurring

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// #555: scheduled bills in another currency are converted into the total when a rate exists and
// named in Missing when none does, regardless of which bill falls due first.
func TestAgendaTotalsMultiCurrencyAndNamesMissing(t *testing.T) {
	euroLoan := domain.Account{
		ID: "eur-loan", Name: "Euro loan", Currency: "EUR", Class: domain.ClassLiability, Type: domain.TypeLoan,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(-5000_00, "EUR"),
		MinPayment: money.New(300_00, "EUR"), DueDayOfMonth: 20,
	}
	rent := domain.Recurring{
		ID: "rent", Label: "Rent", Amount: usd(-1200_00), Cadence: domain.CadenceMonthly,
		NextDue: day(3, 25), AccountID: "chk",
	}
	f, api := setup(t, rent)
	f.Clock.Set(day(3, 10))
	kerneltest.Seed(t, f, kernel.Accounts, euroLoan)

	// With EUR -> USD = 1.25 (from setup), EUR 300.00 = $375.00; total = $1,575.00.
	agenda, err := agendaOf(t, api, day(3, 1), day(3, 31))
	if err != nil {
		t.Fatal(err)
	}
	if agenda.ToPay.Amount != usd(1575_00) || len(agenda.ToPay.Missing) != 0 {
		t.Fatalf("with rate: ToPay = %+v, want $1,575.00 with no missing", agenda.ToPay)
	}

	// Remove the EUR rate: the EUR loan is due BEFORE Rent, yet Rent ($1,200) must still be counted
	// and EUR must be named in Missing.
	mustDo(t, f, func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		household.FXRates = nil
		return kernel.PutSettings(tx, household)
	})
	agenda, err = agendaOf(t, api, day(3, 1), day(3, 31))
	if err != nil {
		t.Fatal(err)
	}
	if agenda.ToPay.Amount != usd(1200_00) || !slices.Equal(agenda.ToPay.Missing, []string{"EUR"}) {
		t.Fatalf("without rate: ToPay = %+v, want $1,200.00 missing [EUR]", agenda.ToPay)
	}
}

// #555: a $5 partial payment toward a $400 card minimum leaves $395 due for the rest of the month,
// whether paid by transfer or linked expense; only paying the full minimum settles the bill.
func TestAgendaPartialCardPaymentLeavesRemainderDue(t *testing.T) {
	transferToCard := func(id string, on time.Time, minor int64) []domain.Transaction {
		in := spend(id+"-in", "Card payment", on, usd(minor))
		out := spend(id+"-out", "Card payment", on, usd(-minor))
		in.AccountID, in.TransferAccountID, in.TransferGroupID = "card", "chk", id
		out.AccountID, out.TransferAccountID, out.TransferGroupID = "chk", "card", id
		return []domain.Transaction{in, out}
	}
	for name, partial := range map[string][]domain.Transaction{
		"transfer": transferToCard("part", day(3, 3), 5_00),
		"linked expense": func() []domain.Transaction {
			e := spend("part", "Card payment", day(3, 3), usd(-5_00))
			e.BillAccountID = "card"
			return []domain.Transaction{e}
		}(),
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t)
			f.Clock.Set(day(3, 10))
			card := domain.Account{
				ID: "card", Name: "Visa", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
				OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: usd(-1000_00),
				MinPayment: usd(400_00), DueDayOfMonth: 20,
			}
			kerneltest.Seed(t, f, kernel.Accounts, card)
			kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(1, 1), usd(5000_00)))
			kerneltest.Seed(t, f, kernel.Transactions, partial...)

			agenda, err := agendaOf(t, api, day(3, 1), day(3, 31))
			if err != nil {
				t.Fatal(err)
			}
			if len(agenda.Dues) != 1 || agenda.Dues[0].State != Open || agenda.Dues[0].Amount != usd(-395_00) || agenda.ToPay.Amount != usd(395_00) {
				t.Fatalf("after $5 payment: dues=%+v ToPay=%+v, want Open -$395.00 and ToPay $395.00", agenda.Dues, agenda.ToPay)
			}

			// Paying the remaining $395 settles the card bill.
			kerneltest.Seed(t, f, kernel.Transactions, transferToCard("rest", day(3, 12), 395_00)...)
			f.Clock.Set(day(3, 13))
			agenda, err = agendaOf(t, api, day(3, 1), day(3, 31))
			if err != nil {
				t.Fatal(err)
			}
			if len(agenda.Dues) != 1 || agenda.Dues[0].State != Settled || agenda.ToPay.Amount != usd(0) {
				t.Fatalf("after remaining $395: dues=%+v ToPay=%+v, want Settled and ToPay $0.00", agenda.Dues, agenda.ToPay)
			}
		})
	}
}

func TestAgendaStretchCountsByHand(t *testing.T) {
	manual := domain.Recurring{
		ID: "manual", Label: "Water", Amount: usd(-50_00), Cadence: domain.CadenceMonthly,
		NextDue: day(3, 15), AccountID: "chk",
	}
	auto := domain.Recurring{
		ID: "auto", Label: "Gym", Amount: usd(-30_00), Cadence: domain.CadenceMonthly,
		NextDue: day(3, 16), AccountID: "chk", Autopost: true,
	}
	biller := domain.Recurring{
		ID: "biller", Label: "Phone", Amount: usd(-40_00), Cadence: domain.CadenceMonthly,
		NextDue: day(3, 17), AccountID: "chk", Autopay: true,
	}
	income := domain.Recurring{
		ID: "pay", Label: "Paycheck", Amount: usd(2000_00), Cadence: domain.CadenceMonthly,
		NextDue: day(3, 20), AccountID: "chk",
	}
	f, api := setup(t, manual, auto, biller, income)
	f.Clock.Set(day(3, 10))
	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	var found *Stretch
	for i := range page.Ahead {
		if page.Ahead[i].Kind == StretchUntilIncome {
			found = &page.Ahead[i]
			break
		}
	}
	if found == nil {
		t.Fatalf("expected StretchUntilIncome in %+v", page.Ahead)
	}
	if found.Count != 3 || found.ByHand != 1 {
		t.Fatalf("StretchUntilIncome: Count=%d ByHand=%d, want Count=3 ByHand=1", found.Count, found.ByHand)
	}
}
