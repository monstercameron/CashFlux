// SPDX-License-Identifier: MIT

package figures

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
)

// twoTrips is a household with two goals with one name, the older one with the higher id, and one of every other kind.
func twoTrips() engineenv.Data {
	day := func(day int) time.Time { return time.Date(2026, 3, day, 0, 0, 0, 0, time.UTC) }
	debt := domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability}
	return engineenv.Data{
		Accounts:  []domain.Account{{ID: "a", Name: "Checking"}, debt},
		Budgets:   []domain.Budget{{ID: "b", Name: "Food"}},
		Goals:     []domain.Goal{{ID: "a", Name: "Trip", CreatedAt: day(2)}, {ID: "z", Name: "Trip", CreatedAt: day(1)}},
		Groups:    []engineenv.AccountGroupDef{{ID: "g", Name: "Cash"}},
		Pools:     []engineenv.PoolDef{{Name: "Crypto"}},
		Events:    []engineenv.EventDef{{ID: "e", Name: "Wedding"}},
		Plans:     []domain.Plan{{ID: "p", Name: "Later"}},
		Recurring: []domain.Recurring{{ID: "r", Label: "Rent"}},
	}
}

func TestRecordsOfNumbersTheOldestFirst(t *testing.T) {
	var titles []string
	for _, r := range RecordsOf(twoTrips()) {
		titles = append(titles, r.Word+" "+r.Title())
		if want := map[bool]int{true: 2, false: 1}[r.Word == "goal"]; r.Alike != want {
			t.Errorf("%s: %d are called like it, want %d", r.Title(), r.Alike, want)
		}
	}
	for _, want := range []string{"goal Trip", "goal Trip (2)", "budget Food", "group Cash", "pool Crypto", "event Wedding", "plan Later", "recurring Rent", "account Checking", "debt Card"} {
		if !slices.Contains(titles, want) {
			t.Errorf("%q is missing in %q", want, titles)
		}
	}
	if older := NewCalls(RecordsOf(twoTrips())).Under("goal_trip_"); older.ID != "z" {
		t.Errorf("the plain name means goal %q", older.ID)
	}
}

func TestCallsKnowsBothNames(t *testing.T) {
	d := twoTrips()
	calls := NewCalls(RecordsOf(d))
	plain := []string{"goal_trip_target", "goal_trip_2_target", "budget_food_limit", "account_checking_cleared", "event_wedding_spend", "recurring_rent_amount"}
	for _, name := range plain {
		kept := calls.Kept(name)
		if kept == name || !Marked(kept) || Marked(name) || calls.Kept(kept) != kept || calls.Today(kept) != name || !MayName([]byte(name)) {
			t.Errorf("%s is kept as %s, which is %s today", name, kept, calls.Today(kept))
		}
	}
	for _, name := range []string{"net_worth", "goal_trip_nothing", "goal_gone_target", "goal_trip__abc_target", "goal_trip__zzzzzzzzzzzz_target", "pool_crypto_value", "words__0123456789ab_target"} {
		if calls.Kept(name) != name || calls.Today(name) != name || Plain(name) != name || Marked(name) {
			t.Errorf("%s does not stay as it is", name)
		}
	}
	if MayName([]byte("net_worth - liabilities")) {
		t.Error("a formula without a record may have the name of one")
	}

	first, second := calls.Kept("goal_trip_target"), calls.Kept("goal_trip_2_target")
	if got := calls.Shown("max( " + first + ",1 )/" + second); got != "max( goal_trip_target,1 )/goal_trip_2_target" {
		t.Errorf("people read %q", got)
	}
	d.Goals[1].Name = "Journey"
	if now := NewCalls(RecordsOf(d)); now.Today(first) != "goal_journey_target" || now.Today(second) != "goal_trip_target" {
		t.Errorf("with another name they are %s and %s", now.Today(first), now.Today(second))
	}
	d.Goals = d.Goals[:1]
	if now := NewCalls(RecordsOf(d)); now.Today(first) != first || Plain(first) != "goal_trip_target" {
		t.Errorf("without its goal it is %s", now.Today(first))
	}
}
