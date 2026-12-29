package budgetview

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
func usd() currency.Rates                      { return currency.Rates{Base: "USD"} }
func budget(id string, amount int64) domain.Budget {
	return domain.Budget{ID: id, Name: id, CategoryID: "c", Period: domain.PeriodMonthly, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Limit: money.New(amount, "USD")}
}
func tr(key string, args ...any) string { return fmt.Sprint(append([]any{key}, args...)...) }

func FuzzSelectionToggle(t *testing.F) {
	t.Add("a", true)
	t.Add("", false)
	t.Fuzz(func(t *testing.T, key string, on bool) {
		initial := map[string]bool{key: on}
		once := ToggleSelection(initial, key, false)
		twice := ToggleSelection(once, key, false)
		if !reflect.DeepEqual(twice, initial) {
			t.Fatal(initial, twice)
		}
	})
}
