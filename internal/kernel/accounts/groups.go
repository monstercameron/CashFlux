// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// inOrder compares two groups by the place that the household gave them.
func inOrder(x, y domain.AccountGroup) int {
	return cmp.Or(cmp.Compare(x.Order, y.Order), cmp.Compare(x.Name, y.Name), cmp.Compare(x.ID, y.ID))
}

func (s service) Groups(ctx context.Context) (Groups, error) {
	out, err := kernel.Query(ctx, s.k, readGroups)
	out.CanEdit = s.k.Allows(kernel.EditRecords)
	return out, err
}

func readGroups(r kernel.Reader) (Groups, error) {
	groups, err := kernel.List(r, kernel.AccountGroups)
	if err != nil {
		return Groups{}, err
	}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return Groups{}, err
	}
	slices.SortFunc(groups, inOrder)
	var out Groups
	for _, group := range groups {
		row := GroupRow{ID: group.ID, Name: group.Name}
		for _, account := range accounts {
			if !group.HasAccount(account.ID) {
				continue
			}
			row.Accounts++
			if account.Archived {
				row.Archived++
			}
		}
		out.Rows = append(out.Rows, row)
	}
	return out, nil
}

func (s service) GroupForm(ctx context.Context, groupID string) (GroupForm, error) {
	form, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (GroupForm, error) { return buildGroupForm(r, groupID) })
	form.CanEdit = s.k.Allows(kernel.EditRecords)
	return form, err
}

func buildGroupForm(r kernel.Reader, groupID string) (GroupForm, error) {
	var form GroupForm
	if groupID != "" {
		group, err := kernel.Require(r, kernel.AccountGroups, groupID)
		if err != nil {
			return GroupForm{}, err
		}
		form.GroupDraft = GroupDraft{ID: group.ID, Name: group.Name, AccountIDs: slices.Clone(group.AccountIDs)}
		if form.Stamp, err = kernel.StampOf(r, kernel.AccountGroups, groupID); err != nil {
			return GroupForm{}, err
		}
	}
	groups, err := kernel.List(r, kernel.AccountGroups)
	if err != nil {
		return GroupForm{}, err
	}
	accounts, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return GroupForm{}, err
	}
	for _, account := range accounts {
		if account.Archived {
			if slices.Contains(form.AccountIDs, account.ID) {
				form.Archived++
			}
			continue
		}
		choice := GroupChoice{AccountID: account.ID, Name: account.Name}
		for _, group := range groups {
			if group.ID != groupID && group.HasAccount(account.ID) {
				choice.OtherGroup = group.Name
			}
		}
		form.Choices = append(form.Choices, choice)
	}
	slices.SortStableFunc(form.Choices, func(a, b GroupChoice) int { return compareNames(a.Name, b.Name) })
	form.AccountIDs = slices.DeleteFunc(form.AccountIDs, func(id string) bool {
		return !slices.ContainsFunc(form.Choices, func(choice GroupChoice) bool { return choice.AccountID == id })
	})
	return form, nil
}

func (s service) AddGroup(ctx context.Context, draft GroupDraft) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.add-group", func(tx *kernel.Tx) error {
		existing, exists, err := kernel.Get(tx, kernel.AccountGroups, draft.ID)
		if err != nil {
			return err
		}
		group := domain.AccountGroup{ID: draft.ID, Order: existing.Order}
		if !exists {
			groups, err := kernel.List(tx, kernel.AccountGroups)
			if err != nil {
				return err
			}
			for _, other := range groups {
				group.Order = max(group.Order, other.Order)
			}
			group.Order++
		}
		if err := draft.fill(tx, &group, nil); err != nil {
			return err
		}
		if err := kernel.Create(tx, kernel.AccountGroups, group); err != nil {
			return err
		}
		return leaveOtherGroups(tx, group)
	})
}

func (s service) EditGroup(ctx context.Context, edit GroupEdit) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.edit-group", func(tx *kernel.Tx) error {
		group, err := kernel.RequireStamp(tx, kernel.AccountGroups, edit.ID, edit.Stamp)
		if err != nil {
			return err
		}
		if err := edit.fill(tx, &group, group.AccountIDs); err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.AccountGroups, group); err != nil {
			return err
		}
		return leaveOtherGroups(tx, group)
	})
}

func (s service) RemoveGroup(ctx context.Context, groupID string) (kernel.Receipt, error) {
	return s.do(ctx, "accounts.remove-group", func(tx *kernel.Tx) error {
		if _, err := kernel.Require(tx, kernel.AccountGroups, groupID); err != nil {
			return err
		}
		_, err := kernel.Delete(tx, kernel.AccountGroups, groupID)
		return err
	})
}

// fill checks a draft and writes it onto a group. The form does not offer archived accounts, so
// those among the earlier members stay.
func (d GroupDraft) fill(r kernel.Reader, group *domain.AccountGroup, earlier []string) error {
	var problems kernel.Problems
	group.Name = strings.TrimSpace(d.Name)
	if group.Name == "" {
		problems.Add("name", ProblemGroupName)
	}
	if err := problems.Err(); err != nil {
		return err
	}
	var members []string
	for _, id := range d.AccountIDs {
		if _, err := kernel.Require(r, kernel.Accounts, id); err != nil {
			return err
		}
		if !slices.Contains(members, id) {
			members = append(members, id)
		}
	}
	for _, id := range earlier {
		account, ok, err := kernel.Get(r, kernel.Accounts, id)
		if err != nil {
			return err
		}
		if ok && account.Archived && !slices.Contains(members, id) {
			members = append(members, id)
		}
	}
	group.AccountIDs = members
	return nil
}

// leaveOtherGroups takes a group's accounts out of every other group, so each account is in at
// most one.
func leaveOtherGroups(tx *kernel.Tx, group domain.AccountGroup) error {
	groups, err := kernel.List(tx, kernel.AccountGroups)
	if err != nil {
		return err
	}
	for _, other := range groups {
		if other.ID == group.ID || !slices.ContainsFunc(other.AccountIDs, group.HasAccount) {
			continue
		}
		other.AccountIDs = slices.DeleteFunc(slices.Clone(other.AccountIDs), group.HasAccount)
		if err := kernel.Put(tx, kernel.AccountGroups, other); err != nil {
			return err
		}
	}
	return nil
}

// stayInGroup leaves an account in the group where somebody put it since, when an Undo brings back an earlier group that
// had it. The commands themselves take it out of the others.
func stayInGroup(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.AccountGroups)
	if err != nil || !tx.Undoing() {
		return err
	}
	for _, d := range deltas {
		if d.After == nil {
			continue
		}
		groups, err := kernel.List(tx, kernel.AccountGroups)
		if err != nil {
			return err
		}
		group := *d.After
		group.AccountIDs = slices.DeleteFunc(slices.Clone(group.AccountIDs), func(id string) bool {
			return (d.Before == nil || !d.Before.HasAccount(id)) &&
				slices.ContainsFunc(groups, func(other domain.AccountGroup) bool { return other.ID != d.ID && other.HasAccount(id) })
		})
		if len(group.AccountIDs) == len(d.After.AccountIDs) {
			continue
		}
		if err := kernel.Put(tx, kernel.AccountGroups, group); err != nil {
			return err
		}
	}
	return nil
}

func compareNames(a, b string) int {
	return cmp.Or(strings.Compare(strings.ToLower(a), strings.ToLower(b)), strings.Compare(a, b))
}

// KeepOneGroup leaves every account in only one group: the one that comes first in the household's order. On one device
// a form sees to that. Two devices that each put an account into another group leave it in both when they meet. The
// groups stay, also one that has nothing left.
func KeepOneGroup(tx *kernel.Tx) error {
	groups, err := kernel.List(tx, kernel.AccountGroups)
	if err != nil {
		return err
	}
	slices.SortFunc(groups, inOrder)
	taken := map[string]bool{}
	for _, group := range groups {
		theirs := slices.DeleteFunc(slices.Clone(group.AccountIDs), func(id string) bool { return taken[id] })
		for _, id := range theirs {
			taken[id] = true
		}
		if len(theirs) == len(group.AccountIDs) {
			continue
		}
		group.AccountIDs = theirs
		if err := kernel.Put(tx, kernel.AccountGroups, group); err != nil {
			return err
		}
	}
	return nil
}
