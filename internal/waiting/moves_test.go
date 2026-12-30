// SPDX-License-Identifier: MIT

package waiting_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// abroad is a decision to move euros from an account to one in dollars, at 1.25.
func abroad(id, from string, amount int64, day int) domain.Earmark {
	arrives := usd(amount * 5 / 4)
	return domain.Earmark{ID: id, FromID: from, DestinationID: "broker", Amount: eur(amount), Currency: "EUR", Arrives: &arrives, CreatedAt: on(day)}
}

// moved are the two sides of a transfer from an account in euros to the broker.
func moved(id, from string, leaves, comes int64, leavesOn, comesOn int) []domain.Transaction {
	return []domain.Transaction{
		{ID: id + "-out", AccountID: from, TransferAccountID: "broker", TransferGroupID: id, Amount: eur(-leaves), Date: on(leavesOn)},
		{ID: id + "-in", AccountID: "broker", TransferAccountID: from, TransferGroupID: id, Amount: usd(comes), Date: on(comesOn)},
	}
}

var abroadAccounts = []domain.Account{{ID: "euros", Currency: "EUR"}, {ID: "more", Currency: "EUR"}, {ID: "broker", Currency: "USD"}}

func idsOf(all []domain.Earmark) string {
	var out []string
	for _, e := range all {
		out = append(out, e.ID)
	}
	slices.Sort(out)
	return fmt.Sprint(out)
}

func TestATransferIntoAnotherCurrencySettlesWhatWasDecided(t *testing.T) {
	old := domain.Earmark{ID: "old", DestinationID: "broker", Amount: usd(5000), Currency: "USD", CreatedAt: on(1)}
	for name, tt := range map[string]struct {
		decided []domain.Earmark
		moved   []domain.Transaction
		open    string
	}{
		"just that much left, less arrived":       {[]domain.Earmark{abroad("a", "euros", 10000, 1)}, moved("t", "euros", 10000, 10940, 3, 3), "[]"},
		"just that much left, more arrived":       {[]domain.Earmark{abroad("a", "euros", 10000, 1)}, moved("t", "euros", 10000, 14000, 3, 3), "[]"},
		"less left, and what was expected came":   {[]domain.Earmark{abroad("a", "euros", 10000, 1)}, moved("t", "euros", 9900, 12500, 3, 3), "[]"},
		"less left, and more than expected came":  {[]domain.Earmark{abroad("a", "euros", 10000, 1)}, moved("t", "euros", 9900, 12600, 3, 3), "[]"},
		"less left, and less came":                {[]domain.Earmark{abroad("a", "euros", 10000, 1)}, moved("t", "euros", 9900, 12400, 3, 3), "[a]"},
		"more left, and less came":                {[]domain.Earmark{abroad("a", "euros", 10000, 1)}, moved("t", "euros", 10100, 12400, 3, 3), "[]"},
		"two decisions of as much, one is made":   {[]domain.Earmark{abroad("a", "euros", 10000, 1), abroad("b", "euros", 10000, 2)}, moved("t", "euros", 10000, 30000, 3, 3), "[b]"},
		"two decisions in one go, less came":      {[]domain.Earmark{abroad("a", "euros", 10000, 1), abroad("b", "euros", 5000, 2)}, moved("t", "euros", 15000, 16410, 3, 3), "[]"},
		"money for one and a half":                {[]domain.Earmark{abroad("a", "euros", 10000, 1), abroad("b", "euros", 10000, 2)}, moved("t", "euros", 15000, 26000, 3, 3), "[b]"},
		"what left is one, what came the other":   {[]domain.Earmark{abroad("a", "euros", 8800, 1), abroad("b", "euros", 10000, 2)}, moved("t", "euros", 10000, 11000, 3, 3), "[a]"},
		"as much from the other account":          {[]domain.Earmark{abroad("a", "euros", 10000, 1), abroad("b", "more", 10000, 2)}, moved("t", "more", 10000, 10940, 3, 3), "[a]"},
		"from an account nobody decided on":       {[]domain.Earmark{abroad("a", "euros", 10000, 1)}, moved("t", "more", 10000, 10940, 3, 3), "[a]"},
		"an older entry and a new one, in one go": {[]domain.Earmark{old, abroad("a", "euros", 6000, 2)}, moved("t", "euros", 10000, 12500, 3, 3), "[]"},
		"before the decision":                     {[]domain.Earmark{abroad("a", "euros", 10000, 5)}, moved("t", "euros", 10000, 10940, 3, 3), "[a]"},
	} {
		got, err := waiting.Open(tt.decided, abroadAccounts, tt.moved, rates, on(9))
		if err != nil {
			t.Fatal(err)
		}
		if idsOf(got) != tt.open {
			t.Errorf("%s: %s wait, want %s", name, idsOf(got), tt.open)
		}
	}
}

// The money is gone from its account on the first of the two days, so it is not taken off for the decision as well.
func TestATransferCountsFromTheDayTheMoneyLeft(t *testing.T) {
	decided := []domain.Earmark{abroad("a", "euros", 10000, 1)}
	for day, want := range map[int]string{2: "[a]", 3: "[]", 4: "[]", 6: "[]"} {
		got, err := waiting.Open(decided, abroadAccounts, moved("t", "euros", 10000, 10940, 3, 6), rates, on(day))
		if err != nil {
			t.Fatal(err)
		}
		if idsOf(got) != want {
			t.Errorf("on day %d: %s wait, want %s", day, idsOf(got), want)
		}
	}
	// Whoever decides in between knows of it.
	later := abroad("b", "euros", 10000, 4)
	later.KnownTxnIDs = waiting.Known(abroadAccounts[2], abroadAccounts, moved("t", "euros", 10000, 10940, 3, 6), rates, on(4))
	same(t, "known", later.KnownTxnIDs, []string{"t-in"})
	if got, err := waiting.Open([]domain.Earmark{later}, abroadAccounts, moved("t", "euros", 10000, 10940, 3, 6), rates, on(9)); err != nil || idsOf(got) != "[b]" {
		t.Errorf("the later decision: %s wait, %v", idsOf(got), err)
	}
}

// Whatever a transfer settles, either all of it had left the account, or it is one decision for which as much arrived
// as was expected.
func TestATransferNeverSettlesMoreThanItMoved(t *testing.T) {
	random := rand.New(rand.NewPCG(6, 2)) // #nosec G404 -- the same cases each time
	several := 0
	for n := range 20000 {
		var all []domain.Earmark
		by := map[string]domain.Earmark{}
		for i := range 1 + random.IntN(4) {
			from := []string{"euros", "euros", "more"}[random.IntN(3)]
			e := abroad(string(rune('a'+i)), from, 4*(1+random.Int64N(60)), 1+i)
			all, by[e.ID] = append(all, e), e
		}
		leaves := 1 + random.Int64N(400)
		if random.IntN(3) == 0 {
			leaves = all[0].Amount.Amount
		}
		comes := max(leaves*(90+random.Int64N(60))/100, 1)
		in := moved("t", "euros", leaves, comes, 8, 8)
		made, err := waiting.Made(all, []waiting.Move{{In: in[1], Out: &in[0]}}, func(id string) (domain.Account, bool) {
			i := slices.IndexFunc(abroadAccounts, func(a domain.Account) bool { return a.ID == id })
			return abroadAccounts[max(i, 0)], i >= 0
		}, rates)
		if err != nil {
			t.Fatal(err)
		}
		if len(made) < 2 {
			if len(made) == 1 && by[made[0]].Arrives.Amount > comes && by[made[0]].Amount.Amount > leaves {
				t.Fatalf("case %d: %d left and %d came, and %+v is done", n, leaves, comes, by[made[0]])
			}
			continue
		}
		several++
		// What came from elsewhere is measured by its part of what arrived, which is never less than that part of what left.
		here, share := int64(0), int64(0)
		for _, id := range made {
			if by[id].FromID == "euros" {
				here += by[id].Amount.Amount
			} else {
				part, err := money.MulDiv(by[id].Arrives.Amount, leaves, comes, money.RoundCeiling)
				if err != nil {
					t.Fatal(err)
				}
				share += part
			}
		}
		if here+share > leaves {
			t.Fatalf("case %d: %d left and %d came, and %v are done", n, leaves, comes, made)
		}
	}
	if several < 500 {
		t.Errorf("only %d transfers made several decisions true", several)
	}
}
