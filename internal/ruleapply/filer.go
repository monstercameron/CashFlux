// SPDX-License-Identifier: MIT

// Package ruleapply does with a household's transactions what its rules decide. Filer is the one
// place for that, so that a preview, a count and the filing itself can never disagree.
package ruleapply

import (
	"cmp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/moneyback"
	"github.com/monstercameron/CashFlux/internal/payeealias"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// Household is what the rules of a household depend on.
type Household struct {
	Rules      []rules.Rule
	Categories []domain.Category
	Accounts   []domain.Account
	Members    []domain.Member
	// Names are the names the household chose for merchants.
	Names []domain.PayeeAlias
	// Currency is the household's base currency. Amount limits without one are in it.
	Currency string
}

// Filer decides what a household's rules do with a transaction, and does it. It is the only place
// where that happens: counting, trying out, entering, importing and going over past transactions
// all ask it. It is not safe for use by several goroutines at once.
type Filer struct {
	own, all   rules.List
	names      *payeealias.Resolver
	shown      map[string]string
	merchants  map[string]merchant
	categories map[string]bool
	income     map[string]bool
	accounts   map[string]domain.Account
	members    map[string]bool
}

type merchant struct{ shown, clean string }

// shortestName is how many letters a category's name needs to work as a rule. "Car" would also
// fit "Carl's Cafe".
const shortestName = 4

// New returns the Filer of a household.
func New(h Household) *Filer {
	f := &Filer{
		own:        rules.NewList(h.Rules, h.Currency),
		names:      payeealias.NewResolver(h.Names),
		shown:      make(map[string]string),
		merchants:  make(map[string]merchant),
		categories: make(map[string]bool, len(h.Categories)),
		income:     make(map[string]bool),
		accounts:   make(map[string]domain.Account, len(h.Accounts)),
		members:    make(map[string]bool, len(h.Members)),
	}
	for _, a := range h.Accounts {
		f.accounts[a.ID] = a
	}
	for _, m := range h.Members {
		f.members[m.ID] = true
	}
	var named []rules.Rule
	for _, c := range h.Categories {
		f.categories[c.ID] = true
		if c.Kind == domain.KindIncome {
			f.income[c.ID] = true
		}
		if name := strings.TrimSpace(c.Name); utf8.RuneCountInString(name) >= shortestName {
			named = append(named, rules.Rule{Match: name, SetCategoryID: c.ID})
		}
	}
	slices.SortFunc(named, func(a, b rules.Rule) int { // "Food delivery" before "Food"
		return cmp.Or(cmp.Compare(len(b.Match), len(a.Match)), strings.Compare(a.Match, b.Match), strings.Compare(a.SetCategoryID, b.SetCategoryID))
	})
	f.all = f.own.Then(named...)
	return f
}

// Rules returns the household's own rules in the order they run, with a currency on every amount
// limit. Do not change them.
func (f *Filer) Rules() []rules.Rule { return f.own.Rules() }

// HasCategory reports whether a category exists.
func (f *Filer) HasCategory(id string) bool { return f.categories[id] }

// Shown returns the display name the household sees for payee, without running
// processor-cleanup regexes when only the shown name is needed.
func (f *Filer) Shown(payee string) string {
	if s, ok := f.shown[payee]; ok {
		return s
	}
	s := f.names.Resolve(payee)
	f.shown[payee] = s
	return s
}

// Facts returns what a rule sees of a transaction.
func (f *Filer) Facts(t domain.Transaction) rules.Facts {
	m, ok := f.merchants[t.Payee]
	if !ok {
		m = merchant{shown: f.Shown(t.Payee), clean: rules.CleanPayee(t.Payee)}
		f.merchants[t.Payee] = m
	}
	return rules.Facts{
		Payee: t.Payee, Shown: m.shown, Clean: m.clean, Desc: t.Desc,
		Amount: t.Amount, AccountID: t.AccountID, Day: t.Date,
	}
}

// Concerns reports whether the rules look at a transaction at all: not at money moved between the
// household's own accounts, nor at a balance correction, which only a person can file.
func Concerns(t domain.Transaction) bool { return !t.IsTransfer() && !t.CorrectsBalance() }

// Decide says which rule decides what about a transaction, if the rules look at it at all. After
// the rules come the categories: one with a name of four letters or more is chosen for what is
// named like it, and then the deciding rule has no id.
//
// What a rule sends into a category, to an account or to a member that is gone is decided by no
// one: a later rule would only guess. The same goes for money back and a category for income, which it
// cannot have (package moneyback).
func (f *Filer) Decide(t domain.Transaction) rules.Decision { return f.decide(f.all, t) }

func (f *Filer) decide(list rules.List, t domain.Transaction) rules.Decision {
	if !Concerns(t) {
		return rules.Decision{}
	}
	d := list.Decide(f.Facts(t))
	if r := d.By(rules.SetsCategory); r != nil {
		kind := domain.KindExpense
		if f.income[r.SetCategoryID] {
			kind = domain.KindIncome
		}
		if !f.categories[r.SetCategoryID] || !t.CategoryFits(kind) {
			d.Drop(rules.SetsCategory)
		}
	}
	if r := d.By(rules.SetsBill); r != nil {
		if _, there := f.accounts[r.SetBillAccountID]; !there {
			d.Drop(rules.SetsBill)
		}
	}
	if r := d.By(rules.SetsMember); r != nil && !f.members[r.SetMemberID] {
		d.Drop(rules.SetsMember)
	}
	return d
}

// File fills in a new transaction. What the person has chosen stays: the rules give a category,
// tags, an owner or a bill only where there is none, and no category to a transaction that is
// split over several. Money that comes in under a category for spending is then marked as money back
// (package moneyback). The decision says which rule did what.
func (f *Filer) File(t domain.Transaction) (domain.Transaction, rules.Decision) {
	d := f.Decide(t)
	f.fill(&t, d)
	if r := d.By(rules.AddsTags); r != nil && len(t.Tags) == 0 {
		t.Tags = slices.Clone(r.SetTags)
	}
	replaceDetails(&t, d)
	return t, d
}

// under files a transaction in a category.
func (f *Filer) under(t *domain.Transaction, categoryID string) {
	moneyback.File(t, categoryID, f.accounts[t.AccountID], func(id string) (bool, bool) { return f.income[id], f.categories[id] })
}

// fill sets what is missing.
func (f *Filer) fill(t *domain.Transaction, d rules.Decision) {
	if r := d.By(rules.SetsCategory); r != nil && t.CategoryID == "" && !t.HasSplits() {
		f.under(t, r.SetCategoryID)
	}
	if r := d.By(rules.SetsMember); r != nil && t.IsUnassigned() {
		t.SetOwners([]string{r.SetMemberID})
	}
	if r := d.By(rules.SetsBill); r != nil && t.BillAccountID == "" {
		t.BillAccountID = r.SetBillAccountID
	}
}

func replaceDetails(t *domain.Transaction, d rules.Decision) {
	if r := d.By(rules.Renames); r != nil {
		t.Desc = r.RenameDesc
	}
	t.Reviewed = t.Reviewed || d.By(rules.MarksReviewed) != nil
	t.ExcludeFromReports = t.ExcludeFromReports || d.By(rules.LeavesOut) != nil
}

// How says what going over a past transaction may change.
type How string

// The ways to go over past transactions.
const (
	// FillIn sets a category, a member and a bill where there is none, and adds tags.
	FillIn How = "fill"
	// Replace also replaces the category and the description, marks as reviewed and leaves out of
	// budgets and reports.
	Replace How = "change"
)

// Past reports whether the rules may go over a past transaction. They leave alone what somebody
// has reviewed or split.
func Past(t domain.Transaction) bool { return Concerns(t) && !t.Reviewed && !t.HasSplits() }

// Refile goes over a past transaction and reports whether anything changed. With a rule's id only
// what that rule decides is done, else what any of the household's own rules decides. Doing it a
// second time changes nothing.
func (f *Filer) Refile(t domain.Transaction, how How, ruleID string) (domain.Transaction, bool) {
	if !Past(t) {
		return t, false
	}
	d := f.decide(f.own, t)
	if ruleID != "" {
		d.Keep(ruleID)
	}
	before := t
	if r := d.By(rules.SetsCategory); r != nil && how == Replace {
		f.under(&t, r.SetCategoryID)
	}
	f.fill(&t, d)
	if r := d.By(rules.AddsTags); r != nil {
		t.Tags = withTags(t.Tags, r.SetTags)
	}
	if how == Replace {
		replaceDetails(&t, d)
	}
	changed := t.CategoryID != before.CategoryID || t.BillAccountID != before.BillAccountID || t.Desc != before.Desc ||
		t.Reviewed != before.Reviewed || t.ExcludeFromReports != before.ExcludeFromReports ||
		before.IsUnassigned() != t.IsUnassigned() || len(t.Tags) != len(before.Tags)
	return t, changed
}

// withTags returns tags with those of more that are missing.
func withTags(tags, more []string) []string {
	out := slices.Clip(tags)
	for _, tag := range more {
		if tag = strings.TrimSpace(tag); tag != "" && !slices.Contains(out, tag) {
			out = append(out, tag)
		}
	}
	return out
}
