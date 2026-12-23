// SPDX-License-Identifier: MIT

package transferpair

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

var moved = time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)

func side(id, account, other, group string, amount money.Money) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: account, TransferAccountID: other, TransferGroupID: group, Amount: amount, Date: moved}
}

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func TestWithOtherSides(t *testing.T) {
	later := side("later", "sav", "chk", "", usd(50))
	later.Date = moved.AddDate(0, 0, 1)
	card := domain.Account{ID: "card", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}
	for _, tt := range []struct {
		name string
		rows []domain.Transaction
		ids  []string
		want []string
	}{
		{"a group, whatever the amounts", []domain.Transaction{
			side("out", "chk", "sav", "g", usd(-50)), side("in", "sav", "chk", "g", money.New(41, "GBP"))},
			[]string{"in", "in"}, []string{"in", "out"}},
		{"two equal transfers in groups", []domain.Transaction{
			side("a", "chk", "sav", "1", usd(-50)), side("b", "sav", "chk", "2", usd(50)),
			side("c", "chk", "sav", "2", usd(-50)), side("d", "sav", "chk", "1", usd(50))},
			[]string{"a"}, []string{"a", "d"}},
		{"a group that lacks its other side", []domain.Transaction{
			side("out", "chk", "sav", "g", usd(-50)), side("in", "sav", "chk", "", usd(50)), side("x", "sav", "chk", "h", usd(50))},
			[]string{"out"}, []string{"out"}},
		{"no group", []domain.Transaction{side("out", "chk", "sav", "", usd(-50)), side("in", "sav", "chk", "", usd(50))},
			[]string{"out"}, []string{"out", "in"}},
		{"no group, two currencies", []domain.Transaction{
			side("out", "chk", "sav", "", usd(-50)), side("in", "sav", "chk", "", money.New(40, "EUR"))},
			[]string{"in"}, []string{"in", "out"}},
		{"no group and no rate", []domain.Transaction{
			side("out", "chk", "sav", "", usd(-50)), side("in", "sav", "chk", "", money.New(50, "ISK"))},
			[]string{"in"}, []string{"in"}},
		{"another day", []domain.Transaction{side("out", "chk", "sav", "", usd(-50)), later}, []string{"out"}, []string{"out"}},
		{"the same direction", []domain.Transaction{side("out", "chk", "sav", "", usd(-50)), side("in", "sav", "chk", "", usd(-50))},
			[]string{"out"}, []string{"out"}},
		{"a payment to a card that keeps what is owed as positive", []domain.Transaction{
			side("out", "chk", "card", "", usd(-50)), side("in", "card", "chk", "", usd(-50))},
			[]string{"out"}, []string{"out", "in"}},
		{"two equal transfers, both outgoing sides", []domain.Transaction{
			side("o1", "chk", "sav", "", usd(-50)), side("i1", "sav", "chk", "", usd(50)),
			side("o2", "chk", "sav", "", usd(-50)), side("i2", "sav", "chk", "", usd(50))},
			[]string{"o1", "o2"}, []string{"o1", "i1", "o2", "i2"}},
		{"two equal transfers, both sides of one", []domain.Transaction{
			side("o1", "chk", "sav", "", usd(-50)), side("i1", "sav", "chk", "", usd(50)),
			side("o2", "chk", "sav", "", usd(-50)), side("i2", "sav", "chk", "", usd(50))},
			[]string{"o1", "i2"}, []string{"o1", "i2"}},
		{"not a transfer, or unknown", []domain.Transaction{{ID: "shop", AccountID: "chk", Amount: usd(-50), Date: moved}},
			[]string{"shop", "gone"}, []string{"shop", "gone"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := WithOtherSides(tt.rows, tt.ids, rates, card); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

// An edited copy is asked about as it was, not as the list has it.
func TestOtherSideOfTheRowAsItWas(t *testing.T) {
	was := side("out", "chk", "sav", "", usd(-50))
	edited := side("out", "chk", "sav", "", usd(-70))
	in := side("in", "sav", "chk", "", usd(50))
	got, ok := OtherSide(was, []domain.Transaction{edited, in}, currency.Rates{Base: "USD"})
	if !ok || got.ID != "in" {
		t.Errorf("got %q, %v", got.ID, ok)
	}
}

func TestWithOtherSidesOfALargeLedger(t *testing.T) {
	var all []domain.Transaction
	var ids []string
	for i := range 3300 {
		out, in, group := "out-"+strconv.Itoa(i), "in-"+strconv.Itoa(i), "group-"+strconv.Itoa(i)
		all = append(all, side(out, "a", "b", group, usd(-int64(i+1))), side(in, "b", "a", group, usd(int64(i+1))))
		ids = append(ids, out)
	}
	if got := WithOtherSides(all, ids, currency.Rates{Base: "USD"}); len(got) != len(all) {
		t.Errorf("%d rows, want %d", len(got), len(all))
	}
}
