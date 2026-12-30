// SPDX-License-Identifier: MIT

package categories_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCategoryDetailsReportsOtherSideAmount(t *testing.T) {
	ctx := t.Context()
	f, api := empty(t)
	f.Broken("spending filed in an income category tests Details.Other", integrity.CheckCategoryDirection)
	kerneltest.Seed(t, f, kernel.Categories,
		spending("shop", "Shopping", ""),
		spending("clothes", "Clothes", "shop"),
		income("salary", "Salary", ""),
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		row("buy", day(2026, time.February, 1), "shop", -100_00),
		row("ret", day(2026, time.February, 2), "shop", 40_00),
		row("sub-ret", day(2026, time.February, 3), "clothes", 25_00),
		domain.Transaction{ID: "mb", AccountID: "bank", Date: day(2026, time.February, 4), Payee: "mb", CategoryID: "shop", Amount: money.New(10_00, "USD"), MoneyBack: true},
		row("fee", day(2026, time.February, 5), "salary", -15_00),
	)

	shop, err := api.Category(ctx, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if shop.Other == nil || shop.Other.Amount.Amount != 65_00 {
		t.Fatalf("shop.Other = %+v, want $65.00", shop.Other)
	}
	salary, err := api.Category(ctx, "salary")
	if err != nil {
		t.Fatal(err)
	}
	if salary.Other == nil || salary.Other.Amount.Amount != 15_00 {
		t.Fatalf("salary.Other = %+v, want $15.00", salary.Other)
	}
}
