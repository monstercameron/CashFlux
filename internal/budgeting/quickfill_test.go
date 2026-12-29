package budgeting

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func expenseOn(cat string, date time.Time, minor int64) domain.Transaction {
	return domain.Transaction{
		ID:         "t-" + cat + "-" + date.Format("20060102"),
		CategoryID: cat,
		Date:       date,
		Amount:     money.New(-minor, "USD"),
	}
}

// fillAmounts indexes a QuickFills result by key.
func fillAmounts(fills []QuickFill) map[string]int64 {
	got := map[string]int64{}
	for _, f := range fills {
		got[f.Key] = f.Amount.Amount
	}
	return got
}
