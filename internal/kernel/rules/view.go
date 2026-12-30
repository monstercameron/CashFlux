// SPDX-License-Identifier: MIT

package rules

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
)

func (s service) Page(ctx context.Context, view View) (Page, error) {
	now, today, canEdit := s.k.Now(), s.k.Today(), s.k.Allows(kernel.EditRecords)
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		h, err := loadFrom(r, now, today, yearAgo(today))
		if err != nil {
			return Page{}, err
		}
		if err := kernel.Turn(r); err != nil {
			return Page{}, err
		}
		page := Page{Today: h.today, Since: h.since, CanEdit: canEdit, Count: len(h.Rules)}
		if canEdit {
			if page.Suggestions, err = suggestions(r, h, now); err != nil {
				return Page{}, err
			}
		}
		if err := kernel.Turn(r); err != nil {
			return Page{}, err
		}
		standing, decided := h.tally()
		standing.Ready = len(page.Suggestions)
		page.Standing = standing
		if err := kernel.Turn(r); err != nil {
			return Page{}, err
		}
		in := categorytree.Descendants(h.Categories, view.CategoryID)
		allLimits := make([]rules.Limits, len(h.Rules))
		for i, r := range h.filer.Rules() {
			allLimits[i] = r.Limits(h.Currency)
		}
		ids := make([]string, len(h.Rules))
		for i := range h.Rules {
			ids[i] = h.Rules[i].ID
		}
		stamps, err := kernel.StampsOf(r, kernel.Rules, ids)
		if err != nil {
			return Page{}, err
		}
		for i, rule := range h.Rules {
			row := h.rowWithLimits(stamps[rule.ID], i, decided[rule.ID], allLimits)
			if row.Trouble != nil {
				page.Troubles = append(page.Troubles, *row.Trouble)
			}
			if row.matches(view.Search) && (view.CategoryID == "" || in[rule.SetCategoryID]) {
				page.Rules = append(page.Rules, row)
			}
		}
		page.Matching = len(page.Rules)
		page.Categories = h.used()
		slices.SortStableFunc(page.Troubles, func(a, b Trouble) int { return weight(a.Kind) - weight(b.Kind) })
		return page, nil
	})
}

// tally counts what the rules do with the transactions of the last 12 months.
func (h *household) tally() (Standing, map[string]int) {
	var st Standing
	decided, chosen := make(map[string]int), make(map[string]int)
	hand, open := 0, 0
	for _, t := range h.lately() {
		st.Counted++
		needs := t.NeedsCategory(h.exists)
		if needs {
			st.Uncategorized++
			if ruleapply.Past(t) {
				if filed, _ := h.filer.Refile(t, ruleapply.FillIn, ""); filed.CategoryID != t.CategoryID {
					st.Fillable++
				}
			}
		}
		d := h.filer.Decide(t)
		switch r := d.By(rules.SetsCategory); {
		case r != nil && r.ID != "":
			st.Covered++
			chosen[r.ID]++
		case needs:
			open++
		default:
			hand++
		}
		var seen [rules.LeavesOut + 1]string
		n := 0
		for e := rules.SetsCategory; e <= rules.LeavesOut; e++ {
			if r := d.By(e); r != nil && r.ID != "" {
				if !slices.Contains(seen[:n], r.ID) {
					seen[n] = r.ID
					n++
					decided[r.ID]++
				}
			}
		}
	}
	st.Parts = append(h.chosen(chosen), some(PartHand, hand)...)
	st.Parts = append(st.Parts, some(PartOpen, open)...)
	switch {
	case len(h.Rules) == 0:
		st.Case = NoRules
	case st.Counted == 0:
		st.Case = Waiting
	case len(decided) == 0:
		st.Case = Nothing
	case st.Covered == st.Counted:
		st.Case = Every
	default:
		st.Case = Some
	}
	return st, decided
}

// shares is how many rules have a part of their own.
const shares = 5

// chosen returns the parts of the rules from how many categories each has chosen.
func (h *household) chosen(counts map[string]int) []Part {
	var out []Part
	for _, r := range h.Rules {
		if n := counts[r.ID]; n > 0 {
			out = append(out, Part{Kind: PartRule, RuleID: r.ID, Text: r.Limits(h.Currency).Text, Category: h.category(r.SetCategoryID), Count: n})
		}
	}
	slices.SortStableFunc(out, func(a, b Part) int { return b.Count - a.Count })
	if len(out) <= shares {
		return out
	}
	others := Part{Kind: PartOthers, Rules: len(out) - shares}
	for _, p := range out[shares:] {
		others.Count += p.Count
	}
	return append(out[:shares], others)
}

func some(kind PartKind, count int) []Part {
	if count == 0 {
		return nil
	}
	return []Part{{Kind: kind, Count: count}}
}

// used returns the categories that rules file into.
func (h *household) used() []Choice {
	seen := make(map[string]bool)
	var out []Choice
	for _, r := range h.Rules {
		if seen[r.SetCategoryID] {
			continue
		}
		seen[r.SetCategoryID] = true
		c := h.path(r.SetCategoryID)
		if !c.Gone {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, byName)
	return out
}

// row describes the rule at a place in the order.
func (h *household) row(r kernel.Reader, at, decided int) (Row, error) {
	allLimits := make([]rules.Limits, len(h.Rules))
	for i, rule := range h.filer.Rules() {
		allLimits[i] = rule.Limits(h.Currency)
	}
	stamp, err := kernel.StampOf(r, kernel.Rules, h.Rules[at].ID)
	if err != nil {
		return Row{}, err
	}
	return h.rowWithLimits(stamp, at, decided, allLimits), nil
}

func (h *household) rowWithLimits(stamp kernel.Stamp, at, decided int, allLimits []rules.Limits) Row {
	rule := h.Rules[at]
	limits := allLimits[at]
	row := Row{
		ID: rule.ID, Stamp: stamp, Text: limits.Text, Limits: h.limits(limits), Decided: decided, Trouble: h.trouble(at, allLimits),
		Does: Does{
			Category: h.category(rule.SetCategoryID),
			Member:   choice(h.members, rule.SetMemberID),
			Pays:     choice(h.accounts, rule.SetBillAccountID),
			Tags:     slices.Clone(rule.SetTags), Rename: rule.RenameDesc,
			Reviewed: rule.SetReviewed, LeaveOut: rule.SetExcludeFromReports,
		},
	}
	if at > 0 {
		row.Up, row.Top = &h.Rules[at-1].ID, &h.Rules[0].ID
	}
	switch at + 1 {
	case len(h.Rules):
	case len(h.Rules) - 1:
		row.Down = new(string)
	default:
		row.Down = &h.Rules[at+2].ID
	}
	return row
}

func (h *household) limits(l rules.Limits) Limits {
	return Limits{
		Exact: l.Fit == rules.Exactly, Flow: l.Flow, From: l.From, To: l.To, Account: choice(h.accounts, l.AccountID),
		FirstDay: l.FirstDay, LastDay: l.LastDay, Kept: h.kept(l),
	}
}

func (h *household) kept(l rules.Limits) []Kept {
	var out []Kept
	for _, k := range l.Kept {
		text := k.Text
		if k.Kind == KeptOther {
			text = h.accounts[k.Text]
		}
		out = append(out, Kept{ID: k.ID, Kind: k.Kind, Text: text, Amount: k.Amount})
	}
	return out
}

// troubles are the kinds of trouble, worst first.
var troubles = []TroubleKind{CategoryGone, AccountGone, MemberGone, Unreadable, Hidden, Double}

func weight(kind TroubleKind) int { return slices.Index(troubles, kind) }

// trouble says what is wrong with the rule at a place in the order, the worst if it is several
// things.
func (h *household) trouble(at int, allLimits []rules.Limits) *Trouble {
	list := h.filer.Rules() // with a currency on every amount
	r := list[at]
	l := allLimits[at]
	out := Trouble{RuleID: r.ID, Rule: l.Text}
	switch {
	case h.category(r.SetCategoryID).Gone:
		out.Kind = CategoryGone
	case choice(h.accounts, r.SetBillAccountID).Gone, choice(h.accounts, l.AccountID).Gone, slices.ContainsFunc(l.Kept, func(k rules.Kept) bool {
		return k.Kind == KeptOther && choice(h.accounts, k.Text).Gone
	}):
		out.Kind = AccountGone
	case choice(h.members, r.SetMemberID).Gone:
		out.Kind = MemberGone
	case !l.Readable():
		out.Kind = Unreadable
	default:
		for i, other := range list[:at] {
			switch {
			case rules.Same(other, r):
				out.Kind = Double
			case rules.Hides(other, r):
				out.Kind = Hidden
			default:
				continue
			}
			out.OtherID, out.Other = other.ID, allLimits[i].Text
			return &out
		}
		return nil
	}
	return &out
}

// matches reports whether a row says something somewhere.
func (row Row) matches(search string) bool {
	search = strings.ToLower(strings.TrimSpace(search))
	says := []string{row.Text, row.Does.Category.Name, row.Does.Member.Name, row.Does.Pays.Name, row.Does.Rename, row.Limits.Account.Name}
	says = append(says, row.Does.Tags...)
	for _, k := range row.Limits.Kept {
		says = append(says, k.Text)
	}
	return slices.ContainsFunc(says, func(s string) bool { return strings.Contains(strings.ToLower(s), search) })
}

func (s service) Rule(ctx context.Context, id string, limit int) (Details, error) {
	now, today := s.k.Now(), s.k.Today()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Details, error) {
		if _, err := kernel.Require(r, kernel.Rules, id); err != nil {
			return Details{}, err
		}
		h, err := load(r, now, today)
		if err != nil {
			return Details{}, err
		}
		var out Details
		for _, t := range h.transactions {
			if !h.filer.Decide(t).Decides(id) {
				continue
			}
			if out.Total++; out.Total == 1 {
				out.Last = t.Date
			}
			if h.day(t).Before(h.since) {
				continue
			}
			if out.Count++; out.Count <= limit {
				out.Transactions = append(out.Transactions, h.transaction(t))
			}
		}
		out.Row, err = h.row(r, slices.IndexFunc(h.Rules, func(rule rules.Rule) bool { return rule.ID == id }), out.Count)
		return out, err
	})
}

func (h *household) transaction(t domain.Transaction) Transaction {
	out := Transaction{ID: t.ID, Payee: h.shown(t), Day: t.Date, Amount: t.Amount, Split: t.HasSplits()}
	if !out.Split {
		out.Category = h.category(t.CategoryID)
	}
	return out
}
