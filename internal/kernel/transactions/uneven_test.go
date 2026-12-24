// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// uneven has the household with three splits of one shop that do not add up: 5.00 of the first is in no
// part, the parts of the second are 5.00 too much, and 10.00 of the money of the third is in no part.
func uneven(t *testing.T) (*kerneltest.Fixture, transactions.API) {
	t.Helper()
	f, api := household(t)
	parts := func(id string, whole, one, two int64) domain.Transaction {
		out := spent(id, "Market", "", day(15), whole)
		out.Splits = []domain.CategorySplit{{CategoryID: "groceries", Amount: usd(-one)}, {CategoryID: "fun", Amount: usd(-two)}}
		return out
	}
	kerneltest.Seed(t, f, kernel.Transactions, parts("short", 50_00, 30_00, 15_00), parts("long", 51_00, 30_00, 26_00), parts("got", -100_00, -60_00, -30_00))
	f.Broken("a list has to show what is wrong with a split", integrity.CheckTransferOrphan, integrity.CheckSplitSum)
	return f, api
}

func TestUnevenSplits(t *testing.T) {
	_, api := uneven(t)
	type off struct{ loose, excess *money.Money }
	want := map[string]off{"short": {size(5_00), nil}, "long": {nil, size(5_00)}, "got": {size(10_00), nil}}
	p := page(t, api, transactions.View{State: transactions.Uneven})
	same(t, "the filter", rowIDs(p), []string{"got", "long", "short"})
	same(t, "offered", p.Choices.Uneven, true)
	for _, g := range p.Groups {
		for _, r := range g.Rows {
			same(t, r.ID, []any{r.Mark, off{r.Loose, r.Excess}}, []any{transactions.MarkUneven, want[r.ID]})
		}
	}
	found := map[string]off{}
	for _, tier := range review(t, api, everything).Tiers {
		for _, m := range tier.Merchants {
			if tier.Kind != transactions.TierBroken || m.Unpaired {
				same(t, "nothing off with "+m.Payee, off{m.Loose, m.Excess}, off{})
				continue
			}
			same(t, "each by itself", []any{m.Payee, m.Unbalanced, len(m.Transactions)}, []any{"Market", true, 1})
			found[m.Transactions[0].ID] = off{m.Loose, m.Excess}
		}
	}
	same(t, "in the review", found, want)
	details, err := api.Transaction(t.Context(), "split")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "parts that add up", []any{details.Mark, off{details.Loose, details.Excess}}, []any{transactions.NoMark, off{}})
	_, usual := household(t)
	same(t, "not offered", page(t, usual, transactions.View{}).Choices.Uneven, false)
}

// The form has one empty line for what is in no part. With a category it takes the rest.
func TestSplitFormOfAnUnevenSplit(t *testing.T) {
	f, api := uneven(t)
	same(t, "too much", len(splitForm(t, api, "long").Lines), 2)
	form := splitForm(t, api, "short")
	same(t, "lines", []any{len(form.Lines), *form.Lines[0].Amount, *form.Lines[1].Amount, form.Lines[2]},
		[]any{3, usd(30_00), usd(15_00), transactions.SplitLine{ID: "3"}})
	split := form.Split
	split.Lines[2].CategoryID = "food"
	done(t)(api.Split(t.Context(), split))
	same(t, "saved", record(t, f, kernel.Transactions, "short").Splits[2], domain.CategorySplit{CategoryID: "food", Amount: usd(-5_00)})
	same(t, "adds up", record(t, f, kernel.Transactions, "short").SplitsReconcile(), true)
}

func TestSearchInNames(t *testing.T) {
	_, api := household(t)
	for search, want := range map[string][]string{
		"GROCER": {"whole-3", "split", "whole-2"},
		"salary": {"pay"},
		"visa":   {"card-back"},
		"euro":   {"cafe"},
	} {
		p := page(t, api, transactions.View{Search: search})
		same(t, search, rowIDs(p), want)
		for _, g := range p.Groups {
			for _, r := range g.Rows {
				if r.ID == "split" {
					same(t, "all of the split", []any{r.Amount, r.Of == nil, r.Mark}, []any{usd(-100_00), true, transactions.NoMark})
				}
			}
		}
	}
}

func TestLimitsWithoutACurrency(t *testing.T) {
	_, api := household(t)
	bare := transactions.View{Min: &money.Money{Amount: 11_00}, Max: &money.Money{Amount: 12_00}}
	same(t, "found", rowIDs(page(t, api, bare)), []string{"mystery", "cafe"})
	done(t)(api.SaveView(t.Context(), "small", "Small things", bare))
	same(t, "the same view", page(t, api, transactions.View{Min: size(11_00), Max: size(12_00)}).ActiveViewID, "small")
	same(t, "as it was saved", page(t, api, bare).ActiveViewID, "small")
}
