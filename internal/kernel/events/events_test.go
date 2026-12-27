// SPDX-License-Identifier: MIT

package events_test

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func day(d int) time.Time { return time.Date(2026, time.March, d, 0, 0, 0, 0, time.UTC) }

func spend(id string, d int, amount int64, currency string) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: currency, Date: day(d), Amount: money.New(-amount, currency)}
}

func trip() events.Draft {
	return events.Draft{ID: "trip", Name: " Portugal ", FirstDay: day(5), LastDay: day(10), Note: " beach "}
}

// household has five transactions and the other side of a transfer around a trip from the 5th to the 10th.
func household(t *testing.T) (*kerneltest.Fixture, events.API) {
	f := kerneltest.New(t)
	for _, currency := range []string{"USD", "EUR", "JPY"} {
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: currency, Name: currency, Currency: currency})
	}
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "savings", Name: "Savings", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("before", 4, 100, "USD"),
		spend("first-day", 5, 1000, "USD"),
		spend("last-day", 10, 2000, "USD"),
		spend("after", 11, 400, "USD"),
		domain.Transaction{ID: "transfer", AccountID: "USD", Date: day(6), Amount: money.New(-500, "USD"), TransferAccountID: "savings"},
		domain.Transaction{ID: "arrived", AccountID: "savings", Date: day(6), Amount: money.New(500, "USD"), TransferAccountID: "USD"},
	)
	return f, events.New(f.Kernel)
}

func page(t *testing.T, api events.API) events.Page {
	t.Helper()
	p, err := api.Page(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAddTagsBothEndDays(t *testing.T) {
	_, api := household(t)
	tagged, err := api.Add(t.Context(), trip())
	if err != nil || tagged.Transactions != 2 {
		t.Fatalf("tagged %d, %v; want the first and the last day", tagged.Transactions, err)
	}
	row := page(t, api).Events[0]
	if row.Name != "Portugal" || row.Note != "beach" || !row.FirstDay.Equal(day(5)) || !row.LastDay.Equal(day(10)) {
		t.Errorf("got %+v", row.Draft)
	}
	if row.Transactions != 2 || row.Net.Amount != money.New(-3000, "USD") || !row.Net.Complete() {
		t.Errorf("got %d transactions, net %+v", row.Transactions, row.Net)
	}
}

func TestAddTwiceKeepsOneEvent(t *testing.T) {
	f, api := household(t)
	if _, err := api.Add(t.Context(), trip()); err != nil {
		t.Fatal(err)
	}
	before := f.Store.Dump()
	f.Clock.Set(kerneltest.Now.Add(time.Second))
	again, err := api.Add(t.Context(), trip())
	if err != nil || again.Changed() || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatalf("a repeated submit changed the dataset: %v", err)
	}
}

func TestAddIsAllOrNothing(t *testing.T) {
	f, api := household(t)
	f.Store.FailCommits(errors.New("disk full"))
	before := f.Store.Dump()
	if _, err := api.Add(t.Context(), trip()); err == nil {
		t.Fatal("the failure was hidden")
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Fatal("an event was saved without its transactions")
	}
}

func TestDraftProblems(t *testing.T) {
	_, api := household(t)
	tests := map[string]struct {
		change func(*events.Draft)
		want   []string
	}{
		"blank name":        {func(d *events.Draft) { d.Name = "  " }, []string{events.ProblemName}},
		"no first day":      {func(d *events.Draft) { d.FirstDay = time.Time{} }, []string{events.ProblemFirstDay}},
		"ends before start": {func(d *events.Draft) { d.LastDay = day(4) }, []string{events.ProblemLastDay}},
		"both":              {func(d *events.Draft) { d.Name, d.LastDay = "", day(1) }, []string{events.ProblemName, events.ProblemLastDay}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			draft := trip()
			test.change(&draft)
			_, err := api.Add(t.Context(), draft)
			var invalid *kernel.InvalidError
			if !errors.As(err, &invalid) || !errors.Is(err, kernel.ErrInvalid) {
				t.Fatalf("got %v, want an InvalidError", err)
			}
			var got []string
			for _, problem := range invalid.Problems {
				got = append(got, problem.Code)
			}
			if !reflect.DeepEqual(got, test.want) {
				t.Errorf("got %v, want %v", got, test.want)
			}
		})
	}
	if n := len(page(t, api).Events); n != 0 {
		t.Errorf("%d rejected events were saved", n)
	}
}

func TestOneDayAndOpenEndedEvents(t *testing.T) {
	for name, test := range map[string]struct {
		last            time.Time
		taken, proposed int
	}{"one day": {day(5), 1, 0}, "two weeks": {day(18), 3, 0}, "a day more": {day(19), 0, 3}, "open-ended": {time.Time{}, 0, 3}} {
		t.Run(name, func(t *testing.T) {
			_, api := household(t)
			draft := trip()
			draft.LastDay = test.last
			if tagged, err := api.Add(t.Context(), draft); err != nil || tagged.Transactions != test.taken || tagged.Proposed != test.proposed {
				t.Errorf("took %d and proposed %d, %v; want %d and %d", tagged.Transactions, tagged.Proposed, err, test.taken, test.proposed)
			}
		})
	}
}

func TestEditProposesNewlyCoveredDays(t *testing.T) {
	_, api := household(t)
	if _, err := api.Add(t.Context(), trip()); err != nil {
		t.Fatal(err)
	}
	if _, err := api.SetTagged(t.Context(), "trip", "first-day", false); err != nil {
		t.Fatal(err)
	}
	row := page(t, api).Events[0]
	edit := events.Edit{Draft: row.Draft, Stamp: row.Stamp}
	edit.LastDay = day(11)
	tagged, err := api.Edit(t.Context(), edit)
	if err != nil || tagged.Transactions != 0 || tagged.Proposed != 1 {
		t.Fatalf("took %d and proposed %d, %v; want only the new last day proposed", tagged.Transactions, tagged.Proposed, err)
	}
	if got := page(t, api).Events[0].Transactions; got != 1 {
		t.Errorf("got %d transactions, want the one it had", got)
	}
	if _, err := api.Edit(t.Context(), edit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an outdated form: got %v, want ErrConflict", err)
	}
	edit.ID = "missing"
	if _, err := api.Edit(t.Context(), edit); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a missing event: got %v, want ErrNotFound", err)
	}
	fresh := page(t, api).Events[0]
	if _, err := api.Edit(t.Context(), events.Edit{Draft: events.Draft{ID: "trip"}, Stamp: fresh.Stamp}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("a blank edit: got %v, want ErrInvalid", err)
	}
}

func TestSetTagged(t *testing.T) {
	_, api := household(t)
	if _, err := api.Add(t.Context(), trip()); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		tagged  bool
		changed bool
		want    int
	}{{true, true, 3}, {true, false, 3}, {false, true, 2}, {false, false, 2}} {
		receipt, err := api.SetTagged(t.Context(), "trip", "after", step.tagged)
		if err != nil || receipt.Changed() != step.changed {
			t.Fatalf("%+v: changed %v, %v", step, receipt.Changed(), err)
		}
		if got := page(t, api).Events[0].Transactions; got != step.want {
			t.Fatalf("%+v: got %d", step, got)
		}
	}
	for _, ids := range [][2]string{{"missing", "after"}, {"trip", "missing"}} {
		if _, err := api.SetTagged(t.Context(), ids[0], ids[1], true); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%v: got %v, want ErrNotFound", ids, err)
		}
	}
}

func TestRemoveKeepsTransactionsAndUndoes(t *testing.T) {
	f, api := household(t)
	other := trip()
	other.ID, other.Name = "other", "Other"
	for _, draft := range []events.Draft{trip(), other} {
		if _, err := api.Add(t.Context(), draft); err != nil {
			t.Fatal(err)
		}
	}
	before := f.Store.Dump()
	receipt, err := api.Remove(t.Context(), "trip")
	if err != nil {
		t.Fatal(err)
	}
	p := page(t, api)
	if len(p.Events) != 1 || p.Events[0].ID != "other" || p.Events[0].Transactions != 2 {
		t.Errorf("got %+v", p.Events)
	}
	if n := len(kerneltest.All(t, f, kernel.Transactions)); n != 6 {
		t.Errorf("%d transactions are left, want 6", n)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("undo did not restore the event and its tags: %v", err)
	}
	if _, err := api.Remove(t.Context(), "missing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v, want ErrNotFound", err)
	}
}

func TestNetConvertsAndReportsMissingRates(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions, spend("euro", 6, 1000, "EUR"), spend("yen", 7, 5000, "JPY"))
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.rates", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.10})})
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Add(t.Context(), trip()); err != nil {
		t.Fatal(err)
	}
	net := page(t, api).Events[0].Net
	if net.Amount != money.New(-4100, "USD") || !reflect.DeepEqual(net.Missing, []string{"JPY"}) || net.Complete() {
		t.Errorf("got %+v, want -41.00 USD without JPY", net)
	}
}

func TestOverflowIsAnError(t *testing.T) {
	f, api := household(t)
	f.Broken("amounts too large to add up", integrity.CheckBalance)
	kerneltest.Seed(t, f, kernel.Transactions, spend("huge", 6, math.MaxInt64, "USD"), spend("huge-too", 6, math.MaxInt64, "USD"))
	if _, err := api.Add(t.Context(), trip()); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Page(t.Context()); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("got %v, want ErrOverflow", err)
	}
}

func TestPageOrderAndDanglingTags(t *testing.T) {
	f, api := household(t)
	for _, d := range []events.Draft{
		{ID: "1", Name: "Old", FirstDay: day(1), LastDay: day(1)},
		{ID: "2", Name: "B", FirstDay: day(5), LastDay: day(5)},
		{ID: "3", Name: "A", FirstDay: day(5), LastDay: day(5)},
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	f.Store.Write(t, "transactions", "first-day", nil)
	f.Store.Write(t, "txnlinks", "odd", domain.TxnLink{ID: "odd", Kind: domain.TxnLinkEventTxn, EventID: "1"})
	var names []string
	for _, row := range page(t, api).Events {
		names = append(names, row.Name)
		if row.Transactions != 0 {
			t.Errorf("%s counts a transaction that no longer exists", row.Name)
		}
	}
	if want := []string{"A", "B", "Old"}; !reflect.DeepEqual(names, want) {
		t.Errorf("got %v, want %v", names, want)
	}
}

func TestViewersOnlyLook(t *testing.T) {
	f, api := household(t)
	if _, err := api.Add(t.Context(), trip()); err != nil {
		t.Fatal(err)
	}
	f.Identity.Become(domain.RoleViewer)
	p := page(t, api)
	if p.CanEdit || len(p.Events) != 1 {
		t.Errorf("got %+v", p)
	}
	before := f.Store.Dump()
	row := p.Events[0]
	_, add := api.Add(t.Context(), events.Draft{ID: "x", Name: "X", FirstDay: day(1)})
	_, edit := api.Edit(t.Context(), events.Edit{Draft: row.Draft, Stamp: row.Stamp})
	_, remove := api.Remove(t.Context(), "trip")
	_, untag := api.SetTagged(t.Context(), "trip", "first-day", false)
	for name, err := range map[string]error{"add": add, "edit": edit, "remove": remove, "untag": untag} {
		if !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s: got %v, want ErrForbidden", name, err)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a viewer changed the dataset")
	}
}

// Two events may share days. Each has all of its own transactions, so one can count in both.
func TestEventsMayOverlap(t *testing.T) {
	_, api := household(t)
	for _, draft := range []events.Draft{trip(), {ID: "party", Name: "Party", FirstDay: day(10), LastDay: day(11)}} {
		if _, err := api.Add(t.Context(), draft); err != nil {
			t.Fatal(err)
		}
	}
	var got []string
	for _, row := range page(t, api).Events {
		got = append(got, fmt.Sprintf("%s %d %v", row.Name, row.Transactions, row.Net.Amount))
	}
	if want := []string{"Party 2 -2400 USD", "Portugal 2 -3000 USD"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestIncomeIsNotPartOfTheCost(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "salary", Kind: domain.KindIncome}, domain.Category{ID: "travel", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "pay", AccountID: "USD", Date: day(6), Amount: money.New(300000, "USD"), CategoryID: "salary"},
		domain.Transaction{ID: "refund", AccountID: "USD", Date: day(7), Amount: money.New(500, "USD"), CategoryID: "travel"})
	tagged, err := api.Add(t.Context(), trip())
	if err != nil || tagged.Transactions != 3 {
		t.Fatalf("tagged %d, %v; want both purchases and the refund", tagged.Transactions, err)
	}
	if net := page(t, api).Events[0].Net.Amount; net != money.New(-2500, "USD") {
		t.Errorf("got %v, want -25.00 USD", net)
	}
	// Tagging it by hand still works, for a side job that is the event.
	if _, err := api.SetTagged(t.Context(), "trip", "pay", true); err != nil {
		t.Fatal(err)
	}
	if focus := page(t, api).Focus; !focus.Gained || focus.Amount.Amount != money.New(297500, "USD") {
		t.Errorf("got %+v, want a gain of 2,975.00 USD", focus)
	}
}

func TestFocus(t *testing.T) {
	past := events.Draft{ID: "past", Name: "Past", FirstDay: day(2), LastDay: day(4)}
	older := events.Draft{ID: "older", Name: "Older", FirstDay: day(1), LastDay: day(3)}
	current := events.Draft{ID: "current", Name: "Current", FirstDay: day(5), LastDay: day(10)}
	next := events.Draft{ID: "next", Name: "Next", FirstDay: day(12), LastDay: day(12)}
	later := events.Draft{ID: "later", Name: "Later", FirstDay: day(20)}
	for _, c := range []struct {
		name   string
		drafts []events.Draft
		focus  string
		status events.Status
		cost   int64
	}{
		{"nothing", nil, "", "", 0},
		{"the current one before all others", []events.Draft{past, current, next, later}, "current", events.Current, 3000},
		{"else the next to start", []events.Draft{past, later, next}, "next", events.Upcoming, 0},
		{"else the latest", []events.Draft{older, past}, "past", events.Past, 100},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, api := household(t)
			f.Clock.Set(day(10).Add(15 * time.Hour)) // the last day still counts
			for _, d := range c.drafts {
				if _, err := api.Add(t.Context(), d); err != nil {
					t.Fatal(err)
				}
			}
			p := page(t, api)
			if !p.Today.Equal(day(10)) {
				t.Errorf("today is %v", p.Today)
			}
			if c.focus == "" {
				if p.Focus != nil {
					t.Errorf("got %+v, want none", p.Focus)
				}
				return
			}
			if p.Focus.ID != c.focus || p.Focus.Status != c.status || p.Focus.Amount.Amount.Amount != c.cost || p.Focus.Gained {
				t.Errorf("got %+v", p.Focus)
			}
		})
	}
}

func TestEventsOrderCurrentThenUpcomingThenPast(t *testing.T) {
	f, api := household(t)
	f.Clock.Set(day(10).Add(15 * time.Hour))
	for _, d := range []events.Draft{
		{ID: "past-old", Name: "Past old", FirstDay: day(1), LastDay: day(3)},
		{ID: "past-new", Name: "Past new", FirstDay: day(5), LastDay: day(7)},
		{ID: "current", Name: "Current", FirstDay: day(2)},
		{ID: "upcoming-later", Name: "Upcoming later", FirstDay: day(20), LastDay: day(21)},
		{ID: "upcoming-soon", Name: "Upcoming soon", FirstDay: day(12), LastDay: day(13)},
	} {
		if _, err := api.Add(t.Context(), d); err != nil {
			t.Fatal(err)
		}
	}
	p := page(t, api)
	var got []string
	for _, r := range p.Events {
		got = append(got, r.ID)
	}
	want := []string{"current", "upcoming-soon", "upcoming-later", "past-new", "past-old"}
	if !slices.Equal(got, want) {
		t.Fatalf("event order = %v, want %v", got, want)
	}
}

func TestCostThatCannotBeWritten(t *testing.T) {
	f, api := household(t)
	f.Broken("an amount too large to turn around", integrity.CheckBalance)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "huge", AccountID: "USD", Date: day(20), Amount: money.New(math.MinInt64, "USD")})
	if _, err := api.Add(t.Context(), events.Draft{ID: "huge", Name: "Huge", FirstDay: day(20), LastDay: day(20)}); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Page(t.Context()); !errors.Is(err, money.ErrOverflow) {
		t.Errorf("got %v, want ErrOverflow", err)
	}
}
