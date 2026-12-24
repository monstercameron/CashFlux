// SPDX-License-Identifier: MIT

package txnclassify

import (
	"math"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// # Finding the other leg
//
// Classifying an imported row does not create its counterpart — see the package
// doc for why inventing a third transaction would be inventing money. But the
// far side usually DOES exist, as another imported row waiting for the same
// treatment, and whether it was found changes what the user should be told:
//
//	found     — "the matching row in Savings will be linked too"
//	not found — "only this side was imported; the other account will not balance"
//
// Saying nothing is what leaves someone to discover a one-sided transfer later,
// from a balance that disagrees with their bank.
//
// This is a READ. It reports what exists; it never writes either leg.

// PairWindow is how far apart two legs of the same move may be dated and still
// be recognised as a pair. Banks post the two sides on different days —
// same-day is common, next-day is normal, and a weekend can push it further —
// so the window is deliberately wider than "same date" and still narrow enough
// that two unrelated round-number moves in the same month do not collide.
const PairWindow = 4 * 24 * time.Hour

// Match is a candidate far side of a move.
type Match struct {
	// Txn is the counterpart row.
	Txn domain.Transaction
	// Exact reports whether the currencies and magnitudes match. A near match
	// (same account pair and window, different magnitude) is still worth showing
	// — a wire fee often makes the two sides differ by a few units — but the
	// caller must be able to say which it found.
	Exact bool
}

// FindReciprocal looks for the far side of t in txns, assuming t is (or is about
// to be) a transfer to counterpartyID. Supply accounts to interpret liability
// booking signs; without them the legacy opposite-sign convention is used.
//
// A candidate has to be a DIFFERENT row, posted to the counterparty account,
// dated within PairWindow, and moving money the other way. The best exact match
// wins; failing that the closest-dated opposite-direction row is returned as a
// near match. Rows already linked to some other transaction are skipped, because
// a leg that is spoken for is not available to be this row's partner.
//
// The second return reports whether anything was found at all, so a caller can
// distinguish "no partner exists" from "a poor partner exists".
func FindReciprocal(t domain.Transaction, counterpartyID string, txns []domain.Transaction, accounts ...domain.Account) (Match, bool) {
	if counterpartyID == "" || t.Amount.Amount == 0 {
		return Match{}, false
	}
	var best Match
	var found bool
	var bestGap time.Duration
	var bestDiff uint64
	for _, c := range txns {
		if c.ID == t.ID || c.AccountID != counterpartyID {
			continue
		}
		// A durable group is stronger evidence than resemblance. If either row
		// declares a group, only the same non-empty group can be its counterpart.
		if t.TransferGroupID != "" || c.TransferGroupID != "" {
			if t.TransferGroupID == "" || c.TransferGroupID != t.TransferGroupID || c.TransferAccountID != t.AccountID {
				continue
			}
			exact := equalMagnitude(t.Amount, c.Amount)
			return Match{Txn: c, Exact: exact}, true
		}
		// Opposite money directions, interpreted using the account conventions.
		// Booked signs can agree when one account stores positive amounts owed.
		if !oppositeDirections(t, c, accounts) {
			continue
		}
		// Already paired with something else.
		if c.IsTransfer() && c.TransferAccountID != t.AccountID {
			continue
		}
		gap, ok := absGapWithinWindow(c.Date, t.Date, PairWindow)
		if !ok {
			continue
		}
		exact := equalMagnitude(t.Amount, c.Amount)
		if !exact && !plausibleNearMagnitude(t.Amount, c.Amount) {
			continue
		}
		diff := magnitudeDiff(t.Amount, c.Amount)
		// An exact match always beats a near one; between two of the same kind,
		// closer amount wins (for near), then closer date, then ID for determinism.
		better := !found ||
			(exact && !best.Exact) ||
			(exact == best.Exact && (diff < bestDiff || (diff == bestDiff && (gap < bestGap || (gap == bestGap && c.ID < best.Txn.ID)))))
		if better {
			best, bestGap, bestDiff, found = Match{Txn: c, Exact: exact}, gap, diff, true
		}
	}
	return best, found
}

// plausibleNearMagnitude reports whether a non-exact candidate is close enough
// in size to plausibly be the other leg of the same move (e.g. a wire or ATM
// fee within 10% of the larger amount). Unrelated same-day amounts like $15 vs
// $100 are rejected. Cross-currency legs are allowed here because exchange
// rates are unknown without a rate table (and filtered upstream by Suggest).
func plausibleNearMagnitude(a, b money.Money) bool {
	if a.Currency != b.Currency {
		return true
	}
	ma, mb := absMagnitude(a.Amount), absMagnitude(b.Amount)
	larger := ma
	if mb > larger {
		larger = mb
	}
	if larger == 0 {
		return false
	}
	diff := magnitudeDiff(a, b)
	// Allow up to 10% difference for fees/rounding. Ten times a large difference would not fit.
	return diff <= larger/10
}

func absMagnitude(v int64) uint64 {
	if v == math.MinInt64 {
		return 1 << 63 // the one amount whose opposite is no int64
	}
	if v < 0 {
		return absMagnitude(-v)
	}
	return uint64(v)
}

func magnitudeDiff(a, b money.Money) uint64 {
	if a.Currency != b.Currency {
		return 0
	}
	ma, mb := absMagnitude(a.Amount), absMagnitude(b.Amount)
	if ma >= mb {
		return ma - mb
	}
	return mb - ma
}

// AmbiguousLeg reports whether the far side of t inside counterpartyID is
// genuinely uncertain: two or more candidate rows there are equally good, so
// nothing but a person can say which one is this row's partner.
//
// This does NOT make the classification wrong. The row did move to that account,
// and this package never writes the far side — so refusing the classification
// over an uncertain pairing would reject a correct answer because a fact nobody
// is recording is unknown. It is reported so the surface can say "these are
// linked, but which row on the other side is their partner is a guess" rather
// than letting a user infer a precision that is not there.
//
// "Equally good" means the same tier: two exact matches, or (absent any exact
// one) two near matches the same number of days away. An exact match beside a
// near one is not ambiguous — the exact one is the partner.
func AmbiguousLeg(t domain.Transaction, counterpartyID string, txns []domain.Transaction, accounts ...domain.Account) bool {
	if counterpartyID == "" || t.Amount.Amount == 0 {
		return false
	}
	// Exact and near candidates are counted separately, because they mean
	// different things. Two exactly-opposite rows are both perfect answers and the
	// date tiebreak between them is arbitrary — that is ambiguous however far
	// apart they are dated. Two NEAR rows are only ambiguous when they are equally
	// close; a nearer one is meaningfully the better answer.
	exactCount, nearCount := 0, 0
	var nearBestGap time.Duration
	for _, c := range txns {
		if c.ID == t.ID || c.AccountID != counterpartyID {
			continue
		}
		if t.TransferGroupID != "" || c.TransferGroupID != "" {
			if t.TransferGroupID == "" || c.TransferGroupID != t.TransferGroupID || c.TransferAccountID != t.AccountID {
				continue
			}
			exactCount++
			continue
		}
		if !oppositeDirections(t, c, accounts) {
			continue
		}
		if c.IsTransfer() && c.TransferAccountID != t.AccountID {
			continue
		}
		gap, ok := absGapWithinWindow(c.Date, t.Date, PairWindow)
		if !ok {
			continue
		}
		if equalMagnitude(t.Amount, c.Amount) {
			exactCount++
			continue
		}
		if !plausibleNearMagnitude(t.Amount, c.Amount) {
			continue
		}
		switch {
		case nearCount == 0, gap < nearBestGap:
			nearBestGap, nearCount = gap, 1
		case gap == nearBestGap:
			nearCount++
		}
	}
	if exactCount > 0 {
		return exactCount > 1
	}
	return nearCount > 1
}

// VisibleTransferSummary identifies one displayed row per visible transfer
// movement and counts transfer legs whose counterpart is outside the view.
// The row indexes let callers convert only the chosen leg into their base
// currency, so FX pairs never add unlike minor units.
type VisibleTransferSummary struct {
	// CountedRows marks the one row whose converted magnitude represents each
	// movement. An orphan leg represents itself.
	CountedRows []bool
	// UnpairedRows is the number of transfer legs without a visible counterpart.
	UnpairedRows int
	// Pairs records the input indexes of proven counterparts. Legacy matches
	// require a unique candidate in both directions; resemblance never breaks ties.
	Pairs []TransferPair
}

// TransferPair identifies the two input rows representing one movement.
type TransferPair struct {
	Outgoing, Incoming int
}

type reciprocalIndexKey struct {
	accountID      string
	positive       bool
	transferTarget string
	currency       string
	magnitude      int64
}

// SummarizeVisibleTransfers pairs grouped rows by identity and legacy rows by
// indexed account, direction, amount, and date. When rates are supplied,
// amounts are compared after conversion into the rate table's base currency.
// Without rates, rows can pair only when their currencies and minor-unit
// magnitudes match. Legacy candidates must be unique in both directions.
// It is O(n log n), with no per-leg scan over the visible set.
func SummarizeVisibleTransfers(txns []domain.Transaction, rateTables ...currency.Rates) VisibleTransferSummary {
	return SummarizeVisibleTransfersWithAccounts(txns, nil, rateTables...)
}

// SummarizeVisibleTransfersWithAccounts also honors each account's fixed booking
// convention, so a positive-owed liability payment can pair two negative rows.
func SummarizeVisibleTransfersWithAccounts(txns []domain.Transaction, accounts []domain.Account, rateTables ...currency.Rates) VisibleTransferSummary {
	inflowSigns := make(map[string]int64, len(accounts))
	for _, account := range accounts {
		inflowSigns[account.ID] = account.InflowSign()
	}
	result := VisibleTransferSummary{CountedRows: make([]bool, len(txns))}
	var rates currency.Rates
	convertAmounts := len(rateTables) > 0
	if convertAmounts {
		rates = rateTables[0]
	}
	groups := make(map[string][]int)
	legacy := make(map[reciprocalIndexKey][]int)
	for i, txn := range txns {
		if !txn.IsTransfer() {
			continue
		}
		if txn.TransferGroupID != "" {
			groups[txn.TransferGroupID] = append(groups[txn.TransferGroupID], i)
			continue
		}
		if txn.Amount.Amount == 0 {
			continue
		}
		amount := txn.Amount
		currencyKey := amount.Currency
		if convertAmounts {
			var err error
			amount, err = rates.Convert(amount, rates.Base)
			if err != nil {
				continue
			}
			currencyKey = ""
		}
		magnitude, err := money.Abs(amount.Amount)
		if err != nil {
			continue
		}
		key := reciprocalIndexKey{
			accountID: txn.AccountID, positive: incoming(txn.Amount.Amount, inflowSigns[txn.AccountID]),
			transferTarget: txn.TransferAccountID, currency: currencyKey, magnitude: magnitude,
		}
		legacy[key] = append(legacy[key], i)
	}
	for _, indexes := range groups {
		if len(indexes) == 2 {
			a, b := txns[indexes[0]], txns[indexes[1]]
			if a.Amount.Amount != 0 && b.Amount.Amount != 0 && a.AccountID == b.TransferAccountID && b.AccountID == a.TransferAccountID {
				chosen := indexes[0]
				if incoming(a.Amount.Amount, inflowSigns[a.AccountID]) {
					chosen = indexes[1]
				}
				result.CountedRows[chosen] = true
				other := indexes[0]
				if chosen == other {
					other = indexes[1]
				}
				result.Pairs = append(result.Pairs, TransferPair{Outgoing: chosen, Incoming: other})
				continue
			}
		}
		for _, index := range indexes {
			result.CountedRows[index] = true
			result.UnpairedRows++
		}
	}
	paired := make([]bool, len(txns))
	// Binary searches count candidates in each date window without a quadratic
	// scan on dense transfer days. Only mutual uniqueness proves a legacy pair.
	for key, first := range legacy {
		if key.accountID >= key.transferTarget {
			continue
		}
		second := legacy[reciprocalIndexKey{
			accountID: key.transferTarget, positive: !key.positive,
			transferTarget: key.accountID, currency: key.currency, magnitude: key.magnitude,
		}]
		sort.Slice(first, func(i, j int) bool { return txns[first[i]].Date.Before(txns[first[j]].Date) })
		sort.Slice(second, func(i, j int) bool { return txns[second[i]].Date.Before(txns[second[j]].Date) })
		uniqueCandidate := func(index int, candidates []int) (int, bool) {
			start, end := txns[index].Date.Add(-PairWindow), txns[index].Date.Add(PairWindow)
			lo := sort.Search(len(candidates), func(i int) bool { return !txns[candidates[i]].Date.Before(start) })
			hi := sort.Search(len(candidates), func(i int) bool { return txns[candidates[i]].Date.After(end) })
			if hi-lo != 1 {
				return 0, false
			}
			return candidates[lo], true
		}
		for _, a := range first {
			b, unique := uniqueCandidate(a, second)
			if !unique {
				continue
			}
			back, unique := uniqueCandidate(b, first)
			if unique && back == a {
				paired[a], paired[b] = true, true
				chosen := a
				if incoming(txns[a].Amount.Amount, inflowSigns[txns[a].AccountID]) {
					chosen = b
				}
				result.CountedRows[chosen] = true
				other := b
				if chosen == b {
					other = a
				}
				result.Pairs = append(result.Pairs, TransferPair{Outgoing: chosen, Incoming: other})
			}
		}
	}
	for i, txn := range txns {
		if txn.IsTransfer() && txn.TransferGroupID == "" && !paired[i] {
			result.CountedRows[i] = true
			result.UnpairedRows++
		}
	}
	sort.Slice(result.Pairs, func(i, j int) bool {
		return result.Pairs[i].Outgoing < result.Pairs[j].Outgoing
	})
	return result
}

// Preview is what classifying a row would do, computed before anything is
// written so the consequence can be shown rather than discovered.
type Preview struct {
	// Kind is how the row would read afterwards.
	Kind Kind
	// CounterpartyName is the account it would point at ("" when clearing).
	CounterpartyName string
	// Partner is the far side, when one was found.
	Partner Match
	// HasPartner reports whether Partner is set.
	HasPartner bool
	// LeavesTotalsMinor is the amount that would stop counting as income or
	// spending — the size of the correction, in the row's own currency.
	LeavesTotalsMinor int64
	// Err is why the classification would be refused, if it would be. A preview
	// that cannot be applied has to say so before the button is pressed.
	Err error
}

// PreviewApply reports what Apply would do to t, without doing it. It runs the
// same validation Apply does, so a preview never promises a save that will fail.
func PreviewApply(t domain.Transaction, counterpartyID string, countTowardDebt bool,
	accounts []domain.Account, txns []domain.Transaction) Preview {
	var p Preview
	next, err := Apply(t, counterpartyID, countTowardDebt, accounts)
	if err != nil {
		p.Err = err
		return p
	}
	p.Kind = KindOf(next, accounts)
	if acc, ok := domain.AccountByID(accounts, counterpartyID); ok {
		p.CounterpartyName = acc.Name
	}
	// Only a row that currently counts is leaving anything; re-pointing a row
	// that was already a transfer changes which account it names, not the totals.
	if !t.IsTransfer() && next.IsTransfer() && t.CountsInReports() {
		p.LeavesTotalsMinor = safeAbsMinor(t.Amount.Amount)
	}
	if counterpartyID != "" {
		p.Partner, p.HasPartner = FindReciprocal(t, counterpartyID, txns, accounts...)
	}
	return p
}

// incoming interprets a booked sign as a money direction. An unknown account
// retains the historical asset-style convention.
func incoming(amount, inflowSign int64) bool {
	return (amount > 0) != (inflowSign < 0)
}

func oppositeDirections(a, b domain.Transaction, accounts []domain.Account) bool {
	if a.Amount.Amount == 0 || b.Amount.Amount == 0 {
		return false
	}
	from, _ := domain.AccountByID(accounts, a.AccountID)
	to, _ := domain.AccountByID(accounts, b.AccountID)
	return incoming(a.Amount.Amount, from.InflowSign()) != incoming(b.Amount.Amount, to.InflowSign())
}

func equalMagnitude(a, b money.Money) bool {
	x, err := money.Abs(a.Amount)
	if err != nil {
		return false
	}
	y, err := money.Abs(b.Amount)
	return err == nil && a.Currency == b.Currency && x == y
}

// absGapWithinWindow returns |a - b| and true when the two instants lie within
// window, guarding against time.Duration's ~292-year int64 saturation.
func absGapWithinWindow(a, b time.Time, window time.Duration) (time.Duration, bool) {
	sec := a.Unix() - b.Unix()
	if sec < 0 {
		sec = -sec
	}
	if sec > int64(window/time.Second)+1 {
		return 0, false
	}
	gap := a.Sub(b)
	if gap < 0 {
		gap = -gap
	}
	return gap, gap <= window
}

func safeAbsMinor(v int64) int64 {
	if v == math.MinInt64 {
		return math.MaxInt64
	}
	if v < 0 {
		return -v
	}
	return v
}

func satAddMinor(a, b int64) int64 {
	sum, err := money.Add(a, b)
	if err != nil {
		if b > 0 {
			return math.MaxInt64
		}
		return math.MinInt64
	}
	return sum
}
