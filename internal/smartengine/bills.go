// SPDX-License-Identifier: MIT

package smartengine

import (
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/runway"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
)

func init() {
	register("SMART-BL2", bl2CanCover)
	register("SMART-BL3", bl3MissedBill)
	register("SMART-BL6", bl6LateFeeRisk)
	register("SMART-BL1", bl1PredictVariable)
	register("SMART-BL4", bl4Autopay)
	register("SMART-BL5", bl5OptimalPayDate)
	register("SMART-BL8", bl8PaycheckGrouping)
	register("SMART-BL10", bl10PayAllDue)
	register("SMART-BL14", bl14SeasonalBill)
	register("SMART-BL15", bl15GracePeriod)
	register("SMART-BL7", bl7BillIncrease)
	register("SMART-BL9", bl9SinkingFund)
	register("SMART-BL13", bl13StatementClarity)
}

// linkedItem returns the id of the recurring item that a payment was linked to.
func linkedItem(t domain.Transaction) (string, bool) {
	return bills.RecurringIDFromAccount(t.BillAccountID)
}

// labelOpenBills is the shared navigate-action label used by every bills engine,
// declared once so the copy reads identically everywhere — and, since C362, so
// it is translated in a single place: every site pairs it with the one key
// "smart.bills.openAction".
const labelOpenBills = "Open bills"

const (
	bl1MinCharges = 3     // need this many charges to predict
	bl1MinAmount  = 20_00 // ignore trivial billers
)

// SMART-BL1 — Predicted amount for variable bills. For a biller whose charges
// vary month to month (utilities, statements), predicts the next amount from the
// recent average so the upcoming list shows a real estimate, not the minimum.
func bl1PredictVariable(in Input) []smart.Insight {
	type charge struct {
		date   time.Time
		amount int64 // base minor, magnitude
	}
	byMerchant := map[string][]charge{}
	unknown := map[string]bool{} // merchants with a charge that has no exchange rate
	labels := map[string]string{}
	for _, t := range in.Transactions {
		if t.IsTransfer() || !t.Amount.IsNegative() {
			continue
		}
		label := txnLabel(t)
		key := strings.ToLower(strings.TrimSpace(label))
		if key == "" {
			continue
		}
		base, ok := in.inBase(abs64(t.Amount.Amount), t.Amount.Currency)
		if !ok {
			unknown[key] = true
		}
		byMerchant[key] = append(byMerchant[key], charge{date: t.Date, amount: base})
		labels[key] = label
	}
	var out []smart.Insight
	for key, charges := range byMerchant {
		if unknown[key] || len(charges) < bl1MinCharges {
			continue
		}
		sort.Slice(charges, func(i, j int) bool { return charges[i].date.Before(charges[j].date) })
		// Variable means the amounts aren't all identical.
		min, mx := charges[0].amount, charges[0].amount
		for _, c := range charges {
			if c.amount < min {
				min = c.amount
			}
			if c.amount > mx {
				mx = c.amount
			}
		}
		if min == mx {
			continue // fixed bill — the minimum/recurring amount already covers it
		}
		// Predict from the last 3 charges.
		last3 := charges
		if len(last3) > 3 {
			last3 = last3[len(last3)-3:]
		}
		var sum int64
		for _, c := range last3 {
			sum += c.amount
		}
		pred := sum / int64(len(last3))
		if pred < bl1MinAmount {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-BL1",
			Page:     smart.PageBills,
			Key:      "SMART-BL1:" + key,
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.bl1.title", "%s: about %s expected", labels[key], in.hmoney(pred)).
			WithDetail("smart.bl1.detail", "%s varies; its last %s averaged %s (range %s–%s).", labels[key], plural(int64(len(last3)), "charge"), in.hmoney(pred), in.hmoney(min), in.hmoney(mx)).
			WithAmount(in.baseMoney(pred)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/bills"}.
				WithLabel("smart.bills.openAction", labelOpenBills)))
	}
	return out
}

const (
	bl14MinCharges = 4     // need this many charges to call a swing seasonal
	bl14MinSwing   = 40_00 // and the peak-trough gap must be meaningful
)

// SMART-BL14 — Seasonal bill forecast. For a variable biller whose charges swing
// widely across the year, flags the seasonal high so the user plans for peak
// months instead of a flat average.
func bl14SeasonalBill(in Input) []smart.Insight {
	type info struct {
		amounts []int64
		label   string
	}
	byMerchant := map[string]*info{}
	for _, t := range in.Transactions {
		if t.IsTransfer() || !t.Amount.IsNegative() {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(txnLabel(t)))
		if key == "" {
			continue
		}
		m := byMerchant[key]
		if m == nil {
			m = &info{label: txnLabel(t)}
			byMerchant[key] = m
		}
		// Without a rate it is 0, and a merchant with a charge of 0 is left out below.
		base, _ := in.inBase(abs64(t.Amount.Amount), t.Amount.Currency)
		m.amounts = append(m.amounts, base)
	}
	var out []smart.Insight
	for key, m := range byMerchant {
		if len(m.amounts) < bl14MinCharges {
			continue
		}
		lo, hi := m.amounts[0], m.amounts[0]
		for _, v := range m.amounts {
			if v < lo {
				lo = v
			}
			if v > hi {
				hi = v
			}
		}
		if lo <= 0 || hi-lo < bl14MinSwing || hi < lo*2 {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-BL14",
			Page:     smart.PageBills,
			Key:      "SMART-BL14:" + key,
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.bl14.title", "%s swings seasonally up to %s", m.label, in.hmoney(hi)).
			WithDetail("smart.bl14.detail", "%s has ranged from %s to %s across the year. Budget for the high end in peak months rather than the average.", m.label, in.hmoney(lo), in.hmoney(hi)).
			WithAmount(in.baseMoney(hi)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/bills"}.
				WithLabel("smart.bills.openAction", labelOpenBills)))
	}
	return out
}

const bl10DueWindow = 5 // "due soon" window for the pay-all nudge

// SMART-BL10 — One-tap pay-all-due. When several bills fall due within a short
// window, surfaces them together so they can be handled in one pass.
func bl10PayAllDue(in Input) []smart.Insight {
	var n int
	var total int64
	for _, b := range bills.UpcomingAll(in.Accounts, in.Recurring, in.Now, in.Rates) {
		if b.DaysUntil < 0 || b.DaysUntil > bl10DueWindow {
			continue
		}
		n++
		total += in.toBaseMinor(b.Amount.Amount, b.Amount.Currency)
	}
	if n < 2 {
		return nil
	}
	ins := smart.Insight{
		Feature:  "SMART-BL10",
		Page:     smart.PageBills,
		Key:      "SMART-BL10:" + in.Now.Format("2006-01-02"),
		Severity: smart.SeverityWarn,
	}.
		WithTitle("smart.bl10.title", "%s due in the next few days", plural(int64(n), "bill")).
		WithDetail("smart.bl10.detail", "%s totaling about %s are due within %s. Review and clear them together.", plural(int64(n), "bill"), in.hmoney(total), plural(int64(bl10DueWindow), "day")).
		WithAmount(in.baseMoney(total)).
		WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/bills"}.
			WithLabel("smart.bills.openAction", labelOpenBills))
	return []smart.Insight{ins}
}

// SMART-BL5 — Optimal pay-date suggestion. When bills cluster before the next
// paycheck, suggests timing flexible payments to just after payday to smooth the
// month's cash flow.
func bl5OptimalPayDate(in Input) []smart.Insight {
	payday, ok := recentPayday(in)
	if !ok {
		return nil
	}
	nextPay := dateutil.NextMonthlyDue(in.Now, payday)
	var beforeN int
	var beforeTotal int64
	for _, b := range bills.UpcomingAll(in.Accounts, in.Recurring, in.Now, in.Rates) {
		if b.DueDate.Before(in.Now) || !b.DueDate.Before(nextPay) {
			continue
		}
		beforeN++
		beforeTotal += in.toBaseMinor(b.Amount.Amount, b.Amount.Currency)
	}
	if beforeN < 2 { // only worth smoothing when several cluster pre-payday
		return nil
	}
	ins := smart.Insight{
		Feature:  "SMART-BL5",
		Page:     smart.PageBills,
		Key:      "SMART-BL5:" + nextPay.Format("2006-01-02"),
		Severity: smart.SeverityInfo,
	}.
		WithTitle("smart.bl5.title", "Time flexible payments to just after payday").
		WithDetail("smart.bl5.detail", "%s (about %s) land before your next paycheck around %s. Where a biller allows it, shifting payment to just after payday smooths the month.", plural(int64(beforeN), "bill"), in.hmoney(beforeTotal), nextPay.Format("Jan 2")).
		WithAmount(in.baseMoney(beforeTotal)).
		WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/bills"}.
			WithLabel("smart.bills.openAction", labelOpenBills))
	return []smart.Insight{ins}
}

// SMART-BL15 — Grace-period & due-date confidence. Learns a liability's real
// payment timing from history and shows the typical days-after-due it's actually
// paid, so the effective last-safe-pay date is clear.
func bl15GracePeriod(in Input) []smart.Insight {
	var out []smart.Insight
	for _, a := range in.Accounts {
		if a.Archived || a.Class != domain.ClassLiability || a.DueDayOfMonth <= 0 {
			continue
		}
		// Average the observed offset between each recent due date and the nearest
		// payment that follows it within the cycle.
		var sumDays, n int
		for k := 1; k <= 4; k++ {
			due := dateutil.AddMonths(bills.NextDue(a.DueDayOfMonth, in.Now), -k)
			if pd, ok := firstPaymentOnOrAfter(in.Transactions, a, due, due.AddDate(0, 0, 25)); ok {
				sumDays += dateutil.DaysBetween(due, pd)
				n++
			}
		}
		if n < 2 {
			continue // not enough history to characterize the pattern
		}
		avg := sumDays / n
		ins := smart.Insight{
			Feature:  "SMART-BL15",
			Page:     smart.PageBills,
			Key:      "SMART-BL15:" + a.ID,
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.bl15.title", "%s is typically paid %s after the due date", a.Name, plural(int64(avg), "day")).
			WithDetail("smart.bl15.detail", "Across recent cycles %s was paid about %s after the %s — your effective last-safe-pay date, not just the nominal due date.", a.Name, plural(int64(avg), "day"), ordinalDay(a.DueDayOfMonth))
		out = append(out, ins.
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/bills", RelatedType: "account", RelatedID: a.ID}.
				WithLabel("smart.bills.openAction", labelOpenBills)))
	}
	return out
}

// firstPaymentOnOrAfter returns the date of the first linked payment for the
// account within [from, to], and whether one was found.
func firstPaymentOnOrAfter(txns []domain.Transaction, a domain.Account, from, to time.Time) (time.Time, bool) {
	var best time.Time
	found := false
	for _, t := range txns {
		if !isLinkedPayment(t, a) {
			continue
		}
		if !withinDayWindow(t.Date, from, to) {
			continue
		}
		if !found || t.Date.Before(best) {
			best, found = t.Date, true
		}
	}
	return best, found
}

// ordinalDay renders a day-of-month with its ordinal suffix ("5th", "1st").
func ordinalDay(d int) string {
	suffix := "th"
	switch {
	case d%100 >= 11 && d%100 <= 13:
		suffix = "th"
	case d%10 == 1:
		suffix = "st"
	case d%10 == 2:
		suffix = "nd"
	case d%10 == 3:
		suffix = "rd"
	}
	return itoa64(int64(d)) + suffix
}

// SMART-BL8 — Paycheck-aligned grouping. Detects the user's payday from recent
// income and flags how many upcoming bills fall before the next paycheck, so a
// cash crunch between paychecks is visible.
func bl8PaycheckGrouping(in Input) []smart.Insight {
	payday, ok := recentPayday(in)
	if !ok {
		return nil
	}
	nextPay := dateutil.NextMonthlyDue(in.Now, payday)
	var n int
	var total int64
	for _, b := range bills.UpcomingAll(in.Accounts, in.Recurring, in.Now, in.Rates) {
		if b.DueDate.Before(in.Now) || !b.DueDate.Before(nextPay) {
			continue
		}
		n++
		total += in.toBaseMinor(b.Amount.Amount, b.Amount.Currency)
	}
	if n == 0 {
		return nil
	}
	ins := smart.Insight{
		Feature:  "SMART-BL8",
		Page:     smart.PageBills,
		Key:      "SMART-BL8:" + nextPay.Format("2006-01-02"),
		Severity: smart.SeverityInfo,
	}.
		WithTitle("smart.bl8.title", "%s due before your next paycheck", plural(int64(n), "bill")).
		WithDetail("smart.bl8.detail", "%s totaling about %s fall before your next paycheck around %s — make sure they're covered.", plural(int64(n), "bill"), in.hmoney(total), nextPay.Format("Jan 2")).
		WithAmount(in.baseMoney(total)).
		WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/bills"}.
			WithLabel("smart.bills.openAction", labelOpenBills))
	return []smart.Insight{ins}
}

// recentPayday infers the user's payday (day of month) from the most recent
// income transaction in the trailing 90 days.
func recentPayday(in Input) (int, bool) {
	cut := in.Now.AddDate(0, 0, -90)
	var last time.Time
	day := 0
	for _, t := range in.Transactions {
		if !t.IsIncome() || t.IsMoneyBack() || t.Date.Before(cut) || t.Date.After(in.Now) {
			continue
		}
		if day == 0 || t.Date.After(last) {
			last, day = t.Date, t.Date.Day()
		}
	}
	return day, day > 0
}

// SMART-BL4 — Autopay reconciliation. When a liability's most recent due date has
// a matching payment near it, notes that it looks auto-paid (so the user isn't
// nagged to pay something already handled).
func bl4Autopay(in Input) []smart.Insight {
	var out []smart.Insight
	for _, a := range in.Accounts {
		if a.Archived || a.Class != domain.ClassLiability || a.DueDayOfMonth <= 0 || a.MinPayment.Amount == 0 {
			continue
		}
		prevDue := dateutil.AddMonths(bills.NextDue(a.DueDayOfMonth, in.Now), -1)
		days := dateutil.DaysBetween(prevDue, in.Now)
		if days < 0 || days > missedWindowDays {
			continue
		}
		// A payment within a few days either side of the due date looks like autopay.
		from := prevDue.AddDate(0, 0, -3)
		to := prevDue.AddDate(0, 0, 5)
		if !paymentInWindowFor(in.Transactions, a, from, to) {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-BL4",
			Page:     smart.PageBills,
			Key:      "SMART-BL4:" + a.ID + ":" + prevDue.Format("2006-01"),
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.bl4.title", "%s looks auto-paid", a.Name).
			WithDetail("smart.bl4.detail", "A payment posted around the %s due date, so %s appears to be on autopay — no action needed.", prevDue.Format("Jan 2"), a.Name).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/bills", RelatedType: "account", RelatedID: a.ID}.
				WithLabel("smart.bills.openAction", labelOpenBills)))
	}
	return out
}

// SMART-BL13 — Statement-vs-minimum clarity. For a revolving liability, shows the
// full balance, the minimum payment, and the monthly interest cost of paying only
// the minimum, so the cheaper choice is obvious.
func bl13StatementClarity(in Input) []smart.Insight {
	var out []smart.Insight
	for _, a := range in.Accounts {
		// A liability with no recorded rate cannot be told what the minimum costs
		// it, and one recorded at 0% genuinely costs nothing (WF4-b).
		rate, known := a.RateAPROn(in.Now)
		if a.Archived || a.Class != domain.ClassLiability || !known || rate <= 0 {
			continue
		}
		minPay, ok := in.inBase(abs64(a.MinPayment.Amount), a.Currency)
		if !ok || minPay == 0 {
			continue
		}
		bal, err := in.balance(a)
		if err != nil {
			continue
		}
		owed, ok := in.inBase(abs64(bal.Amount), a.Currency)
		if !ok || owed <= minPay { // not revolving — the minimum clears it
			continue
		}
		monthlyInterest := interest(owed, rate, 12)
		out = append(out, smart.Insight{
			Feature:  "SMART-BL13",
			Page:     smart.PageBills,
			Key:      "SMART-BL13:" + a.ID + ":" + in.Now.Format("2006-01"),
			Severity: smart.SeverityNudge,
		}.
			WithTitle("smart.bl13.title", "Paying only the minimum on %s is costing you", a.Name).
			WithDetail("smart.bl13.detail", "%s owes %s at %s APR. The %s minimum payment leaves about %s/mo in interest — paying more would cut that down.", a.Name, in.hmoney(owed), fmtPct(rate), in.hmoney(minPay), in.hmoney(monthlyInterest)).
			// Paying more than the minimum is worth roughly this every month (WF-SM3).
			WithMonthlyAmount(in.baseMoney(monthlyInterest)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/bills", RelatedType: "account", RelatedID: a.ID}.
				WithLabel("smart.bills.openAction", labelOpenBills)))
	}
	return out
}

const (
	lateFeeWindowDays = 5    // warn when a liability bill is due within this many days
	lateFeeMinAPR     = 1.0  // skip interest-cost math below this APR
	lateFeeMinCost    = 1_00 // only surface when a week's delay costs at least $1
)

// SMART-BL6 — Late-fee / interest risk. For a liability bill due very soon,
// estimates the interest cost of paying a week late so the trade-off is visible.
func bl6LateFeeRisk(in Input) []smart.Insight {
	var out []smart.Insight
	for _, a := range in.Accounts {
		if a.Archived || a.Class != domain.ClassLiability || a.DueDayOfMonth <= 0 {
			continue
		}
		// An unrecorded rate is not a low one — but it is not evidence of a costly
		// one either, so the nudge stays quiet rather than guessing (WF4-b).
		rate, known := a.RateAPROn(in.Now)
		if !known || rate < lateFeeMinAPR {
			continue
		}
		due := bills.NextDue(a.DueDayOfMonth, in.Now)
		days := dateutil.DaysBetween(in.Now, due)
		if days < 0 || days > lateFeeWindowDays {
			continue
		}
		bal, err := in.balance(a)
		if err != nil {
			continue
		}
		owed, _ := in.inBase(abs64(bal.Amount), a.Currency) // 0 without a rate, and then nothing is said
		// A week of interest at the card's APR ≈ balance × APR/52.
		weekInterest := interest(owed, rate, 52)
		if weekInterest < lateFeeMinCost {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-BL6",
			Page:     smart.PageBills,
			Key:      "SMART-BL6:" + a.ID + ":" + due.Format("2006-01"),
			Severity: smart.SeverityWarn,
		}.
			WithTitle("smart.bl6.title", "%s is due %s — paying late adds up", a.Name, due.Format("Jan 2")).
			WithDetail("smart.bl6.detail", "At %s APR, slipping a week past the %s due date costs roughly %s in interest (plus any late fee).", fmtPct(rate), due.Format("Jan 2"), in.hmoney(weekInterest)).
			WithAmount(in.baseMoney(weekInterest)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/bills", RelatedType: "account", RelatedID: a.ID}.
				WithLabel("smart.bills.openAction", labelOpenBills)))
	}
	return out
}

const (
	billsHorizon      = 45                  // days to look ahead for bill coverage
	missedGraceDays   = repay.GraceDays + 1 // open through day 5, missed from day 6 (ADR 0002 rule 14)
	missedWindowDays  = 45                  // ignore due dates older than this (stale)
	priceMinCount     = 3                   // occurrences before a price change is trusted
	priceMinIncrease  = 5                   // ignore < 5% wobble as noise
	sinkingMinAnnual  = 200_00              // only nudge sinking funds for bills ≥ $200/yr
	priceJumpMinDelta = 1_00                // ignore < $1 absolute change
)

// SMART-BL2 — Can-you-cover-it check. Projects total liquid cash over the
// household's recurring flows and warns when it would dip below zero before the
// next inflow, naming the soonest upcoming bill at risk.
func bl2CanCover(in Input) []smart.Insight {
	liquid := totalLiquidBase(in)
	proj, err := runway.Project(liquid, in.Recurring, in.Now, billsHorizon, 0, in.Rates)
	if err != nil || !proj.WillBreach() {
		return nil
	}
	when := in.Now.AddDate(0, 0, proj.BreachDay)
	detailKey, detailFmt := "smart.bl2.detail", "Projecting your recurring bills against liquid cash, the balance dips to about %s around %s."
	detailArgs := []any{in.hmoney(proj.MinBalance), when.Format("Jan 2")}
	if up := bills.UpcomingAll(in.Accounts, in.Recurring, in.Now, in.Rates); len(up) > 0 {
		soon := up[0]
		detailKey, detailFmt = "smart.bl2.detailSoon", detailFmt+" %s (%s) is due %s."
		detailArgs = append(detailArgs, soon.Name, in.amount(soon.Amount), soon.DueDate.Format("Jan 2"))
	}
	ins := smart.Insight{
		Feature:  "SMART-BL2",
		Page:     smart.PageBills,
		Key:      "SMART-BL2:" + when.Format("2006-01-02"),
		Severity: smart.SeverityAlert,
	}.
		WithTitle("smart.bl2.title", "Upcoming bills may not be covered").
		WithDetail(detailKey, detailFmt, detailArgs...).
		WithAmount(in.baseMoney(proj.BreachShortfall)).
		WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/planning"}.
			WithLabel("smart.bl2.action", "Open planning"))
	return []smart.Insight{ins}
}

// SMART-BL3 — Missed / overdue bill detection. For each liability with a
// statement due-day, checks whether the most recent due date passed without a
// payment. Crucially it looks past the account link: an autoposted recurring
// payment or a hand-entered "Car payment" expense lands in a checking account
// and is never tied back to the loan, so a link-only check cried "missed" over a
// payment plainly sitting in the ledger — the double-pay trap. When such an
// unlinked look-alike is found the finding says so (and offers no scary alert)
// instead of claiming no payment exists; only a genuine no-match is an alert.
// Every finding carries its own evidence: what was searched and what was found.
func bl3MissedBill(in Input) []smart.Insight {
	var out []smart.Insight
	today := dateutil.CalendarDayUTC(in.Now)
	for _, a := range in.Accounts {
		if a.Archived || a.Class != domain.ClassLiability {
			continue
		}
		if a.DueDayOfMonth <= 0 || a.MinPayment.Amount == 0 {
			continue
		}
		prevDue := dateutil.AddMonths(bills.NextDue(a.DueDayOfMonth, in.Now), -1)
		days := dateutil.DaysBetween(prevDue, in.Now)
		if days < missedGraceDays || days > missedWindowDays {
			continue // not yet overdue, or too old to be actionable
		}
		from := prevDue
		h := repay.Household{
			Accounts: in.Accounts,
			Items:    in.Recurring,
			Rows:     func(string) []domain.Transaction { return in.Transactions },
			Stated:   func(domain.Account) (int64, bool) { return 0, false },
			Refunds:  in.Refunds,
			Today:    today,
			Dealt:    in.Dealt,
			Rates:    in.Rates,
		}
		if of, err := h.Payments(a); err == nil {
			if due, err := of.On(dateutil.CalendarDayUTC(prevDue)); err == nil {
				from = due.From
				switch due.Verdict {
				case repay.Paid, repay.Waiting, repay.Unsure:
					continue
				}
				if len(due.Unsure) > 0 {
					continue
				}
			}
		}
		expected, known := in.inBase(abs64(a.MinPayment.Amount), a.Currency)
		m := in.matchBillPayment(a, expected, from, in.Now)
		shown := in.hmoney(expected)
		if !known { // no payment can look like it, and it is shown in its own currency
			m.Candidate, shown = nil, in.amount(a.MinPayment.Abs())
		}
		if m.Linked {
			continue // a payment posted to the account — nothing was missed
		}
		key := "SMART-BL3:" + a.ID + ":" + prevDue.Format("2006-01")
		if m.Candidate != nil {
			// A look-alike payment exists but isn't linked to this bill: reframe
			// from "missed" to "likely already paid — just link it", so the user
			// is never nudged to pay a debt a second time. This is an info-level
			// evidence note, not an alert.
			out = append(out, smart.Insight{
				Feature:  "SMART-BL3",
				Page:     smart.PageBills,
				Key:      key,
				Severity: smart.SeverityInfo,
			}.
				WithTitle("smart.bl3.title", "%s looks already paid", a.Name).
				WithDetail("smart.bl3.detail", "A matching payment of %s on %s in %s isn't linked to this bill, so it read as unpaid. It's almost certainly already handled — link it so you don't pay twice.", in.hmoney(m.CandBase), m.Candidate.Date.Format("Jan 2"), in.accountName(m.Candidate.AccountID)).
				WithAmount(in.baseMoney(m.CandBase)).
				WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/bills", RelatedType: "account", RelatedID: a.ID}.
					WithLabel("smart.bills.openAction", labelOpenBills)))
			continue
		}
		// Genuinely no matching payment anywhere — the real overdue case. Show the
		// search that was run so the finding is checkable, not a black box.
		out = append(out, smart.Insight{
			Feature:  "SMART-BL3",
			Page:     smart.PageBills,
			Key:      key,
			Severity: smart.SeverityAlert,
		}.
			WithTitle("smart.bl3.title2", "%s may have been missed", a.Name).
			WithDetail("smart.bl3.detail2", "%s payment of about %s was due %s. No matching payment turned up in any account in the %s since — check whether it was paid.", a.Name, shown, prevDue.Format("Jan 2"), plural(int64(days), "day")).
			WithAmount(a.MinPayment.Abs()).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/bills", RelatedType: "account", RelatedID: a.ID}.
				WithLabel("smart.bills.openAction", labelOpenBills)))
	}
	return out
}

// SMART-BL7 — Bill increase detection. Reuses the recurring price-change detector
// to flag bills whose amount has gone up.
func bl7BillIncrease(in Input) []smart.Insight {
	changes, err := subscriptions.DetectPriceChanges(postedTransactions(in), in.Rates, priceMinCount)
	if err != nil {
		return nil
	}
	var out []smart.Insight
	for _, c := range changes {
		if !c.Increased() || c.PercentChange < priceMinIncrease || c.Delta < priceJumpMinDelta {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-BL7",
			Page:     smart.PageBills,
			Key:      "SMART-BL7:" + c.Name + ":" + c.ChangedAt.Format("2006-01"),
			Severity: smart.SeverityWarn,
		}.
			WithTitle("smart.bl7.title", "%s went up %s%%", c.Name, itoa64(int64(c.PercentChange))).
			WithDetail("smart.bl7.detail", "%s rose from %s to %s as of %s.", c.Name, in.hmoney(c.OldAmount), in.hmoney(c.NewAmount), c.ChangedAt.Format("Jan 2")).
			WithAmount(in.baseMoney(c.Delta)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/subscriptions"}.
				WithLabel("smart.bl7.action", "Review subscriptions")))
	}
	return out
}

// SMART-BL9 — Annual-bill sinking-fund nudge. For large irregular recurring bills
// (yearly/quarterly), suggests a monthly set-aside ahead of the due date.
func bl9SinkingFund(in Input) []smart.Insight {
	var out []smart.Insight
	for _, r := range in.Recurring {
		if !r.Amount.IsNegative() {
			continue
		}
		if r.Cadence.Months() < 2 {
			continue
		}
		annual, ok := in.inBase(abs64(annualMinor(r)), r.Amount.Currency)
		if !ok || annual < sinkingMinAnnual {
			continue
		}
		monthly := abs64(in.toBaseMinor(r.MonthlyEquivalent(), r.Amount.Currency))
		due := r.NextDue
		if due.Before(in.Now) {
			due = r.DueAfter(due)
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-BL9",
			Page:     smart.PageGoals,
			Key:      "SMART-BL9:" + r.ID,
			Severity: smart.SeverityNudge,
		}.
			WithTitle("smart.bl9.title", "Set aside for %s", r.Label).
			WithDetail("smart.bl9.detail", "%s is about %s/yr, due %s. Putting aside %s/mo now avoids the lump-sum shock.", r.Label, in.hmoney(abs64(annual)), due.Format("Jan 2"), in.hmoney(monthly)).
			WithAmount(in.baseMoney(monthly)).
			WithAction(smart.Action{
				Kind:              smart.ActionCreateGoal,
				GoalName:          r.Label + " Fund",
				GoalTarget:        annual,
				GoalCurrency:      in.Base,
				GoalIsSinkingFund: true,
				GoalCategoryID:    r.CategoryID,
				RelatedType:       "bill",
				RelatedID:         r.ID,
			}.
				WithLabel("smart.bl9.action", "Create a sinking fund")))
	}
	return out
}

// --- bills-engine helpers -------------------------------------------------

// totalLiquidBase sums the current balance of liquid asset accounts, in base
// minor units.
func totalLiquidBase(in Input) int64 {
	var total int64
	for _, a := range activeAssetAccounts(in.Accounts) {
		if !liquidTypes[a.Type] {
			continue
		}
		bal, err := in.balance(a)
		if err != nil {
			continue
		}
		total += in.toBaseMinor(bal.Amount, a.Currency)
	}
	return total
}

// isLinkedPayment reports whether t is a real payment linked to liability a:
// a transfer into a, an outgoing transfer leg to a, or an expense linked to
// a's bill. Purchases, refunds, balance corrections, and unexplained credits are not.
func isLinkedPayment(t domain.Transaction, a domain.Account) bool {
	if t.IsBalanceCheckpoint() || strings.HasPrefix(t.ID, reconcile.AdjustmentPrefix) {
		return false
	}
	switch {
	case t.AccountID == a.ID:
		return t.IsTransfer() && reconcile.Stated(t.Amount.Amount, reconcile.ConventionFor(a)) > 0
	case t.TransferAccountID == a.ID:
		return t.Amount.IsNegative()
	case t.BillAccountID == a.ID:
		return t.Amount.IsNegative()
	default:
		return false
	}
}

// paymentInWindow reports whether any linked payment for accountID falls within
// [start, end], at DAY granularity: transaction dates are UTC-midnight stamps
// while due dates are built in local time, so an instant comparison drops a
// payment made ON the due date whenever the local zone is behind UTC.
func paymentInWindow(txns []domain.Transaction, accountID string, start, end time.Time) bool {
	return paymentInWindowFor(txns, domain.Account{ID: accountID, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed}, start, end)
}

func paymentInWindowFor(txns []domain.Transaction, a domain.Account, start, end time.Time) bool {
	for _, t := range txns {
		if !isLinkedPayment(t, a) {
			continue
		}
		if withinDayWindow(t.Date, start, end) {
			return true
		}
	}
	return false
}

// withinDayWindow reports whether d falls in [start, end] compared at calendar-
// date granularity (see paymentInWindow for why day-granularity matters).
func withinDayWindow(d, start, end time.Time) bool {
	return dateutil.DaysBetween(start, d) >= 0 && dateutil.DaysBetween(d, end) >= 0
}

// billMatch is the outcome of looking for the payment that settles a liability's
// due date. Linked means a payment posted to (or transferred to) the account —
// nothing is missed. Candidate is a look-alike payment sitting in another
// account (an autoposted recurring bill, a hand-entered "Car payment") that
// matches the bill by amount, timing, and name but was never linked to it;
// CandBase is that payment's magnitude in base minor units, for the evidence
// copy. Both zero means no payment was found at all — a genuine miss.
type billMatch struct {
	Linked    bool
	Candidate *domain.Transaction
	CandBase  int64
}

// matchBillPayment looks for the payment that settles account a's due date
// within [from, to]. A transaction linked to the account is a settled payment.
// Otherwise it hunts for the unlinked look-alike that caused the false "missed"
// alerts: an outflow of about the expected amount, dated in the window, whose
// description shares a distinctive word with the liability's name or lender.
// Requiring all three (amount, date, name) keeps false matches out — a $620 car
// payment never binds to a $320 student loan. Deterministic: on ties it prefers
// the closest amount, then the most recent date.
func (in Input) matchBillPayment(a domain.Account, expectedBase int64, from, to time.Time) billMatch {
	if paymentInWindowFor(in.Transactions, a, from, to) {
		return billMatch{Linked: true}
	}
	acctTokens := billNameTokens(a.Name + " " + a.Lender)
	if len(acctTokens) == 0 {
		return billMatch{}
	}
	var best domain.Transaction
	var bestBase, bestDiff int64
	found := false
	for _, t := range in.Transactions {
		if t.AccountID == a.ID || t.TransferAccountID == a.ID {
			continue // linked payments were handled above
		}
		if !t.Amount.IsNegative() {
			continue // only outflows can be a bill payment
		}
		if !withinDayWindow(t.Date, from, to) {
			continue
		}
		candBase, ok := in.inBase(abs64(t.Amount.Amount), t.Amount.Currency)
		if !ok || !amountsClose(candBase, expectedBase) {
			continue
		}
		if !tokensOverlap(acctTokens, billNameTokens(txnLabel(t))) {
			continue
		}
		diff := abs64(candBase - expectedBase)
		if !found || diff < bestDiff || (diff == bestDiff && t.Date.After(best.Date)) {
			tt := t
			best, bestBase, bestDiff, found = tt, candBase, diff, true
		}
	}
	if !found {
		return billMatch{}
	}
	return billMatch{Candidate: &best, CandBase: bestBase}
}

// amountsClose reports whether two magnitudes (base minor units) are within a
// small tolerance — 5% of the expected figure, but never less than $1 — so a
// variable bill or a rounding wobble still matches while a clearly different
// amount does not.
func amountsClose(candidate, expected int64) bool {
	tol := expected / 20 // 5%
	if tol < 1_00 {
		tol = 1_00
	}
	return abs64(candidate-expected) <= tol
}

// billStopWords are words too generic to prove a payment belongs to a specific
// liability; matching leans on distinctive words (a person's name, "student")
// plus the amount and date instead.
var billStopWords = map[string]bool{
	"loan": true, "payment": true, "auto": true, "card": true, "bill": true,
	"credit": true, "finance": true, "servicing": true, "autopay": true,
	"monthly": true, "account": true,
}

// billNameTokens lowercases text and returns its distinctive word tokens —
// letters only, at least four long, generic finance words removed — used to tell
// whether an unlinked payment describes a given liability.
func billNameTokens(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return r < 'a' || r > 'z'
	}) {
		if len(w) >= 4 && !billStopWords[w] {
			out[w] = true
		}
	}
	return out
}

// tokensOverlap reports whether the two token sets share at least one word.
func tokensOverlap(a, b map[string]bool) bool {
	// Iterate the smaller set for a touch less work.
	if len(b) < len(a) {
		a, b = b, a
	}
	for w := range a {
		if b[w] {
			return true
		}
	}
	return false
}

// accountName returns the display name of the account with the given id, falling
// back to the raw id when it isn't found (defensive — the id always resolves for
// real data).
func (in Input) accountName(id string) string {
	for _, a := range in.Accounts {
		if a.ID == id {
			return a.Name
		}
	}
	return id
}

// annualMinor returns the cadence-annualized magnitude of a recurring amount, in
// its own currency minor units (sign preserved as the raw amount's sign).
func annualMinor(r domain.Recurring) int64 {
	return r.Amount.Amount * r.Cadence.TimesAYear()
}
