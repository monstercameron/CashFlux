// SPDX-License-Identifier: MIT

package transferpair

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The functions that begin with old are the rules as they were before they looked only at the days and
// the amounts that can matter.

func oldIncoming(t domain.Transaction, accounts []domain.Account) bool {
	acc, ok := domain.AccountByID(accounts, t.AccountID)
	if ok && acc.IsLiability() && (acc.LiabilitySign == domain.LiabilityPositiveOwed || (acc.LiabilitySign == "" && acc.OpeningBalance.Amount > 0)) {
		return t.Amount.Amount < 0
	}
	return t.Amount.Amount > 0
}

func oldPairable(leg, c domain.Transaction, accounts []domain.Account) bool {
	if c.ID == leg.ID || c.AccountID == leg.AccountID || c.Amount.Currency != leg.Amount.Currency {
		return false
	}
	if leg.Amount.Amount == 0 || c.Amount.Amount == 0 {
		return false
	}
	legMag, err1 := money.Abs(leg.Amount.Amount)
	cMag, err2 := money.Abs(c.Amount.Amount)
	if err1 != nil || err2 != nil || legMag != cMag || oldIncoming(leg, accounts) == oldIncoming(c, accounts) {
		return false
	}
	if c.IsTransfer() && c.TransferAccountID != leg.AccountID {
		return false
	}
	if c.TransferGroupID != "" && c.TransferGroupID != leg.TransferGroupID {
		return false
	}
	return withinWindow(c.Date, leg.Date, Window)
}

// oldOrder is the order in which Build goes through the rows.
func oldOrder(txns []domain.Transaction) []domain.Transaction {
	ordered := slices.Clone(txns)
	sort.SliceStable(ordered, func(i, j int) bool {
		if !ordered[i].Date.Equal(ordered[j].Date) {
			return ordered[i].Date.Before(ordered[j].Date)
		}
		return ordered[i].ID < ordered[j].ID
	})
	return ordered
}

// oldBuild asks For about each row with all rows to choose from.
func oldBuild(txns []domain.Transaction, accounts []domain.Account) Report {
	var r Report
	claimed := map[string]bool{}
	ordered := oldOrder(txns)
	for _, t := range ordered {
		if claimed[t.ID] {
			continue
		}
		m := For(t, ordered, accounts)
		if t.IsTransfer() {
			switch {
			case m.Confidence == Unmatched:
				r.Items = append(r.Items, Item{Match: m, Kind: KindOrphan})
				continue
			case m.Confidence == Possible && (m.Has(ReasonSeveralCandidates) || m.Has(ReasonDescriptorDisagrees)):
				r.Items = append(r.Items, Item{Match: m, Kind: KindAmbiguous})
			}
		} else if m.Confidence == Unmatched || oldIncoming(t, accounts) {
			continue
		} else if m.Confidence == Verified {
			r.VerifiedUnflagged = append(r.VerifiedUnflagged, m)
		} else {
			r.Items = append(r.Items, Item{Match: m, Kind: KindUnflagged})
		}
		claimed[t.ID], claimed[m.Partner.ID] = true, true
	}
	sort.SliceStable(r.Items, func(i, j int) bool {
		if r.Items[i].Kind != r.Items[j].Kind {
			return r.Items[i].Kind < r.Items[j].Kind
		}
		if !r.Items[i].Leg.Date.Equal(r.Items[j].Leg.Date) {
			return r.Items[i].Leg.Date.Before(r.Items[j].Leg.Date)
		}
		return r.Items[i].Leg.ID < r.Items[j].Leg.ID
	})
	return r
}

// equalAmounts is a household whose few amounts repeat all the time, so that nearly every row has
// several that could be its other side: in groups, in half of a group, pointing at an account, on a debt
// kept either way, in two currencies, on an account that is gone, on the last day of the window and
// just after it.
func equalAmounts(seed uint64, count int) ([]domain.Transaction, []domain.Account) {
	random := rand.New(rand.NewPCG(seed, 361))
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Mask: "1111", Class: domain.ClassAsset, Currency: "USD"},
		{ID: "sav", Name: "Savings", Mask: "2222", Class: domain.ClassAsset, Currency: "USD"},
		{ID: "old", Name: "Old Savings", Class: domain.ClassAsset, Currency: "USD", Archived: true},
		{ID: "visa", Name: "Visa", Mask: "3333", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityPositiveOwed, Currency: "USD"},
		{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Currency: "USD", OpeningBalance: money.New(90000, "USD")},
		{ID: "card", Name: "Card", Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed, Currency: "USD"},
		{ID: "eur", Name: "Euro", Class: domain.ClassAsset, Currency: "EUR"},
	}
	at := []string{"chk", "sav", "old", "visa", "loan", "card", "eur", "gone"}
	words := []string{"Corner shop", "Transfer to savings ending in 2222", "Payment to card ending in 3333", "From account ending in 1111", "Online transfer"}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	all := make([]domain.Transaction, count)
	for i := range all {
		t := domain.Transaction{ID: fmt.Sprintf("t%04d", random.IntN(1_000_000)*1000+i), AccountID: at[random.IntN(len(at))],
			Date: start.AddDate(0, 0, random.IntN(60)), Desc: words[random.IntN(len(words))], Amount: money.New([]int64{0, 2500, 2500, 2500, 9900, 9900, 9900, 3100, 3200, 3300, 3400, 3500, 3600}[random.IntN(13)], "USD")}
		if random.IntN(2) == 0 {
			t.Amount.Amount = -t.Amount.Amount
		}
		if t.AccountID == "eur" || random.IntN(20) == 0 {
			t.Amount.Currency = "EUR"
		}
		if random.IntN(4) == 0 { // an exact edge of the window is worth less than a second
			t.Date = t.Date.Add([]time.Duration{time.Nanosecond, time.Second, 12 * time.Hour}[random.IntN(3)])
		}
		if random.IntN(3) == 0 {
			t.TransferAccountID = at[random.IntN(len(at))]
			if random.IntN(3) == 0 {
				t.TransferGroupID = fmt.Sprintf("g%d", random.IntN(count/12))
			}
		}
		if random.IntN(25) == 0 {
			t.BalanceCheckpointAt = t.Date
		}
		all[i] = t
	}
	return all, accounts
}

func TestPairableAsBefore(t *testing.T) {
	all, accounts := equalAmounts(1, 400)
	yes := 0
	for i := range all {
		for j := range all {
			got, want := physicallyPairable(&all[i], &all[j], accounts), oldPairable(all[i], all[j], accounts)
			if got != want {
				t.Fatalf("pairable %v, was %v\n%+v\n%+v", got, want, all[i], all[j])
			}
			if got {
				yes++
			}
		}
	}
	if yes < 100 {
		t.Errorf("only %d pairs could belong together, too few to compare anything", yes)
	}
}

func TestBuildAsBefore(t *testing.T) {
	kinds, verified := map[ItemKind]int{}, 0
	for seed := range uint64(500) {
		all, accounts := equalAmounts(seed, 40+int(seed)*4)
		got, want := Build(all, accounts), oldBuild(all, accounts)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: the queue differs\ngot  %+v\nwant %+v", seed, got, want)
		}
		for _, item := range got.Items {
			kinds[item.Kind]++
		}
		verified += len(got.VerifiedUnflagged)
	}
	if kinds[KindOrphan] == 0 || kinds[KindAmbiguous] == 0 || kinds[KindUnflagged] == 0 || verified == 0 {
		t.Errorf("not every kind came up: %v, %d verified", kinds, verified)
	}
}

// Both edges of the window belong to it, and a nanosecond more does not.
func TestNearKeepsTheEdges(t *testing.T) {
	leg := domain.Transaction{ID: "leg", AccountID: "a", Date: time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-100, "USD")}
	var rows []domain.Transaction
	for _, apart := range []time.Duration{-Window - time.Nanosecond, -Window, 0, Window, Window + time.Nanosecond} {
		rows = append(rows, domain.Transaction{ID: apart.String(), AccountID: "b", Date: leg.Date.Add(apart), Amount: money.New(100, "USD")})
	}
	if got := near(rows, &leg); !reflect.DeepEqual(got, rows[1:4]) {
		t.Errorf("near keeps %d rows: %+v", len(got), got)
	}
	leg.TransferGroupID = "g"
	if got := near(rows, &leg); len(got) != len(rows) {
		t.Errorf("a row with a group chooses from %d rows, want all", len(got))
	}
}

// What some amounts find is what they find among all, and Of answers as if it had looked.
func TestUnlinkedOfIsAPartOfFindUnlinked(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}
	found := 0
	for seed := range uint64(30) {
		all, accounts := equalAmounts(seed, 160)
		sides := NewSides(all, rates, accounts...)
		for _, tx := range all {
			other, ok := sides.find(tx.ID, map[string]bool{tx.ID: true}, nil)
			if got, linked := sides.Of(tx.ID); linked != ok || ok && got.ID != other {
				t.Fatalf("seed %d: Of(%s) = %s, %v, want %s, %v", seed, tx.ID, got.ID, linked, other, ok)
			}
		}
		whole := refFindUnlinked(all, sides, accounts)
		if got := FindUnlinked(all, sides, accounts); !reflect.DeepEqual(got, whole) {
			t.Fatalf("seed %d: FindUnlinked differs", seed)
		}
		sizes := map[money.Money]bool{money.New(2500, "USD"): true, money.New(9900, "EUR"): true}
		want := Unlinked{Orphans: map[string]bool{}, Maybe: map[string]domain.Transaction{}}
		for _, tx := range all {
			if !sizes[tx.Amount.Abs()] {
				continue
			}
			if whole.Orphans[tx.ID] {
				want.Orphans[tx.ID] = true
			}
			if twin, ok := whole.Maybe[tx.ID]; ok {
				want.Maybe[tx.ID] = twin
			}
		}
		if got := UnlinkedOf(sizes, all, sides, accounts); !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: UnlinkedOf\ngot  %+v\nwant %+v", seed, got, want)
		}
		found += len(want.Maybe)
	}
	if found == 0 {
		t.Error("no likely transfer came up")
	}
}

// The pairs of some rows are those among all pairs, and the others take no memory: a pair is two
// kilobytes, and who looks for copies wants few of thousands.
func TestPairsWithIsAPartOfPairs(t *testing.T) {
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}
	some := 0
	for seed := range uint64(500) {
		all, accounts := equalAmounts(seed, 160)
		sides := NewSides(all, rates, accounts...)
		wanted := func(id string) bool { return id[len(id)-1] < '5' }
		var want []Pair
		for _, p := range sides.Pairs() {
			if wanted(p.From.ID) || wanted(p.To.ID) {
				want = append(want, p)
			}
		}
		some += len(want)
		if got := sides.PairsWith(wanted); !reflect.DeepEqual(got, want) {
			t.Fatalf("seed %d: %d pairs, want %d", seed, len(got), len(want))
		}
	}
	if some < 30 {
		t.Errorf("only %d pairs were compared", some)
	}
}
