// SPDX-License-Identifier: MIT

package budgetview

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// IncomeSource is a selectable income-category fact. Minor is an independently
// rounded monthly average in the input rate table's base currency. It is only
// available when Known is true; known zero and unknown income remain distinct.
type IncomeSource struct {
	CategoryID string
	Name       string
	Minor      int64
	Known      bool
}

// IncomeSourceInput supplies explicit snapshots and the basis month's boundary.
// Months below one use one full trailing month. UncategorizedName is the current
// display label, which participates in the existing name tie-break ordering.
type IncomeSourceInput struct {
	Transactions      []domain.Transaction
	Categories        []domain.Category
	Rates             currency.Rates
	MonthStart        time.Time
	Months            int
	UncategorizedName string
}

// IncomeSourceModel keeps average availability independent of ranking facts.
// On amount failure, income-category metadata remains available for existing
// manual selections, but its rows are never represented as known zero history.
type IncomeSourceModel struct {
	Rows               []IncomeSource
	AmountErr, RankErr error
}
