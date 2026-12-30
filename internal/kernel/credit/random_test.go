// SPDX-License-Identifier: MIT

package credit_test

import (
	"fmt"
	"math/big"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
)

// used is the percentage that Card.Percent describes, worked out apart from the kernel.
func used(owed, limit int64) int {
	percent := new(big.Int).Div(big.NewInt(200*owed+limit), big.NewInt(2*limit)).Int64()
	switch {
	case owed > limit:
		return int(max(percent, 101))
	case 100*owed > 30*limit:
		return int(max(percent, 31))
	case owed > 0:
		return int(max(percent, 1))
	}
	return 0
}

// For any cards the totals are the sums of the cards that can be counted, and the page names every currency
// that it leaves out. Paying what is suggested brings a card to the target, and one cent less does not.
func TestAnyCards(t *testing.T) {
	r := rand.New(rand.NewPCG(470, 1))
	worth := map[string]int64{"USD": 1, "EUR": 2} // yen have no rate
	cases, paid := map[credit.Case]int{}, 0
	for range 400 {
		var cards []domain.Account
		var owed, limit, toPay int64
		unknown, owing, counted, waiting, noLimit, above := false, false, 0, 0, 0, 0
		target := ""
		for i := range 1 + r.IntN(5) {
			code := []string{"USD", "USD", "EUR", "JPY"}[r.IntN(4)]
			owes, most := max(0, r.Int64N(1500_00)-300_00), max(0, r.Int64N(5000_00)-500_00)
			if r.IntN(3) == 0 {
				owes = min(owes, most*30/100+r.Int64N(2)) // at the target, or a cent above it
			}
			id := fmt.Sprint("c", i)
			cards = append(cards, in(code, card(id, owes, most)))
			owing = owing || owes > 0
			rate, known := worth[code]
			if owes > 0 && known {
				owed += owes * rate
			}
			unknown = unknown || !known && (owes > 0 || most > 0) // nothing needs no rate
			switch {
			case most == 0:
				noLimit++
			case !known:
				waiting++
			default:
				counted++
				limit += most * rate
				if 100*owes > 30*most {
					above++
					toPay += rate * (owes - most*30/100)
					if code == "USD" {
						target = id
					}
				}
			}
		}
		f, api := household(t, cards...)
		got := page(t, api, "")
		cases[got.Answer.Case]++
		if n := len(got.Cards); n != len(cards) {
			t.Fatalf("%d of %d cards", n, len(cards))
		}
		inUse := int64(0)
		for _, c := range got.Cards {
			if c.State == credit.NoLimit {
				continue
			}
			if c.Percent != used(c.Owed.Amount, c.Limit.Amount) {
				t.Errorf("%+v: %d%%, want %d", c, c.Percent, used(c.Owed.Amount, c.Limit.Amount))
			}
			after := c.Owed.Amount - c.Pay.Amount
			if 100*after > 30*c.Limit.Amount || c.Pay.IsPositive() && 100*(after+1) <= 30*c.Limit.Amount || c.Pay.IsNegative() {
				t.Errorf("%+v: %v is not what brings it to the target", c, c.Pay)
			}
			inUse += c.Owed.Amount * worth[c.Limit.Currency]
		}
		a := got.Answer
		want := credit.High
		switch {
		case counted == 0 && waiting > 0:
			want = credit.NeedsRate
		case counted == 0 && owing:
			want = credit.NoLimits
		case !owing:
			want = credit.Nothing
		case above == 0:
			want = credit.Low
		}
		if a.Case != want || a.NoLimit != noLimit || a.Above != above || a.Owed.Amount != usd(owed) {
			t.Errorf("%+v: got %+v; want %s, %d without a limit, %d above, %d owed", cards, a, want, noLimit, above, owed)
		}
		if named := slices.Contains(a.Missing, "JPY"); named != unknown {
			t.Errorf("%+v: %v is left out", cards, a.Missing)
		}
		switch want {
		case credit.High, credit.Low:
			if a.Percent != used(inUse, limit) || a.Pay.Amount.Amount != toPay {
				t.Errorf("%+v: %d%% and pay %v, want %d%% and %d", cards, a.Percent, a.Pay, used(inUse, limit), toPay)
			}
		}
		if target != "" {
			paid++
			of := func(page credit.Page) credit.Card {
				return page.Cards[slices.IndexFunc(page.Cards, func(c credit.Card) bool { return c.AccountID == target })]
			}
			if before := of(got); before.Pay.Amount > 1 {
				pay(t, f, "most", target, on(2026, 6, 20), before.Pay.Amount-1)
				if c := of(page(t, api, "")); c.State == credit.Within || c.Pay != usd(1) {
					t.Errorf("a cent less than %v leaves %+v", before.Pay, c)
				}
			}
			pay(t, f, "rest", target, on(2026, 6, 20), 1)
			if c := of(page(t, api, "")); c.State != credit.Within || !c.Pay.IsZero() || c.Percent > c.Target || c.Owed.Amount != c.Limit.Amount*30/100 {
				t.Errorf("what is suggested leaves %+v", c)
			}
		}
		if t.Failed() {
			return
		}
	}
	for _, c := range []credit.Case{credit.High, credit.Low, credit.NoLimits, credit.NeedsRate, credit.Nothing} {
		if cases[c] < 3 {
			t.Errorf("only %d times %s", cases[c], c)
		}
	}
	if paid < 100 {
		t.Errorf("only %d cards were paid", paid)
	}
}
