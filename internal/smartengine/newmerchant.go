// SPDX-License-Identifier: MIT

package smartengine

import (
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smart"
)

func init() {
	register("SMART-T19", t19NewMerchant)
	register("SMART-T20", t20NewSubscription)
}

const (
	// newMerchantRecentDays bounds how recently a merchant's first-ever charge
	// must have posted to be worth surfacing — an old merchant that happens to
	// have one historical charge is not news.
	newMerchantRecentDays = 30

	// newSubMinGap / newSubMaxGap bracket the spacing between the first two
	// charges that reads as a monthly subscription forming (a second charge
	// roughly a month after the first).
	newSubMinGap = 25
	newSubMaxGap = 35
	// newSubRecentDays bounds how recently the second charge must have posted so
	// the "new subscription" nudge is timely, not a retrospective note.
	newSubRecentDays = 40
	// newSubAmountTolBps is the band around the first charge within which the
	// second charge counts as "similar" — 20% (2000 basis points) absorbs the
	// tax/tier variation typical of a real subscription's first two bills.
	newSubAmountTolBps = 2000
)

// merchantCharge is one resolved expense used by the new-merchant detectors.
type merchantCharge struct {
	id    string
	date  time.Time
	paid  money.Money // positive, in the currency of the transaction
	shown money.Money // the same in the base currency, or as it was paid without an exchange rate
}

// resolvedCharges groups a resolver's non-transfer expenses by the clean
// (alias-resolved) merchant name, each merchant's charges sorted ascending by
// date. Merchants that resolve to an empty name are skipped. The map key is the
// lower-cased resolved name (dismissal identity); labels carries the display
// casing.
func resolvedCharges(in Input) (charges map[string][]merchantCharge, labels map[string]string) {
	r := in.payeeResolver()
	charges = map[string][]merchantCharge{}
	labels = map[string]string{}
	// A ledger repeats a few hundred payees across thousands of rows, and
	// resolving one is a pure function of its label, so each label resolves once.
	type resolvedName struct{ disp, key string }
	resolved := map[string]resolvedName{}
	for _, t := range in.Transactions {
		if t.IsTransfer() || !t.Amount.IsNegative() {
			continue
		}
		label := txnLabel(t)
		name, seen := resolved[label]
		if !seen {
			disp := strings.TrimSpace(r.Resolve(label))
			name = resolvedName{disp: disp, key: strings.ToLower(disp)}
			resolved[label] = name
		}
		disp, key := name.disp, name.key
		if disp == "" {
			continue
		}
		charge := merchantCharge{id: t.ID, date: t.Date, paid: mny(abs64(t.Amount.Amount), t.Amount.Currency)}
		charge.shown = charge.paid
		if base, ok := in.inBase(charge.paid.Amount, charge.paid.Currency); ok {
			charge.shown = in.baseMoney(base)
		}
		charges[key] = append(charges[key], charge)
		labels[key] = disp
	}
	for k := range charges {
		sort.Slice(charges[k], func(i, j int) bool { return charges[k][i].date.Before(charges[k][j].date) })
	}
	return charges, labels
}

// SMART-T19 — New-merchant awareness. Flags the first-ever charge at a resolved
// merchant when it posted recently: a fraud/awareness signal ("first time you've
// paid X"). Keyed on the clean merchant name so processor noise doesn't split one
// merchant into many false positives, and so dismissing one new merchant never
// silences a genuinely different one.
func t19NewMerchant(in Input) []smart.Insight {
	charges, labels := resolvedCharges(in)
	recentCut := in.Now.AddDate(0, 0, -newMerchantRecentDays)
	var out []smart.Insight
	for key, cs := range charges {
		first := cs[0] // earliest — the first-ever charge, by construction
		if first.date.Before(recentCut) || first.date.After(in.Now) {
			continue
		}
		label := labels[key]
		out = append(out, smart.Insight{
			Feature:  "SMART-T19",
			Page:     smart.PageTransactions,
			Key:      "SMART-T19:" + key,
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.t19.title", "First time you've paid %s", label).
			WithDetail("smart.t19.detail", "This %s charge of %s is the first time %s appears in your history. If you recognise it, all good — if not, it's worth a second look.", first.date.Format("Jan 2"), in.amount(first.shown), label).
			WithAmount(first.shown).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/transactions"}.
				WithLabel("smart.t19.action", "View transactions")))
	}
	return out
}

// NewSubscription is a merchant with two similar charges about a month apart, and no others.
type NewSubscription struct {
	Key, Name     string // Key is the clean merchant name in small letters
	First, Second time.Time
	// Paid is the second charge as it was paid, above zero, and Shown the same in the base currency,
	// or as it was paid without an exchange rate.
	Paid, Shown money.Money
	LastTxnID   string
}

// NewSubscriptions finds merchants that look like a subscription forming: exactly two charges of a
// similar amount, the second one recent, with no recurring already tracking them. An established
// subscription is already familiar and is not listed. They are sorted by Key.
func NewSubscriptions(in Input) []NewSubscription {
	charges, labels := resolvedCharges(in)
	tracked := trackedRecurringLabels(in.Recurring)
	recentCut := in.Now.AddDate(0, 0, -newSubRecentDays)
	var out []NewSubscription
	for key, cs := range charges {
		if len(cs) != 2 || tracked[key] {
			continue
		}
		first, second := cs[0], cs[1]
		if second.date.Before(recentCut) || second.date.After(in.Now) {
			continue
		}
		gap := int(second.date.Sub(first.date).Hours() / 24)
		if gap < newSubMinGap || gap > newSubMaxGap {
			continue
		}
		if first.shown.Currency != second.shown.Currency || !similarAmount(first.shown.Amount, second.shown.Amount) {
			continue
		}
		out = append(out, NewSubscription{Key: key, Name: labels[key], First: first.date, Second: second.date, Paid: second.paid, Shown: second.shown, LastTxnID: second.id})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// SMART-T20 — New-subscription detection. Offers a one-tap "track as recurring" for each of
// NewSubscriptions that pre-fills a monthly recurring entry. Keyed on the clean merchant name for
// stable dismissal.
func t20NewSubscription(in Input) []smart.Insight {
	var out []smart.Insight
	for _, s := range NewSubscriptions(in) {
		out = append(out, smart.Insight{
			Feature:  "SMART-T20",
			Page:     smart.PageTransactions,
			Key:      "SMART-T20:" + s.Key,
			Severity: smart.SeverityNudge,
		}.
			WithTitle("smart.t20.title", "%s looks like a new subscription", s.Name).
			WithDetail("smart.t20.detail", "%s has charged %s twice, about a month apart (%s and %s). Track it as a recurring charge so it shows up in your plan.", s.Name, in.amount(s.Shown), s.First.Format("Jan 2"), s.Second.Format("Jan 2")).
			WithAmount(s.Shown).
			WithAction(smart.Action{
				Kind:              smart.ActionCreateRecurring,
				RecurringLabel:    s.Name,
				RecurringAmount:   -s.Paid.Amount, // expense (negative), native currency
				RecurringCurrency: s.Paid.Currency,
				RecurringCadence:  string(domain.CadenceMonthly),
			}.
				WithLabel("smart.t20.action", "Track as recurring")))
	}
	return out
}

// trackedRecurringLabels returns the set of lower-cased recurring labels, so the
// new-subscription detector doesn't re-offer a merchant already being tracked.
func trackedRecurringLabels(rs []domain.Recurring) map[string]bool {
	out := make(map[string]bool, len(rs))
	for _, r := range rs {
		if l := strings.ToLower(strings.TrimSpace(r.Label)); l != "" {
			out[l] = true
		}
	}
	return out
}

// similarAmount reports whether two base-minor magnitudes are within
// newSubAmountTolBps of each other (measured against the larger, so the band is
// symmetric).
func similarAmount(a, b int64) bool {
	if a == 0 || b == 0 {
		return false
	}
	hi, lo := a, b
	if lo > hi {
		hi, lo = lo, hi
	}
	return (hi-lo)*10000 <= hi*newSubAmountTolBps
}
