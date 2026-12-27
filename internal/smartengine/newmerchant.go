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
	id   string
	date time.Time
	paid money.Money // positive, in the currency of the transaction
}

func (c merchantCharge) shown(in Input) money.Money {
	if base, ok := in.inBase(c.paid.Amount, c.paid.Currency); ok {
		return in.baseMoney(base)
	}
	return c.paid
}

type resolvedName struct{ disp, key string }

// resolveExpense returns the clean display name and lower-case key for a transaction label,
// caching each distinct raw label once.
func resolveExpense(r interface{ Resolve(string) string }, cache map[string]resolvedName, t domain.Transaction) resolvedName {
	label := txnLabel(t)
	if name, seen := cache[label]; seen {
		return name
	}
	disp := strings.TrimSpace(r.Resolve(label))
	name := resolvedName{disp: disp, key: strings.ToLower(disp)}
	cache[label] = name
	return name
}

// SMART-T19 — New-merchant awareness. Flags the first-ever charge at a resolved
// merchant when it posted recently: a fraud/awareness signal ("first time you've
// paid X"). Keyed on the clean merchant name so processor noise doesn't split one
// merchant into many false positives, and so dismissing one new merchant never
// silences a genuinely different one.
func t19NewMerchant(in Input) []smart.Insight {
	type earliest struct {
		charge merchantCharge
		disp   string
	}
	r := in.payeeResolver()
	resolved := map[string]resolvedName{}
	firstBy := map[string]earliest{}
	for i := range in.Transactions {
		t := in.Transactions[i]
		if t.IsTransfer() || !t.Amount.IsNegative() {
			continue
		}
		name := resolveExpense(r, resolved, t)
		if name.disp == "" {
			continue
		}
		cur, ok := firstBy[name.key]
		if !ok || t.Date.Before(cur.charge.date) {
			cur.charge = merchantCharge{id: t.ID, date: t.Date, paid: mny(abs64(t.Amount.Amount), t.Amount.Currency)}
		}
		cur.disp = name.disp
		firstBy[name.key] = cur
	}
	recentCut := in.Now.AddDate(0, 0, -newMerchantRecentDays)
	var out []smart.Insight
	for key, entry := range firstBy {
		first := entry.charge
		if first.date.Before(recentCut) || first.date.After(in.Now) {
			continue
		}
		shown := first.shown(in)
		out = append(out, smart.Insight{
			Feature:  "SMART-T19",
			Page:     smart.PageTransactions,
			Key:      "SMART-T19:" + key,
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.t19.title", "First time you've paid %s", entry.disp).
			WithDetail("smart.t19.detail", "This %s charge of %s is the first time %s appears in your history. If you recognise it, all good — if not, it's worth a second look.", first.date.Format("Jan 2"), in.amount(shown), entry.disp).
			WithAmount(shown).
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
	type subPair struct {
		count         int
		first, second merchantCharge
		disp          string
	}
	r := in.payeeResolver()
	resolved := map[string]resolvedName{}
	byMerchant := map[string]subPair{}
	for i := range in.Transactions {
		t := in.Transactions[i]
		if t.IsTransfer() || !t.Amount.IsNegative() {
			continue
		}
		name := resolveExpense(r, resolved, t)
		if name.disp == "" {
			continue
		}
		p := byMerchant[name.key]
		p.disp = name.disp
		switch p.count {
		case 0:
			p.first = merchantCharge{id: t.ID, date: t.Date, paid: mny(abs64(t.Amount.Amount), t.Amount.Currency)}
			p.count = 1
		case 1:
			p.second = merchantCharge{id: t.ID, date: t.Date, paid: mny(abs64(t.Amount.Amount), t.Amount.Currency)}
			p.count = 2
		default:
			if p.count == 2 {
				p.count = 3
			}
		}
		byMerchant[name.key] = p
	}
	tracked := trackedRecurringLabels(in.Recurring)
	recentCut := in.Now.AddDate(0, 0, -newSubRecentDays)
	var out []NewSubscription
	for key, p := range byMerchant {
		if p.count != 2 || tracked[key] {
			continue
		}
		first, second := p.first, p.second
		if first.date.After(second.date) {
			first, second = second, first
		}
		if second.date.Before(recentCut) || second.date.After(in.Now) {
			continue
		}
		gap := int(second.date.Sub(first.date).Hours() / 24)
		if gap < newSubMinGap || gap > newSubMaxGap {
			continue
		}
		firstShown, secondShown := first.shown(in), second.shown(in)
		if firstShown.Currency != secondShown.Currency || !similarAmount(firstShown.Amount, secondShown.Amount) {
			continue
		}
		out = append(out, NewSubscription{Key: key, Name: p.disp, First: first.date, Second: second.date, Paid: second.paid, Shown: secondShown, LastTxnID: second.id})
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
