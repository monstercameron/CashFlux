// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
)

// carHousehold has a car loan of $16,200.00 at 7.4% that asks for least on dueDay, a bill for it on the
// 12th, a budget that the bill is in, and a goal to pay the loan off.
func carHousehold(t *testing.T, now *time.Time, least int64, dueDay int, bill int64) *Host {
	t.Helper()
	apr := 7.4
	h, _, _ := openLoanApp(t, func() time.Time { return *now }, []domain.Account{
		{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(20_000_00, "USD")},
		{ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeLoan,
			Currency: "USD", OpeningBalance: money.New(-16_200_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(least, "USD"), DueDayOfMonth: dueDay},
	}, nil, nil)
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.bill", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, err := range []error{
			kernel.Put(tx, kernel.Categories, domain.Category{ID: "transport", Name: "Transport", Kind: domain.KindExpense}),
			kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "bill", Label: "Car payment", Amount: money.New(-bill, "USD"), Cadence: domain.CadenceMonthly,
				NextDue: utcOn(2026, 3, 12), AccountID: "checking", CategoryID: "transport", CreatedAt: utcOn(2026, 3, 1)}),
			kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "transport", Name: "Transport", CategoryID: "transport", Period: domain.PeriodMonthly,
				Limit: money.New(1000_00, "USD"), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, EffectiveFrom: utcOn(2026, 1, 1)}),
			kernel.Put(tx, kernel.Goals, domain.Goal{ID: "goal", Name: "Pay off the car", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
				TargetAmount: money.New(16_200_00, "USD"), AccountID: "car", CreatedAt: utcOn(2026, 3, 1)}),
		} {
			if err != nil {
				return err
			}
		}
		return nil
	}}); err != nil {
		t.Fatal(err)
	}
	return h
}

// everyPage is what each page says about the bill and the loan.
func everyPage(t *testing.T, h *Host, now time.Time) map[string]string {
	t.Helper()
	ctx, out := t.Context(), map[string]string{}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	say := func(page string, values ...any) { out[page] = fmt.Sprint(values...) }
	month := func(day time.Time) string { return day.Format("2006-01") }

	bills, err := h.Recurring.Page(ctx, recurring.View{})
	must(err)
	lines := 0
	for _, item := range bills.Items {
		lines++
		say("Bills, line", item.Name, item.Amount, item.DebtID)
	}
	say("Bills, lines", lines)
	say("Bills, each month", bills.Out.Month)
	var due []string
	for _, d := range bills.Forecast.Events {
		due = append(due, fmt.Sprint(d.Day.Format(time.DateOnly), d.Amount, d.Name))
	}
	say("Bills, forecast", due, bills.Forecast.End)

	home, err := h.Dashboard.Page(ctx, dashboard.View{})
	must(err)
	say("Home, to spend", home.Spendable.Left.Amount)
	say("Home, bills", home.Spendable.BillsTotal, home.Spendable.BillCount+home.Spendable.LateCount)

	loan, err := h.Loans.Page(ctx, loans.View{AccountID: "car"})
	must(err)
	say("Loans", loan.Answer.Case, month(loan.Answer.Last), loan.Answer.Interest.Amount, loan.Loan.Payment, *loan.Loan.Owed)
	detail, err := h.Debt.Detail(ctx, "car", debt.View{})
	must(err)
	say("Debt", month(detail.Done), detail.Interest, detail.Next.Amount, month(detail.Own))

	goal, err := h.Goals.Page(ctx, goals.View{})
	must(err)
	for _, group := range goal.Groups {
		for _, row := range group.Rows {
			say("Goals", month(row.Finish), row.Bills)
			if row.Bills != nil {
				say("Goals", month(row.Finish), *row.Bills)
			}
		}
	}
	plan, err := h.Budgets.Page(ctx, budgets.View{From: utcOn(now.Year(), now.Month(), 1), To: utcOn(now.Year(), now.Month()+1, 0)})
	must(err)
	for _, line := range plan.Budgets {
		say("Budgets", line.Spent, line.PaidByTransfer, line.Free, line.State)
	}
	seen, err := h.Notifications.Page(ctx, notifications.Lens{})
	must(err)
	var alerts []string
	for _, entry := range seen.Entries {
		for _, alert := range entry.Alerts {
			if alert.Amount != nil {
				alerts = append(alerts, fmt.Sprint(alert.Kind, *alert.Amount, alert.Due.Format(time.DateOnly)))
			}
		}
	}
	say("Notifications", alerts)
	cash, err := h.Planning.Cash(ctx, 60)
	must(err)
	say("Planning", cash.Out.Amount, cash.End)
	return out
}

func samePages(t *testing.T, when string, got, want map[string]string) {
	t.Helper()
	for _, page := range slices.Sorted(maps.Keys(want)) {
		if got[page] != want[page] {
			t.Errorf("%s, %s:\n  linked   %s\n  expected %s", when, page, got[page], want[page])
		}
	}
}

// A bill of $620.00 for a loan is changed to $700.00 for good. From then on every page says the same as for
// a loan that asks for $700.00 on the day of the bill, which needs no link to be understood: one line, one
// amount, the loan paid off sooner, and the budget and the money to spend without the $620.00 on top.
func TestABillThatPaysMoreThanTheMinimumAgreesOnEveryPage(t *testing.T) {
	now := utcOn(2026, 3, 10).Add(12 * time.Hour)
	linked, plain := carHousehold(t, &now, 620_00, 15, 620_00), carHousehold(t, &now, 700_00, 12, 700_00)

	form, err := linked.Recurring.Form(t.Context(), "bill")
	if err != nil || form.PaysAccountID != "car" {
		t.Fatalf("the form says that it pays %q, %v", form.PaysAccountID, err)
	}
	form.Amount = money.New(-700_00, "USD")
	if _, err := linked.Recurring.Edit(t.Context(), form); err != nil {
		t.Fatal(err)
	}
	before := everyPage(t, linked, now)
	samePages(t, "before it is paid", before, everyPage(t, plain, now))
	for page, want := range map[string]string{"Bills, lines": "1", "Home, bills": fmt.Sprint(money.New(700_00, "USD"), 1), "Bills, line": fmt.Sprint("Car payment", money.New(-700_00, "USD"), "car")} {
		if before[page] != want {
			t.Errorf("%s: %s, want %s", page, before[page], want)
		}
	}

	now = utcOn(2026, 3, 12).Add(12 * time.Hour)
	for _, h := range []*Host{linked, plain} {
		if _, err := h.Recurring.Pay(t.Context(), recurring.Payment{ID: "bill", Due: utcOn(2026, 3, 12)}); err != nil {
			t.Fatal(err)
		}
		if got := actualStatedBalance(t, h, "car", now); got.Amount != -15_599_90 {
			t.Errorf("after $700.00 with $99.90 of interest the loan is at %v", got)
		}
	}
	samePages(t, "after it is paid", everyPage(t, linked, now), everyPage(t, plain, now))

	// On the 20th the loan's own day has passed too, and in April the bill comes again, once.
	for _, day := range []time.Time{utcOn(2026, 3, 20), utcOn(2026, 4, 10)} {
		now = day.Add(12 * time.Hour)
		samePages(t, "on "+day.Format(time.DateOnly), everyPage(t, linked, now), everyPage(t, plain, now))
	}
}

// Two loans ask for the same on the same day, and one bill could be for either. Nobody guesses. A transfer
// that pays the bill says which one it was, and from then on the bill belongs to that loan alone.
func TestATransferForABillSaysWhichLoanItPays(t *testing.T) {
	now := utcOn(2026, 3, 10).Add(12 * time.Hour)
	h := carHousehold(t, &now, 620_00, 12, 620_00)
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.twin", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		twin, err := kernel.Require(tx, kernel.Accounts, "car")
		if err != nil {
			return err
		}
		twin.ID, twin.Name = "car2", "Second car loan"
		return kernel.Put(tx, kernel.Accounts, twin)
	}}); err != nil {
		t.Fatal(err)
	}
	pays := func() string {
		t.Helper()
		got, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.Recurring, error) { return kernel.Require(r, kernel.Recurring, "bill") })
		if err != nil {
			t.Fatal(err)
		}
		return got.PaysAccountID
	}
	if form, err := h.Recurring.Form(t.Context(), "bill"); err != nil || form.PaysAccountID != "" {
		t.Errorf("the form guesses %q of two loans, %v", form.PaysAccountID, err)
	}
	receipt, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: "t", FromAccountID: "checking", ToAccountID: "car2", Amount: money.New(620_00, "USD"),
		Day: utcOn(2026, 3, 10), Bill: &accounts.BillDue{ID: "recurring:bill", Day: utcOn(2026, 3, 12)}})
	if err != nil {
		t.Fatal(err)
	}
	if got := pays(); got != "car2" {
		t.Errorf("after the transfer the bill pays %q", got)
	}
	if _, err := h.Kernel.Undo(t.Context(), receipt.Receipt); err != nil {
		t.Fatal(err)
	}
	if got := pays(); got != "" {
		t.Errorf("after Undo it pays %q", got)
	}
}
