// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package apphost_test

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

func billLives() []oneLife {
	const jan, feb, mar, apr, may, jun, jul, aug, sep = 1, 2, 3, 4, 5, 6, 7, 8, 9
	all := []oneLife{
		{name: "dearer and late: $600.00 due Mar 30, $655.00 paid Apr 3", // 3 months of 200, then 50 a month
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(mar, 30))
				l.on(apr, 3)
				l.pay("ins", on2026(mar, 30), 655_00)
				l.on(may, 10)
			},
			split: []row{home(jan, 0, 200_00), home(feb, 0, 200_00), home(mar, 0, 200_00), home(apr, 55_00, 50_00)},
			paid:  655_00, bills: []string{"ins"}},
		{name: "added two days before it is due",
			steps: func(l *billLife) {
				l.on(feb, 26)
				l.spread("ins", 600_00, lifeYearly, on2026(feb, 28))
				l.on(feb, 28)
				l.pay("ins", on2026(feb, 28), 600_00)
				l.on(apr, 10)
			},
			split: []row{home(jan, 0, 0), home(feb, 0, 600_00), home(mar, 0, 50_00)},
			paid:  600_00, bills: []string{"ins"}},
		{name: "first due day 13 months away (F1)", // 650 over 13 months
			steps: func(l *billLife) {
				l.spread("ins", 650_00, lifeYearly, on2026(13, 20))
				l.on(apr, 10)
			},
			split: []row{home(jan, 0, 50_00), home(feb, 0, 50_00), home(mar, 0, 50_00)},
			paid:  0, bills: []string{"ins"}},
		{name: "new price before the first due day (F3)", // 600 over 6 months, then 900
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(jun, 20))
				l.on(apr, 10)
				l.edit("ins", "a new price", func(f *recurring.Form) { f.Amount = lifeUSD(-900_00) })
				l.on(jun, 20)
				l.pay("ins", on2026(jun, 20), 900_00)
				l.on(jul, 3)
			},
			split: []row{home(jan, 0, 100_00), home(feb, 0, 100_00), home(mar, 0, 100_00)},
			paid:  900_00, bills: []string{"ins"}},
		{name: "two new prices with no due day in between (F3)",
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(jan, 20))
				l.on(jan, 20)
				l.pay("ins", on2026(jan, 20), 600_00)
				l.on(feb, 10)
				l.edit("ins", "a new price", func(f *recurring.Form) { f.Amount = lifeUSD(-720_00) }) // 60 a month
				l.on(may, 10)
				l.edit("ins", "a second new price", func(f *recurring.Form) { f.Amount = lifeUSD(-900_00) })
			},
			split: []row{home(jan, 0, 600_00), home(feb, 0, 60_00), home(mar, 0, 60_00), home(apr, 0, 60_00)},
			paid:  600_00, bills: []string{"ins"}},
		{name: "paid early and dearer, and that is the price from now on (F3)", // 600 over 4 months
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(apr, 2))
				l.on(mar, 30)
				l.payment(recurring.Payment{ID: "ins", Due: on2026(apr, 2), Amount: lifeUSD(640_00), UseAmount: true})
				l.on(may, 10)
			},
			split: []row{home(jan, 0, 150_00), home(feb, 0, 150_00), home(mar, 40_00, 150_00)},
			paid:  640_00, bills: []string{"ins"}},
		{name: "price lowered between an early payment and its due day (F5)",
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(apr, 2))
				l.on(mar, 30)
				l.pay("ins", on2026(apr, 2), 600_00)
				l.on(apr, 1)
				l.edit("ins", "a lower price", func(f *recurring.Form) { f.Amount = lifeUSD(-400_00) })
				l.on(may, 10)
			},
			split: []row{home(jan, 0, 150_00), home(feb, 0, 150_00), home(mar, 0, 150_00)},
			paid:  600_00, bills: []string{"ins"}},
		{name: "another due date after months are over (F6)",
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(feb, 28))
				l.on(feb, 28)
				l.pay("ins", on2026(feb, 28), 600_00)
				l.on(mar, 5)
				l.edit("ins", "another due date", func(f *recurring.Form) { f.NextDue = on2026(16, 30) })
			},
			split: []row{home(jan, 0, 300_00), home(feb, 0, 300_00)},
			paid:  600_00, bills: []string{"ins"}},
		{name: "yearly becomes monthly (F6)",
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(feb, 28))
				l.on(feb, 28)
				l.pay("ins", on2026(feb, 28), 600_00)
				l.on(apr, 5)
				l.edit("ins", "monthly from now on", func(f *recurring.Form) {
					f.Cadence, f.Amount, f.NextDue = lifeMonthly, lifeUSD(-50_00), on2026(apr, 28)
				})
			},
			split: []row{home(jan, 0, 300_00), home(feb, 0, 300_00), home(mar, 0, 50_00)},
			paid:  600_00, bills: []string{"ins"}},
		{name: "yearly becomes quarterly (F6)",
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(feb, 28))
				l.on(feb, 28)
				l.pay("ins", on2026(feb, 28), 600_00)
				l.on(apr, 5)
				l.edit("ins", "quarterly from now on", func(f *recurring.Form) {
					f.Cadence, f.Amount, f.NextDue = lifeQuarterly, lifeUSD(-150_00), on2026(may, 28)
				})
			},
			split: []row{home(jan, 0, 300_00), home(feb, 0, 300_00), home(mar, 0, 50_00)},
			paid:  600_00, bills: []string{"ins"}},
		{name: "dearer, and later no more set aside (F6)",
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(feb, 28))
				l.on(feb, 28)
				l.pay("ins", on2026(feb, 28), 640_00)
				l.on(apr, 10)
				l.edit("ins", "no more set aside", func(f *recurring.Form) { f.SetAside = false })
			},
			split: []row{home(jan, 0, 300_00), home(feb, 40_00, 300_00), home(mar, 0, 50_00)},
			paid:  640_00, bills: []string{"ins"}},
		{name: "late, and later no more set aside (F6)",
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(feb, 28))
				l.on(mar, 2)
				l.pay("ins", on2026(feb, 28), 600_00)
				l.on(apr, 10)
				l.edit("ins", "no more set aside", func(f *recurring.Form) { f.SetAside = false })
			},
			split: []row{home(jan, 0, 300_00), home(feb, 0, 300_00), home(mar, 0, 50_00)},
			paid:  600_00, bills: []string{"ins"}},
		{name: "category changed twice, paid at the end", // 200 a month
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(mar, 20))
				l.on(feb, 10)
				l.edit("ins", "Food", func(f *recurring.Form) { f.CategoryID = "Food" })
				l.on(mar, 5)
				l.edit("ins", "Home again", func(f *recurring.Form) { f.CategoryID = "Home" })
				l.on(mar, 20)
				l.pay("ins", on2026(mar, 20), 600_00)
				l.on(apr, 10)
			},
			split: []row{home(jan, 0, 200_00), home(feb, 0, 0), food(feb, 0, 200_00, 0), home(mar, 0, 200_00), food(mar, 0, 0, 0)},
			paid:  600_00, bills: []string{"ins"}},
		{name: "two bills of the same amount, due four days apart, the later one paid first", // 300 a month each
			steps: func(l *billLife) {
				l.spread("a", 600_00, lifeYearly, on2026(feb, 10))
				l.spread("b", 600_00, lifeYearly, on2026(feb, 14))
				l.on(feb, 12)
				l.pay("b", on2026(feb, 14), 600_00)
				l.on(mar, 3)
				l.pay("a", on2026(feb, 10), 610_00)
				l.on(apr, 3)
			},
			split: []row{home(jan, 0, 600_00), home(feb, 0, 600_00), home(mar, 10_00, 100_00)},
			paid:  1210_00, bills: []string{"a", "b"}},
		{name: "paid in two halves (Q3): the first one leaves 300 of what was put aside free, the second one is spent",
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(feb, 28))
				l.on(feb, 20)
				l.pay("ins", on2026(feb, 28), 300_00)
				l.on(mar, 2)
				l.buys("rest", "ins", "Home", 300_00)
				l.on(apr, 3)
			},
			split: []row{home(jan, 0, 300_00), home(feb, -300_00, 300_00), home(mar, 300_00, 50_00)},
			paid:  600_00, bills: []string{"ins"}},
		{name: "quarterly, paused over a due day, resumed six weeks before the next (Q1)", // 150, 150, 100, which are free in April; two months left: 150
			steps: func(l *billLife) {
				l.spread("ins", 300_00, lifeQuarterly, on2026(feb, 15))
				l.on(feb, 15)
				l.pay("ins", on2026(feb, 15), 300_00)
				l.on(apr, 20)
				l.pause("ins", true)
				l.on(jul, 3)
				l.pause("ins", false)
				l.on(aug, 15)
				l.pay("ins", on2026(aug, 15), 300_00)
				l.on(sep, 10)
			},
			split: []row{home(jan, 0, 150_00), home(feb, 0, 150_00), home(mar, 0, 100_00), home(apr, -100_00, 0), home(may, 0, 0), home(jul, 0, 150_00), home(aug, 0, 150_00)},
			paid:  600_00, bills: []string{"ins"}},
		{name: "cancelled, then cancelled no more, before the first due day", // 100 a month
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(jun, 20))
				l.on(mar, 10)
				l.cancel("ins")
				l.step("cancelled no more", func() { l.ok(l.host.Recurring.Uncancel(l.t.Context(), "ins")) })
				l.on(apr, 3)
			},
			split: []row{home(jan, 0, 100_00), home(feb, 0, 100_00), home(mar, 0, 100_00)},
			paid:  0, bills: []string{"ins"}},
		{name: "a cancelled bill gets another name and is in use again (F12)", // by hand: 600 over the 11 months from March to January
			steps: func(l *billLife) {
				l.spread("ins", 600_00, lifeYearly, on2026(jan, 20))
				l.on(jan, 20)
				l.pay("ins", on2026(jan, 20), 600_00)
				l.on(feb, 10)
				l.cancel("ins")
				l.on(mar, 3)
				l.edit("ins", "another name", func(f *recurring.Form) { f.Name = "Insurance B" })
				l.on(may, 10)
			},
			split: []row{home(jan, 0, 600_00), home(feb, 0, 0), home(apr, 0, 54_55)},
			paid:  600_00, bills: []string{"ins"}},
		{name: "loan bill: its category is merged into another (F9)",
			steps: func(l *billLife) {
				l.loanBill("car", "Food", 1400_00, lifeMonthly, on2026(feb, 10), false)
				l.on(feb, 10)
				l.toLoan("t1", 1400_00)
				l.on(mar, 15)
				l.calm = true // the category is new, no budget has it yet
				l.category("New")
				l.calm = false
				l.merge("Food", "New")
			},
			split: []row{food(feb, 0, 0, 1400_00)}, paid: 1400_00, bills: []string{"car"}},
		{name: "spread bill: its category is merged into another (F9)",
			steps: func(l *billLife) {
				l.add(recurring.Draft{ID: "ins", Name: "ins", Amount: lifeUSD(-600_00), Cadence: lifeYearly, NextDue: on2026(feb, 20), CategoryID: "Food", SetAside: true})
				l.on(feb, 20)
				l.pay("ins", on2026(feb, 20), 600_00)
				l.on(apr, 15)
				l.category("New")
				l.merge("Food", "New")
			},
			split: []row{food(jan, 0, 300_00, 0), food(feb, 0, 300_00, 0), food(mar, 0, 50_00, 0)}, paid: 600_00, bills: []string{"ins"}},
		{name: "quarterly loan bill, no more set aside, then paid by transfer (F10)", // Jan, Feb 150; Mar 100
			steps: func(l *billLife) {
				l.loanBill("car", "Food", 300_00, lifeQuarterly, on2026(feb, 10), true)
				l.on(feb, 10)
				l.pay("car", on2026(feb, 10), 300_00)
				l.on(mar, 5)
				l.edit("car", "no more set aside", func(f *recurring.Form) { f.SetAside = false })
				l.on(may, 10)
				l.pay("car", on2026(may, 10), 300_00)
				l.on(jun, 5)
			},
			split: []row{food(jan, 0, 150_00, 0), food(feb, 0, 150_00, 0), food(mar, 0, 0, 0), food(may, 0, 0, 300_00)}, paid: 600_00, bills: []string{"car"}},
		{name: "loan bill removed, and later payments of the loan (F8)",
			steps: func(l *billLife) {
				l.loanBill("car", "Food", 1400_00, lifeMonthly, on2026(feb, 10), false)
				l.on(feb, 10)
				l.toLoan("t1", 1400_00)
				l.on(mar, 15)
				l.remove("car")
				l.on(apr, 10)
				l.toLoan("t2", 1400_00)
				l.on(may, 5)
			},
			split: []row{food(feb, 0, 0, 1400_00), food(mar, 0, 0, 0), food(apr, 0, 0, 0)}, paid: 1400_00},
		{name: "loan bill cancelled, and later payments of the loan (F8)",
			steps: func(l *billLife) {
				l.loanBill("car", "Food", 1400_00, lifeMonthly, on2026(feb, 10), false)
				l.on(feb, 10)
				l.toLoan("t1", 1400_00)
				l.on(mar, 15)
				l.cancel("Car payment")
				l.on(apr, 10)
				l.toLoan("t2", 1400_00)
				l.on(may, 5)
			},
			split: []row{food(feb, 0, 0, 1400_00), food(mar, 0, 0, 0), food(apr, 0, 0, 0)}, paid: 1400_00, bills: []string{"car"}},
		{name: "loan bill removed and added again in another category (F8)",
			steps: func(l *billLife) {
				l.loanBill("car", "Food", 1400_00, lifeMonthly, on2026(feb, 10), false)
				l.on(feb, 10)
				l.toLoan("t1", 1400_00)
				l.on(mar, 15)
				l.remove("car")
				l.loanBill("car2", "Home", 1400_00, lifeMonthly, on2026(apr, 10), false)
				l.on(apr, 10)
				l.toLoan("t2", 1400_00)
				l.on(may, 5)
			},
			split: []row{food(feb, 0, 0, 1400_00), home(feb, 0, 0), food(apr, 0, 0, 0), {"Home", apr, gone{0, 0, 1400_00}}},
			paid:  2800_00, bills: []string{"car2"}},
		{name: "the account of the bill is deleted, its payment is on another one (F14)",
			steps: func(l *billLife) {
				l.account("old", domain.TypeChecking, 0)
				l.add(recurring.Draft{ID: "ins", Name: "ins", Amount: lifeUSD(-600_00), Cadence: lifeYearly, NextDue: on2026(feb, 20), AccountID: "old", SetAside: true})
				l.on(feb, 20)
				l.payment(recurring.Payment{ID: "ins", Due: on2026(feb, 20), Amount: lifeUSD(600_00), AccountID: "chk"})
				l.on(mar, 15)
				l.step("deleting the account", func() { l.ok(l.host.Accounts.Remove(l.t.Context(), "old")) })
			},
			split: []row{home(jan, 0, 300_00), home(feb, 0, 300_00)}, paid: 600_00},
	}
	for _, how := range []string{"cancelled", "removed", "paused"} {
		still := []string{"ins"}
		if how == "removed" {
			still = nil
		}
		all = append(all,
			oneLife{name: how + " long before the first due day (F2)", // 600 over 6 months
				steps: func(l *billLife) {
					l.spread("ins", 600_00, lifeYearly, on2026(jun, 20))
					l.on(mar, 10)
					l.stop(how, "ins")
					l.on(may, 3)
				},
				split: []row{home(jan, 0, 100_00), home(feb, 0, 100_00), home(apr, 0, 0)}, paid: 0, bills: still},
			oneLife{name: how + " on the day it was due and paid (F4)", // 600 over 2 months
				steps: func(l *billLife) {
					l.spread("ins", 600_00, lifeYearly, on2026(feb, 28))
					l.on(feb, 28)
					l.pay("ins", on2026(feb, 28), 600_00)
					l.stop(how, "ins")
					l.on(apr, 10)
				},
				split: []row{home(jan, 0, 300_00), home(feb, 0, 300_00), home(mar, 0, 0)}, paid: 600_00, bills: still},
			oneLife{name: how + " ten days after it was paid (F4)",
				steps: func(l *billLife) {
					l.spread("ins", 600_00, lifeYearly, on2026(feb, 10))
					l.on(feb, 10)
					l.pay("ins", on2026(feb, 10), 600_00)
					l.on(feb, 20)
					l.stop(how, "ins")
					l.on(apr, 10)
				},
				split: []row{home(jan, 0, 300_00), home(feb, 0, 300_00), home(mar, 0, 0)}, paid: 600_00, bills: still},
			oneLife{name: how + " one day after it was due, in the next month",
				steps: func(l *billLife) {
					l.spread("ins", 600_00, lifeYearly, on2026(feb, 28))
					l.on(feb, 28)
					l.pay("ins", on2026(feb, 28), 600_00)
					l.on(mar, 1)
					l.stop(how, "ins")
					l.on(apr, 10)
				},
				split: []row{home(jan, 0, 300_00), home(feb, 0, 300_00), home(mar, 0, 0)}, paid: 600_00, bills: still},
			oneLife{name: how + " one day before it was due, paid three days before (F5)", // 600 over 4 months: April's share is never put aside
				steps: func(l *billLife) {
					l.spread("ins", 600_00, lifeYearly, on2026(apr, 2))
					l.on(mar, 30)
					l.pay("ins", on2026(apr, 2), 600_00)
					l.on(apr, 1)
					l.stop(how, "ins")
					l.on(jun, 3)
				},
				split: []row{home(jan, 0, 150_00), home(feb, 0, 150_00), home(mar, 0, 150_00)}, paid: 600_00, bills: still},
		)
	}
	return all
}
