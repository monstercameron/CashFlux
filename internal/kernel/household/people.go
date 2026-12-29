// SPDX-License-Identifier: MIT

package household

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/memberrole"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

func dateStyles() []string {
	var out []string
	for _, style := range prefs.DateStyles() {
		out = append(out, string(style))
	}
	return out
}

// ownFields returns the household's own fields for people.
func ownFields(r kernel.Reader) ([]customfields.Def, error) {
	defs, err := kernel.List(r, kernel.CustomFields)
	return customfields.Of(defs, "member"), err
}

func (f *facts) personForm(personID string) (PersonForm, error) {
	out := PersonForm{DateStyles: dateStyles()}
	var err error
	if out.Fields, err = ownFields(f.r); err != nil {
		return PersonForm{}, err
	}
	out.Edit.Role = domain.RoleAdmin
	if len(f.people) == 0 {
		out.Edit.Role = domain.RoleOwner
	}
	if personID != "" {
		m, err := kernel.Require(f.r, kernel.Members, personID)
		if err != nil {
			return PersonForm{}, err
		}
		out.Edit.PersonDraft = PersonDraft{ID: m.ID, Name: m.Name, Role: f.roles[m.ID], AccountID: m.Prefs.DefaultAccountID, DateStyle: m.Prefs.DateStyle, Custom: m.Custom}
		if out.Edit.Stamp, err = kernel.StampOf(f.r, kernel.Members, personID); err != nil {
			return PersonForm{}, err
		}
	}
	accounts, err := kernel.List(f.r, kernel.Accounts)
	if err != nil {
		return PersonForm{}, err
	}
	for _, account := range accounts {
		if !account.Archived || account.ID == out.Edit.AccountID {
			out.Accounts = append(out.Accounts, Choice{ID: account.ID, Name: account.Name})
		}
	}
	slices.SortStableFunc(out.Accounts, byName)
	return out, nil
}

func byName(a, b Choice) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
}

// savePerson checks a draft and stages the person. before is nil for a new one.
func (f *facts) savePerson(tx *kernel.Tx, draft PersonDraft, before *domain.Member) error {
	var problems kernel.Problems
	next := domain.Member{ID: draft.ID, Order: 1}
	if before != nil {
		next = *before
	} else if len(f.people) > 0 {
		next.Order = f.people[len(f.people)-1].Order + 1
	}
	next.IsDefault = next.IsDefault || before == nil && len(f.people) == 0
	next.Name, next.Role, next.Custom = strings.TrimSpace(draft.Name), draft.Role, draft.Custom
	if next.Name == "" {
		problems.Add("name", ProblemName)
	}
	var was domain.Member
	if before != nil {
		was = *before
	}
	if other, taken := kernel.Twin(kernel.Members, was, next, f.people, sameName); taken { // two devices may have added the same name
		problems.Add("name", ProblemNameTaken, other.Name)
	}
	switch {
	case !memberrole.Valid(draft.Role):
		problems.Add("role", ProblemRole)
	case draft.Role != domain.RoleOwner && !f.anotherOwner(draft.ID):
		problems.Add("role", ProblemLastOwner, next.Name)
	}
	if err := f.checkAccount(draft.AccountID, next.Prefs.DefaultAccountID, &problems); err != nil {
		return err
	}
	if draft.DateStyle != "" && draft.DateStyle != next.Prefs.DateStyle && !slices.Contains(dateStyles(), draft.DateStyle) {
		problems.Add("dateStyle", ProblemDateStyle)
	}
	next.Prefs.DefaultAccountID, next.Prefs.DateStyle = draft.AccountID, draft.DateStyle
	fields, err := ownFields(tx)
	if err != nil {
		return err
	}
	var priorCustom map[string]any
	if before != nil {
		priorCustom = before.Custom
	}
	for _, field := range fields {
		if len(customfields.ValidateChanged([]customfields.Def{field}, draft.Custom, priorCustom)) > 0 {
			problems.Add("custom."+field.Key, ProblemCustom, field.Label)
		}
	}
	if err := problems.Err(); err != nil {
		return err
	}
	if before != nil {
		err = kernel.Put(tx, kernel.Members, next)
	} else {
		// A second save finds the person in the list, so that place and mark say nothing about it.
		err = kernel.Create(tx, kernel.Members, next, func(m *domain.Member) { m.Order, m.IsDefault = 0, false })
	}
	if err != nil {
		return err
	}
	return f.keepRoles(tx, draft.ID)
}

// checkAccount refuses an account that is gone or put away, unless it is the one that was chosen.
func (f *facts) checkAccount(accountID, chosen string, problems *kernel.Problems) error {
	if accountID == "" || accountID == chosen {
		return nil
	}
	account, ok, err := kernel.Get(f.r, kernel.Accounts, accountID)
	if err == nil && (!ok || account.Archived) {
		problems.Add("accountId", ProblemAccount)
	}
	return err
}

// anotherOwner reports whether somebody other than personID is an owner.
func (f *facts) anotherOwner(personID string) bool {
	for id, role := range f.roles {
		if id != personID && role == domain.RoleOwner {
			return true
		}
	}
	return false
}

// keepRoles writes down the role of everybody whose saved role would now mean something else. A person
// saved without a role is an owner only as long as they are used for new entries, and choosing
// somebody for that must never change what anybody may do. except is the person whose role was set.
func (f *facts) keepRoles(tx *kernel.Tx, except string) error {
	members, err := kernel.List(tx, kernel.Members)
	if err != nil {
		return err
	}
	now := memberrole.Roles(members)
	for _, m := range members {
		was, known := f.roles[m.ID]
		if m.ID == except || !known || was == now[m.ID] {
			continue
		}
		m.Role = was
		if err := kernel.Put(tx, kernel.Members, m); err != nil {
			return err
		}
	}
	return nil
}

// useForNew marks one person, and nobody else.
func (f *facts) useForNew(tx *kernel.Tx, personID string) error {
	for _, m := range f.people {
		if want := m.ID == personID; m.IsDefault != want {
			m.IsDefault = want
			if err := kernel.Put(tx, kernel.Members, m); err != nil {
				return err
			}
		}
	}
	return f.keepRoles(tx, "")
}

// moveKey returns a copy of a map in which one key has moved to another. join is asked when the
// other key is taken; an empty to takes the key away.
func moveKey[V any](m map[string]V, from, to string, join func(a, b V) (V, error)) (map[string]V, error) {
	value, ok := m[from]
	if !ok {
		return m, nil
	}
	out := maps.Clone(m)
	delete(out, from)
	if to == "" {
		return out, nil
	}
	if taken, ok := out[to]; ok {
		var err error
		if value, err = join(taken, value); err != nil {
			return nil, err
		}
	}
	out[to] = value
	return out, nil
}
