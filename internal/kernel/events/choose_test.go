// SPDX-License-Identifier: MIT

package events_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func ids(all events.Choosing, place events.Place) []string {
	var out []string
	for _, p := range all.Payments {
		if p.Place == place {
			out = append(out, p.ID)
		}
	}
	return out
}

// refs returns the payments with these ids as Choosing gave them.
func refs(all events.Choosing, ids ...string) []events.Ref {
	var out []events.Ref
	for _, id := range ids {
		ref := events.Ref{ID: id}
		for _, p := range all.Payments {
			if p.ID == id {
				ref = p.Ref
			}
		}
		out = append(out, ref)
	}
	return out
}

func choosing(t *testing.T, api events.API, id string) events.Choosing {
	t.Helper()
	all, err := api.Choosing(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// kitchen is the case of #725: an event of many weeks beside the household's usual spending.
func kitchen(t *testing.T) (*kerneltest.Fixture, events.API) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "card", Name: "Everyday card", Currency: "USD"}, domain.Account{ID: "yen", Name: "Yen", Currency: "JPY"})
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "room", Name: "Kitchen and bath", Kind: domain.KindExpense},
		domain.Category{ID: "pay", Name: "Kitchen wages", Kind: domain.KindIncome})
	kerneltest.Seed(t, f, kernel.PayeeAliases, domain.PayeeAlias{ID: "a", RawPayee: "KTCHN 0042", Display: "Kitchen Studio"})
	paid := func(id string, d int, amount int64, category, payee, text string) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "card", Date: day(d), Amount: money.New(amount, "USD"), CategoryID: category, Payee: payee, Desc: text}
	}
	tagged := paid("tag", 6, -300, "", "Ann", "")
	tagged.Tags = []string{"new-kitchen"}
	fixed := paid("correction", 7, -900, "", "", "Kitchen")
	fixed.BalanceCheckpointAt = kerneltest.Now
	kerneltest.Seed(t, f, kernel.Transactions,
		paid("food", 2, -5000, "food", "Greengrocer", "New potatoes"),
		paid("alias", 3, -120000, "", "KTCHN 0042", ""),
		paid("text", 4, -2000, "", "Carpenter", "kitchen, second half"),
		paid("category", 5, -700, "room", "Tile shop", ""),
		tagged, fixed,
		paid("wages", 8, 90000, "pay", "Kitchen Ltd", ""),
		paid("kitchens", 9, -100, "", "Kitchenware", ""))
	return f, events.New(f.Kernel)
}

func TestALongEventAsksWhatBelongs(t *testing.T) {
	f, api := kitchen(t)
	added, err := api.Add(t.Context(), events.Draft{ID: "k", Name: "New kitchen", FirstDay: day(1)})
	if err != nil || added.Transactions != 4 || added.Proposed != 2 {
		t.Fatalf("took %d and proposed %d (%v), want the four with its name and the other two", added.Transactions, added.Proposed, err)
	}
	all := choosing(t, api, "k")
	if all.Short || !all.CanEdit || all.Event.Proposed != 2 || all.Event.Net.Amount != money.New(-123000, "USD") {
		t.Errorf("got %+v", all)
	}
	want := events.Payment{Ref: refs(all, "food")[0], Day: day(2), Payee: "Greengrocer", Category: "Groceries", Account: "Everyday card",
		Amount: money.New(-5000, "USD"), Place: events.Proposed, Why: events.WhyDays}
	if last := all.Payments[len(all.Payments)-1]; last.Stamp == "" || !reflect.DeepEqual(last, want) {
		t.Errorf("got %+v, want %+v", last, want)
	}
	if got := all.Payments[len(all.Payments)-2]; got.Payee != "Kitchen Studio" || got.Place != events.Taken || got.Why != "" {
		t.Errorf("got %+v", got)
	}

	// The person takes one out, and answers about the rest in the same step.
	before := f.Store.Dump()
	done, err := api.Choose(t.Context(), events.Choice{EventID: "k", Take: refs(all, "kitchens", "kitchens"), Leave: refs(all, "food", "text")})
	if err != nil || done.Transactions != 1 || done.Proposed != 0 {
		t.Fatalf("got %+v, %v", done, err)
	}
	after := choosing(t, api, "k")
	if got := ids(after, events.Taken); !slices.Equal(got, []string{"kitchens", "tag", "category", "alias"}) || after.Event.Net.Amount != money.New(-121100, "USD") {
		t.Errorf("the event has %v, %v", got, after.Event.Net.Amount)
	}
	if got := ids(after, events.Left); !slices.Equal(got, []string{"text", "food"}) {
		t.Errorf("left out are %v", got)
	}
	again, err := api.Choose(t.Context(), events.Choice{EventID: "k", Take: refs(all, "kitchens"), Leave: refs(all, "food", "text")})
	if err != nil || again.Changed() || again.Transactions != 0 {
		t.Errorf("the same answer again changed something: %+v, %v", again, err)
	}
	if _, err := f.Undo(t.Context(), done.Receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("one undo did not bring back all answers: %v", err)
	}
}

// A payment made after the event was added is proposed with a reason, also for a short event, and one
// that was left out is not proposed again, whatever is edited.
func TestLaterPaymentsAreProposed(t *testing.T) {
	f, api := household(t)
	if _, err := api.Add(t.Context(), trip()); err != nil {
		t.Fatal(err)
	}
	late := spend("late", 6, 700, "USD")
	late.Payee = "PORTUGAL-Tours"
	kerneltest.Seed(t, f, kernel.Transactions, late, spend("later", 7, 50, "USD"))
	all := choosing(t, api, "trip")
	if all.Event.Transactions != 2 || all.Event.Proposed != 2 || !all.Short {
		t.Fatalf("got %+v", all.Event)
	}
	var got []string
	for _, p := range all.Payments {
		got = append(got, fmt.Sprint(p.ID, " ", p.Place, " ", p.Why, " ", p.Suggested))
	}
	if want := []string{"last-day taken  false", "later proposed days true", "late proposed name true", "first-day taken  false"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, err := api.Choose(t.Context(), events.Choice{EventID: "trip", Leave: refs(all, "late", "later")}); err != nil {
		t.Fatal(err)
	}
	row := page(t, api).Events[0]
	row.Draft.FirstDay = day(4)
	edited, err := api.Edit(t.Context(), events.Edit{Draft: row.Draft, Stamp: row.Stamp})
	if err != nil || edited.Transactions != 0 || edited.Proposed != 1 {
		t.Errorf("one day more has to propose its payment and nothing else, and took %d and proposed %d (%v)", edited.Transactions, edited.Proposed, err)
	}
	// Somebody who changes their mind can still take it.
	if _, err := api.SetTagged(t.Context(), "trip", "late", true); err != nil {
		t.Fatal(err)
	}
	if left := ids(choosing(t, api, "trip"), events.Left); !slices.Equal(left, []string{"later"}) {
		t.Errorf("left out are %v", left)
	}
	if _, err := api.Remove(t.Context(), "trip"); err != nil || len(kerneltest.All(t, f, kernel.TxnLinks)) != 0 {
		t.Errorf("answers about an event that is gone stayed: %v", err)
	}
}

func TestChoosingAddsUpAndRefuses(t *testing.T) {
	f, api := kitchen(t)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "abroad", AccountID: "yen", Date: day(3), Amount: money.New(-800, "JPY")})
	if _, err := api.Add(t.Context(), events.Draft{ID: "k", Name: "New kitchen", FirstDay: day(1)}); err != nil {
		t.Fatal(err)
	}
	cost, err := api.Cost(t.Context(), []string{"food", "text", "food", "abroad", "gone"})
	if err != nil || cost.Amount != money.New(-7000, "USD") || !slices.Equal(cost.Missing, []string{"JPY"}) {
		t.Errorf("got %+v, %v", cost, err)
	}
	all, before := choosing(t, api, "k"), f.Store.Dump()
	food := refs(all, "food")
	unasked := func(id string) []events.Ref {
		stamp, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (kernel.Stamp, error) {
			return kernel.StampOf(r, kernel.Transactions, id)
		})
		if err != nil {
			t.Fatal(err)
		}
		return []events.Ref{{ID: id, Stamp: stamp}}
	}
	for name, test := range map[string]struct {
		choice events.Choice
		want   error
	}{
		"no such event":      {events.Choice{EventID: "gone", Take: food}, kernel.ErrNotFound},
		"no payment to take": {events.Choice{EventID: "k", Take: refs(all, "food", "gone")}, kernel.ErrNotFound},
		"none to leave":      {events.Choice{EventID: "k", Take: food, Leave: refs(all, "gone")}, kernel.ErrNotFound},
		"both":               {events.Choice{EventID: "k", Take: refs(all, "text", "food"), Leave: food}, kernel.ErrInvalid},
		"income":             {events.Choice{EventID: "k", Take: unasked("wages")}, kernel.ErrInvalid},
		"a correction":       {events.Choice{EventID: "k", Leave: unasked("correction")}, kernel.ErrInvalid},
		"not as shown":       {events.Choice{EventID: "k", Take: []events.Ref{{ID: "food"}}}, kernel.ErrConflict},
	} {
		if _, err := api.Choose(t.Context(), test.choice); !errors.Is(err, test.want) || !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("%s: got %v, want %v, and nothing may have changed", name, err, test.want)
		}
	}
	if _, err := api.Choosing(t.Context(), "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

// Between looking and answering somebody else may change, delete or use one of the payments. Then none of
// the answers is written, and a fresh look has what is true now.
func TestAnAnswerAboutWhatHasChangedIsRefused(t *testing.T) {
	remove := func(tx *kernel.Tx) error { _, err := kernel.Delete(tx, kernel.Transactions, "food"); return err }
	dearer := func(tx *kernel.Tx) error {
		food, err := kernel.Require(tx, kernel.Transactions, "food")
		if err != nil {
			return err
		}
		food.Amount = money.New(-9900, "USD")
		return kernel.Put(tx, kernel.Transactions, food)
	}
	for name, test := range map[string]struct {
		change func(*kerneltest.Fixture, events.API) error
		want   error
	}{
		"deleted": {func(f *kerneltest.Fixture, _ events.API) error { return do(t, f, remove) }, kernel.ErrNotFound},
		"changed": {func(f *kerneltest.Fixture, _ events.API) error { return do(t, f, dearer) }, kernel.ErrConflict},
		"in party": {func(_ *kerneltest.Fixture, api events.API) error {
			_, err := api.SetTagged(t.Context(), "party", "food", true)
			return err
		}, kernel.ErrConflict},
	} {
		f, api := kitchen(t)
		for _, draft := range []events.Draft{{ID: "k", Name: "New kitchen", FirstDay: day(1)}, {ID: "party", Name: "Party", FirstDay: day(20)}} {
			if _, err := api.Add(t.Context(), draft); err != nil {
				t.Fatal(err)
			}
		}
		seen := choosing(t, api, "k")
		if err := test.change(f, api); err != nil {
			t.Fatal(err)
		}
		before := f.Store.Dump()
		if _, err := api.Choose(t.Context(), events.Choice{EventID: "k", Take: refs(seen, "kitchens", "food")}); !errors.Is(err, test.want) || !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("%s: got %v, want %v, and nothing may have changed", name, err, test.want)
		}
		now := choosing(t, api, "k")
		if name == "in party" && !slices.Equal(now.Payments[len(now.Payments)-1].Events, []string{"Party"}) {
			t.Errorf("the other event is not named: %+v", now.Payments)
		}
		if _, err := api.Choose(t.Context(), events.Choice{EventID: "k", Take: refs(now, ids(now, events.Proposed)...)}); err != nil {
			t.Errorf("%s: after another look: %v", name, err)
		}
	}
}

func do(t *testing.T, f *kerneltest.Fixture, plan func(*kernel.Tx) error) error {
	_, err := f.Do(t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: plan})
	return err
}

// Money back lowers the cost. A transfer between own accounts is neither proposed nor counted.
func TestWhatCountsInTheCost(t *testing.T) {
	f, api := household(t)
	back := spend("back", 6, -400, "USD")
	back.Payee = "Shop"
	kerneltest.Seed(t, f, kernel.Transactions, back)
	added, err := api.Add(t.Context(), trip())
	if err != nil || added.Transactions != 3 || added.Proposed != 0 {
		t.Fatalf("got %+v, %v", added, err)
	}
	all := choosing(t, api, "trip")
	if got := ids(all, events.Taken); !slices.Equal(got, []string{"last-day", "back", "first-day"}) || all.Event.Net.Amount != money.New(-2600, "USD") {
		t.Errorf("got %v for %v", got, all.Event.Net.Amount)
	}
	if cost, err := api.Cost(t.Context(), []string{"back", "transfer", "first-day"}); err != nil || cost.Amount != money.New(-600, "USD") {
		t.Errorf("got %+v, %v", cost, err)
	}
}

// Only whole words of the name speak for a payment, and in a name of short words the longest ones.
func TestTheNameSpeaksForAPayment(t *testing.T) {
	for _, test := range []struct {
		name, payee string
		want        events.Why
	}{
		{"New kitchen", "New Moon Books", events.WhyDays},
		{"New kitchen", "KITCHEN-Outlet", events.WhyName},
		{"New kitchen", "Kitchenette", events.WhyDays},
		{"A spa", "A bakery", events.WhyDays},
		{"A spa", "City Spa", events.WhyName},
		{"Éclair", "ÉCLAIR & Co", events.WhyName},
		{"!!!", "???", events.WhyDays},
	} {
		f := kerneltest.New(t)
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "USD", Name: "USD", Currency: "USD"})
		api := events.New(f.Kernel)
		if _, err := api.Add(t.Context(), events.Draft{ID: "e", Name: test.name, FirstDay: day(1)}); err != nil {
			t.Fatal(err)
		}
		one := spend("one", 3, 100, "USD")
		one.Payee, one.Date = test.payee, one.Date.Add(9*time.Hour)
		kerneltest.Seed(t, f, kernel.Transactions, one)
		got := choosing(t, api, "e").Payments
		if len(got) != 1 || got[0].Why != test.want || got[0].Suggested != (test.want != events.WhyDays) || !got[0].Day.Equal(day(3)) {
			t.Errorf("%q and %q: got %+v, want %s", test.name, test.payee, got, test.want)
		}
	}
}
