// SPDX-License-Identifier: MIT

package design

import (
	"cmp"
	"context"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
)

// BudgetName is what a budget is called. The everyday amount of the flex method is a budget without a name of
// its own, so every page gets its name here.
func BudgetName(ctx context.Context, id, name string) string {
	if id == budgets.EverydayID {
		return cmp.Or(name, i18n.T(ctx, "web.budget.everyday"))
	}
	return name
}
