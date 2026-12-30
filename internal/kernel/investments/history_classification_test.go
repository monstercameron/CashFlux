// SPDX-License-Identifier: MIT

package investments_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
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
		{
			name:         "spanish plusvalias without flag",
			gainID:       "cat-user-plusvalias",
			lossID:       "cat-user-minusvalias",
			interestID:   "cat-user-rendimientos",
			gainName:     "Plusvalías",
			lossName:     "Minusvalías",
			interestName: "Rendimientos",
		},
		{
			name:         "spanish singular plusvalia and rendimiento without flag",
			gainID:       "cat-user-plusvalia",
			lossID:       "cat-user-minusvalia",
			interestID:   "cat-user-rendimiento",
			gainName:     "Plusvalía",
			lossName:     "Minusvalía",
			interestName: "Rendimiento",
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

func TestInvestmentReturnLossNotMisclassifiedAsFee(t *testing.T) {
	f, api := empty(t)
	f.Broken("seeds a negative adjustment in an income interest category to verify investment classification", integrity.CheckCategoryDirection)
	kerneltest.Seed(t, f, kernel.Accounts,
		account("k401", domain.TypeRetirement, usd(1000000), on(2025, 1, 1)),
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "cat-ret-loss", Name: "Investing losses", Kind: domain.KindExpense, InvestmentReturn: true},
		domain.Category{ID: "cat-ret-int", Name: "Interest", Kind: domain.KindIncome, InvestmentReturn: true},
		domain.Category{ID: "cat-ret-gain", Name: "Custom return", Kind: domain.KindIncome, InvestmentReturn: true},
		domain.Category{ID: "cat-margin", Name: "Margin interest", Kind: domain.KindExpense},
		domain.Category{ID: "cat-fees", Name: "Account fees", Kind: domain.KindExpense},
		domain.Category{ID: "cat-salary", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "cat-shop", Name: "Shopping", Kind: domain.KindExpense},
	)

	// Negative InvestmentReturn entry whose memo mentions "interest" and "fee" must remain a market
	// return loss, never misclassified as Fees or Out.
	lossWithChargeWords := entry("t-loss-words", "k401", on(2026, time.February, 10), usd(-35000))
	lossWithChargeWords.Desc = "Bond loss after interest rate fee shock"
	lossWithChargeWords.CategoryID = "cat-ret-loss"

	// Negative adjustment in an explicit InvestmentReturn "Interest" category must also remain a
	// return adjustment, not a fee.
	intReversal := entry("t-int-rev", "k401", on(2026, time.February, 11), usd(-5000))
	intReversal.CategoryID = "cat-ret-int"

	// Positive gain in a custom InvestmentReturn category must not be misclassified as Paid in.
	gain := entry("t-gain", "k401", on(2026, time.February, 12), usd(120000))
	gain.CategoryID = "cat-ret-gain"

	// Unflagged negative "Margin interest" and "Account fees" must still count as Fees.
	marginInt := entry("t-margin", "k401", on(2026, time.February, 13), usd(-4000))
	marginInt.CategoryID = "cat-margin"
	fee := entry("t-fee", "k401", on(2026, time.February, 14), usd(-1500))
	fee.CategoryID = "cat-fees"

	// Ordinary deposit and withdrawal.
	deposit := entry("t-dep", "k401", on(2026, time.February, 15), usd(60000))
	deposit.CategoryID = "cat-salary"
	withdraw := entry("t-wd", "k401", on(2026, time.February, 16), usd(-10000))
	withdraw.CategoryID = "cat-shop"

	kerneltest.Seed(t, f, kernel.Transactions,
		lossWithChargeWords, intReversal, gain, marginInt, fee, deposit, withdraw)

	r := page(t, api, investments.View{Months: 12}).Result
	if r == nil {
		t.Fatal("expected result")
	}
	if r.In != usd(60000) {
		t.Errorf("In = %v, want $600 (gains must not count as deposits)", r.In)
	}
	if r.Out != usd(10000) {
		t.Errorf("Out = %v, want $100 (losses/fees must not count as withdrawals)", r.Out)
	}
	if r.Fees != usd(5500) {
		t.Errorf("Fees = %v, want $55 (margin interest $40 + account fees $15; InvestmentReturn losses must not be fees)", r.Fees)
	}
	if r.Prices != usd(80000) {
		t.Errorf("Prices = %v, want $800 (+$1,200 gain - $350 loss - $50 interest reversal)", r.Prices)
	}
	if r.Earned != usd(74500) {
		t.Errorf("Earned = %v, want $745 ($800 net return - $55 fees)", r.Earned)
	}
	// Exact accounting identity: Start + In - Out + Income + Prices - Fees == Now.
	got := r.Start.Amount + r.In.Amount - r.Out.Amount + r.Income.Amount + r.Prices.Amount - r.Fees.Amount
	if got != r.Now.Amount {
		t.Errorf("accounting identity failed: %d != %d (result=%+v)", got, r.Now.Amount, *r)
	}
}

func TestInvestmentHistoryIgnoresStrayForeignCurrencyRows(t *testing.T) {
	f, api := empty(t)
	f.Broken("seeds a stray JPY row on a USD brokerage account to verify history ignores non-account currencies", integrity.CheckCurrencyMismatch)
	kerneltest.Seed(t, f, kernel.Accounts,
		account("brok", domain.TypeInvestment, usd(10_000_00), on(2025, 1, 1)),
	)
	stray := entry("t-stray-jpy", "brok", on(2026, time.February, 10), money.New(10_000, "JPY"))
	kerneltest.Seed(t, f, kernel.Transactions, stray)

	r := page(t, api, investments.View{Months: 12}).Result
	if r == nil {
		t.Fatal("expected result")
	}
	if r.Now != usd(10_000_00) || r.In != usd(0) || r.Earned != usd(0) {
		t.Fatalf("stray JPY row leaked into USD history: Now=%v In=%v Earned=%v", r.Now, r.In, r.Earned)
	}
}
