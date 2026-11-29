// SPDX-License-Identifier: MIT

package txnfilter

import (
	"math"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The Amount sort follows the printed figure: expenses carry a minus sign, income
// a plus sign, and a transfer neither, whichever of its legs the row carries.
func TestAmountSortOrdersTransfersByTheirUnsignedFigure(t *testing.T) {
	row := func(id string, minor int64, transferTo string) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "checking", TransferAccountID: transferTo, Amount: money.New(minor, "USD")}
	}
	rows := []domain.Transaction{
		row("pay", 470000, ""),
		row("transfer-out", -148000, "mortgage"),
		row("furniture", -185000, ""),
		row("side", 120000, ""),
		row("coffee", -675, ""),
		row("transfer-in", 500, "savings"),
		row("transfer-floor", math.MinInt64, "savings"),
	}
	got := []string{}
	for _, tx := range Apply(rows, Criteria{Sort: "amount", Dir: Asc}) {
		got = append(got, tx.ID)
	}
	want := []string{"furniture", "coffee", "transfer-in", "side", "transfer-out", "pay", "transfer-floor"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ascending amount order = %v, want %v", got, want)
	}
}
