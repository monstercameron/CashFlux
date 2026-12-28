// SPDX-License-Identifier: MIT

package apphost

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	atoms "github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A bill that only its name and amount connect to a debt waits with it too: archiving writes the link down.
func TestArchivingADebtHoldsABillThatNobodyLinked(t *testing.T) {
	var now time.Time
	h := debtHouse(t, &now, store.Dataset{Recurring: []domain.Recurring{{ID: "bill", Label: "Car payment", Amount: money.New(-500_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", Autopost: true}}})
	receipt, err := h.Accounts.SetArchived(t.Context(), "loan", true)
	if err != nil {
		t.Fatal(err)
	}
	if posted, err := h.Recurring.PostDue(t.Context()); err != nil || posted.Count != 0 {
		t.Errorf("the bill of an archived debt booked %d payments (%v)", posted.Count, err)
	}
	if _, err := h.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	if link := record(t, h, kernel.Recurring, "bill").PaysAccountID; link != "" {
		t.Errorf("Undo left the link %q", link)
	}
}

// No page lists a bill that waits for its archived debt as due.
func TestBillOfAnArchivedDebtIsDueNowhere(t *testing.T) {
	var now time.Time
	h := debtHouse(t, &now, store.Dataset{Recurring: []domain.Recurring{{ID: "bill", Label: "Car payment", Amount: money.New(-500_00, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", PaysAccountID: "loan"}}})
	if _, err := h.Accounts.SetArchived(t.Context(), "loan", true); err != nil {
		t.Fatal(err)
	}
	page, err := h.Recurring.Page(t.Context(), recurring.View{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Overdue)+len(page.Needs)+page.ToPost > 0 || page.Out.Month.Amount.Amount != 0 {
		t.Errorf("Bills: overdue %v, needs %v, to post %d, a month %v", page.Overdue, page.Needs, page.ToPost, page.Out.Month.Amount)
	}
	for _, day := range page.Agenda.ByDay {
		if len(day.Dues) > 0 {
			t.Errorf("the calendar lists %v", day.Dues)
		}
	}
}

// The figures for tiles and formulas, and the year of the budgets, leave out what an archived debt asked for.
func TestFiguresAndYearLeaveOutAnArchivedDebt(t *testing.T) {
	var now time.Time
	h := debtHouse(t, &now, store.Dataset{
		Categories: []domain.Category{{ID: "car", Name: "Car", Kind: domain.KindExpense, CategoryClass: domain.ClassFixed}},
		Budgets: []domain.Budget{{ID: "b", Name: "Car", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "car",
			Period: domain.PeriodMonthly, Limit: money.New(700_00, "USD")}},
		Recurring: []domain.Recurring{{ID: "bill", Label: "Car payment", Amount: money.New(-500_00, "USD"), Cadence: domain.CadenceMonthly,
			NextDue: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", PaysAccountID: "loan", CategoryID: "car"}},
		Goals: []domain.Goal{{ID: "g", Name: "Pay down the car", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, CategoryID: "car",
			AccountID: "loan", TargetAmount: money.New(900_00, "USD"), MonthlyContribution: money.New(100_00, "USD")}},
		// An essential month is only known with a whole month on record.
		Transactions: []domain.Transaction{{ID: "first", AccountID: "chk", Date: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Desc: "Gift", Amount: money.New(10_00, "USD")}},
	})
	read := func() (monthly, essential, june string) {
		t.Helper()
		f, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (*atoms.Household, error) {
			return kernelread.Figures(r, atoms.MonthOf(now), "")
		})
		if err != nil {
			t.Fatal(err)
		}
		value := func(name string) string {
			v, err := f.Value(name)
			if err != nil {
				t.Fatal(err)
			}
			return v.String()
		}
		year, err := h.Budgets.Year(t.Context(), 2026, "")
		if err != nil {
			t.Fatal(err)
		}
		return value("recurring_monthly_out"), value("essential_monthly"), year.Budgets[0].Months[5].Expected.String()
	}
	if monthly, essential, june := read(); monthly != "500" || essential != "500" || june == "0 USD" {
		t.Fatalf("before: %v a month, %v essential, %v in June", monthly, essential, june)
	}
	if _, err := h.Accounts.SetArchived(t.Context(), "loan", true); err != nil {
		t.Fatal(err)
	}
	if monthly, essential, june := read(); monthly != "0" || essential != "0" || june != "0 USD" {
		t.Errorf("archived: %v a month, %v essential, %v in June", monthly, essential, june)
	}
}
