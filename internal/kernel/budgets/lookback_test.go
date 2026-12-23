// SPDX-License-Identifier: MIT

package budgets_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/lookback"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What a budget counts is what Reports and Transactions show for the same categories and days: money
// back, split receipts in another currency, corrections and payments of later days included.
func TestBudgetsCountWhatReportsCount(t *testing.T) {
	f, api := lived(t)
	setRate(t, f, "EUR", 1.0837)
	back := spend("back", "food", date(time.March, 11), -4001)
	var rows []domain.Transaction
	for i, month := range []time.Month{time.January, time.February, time.March} {
		receipt := spend("receipt"+month.String(), "food", date(month, 7), 0)
		receipt.Amount, receipt.AccountID = money.New(-3997, "EUR"), "euros"
		rest := receipt.Amount.Amount
		for part, category := range []string{"dining", "home", "food", ""} {
			amount := -777 - int64(part+i)
			receipt.Splits = append(receipt.Splits, domain.CategorySplit{CategoryID: category, Amount: money.New(amount, "EUR")})
			rest -= amount
		}
		receipt.Splits = append(receipt.Splits, domain.CategorySplit{CategoryID: "car", Amount: money.New(rest, "EUR")})
		hidden := spend("hidden"+month.String(), "food", date(month, 8), 5555)
		hidden.ExcludeFromReports = true
		down := spend("down"+month.String(), "food", date(month, 10), 1234)
		down.BalanceCheckpointAt = date(month, 10)
		up := spend("up"+month.String(), "", date(month, 10), -4321)
		up.BalanceCheckpointAt = date(month, 10)
		rows = append(rows, receipt, hidden, down, up)
	}
	kerneltest.Seed(t, f, kernel.Transactions, append(rows, back, spend("ahead", "food", date(time.March, 25), 999), spend("bonus", "salary", date(time.March, 26), -7000))...)
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "one", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"food1", "back"}})
	book, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (*lookback.Book, error) {
		return kernelread.Lookback(r, date(time.March, 18), lookback.Asked{})
	})
	if err != nil {
		t.Fatal(err)
	}
	below := map[string]string{"dining": "food"}
	for _, month := range []time.Month{time.January, time.February, time.March} {
		p := page(t, api, monthView(month, ""))
		flow, err := book.Flow(lookback.Period{From: p.From, To: p.To})
		if err != nil {
			t.Fatal(err)
		}
		if p.Received.Amount != flow.In.Amount {
			t.Errorf("%s: %v came in, Reports have %v", month, p.Received.Amount, flow.In.Amount)
		}
		if p.Corrected != 2 || p.CorrectedAmount.Amount != usd(4321-1234) || !p.CorrectedAmount.Complete() {
			t.Errorf("%s: %d corrections of %v", month, p.Corrected, p.CorrectedAmount)
		}
		if got := p.Spent.Amount.Amount + p.Unbudgeted.Amount.Amount; got != flow.Out.Amount.Amount {
			t.Errorf("%s: %d spent, Reports have %v", month, got, flow.Out.Amount)
		}
		compared := 0
		for _, l := range p.Budgets {
			if l.Saving || l.Spent.Currency != p.Base {
				continue
			}
			parts, err := book.Rows(lookback.Period{From: l.From, To: l.To}, lookback.Out, lookback.ByCategory(func(id string) string {
				if above, ok := below[id]; ok {
					return above
				}
				return id
			}))
			if err != nil {
				t.Fatal(err)
			}
			want := usd(0)
			for _, part := range parts {
				if part.Key == l.CategoryIDs[0] {
					want = part.Amount
				}
			}
			if compared++; l.Spent != want || want.IsZero() {
				t.Errorf("%s, %s: %v spent, Reports have %v", month, l.ID, l.Spent, want)
			}
		}
		if compared < 3 {
			t.Errorf("%s: compared only %d budgets", month, compared)
		}
	}
	// The purchase of February costs less since the money came back in March, which is no income.
	if p := page(t, api, monthView(time.March, "")); p.Received.Amount != usd(420000) {
		t.Errorf("%v came in", p.Received.Amount)
	}
}
