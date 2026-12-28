// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

func (v View) check() error {
	var problems kernel.Problems
	if !slices.Contains(Windows(), v.Months) {
		problems.Add("months", ProblemView)
	}
	chosen := 0
	for _, id := range []string{v.AccountID, v.GroupID, v.MemberID} {
		if id != "" {
			chosen++
		}
	}
	if chosen > 1 {
		problems.Add("view", ProblemView)
	}
	return problems.Err()
}

// belongs reports whether an account is in the view of a member, who owns it or a part of it, or of the
// Household, which has what is shared.
func belongs(account domain.Account, memberID string) bool {
	if memberID == Household {
		return account.InViewOf(Household)
	}
	return account.OwnedBy(memberID)
}

// shown returns the active investment accounts of a view, all accounts matching the view's filter
// (including archived ones, for past sales), and the name of its filter.
func (b *books) shown(view View) (active, history []domain.Account, name string, err error) {
	inView := func(domain.Account) bool { return true }
	switch {
	case view.AccountID != "":
		account, ok := b.account(view.AccountID)
		if !ok {
			return nil, nil, "", notFound(kernel.Accounts, view.AccountID)
		}
		name = account.Name
		inView = func(a domain.Account) bool { return a.ID == view.AccountID }
	case view.GroupID != "":
		group, err := kernel.Require(b.r, kernel.AccountGroups, view.GroupID)
		if err != nil {
			return nil, nil, "", err
		}
		name = group.Name
		inView = func(a domain.Account) bool { return slices.Contains(group.AccountIDs, a.ID) }
	case view.MemberID != "":
		if view.MemberID != Household {
			member, err := kernel.Require(b.r, kernel.Members, view.MemberID)
			if err != nil {
				return nil, nil, "", err
			}
			name = member.Name
		}
		inView = func(a domain.Account) bool { return belongs(a, view.MemberID) }
	}
	active = slices.DeleteFunc(slices.Clone(b.accounts), func(a domain.Account) bool { return !inView(a) })
	history = slices.DeleteFunc(slices.Clone(b.allAccounts), func(a domain.Account) bool { return !inView(a) })
	return active, history, name, nil
}

// scopes are the filters that make sense for this household.
func (b *books) scopes() (Scopes, error) {
	var out Scopes
	members, err := kernel.List(b.r, kernel.Members)
	if err != nil {
		return out, err
	}
	groups, err := kernel.List(b.r, kernel.AccountGroups)
	if err != nil {
		return out, err
	}
	hasSales := make(map[string]bool, len(b.sales))
	for _, sale := range b.sales {
		hasSales[sale.AccountID] = true
	}
	relevant := slices.DeleteFunc(slices.Clone(b.allAccounts), func(a domain.Account) bool {
		return !invested(a) && !hasSales[a.ID]
	})
	owns := func(id string) bool {
		return slices.ContainsFunc(relevant, func(a domain.Account) bool { return belongs(a, id) })
	}
	slices.SortStableFunc(members, func(x, y domain.Member) int { return compareNames(x.Name, y.Name) })
	if slices.ContainsFunc(members, func(m domain.Member) bool { return owns(m.ID) }) {
		for _, member := range members {
			out.Members = append(out.Members, Choice{member.ID, member.Name})
		}
	}
	if owns(Household) {
		out.Members = append(out.Members, Choice{ID: Household})
	}
	if len(out.Members) < 2 {
		out.Members = nil
	}
	slices.SortFunc(groups, func(x, y domain.AccountGroup) int {
		return cmp.Or(cmp.Compare(x.Order, y.Order), cmp.Compare(x.Name, y.Name), cmp.Compare(x.ID, y.ID))
	})
	for _, group := range groups {
		if slices.ContainsFunc(relevant, func(a domain.Account) bool { return slices.Contains(group.AccountIDs, a.ID) }) {
			out.Groups = append(out.Groups, Choice{group.ID, group.Name})
		}
	}
	if len(b.accounts) > 1 {
		for _, account := range b.accounts {
			out.Accounts = append(out.Accounts, Choice{account.ID, account.Name})
		}
	}
	return out, nil
}
