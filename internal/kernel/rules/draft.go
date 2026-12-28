// SPDX-License-Identifier: MIT

package rules

import (
	"cmp"
	"context"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
)

func (s service) Form(ctx context.Context, seed Seed) (Form, error) {
	now, today := s.k.Now(), s.k.Today()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Form, error) {
		h, err := load(r, now, today)
		if err != nil {
			return Form{}, err
		}
		form := Form{Draft: Draft{Text: strings.TrimSpace(seed.Text), Currency: h.Currency}}
		if h.exists(seed.CategoryID) {
			form.Draft.Category = seed.CategoryID
		}
		switch {
		case seed.RuleID != "":
			rule, err := kernel.Require(r, kernel.Rules, seed.RuleID)
			if err != nil {
				return Form{}, err
			}
			if form.Draft.Stamp, err = kernel.StampOf(r, kernel.Rules, rule.ID); err != nil {
				return Form{}, err
			}
			h.fill(&form, rule)
		case seed.TransactionID != "":
			t, err := kernel.Require(r, kernel.Transactions, seed.TransactionID)
			if err != nil {
				return Form{}, err
			}
			form.Draft.Text = h.shown(t)
			if h.exists(t.CategoryID) && !t.HasSplits() {
				form.Draft.Category = t.CategoryID
			}
		}
		h.offer(&form)
		return form, nil
	})
}

// fill puts a saved rule into the form. What is gone is left empty, to be chosen again.
func (h *household) fill(form *Form, rule rules.Rule) {
	l := rule.Limits(h.Currency)
	d := &form.Draft
	d.ID, d.Text, d.Exact, d.Flow, d.From, d.To = rule.ID, l.Text, l.Fit == rules.Exactly, l.Flow, l.From, l.To
	d.Currency = cmp.Or(currencyOf(l.From), currencyOf(l.To), h.Currency)
	d.FirstDay, d.LastDay = l.FirstDay, l.LastDay
	d.AccountID, d.PaysID = present(h.accounts, l.AccountID), present(h.accounts, rule.SetBillAccountID)
	d.MemberID = present(h.members, rule.SetMemberID)
	if h.exists(rule.SetCategoryID) {
		d.Category = rule.SetCategoryID
	}
	d.Tags, d.Rename = slices.Clone(rule.SetTags), rule.RenameDesc
	d.Reviewed, d.LeaveOut = rule.SetReviewed, rule.SetExcludeFromReports
	form.Kept = h.kept(l)
	for _, k := range l.Kept {
		d.Kept = append(d.Kept, k.ID)
	}
}

func present(names map[string]string, id string) string {
	if _, ok := names[id]; !ok {
		return ""
	}
	return id
}

// offer fills in what can be chosen.
func (h *household) offer(form *Form) {
	form.Currencies = []string{h.Currency}
	for _, a := range h.Accounts {
		if a.Archived && a.ID != form.Draft.AccountID && a.ID != form.Draft.PaysID {
			continue
		}
		form.Accounts = append(form.Accounts, Choice{ID: a.ID, Name: a.Name})
		if a.Currency != "" && !slices.Contains(form.Currencies, a.Currency) {
			form.Currencies = append(form.Currencies, a.Currency)
		}
	}
	if c := form.Draft.Currency; !slices.Contains(form.Currencies, c) {
		form.Currencies = append(form.Currencies, c)
	}
	slices.Sort(form.Currencies[1:])
	for _, m := range h.Members {
		form.Members = append(form.Members, Choice{ID: m.ID, Name: m.Name})
	}
	slices.SortFunc(form.Accounts, byName)
	slices.SortFunc(form.Members, byName)
	var paths []Choice
	for _, c := range h.Categories {
		paths = append(paths, h.path(c.ID))
	}
	slices.SortFunc(paths, byName)
	for _, c := range paths {
		form.Categories = append(form.Categories, CategoryChoice{ID: c.ID, Path: c.Name, Kind: h.categories[c.ID].Kind})
	}
	form.Merchants = h.merchants(h.shown)
}

// merchants returns what the transactions are called, the most frequent first.
func (h *household) merchants(name func(domain.Transaction) string) []Choice {
	seen := make(map[string]int)
	first := make(map[string]string)
	for _, t := range h.transactions {
		n := name(t)
		key := strings.ToLower(n)
		if n == "" {
			continue
		}
		if seen[key]++; seen[key] == 1 {
			first[key] = n
		}
	}
	out := make([]Choice, 0, len(first))
	for _, n := range first {
		out = append(out, Choice{ID: n, Name: n})
	}
	slices.SortFunc(out, func(a, b Choice) int {
		return cmp.Or(cmp.Compare(seen[strings.ToLower(b.ID)], seen[strings.ToLower(a.ID)]), byName(a, b))
	})
	return out
}

// rule checks a draft and turns it into a record, with the category it needs when that is new.
// before is the saved rule, or an empty one.
func (h *household) rule(d Draft, before rules.Rule) (rules.Rule, *domain.Category, error) {
	var problems kernel.Problems
	limits, err := h.limitsOf(&problems, d, before)
	if err != nil {
		return rules.Rule{}, nil, err
	}
	r := before.WithLimits(limits)
	r.ID = d.ID
	category, create := h.categoryOf(&problems, d, before)
	r.SetCategoryID = category
	r.SetTags = cleanTags(d.Tags)
	r.RenameDesc = strings.TrimSpace(d.Rename)
	r.SetMemberID, r.SetBillAccountID = d.MemberID, d.PaysID
	r.SetReviewed, r.SetExcludeFromReports = d.Reviewed, d.LeaveOut
	if choice(h.members, d.MemberID).Gone {
		problems.Add("member", ProblemMember)
	}
	if choice(h.accounts, d.PaysID).Gone {
		problems.Add("pays", ProblemPays)
	}
	return r, create, problems.Err()
}

// countsIn reports whether a limit may be in this currency: there is such a one, or the rule had it before.
func (h *household) countsIn(code string, saved rules.Limits) bool {
	for _, bound := range []*money.Money{saved.From, saved.To} {
		if bound != nil && bound.Currency == code {
			return true
		}
	}
	return code != "" && (code == h.Currency || currency.Valid(code))
}

// limitsOf checks what a draft fits.
func (h *household) limitsOf(problems *kernel.Problems, d Draft, before rules.Rule) (rules.Limits, error) {
	saved := before.Limits(h.Currency)
	if d.Flow != saved.Flow && d.Flow != rules.EitherWay && d.Flow != rules.GoingOut && d.Flow != rules.ComingIn {
		return rules.Limits{}, kernel.ErrInvalid
	}
	l := rules.Limits{Text: strings.TrimSpace(d.Text), Flow: d.Flow, AccountID: d.AccountID}
	switch {
	case l.Text != "" && d.Exact:
		l.Fit = rules.Exactly
	case saved.Fit == rules.Inside && l.Text == saved.Text:
		l.Fit = rules.Inside
	}
	bounds := []struct {
		field string
		set   **money.Money
		value *money.Money
	}{{"from", &l.From, d.From}, {"to", &l.To, d.To}}
	for _, b := range bounds {
		switch {
		case b.value == nil:
		case b.value.IsNegative():
			problems.Add(b.field, ProblemAmount)
		case b.value.Currency != d.Currency || !h.countsIn(d.Currency, saved):
			problems.Add(b.field, ProblemCurrency)
		case b.value.ExceedsMax():
			problems.Add(b.field, ProblemTooLarge)
		default:
			value := *b.value
			*b.set = &value
		}
	}
	if l.From != nil && l.To != nil && l.From.Amount > l.To.Amount {
		problems.Add("to", ProblemOrder, *l.From)
	}
	if !d.FirstDay.IsZero() {
		l.FirstDay = dateutil.DayStart(d.FirstDay)
		problems.CheckDay("firstDay", l.FirstDay)
	}
	if !d.LastDay.IsZero() {
		l.LastDay = dateutil.DayStart(d.LastDay)
		problems.CheckDay("lastDay", l.LastDay)
		if l.LastDay.Before(l.FirstDay) {
			problems.Add("lastDay", ProblemLastDay, l.FirstDay)
		}
	}
	if choice(h.accounts, d.AccountID).Gone {
		problems.Add("account", ProblemAccount)
	}
	for _, id := range d.Kept {
		i := slices.IndexFunc(saved.Kept, func(k rules.Kept) bool { return k.ID == id })
		if i < 0 {
			return l, fmt.Errorf("%w: rule %q has no such limit", kernel.ErrConflict, before.ID)
		}
		l.Kept = append(l.Kept, saved.Kept[i])
	}
	if !l.Readable() {
		problems.Add("kept", ProblemKept)
	}
	if !l.Any() {
		problems.Add("text", ProblemLimits)
	}
	return l, nil
}

// categoryOf returns the id of the category a draft names, and the category itself when it has to
// be created.
func (h *household) categoryOf(problems *kernel.Problems, d Draft, before rules.Rule) (string, *domain.Category) {
	if h.exists(d.Category) {
		return d.Category, nil
	}
	name := catname.Normalize(d.Category)
	if name == "" {
		return "", nil
	}
	if d.Category == before.SetCategoryID || isID(d.Category) {
		problems.Add("category", ProblemCategory) // it was deleted while the form was open
		return "", nil
	}
	if c, ok := catname.Meant(h.Categories, name); ok {
		return c.ID, nil
	}
	c := domain.Category{ID: d.ID + "-category", Name: name, Kind: domain.KindExpense}
	if d.Flow == ComingIn {
		c.Kind = domain.KindIncome
	}
	for n := 2; h.categories[c.ID].ID != ""; n++ { // an earlier edit has made one already
		c.ID = d.ID + "-category-" + strconv.Itoa(n)
	}
	return c.ID, &c
}

// isID reports whether a text is an id kernel.NewID made, so that no category gets one as its name.
func isID(s string) bool {
	raw, err := hex.DecodeString(s)
	return err == nil && len(raw) == 16
}

func currencyOf(m *money.Money) string {
	if m == nil {
		return ""
	}
	return m.Currency
}

func cleanTags(tags []string) []string {
	var out []string
	for _, tag := range tags {
		if tag = strings.TrimSpace(tag); tag != "" && !slices.Contains(out, tag) {
			out = append(out, tag)
		}
	}
	return out
}
