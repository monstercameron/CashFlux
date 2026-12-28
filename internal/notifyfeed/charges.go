// SPDX-License-Identifier: MIT

package notifyfeed

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/payeebase"
	"github.com/monstercameron/CashFlux/internal/period"
	"github.com/monstercameron/CashFlux/internal/reports"
	"github.com/monstercameron/CashFlux/internal/unusual"
)

// recent reports whether a transaction happened today or in the days before.
func (f *finder) recent(txn *domain.Transaction, days int) bool {
	age := f.daysAgo(txn)
	return age >= 0 && age <= days
}

// base converts an amount and reports whether there is a rate for it.
func (f *finder) base(m money.Money) (money.Money, bool) {
	if m.IsZero() {
		return money.Zero(f.Rates.Base), true
	}
	converted, err := f.Rates.Convert(m, f.Rates.Base)
	return converted, err == nil
}

func (f *finder) largeCharges() {
	limit := f.threshold(notify.RuleLarge)
	body := say("notify.paymentBody", f.amount(money.New(limit, f.Rates.Base)))
	txns := f.activity()
	for i := range txns {
		txn := &txns[i]
		if limit <= 0 || !txn.CountsInReports() || txn.IsBalanceCheckpoint() || !txn.IsExpense() || !f.recent(txn, recentDays) {
			continue
		}
		charge, ok := f.base(txn.Amount.Abs())
		if !ok || charge.Amount < limit {
			continue
		}
		title, paid := say("notify.paymentTitleUnnamed"), txn.Amount.Abs()
		if name := described(txn.Payee, txn.Desc); name != "" {
			title = say("notify.paymentTitle", name)
		}
		f.add(notify.Candidate{
			RuleID: notify.RuleLarge, Severity: notify.SeverityWarning, Occurrence: "txn:" + txn.ID, At: txn.Date,
			Title: title, Body: body, Amount: &paid,
		})
	}
}

// unusualCharges reports charges far above what the same merchant normally bills.
func (f *finder) unusualCharges() {
	floor := f.threshold(notify.RuleUnusual)
	unrated := make(map[string]bool) // merchants with a payment that has no rate, so nobody knows what is usual
	known := func(txn *domain.Transaction) bool {
		if !txn.CountsInReports() || txn.IsBalanceCheckpoint() || f.daysAgo(txn) < 0 {
			return false
		}
		_, ok := f.base(txn.Amount)
		if !ok && txn.IsExpense() {
			unrated[merchant(txn)] = true
		}
		return ok
	}
	txns := f.activity()
	// The job compares moments and the alerts go by days, so it starts a day early.
	job := unusual.NewMerchantJob(txns, known, floor, f.today.AddDate(0, 0, -recentDays-1), f.Rates)
	for !job.Step(len(txns) + 1) {
	}
	if len(unrated) > 0 {
		for i := range txns {
			txn := &txns[i]
			if charge, ok := f.base(txn.Amount.Abs()); ok && charge.Amount >= floor && f.recent(txn, recentDays) && unrated[merchant(txn)] {
				f.found.unjudged[about(notify.RuleUnusual, txn.ID)] = true
			}
		}
	}
	for _, finding := range job.Findings() {
		txn := finding.Transaction
		if !f.recent(&txn, recentDays) {
			continue
		}
		charge := f.amount(money.New(finding.AmountMinor, f.Rates.Base))
		typical := f.amount(money.New(finding.TypicalMinor, f.Rates.Base))
		label, paid := described(txn.Payee, txn.Desc), txn.Amount.Abs()
		f.add(notify.Candidate{
			RuleID: notify.RuleUnusual, Severity: notify.SeverityWarning, Occurrence: "unusual:" + txn.ID, At: txn.Date, Amount: &paid,
			Title: say("notify.unusualTitle", label), Body: say("notify.usually", typical),
			Reason: notify.Reason{
				Trigger: say("why.unusual"), Threshold: say("why.unusualUsually", typical), Observed: say("why.unusualCharge", charge),
				EntityLabel: copytext.Plain(label), EntityHref: "/transactions",
			},
		})
	}
}

// merchant returns the name by which the payments to somebody are put together.
func merchant(txn *domain.Transaction) string {
	return payeebase.Key(domain.Transaction{Payee: described(txn.Payee, txn.Desc)})
}

func (f *finder) paychecks() {
	least := f.threshold(notify.RulePaycheck)
	txns := f.activity()
	for i := range txns {
		txn := &txns[i]
		if least <= 0 || !txn.CountsInReports() || txn.IsBalanceCheckpoint() || !txn.IsIncome() || txn.IsMoneyBack() || f.refunds[txn.ID] || !f.recent(txn, paycheckDays) {
			continue
		}
		pay, ok := f.base(txn.Amount)
		if !ok || pay.Amount < least {
			continue
		}
		var from copytext.Text
		amount := txn.Amount
		if name := described(txn.Payee, txn.Desc); name != "" {
			from = say("notify.arrivedFrom", name)
		}
		f.add(notify.Candidate{
			RuleID: notify.RulePaycheck, Severity: notify.SeverityInfo, Occurrence: "paycheck:" + txn.ID, At: txn.Date,
			Title: say("notify.arrivedTitle"), Body: from, Amount: &amount,
		})
	}
}

// lowBalances compares what each account with cash that counts holds today with the floor, which is an amount
// in the base currency. An account below zero is overdrawn, which needs no exchange rate to say and is
// more urgent. Of one that runs short only that is said, unless nobody wants to hear it.
func (f *finder) lowBalances() {
	floor := f.threshold(notify.RuleLowBalance)
	if floor <= 0 {
		return
	}
	short := make(map[string]bool, len(f.Short))
	for _, lack := range f.Short {
		short[lack.ID] = f.Config.IsEnabled(notify.RuleRunsShort)
	}
	// An account whose amounts cannot be added up is not in balances. The Accounts page reports it.
	balances, _ := ledger.BalancesThrough(f.Accounts, f.Transactions, f.Now)
	for _, a := range f.Accounts {
		if a.Archived || a.IsLiability() {
			continue
		}
		balance, ok := balances[a.ID]
		if !ok {
			continue
		}
		// Only cash that counts can run low. Any account can be overdrawn, as Home says it.
		floored := accountkind.Counts(a) && accountkind.Of(a, f.Now) == accountkind.Cash
		inBase, ok := f.base(balance)
		if floored && !ok {
			f.found.unjudged[about(notify.RuleLowBalance, a.ID)] = true
		}
		by, below := accountkind.Overdrawn(a, balance)
		if !below && (!floored || !ok || inBase.Amount >= floor || short[a.ID]) {
			continue
		}
		limit := f.amount(money.New(floor, f.Rates.Base))
		severity, title, body := notify.SeverityWarning, say("notify.lowTitle", a.Name), say("notify.lowBody", limit)
		if below {
			severity, title, body = notify.SeverityCritical, say("notify.overdrawnBy", a.Name, f.amount(by)), say("notify.overdrawnBody")
		}
		f.add(notify.Candidate{
			RuleID: notify.RuleLowBalance, Severity: severity, MemberID: a.SoloOwner(), Amount: &balance,
			Occurrence: "lowbal:" + a.ID + "@" + notify.WeekKey(f.Now), Subject: a.ID,
			Title: title, Body: body,
			Reason: notify.Reason{
				Trigger:     say("why.lowBalance"),
				Threshold:   say("why.lowFloorAmount", limit),
				Observed:    say("why.lowNowAmount", f.amount(balance)),
				EntityLabel: copytext.Plain(a.Name), EntityHref: "/accounts",
			},
		})
	}
}

// short reports the accounts that cannot pay what is known to leave them in the days before a bill is told about. The
// household can have enough and the money lie in another account. The money is missing until somebody moves some, so an
// alert that was dismissed comes back in the next week.
func (f *finder) short() {
	for _, a := range f.Short {
		days := dateutil.DaysBetween(f.today, a.Day)
		c := f.lack(a, notify.RuleRunsShort, ShortText(days))
		c.Due, c.Title = a.Day, say("notify.shortTitle", a.Name, f.amount(a.Amount))
		c.Reason.Trigger, c.Reason.Threshold = say("why.short"), leadText("why.billLead", BillLead(f.Config))
		if a.Cause != "" {
			c.Reason.Observed = say("why.shortCause", a.Cause)
		}
		f.add(c)
	}
}

// overLimit reports the cards that owe more than their limit, week by week.
func (f *finder) overLimit() {
	for _, a := range f.OverLimit {
		c := f.lack(a, notify.RuleOverLimit, say("notify.overLimitBody", f.amount(a.Limit)))
		c.Title, c.Reason.Trigger = say("notify.overLimitTitle", a.Name, f.amount(a.Amount)), say("why.overLimit")
		f.add(c)
	}
}

// lack is what every alert about an account that lacks money has in common.
func (f *finder) lack(a Lack, rule string, body copytext.Text) notify.Candidate {
	return notify.Candidate{
		RuleID: rule, Severity: notify.SeverityCritical, MemberID: a.MemberID, Amount: &a.Amount,
		Occurrence: a.ID + "@" + notify.WeekKey(f.Now), Subject: a.ID, Body: body,
		Reason: notify.Reason{EntityLabel: copytext.Plain(a.Name), EntityHref: "/accounts"},
	}
}

// digest sums up the week or month that just ended. A period without activity has none, and one
// with an amount that cannot be converted has none either: half a total is not a summary. It stays
// until the next one, with the figures of the transactions there are.
func (f *finder) digest() {
	resolution, title := period.Week, "notify.digestTitle"
	monthly := f.Config.EffectiveDigestCadence() == notify.DigestMonthly
	if monthly {
		resolution, title = period.Month, "notify.digestTitleMonthly"
	}
	current := period.NewWindow(resolution, f.Now, f.WeekStart)
	start, _ := current.Range()
	from, to := current.Shift(-1).Range()
	flow, err := reports.IncomeVsExpense(f.Activity, from, to, f.Rates)
	if err != nil {
		f.found.unjudged[about(notify.RuleDigest, "")] = true
	}
	if err != nil || (flow.Income == 0 && flow.Expense == 0) {
		return
	}
	// The key names the running period by its first day, so a week that starts on Sunday is
	// summed up once and not again on Monday.
	key := notify.MonthKey(start)
	if !monthly {
		key = notify.WeekKey(start.AddDate(0, 0, 1))
	}
	in, out := f.amount(money.New(flow.Income, f.Rates.Base)), f.amount(money.New(flow.Expense, f.Rates.Base))
	f.add(notify.Candidate{
		RuleID: notify.RuleDigest, Severity: notify.SeverityInfo, Occurrence: "digest@" + key, Subject: "digest",
		From: dateutil.CalendarDayUTC(from), To: dateutil.CalendarDayUTC(to.AddDate(0, 0, -1)),
		Title: say(title), Body: say("notify.cameAndWent", in, out),
	})
}

// described returns the first text that says something, or "".
func described(texts ...string) string {
	for _, text := range texts {
		if text = strings.TrimSpace(text); text != "" {
			return text
		}
	}
	return ""
}
