// SPDX-License-Identifier: MIT

package budgetview

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func incomeSourceInput() IncomeSourceInput {
	return IncomeSourceInput{MonthStart: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), Rates: currency.Rates{Base: "USD"}, Months: 3,
		Categories: []domain.Category{{ID: "a", Name: "Alpha", Kind: domain.KindIncome}, {ID: "b", Name: "Beta", Kind: domain.KindIncome}, {ID: "empty", Name: "Zero", Kind: domain.KindIncome}, {ID: "expense", Name: "Expense", Kind: domain.KindExpense}}, UncategorizedName: "Uncategorized"}
}

func incomeSourceTransaction(id, category string, minor int64, at time.Time) domain.Transaction {
	return domain.Transaction{ID: id, CategoryID: category, Date: at, Amount: money.New(minor, "USD")}
}
