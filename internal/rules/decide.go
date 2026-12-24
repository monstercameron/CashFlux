// SPDX-License-Identifier: MIT

package rules

import (
	"slices"
	"strings"
)

// Effect is one thing a rule can do with a transaction.
type Effect uint8

// The effects of a rule.
const (
	SetsCategory Effect = iota
	AddsTags
	Renames
	SetsMember
	SetsBill
	MarksReviewed
	LeavesOut
	effects
)

// Does reports whether the rule has an effect.
func (r Rule) Does(e Effect) bool {
	switch e {
	case SetsCategory:
		return r.SetCategoryID != ""
	case AddsTags:
		return len(r.SetTags) > 0
	case Renames:
		return r.RenameDesc != ""
	case SetsMember:
		return r.SetMemberID != ""
	case SetsBill:
		return r.SetBillAccountID != ""
	case MarksReviewed:
		return r.SetReviewed
	case LeavesOut:
		return r.SetExcludeFromReports
	default:
		return false
	}
}

// Idle reports whether the rule has no effect at all.
func (r Rule) Idle() bool {
	for e := range effects {
		if r.Does(e) {
			return false
		}
	}
	return true
}

// Compare orders rules as they run: the lower Order first, and equal ones by id.
func Compare(a, b Rule) int {
	if a.Order != b.Order {
		if a.Order < b.Order {
			return -1
		}
		return 1
	}
	return strings.Compare(a.ID, b.ID)
}

// List is a household's rules in the order they run.
type List struct {
	rules     []Rule
	patterns  []string
	hasRename bool
}

func newListFrom(out []Rule) List {
	patterns := make([]string, len(out))
	hasRename := false
	for i, r := range out {
		if len(r.Conditions) == 0 {
			patterns[i] = strings.ToLower(strings.TrimSpace(r.Match))
		}
		if r.Does(Renames) {
			hasRename = true
		}
	}
	return List{rules: out, patterns: patterns, hasRename: hasRename}
}

// NewList returns the rules in the order they run. An amount limit without a currency is one in
// currency, the household's.
func NewList(rs []Rule, currency string) List {
	out := make([]Rule, len(rs))
	for i, r := range rs {
		out[i] = inCurrency(r, currency)
	}
	slices.SortStableFunc(out, Compare)
	return newListFrom(out)
}

// Then returns the list with more rules after all others, in the order given.
func (l List) Then(more ...Rule) List {
	return newListFrom(append(slices.Clip(l.rules), more...))
}

// Rules returns the rules in the order they run. Do not change them.
func (l List) Rules() []Rule { return l.rules }

// Decision is what a list of rules does with one transaction, and which rule decides what.
type Decision struct {
	by [effects]*Rule
}

// By returns the rule that decides an effect, or nil when none does.
func (d Decision) By(e Effect) *Rule { return d.by[e] }

// Drop takes an effect out of the decision.
func (d *Decision) Drop(e Effect) { d.by[e] = nil }

// Keep takes out everything that another rule decides.
func (d *Decision) Keep(id string) {
	for e, r := range d.by {
		if r != nil && r.ID != id {
			d.by[e] = nil
		}
	}
}

// Deciders returns the ids of the household's rules that decide something.
func (d Decision) Deciders() map[string]bool {
	out := make(map[string]bool)
	for _, r := range d.by {
		if r != nil && r.ID != "" {
			out[r.ID] = true
		}
	}
	return out
}

// Decides reports whether a rule decides anything.
func (d Decision) Decides(id string) bool {
	return slices.ContainsFunc(d.by[:], func(r *Rule) bool { return r != nil && r.ID == id })
}

// Decide says what the rules do with a transaction. Each effect is decided by the first rule that
// fits and has it, so a rule that only adds a tag never keeps a later one from choosing the
// category.
//
// A new description counts at once: the other effects are decided for the transaction as it reads
// afterwards. Deciding again about a transaction the rules have already filed therefore gives the
// same answer.
func (l List) Decide(f Facts) Decision {
	return l.decide(newLook(f))
}

func (l List) decide(at look) Decision {
	if l.hasRename {
		at = l.rename(at)
	}
	var d Decision
	missing := int(effects)
	for i := range l.rules {
		r := &l.rules[i]
		fits, asked := false, false
		for e := range effects {
			if d.by[e] != nil || !r.Does(e) {
				continue
			}
			if !asked {
				fits, asked = r.fitsPattern(at, l.patterns[i]), true
			}
			if fits {
				d.by[e] = r
				missing--
			}
		}
		if missing == 0 {
			break
		}
	}
	return d
}

// rename returns the transaction with the description the rules leave it with. A rule fits what it
// has renamed itself, so each new name comes from a rule further up, and that ends.
func (l List) rename(at look) look {
	for {
		hit := -1
		for i := range l.rules {
			if l.rules[i].Does(Renames) && l.rules[i].fitsPattern(at, l.patterns[i]) {
				hit = i
				break
			}
		}
		if hit < 0 || l.rules[hit].RenameDesc == at.Desc {
			return at
		}
		at = at.describe(l.rules[hit].RenameDesc)
	}
}
