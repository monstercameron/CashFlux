// SPDX-License-Identifier: MIT

package transactions

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/institution"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// choices returns what the filters can offer: what transactions of the household use.
func (b *books) choices() (Choices, error) {
	return kernel.Cached(b.r, "transactions.choices", "", choicesDeps, cloneChoices, b.choicesUncached)
}

func (b *books) choicesUncached() (Choices, error) {
	own, err := readChoiceBooks(b.r, b.now, b.today)
	if err != nil {
		return Choices{}, err
	}
	var out Choices
	used, kinds := map[string]bool{}, map[domain.AccountType]bool{}
	categories, sources, writtenTags := map[string]bool{}, map[domain.TxnSource]bool{}, map[string]string{}
	if err := kernel.Each(b.r, kernel.Transactions, func(t domain.Transaction) error {
		used[t.AccountID] = true
		for _, line := range t.Splits {
			categories[line.CategoryID] = true
		}
		if !t.HasSplits() {
			categories[t.CategoryID] = true
		}
		if t.Source != "" {
			sources[t.Source] = true
		}
		for _, tag := range t.Tags {
			tag = strings.TrimSpace(tag)
			if key := strings.ToLower(tag); key != "" && !domain.IsSystemTag(tag) && writtenTags[key] == "" {
				writtenTags[key] = tag
			}
		}
		out.Uneven = out.Uneven || len(t.Splits) > 0 && uneven(t)
		return nil
	}); err != nil {
		return Choices{}, err
	}
	for _, a := range own.accounts {
		if used[a.ID] {
			out.Accounts = append(out.Accounts, Choice{a.ID, a.Name})
			kinds[a.Type] = true
		}
	}
	if out.Banks, err = b.bankChoices(own.accounts, used); err != nil {
		return Choices{}, err
	}
	for _, c := range own.categories { // a parent is offered for what is in its sub-categories
		if categories[c.ID] && c.ParentID != "" {
			categories[c.ParentID] = true
		}
	}
	out.Categories = slices.DeleteFunc(own.tree(), func(c Choice) bool { return !categories[c.ID] })
	var tags []string
	if len(writtenTags) > 0 {
		tags = make([]string, 0, len(writtenTags))
		for _, key := range slices.Sorted(maps.Keys(writtenTags)) {
			tags = append(tags, writtenTags[key])
		}
	}
	out.Members, out.Tags = own.memberChoices(), tags
	out.Kinds, out.Sources = slices.Sorted(maps.Keys(kinds)), slices.Sorted(maps.Keys(sources))
	budgets, err := kernel.List(b.r, kernel.Budgets)
	if err != nil {
		return Choices{}, err
	}
	for _, budget := range byName(budgets, func(v domain.Budget) (string, string) { return v.Name, v.ID }) {
		out.Budgets = append(out.Budgets, Choice{budget.ID, budget.Name})
	}
	recurring, err := kernel.List(b.r, kernel.Recurring)
	if err != nil {
		return Choices{}, err
	}
	for _, item := range byName(recurring, func(v domain.Recurring) (string, string) { return v.Label, v.ID }) {
		out.Bills = append(out.Bills, Choice{item.ID, item.Label})
	}
	out.Events, err = own.events()
	return out, err
}

func readChoiceBooks(r kernel.Reader, now, today time.Time) (*books, error) {
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	categories, err := kernel.List(r, kernel.Categories)
	if err != nil {
		return nil, err
	}
	members, err := kernel.List(r, kernel.Members)
	if err != nil {
		return nil, err
	}
	return &books{
		r: r, now: now, today: today,
		accounts:   byName(accounts, func(a domain.Account) (string, string) { return a.Name, a.ID }),
		categories: categories,
		members:    byName(members, func(m domain.Member) (string, string) { return m.Name, m.ID }),
	}, nil
}

// bankBook resolves each account's bank by InstitutionID or, when absent, by Account.Institution,
// merging typed names that match a directory record (same rule as internal/kernel/accounts).
type bankBook struct {
	byID   map[string]domain.Institution
	byName map[string]domain.Institution
}

func newBankBook(records []domain.Institution) bankBook {
	sorted := slices.Clone(records)
	institution.SortByName(sorted)
	out := bankBook{byID: domain.InstitutionByID(sorted), byName: map[string]domain.Institution{}}
	for _, record := range sorted {
		if clean := record.CleanName(); clean != "" {
			key := institution.GroupID(clean)
			if _, exists := out.byName[key]; !exists {
				out.byName[key] = record
			}
		}
	}
	return out
}

func (k bankBook) of(account domain.Account) Choice {
	if record, ok := k.byID[account.InstitutionID]; ok {
		return Choice{ID: record.ID, Name: record.Name}
	}
	name := strings.TrimSpace(account.Institution)
	if name == "" {
		return Choice{}
	}
	key := institution.GroupID(name)
	if record, ok := k.byName[key]; ok {
		return Choice{ID: record.ID, Name: record.Name}
	}
	return Choice{ID: key, Name: name}
}

func (b *books) bankChoices(accounts []domain.Account, used map[string]bool) ([]Choice, error) {
	institutions, err := kernel.List(b.r, kernel.Institutions)
	if err != nil {
		return nil, err
	}
	book := newBankBook(institutions)
	seen := map[string]Choice{}
	for _, a := range accounts {
		if !used[a.ID] {
			continue
		}
		if bank := book.of(a); bank.ID != "" {
			seen[bank.ID] = bank
		}
	}
	out := make([]Choice, 0, len(seen))
	for _, bank := range seen {
		out = append(out, bank)
	}
	slices.SortFunc(out, func(x, y Choice) int {
		if c := strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)); c != 0 {
			return c
		}
		return strings.Compare(x.ID, y.ID)
	})
	return out, nil
}

func (b *books) events() ([]Choice, error) {
	events, err := kernel.List(b.r, kernel.Events)
	if err != nil {
		return nil, err
	}
	var out []Choice
	for _, e := range byName(events, func(v domain.Event) (string, string) { return v.Name, v.ID }) {
		out = append(out, Choice{e.ID, e.Name})
	}
	return out, nil
}
