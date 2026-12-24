// SPDX-License-Identifier: MIT

package apphost

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// The number on Transactions is the number on Duplicates, and "Keep both" there takes the mark away here.
func TestTransactionsAndDuplicatesAgree(t *testing.T) {
	other := typedIn("other", 20)
	other.Payee = "Cafe"
	f, copies := withCopies(t, domain.Account{}, typedIn("typed", 10), fromFile("filed", 10), other, typedIn("other-1", 21))
	ledger := transactions.New(f.Kernel)
	look := func() (duplicates.Page, int, []string) {
		t.Helper()
		found, err := copies.Page(t.Context(), duplicates.View{})
		if err != nil {
			t.Fatal(err)
		}
		page, err := ledger.Page(t.Context(), transactions.View{Time: transactions.Time{Kind: transactions.AllDays}})
		if err != nil {
			t.Fatal(err)
		}
		count, marked := 0, []string(nil)
		for _, c := range page.Concerns {
			if c.Kind == transactions.ConcernTwice {
				count = c.Count
			}
		}
		for _, g := range page.Groups {
			for _, row := range g.Rows {
				if row.Mark == transactions.MarkTwice {
					marked = append(marked, row.ID)
				}
			}
		}
		slices.Sort(marked)
		return found, count, marked
	}
	found, count, marked := look()
	if len(found.Likely) != 1 || count != 1 || !slices.Equal(marked, []string{"filed", "typed"}) {
		t.Fatalf("%d on Duplicates, %d on Transactions, marked %v", len(found.Likely), count, marked)
	}
	if _, err := copies.KeepApart(t.Context(), found.Likely[0].Entries); err != nil {
		t.Fatal(err)
	}
	if found, count, marked = look(); len(found.Likely)+count+len(marked) != 0 || len(found.Kept) != 1 {
		t.Errorf("after keeping both: %d on Duplicates, %d on Transactions, marked %v", len(found.Likely), count, marked)
	}
}
