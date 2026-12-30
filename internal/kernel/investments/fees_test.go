// SPDX-License-Identifier: MIT

package investments_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// A fund with a fee and without a price takes an amount that nobody knows. The page names it and does not
// leave it out of the yearly sum without a word.
func TestAFeeWithoutAPriceIsNamed(t *testing.T) {
	f, api := invested(t)
	fund, free, stock := holding("fund", "broker", 10, 80000, 0), holding("free", "broker", 10, 80000, 0), holding("stock", "broker", 10, 80000, 10000)
	fund.ExpenseRatioBps, stock.ExpenseRatioBps = 100, 50
	free.YearlyFee = new(quantity.Decimal)
	kerneltest.Seed(t, f, kernel.Holdings, fund, free)
	fees := page(t, api, investments.View{}).Fees
	if len(fees.Unpriced) != 1 || fees.Unpriced[0] != (investments.Fee{HoldingID: "fund", Name: "Fund fund", Percent: 100_000_000}) || fees.Unknown != 0 || !fees.Yearly.Amount.IsZero() {
		t.Errorf("without any price: %+v", fees)
	}
	kerneltest.Seed(t, f, kernel.Holdings, stock)
	fees = page(t, api, investments.View{}).Fees
	if len(fees.Unpriced) != 1 || len(fees.Rows) != 2 || fees.Yearly.Amount != usd(500) {
		t.Errorf("with the price of another: %+v", fees)
	}
}
