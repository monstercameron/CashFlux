// SPDX-License-Identifier: MIT

package smartengine

import (
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
)

// realSubs detects recurring charges and drops liability payments (loan/credit-card
// debits, lender-named charges) so subscription insights never treat a mortgage or
// card payment as a cancellable subscription (C161/C151). Mirrors the filter the
// /subscriptions screen applies to its list + total.
//
// The set is the shared input of seven subscription engines, so Run/RunPage
// detect it once per run and hand it down on Input.Subs. This returns that
// primed set when it is present, and only detects for itself when an engine is
// called directly (tests, and any future single-engine caller).
func realSubs(in Input) ([]subscriptions.Subscription, error) {
	if in.subsReady || len(in.Subs) > 0 {
		return in.Subs, nil
	}
	return detectRealSubs(in)
}

// detectRealSubs runs the detection + liability filter itself. Only realSubs and
// the priming in withDetectedSubs call it.
func detectRealSubs(in Input) ([]subscriptions.Subscription, error) {
	txns := postedTransactions(in)
	subs, err := subscriptions.Detect(txns, in.Rates, recurringMinCount)
	if err != nil {
		return nil, err
	}
	out := subs[:0:0]
	for _, s := range subs {
		if subscriptions.IsLiabilityPayment(s, txns, in.Accounts) {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}

func init() {
	// registerSubsBacked marks the engines whose bodies call realSubs, so a run
	// containing any of them detects the subscription set once instead of per
	// engine. SU3/SU6/SU14/SU15 read the raw ledger directly and stay plain
	// registers.
	registerSubsBacked("SMART-SU1", su1CancelCandidates)
	register("SMART-SU3", su3TrialConversion)
	registerSubsBacked("SMART-SU4", su4AnnualSavings)
	register("SMART-SU6", su6CostCreep)
	registerSubsBacked("SMART-SU8", su8Forgotten)
	registerSubsBacked("SMART-SU7", su7UsageVsCost)
	registerSubsBacked("SMART-SU9", su9RenewalReminders)
	registerSubsBacked("SMART-SU11", su11Zombie)
	registerSubsBacked("SMART-SU12", su12Attribution)
	register("SMART-SU14", su14CancellationTally)
	register("SMART-SU15", su15Pause)
}

const su15MinCharges = 3 // need this many charges to judge a seasonal pattern

// SMART-SU15 — Pause-instead-of-cancel. Detects a merchant charged only part of
// the year (gaps between charges) and suggests pausing in off-months rather than
// cancelling outright.
func su15Pause(in Input) []smart.Insight {
	type info struct {
		months map[int]bool // year*12+month buckets that had a charge
		amt    money.Money  // a representative amount, in the base currency if there is a rate
		label  string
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
			m = &info{months: map[int]bool{}, label: txnLabel(t)}
			byMerchant[key] = m
		}
		m.months[t.Date.Year()*12+int(t.Date.Month())-1] = true
		m.amt = mny(abs64(t.Amount.Amount), t.Amount.Currency)
		if base, ok := in.inBase(m.amt.Amount, m.amt.Currency); ok {
			m.amt = in.baseMoney(base)
		}
	}
	var out []smart.Insight
	for key, m := range byMerchant {
		if len(m.months) < su15MinCharges {
			continue
		}
		lo, hi := 1<<30, -1
		for k := range m.months {
			if k < lo {
				lo = k
			}
			if k > hi {
				hi = k
			}
		}
		span := hi - lo + 1
		// A seasonal pattern spans more months than it actually charged in — i.e.
		// there are off-months with no charge between the first and last.
		if span <= len(m.months) {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-SU15",
			Page:     smart.PageSubscriptions,
			Key:      "SMART-SU15:" + key,
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.su15.title", "%s looks seasonal", m.label).
			WithDetail("smart.su15.detail", "%s charges only part of the year. Pausing it in the off-months — rather than cancelling and re-subscribing — keeps your settings and saves the gap months.", m.label).
			WithAmount(m.amt).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/subscriptions"}.
				WithLabel("smart.su15.action", "Review subscriptions")))
	}
	return out
}

// SMART-SU7 — Usage-vs-cost flag. When a subscription's category shows no other
// engagement (e.g. a gym membership but no other fitness spend), flags it as
// "paying but maybe not using."
func su7UsageVsCost(in Input) []smart.Insight {
	// Total non-transfer expense count per category.
	catCount := map[string]int{}
	for _, t := range in.Transactions {
		if t.IsTransfer() || !t.Amount.IsNegative() || t.CategoryID == "" {
			continue
		}
		catCount[t.CategoryID]++
	}
	names := categoryNames(in.Categories)
	subs, err := realSubs(in)
	if err != nil {
		return nil
	}
	catOf := categoriesByMerchant(in.Transactions)
	var out []smart.Insight
	for _, s := range subs {
		cat := catOf[merchantKey(s.Name)]
		if cat == "" {
			continue
		}
		// If the category's only activity is the subscription itself, there's no
		// other engagement to justify it.
		if catCount[cat] > s.Count {
			continue
		}
		catName := names[cat]
		if catName == "" {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-SU7",
			Page:     smart.PageSubscriptions,
			Key:      "SMART-SU7:" + strings.ToLower(s.Name),
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.su7.title", "You may be paying for %s without using it", s.Name).
			WithDetail("smart.su7.detail", "%s is the only activity in %s — %s a month with nothing else in that category. Worth a look.", s.Name, catName, in.money(s.Amount, s.Currency)).
			// Cancelling it saves this every month (WF-SM3).
			WithMonthlyAmount(mny(s.Amount, s.Currency)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/subscriptions"}.
				WithLabel("smart.su7.action", "Review subscriptions")))
	}
	return out
}

// SMART-SU12 — Shared/household sub attribution. In a multi-member household,
// flags subscriptions whose charges aren't attributed to any member.
func su12Attribution(in Input) []smart.Insight {
	if len(in.Members) < 2 {
		return nil // only relevant for multi-member households
	}
	subs, err := realSubs(in)
	if err != nil {
		return nil
	}
	attributed := merchantsWithMember(in.Transactions)
	var out []smart.Insight
	for _, s := range subs {
		if attributed[merchantKey(s.Name)] {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-SU12",
			Page:     smart.PageSubscriptions,
			Key:      "SMART-SU12:" + strings.ToLower(s.Name),
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.su12.title", "%s isn't assigned to anyone", s.Name).
			WithDetail("smart.su12.detail", "%s (%s) isn't attributed to a household member. Assign it so everyone's share is clear.", s.Name, in.money(s.Amount, s.Currency)).
			WithAmount(mny(s.Amount, s.Currency)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/subscriptions"}.
				WithLabel("smart.su12.action", "Review subscriptions")))
	}
	return out
}

// merchantKey normalizes a merchant name to the form both merchant indexes key
// on — the single definition of "the same merchant" for these two engines.
func merchantKey(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// categoriesByMerchant maps each merchant to the category of its most recent
// categorized transaction.
//
// It is built in ONE pass over the ledger. The per-merchant question it answers
// used to be asked with a full re-scan per subscription, each row re-normalized
// every time — for a household with 27 detected subscriptions over a 3.2k-row
// history that is ~87,000 redundant string allocations to learn 27 facts.
func categoriesByMerchant(txns []domain.Transaction) map[string]string {
	type latest struct {
		date time.Time
		cat  string
	}
	seen := map[string]latest{}
	for _, t := range txns {
		if t.CategoryID == "" {
			continue
		}
		k := merchantKey(txnLabel(t))
		if cur, ok := seen[k]; !ok || t.Date.After(cur.date) {
			seen[k] = latest{date: t.Date, cat: t.CategoryID}
		}
	}
	out := make(map[string]string, len(seen))
	for k, v := range seen {
		out[k] = v.cat
	}
	return out
}

// merchantsWithMember reports, per merchant, whether any of its transactions
// carries a member attribution — the same one-pass treatment as
// categoriesByMerchant.
func merchantsWithMember(txns []domain.Transaction) map[string]bool {
	out := map[string]bool{}
	for _, t := range txns {
		if t.IsUnassigned() {
			continue
		}
		out[merchantKey(txnLabel(t))] = true
	}
	return out
}

const su9RenewalWindow = 7 // remind this many days before a renewal

// SMART-SU9 — Renewal-timed reminder automation. For a subscription renewing
// soon, offers a one-tap "should I keep this?" to-do a few days ahead.
func su9RenewalReminders(in Input) []smart.Insight {
	subs, err := realSubs(in)
	if err != nil {
		return nil
	}
	var out []smart.Insight
	for _, s := range subs {
		days := int(s.NextRenewal.Sub(in.Now).Hours() / 24)
		if days < 0 || days > su9RenewalWindow {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-SU9",
			Page:     smart.PageSubscriptions,
			Key:      "SMART-SU9:" + strings.ToLower(s.Name) + ":" + s.NextRenewal.Format("2006-01-02"),
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.su9.title", "%s renews %s", s.Name, s.NextRenewal.Format("Jan 2")).
			WithDetail("smart.su9.detail", "%s (%s) renews on %s. Decide whether to keep it before it charges again.", s.Name, in.money(s.Amount, s.Currency), s.NextRenewal.Format("Jan 2")).
			WithAmount(mny(s.Amount, s.Currency)).
			WithAction(smart.Action{Kind: smart.ActionCreateTask, TaskTitle: "Keep " + s.Name + "? Renews " + s.NextRenewal.Format("Jan 2"),
				TaskNotes: s.Name + " renews " + s.NextRenewal.Format("Jan 2") + " for " + in.money(s.Amount, s.Currency) + "."}.
				WithLabel("smart.su9.action", "Add a to-do")))
	}
	return out
}

// SMART-SU6 — Per-subscription cost-creep history. Surfaces how much a
// subscription's price has crept up over time, making silent walk-ups visible.
func su6CostCreep(in Input) []smart.Insight {
	changes, err := subscriptions.DetectPriceChanges(postedTransactions(in), in.Rates, recurringMinCount)
	if err != nil {
		return nil
	}
	var out []smart.Insight
	for _, c := range changes {
		if !c.Increased() || c.PercentChange < priceMinIncrease {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-SU6",
			Page:     smart.PageSubscriptions,
			Key:      "SMART-SU6:" + strings.ToLower(strings.TrimSpace(c.Name)),
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.su6.title", "%s costs %s%% more than before", c.Name, itoa64(int64(c.PercentChange))).
			WithDetail("smart.su6.detail", "%s has crept from %s to %s — a silent price walk-up worth noticing.", c.Name, in.money(c.OldAmount, in.Base), in.money(c.NewAmount, in.Base)).
			// The walk-up is what reversing it is worth, every month (WF-SM3).
			WithMonthlyAmount(mny(c.Delta, in.Base)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/subscriptions"}.
				WithLabel("smart.su6.action", "Review subscriptions")))
	}
	return out
}

// SMART-SU8 — "Forgotten since" surfacing. Ranks subscriptions whose last charge
// is overdue past their cadence, surfacing the truly out-of-mind ones.
func su8Forgotten(in Input) []smart.Insight {
	subs, err := realSubs(in)
	if err != nil {
		return nil
	}
	var out []smart.Insight
	for _, s := range subs {
		if !subscriptions.NeedsReview(s, in.Now) {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-SU8",
			Page:     smart.PageSubscriptions,
			Key:      "SMART-SU8:" + strings.ToLower(s.Name),
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.su8.title", "%s — no charge since %s", s.Name, s.Last.Format("Jan 2")).
			WithDetail("smart.su8.detail", "%s hasn't charged in a while. If it lapsed that's fine; if it's still active, it's an easy one to forget you're paying for.", s.Name).
			WithAmount(mny(s.Amount, s.Currency)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/subscriptions"}.
				WithLabel("smart.su8.action", "Review subscriptions")))
	}
	return out
}

const (
	zombieMinCount   = 6     // a charge running this many periods is well-established
	zombieMaxMonthly = 10_00 // … but small ($10/mo) — easy to forget
)

// SMART-SU11 — Zombie-charge detection. Flags small, long-running recurring
// charges that are easy to forget and worth a periodic "still using it?" check.
func su11Zombie(in Input) []smart.Insight {
	subs, err := realSubs(in)
	if err != nil {
		return nil
	}
	var out []smart.Insight
	for _, s := range subs {
		if s.Count < zombieMinCount || s.MonthlyAmount() > zombieMaxMonthly {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-SU11",
			Page:     smart.PageSubscriptions,
			Key:      "SMART-SU11:" + strings.ToLower(s.Name),
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.su11.title", "%s has quietly charged for %s", s.Name, plural(int64(s.Count), "period")).
			WithDetail("smart.su11.detail", "A small recurring charge (%s) that's been running a long time — easy to forget. Worth a check that you still use it.", in.money(s.Amount, s.Currency)).
			WithAmount(mny(s.Amount, s.Currency)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/subscriptions"}.
				WithLabel("smart.su11.action", "Review subscriptions")))
	}
	return out
}

const (
	trialMaxIntro    = 1_00 // a charge at or below this counts as a $0/intro trial
	trialMinReal     = 3_00 // the first real charge must be at least this
	trialRecentDays  = 35   // only warn about a conversion this recent
	trialLookbackDay = 120  // a trial charge must be within this far back of the real one
)

// SMART-SU3 — Free-trial → paid conversion watch. Detects a merchant's first
// real charge following a $0/intro amount and warns at conversion.
func su3TrialConversion(in Input) []smart.Insight {
	// Group non-transfer expenses by merchant label.
	type charge struct {
		date   time.Time
		amount int64 // base minor, magnitude
	}
	byMerchant := map[string][]charge{}
	unknown := map[string]bool{} // with a price that has no exchange rate, which is not a free one
	for _, t := range in.Transactions {
		if t.IsTransfer() || !t.Amount.IsNegative() {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(txnLabel(t)))
		if name == "" {
			continue
		}
		base, ok := in.inBase(t.Amount.Amount, t.Amount.Currency)
		if !ok {
			unknown[name] = true
		}
		byMerchant[name] = append(byMerchant[name], charge{date: t.Date, amount: abs64(base)})
	}
	recentCut := in.Now.AddDate(0, 0, -trialRecentDays)
	var out []smart.Insight
	for name, charges := range byMerchant {
		if unknown[name] {
			continue
		}
		sort.Slice(charges, func(i, j int) bool { return charges[i].date.Before(charges[j].date) })
		// Find a recent first real charge preceded by an intro/$0 charge.
		for i, c := range charges {
			if c.amount < trialMinReal || c.date.Before(recentCut) || c.date.After(in.Now) {
				continue
			}
			// Is there an earlier intro charge within the lookback window?
			introOK := false
			for j := 0; j < i; j++ {
				if charges[j].amount <= trialMaxIntro && !charges[j].date.Before(c.date.AddDate(0, 0, -trialLookbackDay)) {
					introOK = true
					break
				}
			}
			if !introOK {
				continue
			}
			label := displayMerchant(in, name)
			out = append(out, smart.Insight{
				Feature:  "SMART-SU3",
				Page:     smart.PageSubscriptions,
				Key:      "SMART-SU3:" + name + ":" + c.date.Format("2006-01-02"),
				Severity: smart.SeverityWarn,
			}.
				WithTitle("smart.su3.title", "%s just converted to a paid charge", label).
				WithDetail("smart.su3.detail", "After a free or intro period, %s posted its first real charge of %s on %s — cancel now if you're not using it.", label, in.money(c.amount, in.Base), c.date.Format("Jan 2")).
				WithAmount(mny(c.amount, in.Base)).
				WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/subscriptions"}.
					WithLabel("smart.su3.action", "Review subscriptions")))
			break // one conversion warning per merchant
		}
	}
	return out
}

// displayMerchant recovers a nicer-cased merchant label from the original
// transactions for a lowercased key, falling back to the key.
func displayMerchant(in Input, lowerName string) string {
	for _, t := range in.Transactions {
		if strings.ToLower(strings.TrimSpace(txnLabel(t))) == lowerName {
			if l := txnLabel(t); l != "" {
				return l
			}
		}
	}
	return lowerName
}

const (
	cancelHighSharePct = 20    // a sub at this share of the recurring total is "big"
	annualPlanDiscount = 16    // typical % saving for paying a sub annually
	su4MinAnnual       = 60_00 // only suggest annual switch above $60/yr
)

// SMART-SU1 — Cancel-candidate recommendations. Combines staleness, recent price
// rises, and a high share of recurring spend into a ranked "consider cutting"
// shortlist with the yearly saving.
func su1CancelCandidates(in Input) []smart.Insight {
	subs, err := realSubs(in)
	if err != nil || len(subs) == 0 {
		return nil
	}
	total := subscriptions.MonthlyTotal(subs)
	hiked := increasedNames(in)
	var out []smart.Insight
	for _, s := range subs {
		var reasons []string
		if subscriptions.NeedsReview(s, in.Now) {
			reasons = append(reasons, "no charge in a while")
		}
		if hiked[strings.ToLower(strings.TrimSpace(s.Name))] {
			reasons = append(reasons, "the price went up recently")
		}
		if total > 0 && s.MonthlyAmount()*100 >= int64(cancelHighSharePct)*total {
			reasons = append(reasons, "it's a big share of your subscriptions")
		}
		if len(reasons) == 0 {
			continue
		}
		annual := s.AnnualAmount()
		out = append(out, smart.Insight{
			Feature:  "SMART-SU1",
			Page:     smart.PageSubscriptions,
			Key:      "SMART-SU1:" + strings.ToLower(s.Name),
			Severity: smart.SeverityNudge,
		}.
			WithTitle("smart.su1.title", "Consider cutting %s — save %s/yr", s.Name, in.money(annual, s.Currency)).
			WithDetail("smart.su1.detail", "%s stands out because %s.", s.Name, joinReasons(reasons)).
			WithAmount(mny(annual, s.Currency)).
			WithAction(smart.Action{
				Kind:             smart.ActionCancelSubscription,
				SubscriptionName: s.Name,
			}.
				WithLabel("smart.su1.action", "Cancel %s", s.Name)))
	}
	return out
}

// SMART-SU4 — Annual-vs-monthly savings finder. For monthly subscriptions, flags
// the typical saving of switching to an annual plan.
func su4AnnualSavings(in Input) []smart.Insight {
	subs, err := realSubs(in)
	if err != nil {
		return nil
	}
	var out []smart.Insight
	for _, s := range subs {
		if s.Cadence != subscriptions.CadenceMonthly {
			continue
		}
		annual := s.AnnualAmount()
		if annual < su4MinAnnual {
			continue
		}
		saving := annual * annualPlanDiscount / 100
		out = append(out, smart.Insight{
			Feature:  "SMART-SU4",
			Page:     smart.PageSubscriptions,
			Key:      "SMART-SU4:" + strings.ToLower(s.Name),
			Severity: smart.SeverityNudge,
		}.
			WithTitle("smart.su4.title", "Pay %s annually to save %s/yr", s.Name, in.money(saving, s.Currency)).
			WithDetail("smart.su4.detail", "%s costs about %s/yr monthly; many services are roughly two months cheaper on an annual plan.", s.Name, in.money(annual, s.Currency)).
			WithAmount(mny(saving, s.Currency)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/subscriptions"}.
				WithLabel("smart.su4.action", "Review subscriptions")))
	}
	return out
}

// SMART-SU14 — Cancellation-saved tally. A running scoreboard of how many
// subscriptions the user has cancelled, for positive reinforcement.
func su14CancellationTally(in Input) []smart.Insight {
	n := len(in.Subscriptions)
	if n == 0 {
		return nil
	}
	ins := smart.Insight{
		Feature:  "SMART-SU14",
		Page:     smart.PageSubscriptions,
		Key:      "SMART-SU14:tally",
		Severity: smart.SeverityInfo,
	}.
		WithTitle("smart.su14.title", "You've cancelled %s", plural(int64(n), "subscription")).
		WithDetail("smart.su14.detail", "Nice work trimming recurring costs — every cancellation keeps paying off each month.")
	return []smart.Insight{ins}
}

// --- subscription-engine helpers -----------------------------------------

// increasedNames returns the set of subscription names (lowercased) that have had
// a recent price increase, for the cancel-candidate signal.
func increasedNames(in Input) map[string]bool {
	out := map[string]bool{}
	changes, err := subscriptions.DetectPriceChanges(postedTransactions(in), in.Rates, recurringMinCount)
	if err != nil {
		return out
	}
	for _, c := range changes {
		if c.Increased() {
			out[strings.ToLower(strings.TrimSpace(c.Name))] = true
		}
	}
	return out
}

// joinReasons joins reason phrases into a natural-language clause.
func joinReasons(rs []string) string {
	switch len(rs) {
	case 0:
		return ""
	case 1:
		return rs[0]
	case 2:
		return rs[0] + " and " + rs[1]
	default:
		return strings.Join(rs[:len(rs)-1], ", ") + ", and " + rs[len(rs)-1]
	}
}
