// SPDX-License-Identifier: MIT

package transferpair

import (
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
