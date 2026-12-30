// SPDX-License-Identifier: MIT

package transferpair

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// randomTransfers are rows between three accounts on few days and of few amounts, so that many look alike.
func randomTransfers(random *rand.Rand, count int) []domain.Transaction {
	places := []string{"checking", "savings", "card", ""}
	rows := make([]domain.Transaction, count)
	for i := range rows {
		rows[i] = domain.Transaction{ID: fmt.Sprintf("t%03d", i), AccountID: places[random.IntN(3)], TransferAccountID: places[random.IntN(4)],
			Date:   time.Date(2026, 3, 1+random.IntN(3), 0, 0, 0, 0, time.UTC),
			Amount: money.New(int64(random.IntN(5)-2)*100, []string{"USD", "USD", "EUR"}[random.IntN(3)])}
		if random.IntN(3) == 0 {
			rows[i].TransferGroupID = fmt.Sprintf("g%d", random.IntN(count/3+1))
		}
		if i > 0 && random.IntN(3) == 0 { // the other side of an earlier one
			one := rows[random.IntN(i)]
			one.ID, one.AccountID, one.TransferAccountID, one.Amount = rows[i].ID, one.TransferAccountID, one.AccountID, one.Amount.Neg()
			rows[i] = one
		}
	}
	return rows
}

func TestSidesForSomeAreThoseOfAll(t *testing.T) {
	random := rand.New(rand.NewPCG(11, 8))
	accounts := []domain.Account{{ID: "checking", Class: domain.ClassAsset}, {ID: "savings", Class: domain.ClassAsset}, {ID: "card", Class: domain.ClassLiability}}
	one, _ := money.NewRate(1, 1)
	two, _ := money.NewRate(2, 1)
	rates := currency.Rates{Base: "USD", Rates: map[string]money.Rate{"USD": one, "EUR": two}}
	paired := 0
	for range 2_000 {
		all := randomTransfers(random, 3+random.IntN(30))
		var some []domain.Transaction
		for _, row := range all {
			if random.IntN(4) == 0 {
				some = append(some, row)
			}
		}
		whole, few := NewSides(all, rates, accounts...), NewSidesFor(some, all, rates, accounts...)
		for _, row := range some {
			want, has := whole.Of(row.ID)
			got, found := few.Of(row.ID)
			if has != found || !reflect.DeepEqual(got, want) {
				t.Fatalf("the other side of %+v\n is %+v (%v)\nwant %+v (%v)", row, got, found, want, has)
			}
			if has {
				paired++
			}
		}
	}
	if paired < 1_000 {
		t.Fatalf("only %d transfers had another side", paired)
	}
}

// The transfers of ten years are not kept to find the other side of one.
func TestSidesForOneKeepNoOthers(t *testing.T) {
	var all []domain.Transaction
	for i := range 3_000 {
		day := time.Date(2016, 1, 1+i/2, 0, 0, 0, 0, time.UTC)
		row := domain.Transaction{ID: fmt.Sprintf("t%04d", i), AccountID: "checking", TransferAccountID: "savings", Date: day, Amount: money.New(-100, "USD")}
		if i%2 == 1 {
			row.AccountID, row.TransferAccountID, row.Amount = row.TransferAccountID, row.AccountID, money.New(100, "USD")
		}
		all = append(all, row)
	}
	sides := NewSidesFor(all[2999:], all, currency.Rates{})
	if len(sides.byID) != 2 {
		t.Errorf("%d rows are kept, want the two sides", len(sides.byID))
	}
	if other, ok := sides.Of("t2999"); !ok || other.ID != "t2998" {
		t.Errorf("the other side is %q (%v), want t2998", other.ID, ok)
	}
}
