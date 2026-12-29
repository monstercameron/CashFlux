// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The households of this file are worked out with pencil and paper. Every amount in them is a number that somebody
// wrote down, with the sum beside it, and nothing here calculates. Today is 15 April 2026.
//
// HANDFILES=folder writes each household as a file, which can be opened in the app to look at its pages.

type handHousehold struct{ *books }

func byHand(t *testing.T, build func(h handHousehold)) {
	t.Helper()
	h := handHousehold{newBooks(t)}
	build(h)
	if dir := os.Getenv("HANDFILES"); dir != "" {
		h.ok(os.WriteFile(filepath.Join(dir, filepath.Base(t.Name())+".json"), h.file(), 0o600))
	}
}

// enters writes down what came in, or went out with a minus, on a day of April.
func (h handHousehold) enters(id, account string, amount money.Money, day int) {
	h.t.Helper()
	category, in := "c-pay", amount.Amount > 0
	if !in {
		category, amount.Amount = "c-food", -amount.Amount
	}
	_, err := h.add(id, account, category, amount, in, h.day(day))
	h.ok(err)
}

func (h handHousehold) says(id, account string, amount int64, day int) kernel.Receipt {
	h.t.Helper()
	done, err := h.h.Accounts.SetBalance(h.ctx, account, accounts.BalanceUpdate{EntryID: id, Target: dollars(amount), Day: h.day(day), Description: "Said"})
	h.ok(err)
	return done
}

func (h handHousehold) moves(id string, amount int64, day int) kernel.Receipt {
	h.t.Helper()
	done, err := h.h.Accounts.Transfer(h.ctx, accounts.Transfer{ID: id, FromAccountID: "chk", ToAccountID: "sav", Amount: dollars(amount), Day: h.day(day)})
	h.ok(err)
	return done.Receipt
}

func (h handHousehold) comes(name string, amount int64, every domain.RecurringCadence, first time.Time, pays string) {
	h.t.Helper()
	category := "c-food"
	if amount > 0 {
		category = "c-pay"
	}
	_, err := h.h.Recurring.Add(h.ctx, recurring.Draft{ID: name, Name: name, Amount: dollars(amount), Cadence: every, NextDue: first,
		AccountID: "chk", CategoryID: category, PaysAccountID: pays, PaysNoDebt: pays == "" && amount < 0})
	h.ok(err)
}

func (h handHousehold) details(id string) accounts.Details {
	h.t.Helper()
	d, err := h.h.Accounts.Details(h.ctx, id, 6)
	h.ok(err)
	return d
}

func (h handHousehold) page(member string) accounts.Page {
	h.t.Helper()
	page, err := h.h.Accounts.Page(h.ctx, accounts.View{MemberID: member, By: accounts.ByKind})
	h.ok(err)
	return page
}

func (h handHousehold) is(what string, got, want any) {
	h.t.Helper()
	if a, b := fmt.Sprint(got), fmt.Sprint(want); a != b {
		h.t.Errorf("%s is %s, and %s on paper", what, a, b)
	}
}

// on reads the balance of a day from what the page draws.
func on(list []accounts.DayBalance, day time.Time) string {
	for _, one := range list {
		if one.Day.Equal(day) {
			return fmt.Sprint(one.Amount.Amount)
		}
	}
	return "missing"
}

func shares(list []accounts.Share) string {
	out := ""
	for _, share := range list {
		out += fmt.Sprintf("%s %d %d%%, ", share.AccountID, share.Amount.Amount, share.Percent)
	}
	return out
}

func TestWhatIsWorkedOutByHandForToday(t *testing.T) {
	t.Run("plain", func(t *testing.T) { byHand(t, plainByHand) })
	t.Run("said", func(t *testing.T) { byHand(t, saidByHand) })
	t.Run("currencies", func(t *testing.T) { byHand(t, currenciesByHand) })
	t.Run("people", func(t *testing.T) { byHand(t, peopleByHand) })
	t.Run("debts", func(t *testing.T) { byHand(t, debtsByHand) })
	t.Run("chain", func(t *testing.T) { byHand(t, chainByHand) })
}

func plainByHand(h handHousehold) {
	h.account("chk", "Checking", domain.TypeChecking, "USD", 1000_00)
	h.enters("shop", "chk", dollars(-84_37), 3)
	h.enters("wage", "chk", dollars(2500_00), 10)
	h.enters("tomorrow", "chk", dollars(-40_10), 16)
	h.enters("last month", "chk", dollars(-10_00), -5) // 26 March
	_, err := h.h.Accounts.SetCleared(h.ctx, "chk", true, "shop")
	h.ok(err)
	d := h.details("chk")
	h.is("today", d.Row.Amount.Amount, 3405_63) // 1000.00 - 10.00 - 84.37 + 2500.00
	h.is("2 April", on(d.Past, h.day(2)), 990_00)
	h.is("3 April", on(d.Past, h.day(3)), 905_63)
	h.is("in and out of April", fmt.Sprint(d.In.Amount, d.Out.Amount), "250000 8437")
	h.is("tomorrow", on(d.Ahead, h.day(16)), 3365_53) // 3405.63 - 40.10
	h.is("the lowest", fmt.Sprint(d.Low.Amount.Amount, d.Low.Day.Day()), "336553 16")
	now, err := h.h.Accounts.Reconciliation(h.ctx, "chk", nil)
	h.ok(err)
	h.is("matched", now.Cleared.Amount, 915_63) // 1000.00 - 84.37
}

func saidByHand(h handHousehold) {
	h.account("chk", "Checking", domain.TypeChecking, "USD", 500_00)
	h.says("said", "chk", 450_00, 5)
	h.enters("before", "chk", dollars(-30_00), 3) // known on the 5th already, so 450.00 stays
	h.enters("after", "chk", dollars(-20_00), 8)
	d := h.details("chk")
	h.is("today", d.Row.Amount.Amount, 430_00)
	h.is("3 April", on(d.Past, h.day(3)), 470_00)
	h.is("5 April", on(d.Past, h.day(5)), 450_00)
	h.is("out of April", d.Out.Amount, 50_00) // 30.00 + 20.00, and not what was corrected
}

func currenciesByHand(h handHousehold) {
	h.rate("EUR", "1.0837")
	h.rate("JPY", "0.0067")
	h.account("chk", "Checking", domain.TypeChecking, "USD", 100_05)
	h.account("eur", "Euros", domain.TypeSavings, "EUR", 1000_00) // 1083.70
	h.account("jpy", "Yen", domain.TypeSavings, "JPY", 12_345)    // 82.7115
	page := h.page("")
	h.is("owned", page.Opening.Owned.Amount.Amount, 1266_46)                           // 100.05 + 1083.70 + 82.71
	h.is("the parts", shares(page.Own), "eur 108370 86%, chk 10005 8%, jpy 8271 6%, ") // 85.57, 7.90 and 6.53 come to 98 without what is behind the point, so two go up
	now, err := h.h.Settings.Currencies(h.ctx)
	h.ok(err)
	for _, rate := range now.Rates {
		if rate.Code == "JPY" {
			_, err = h.h.Settings.RemoveRate(h.ctx, rate.Code, rate.Stamp)
			h.ok(err)
		}
	}
	page = h.page("")
	h.is("owned without the yen", fmt.Sprint(page.Opening.Owned.Amount.Amount, page.Opening.Owned.Missing), "118375 [JPY]")
}

func peopleByHand(h handHousehold) {
	_, err := h.h.Household.AddPerson(h.ctx, household.PersonDraft{ID: "ben", Name: "Ben", Role: domain.RoleAdmin})
	h.ok(err)
	h.account("chk", "Checking", domain.TypeChecking, "USD", 100_01)
	h.account("sav", "Savings", domain.TypeSavings, "USD", 200_00)
	form, err := h.h.Accounts.Form(h.ctx, "sav")
	h.ok(err)
	form.Edit.OwnerID = "ben"
	_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
	h.ok(err)
	for member, want := range map[string]int64{"": 300_01, "m1": 100_01, "ben": 300_01} {
		h.is("owned in the view of "+member, h.page(member).Opening.Owned.Amount.Amount, want)
	}
}

func debtsByHand(h handHousehold) {
	h.account("visa", "Visa", domain.TypeCreditCard, "USD", -300_00)
	h.account("loan", "Loan", domain.TypeLoan, "USD", -1200_00)
	for id, terms := range map[string]struct {
		rate       float64
		pays, most int64
	}{"visa": {24, 306_00, 999_99}, "loan": {12, 400_00, 0}} {
		form, err := h.h.Accounts.Form(h.ctx, id)
		h.ok(err)
		form.Edit.APR, form.Edit.MinPayment, form.Edit.CreditLimit, form.Edit.DueDay = &terms.rate, dollars(terms.pays), dollars(terms.most), 20
		_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
		h.ok(err)
	}
	h.is("owed", h.page("").Opening.Owed.Amount.Amount, 1500_00)
	h.is("the limit", *h.details("visa").LimitUsed, 31) // 30.0003 is more than the 30 that are fine
	page, err := h.h.Debt.Page(h.ctx, debt.View{})
	h.ok(err)
	h.is("a month", page.Plan.Minimums.Amount, 706_00)
	h.is("interest of the first month", page.Plan.Interest.Amount, 18_00) // 6.00 + 12.00
	// The card: 300.00 + 6.00 - 306.00 = 0. The loan: 1200.00 + 12.00 - 400.00 = 812.00, then with the money of the
	// card 812.00 + 8.12 - 706.00 = 114.12, then 114.12 + 1.14 - 115.26 = 0. That is 6.00 + 12.00 + 8.12 + 1.14.
	for _, order := range page.Plan.Orders {
		h.is("interest of "+string(order.By), order.Interest.Amount, 27_26)
	}
}

func chainByHand(h handHousehold) {
	h.account("chk", "Checking", domain.TypeChecking, "USD", 1000_00)
	h.account("sav", "Savings", domain.TypeSavings, "USD", 0)
	moved := h.moves("move", 250_00, 10) // 750.00
	h.says("said", "chk", 700_00, 12)    // 50.00 are missing
	h.enters("late", "chk", dollars(-15_00), 14)
	chain := func(what, days string, sav int64) {
		h.t.Helper()
		d := h.details("chk")
		h.is(what+": 10, 12 and 15 April", fmt.Sprintf("%s %s %d", on(d.Past, h.day(10)), on(d.Past, h.day(12)), d.Row.Amount.Amount), days)
		h.is(what+": savings", h.balance("sav").Amount, sav)
	}
	chain("all", "75000 70000 68500", 250_00)
	back, err := h.h.Kernel.Undo(h.ctx, moved)
	h.ok(err)
	chain("without the transfer", "missing 70000 68500", 0) // what was said for the 12th stays, and nothing was before
	_, err = h.h.Kernel.Undo(h.ctx, back)
	h.ok(err)
	chain("with it again", "75000 70000 68500", 250_00)
}

func TestWhatIsWorkedOutByHandForTheDaysAhead(t *testing.T) {
	t.Run("pay and rent", func(t *testing.T) { byHand(t, rentByHand) })
	t.Run("short", func(t *testing.T) { byHand(t, shortByHand) })
	t.Run("overdrawn", func(t *testing.T) { byHand(t, overdrawnByHand) })
	t.Run("card", func(t *testing.T) { byHand(t, cardByHand) })
	t.Run("spare", func(t *testing.T) { byHand(t, spareByHand) })
}

func rentByHand(h handHousehold) {
	h.account("chk", "Checking", domain.TypeChecking, "USD", 4000_00)
	h.comes("Rent", -800_00, domain.CadenceMonthly, h.day(31), "") // 1 May
	h.comes("Pay", 1500_00, domain.CadenceMonthly, h.day(28), "")
	d := h.details("chk")
	for day, want := range map[int]int64{27: 4000_00, 28: 5500_00, 31: 4700_00, 58: 6200_00, 62: 5400_00, 89: 6900_00, 92: 6100_00, 105: 6100_00} {
		h.is(h.day(day).Format("2 January"), on(d.Ahead, h.day(day)), want)
	}
	h.is("the lowest", d.Low == nil, true) // it never goes below today
	h.is("free", h.free(), 4000_00)        // Allocate looks at this month, and the rent is for May
}

func (h handHousehold) free() int64 {
	h.t.Helper()
	sources, err := h.h.Allocation.Sources(h.ctx, "")
	h.ok(err)
	for _, source := range sources {
		if source.AccountID == "chk" {
			return source.Free.Amount
		}
	}
	return 0
}

func shortByHand(h handHousehold) {
	h.account("chk", "Checking", domain.TypeChecking, "USD", 300_00)
	h.comes("Gym", -10_00, domain.CadenceWeekly, h.day(16), "")
	h.comes("Rent", -500_00, domain.CadenceMonthly, h.day(20), "")
	h.comes("Pay", 1000_00, domain.CadenceMonthly, h.day(25), "")
	d := h.details("chk")
	for day, want := range map[int]int64{16: 290_00, 20: -210_00, 23: -220_00, 25: 780_00, 30: 770_00} {
		h.is(h.day(day).Format("2 January"), on(d.Ahead, h.day(day)), want)
	}
	h.is("the lowest", fmt.Sprintln(d.Low.Amount.Amount, d.Low.Day.Day(), d.Low.Cause), "-22000 23 Gym\n")
	h.is("the concern", fmt.Sprint(d.Concerns[0].Kind, d.Concerns[0].Amount.Amount, d.Concerns[0].Day.Day()), "willRunShort21000 20")
}

func overdrawnByHand(h handHousehold) {
	h.account("chk", "Checking", domain.TypeChecking, "USD", -50_00)
	h.comes("Pay", 100_00, domain.CadenceMonthly, h.day(20), "")
	d := h.details("chk")
	h.is("the pay", on(d.Ahead, h.day(20)), 50_00)
	h.is("the lowest", d.Low == nil, true) // from now on it only gets more
	h.comes("Gym", -10_00, domain.CadenceMonthly, h.day(17), "")
	d = h.details("chk")
	h.is("the lowest", fmt.Sprintln(d.Low.Amount.Amount, d.Low.Day.Day(), d.Low.Cause), "-6000 17 Gym\n")
	h.is("the concern", fmt.Sprint(d.Concerns[0].Kind, d.Concerns[0].Amount.Amount), "overdrawn5000")
}

func cardByHand(h handHousehold) {
	h.account("chk", "Checking", domain.TypeChecking, "USD", 2000_00)
	h.account("visa", "Visa", domain.TypeCreditCard, "USD", -5000_00)
	h.comes("Visa bill", -300_00, domain.CadenceMonthly, h.day(25), "visa")
	_, err := h.h.Workflows.Add(h.ctx, workflows.Draft{ID: "early", Name: "Early to Visa", On: true,
		Start:   workflows.Start{Kind: workflows.StartScheduled, Every: domain.CadenceMonthly, FirstDay: h.day(20)},
		Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: "chk", ToAccountID: "visa", Amount: new(dollars(100_00))}}})
	h.ok(err)
	d := h.details("chk")
	// 100.00 on the 20th and the other 200.00 of the bill on the 25th, in April, May and June.
	for day, want := range map[int]int64{19: 2000_00, 20: 1900_00, 25: 1700_00, 50: 1600_00, 55: 1400_00, 81: 1300_00, 86: 1100_00, 105: 1100_00} {
		h.is(h.day(day).Format("2 January"), on(d.Ahead, h.day(day)), want)
	}
	h.is("the lowest", fmt.Sprint(d.Low.Amount.Amount, d.Low.Day.Format(" 2 January")), "110000 25 June")
	h.is("free", h.free(), 1700_00) // Allocate looks at this month
}

func spareByHand(h handHousehold) {
	h.account("chk", "Checking", domain.TypeChecking, "USD", 3000_00)
	h.account("sav", "Savings", domain.TypeSavings, "USD", 20_00)
	h.comes("Rent", -700_00, domain.CadenceMonthly, h.day(31), "")
	h.goal("trip", "Trip", 900_00)
	_, err := h.h.Goals.SetAside(h.ctx, goals.SetAside{ID: "aside", GoalID: "trip", AccountID: "chk", Amount: new(dollars(150_00)), Day: h.day(15)})
	h.ok(err)
	_, err = h.h.Accounts.AddSweepRule(h.ctx, accounts.SweepDraft{ID: "keep", FromAccountID: "chk", ToAccountID: "sav", Keep: dollars(500_00)})
	h.ok(err)
	h.is("the concern", fmt.Sprint(h.details("chk").Concerns[0].Kind, h.details("chk").Concerns[0].Amount.Amount), "spare25000")
	now, err := h.h.Accounts.Sweeps(h.ctx)
	h.ok(err)
	h.is("spare", now.Suggestions[0].Amount.Amount, 250_00) // 3000.00 - 500.00 - 150.00 - three rents of 700.00
	if os.Getenv("HANDFILES") != "" {
		return // the page still has the suggestion
	}
	done, err := h.h.Accounts.ApproveSweep(h.ctx, now.Suggestions[0], "Spare")
	h.ok(err)
	h.is("after it", fmt.Sprint(h.balance("chk").Amount, h.balance("sav").Amount), "275000 27000")
	_, err = h.h.Kernel.Undo(h.ctx, done.Receipt)
	h.ok(err)
	h.is("after Undo", fmt.Sprint(h.balance("chk").Amount, h.balance("sav").Amount), "300000 2000")
}
