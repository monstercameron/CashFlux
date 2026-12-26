// SPDX-License-Identifier: MIT

package investments_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestInvestmentReturnCategoryClassificationAndBalance(t *testing.T) {
	cases := []struct {
		name         string
		gainName     string
		lossName     string
		gainFlag     bool
		lossFlag     bool
		interestFlag bool
		interestName string
		gainID       string
		lossID       string
		interestID   string
	}{
		{
			name:         "english flagged categories",
			gainID:       "cat-g",
			lossID:       "cat-l",
			interestID:   "cat-i",
			gainName:     "Investing gains",
			lossName:     "Investing losses",
			interestName: "Interest",
			gainFlag:     true,
			lossFlag:     true,
			interestFlag: true,
		},
		{
			name:         "spanish renamed flagged categories",
			gainID:       "cat-custom-g",
			lossID:       "cat-custom-l",
			interestID:   "cat-custom-i",
			gainName:     "Ganancias de inversión",
			lossName:     "Pérdidas de inversión",
			interestName: "Intereses",
			gainFlag:     true,
			lossFlag:     true,
			interestFlag: true,
		},
		{
			name:         "spanish renamed without flag",
			gainID:       "cat-custom-g",
			lossID:       "cat-custom-l",
			interestID:   "cat-custom-i",
			gainName:     "Ganancias de inversión",
			lossName:     "Pérdidas de inversión",
			interestName: "Intereses",
		},
		{
			name:         "sample ids with arbitrary names",
			gainID:       "cat-investing-income",
			lossID:       "cat-investing-loss",
			interestID:   "cat-interest",
			gainName:     "Rendimientos XYZ",
			lossName:     "Caídas XYZ",
			interestName: "Cupón XYZ",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, api := empty(t)
			kerneltest.Seed(t, f, kernel.Accounts,
				account("k401", domain.TypeRetirement, usd(1000000), on(2025, 1, 1)),
			)
			kerneltest.Seed(t, f, kernel.Categories,
				domain.Category{ID: tc.gainID, Name: tc.gainName, Kind: domain.KindIncome, InvestmentReturn: tc.gainFlag},
				domain.Category{ID: tc.lossID, Name: tc.lossName, Kind: domain.KindExpense, InvestmentReturn: tc.lossFlag},
				domain.Category{ID: tc.interestID, Name: tc.interestName, Kind: domain.KindIncome, InvestmentReturn: tc.interestFlag},
				domain.Category{ID: "cat-salary", Name: "Salary", Kind: domain.KindIncome},
				domain.Category{ID: "cat-shopping", Name: "Shopping", Kind: domain.KindExpense},
			)
			gainTxn := entry("t-gain", "k401", on(2026, time.February, 10), usd(1050000))
			gainTxn.CategoryID = tc.gainID
			lossTxn := entry("t-loss", "k401", on(2026, time.February, 15), usd(-38000))
			lossTxn.CategoryID = tc.lossID
			interestTxn := entry("t-int", "k401", on(2026, time.February, 20), usd(25000))
			interestTxn.CategoryID = tc.interestID
			salaryTxn := entry("t-sal", "k401", on(2026, time.February, 1), usd(50000))
			salaryTxn.CategoryID = "cat-salary"
			shopTxn := entry("t-shop", "k401", on(2026, time.February, 5), usd(-20000))
			shopTxn.CategoryID = "cat-shopping"
			// Pre-window anchor transaction so window opens before February 2026.
			anchor := entry("t-anchor", "k401", on(2025, time.January, 2), usd(180000))
			anchor.CategoryID = "cat-salary"
			kerneltest.Seed(t, f, kernel.Transactions, anchor, salaryTxn, shopTxn, gainTxn, lossTxn, interestTxn)

			for _, months := range investments.Windows() {
				p := page(t, api, investments.View{Months: months})
				if p.Result == nil {
					t.Fatalf("months=%d: nil result", months)
				}
				r := p.Result
				got := r.Start.Amount + r.In.Amount - r.Out.Amount + r.Income.Amount + r.Prices.Amount - r.Fees.Amount
				if got != r.Now.Amount {
					t.Errorf("months=%d: does not balance: %d != %d (result=%+v)", months, got, r.Now.Amount, *r)
				}
				if months != 12 {
					continue
				}
				// Paid in = $1,800 (anchor) + $500 (salary) = $2,300? Wait: check window opening:
				// Anchor on 2025-01-02 is before 2025-03-18 (12m window open), so it is in Start!
				// Inside 12m window: In = $500 (salary), Out = $200 (shopping), Earned = +$10,500 - $380 + $250 = +$10,370.
				if r.In != usd(50000) {
					t.Errorf("In = %v, want $500", r.In)
				}
				if r.Out != usd(20000) {
					t.Errorf("Out = %v, want $200", r.Out)
				}
				if r.Earned != usd(1012000+25000) {
					t.Errorf("Earned = %v, want $10,370 (10,120 + 250 interest)", r.Earned)
				}
			}
		})
	}
}

func TestMarketReturnCategoryMatchesWholeWordsOnly(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		account("k401", domain.TypeRetirement, usd(1000000), on(2025, 1, 1)),
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "cat-hobbies", Name: "Hobbies & interests", Kind: domain.KindExpense},
		domain.Category{ID: "cat-pin", Name: "Pinterest shop", Kind: domain.KindIncome},
		domain.Category{ID: "cat-real-int", Name: "Interest", Kind: domain.KindIncome},
	)
	hobby := entry("t-hobby", "k401", on(2026, time.February, 10), usd(-15000))
	hobby.CategoryID = "cat-hobbies"
	pin := entry("t-pin", "k401", on(2026, time.February, 12), usd(40000))
	pin.CategoryID = "cat-pin"
	realInt := entry("t-int", "k401", on(2026, time.February, 15), usd(25000))
	realInt.CategoryID = "cat-real-int"
	kerneltest.Seed(t, f, kernel.Transactions, hobby, pin, realInt)

	p := page(t, api, investments.View{Months: 12})
	if p.Result == nil {
		t.Fatalf("expected result")
	}
	r := p.Result
	if r.Out != usd(15000) {
		t.Errorf("Hobbies & interests expense should be Out=$150, got %v", r.Out)
	}
	if r.In != usd(40000) {
		t.Errorf("Pinterest shop income should be In=$400, got %v", r.In)
	}
	if r.Earned != usd(25000) {
		t.Errorf("Interest should be Earned=$250, got %v", r.Earned)
	}
}
