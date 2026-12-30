// SPDX-License-Identifier: MIT

package investments_test

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/leanvectors"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

var invHistCurrencies = []string{"USD", "JPY", "KWD"}

func invInt64(t *testing.T, s string) int64 {
	t.Helper()
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		t.Fatalf("parseInt64(%q): %v", s, err)
	}
	return n
}

// TestPortfolioHistoryMatchesTheProvedModel compares investments.API.Page Result accounting
// (Start, In, Out, Income, Fees, Prices, Earned, Now) against
// formal/lean/CashFlux/HoldingsLedger.lean via formal/lean/vectors/holdings-ledger.tsv.
func TestPortfolioHistoryMatchesTheProvedModel(t *testing.T) {
	rows := leanvectors.Lines(t, "holdings-ledger.tsv")
	checked := 0
	fromDay := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)
	for i, line := range rows {
		f := strings.Split(line, "\t")
		if f[0] != "3" {
			continue
		}
		checked++
		if len(f) != 16 {
			t.Fatalf("row %d: got %d cols, want 16", i+1, len(f))
		}
		cur := invHistCurrencies[invInt64(t, f[1])]
		openBal := invInt64(t, f[2])
		dep, wit, div, fee, gain := invInt64(t, f[3]), invInt64(t, f[4]), invInt64(t, f[5]), invInt64(t, f[6]), invInt64(t, f[7])
		wantStart, wantIn, wantOut := invInt64(t, f[8]), invInt64(t, f[9]), invInt64(t, f[10])
		wantInc, wantFees, wantPrices := invInt64(t, f[11]), invInt64(t, f[12]), invInt64(t, f[13])
		wantEarned, wantNow := invInt64(t, f[14]), invInt64(t, f[15])

		fix := kerneltest.New(t)
		fix.Clock.Set(today.Add(12 * time.Hour))
		if _, err := fix.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.PutSettings(tx, settings.Settings{BaseCurrency: cur})
		}}); err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, fix, kernel.Accounts,
			domain.Account{
				ID: "inv", Name: "Brokerage", Class: domain.ClassAsset, Type: domain.TypeInvestment,
				Currency: cur, OpeningBalance: money.New(openBal, cur), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			},
			domain.Account{
				ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking,
				Currency: cur, OpeningBalance: money.New(0, cur), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			},
		)
		kerneltest.Seed(t, fix, kernel.Holdings, domain.Holding{
			ID: "h1", AccountID: "inv", Ticker: "VTI", Name: "Total Market", Shares: 10, Currency: cur,
		})
		kerneltest.Seed(t, fix, kernel.Categories,
			domain.Category{ID: "cat-invest-inc", Name: "Investment Income", Kind: domain.KindIncome, InvestmentReturn: true},
			domain.Category{ID: "cat-fee", Name: "Advisory Fee", Kind: domain.KindExpense},
		)
		txns := []domain.Transaction{
			// Anchor transaction on fromDay so ledger.FirstDay = fromDay.
			{ID: "anchor", AccountID: "inv", Date: fromDay, Amount: money.New(0, cur), Source: domain.TxnSourceManual, Desc: "Balance adjustment"},
		}
		if dep > 0 {
			txns = append(txns, domain.Transaction{ID: "dep", AccountID: "inv", Date: fromDay.AddDate(0, 0, 5), Amount: money.New(dep, cur)})
		}
		if wit > 0 {
			txns = append(txns,
				domain.Transaction{ID: "wit", AccountID: "inv", TransferAccountID: "chk", Date: fromDay.AddDate(0, 0, 8), Amount: money.New(-wit, cur)},
				domain.Transaction{ID: "wit-in", AccountID: "chk", TransferAccountID: "inv", Date: fromDay.AddDate(0, 0, 8), Amount: money.New(wit, cur)},
			)
		}
		if div > 0 {
			txns = append(txns, domain.Transaction{ID: "div", AccountID: "inv", Date: fromDay.AddDate(0, 0, 10), Amount: money.New(div, cur), CategoryID: "cat-invest-inc", HoldingID: "h1"})
		}
		if fee > 0 {
			txns = append(txns, domain.Transaction{ID: "fee", AccountID: "inv", Date: fromDay.AddDate(0, 0, 12), Amount: money.New(-fee, cur), CategoryID: "cat-fee", Desc: "Management fee"})
		}
		if gain != 0 {
			txns = append(txns, domain.Transaction{ID: "gain", AccountID: "inv", Date: fromDay.AddDate(0, 0, 15), Amount: money.New(gain, cur), Source: domain.TxnSourceManual, Desc: "Balance adjustment"})
		}
		// Future-dated distractor must NOT be counted!
		txns = append(txns, domain.Transaction{ID: "future", AccountID: "inv", Date: today.AddDate(0, 0, 1), Amount: money.New(999999, cur)})
		kerneltest.Seed(t, fix, kernel.Transactions, txns...)

		page, err := investments.New(fix.Kernel).Page(t.Context(), investments.View{Months: investments.AllTime, Adjustment: "Balance adjustment"})
		if err != nil {
			t.Fatalf("row %d: Page: %v", i+1, err)
		}
		r := page.Result
		if r == nil {
			t.Fatalf("row %d: Result is nil", i+1)
		}
		if r.Start.Amount != wantStart || r.In.Amount != wantIn || r.Out.Amount != wantOut ||
			r.Income.Amount != wantInc || r.Fees.Amount != wantFees || r.Prices.Amount != wantPrices ||
			r.Earned.Amount != wantEarned || r.Now.Amount != wantNow {
			t.Fatalf("row %d: Result=(start=%d,in=%d,out=%d,inc=%d,fees=%d,prices=%d,earned=%d,now=%d), want (%d,%d,%d,%d,%d,%d,%d,%d)",
				i+1, r.Start.Amount, r.In.Amount, r.Out.Amount, r.Income.Amount, r.Fees.Amount, r.Prices.Amount, r.Earned.Amount, r.Now.Amount,
				wantStart, wantIn, wantOut, wantInc, wantFees, wantPrices, wantEarned, wantNow)
		}
	}
	if checked < 15 {
		t.Fatalf("only checked %d kind-3 rows", checked)
	}
}
