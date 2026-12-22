// SPDX-License-Identifier: MIT

package accounts

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

const (
	// groupingKey is where the grouping chosen last is saved.
	groupingKey = "cashflux:accounts-grouping"
	// isFolded is the saved value of a folded group.
	isFolded = "1"
)

// own runs a command that changes only how the person looks at the page.
func (s service) own(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditOwn, Plan: plan})
}

func (s service) SetFolded(ctx context.Context, groupID string, folded bool) (kernel.Receipt, error) {
	return s.own(ctx, "accounts.set-folded", func(tx *kernel.Tx) error {
		key := domain.AccountGroupCollapsedKey(groupID)
		if !folded {
			return kernel.ClearValue(tx, kernel.SettingValues, key)
		}
		return kernel.SetValue(tx, kernel.SettingValues, key, isFolded)
	})
}

func (s service) SetGrouping(ctx context.Context, by Grouping) (kernel.Receipt, error) {
	return s.own(ctx, "accounts.set-grouping", func(tx *kernel.Tx) error {
		if !by.known() {
			var problems kernel.Problems
			problems.Add("by", ProblemUnusable)
			return problems.Err()
		}
		return kernel.SetValue(tx, kernel.SettingValues, groupingKey, string(by))
	})
}

func (g Grouping) known() bool { return g == ByKind || g == ByBank || g == ByGroup }

// grouping is the way chosen last. Without one, or when the household has no groups any more, it is
// the household's own groups if there are any, and the kind of account otherwise.
func (b *books) grouping() (Grouping, error) {
	saved, _, err := kernel.Value(b.r, kernel.SettingValues, groupingKey)
	if err != nil {
		return "", err
	}
	by := Grouping(saved)
	switch {
	case by.known() && (by != ByGroup || len(b.groups) > 0):
		return by, nil
	case !by.known() && len(b.groups) > 0:
		return ByGroup, nil
	default:
		return ByKind, nil
	}
}
