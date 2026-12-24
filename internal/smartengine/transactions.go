// SPDX-License-Identifier: MIT

package smartengine

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/subscriptions"
)

// mny is a short constructor for a money.Money in a given (possibly non-base)
// currency, used where an engine quotes a transaction in its native currency.
func mny(minor int64, cur string) money.Money { return money.New(minor, cur) }

func init() {
	register("SMART-T2", t2Duplicates)
	register("SMART-T4", t4BulkEdit)
	register("SMART-T7", t7MissingTxn)
	register("SMART-T11", t11Timeline)
	register("SMART-T13", t13RefundMatch)
}

const t4MinTxns = 3 // need this many same-merchant entries to suggest unifying

// SMART-T4 — Bulk-edit suggestions. Finds a merchant whose transactions are split
// across different categories and suggests unifying them in one pass.
func t4BulkEdit(in Input) []smart.Insight {
	byMerchant := map[string]map[string]int{}
	counts := map[string]int{}
	labels := map[string]string{}
	for _, t := range in.Transactions {
		if t.IsTransfer() || t.CategoryID == "" {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(txnLabel(t)))
		if key == "" {
			continue
		}
		if byMerchant[key] == nil {
			byMerchant[key] = map[string]int{}
		}
		byMerchant[key][t.CategoryID]++
		counts[key]++
		labels[key] = txnLabel(t)
	}
	var out []smart.Insight
	for key, cats := range byMerchant {
		if len(cats) < 2 || counts[key] < t4MinTxns {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-T4",
			Page:     smart.PageTransactions,
			Key:      "SMART-T4:" + key,
			Severity: smart.SeverityNudge,
		}.
			WithTitle("smart.t4.title", "%s is split across %s", labels[key], plural(int64(len(cats)), "category")).
			WithDetail("smart.t4.detail", "%s appears in %s across %s. Standardizing the category will make reports more accurate.", labels[key], plural(int64(len(cats)), "category"), plural(int64(counts[key]), "transaction")).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/transactions"}.
				WithLabel("smart.t4.action", "Review transactions")))
	}
	return out
}

// SMART-T11 — Cash-flow timeline annotation. Surfaces a notable recent moment —
// the month's biggest single expense — as a calm informational marker.
func t11Timeline(in Input) []smart.Insight {
	curStart := dateutil.MonthStart(in.Now)
	end := in.Now.AddDate(0, 0, 1)
	var big domain.Transaction
	var bigMag int64
	for _, t := range in.Transactions {
		if t.IsTransfer() || !t.Amount.IsNegative() {
			continue
		}
		if t.Date.Before(curStart) || !t.Date.Before(end) {
			continue
		}
		mag := in.toBaseMinor(-t.Amount.Amount, t.Amount.Currency)
		if mag > bigMag {
			big, bigMag = t, mag
		}
	}
	if bigMag == 0 {
		return nil
	}
	ins := smart.Insight{
		Feature:  "SMART-T11",
		Page:     smart.PageTransactions,
		Key:      "SMART-T11:big:" + curStart.Format("2006-01") + ":" + big.ID,
		Severity: smart.SeverityInfo,
	}.
		WithTitle("smart.t11.title", "Biggest expense this month: %s", in.money(bigMag, in.Base)).
		WithDetail("smart.t11.detail", "%s on %s is your largest single expense so far this month.", txnLabel(big), big.Date.Format("Jan 2")).
		WithAmount(mny(bigMag, in.Base)).
		WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/transactions", RelatedType: "transaction", RelatedID: big.ID}.
			WithLabel("smart.t11.action", "View transaction"))
	return []smart.Insight{ins}
}

const (
	spikeRecentDays  = 35   // shared rolling window for transaction and goal signals
	missingGraceDays = 3    // days past expected before calling a charge missing
	missingWindow    = 35   // ignore charges overdue longer than this (likely cancelled)
	refundWindowDays = 60   // a refund matches a charge within this many days back
	refundMinAmount  = 1_00 // ignore tiny refunds ($1)
)

// SMART-T2 — Smart duplicate detection. Surfaces groups of transactions that
// share a date, amount, and description — the signature of a double entry.
func t2Duplicates(in Input) []smart.Insight {
	groups := dedupe.FindDuplicates(in.Transactions)
	var out []smart.Insight
	for _, g := range groups {
		extra := len(g.IDs) - 1
		out = append(out, smart.Insight{
			Feature:  "SMART-T2",
			Page:     smart.PageTransactions,
			Key:      "SMART-T2:" + g.Date + ":" + strings.ToLower(g.Description) + ":" + itoa64(g.Amount),
			Severity: smart.SeverityWarn,
		}.
			WithTitle("smart.t2.title", "%s of %s", plural(int64(extra), "possible duplicate"), g.Description).
			WithDetail("smart.t2.detail", "%s identical entries on %s for %s — merge or remove the extras.", itoa64(int64(len(g.IDs))), g.Date, in.money(abs64(g.Amount), g.Currency)).
			WithAmount(mny(abs64(g.Amount), g.Currency)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/transactions"}.
				WithLabel("smart.t2.action", "Review transactions")))
	}
	return out
}

// SMART-T7 — Missing-transaction detection. Notices when an expected recurring
// charge is overdue and hasn't posted.
func t7MissingTxn(in Input) []smart.Insight {
	subs, err := subscriptions.Detect(in.Transactions, in.Rates, recurringMinCount)
	if err != nil {
		return nil
	}
	var out []smart.Insight
	for _, s := range subs {
		expected := s.NextRenewal
		overdue := int(in.Now.Sub(expected).Hours() / 24)
		if overdue < missingGraceDays || overdue > missingWindow {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-T7",
			Page:     smart.PageTransactions,
			Key:      "SMART-T7:" + strings.ToLower(s.Name) + ":" + expected.Format("2006-01"),
			Severity: smart.SeverityWarn,
		}.
			WithTitle("smart.t7.title", "%s hasn't posted yet", s.Name).
			WithDetail("smart.t7.detail", "%s usually charges about %s by %s, but no charge is recorded — check for a forgotten entry or a failed payment.", s.Name, in.money(s.Amount, s.Currency), expected.Format("Jan 2")).
			WithAmount(mny(s.Amount, s.Currency)).
			// RelatedID is the subscription NAME, not an id: a detected subscription
			// has no stable id (the app already links transactions to one by name via
			// Transaction.SubscriptionName), and without an entity reference the
			// finding could only ever be listed on a hub — never shown on the row of
			// the very charge it is about (SM-9).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/transactions",
				RelatedType: "subscription", RelatedID: s.Name}.
				WithLabel("smart.t7.action", "Check transactions")))
	}
	return out
}

// SMART-T13 — Refund / reversal matching. Pairs a refund (a positive entry) with
// a recent matching charge of the same merchant and magnitude.
func t13RefundMatch(in Input) []smart.Insight {
	var out []smart.Insight
	charges := newChargeIndex(in.Transactions)
	for _, r := range in.Transactions {
		if r.IsTransfer() || !r.Amount.IsPositive() {
			continue
		}
		if r.Amount.Amount < refundMinAmount {
			continue
		}
		charge, ok := charges.matching(r, refundWindowDays)
		if !ok {
			continue
		}
		out = append(out, smart.Insight{
			Feature:  "SMART-T13",
			Page:     smart.PageTransactions,
			Key:      "SMART-T13:" + r.ID,
			Severity: smart.SeverityInfo,
		}.
			WithTitle("smart.t13.title", "Refund of %s from %s", in.amount(r.Amount), txnLabel(r)).
			WithDetail("smart.t13.detail", "This %s credit looks like a refund of your %s charge — they net out, so it won't distort category totals.", r.Date.Format("Jan 2"), charge.Date.Format("Jan 2")).
			WithAmount(r.Amount).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Route: "/transactions", RelatedType: "transaction", RelatedID: r.ID}.
				WithLabel("smart.t13.action", "View transaction")))
	}
	return out
}

// --- transaction-engine helpers ------------------------------------------

// chargeIndex groups the non-transfer expenses by currency and magnitude, each
// group in ledger order, so matching a refund looks only at the charges that
// could possibly match it rather than at the whole ledger.
type chargeIndex map[chargeKey][]*domain.Transaction

// chargeKey is an expense's currency and positive magnitude.
type chargeKey struct {
	currency string
	minor    int64
}

func newChargeIndex(txns []domain.Transaction) chargeIndex {
	idx := chargeIndex{}
	for i := range txns {
		c := &txns[i]
		if c.IsTransfer() || !c.Amount.IsNegative() {
			continue
		}
		key := chargeKey{currency: c.Amount.Currency, minor: -c.Amount.Amount}
		idx[key] = append(idx[key], c)
	}
	return idx
}

// matching finds a non-transfer expense with the same merchant label and
// magnitude as the refund r, dated within windowDays before r. The earliest
// such charge in ledger order wins.
func (idx chargeIndex) matching(r domain.Transaction, windowDays int) (domain.Transaction, bool) {
	candidates := idx[chargeKey{currency: r.Amount.Currency, minor: r.Amount.Amount}]
	if len(candidates) == 0 {
		return domain.Transaction{}, false
	}
	cut := r.Date.AddDate(0, 0, -windowDays)
	want := txnLabel(r)
	for _, c := range candidates {
		if c.ID == r.ID {
			continue
		}
		if c.Date.After(r.Date) || c.Date.Before(cut) {
			continue
		}
		if !strings.EqualFold(txnLabel(*c), want) {
			continue
		}
		return *c, true
	}
	return domain.Transaction{}, false
}

// txnLabel is the display label for a transaction — its payee, else description.
func txnLabel(t domain.Transaction) string {
	if s := strings.TrimSpace(t.Payee); s != "" {
		return s
	}
	return strings.TrimSpace(t.Desc)
}

// categoryNames maps category id → display name.
func categoryNames(cats []domain.Category) map[string]string {
	m := make(map[string]string, len(cats))
	for _, c := range cats {
		m[c.ID] = c.Name
	}
	return m
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}
