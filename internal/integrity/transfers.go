// SPDX-License-Identifier: MIT

package integrity

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// checkTransfers finds the other side of every transfer and compares the two. Rows that share a group
// belong together whatever they say. Older rows have no group and are paired by account and date.
func (b books) checkTransfers() []Finding {
	groups := map[string][]domain.Transaction{}
	loose := map[[2]string][]domain.Transaction{}
	for _, t := range b.Transactions {
		switch {
		case t.TransferGroupID != "":
			groups[t.TransferGroupID] = append(groups[t.TransferGroupID], t)
		case t.IsTransfer():
			pair := [2]string{min(t.AccountID, t.TransferAccountID), max(t.AccountID, t.TransferAccountID)}
			loose[pair] = append(loose[pair], t)
		}
	}
	var out []Finding
	for _, legs := range groups {
		out = append(out, b.checkGroup(legs)...)
	}
	for _, legs := range loose {
		pairs, alone := b.pairUp(legs)
		for _, pair := range pairs {
			out = append(out, b.compareLegs(pair[0], pair[1])...)
		}
		for _, t := range alone {
			out = append(out, b.alone(t))
		}
	}
	return out
}

func (b books) checkGroup(legs []domain.Transaction) []Finding {
	slices.SortFunc(legs, func(x, y domain.Transaction) int { return cmp.Compare(x.ID, y.ID) })
	first := legs[0]
	if len(legs) == 1 {
		if !first.IsTransfer() {
			return nil // Somebody turned what was left of a transfer into an ordinary entry.
		}
		return []Finding{orphan(first)}
	}
	if len(legs) == 2 && pointsAt(first, legs[1]) && pointsAt(legs[1], first) {
		return b.compareLegs(first, legs[1])
	}
	found := transferFinding(CheckTransferMismatch, first)
	found.Records, found.AmountMinor = nil, 0
	found.Detail = fmt.Sprintf("%d rows of one transfer that are not two sides pointing at each other; the first two amounts are", len(legs))
	for _, t := range legs {
		found.Records = append(found.Records, t.ID)
	}
	found.AmountMinor, found.OtherMinor = first.Amount.Amount, legs[1].Amount.Amount
	return []Finding{found}
}

func pointsAt(t, other domain.Transaction) bool {
	return t.TransferAccountID == other.AccountID && t.AccountID != other.AccountID
}

// pairUp pairs the rows between two accounts, each with one other: first those that cancel each
// other out, then the rest, always the nearest in time.
func (b books) pairUp(legs []domain.Transaction) (pairs [][2]domain.Transaction, alone []domain.Transaction) {
	slices.SortFunc(legs, func(x, y domain.Transaction) int { return cmp.Or(x.Date.Compare(y.Date), cmp.Compare(x.ID, y.ID)) })
	taken := make([]bool, len(legs))
	for _, cancel := range []bool{true, false} {
		for i, t := range legs {
			if taken[i] {
				continue
			}
			best, distance := -1, time.Duration(0)
			for j, other := range legs {
				apart := other.Date.Sub(t.Date).Abs()
				if j == i || taken[j] || !pointsAt(t, other) || !pointsAt(other, t) || apart > transferpair.Window ||
					cancel && !b.cancelOut(t, other) || best >= 0 && apart >= distance {
					continue
				}
				best, distance = j, apart
			}
			if best >= 0 {
				taken[i], taken[best] = true, true
				pairs = append(pairs, [2]domain.Transaction{t, legs[best]})
			}
		}
	}
	for i, t := range legs {
		if !taken[i] {
			alone = append(alone, t)
		}
	}
	return pairs, alone
}

func (b books) cancelOut(x, y domain.Transaction) bool {
	var sum total
	sum.add(b.stated(x))
	sum.add(b.stated(y))
	return x.Amount.Currency == y.Amount.Currency && sum.is(0)
}

// stated returns a row's amount as what it does to the money of the household: positive when it comes
// in or pays off a debt.
func (b books) stated(t domain.Transaction) int64 {
	return reconcile.Stated(t.Amount.Amount, reconcile.ConventionFor(b.account[t.AccountID]))
}

// signKnown reports whether the account of a row says how it stores a debt. A warning that rests on a
// guess would fire on data that is right.
func (b books) signKnown(t domain.Transaction) bool {
	_, known := reconcile.ConventionOf(b.account[t.AccountID], 0)
	return known
}

func (b books) compareLegs(x, y domain.Transaction) []Finding {
	if !b.signKnown(x) || !b.signKnown(y) {
		return nil
	}
	if y.ID < x.ID {
		x, y = y, x
	}
	in, out := b.stated(x), b.stated(y)
	if x.Amount.Currency == y.Amount.Currency {
		var sum total
		sum.add(in)
		sum.add(out)
		if sum.is(0) {
			return nil
		}
		found := transferFinding(CheckTransferLegsDisagree, x)
		found.Records, found.AmountMinor = []string{x.ID, y.ID}, sum.minor()
		found.Detail = fmt.Sprintf("the sides are %d and %d and together come to", in, out)
		return []Finding{found}
	}
	if (in < 0) != (out < 0) && in != 0 && out != 0 {
		return nil
	}
	found := transferFinding(CheckTransferLegsDisagree, x)
	found.Records, found.AmountMinor = []string{x.ID, y.ID}, in
	found.Detail = fmt.Sprintf("both sides go the same way, the other with %d %s", out, y.Amount.Currency)
	return []Finding{found}
}

// alone reports a row that says it is a transfer while no other row says it is the other side.
func (b books) alone(t domain.Transaction) Finding {
	match := transferpair.For(t, b.Transactions, b.Accounts)
	if match.Confidence == transferpair.Unmatched {
		return orphan(t)
	}
	found := transferFinding(CheckTransferUnlinked, t)
	found.Severity, found.Records = SevInfo, []string{t.ID, match.Partner.ID}
	found.Detail = fmt.Sprintf("the row of %s that looks like the other side is not marked as a transfer; the amount without one is", dateutil.FormatDate(match.Partner.Date))
	return found
}

func orphan(t domain.Transaction) Finding {
	found := transferFinding(CheckTransferOrphan, t)
	found.Detail = fmt.Sprintf("there is no other side in account %q for", t.TransferAccountID)
	return found
}

func transferFinding(check Check, t domain.Transaction) Finding {
	return Finding{Check: check, Severity: SevWarning, EntityType: "transaction", EntityID: t.ID, Name: t.Desc,
		Currency: t.Amount.Currency, AmountMinor: t.Amount.Amount}
}
