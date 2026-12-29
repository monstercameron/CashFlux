// SPDX-License-Identifier: MIT

package budgeting

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func monthlyBudget(id, cat string, limit int64) domain.Budget {
	return domain.Budget{ID: id, CategoryID: cat, Period: domain.PeriodMonthly, Limit: money.New(limit, "USD")}
}
