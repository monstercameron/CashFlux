// SPDX-License-Identifier: MIT

package apphost

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/money"
)

func decPaper(t *testing.T, name string, build func(h handHousehold)) {
	t.Helper()
	b := newBooks(t)
	b.now = onDay(2026, 12, 29).Add(12 * time.Hour)
	h := handHousehold{b}
	build(h)
	if dir := os.Getenv("HANDFILES"); dir != "" {
		h.ok(os.MkdirAll(dir, 0o755))
		h.ok(os.WriteFile(filepath.Join(dir, name+".json"), h.file(), 0o600))
	}
}

func TestEightPaperHouseholdsForBrowserAndCrossPage(t *testing.T) {
	t.Run("h1-separate", func(t *testing.T) {
		decPaper(t, "h1-separate", func(h handHousehold) {
			h.rate("EUR", "1.10")
			h.account("chk", "Main Checking", domain.TypeChecking, "USD", 1000_00)
			_, err := h.h.Kernel.Do(h.ctx, kernel.Command{Name: "test.strays", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				for _, row := range []domain.Transaction{
					{ID: "t1", AccountID: "chk", Date: onDay(2026, 12, 20), Payee: "Market", CategoryID: "c-food", Amount: dollars(-120_00), Source: domain.TxnSourceManual},
					{ID: "t2", AccountID: "chk", Date: onDay(2026, 12, 22), Payee: "Paris Cafe", CategoryID: "c-food", Amount: money.New(-50_00, "EUR"), Source: domain.TxnSourceManual},
					{ID: "t3", AccountID: "chk", Date: onDay(2026, 12, 24), Payee: "Paris Refund", CategoryID: "c-pay", Amount: money.New(200_00, "EUR"), Source: domain.TxnSourceManual},
				} {
					if err := kernel.Put(tx, kernel.Transactions, row); err != nil {
						return err
					}
				}
				return nil
			}})
			h.ok(err)
			p := h.page("")
			h.is("before separate cash", p.Opening.Cash.Amount.Amount, 880_00)
			h.is("before separate concern", p.Concerns[0].Kind, accounts.OtherCurrency)
			h.is("before separate count", p.Concerns[0].Count, 2)
			if os.Getenv("HANDFILES") != "" {
				return // keep unseparated so browser clicks Separate by currency
			}
			_, err = h.h.Accounts.SeparateCurrencies(h.ctx, "chk")
			h.ok(err)
			p2 := h.page("")
			h.is("after separate cash", p2.Opening.Cash.Amount.Amount, 1045_00)
			h.is("after separate shares", shares(p2.Own), "chk 88000 84%, chk-in-eur 16500 16%, ")
			nw, err := h.h.NetWorth.Page(h.ctx, networth.View{})
			h.ok(err)
			h.is("networth after separate", nw.Net.Amount.Amount, 1045_00)
			home, err := h.h.Dashboard.Page(h.ctx, dashboard.View{})
			h.ok(err)
			h.is("home cash after separate", home.Spendable.Cash.Amount.Amount, 1045_00)
			rep, err := h.h.Reports.Page(h.ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: onDay(2026, 12, 1)}})
			h.ok(err)
			// $120 + 50 EUR ($55) = $175 out; 200 EUR ($220) in.
			h.is("reports out after separate", rep.Out.Amount.Amount, 175_00)
			h.is("reports in after separate", rep.In.Amount.Amount, 220_00)
			_, err = h.h.Budgets.Add(h.ctx, budgets.Draft{ID: "b-food", Name: "Food", OwnerID: budgets.Shared, Period: budgets.Monthly, CategoryIDs: []string{"c-food"}, Amount: dollars(300_00)})
			h.ok(err)
			bp, err := h.h.Budgets.Page(h.ctx, budgets.View{})
			h.ok(err)
			h.is("budgets spent after separate", bp.Spent.Amount.Amount, 175_00)
		})
	})

	t.Run("h2-loan", func(t *testing.T) {
		decPaper(t, "h2-loan", func(h handHousehold) {
			h.now = onDay(2026, 12, 1).Add(12 * time.Hour)
			h.account("chk", "Checking", domain.TypeChecking, "USD", 2500_00)
			h.account("car", "Car Loan", domain.TypeLoan, "USD", -12000_00)
			form, err := h.h.Accounts.Form(h.ctx, "car")
			h.ok(err)
			apr := 6.0
			form.Edit.APR, form.Edit.MinPayment, form.Edit.DueDay = &apr, dollars(400_00), 15
			_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
			h.ok(err)
			h.now = onDay(2026, 12, 15).Add(12 * time.Hour)
			_, err = h.h.Accounts.Transfer(h.ctx, accounts.Transfer{ID: "pay1", FromAccountID: "chk", ToAccountID: "car", Amount: dollars(400_00), Day: onDay(2026, 12, 15)})
			h.ok(err)
			h.now = onDay(2026, 12, 29).Add(12 * time.Hour)
			p := h.page("")
			h.is("cash", p.Opening.Cash.Amount.Amount, 2100_00)
			h.is("owed", p.Opening.Owed.Amount.Amount, 11660_00)
			dp, err := h.h.Debt.Page(h.ctx, debt.View{})
			h.ok(err)
			h.is("debt page owed", dp.Planned.Total.Amount.Amount, 11660_00)
			nw, err := h.h.NetWorth.Page(h.ctx, networth.View{})
			h.ok(err)
			h.is("net worth", nw.Net.Amount.Amount, 2100_00-11660_00)
		})
	})

	t.Run("h3-weekly-card", func(t *testing.T) {
		decPaper(t, "h3-weekly-card", func(h handHousehold) {
			h.account("chk", "Checking", domain.TypeChecking, "USD", 1500_00)
			h.account("visa", "Travel Visa", domain.TypeCreditCard, "USD", -350_00)
			form, err := h.h.Accounts.Form(h.ctx, "visa")
			h.ok(err)
			form.Edit.CreditLimit = dollars(2000_00)
			_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
			h.ok(err)
			_, err = h.h.Recurring.Add(h.ctx, recurring.Draft{ID: "rec-visa", Name: "Weekly Visa", Amount: dollars(-150_00), Cadence: domain.CadenceWeekly, NextDue: onDay(2027, 1, 5), AccountID: "chk", PaysAccountID: "visa", CategoryID: "c-food"})
			h.ok(err)
			_, err = h.h.Accounts.Transfer(h.ctx, accounts.Transfer{ID: "early", FromAccountID: "chk", ToAccountID: "visa", Amount: dollars(100_00), Day: onDay(2027, 1, 4)})
			h.ok(err)
			p := h.page("")
			h.is("cash", p.Opening.Cash.Amount.Amount, 1500_00)
			h.is("cards", p.Opening.Cards.Amount.Amount, 350_00)
			h.is("limit used", *h.details("visa").LimitUsed, 18)
			d := h.details("chk")
			h.is("jan 4", on(d.Ahead, onDay(2027, 1, 4)), 1400_00)
			h.is("jan 5", on(d.Ahead, onDay(2027, 1, 5)), 1350_00)
			h.is("jan 12", on(d.Ahead, onDay(2027, 1, 12)), 1200_00)
			h.is("jan 19", on(d.Ahead, onDay(2027, 1, 19)), 1150_00)
			h.is("low", d.Low.Amount.Amount, 1150_00)
			bills, err := h.h.Recurring.Page(h.ctx, recurring.View{})
			h.ok(err)
			h.is("bills cash", bills.Forecast.Start.Amount.Amount, 1500_00)
			h.is("bills low matches accounts low", bills.Forecast.Low.Amount.Amount, 1150_00)
			dp, err := h.h.Debt.Page(h.ctx, debt.View{})
			h.ok(err)
			h.is("debt cards", dp.Planned.Total.Amount.Amount+dp.Outside.Total.Amount.Amount, 350_00)
		})
	})

	t.Run("h4-days-ahead", func(t *testing.T) {
		decPaper(t, "h4-days-ahead", func(h handHousehold) {
			h.account("chk", "Everyday Checking", domain.TypeChecking, "USD", 3000_00)
			h.account("sav", "Emergency Fund", domain.TypeSavings, "USD", 1200_00)
			_, err := h.h.Recurring.Add(h.ctx, recurring.Draft{ID: "rent", Name: "Rent", Amount: dollars(-800_00), Cadence: domain.CadenceMonthly, NextDue: onDay(2027, 1, 5), AccountID: "chk", CategoryID: "c-food", PaysNoDebt: true})
			h.ok(err)
			h.goal("trip", "Summer Trip", 900_00)
			_, err = h.h.Goals.SetAside(h.ctx, goals.SetAside{ID: "aside", GoalID: "trip", AccountID: "chk", Amount: new(dollars(250_00)), Day: onDay(2026, 12, 29)})
			h.ok(err)
			_, err = h.h.Accounts.AddSweepRule(h.ctx, accounts.SweepDraft{ID: "sw1", FromAccountID: "chk", ToAccountID: "sav", Keep: dollars(300_00)})
			h.ok(err)
			p := h.page("")
			h.is("cash", p.Opening.Cash.Amount.Amount, 4200_00)
			h.is("shares", shares(p.Own), "chk 300000 71%, sav 120000 29%, ")
			d := h.details("chk")
			h.is("mar 5", on(d.Ahead, onDay(2027, 3, 5)), 600_00)
			h.is("low", d.Low.Amount.Amount, 600_00)
			sw, err := h.h.Accounts.Sweeps(h.ctx)
			h.ok(err)
			h.is("spare", sw.Suggestions[0].Amount.Amount, 50_00)
		})
	})

	t.Run("h5-currencies", func(t *testing.T) {
		decPaper(t, "h5-currencies", func(h handHousehold) {
			h.rate("EUR", "1.08")
			h.rate("JPY", "0.0067")
			h.rate("KWD", "3.25")
			h.account("usd", "US Checking", domain.TypeChecking, "USD", 500_00)
			h.account("eur", "Euro Savings", domain.TypeSavings, "EUR", 1000_00)
			h.account("jpy", "Tokyo Cash", domain.TypeCash, "JPY", 10000)
			h.account("kwd", "Kuwait Savings", domain.TypeSavings, "KWD", 100500)
			h.account("isk", "Reykjavik", domain.TypeSavings, "ISK", 50000)
			h.account("trust", "Kids Trust", domain.TypeSavings, "USD", 9999_00)
			form, err := h.h.Accounts.Form(h.ctx, "trust")
			h.ok(err)
			form.Edit.ExcludeNetWorth = true
			_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
			h.ok(err)
			p := h.page("")
			h.is("owned", p.Opening.Owned.Amount.Amount, 1973_63)
			h.is("missing", p.Opening.Owned.Missing, []string{"ISK"})
			h.is("shares", shares(p.Own), "eur 108000 55%, usd 50000 25%, kwd 32663 17%, jpy 6700 3%, isk 50000 0%, ")
			home, err := h.h.Dashboard.Page(h.ctx, dashboard.View{})
			h.ok(err)
			h.is("home cash", home.Spendable.Cash.Amount.Amount, 1973_63)
		})
	})

	t.Run("h6-overdrawn", func(t *testing.T) {
		decPaper(t, "h6-overdrawn", func(h handHousehold) {
			h.account("chk", "Main Checking", domain.TypeChecking, "USD", -86_50)
			h.account("sav", "Backup Savings", domain.TypeSavings, "USD", 2000_00)
			h.account("card", "Store Card", domain.TypeCreditCard, "USD", -620_00)
			form, err := h.h.Accounts.Form(h.ctx, "card")
			h.ok(err)
			form.Edit.CreditLimit = dollars(500_00)
			_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
			h.ok(err)
			_, err = h.h.Accounts.AddSweepRule(h.ctx, accounts.SweepDraft{ID: "sw6", FromAccountID: "sav", ToAccountID: "chk", Keep: dollars(100_00)})
			h.ok(err)
			p := h.page("")
			h.is("case", p.Opening.Case, accounts.OneOverdrawn)
			h.is("short", p.Opening.Short.Amount, 86_50)
			h.is("cash elsewhere", p.Opening.Cash.Amount.Amount, 2000_00)
			h.is("owed", p.Opening.Owed.Amount.Amount, 706_50)
			h.is("limit used", *h.details("card").LimitUsed, 124)
			h.is("concerns count", len(p.Concerns), 2) // overdrawn + overLimit; spare suppressed!
		})
	})

	t.Run("h7-start-now", func(t *testing.T) {
		decPaper(t, "h7-start-now", func(h handHousehold) {
			_, err := h.h.Accounts.Add(h.ctx, accounts.Draft{
				ID:      "giro",
				Details: accountedit.Details{Name: "Fresh Checking", Type: domain.TypeChecking, OwnerID: domain.GroupOwnerID, Currency: "USD"},
				Start:   &accounts.Start{Amount: dollars(784_00), Now: true, Text: "Balance correction"},
			})
			h.ok(err)
			// Import older payment -$116 on Dec 10, then add today's manual payment -$14.25 on Dec 29.
			_, err = h.h.Kernel.Do(h.ctx, kernel.Command{Name: "test.import", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.Transactions, domain.Transaction{
					ID: "imp1", AccountID: "giro", Date: onDay(2026, 12, 10), Payee: "Market", CategoryID: "c-food",
					Amount: dollars(-116_00), Source: domain.TxnSourceImported,
				})
			}})
			h.ok(err)
			_, err = h.add("man1", "giro", "c-food", dollars(14_25), false, onDay(2026, 12, 29))
			h.ok(err)
			d := h.details("giro")
			h.is("today balance", d.Row.Amount.Amount, 769_75)
			h.is("out this month", d.Out.Amount, 130_25)
			h.is("corrected this month", d.Corrected.Amount, 116_00)
			// Balance correction is NOT spending in Reports or Budgets.
			rep, err := h.h.Reports.Page(h.ctx, reports.View{Time: reports.Time{Kind: reports.Month, From: onDay(2026, 12, 1)}})
			h.ok(err)
			h.is("reports out excludes correction", rep.Out.Amount.Amount, 130_25)
			_, err = h.h.Budgets.Add(h.ctx, budgets.Draft{ID: "b-food", Name: "Food", OwnerID: budgets.Shared, Period: budgets.Monthly, CategoryIDs: []string{"c-food"}, Amount: dollars(200_00)})
			h.ok(err)
			bp, err := h.h.Budgets.Page(h.ctx, budgets.View{})
			h.ok(err)
			h.is("budgets spent excludes correction", bp.Spent.Amount.Amount, 130_25)
		})
	})

	t.Run("h8-groups-members", func(t *testing.T) {
		decPaper(t, "h8-groups-members", func(h handHousehold) {
			_, err := h.h.Household.AddPerson(h.ctx, household.PersonDraft{ID: "ana", Name: "Ana", Role: domain.RoleAdmin})
			h.ok(err)
			_, err = h.h.Household.AddPerson(h.ctx, household.PersonDraft{ID: "ben", Name: "Ben", Role: domain.RoleAdmin})
			h.ok(err)
			_, err = h.h.Accounts.AddInstitution(h.ctx, accounts.InstitutionDraft{ID: "b1", Name: "Chase"})
			h.ok(err)
			_, err = h.h.Accounts.AddInstitution(h.ctx, accounts.InstitutionDraft{ID: "b2", Name: "Ally"})
			h.ok(err)
			h.account("joint", "Joint Checking", domain.TypeChecking, "USD", 1400_00)
			h.account("ana-sav", "Ana Savings", domain.TypeSavings, "USD", 600_00)
			h.account("ben-card", "Ben Card", domain.TypeCreditCard, "USD", -300_00)
			h.account("house", "Home", domain.TypeProperty, "USD", 250000_00)
			h.account("old", "Old Bank", domain.TypeChecking, "USD", 50_00)
			setMeta := func(id, bank, owner string) {
				form, err := h.h.Accounts.Form(h.ctx, id)
				h.ok(err)
				form.Edit.InstitutionID, form.Edit.OwnerID = bank, owner
				_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
				h.ok(err)
			}
			setMeta("joint", "b1", domain.GroupOwnerID)
			setMeta("ana-sav", "b2", "ana")
			setMeta("ben-card", "b1", "ben")
			setMeta("old", "b2", domain.GroupOwnerID)
			_, err = h.h.Accounts.SetArchived(h.ctx, "old", true)
			h.ok(err)
			_, err = h.h.Accounts.AddGroup(h.ctx, accounts.GroupDraft{ID: "g1", Name: "Daily", AccountIDs: []string{"joint", "ben-card"}})
			h.ok(err)
			_, err = h.h.Accounts.AddGroup(h.ctx, accounts.GroupDraft{ID: "g2", Name: "Long Term", AccountIDs: []string{"ana-sav", "house"}})
			h.ok(err)
			pAll := h.page("")
			h.is("all cash", pAll.Opening.Cash.Amount.Amount, 2000_00)
			h.is("all cards", pAll.Opening.Cards.Amount.Amount, 300_00)
			h.is("all owned", pAll.Opening.Owned.Amount.Amount, 252000_00)
			pAna := h.page("ana")
			h.is("ana cash", pAna.Opening.Cash.Amount.Amount, 2000_00)
			h.is("ana cards", pAna.Opening.Cards.Amount.Amount, 0)
			pBank, err := h.h.Accounts.Page(h.ctx, accounts.View{By: accounts.ByBank})
			h.ok(err)
			h.is("by bank total", pBank.Sides[0].Total.Amount.Amount, 251700_00)
		})
	})
}
