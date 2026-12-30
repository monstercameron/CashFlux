// SPDX-License-Identifier: MIT

package rules

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/money"
)

// Hides reports whether a rule keeps a later one from ever deciding anything: it certainly fits
// everything the later one fits, and has every effect the later one has. It answers no when that
// cannot be told from the two rules alone. Both must have a currency on their amount limits, as
// the rules of a List do.
func Hides(earlier, later Rule) bool {
	for e := range effects {
		if later.Does(e) && !earlier.Does(e) {
			return false
		}
	}
	a, b := earlier.Limits(""), later.Limits("")
	if later.Idle() || !a.Readable() || !b.Readable() || !a.Any() || !b.Any() {
		return false
	}
	if later.Does(Renames) && earlier.RenameDesc != later.RenameDesc && a.keeps(KeptDetail) {
		return false // the name the later one gives counts as its description
	}
	return a.textCovers(earlier, b, later) && a.restCovers(b)
}

func (l Limits) keeps(kind KeptKind) bool {
	return slices.ContainsFunc(l.Kept, func(k Kept) bool { return k.Kind == kind })
}

// Same reports whether two rules fit the same transactions and do the same with them.
func Same(a, b Rule) bool {
	x, y := a.Limits(""), b.Limits("")
	keys := func(l Limits) []string {
		out := make([]string, len(l.Kept))
		for i, k := range l.Kept {
			out[i] = k.ID
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	tags := func(r Rule) []string {
		out := make([]string, len(r.SetTags))
		for i, tag := range r.SetTags {
			out[i] = strings.ToLower(strings.TrimSpace(tag))
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	return strings.EqualFold(x.Text, y.Text) && x.Fit == y.Fit && x.Flow == y.Flow && x.AccountID == y.AccountID &&
		sameAmount(x.From, y.From) && sameAmount(x.To, y.To) && x.FirstDay.Equal(y.FirstDay) && x.LastDay.Equal(y.LastDay) &&
		slices.Equal(keys(x), keys(y)) && slices.Equal(tags(a), tags(b)) &&
		a.SetCategoryID == b.SetCategoryID && a.RenameDesc == b.RenameDesc && a.SetMemberID == b.SetMemberID &&
		a.SetBillAccountID == b.SetBillAccountID && a.SetReviewed == b.SetReviewed && a.SetExcludeFromReports == b.SetExcludeFromReports
}

// Known reports whether one of all, other than r itself, is the Same as r. A second one would never
// decide anything, so no form, page or assistant adds it.
func Known(all []Rule, r Rule) bool {
	return slices.ContainsFunc(all, func(other Rule) bool { return other.ID != r.ID && Same(other, r) })
}

func sameAmount(a, b *money.Money) bool {
	return a == b || a != nil && b != nil && *a == *b
}

// Any reports whether there is a limit at all. A rule without one never fits.
func (l Limits) Any() bool {
	return l.Text != "" || l.Flow != EitherWay || l.From != nil || l.To != nil || l.AccountID != "" ||
		!l.FirstDay.IsZero() || !l.LastDay.IsZero() || len(l.Kept) > 0
}

// textCovers reports whether a transaction that has the text of b, or the name that b's rule
// gives, always has the text of a.
func (l Limits) textCovers(earlier Rule, b Limits, later Rule) bool {
	if l.Text == "" {
		return true
	}
	if b.Text == "" {
		return false
	}
	wide, narrow := strings.ToLower(l.Text), strings.ToLower(b.Text)
	switch l.Fit {
	case Exactly:
		return b.Fit == Exactly && strings.EqualFold(l.Text, b.Text)
	case Inside:
		return b.Fit != AtWord && strings.Contains(narrow, wide)
	}
	if b.Fit == Inside {
		narrow = "x" + narrow // it may stand in the middle of a word
	}
	if !startsWord(narrow, wide) {
		return false
	}
	// b also fits by the name it gives, which need not contain its text.
	return b.Fit != AtWord || !later.Does(Renames) || earlier.RenameDesc == later.RenameDesc ||
		startsWord(strings.ToLower(later.RenameDesc), wide)
}

// restCovers reports whether every limit apart from the text allows all that b allows.
func (l Limits) restCovers(b Limits) bool {
	if l.Flow != EitherWay && l.Flow != b.Flow || l.AccountID != "" && l.AccountID != b.AccountID {
		return false
	}
	if l.From != nil && (b.From == nil || b.From.Currency != l.From.Currency || b.From.Amount < l.From.Amount) {
		return false
	}
	if l.To != nil && (b.To == nil || b.To.Currency != l.To.Currency || b.To.Amount > l.To.Amount) {
		return false
	}
	if !l.FirstDay.IsZero() && b.FirstDay.Before(l.FirstDay) || !l.LastDay.IsZero() && (b.LastDay.IsZero() || b.LastDay.After(l.LastDay)) {
		return false
	}
	for _, k := range l.Kept {
		other := k.Kind == KeptOther && b.AccountID != "" && b.AccountID != k.Text
		if !other && !slices.ContainsFunc(b.Kept, func(o Kept) bool { return o.ID == k.ID }) {
			return false
		}
	}
	return true
}
