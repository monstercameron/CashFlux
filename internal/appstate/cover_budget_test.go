// SPDX-License-Identifier: MIT

package appstate

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func sharedBudget(idStr, name, catID string, limit int64) domain.Budget {
	return domain.Budget{
		ID: idStr, Name: name, CategoryID: catID, Period: domain.PeriodMonthly,
		Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, Limit: money.New(limit, "USD"),
	}
}
