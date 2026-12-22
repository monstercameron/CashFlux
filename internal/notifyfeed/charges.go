// SPDX-License-Identifier: MIT

package notifyfeed

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/period"
	"github.com/monstercameron/CashFlux/internal/reports"
	"github.com/monstercameron/CashFlux/internal/unusual"
)

// recent reports whether a transaction happened today or in the days before.
func (f *finder) recent(txn domain.Transaction, days int) bool {
	age := dateutil.DaysBetween(dateutil.DayStart(txn.Date), f.today)
	return age >= 0 && age <= days
}

// base converts an amount and reports whether there is a rate for it.
func (f *finder) base(m money.Money) (money.Money, bool) {
	converted, err := f.Rates.Convert(m, f.Rates.Base)
	return converted, err == nil
}

func (f *finder) largeCharges() {
	limit := f.threshold(notify.RuleLarge)
	for _, txn := range f.Transactions {
		if limit <= 0 || !txn.IsExpense() || !f.recent(txn, recentDays) {
			continue
		}
		charge, ok := f.base(txn.Amount.Abs())
		if !ok || charge.Amount < limit {
			continue
		}
		f.add(notify.Candidate{
			RuleID: notify.RuleLarge, Severity: notify.SeverityWarning, Occurrence: "txn:" + txn.ID, At: txn.Date,
			Title: say("notify.largeTitle", amount(charge)), Body: say("notify.largeBody", described(txn.Desc, txn.Payee)),
		})
	}
}

// unusualCharges reports charges far above what the same merchant normally bills.
func (f *finder) unusualCharges() {
	known := make([]domain.Transaction, 0, len(f.Transactions))
	for _, txn := range f.Transactions {
		if _, ok := f.base(txn.Amount); ok && !dateutil.DayStart(txn.Date).After(f.today) {
			known = append(known, txn)
		}
	}
	job := unusual.NewMerchantJob(known, f.threshold(notify.RuleUnusual), f.today.AddDate(0, 0, -recentDays), f.Rates)
	for !job.Step(len(known) + 1) {
	}
	for _, finding := range job.Findings() {
		txn := finding.Transaction
		charge := amount(money.New(finding.AmountMinor, f.Rates.Base))
		typical := amount(money.New(finding.TypicalMinor, f.Rates.Base))
		label := described(txn.Payee, txn.Desc)
		f.add(notify.Candidate{
			RuleID: notify.RuleUnusual, Severity: notify.SeverityWarning, Occurrence: "unusual:" + txn.ID, At: txn.Date,
			Title: say("notify.unusualTitle", label), Body: say("notify.unusualBody", charge, typical),
			Reason: notify.Reason{
				Trigger: say("why.unusual"), Threshold: say("why.unusualUsually", typical), Observed: say("why.unusualCharge", charge),
				EntityLabel: copytext.Plain(label), EntityHref: "/transactions",
			},
		})
	}
}

func (f *finder) paychecks() {
	least := f.threshold(notify.RulePaycheck)
	for _, txn := range f.Transactions {
		if least <= 0 || !txn.IsIncome() || !f.recent(txn, paycheckDays) {
			continue
		}
		pay, ok := f.base(txn.Amount)
		if !ok || pay.Amount < least {
			continue
		}
		f.add(notify.Candidate{
			RuleID: notify.RulePaycheck, Severity: notify.SeverityInfo, Occurrence: "paycheck:" + txn.ID, At: txn.Date,
			Title: say("notify.paycheckTitle", amount(pay)), Body: say("notify.paycheckBody", described(txn.Desc, txn.Payee)),
		})
	}
}

// lowBalances compares what each account holds today with the floor, which is an amount in the
// base currency. The alert names the balance in the account's own currency.
func (f *finder) lowBalances() {
	floor := f.threshold(notify.RuleLowBalance)
	if floor <= 0 {
		return
	}
	byAccount := make(map[string][]domain.Transaction)
	for _, txn := range f.Transactions {
		byAccount[txn.AccountID] = append(byAccount[txn.AccountID], txn)
	}
	for _, a := range f.Accounts {
		if a.Archived || a.IsLiability() {
			continue
		}
		balance, err := ledger.BalanceThrough(a, byAccount[a.ID], f.Now)
		if err != nil {
			continue // the account itself holds two currencies, which the Accounts page reports
		}
		inBase, ok := f.base(balance)
		if !ok || inBase.Amount >= floor {
			continue
		}
		f.add(notify.Candidate{
			RuleID: notify.RuleLowBalance, Severity: notify.SeverityWarning,
			Occurrence: "lowbal:" + a.ID + "@" + notify.WeekKey(f.Now), Subject: a.ID,
			Title: say("notify.lowBalTitle", a.Name), Body: say("notify.lowBalBody", amount(balance)),
			Reason: notify.Reason{
				Trigger:     say("why.lowBalance"),
				Threshold:   say("why.lowFloorAmount", amount(money.New(floor, f.Rates.Base))),
				Observed:    say("why.lowNowAmount", amount(balance)),
				EntityLabel: copytext.Plain(a.Name), EntityHref: "/accounts",
			},
		})
	}
}

// digest sums up the week or month that just ended. A period without activity has none, and one
// with an amount that cannot be converted has none either: half a total is not a summary.
func (f *finder) digest() {
	resolution, title, body := period.Week, "notify.digestTitle", "notify.digestBody"
	monthly := f.Config.EffectiveDigestCadence() == notify.DigestMonthly
	if monthly {
		resolution, title, body = period.Month, "notify.digestTitleMonthly", "notify.digestBodyMonthly"
	}
	current := period.NewWindow(resolution, f.Now, f.WeekStart)
	start, _ := current.Range()
	from, to := current.Shift(-1).Range()
	flow, err := reports.IncomeVsExpense(f.Transactions, from, to, f.Rates)
	if err != nil || (flow.Income == 0 && flow.Expense == 0) {
		return
	}
	// The key names the running period by its first day, so a week that starts on Sunday is
	// summed up once and not again on Monday.
	key := notify.MonthKey(start)
	if !monthly {
		key = notify.WeekKey(start.AddDate(0, 0, 1))
	}
	in, out := amount(money.New(flow.Income, f.Rates.Base)), amount(money.New(flow.Expense, f.Rates.Base))
	f.add(notify.Candidate{
		RuleID: notify.RuleDigest, Severity: notify.SeverityInfo, Occurrence: "digest@" + key,
		Title: say(title), Body: say(body, in, out),
	})
}

// described returns the first text that says something.
func described(texts ...string) string {
	for _, text := range texts {
		if text = strings.TrimSpace(text); text != "" {
			return text
		}
	}
	return say("notify.largeNoDesc").String()
}
