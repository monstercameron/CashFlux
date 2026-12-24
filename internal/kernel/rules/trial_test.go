// SPDX-License-Identifier: MIT

package rules_test

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/money"
	engine "github.com/monstercameron/CashFlux/internal/rules"
)

var ride = rules.Choice{ID: "ride", Name: "Getting around"}

func saw(id, payee string, on time.Time, cents int64, category, name string) rules.Transaction {
	return rules.Transaction{ID: id, Payee: payee, Day: on, Amount: money.New(-cents, "USD"), Category: rules.Choice{ID: category, Name: name}}
}

func counts(p rules.PastTrial) string {
	return fmt.Sprintf("%d change, %d replaced, %d categories, %d fillable", p.Changes, p.Replaced, p.Categories, p.Fillable)
}

// asListed checks that a pass changed the transactions of a trial's list, in what the list says and in
// nothing else. saved are the transactions from before the pass.
func asListed(t *testing.T, f *kerneltest.Fixture, list []rules.Changed, saved []domain.Transaction) {
	t.Helper()
	if !slices.IsSortedFunc(list, func(a, b rules.Changed) int { return b.Transaction.Day.Compare(a.Transaction.Day) }) {
		t.Errorf("not the newest first: %+v", list)
	}
	want := slices.Clone(saved)
	for _, c := range list {
		i := slices.IndexFunc(want, func(t domain.Transaction) bool { return t.ID == c.Transaction.ID })
		now, does := &want[i], c.Does
		if c.Transaction.Category.ID != now.CategoryID || c.Transaction.Amount != now.Amount {
			t.Errorf("%s is listed as %+v", now.ID, c.Transaction)
		}
		if does.Category.ID != "" {
			now.CategoryID = does.Category.ID
		}
		if does.Member.ID != "" {
			now.SetOwners([]string{does.Member.ID})
		}
		if does.Pays.ID != "" {
			now.BillAccountID = does.Pays.ID
		}
		if does.Rename != "" {
			now.Desc = does.Rename
		}
		now.Tags = append(now.Tags, does.Tags...)
		now.Reviewed, now.ExcludeFromReports = now.Reviewed || does.Reviewed, now.ExcludeFromReports || does.LeaveOut
	}
	if got := kerneltest.All(t, f, kernel.Transactions); !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
}

func TestATrialListsWhatChanges(t *testing.T) {
	f, api := household(t)
	owned := spent("owned", today, "Uber", "ride", 700)
	owned.SetOwners([]string{"ben"})
	owned.Tags = []string{"trip"}
	kerneltest.Seed(t, f, kernel.Transactions, owned)
	form := must[rules.Form](t)(api.Form(t.Context(), rules.Seed{RuleID: "uber"}))
	d := form.Draft
	d.Tags, d.Rename, d.MemberID, d.PaysID, d.LeaveOut, d.Past = []string{"trip", "car"}, "A ride", "ana", "savings", true, rules.Change

	trial := must[rules.Trial](t)(api.Try(t.Context(), d))
	savings, ana := rules.Choice{ID: "savings", Name: "Savings"}, rules.Choice{ID: "ana", Name: "Ana"}
	want := []rules.Changed{
		{Transaction: saw("owned", "Uber", today, 700, "ride", "Getting around"), Does: rules.Does{Pays: savings, Tags: []string{"car"}, Rename: "A ride", LeaveOut: true}},
		{Transaction: saw("eats", "Uber Eats", day(2026, time.March, 10), 300, "out", "Eating out"), Does: rules.Does{Category: ride, Member: ana, Pays: savings, Tags: d.Tags, Rename: "A ride", LeaveOut: true}},
		{Transaction: saw("oldest", "Uber", day(2025, time.April, 1), 200, "", ""), Does: rules.Does{Category: ride, Member: ana, Pays: savings, Tags: d.Tags, Rename: "A ride", LeaveOut: true}},
		{Transaction: saw("too-old", "Uber", day(2025, time.March, 31), 100, "ride", "Getting around"), Does: rules.Does{Member: ana, Pays: savings, Tags: d.Tags, Rename: "A ride", LeaveOut: true}},
	}
	if !reflect.DeepEqual(trial.Past.List, want) {
		t.Errorf("got\n%+v\nwant\n%+v", trial.Past.List, want)
	}
	var fitting []string
	for _, each := range trial.Fitting {
		fitting = append(fitting, each.ID)
	}
	if got := strings.Join(fitting, " "); got != "owned eats oldest" || len(fitting) != trial.Fits {
		t.Errorf("it fits %q, and says %d", got, trial.Fits)
	}

	saved := kerneltest.All(t, f, kernel.Transactions)
	must[kernel.Receipt](t)(api.Edit(t.Context(), d))
	asListed(t, f, trial.Past.List, saved)

	d.Past, d.Stamp = rules.Leave, must[rules.Form](t)(api.Form(t.Context(), rules.Seed{RuleID: "uber"})).Draft.Stamp
	if again := must[rules.Trial](t)(api.Try(t.Context(), d)); len(again.Past.List) != 0 {
		t.Errorf("nothing is to change, and it lists %+v", again.Past.List)
	}
}

func TestWhereTheCategoriesComeFrom(t *testing.T) {
	f, api := household(t)
	for i, name := range []string{"Echo", "Delta", "Charlie", "Bravo", "Alfa"} { // 3 to 7 of them
		kerneltest.Seed(t, f, kernel.Rules, engine.Rule{ID: name, Match: name, SetCategoryID: "out", Order: i + 2})
		for n := range i + 3 {
			kerneltest.Seed(t, f, kernel.Transactions, spent(fmt.Sprint(name, n), today, name, "out", 1))
		}
	}
	kerneltest.Seed(t, f, kernel.Rules, engine.Rule{ID: "tags", Match: "Tea", SetTags: []string{"hot"}, Order: 9})
	halves := spent("halves", today, "Alfa", "", 200)
	halves.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: money.New(-100, "USD")}, {Amount: money.New(-100, "USD")}}
	kerneltest.Seed(t, f, kernel.Transactions, spent("tea", today, "Tea", "food", 1), spent("named", today, "Eating out", "", 1), halves)

	got := page(t, api, rules.View{}).Standing
	out := rules.Choice{ID: "out", Name: "Eating out"}
	part := func(name string, count int) rules.Part {
		return rules.Part{Kind: rules.PartRule, RuleID: name, Text: name, Category: out, Count: count}
	}
	want := []rules.Part{part("Alfa", 8), part("Bravo", 6), part("Charlie", 5), part("Delta", 4), part("Echo", 3),
		{Kind: rules.PartOthers, Rules: 2, Count: 3}, {Kind: rules.PartHand, Count: 1}, {Kind: rules.PartOpen, Count: 2}}
	if !reflect.DeepEqual(got.Parts, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got.Parts, want)
	}
	all := 0
	for _, p := range got.Parts {
		all += p.Count
	}
	// A split is nobody's to fill, and the name of a category files only what is new.
	if all != got.Counted || got.Covered != 29 || got.Uncategorized != 4 || got.Fillable != 1 {
		t.Errorf("%d in all, and %+v", all, got)
	}
	receipt := must[kernel.Receipt](t)(api.FilePast(t.Context(), rules.Past{How: rules.Fill, Since: rules.LastTwelveMonths}))
	if left := page(t, api, rules.View{}).Standing; got.Uncategorized-left.Uncategorized != got.Fillable || left.Fillable != 0 || !receipt.Changed() {
		t.Errorf("filing left %+v", left)
	}
}
