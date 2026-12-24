// SPDX-License-Identifier: MIT

package transferpair

import (
	"maps"
	"math/rand/v2"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestFindUnlinked(t *testing.T) {
	accounts := []domain.Account{{ID: "a", Currency: "USD"}, {ID: "b", Currency: "USD"}}
	on := func(id, account string, day int, amount int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: account, Payee: id, Date: time.Date(2026, 3, day, 0, 0, 0, 0, time.UTC), Amount: money.New(amount, "USD")}
	}
	linked, other := on("linked", "a", 1, -500), on("other", "b", 1, 500)
	linked.TransferAccountID, linked.TransferGroupID = "b", "g"
	other.TransferAccountID, other.TransferGroupID = "a", "g"
	orphan := on("orphan", "a", 2, -700)
	orphan.TransferAccountID = "b"
	alone := on("alone", "a", 2, -800)
	alone.TransferAccountID = "b"
	correction := on("correction", "a", 2, -900)
	correction.BalanceCheckpointAt = correction.Date
	all := []domain.Transaction{
		linked, other, orphan, on("same amount", "a", 20, -700), alone, correction, on("correction's twin", "b", 2, 900),
		on("nothing", "a", 3, 0), on("shop", "a", 4, -123), on("out", "a", 5, -4000), on("in", "b", 5, 4000),
	}
	got := FindUnlinked(all, NewSides(all, currency.Rates{Base: "USD"}, accounts...), accounts)
	if len(got.Orphans) != 2 || !got.Orphans["orphan"] || !got.Orphans["alone"] {
		t.Errorf("orphans: %v", got.Orphans)
	}
	if len(got.Maybe) != 1 || got.Maybe["out"].ID != "in" {
		t.Errorf("maybe: %v", got.Maybe)
	}
}

// Orphans finds what FindUnlinked finds, in households with many equal amounts.
func TestOrphans(t *testing.T) {
	accounts := []domain.Account{{ID: "a", Currency: "USD"}, {ID: "b", Currency: "USD"}, {ID: "c", Currency: "USD"}}
	r, found := rand.New(rand.NewPCG(305, 2)), 0
	for range 200 {
		all := make([]domain.Transaction, r.IntN(30))
		for i := range all {
			at := r.IntN(3)
			all[i] = domain.Transaction{ID: strconv.Itoa(i), AccountID: accounts[at].ID, Payee: "Payment", Date: time.Date(2026, 3, 1+r.IntN(5), 0, 0, 0, 0, time.UTC),
				Amount: money.New(int64(r.IntN(7)-3)*100, "USD")}
			switch r.IntN(6) {
			case 0, 1:
				all[i].TransferAccountID = accounts[(at+1+r.IntN(2))%3].ID
			case 2:
				all[i].BalanceCheckpointAt = all[i].Date
			}
		}
		sides := NewSides(all, currency.Rates{Base: "USD"}, accounts...)
		got, want := Orphans(all, sides, accounts), FindUnlinked(all, sides, accounts).Orphans
		if !maps.Equal(got, want) {
			t.Fatalf("got %v, want %v, of %+v", got, want, all)
		}
		found += len(got)
	}
	if found < 100 {
		t.Errorf("only %d were found in all", found)
	}
}
