// SPDX-License-Identifier: MIT

package duplicates_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// tenYears are transactions of ten years with groups of every kind: the same payment typed in and from a
// file, twice in files, a few days apart, transfers that are there twice or once with a line of a file, and
// amounts without an exchange rate.
func tenYears(count int) []domain.Transaction {
	random := rand.New(rand.NewPCG(491, 491))
	var out []domain.Transaction
	for i := 0; len(out) < count; i++ {
		id, at := fmt.Sprintf("n%05d", i), day(18).AddDate(0, 0, -random.IntN(3650))
		t := domain.Transaction{ID: id, AccountID: []string{"chk", "chk", "sav", "swiss"}[random.IntN(4)], Date: at, Payee: fmt.Sprintf("Shop %d", random.IntN(40)),
			CategoryID: "food", Source: domain.TxnSourceImported, SourceDocID: "march", Reviewed: random.IntN(3) == 0, Cleared: random.IntN(2) == 0}
		t.Amount = money.New(int64(-100-random.IntN(20_000)), map[string]string{"swiss": "CHF"}[t.AccountID])
		if t.Amount.Currency == "" {
			t.Amount.Currency = "USD"
		}
		again := t
		again.ID, again.Source, again.SourceDocID = id+"b", domain.TxnSourceManual, ""
		switch random.IntN(60) {
		case 0:
			out = append(out, again)
		case 1:
			again.Date = at.AddDate(0, 0, -2)
			out = append(out, again)
		case 2:
			again.Source, again.SourceDocID = domain.TxnSourceImported, "april"
			out = append(out, again)
		case 3, 4, 5:
			t.AccountID, t.TransferAccountID, t.Amount.Currency, t.CategoryID, t.TransferGroupID = "chk", "sav", "USD", "", "g"+id
			back := t
			back.ID, back.AccountID, back.TransferAccountID = id+"in", "sav", "chk"
			back.Amount.Amount = -t.Amount.Amount
			out = append(out, back)
			if random.IntN(3) == 0 {
				line := t
				line.ID, line.TransferAccountID, line.TransferGroupID, line.Source, line.SourceDocID = id+"line", "", "", domain.TxnSourceImported, "april"
				out = append(out, line)
			}
		}
		out = append(out, t)
	}
	return out
}

func decade(tb testing.TB, options ...func(*kernel.Config)) (*kerneltest.Fixture, duplicates.API) {
	tb.Helper()
	f := kerneltest.New(tb, options...)
	f.Clock.Set(day(18).Add(9 * time.Hour))
	old := domain.Account{ID: "old", Name: "Old", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD", Archived: true}
	kerneltest.Seed(tb, f, kernel.Accounts, old,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(100_00)},
		domain.Account{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
		domain.Account{ID: "swiss", Name: "Swiss", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "CHF"})
	kerneltest.Seed(tb, f, kernel.Documents, domain.Document{ID: "march", Filename: "March.csv"}, domain.Document{ID: "april", Filename: "April.csv"})
	kerneltest.Seed(tb, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(tb, f, kernel.Transactions, tenYears(3000)...)
	return f, duplicates.New(f.Kernel)
}

// BenchmarkOpen is what the page asks for when it opens: the list, and then the group on the card. The
// records are decoded already.
func BenchmarkOpen(b *testing.B) {
	f, _ := decade(b, func(c *kernel.Config) { c.VerifyReads = false })
	for b.Loop() {
		b.StopTimer()
		k, err := kernel.New(kernel.Config{Storage: f.Store, Clock: f.Clock, Identity: f.Identity})
		if err != nil {
			b.Fatal(err)
		}
		if _, err := kernel.Query(b.Context(), k, func(r kernel.Reader) (int, error) { l, err := kernel.List(r, kernel.Transactions); return len(l), err }); err != nil {
			b.Fatal(err)
		}
		api := duplicates.New(k)
		b.StartTimer()
		page, err := api.Page(b.Context(), duplicates.View{})
		if err != nil {
			b.Fatal(err)
		}
		if _, err := api.Compare(b.Context(), page.Answer.First.ID, nil); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportAllocs()
}
