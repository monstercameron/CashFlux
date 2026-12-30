// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// The checking account holds 86.00 after its two transactions, and 100.00 is owed on the card.

func payCard() accounts.Transfer {
	return accounts.Transfer{ID: "pay", FromAccountID: "checking", ToAccountID: "card", Amount: usd(20_00), Description: "Pay the card"}
}

func TestTransferDoesWhatThePreviewSays(t *testing.T) {
	f, api := household(t)
	ask := payCard()
	fee := usd(1_50)
	ask.Fee = &fee
	ask.Bill = &accounts.BillDue{ID: "card", Day: day(9)}
	preview, err := api.PreviewTransfer(t.Context(), ask)
	if err != nil {
		t.Fatal(err)
	}
	want := accounts.TransferPreview{Day: preview.Day, Fee: fee, Arrives: usd(20_00),
		From: accounts.TransferSide{AccountID: "checking", Account: "Checking", Before: usd(86_00), Change: usd(-21_50), After: usd(64_50)},
		To:   accounts.TransferSide{AccountID: "card", Account: "Card", Debt: true, Before: usd(-100_00), Change: usd(20_00), After: usd(-80_00), Owing: true},
	}
	if preview != want {
		t.Fatalf("preview = %+v\nwant      %+v", preview, want)
	}
	if y, m, d := preview.Day.Date(); y != kerneltest.Now.Year() || m != kerneltest.Now.Month() || d != kerneltest.Now.Day() {
		t.Fatalf("a transfer without a day is on %v", preview.Day)
	}

	ask.Shown = &preview
	done, err := api.Transfer(t.Context(), ask)
	if err != nil {
		t.Fatal(err)
	}
	for id, shown := range map[string]accounts.TransferSide{"checking": want.From, "card": want.To} {
		if got, err := api.Balance(t.Context(), id); err != nil || got.Now != shown.After {
			t.Errorf("%s holds %v, %v; the preview said %v", id, got.Now, err, shown.After)
		}
	}
	out, in := record(t, f, kernel.Transactions, done.OutID), record(t, f, kernel.Transactions, done.InID)
	if out.TransferGroupID == "" || out.TransferGroupID != in.TransferGroupID || out.Payee != "Card" || in.Payee != "Checking" ||
		out.Desc != "Pay the card" || out.Source != domain.TxnSourceManual {
		t.Errorf("booked %+v and %+v", out, in)
	}
	paid, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
		raw, _, err := kernel.Value(r, kernel.Values, bills.PaidKey)
		return raw, err
	})
	if err != nil || !strings.Contains(paid, "card|2026-03-09") {
		t.Errorf("paid bills = %q, %v", paid, err)
	}
	if again, err := api.Transfer(t.Context(), ask); err != nil || again.Changed() || again.OutID != done.OutID {
		t.Errorf("sending it twice: %+v, %v", again, err)
	}
}

func TestTransferIsRefusedWhenSomethingElseWouldHappen(t *testing.T) {
	f, api := household(t)
	ask := payCard()
	preview, err := api.PreviewTransfer(t.Context(), ask)
	if err != nil {
		t.Fatal(err)
	}
	ask.Shown = &preview
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "late", AccountID: "checking", Date: day(4), Amount: usd(-50_00), Desc: "Late"})
	before := f.Store.Dump()
	if _, err := api.Transfer(t.Context(), ask); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("with another balance than shown: %v", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused transfer wrote something")
	}
	ask.Shown = nil
	if _, err := api.Transfer(t.Context(), ask); err != nil {
		t.Fatal(err)
	}
	ask.Amount = usd(21_00)
	if _, err := api.Transfer(t.Context(), ask); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("the same id for another amount: %v", err)
	}
}

// Only a day that is still to come is a later one: until then both accounts hold what they hold today.
func TestATransferForALaterDaySaysSo(t *testing.T) {
	f, api := household(t)
	for days, want := range map[int]bool{-1: false, 0: false, 1: true} {
		ask := payCard()
		ask.Day = f.Kernel.Today().AddDate(0, 0, days)
		if got, err := api.PreviewTransfer(t.Context(), ask); err != nil || got.Later != want {
			t.Errorf("%d days from today: later is %v, %v", days, got.Later, err)
		}
	}
}

func TestTransferBetweenCurrencies(t *testing.T) {
	f, api := household(t)
	euro := asset("euro", "Euro", domain.TypeSavings)
	euro.Currency, euro.OpeningBalance = "EUR", money.New(0, "EUR")
	kerneltest.Seed(t, f, kernel.Accounts, euro)
	ask := accounts.Transfer{ID: "x", FromAccountID: "checking", ToAccountID: "euro", Amount: usd(10_00)}

	if _, err := api.PreviewTransfer(t.Context(), ask); err == nil {
		t.Fatal("moved money without a rate")
	} else if got := problemCodes(t, err); !reflect.DeepEqual(got, []string{"received=accounts.problem.noRate"}) {
		t.Fatalf("problems = %v", got)
	}
	received := money.New(9_10, "EUR")
	ask.Received = &received
	if got, err := api.PreviewTransfer(t.Context(), ask); err != nil || got.To.Change != received || got.Converted {
		t.Fatalf("with what arrived: %+v, %v", got, err)
	}
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})})
	}}); err != nil {
		t.Fatal(err)
	}
	ask.Received = nil
	if got, err := api.PreviewTransfer(t.Context(), ask); err != nil || got.To.Change != money.New(5_00, "EUR") || !got.Converted {
		t.Fatalf("at the saved rate: %+v, %v", got, err)
	}
}

// Of a cent in dollars nothing is left in a strong currency. The form then asks for what arrived, as it does without a
// rate, and does not fail.
func TestATransferThatTheRateMakesNothingOfAsksForWhatArrives(t *testing.T) {
	f, api := household(t)
	euro := asset("euro", "Euro", domain.TypeSavings)
	euro.Currency, euro.OpeningBalance = "EUR", money.New(0, "EUR")
	kerneltest.Seed(t, f, kernel.Accounts, euro)
	if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 4})})
	}}); err != nil {
		t.Fatal(err)
	}
	ask := accounts.Transfer{ID: "x", FromAccountID: "checking", ToAccountID: "euro", Amount: usd(1)}
	_, err := api.PreviewTransfer(t.Context(), ask)
	if got := problemCodes(t, err); !reflect.DeepEqual(got, []string{"received=accounts.problem.notPositive"}) {
		t.Errorf("problems = %v", got)
	}
	arrived := money.New(1, "EUR")
	ask.Received = &arrived
	if _, err := api.Transfer(t.Context(), ask); err != nil {
		t.Error(err)
	}
}

func TestAPlannedTransferCountsWhatHappensUntilThen(t *testing.T) {
	f, api := household(t)
	later := kerneltest.Now.AddDate(0, 0, 10)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "rent", AccountID: "checking", Date: later.AddDate(0, 0, -1), Amount: usd(-30_00), Desc: "Rent"},
		domain.Transaction{ID: "far", AccountID: "checking", Date: later.AddDate(0, 0, 1), Amount: usd(-5_00), Desc: "Far"})
	ask := payCard()
	if got, err := api.PreviewTransfer(t.Context(), ask); err != nil || got.From.Before != usd(86_00) {
		t.Errorf("today: %+v, %v", got.From, err)
	}
	ask.Day = later
	if got, err := api.PreviewTransfer(t.Context(), ask); err != nil || got.From.Before != usd(56_00) {
		t.Errorf("later: %+v, %v", got.From, err)
	}
	ask.Day = day(1)
	if got, err := api.PreviewTransfer(t.Context(), ask); err != nil || got.From.Before != usd(86_00) {
		t.Errorf("earlier: %+v, %v", got.From, err)
	}
}

func TestTransferRefusals(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts, asset("house", "House", domain.TypeProperty))
	euros, negative, most := money.New(1, "EUR"), usd(-1), usd(math.MaxInt64)
	for name, tt := range map[string]struct {
		change func(*accounts.Transfer)
		want   []string
	}{
		"without an id":         {func(a *accounts.Transfer) { a.ID = "" }, []string{"id=accounts.problem.missing"}},
		"to itself":             {func(a *accounts.Transfer) { a.ToAccountID = "checking" }, []string{"to=accounts.problem.sameAccount"}},
		"from an archived one":  {func(a *accounts.Transfer) { a.FromAccountID = "old" }, []string{"from=accounts.problem.archived"}},
		"into a house":          {func(a *accounts.Transfer) { a.ToAccountID = "house" }, []string{"to=accounts.problem.noCash"}},
		"nothing":               {func(a *accounts.Transfer) { a.Amount = usd(0) }, []string{"amount=accounts.problem.notPositive"}},
		"in another currency":   {func(a *accounts.Transfer) { a.Amount = euros }, []string{"amount=accounts.problem.unusable"}},
		"with a fee below zero": {func(a *accounts.Transfer) { a.Fee = &negative }, []string{"fee=accounts.problem.notPositive"}},
		"with too much":         {func(a *accounts.Transfer) { a.Amount, a.Fee = most, &most }, []string{"amount=accounts.problem.tooLarge"}},
	} {
		ask := payCard()
		tt.change(&ask)
		before := f.Store.Dump()
		_, err := api.Transfer(t.Context(), ask)
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if got := problemCodes(t, err); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %v, want %v", name, got, tt.want)
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("%s: something was written", name)
		}
	}
	for _, ask := range []accounts.Transfer{
		{ID: "a", FromAccountID: "nope", ToAccountID: "card", Amount: usd(1)},
		{ID: "a", FromAccountID: "checking", ToAccountID: "nope", Amount: usd(1)},
	} {
		if _, err := api.Transfer(t.Context(), ask); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("an account that is gone: %v", err)
		}
	}
	kerneltest.Seed(t, f, kernel.Accounts)
	f.Unreadable("nothing is paid without knowing what is paid")
	f.Store.Write(t, "appkv", bills.PaidKey, "not a list")
	ask := payCard()
	ask.Bill = &accounts.BillDue{ID: "card", Day: day(9)}
	before := f.Store.Dump()
	if _, err := api.Transfer(t.Context(), ask); err == nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("an unreadable list of paid bills was replaced: %v", err)
	}
}

// The first payment of a bill that goes to a debt says which debt the bill pays, unless somebody said it already, or
// the account of the bill is not one that can pay this debt.
func TestAPaidBillRemembersWhichDebtItPays(t *testing.T) {
	bill := func(change func(*domain.Recurring)) domain.Recurring {
		item := domain.Recurring{ID: "rate", Label: "Rate", AccountID: "checking", Amount: usd(-20_00), Cadence: domain.CadenceMonthly, NextDue: day(9)}
		change(&item)
		return item
	}
	for name, test := range map[string]struct {
		item domain.Recurring
		want string
	}{
		"nobody said":            {bill(func(*domain.Recurring) {}), "card"},
		"somebody said it":       {bill(func(r *domain.Recurring) { r.PaysAccountID = "card" }), "card"},
		"it pays no debt":        {bill(func(r *domain.Recurring) { r.PaysNoDebt = true }), ""},
		"it is paid by the card": {bill(func(r *domain.Recurring) { r.AccountID = "card" }), ""},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := household(t)
			kerneltest.Seed(t, f, kernel.Recurring, test.item)
			ask := payCard()
			ask.Bill = &accounts.BillDue{ID: "recurring:rate", Day: day(9)}
			if _, err := api.Transfer(t.Context(), ask); err != nil {
				t.Fatal(err)
			}
			if got := record(t, f, kernel.Recurring, "rate").PaysAccountID; got != test.want {
				t.Errorf("the bill pays %q, want %q", got, test.want)
			}
		})
	}
}

// Money moves between two accounts, so with one that is in use there is nothing to offer.
func TestATransferNeedsTwoAccounts(t *testing.T) {
	f, api := household(t)
	for _, away := range []string{"savings", "spare", "card"} {
		page, err := api.Page(t.Context(), accounts.View{})
		if err != nil || !page.CanTransfer {
			t.Errorf("before %s is archived: %v, %v", away, page.CanTransfer, err)
		}
		account := record(t, f, kernel.Accounts, away)
		account.Archived = true
		kerneltest.Seed(t, f, kernel.Accounts, account)
	}
	if page, err := api.Page(t.Context(), accounts.View{}); err != nil || page.CanTransfer {
		t.Errorf("one account is left and a transfer is offered: %v", err)
	}
}

func TestLoanTransferPreviewReportsBookedInterestAndTaxes(t *testing.T) {
	f, api := household(t, func(cfg *kernel.Config) { cfg.Reactions = accounts.Reactions() })
	escrow := usd(200_00)
	loan := debt("loan", "Mortgage", domain.TypeMortgage, domain.LiabilityNegativeOwed).WithRateAPR(6)
	loan.OpeningBalance = usd(-200_000_00)
	loan.MinPayment, loan.DueDayOfMonth, loan.PaymentIncludes = usd(1_400_00), 28, &escrow
	kerneltest.Seed(t, f, kernel.Accounts, loan)

	// Regular payment books $1,000 interest + $200 taxes and insurance.
	ask := accounts.Transfer{ID: "p1", FromAccountID: "checking", ToAccountID: "loan", Amount: usd(1_400_00), Day: day(18)}
	got, err := api.PreviewTransfer(t.Context(), ask)
	if err != nil {
		t.Fatal(err)
	}
	if got.To.Interest != usd(1_000_00) || got.To.Included != usd(200_00) {
		t.Fatalf("regular payment charges = interest %v, included %v; want $1,000, $200", got.To.Interest, got.To.Included)
	}
	if _, err := api.Transfer(t.Context(), ask); err != nil {
		t.Fatal(err)
	}

	// Extra payment in the same month books no additional interest or taxes.
	extra := accounts.Transfer{ID: "p2", FromAccountID: "checking", ToAccountID: "loan", Amount: usd(500_00), Day: day(18)}
	got2, err := api.PreviewTransfer(t.Context(), extra)
	if err != nil {
		t.Fatal(err)
	}
	if !got2.To.Interest.IsZero() || !got2.To.Included.IsZero() {
		t.Fatalf("extra payment charges = interest %v, included %v; want zero", got2.To.Interest, got2.To.Included)
	}
}

func TestMortgagePaidEarlyThenOnDueDatePreviewDoesNotDoubleBookTaxes(t *testing.T) {
	dec29 := time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC)
	jan15 := time.Date(2027, time.January, 15, 0, 0, 0, 0, time.UTC)
	f, api := household(t, func(cfg *kernel.Config) { cfg.Reactions = accounts.Reactions() })
	f.Clock.Set(dec29.Add(12 * time.Hour))
	escrow := usd(200_00)
	loan := debt("home", "Home Mortgage", domain.TypeMortgage, domain.LiabilityNegativeOwed).WithRateAPR(6)
	loan.OpeningBalance, loan.BalanceAsOf = usd(-200_000_00), dec29
	loan.MinPayment, loan.DueDayOfMonth, loan.PaymentIncludes = usd(1_400_00), 15, &escrow
	kerneltest.Seed(t, f, kernel.Accounts, loan)

	// 1. Preview paying $1,400 on Dec 29 for Jan 15: $1,000 interest + $200 taxes, balance -$199,800.
	p1 := accounts.Transfer{ID: "p1", FromAccountID: "checking", ToAccountID: "home", Amount: usd(1_400_00), Day: dec29}
	prev1, err := api.PreviewTransfer(t.Context(), p1)
	if err != nil {
		t.Fatal(err)
	}
	if prev1.To.Interest != usd(1_000_00) || prev1.To.Included != usd(200_00) || prev1.To.After != usd(-199_800_00) {
		t.Fatalf("Dec 29 preview = int %v inc %v after %v; want $1,000, $200, -$199,800", prev1.To.Interest, prev1.To.Included, prev1.To.After)
	}
	// Seed Dec 29's payment and its booked shares, then preview a second $1,400 payment on Jan 15.
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "p1-out", AccountID: "checking", TransferAccountID: "home", TransferGroupID: "p1", Date: dec29, Amount: usd(-1_400_00)},
		domain.Transaction{ID: "p1-in", AccountID: "home", TransferAccountID: "checking", TransferGroupID: "p1", Date: dec29, Amount: usd(1_400_00)},
		domain.Transaction{ID: "loan-interest-home-2027-01", AccountID: "home", Date: dec29, Amount: usd(-1_000_00)},
		domain.Transaction{ID: "loan-included-home-2026-12", AccountID: "home", Date: dec29, Amount: usd(-200_00)},
	)
	p2 := accounts.Transfer{ID: "p2", FromAccountID: "checking", ToAccountID: "home", Amount: usd(1_400_00), Day: jan15}
	prev2, err := api.PreviewTransfer(t.Context(), p2)
	if err != nil {
		t.Fatal(err)
	}
	if !prev2.To.Interest.IsZero() || !prev2.To.Included.IsZero() || prev2.To.After != usd(-198_400_00) {
		t.Fatalf("Jan 15 preview = int %v inc %v after %v; want $0, $0, -$198,400", prev2.To.Interest, prev2.To.Included, prev2.To.After)
	}
}
