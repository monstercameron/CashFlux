// SPDX-License-Identifier: MIT

// Package txnlinks is the pure logic for transaction-to-transaction links
// (domain.TxnLink): order grouping (XC1) and refund pairing (XC2).
//
// It answers three questions, each a deterministic function over transactions
// and links with no platform dependencies (unit-tested on native Go):
//
//   - Grouping: which order-group does a transaction belong to, and how does the
//     group's member sum reconcile against an entered order total.
//   - Refund netting: how much does a refund pair net, and per transaction, what
//     read-model adjustment folds the refund into the ORIGINAL purchase's period
//     without touching the ledger atoms (the single-source rule).
//   - Candidate detection: which prior purchases could a positive transaction be
//     a refund of (same payee, amount within the original, within a window).
package txnlinks

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// RefundWindowDays is how far back (in days) a refund may pair to its original
// purchase for candidate detection (XC2: within 90 days).
const RefundWindowDays = 90

// GroupOf returns the order-group link a transaction belongs to, or ok=false.
// A transaction belongs to at most one order-group (enforced on write), so the
// first match wins.
func GroupOf(txnID string, links []domain.TxnLink) (domain.TxnLink, bool) {
	for _, l := range links {
		if l.Kind == domain.TxnLinkOrderGroup && l.HasTxn(txnID) {
			return l, true
		}
	}
	return domain.TxnLink{}, false
}

// GroupsByTxn indexes every grouped transaction id to its order-group link, for
// a single-pass render of a transaction list.
func GroupsByTxn(links []domain.TxnLink) map[string]domain.TxnLink {
	out := map[string]domain.TxnLink{}
	for _, l := range links {
		if l.Kind != domain.TxnLinkOrderGroup {
			continue
		}
		for _, id := range l.TxnIDs {
			if _, exists := out[id]; !exists {
				out[id] = l
			}
		}
	}
	return out
}

// GroupMembers returns the group's member transactions in link order (skipping
// ids not present in txns). byID should map transaction id to transaction.
func GroupMembers(link domain.TxnLink, byID map[string]domain.Transaction) []domain.Transaction {
	out := make([]domain.Transaction, 0, len(link.TxnIDs))
	for _, id := range link.TxnIDs {
		if t, ok := byID[id]; ok {
			out = append(out, t)
		}
	}
	return out
}

// GroupSum totals the group's member amounts (by minor unit, in the first
// member's currency), skipping rows in a different currency and saturating on
// overflow. Amounts keep their sign, so three card charges sum to the order's
// negative total.
func GroupSum(members []domain.Transaction) money.Money {
	if len(members) == 0 {
		return money.Money{}
	}
	sum := money.Zero(members[0].Amount.Currency)
	for _, t := range members {
		if sum.Currency != "" && t.Amount.Currency != "" && !sameCurrency(sum.Currency, t.Amount.Currency) {
			continue
		}
		sum = addMinor(sum, t.Amount.Amount, sum.Currency)
	}
	return sum
}

// Reconcile compares a group's member sum against an entered order total (both
// as magnitudes) and reports the remainder left to assign, mirroring the split
// editor's Balanced / left-to-assign line. A zero enteredTotal means none was
// entered, so remainder is zero and Balanced is true (nothing to reconcile).
// Mismatched non-empty currencies never report balanced.
//
// remainder = |enteredTotal| - |sum|: positive means the members don't yet cover
// the order (money still unaccounted), negative means they overshoot it.
func Reconcile(sum, enteredTotal money.Money) (remainder money.Money, balanced bool) {
	cur := sum.Currency
	if cur == "" {
		cur = enteredTotal.Currency
	}
	if enteredTotal.Amount == 0 {
		return money.Zero(cur), true
	}
	if sum.Currency != "" && enteredTotal.Currency != "" && !sameCurrency(sum.Currency, enteredTotal.Currency) {
		return money.Zero(cur), false
	}
	rem, err := money.Sub(abs(enteredTotal.Amount), abs(sum.Amount))
	if err != nil {
		if abs(enteredTotal.Amount) > abs(sum.Amount) {
			rem = math.MaxInt64
		} else {
			rem = math.MinInt64
		}
	}
	return money.New(rem, cur), rem == 0
}

// RefundNet returns the amount a refund pair nets in the ORIGINAL purchase's
// period, as a positive magnitude in the original's currency. A non-zero
// link.Amount is the explicit (partial) netted amount; zero means "full" — net
// the refund transaction's own amount. The result is capped at both the original
// purchase's magnitude and the refund's magnitude so a refund can never flip the
// purchase into income or the refund negative. Non-expense originals and
// non-income refunds net zero.
//
// original and refund are the pair's two transactions (link.TxnIDs[0] and [1]).
func RefundNet(link domain.TxnLink, original, refund domain.Transaction) money.Money {
	cur := original.Amount.Currency
	if !original.IsExpense() || !refund.IsIncome() {
		return money.Zero(cur)
	}
	if !sameCurrency(original.Amount.Currency, refund.Amount.Currency) ||
		(link.Amount.Amount != 0 && !sameCurrency(link.Amount.Currency, cur)) {
		return money.Zero(cur)
	}
	n := abs(link.Amount.Amount)
	refCap := abs(refund.Amount.Amount)
	if n == 0 || n > refCap {
		n = refCap
	}
	if cap := abs(original.Amount.Amount); n > cap {
		n = cap
	}
	return money.New(n, cur)
}

// NetAdjustments returns the per-transaction read-model adjustment for refund
// pairs: a signed amount to ADD to a transaction's own amount so budgets and
// reports see the refund netted in the ORIGINAL purchase's month, while the
// ledger atoms stay untouched (single-source rule).
//
// For each refund pair the original purchase (negative expense) gains +net
// (its magnitude shrinks toward zero — net spend in its own month) and the
// refund transaction (positive) gains -net (it zeroes out in its month, so no
// phantom income and no phantom negative). Cumulative netting per original and
// per refund is capped so multiple links can never flip a purchase into income
// or a refund negative. Order-group links contribute nothing: grouping is
// presentation only and changes no totals.
//
// A link where either transaction is excluded from reports or is a balance
// checkpoint is skipped so a hidden refund never lowers a purchase and a hidden
// purchase never swallows a counted refund.
//
// The map only contains transactions that are actually adjusted. Callers apply
// it via NetTransactions (or read it directly for explainability).
func NetAdjustments(txns []domain.Transaction, links []domain.TxnLink) map[string]money.Money {
	return NetAdjustmentsAsOf(txns, links, time.Time{})
}

// NetAdjustmentsAsOf is NetAdjustments evaluated on a calendar day. When today
// is non-zero, a linked refund dated after today does not lower its purchase
// until the refund's own day.
func NetAdjustmentsAsOf(txns []domain.Transaction, links []domain.TxnLink, today time.Time) map[string]money.Money {
	byID := make(map[string]domain.Transaction, len(txns))
	for _, t := range txns {
		byID[t.ID] = t
	}
	var todayDay time.Time
	if !today.IsZero() {
		todayDay = dateutil.CalendarDayUTC(today)
	}
	out := map[string]money.Money{}
	origUsed := map[string]int64{}
	refUsed := map[string]int64{}
	for _, l := range links {
		if l.Kind != domain.TxnLinkRefundPair || len(l.TxnIDs) != 2 {
			continue
		}
		original, ok := byID[l.TxnIDs[0]]
		if !ok {
			continue
		}
		refund, ok := byID[l.TxnIDs[1]]
		if !ok {
			continue
		}
		if !refundPairCounts(original, refund, todayDay) {
			continue
		}
		// A malformed or legacy cross-currency pair has no safe implicit FX
		// policy. Ignore it rather than adding minor units from different
		// currencies to either transaction.
		if !sameCurrency(original.Amount.Currency, refund.Amount.Currency) {
			continue
		}
		net := RefundNet(l, original, refund)
		if net.Amount == 0 {
			continue
		}
		remOrig := abs(original.Amount.Amount) - origUsed[original.ID]
		remRef := abs(refund.Amount.Amount) - refUsed[refund.ID]
		amt := min(net.Amount, min(remOrig, remRef))
		if amt <= 0 {
			continue
		}
		origUsed[original.ID] += amt
		refUsed[refund.ID] += amt
		out[original.ID] = addMinor(out[original.ID], amt, net.Currency)
		out[refund.ID] = addMinor(out[refund.ID], -amt, refund.Amount.Currency)
	}
	return out
}

// refundPairCounts reports whether a refund link takes effect on todayDay.
// Neither side may be excluded from reports or a balance checkpoint, and a
// refund dated after todayDay does not lower its purchase yet.
func refundPairCounts(original, refund domain.Transaction, todayDay time.Time) bool {
	if !original.CountsInReports() || original.IsBalanceCheckpoint() ||
		!refund.CountsInReports() || refund.IsBalanceCheckpoint() {
		return false
	}
	return todayDay.IsZero() || !dateutil.CalendarDayUTC(refund.Date).After(todayDay)
}

// NetTransactions returns a copy of txns with refund-pair netting folded into
// each affected transaction's amount (and proportionally into its Splits when
// present so Σ(Splits) == Amount holds), for read-model consumers (budgets and
// reports). The input slice and its transactions are never mutated. This is the
// single adapter both budgeting/netting.go and reports/netting.go call.
func NetTransactions(txns []domain.Transaction, links []domain.TxnLink) []domain.Transaction {
	return NetTransactionsAsOf(txns, links, time.Time{})
}

// NetTransactionsAsOf is NetTransactions evaluated on a calendar day. When
// today is non-zero, linked refunds dated after today are not folded in.
func NetTransactionsAsOf(txns []domain.Transaction, links []domain.TxnLink, today time.Time) []domain.Transaction {
	out := make([]domain.Transaction, len(txns))
	copy(out, txns)
	adj := NetAdjustmentsAsOf(txns, links, today)
	if len(adj) == 0 {
		return out
	}
	for i := range out {
		a, ok := adj[out[i].ID]
		if !ok {
			continue
		}
		origAmt := out[i].Amount.Amount
		out[i].Amount = addMinor(out[i].Amount, a.Amount, out[i].Amount.Currency)
		if a.IsNegative() {
			out[i].MoneyBack = false
		}
		if len(out[i].Splits) > 0 {
			out[i].Splits = scaleSplits(out[i].Splits, origAmt, out[i].Amount.Amount)
		}
	}
	return out
}

// WithAmount returns an entry with another amount. A split stays, and its lines share the new amount in the
// proportions that they had, to the cent, as money.Allocate does it. Whatever gives an entry that is stored a new
// amount goes by this. When the lines came to nothing, nobody knows their proportions any more, and they get equal
// parts.
func WithAmount(t domain.Transaction, amount money.Money) (domain.Transaction, error) {
	t.Amount = amount
	if !t.HasSplits() {
		return t, nil
	}
	total, err := domain.SplitsTotalChecked(t.Splits)
	if err != nil {
		return t, fmt.Errorf("txnlinks: the lines of a split: %w", err)
	}
	if total.Amount != 0 || amount.Amount == 0 {
		t.Splits = scaleSplits(t.Splits, total.Amount, amount.Amount)
		return t, nil
	}
	parts, err := money.Allocate(amount.Amount, slices.Repeat([]int64{1}, len(t.Splits)))
	if err != nil {
		return t, fmt.Errorf("txnlinks: divide a split: %w", err)
	}
	t.Splits = slices.Clone(t.Splits)
	for i, part := range parts {
		t.Splits[i].Amount = money.New(part, amount.Currency)
	}
	return t, nil
}

// ScaleSplits scales a transaction's split lines proportionally from oldTotal to
// newTotal (largest-remainder apportionment) so Σ(Splits) == newTotal holds
// after refund netting (#142). The input slice is never mutated.
func ScaleSplits(splits []domain.CategorySplit, oldTotal, newTotal int64) []domain.CategorySplit {
	return scaleSplits(splits, oldTotal, newTotal)
}

// scaleSplits scales a transaction's split lines proportionally from oldTotal to
// newTotal (largest-remainder apportionment) so Σ(Splits) == newTotal holds
// after refund netting. The input slice is never mutated.
func scaleSplits(splits []domain.CategorySplit, oldTotal, newTotal int64) []domain.CategorySplit {
	out := make([]domain.CategorySplit, len(splits))
	copy(out, splits)
	if len(out) == 0 {
		return out
	}
	if oldTotal == 0 || newTotal == 0 {
		for i := range out {
			out[i].Amount.Amount = 0
		}
		return out
	}
	bigOld := big.NewInt(oldTotal)
	bigDen := new(big.Int).Abs(bigOld)
	bigNew := big.NewInt(newTotal)
	type remEntry struct {
		idx int
		rem *big.Int
	}
	rems := make([]remEntry, len(out))
	sum := new(big.Int)
	for i, s := range out {
		num := new(big.Int).Mul(big.NewInt(s.Amount.Amount), bigNew)
		if oldTotal < 0 {
			num.Neg(num)
		}
		quo, rem := new(big.Int).QuoRem(num, bigDen, new(big.Int))
		out[i].Amount.Amount = quo.Int64()
		sum.Add(sum, quo)
		rems[i] = remEntry{idx: i, rem: rem}
	}
	diffBig := new(big.Int).Sub(bigNew, sum)
	if diffBig.Sign() != 0 {
		step := int64(1)
		if diffBig.Sign() > 0 {
			sort.SliceStable(rems, func(i, j int) bool {
				return rems[i].rem.Cmp(rems[j].rem) > 0
			})
		} else {
			step = -1
			diffBig.Neg(diffBig)
			sort.SliceStable(rems, func(i, j int) bool {
				return rems[i].rem.Cmp(rems[j].rem) < 0
			})
		}
		limit := len(rems)
		if diffBig.IsInt64() && diffBig.Int64() < int64(limit) {
			limit = int(diffBig.Int64())
		}
		for i := 0; i < limit; i++ {
			out[rems[i].idx].Amount.Amount += step
		}
	}
	return out
}

// RemainingRefundable returns how much of orig has already been refunded by
// existing TxnLinkRefundPair links and how much remains refundable (#131).
// Non-expense transactions cannot be refunded and return (0, 0).
func RemainingRefundable(orig domain.Transaction, txns []domain.Transaction, links []domain.TxnLink) (refundedMinor, remainingMinor int64) {
	if !orig.IsExpense() {
		return 0, 0
	}
	byID := make(map[string]domain.Transaction, len(txns)+1)
	for _, t := range txns {
		byID[t.ID] = t
	}
	byID[orig.ID] = orig
	origUsed := map[string]int64{}
	refUsed := map[string]int64{}
	for _, l := range links {
		if l.Kind != domain.TxnLinkRefundPair || len(l.TxnIDs) != 2 {
			continue
		}
		original, ok1 := byID[l.TxnIDs[0]]
		if !ok1 {
			continue
		}
		ref, ok2 := byID[l.TxnIDs[1]]
		if !ok2 || !sameCurrency(original.Amount.Currency, ref.Amount.Currency) {
			continue
		}
		net := RefundNet(l, original, ref).Amount
		if net == 0 {
			continue
		}
		remOrig := abs(original.Amount.Amount) - origUsed[original.ID]
		remRef := abs(ref.Amount.Amount) - refUsed[ref.ID]
		amt := min(net, min(remOrig, remRef))
		if amt <= 0 {
			continue
		}
		origUsed[original.ID] += amt
		refUsed[ref.ID] += amt
	}
	refundedMinor = origUsed[orig.ID]
	origAmt := abs(orig.Amount.Amount)
	return refundedMinor, origAmt - refundedMinor
}

// RefundCandidates returns prior purchases a positive refund transaction could
// pair to, best match first: same payee (or description when payee is blank),
// an expense whose remaining unrefunded balance is at least the refund amount
// (supporting multiple partial refunds on one purchase, #131), dated on or
// before the refund and within RefundWindowDays.
//
// The result is ordered by closest remaining amount first, then most-recent
// purchase, then ID for determinism, so the obvious match surfaces at the top.
func RefundCandidates(refund domain.Transaction, txns []domain.Transaction, links []domain.TxnLink) []domain.Transaction {
	if !refund.IsIncome() {
		return nil
	}
	byID := make(map[string]domain.Transaction, len(txns))
	for _, t := range txns {
		byID[t.ID] = t
	}
	refundedByOrig := map[string]int64{}
	refUsed := map[string]int64{}
	linkedRefunds := map[string]bool{}
	for _, l := range links {
		if l.Kind != domain.TxnLinkRefundPair || len(l.TxnIDs) != 2 {
			continue
		}
		linkedRefunds[l.TxnIDs[1]] = true
		orig, ok1 := byID[l.TxnIDs[0]]
		if !ok1 {
			continue
		}
		ref, ok2 := byID[l.TxnIDs[1]]
		if !ok2 {
			// When the paired refund row isn't present, conservatively
			// treat the original as fully refunded so we never over-pair.
			refundedByOrig[orig.ID] = abs(orig.Amount.Amount)
			continue
		}
		if !sameCurrency(orig.Amount.Currency, ref.Amount.Currency) {
			continue
		}
		net := RefundNet(l, orig, ref).Amount
		remOrig := abs(orig.Amount.Amount) - refundedByOrig[orig.ID]
		remRef := abs(ref.Amount.Amount) - refUsed[ref.ID]
		amt := min(net, min(remOrig, remRef))
		if amt <= 0 {
			continue
		}
		refundedByOrig[orig.ID] += amt
		refUsed[ref.ID] += amt
	}
	if linkedRefunds[refund.ID] {
		return nil
	}
	key := matchKey(refund)
	if key == "" {
		return nil
	}
	refDay := dateutil.CalendarDayUTC(refund.Date)
	window := refDay.AddDate(0, 0, -RefundWindowDays)
	refAmt := abs(refund.Amount.Amount)
	remByID := map[string]int64{}
	var out []domain.Transaction
	for _, t := range txns {
		if t.ID == refund.ID || !t.IsExpense() || !sameCurrency(t.Amount.Currency, refund.Amount.Currency) {
			continue
		}
		if matchKey(t) != key {
			continue
		}
		rem := abs(t.Amount.Amount) - refundedByOrig[t.ID]
		if rem < refAmt {
			continue // refund exceeds remaining refundable balance — not a match
		}
		tDay := dateutil.CalendarDayUTC(t.Date)
		if tDay.After(refDay) || tDay.Before(window) {
			continue
		}
		remByID[t.ID] = rem
		out = append(out, t)
	}
	sort.SliceStable(out, func(i, j int) bool {
		di := remByID[out[i].ID] - refAmt
		dj := remByID[out[j].ID] - refAmt
		if di != dj {
			return di < dj
		}
		if !out[i].Date.Equal(out[j].Date) {
			return out[i].Date.After(out[j].Date)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// PairOf returns the refund-pair link a transaction is part of, or ok=false.
func PairOf(txnID string, links []domain.TxnLink) (domain.TxnLink, bool) {
	for _, l := range links {
		if l.Kind == domain.TxnLinkRefundPair && l.HasTxn(txnID) {
			return l, true
		}
	}
	return domain.TxnLink{}, false
}

// matchKey is the payee-or-description signature two transactions must share to
// be a refund candidate, normalized (trimmed, lower-cased) so casing/whitespace
// don't split an obvious match.
func matchKey(t domain.Transaction) string {
	k := t.Payee
	if strings.TrimSpace(k) == "" {
		k = t.Desc
	}
	return strings.ToLower(strings.TrimSpace(k))
}

func abs(n int64) int64 {
	if n == math.MinInt64 {
		return math.MaxInt64
	}
	if n < 0 {
		return -n
	}
	return n
}

// addMinor adds delta minor units to m, defaulting m's currency to cur when m
// is the zero value (so an accumulator starts in the right currency) and
// saturating on int64 overflow.
func addMinor(m money.Money, delta int64, cur string) money.Money {
	if m.Currency == "" {
		m.Currency = cur
	}
	next, err := money.Add(m.Amount, delta)
	if err != nil {
		if delta > 0 {
			m.Amount = math.MaxInt64
		} else {
			m.Amount = math.MinInt64
		}
		return m
	}
	m.Amount = next
	return m
}

func sameCurrency(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
