// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package activity_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/activity"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func open(t *testing.T, api activity.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/activity", address, page.Page(api), page.Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func hasNot(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

func closed(s *webuitest.Screen) func() bool {
	return func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 }
}

func TestTheDay(t *testing.T) {
	s := open(t, newExample(), "/activity?show=100")
	s.WaitFor("the answer", has(s, "6 changes were made today, 3 of them by you."))
	for _, text := range []string{
		"Today", "Yesterday", "Dec 18", "No date",
		"Money moved: Groceries", "Amount: $640.00, was $600.00",
		"Amount: $600.00, was $550.00, and 2 more",
		"Transaction added: Whole Foods −$84.20",
		"Transactions changed: Costco and 11 more", "By a rule",
		"To-do done", "Undone by Alex", "An earlier change undone",
		"Alex, with the assistant", "File imported: Kontoauszug März Musterhausverwaltung Nordrhein-Westfalen.csv", "Exchange rate: 1.17, was 1.08",
		"Added 'Crib and registry items' ($450)", "Robin", "Updated a transaction",
	} {
		s.WaitFor(text, has(s, text))
	}
}

// What is not known is left out: who it was, and the time of a day.
func TestOnlyWhatIsKnown(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	day := func(day time.Time, change activity.Change) activity.Day {
		change.Day, change.Records, change.Kind, change.Action, change.Name, change.Fields = day, 1, activity.Event, activity.Added, "Wedding",
			[]activity.Field{{Key: activity.FieldDay, Now: today.AddDate(0, 3, 0)}}
		return activity.Day{Day: day, Changes: []activity.Change{change}}
	}
	s := open(t, answers{page: activity.Page{Today: today, Opening: activity.Opening{Case: activity.Unsigned, Count: 1}, Days: []activity.Day{
		day(today, activity.Change{ID: "unsigned", At: today.Add(14 * time.Hour)}),
		day(today.AddDate(0, 0, -2), activity.Change{ID: "untimed", By: activity.Person{ID: "a", Name: "Alex"}}),
	}}}, "/activity")
	s.WaitFor("the changes", has(s, "Event added: Wedding Mar 21"))
	for id, want := range map[string]string{"unsigned": "2:00 PM", "untimed": "Alex"} {
		row := s.QueryAll(`[data-row="` + id + `"]`)
		if len(row) != 1 {
			t.Fatalf("%d rows for %s", len(row), id)
		}
		if got := row[0].Text(); !strings.HasSuffix(got, want) || strings.Contains(got, "Somebody") || strings.Contains(got, "12:00") {
			t.Errorf("%s: %q", id, got)
		}
	}
	s = open(t, newExample(), "/activity?open=dated")
	s.WaitFor("who and which day", has(s, "Robin did this Jun 4."))
}

// The title has the name of the record already, so the detail behind it is the next one that says more.
func TestNoNameTwice(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	change := func(id string, kind activity.Kind, name string, more ...activity.Field) activity.Change {
		fields := append([]activity.Field{{Key: activity.FieldName, Now: name}}, more...)
		return activity.Change{ID: id, Day: today, Records: 1, Kind: kind, Action: activity.Added, Name: name, Fields: fields, FieldCount: len(fields)}
	}
	s := open(t, answers{page: activity.Page{Today: today, Opening: activity.Opening{Case: activity.Unsigned, Count: 2}, Days: []activity.Day{{Day: today, Changes: []activity.Change{
		change("file", activity.File, "joint-checking.csv"),
		change("event", activity.Event, "Wedding", activity.Field{Key: activity.FieldDay, Now: today.AddDate(0, 3, 0)}),
	}}}}}, "/activity")
	s.WaitFor("the changes", has(s, "Event added: Wedding Mar 21"))
	for id, name := range map[string]string{"file": "joint-checking.csv", "event": "Wedding"} {
		row := s.QueryAll(`[data-row="` + id + `"]`)
		if len(row) != 1 {
			t.Fatalf("%d rows for %s", len(row), id)
		}
		if got := row[0].Text(); strings.Count(got, name) != 1 {
			t.Errorf("%s says its name again: %q", id, got)
		}
	}
}

// A payment that is put into an event or taken out of it says which one. Only a move has two of them.
func TestTheEventOfAPayment(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	change := func(id, command string, now, before any) activity.Change {
		return activity.Change{ID: id, Command: command, Day: today, Records: 1, Kind: activity.Transaction, Action: activity.Changed, Name: "Babylist",
			Fields: []activity.Field{{Key: "event", Now: now, Before: before}}, FieldCount: 1}
	}
	s := open(t, answers{page: activity.Page{Today: today, Opening: activity.Opening{Case: activity.Unsigned, Count: 4}, Days: []activity.Day{{Day: today, Changes: []activity.Change{
		change("in", "events.tag", "Nursery", nil),
		change("out", "events.untag", nil, "Weekend away"),
		change("moved", "events.tag", "Nursery", "Wedding"),
		{ID: "unnamed", Command: "events.tag", Day: today, Records: 1, Kind: activity.Transaction, Action: activity.Changed},
	}}}}}, "/activity")
	s.WaitFor("the changes", has(s, "Added to an event"))
	for id, want := range map[string]string{
		"in": "Added to an event: Babylist Nursery", "out": "Taken out of an event: Babylist Weekend away",
		"moved": "Added to an event: Babylist Event: Nursery, was Wedding", "unnamed": "Added to an event",
	} {
		row := s.QueryAll(`[data-row="` + id + `"]`)
		if len(row) != 1 {
			t.Fatalf("%d rows for %s", len(row), id)
		}
		if got := row[0].Text(); !strings.HasPrefix(got, want) || strings.Contains(got, "none") {
			t.Errorf("%s: %q, not %q", id, got, want)
		}
	}
}

// answers returns one opening whatever the view.
type answers struct {
	activity.API
	page activity.Page
}

func (a answers) Page(context.Context, activity.View) (activity.Page, error) { return a.page, nil }

func TestAnswers(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	friday, alex, you := today.AddDate(0, 0, -3), activity.Person{ID: "a", Name: "Alex"}, activity.Person{ID: "p", Name: "Priya", You: true}
	for _, c := range []struct {
		want    string
		opening activity.Opening
	}{
		{"You made 1 change today.", activity.Opening{Case: activity.OnlyYou, Count: 1, Mine: 1}},
		{"You made 4 changes today.", activity.Opening{Case: activity.OnlyYou, Count: 4, Mine: 4}},
		{"Alex made 2 changes today.", activity.Opening{Case: activity.OnlyOne, Count: 2, Person: alex}},
		{"1,200 changes were made today, 4 of them by you.", activity.Opening{Case: activity.Mixed, Count: 1200, Mine: 4}},
		{"1 change was made today, not by you.", activity.Opening{Case: activity.Others, Count: 1}},
		{"6 changes were made today, none of them by you.", activity.Opening{Case: activity.Others, Count: 6}},
		{"1 change today.", activity.Opening{Case: activity.Unsigned, Count: 1}},
		{"3 changes today.", activity.Opening{Case: activity.Unsigned, Count: 3}},
		{"Nothing has changed since Dec 18.", activity.Opening{Case: activity.Quiet, LastDay: friday}},
		{"Alex has changed nothing since Dec 18.", activity.Opening{Case: activity.Quiet, LastDay: friday, Person: alex}},
		{"You have changed nothing since Dec 18.", activity.Opening{Case: activity.Quiet, LastDay: friday, Person: you}},
		{"Alex has not changed anything yet.", activity.Opening{Case: activity.Never, Person: alex}},
		{"You have not changed anything yet.", activity.Opening{Case: activity.Never, Person: you}},
		{"No change to Groceries is on record.", activity.Opening{Case: activity.Never, Record: "Groceries"}},
		{"No change to this is on record.", activity.Opening{Case: activity.Never}},
		{"Groceries has changed 3 times. The last time was today.", activity.Opening{Case: activity.OneRecord, Count: 3, Record: "Groceries", LastDay: today}},
		{"Groceries has changed 1 time. That was yesterday.", activity.Opening{Case: activity.OneRecord, Count: 1, Record: "Groceries", LastDay: today.AddDate(0, 0, -1)}},
		{"Nothing has changed yet", activity.Opening{}},
	} {
		t.Run(c.want, func(t *testing.T) {
			s := open(t, answers{page: activity.Page{Today: today, Opening: c.opening}}, "/activity")
			s.WaitFor("the answer", has(s, c.want))
		})
	}
}

// The time line says how much was changed on each day, and lists the day somebody chooses.
func TestTimeLine(t *testing.T) {
	s := open(t, newExample(), "/activity?days=1")
	s.WaitFor("the time line", has(s, "Changes in the last four weeks"))
	s.WaitFor("the busiest day", has(s, "6 changes3 by you"))
	if got := len(s.QueryAll("[data-day]")); got != 28 {
		t.Errorf("%d days, want 28", got)
	}
	s.Press("button", "Show only today")
	s.WaitFor("the way back", has(s, "Show all days"))
	s.WaitFor("only that day", hasNot(s, "Yesterday"))
	s.Press("button", "Show all days")
	s.WaitFor("all days again", has(s, "Yesterday"))

	s = open(t, newExample(), "/activity?day=2026-12-18")
	s.WaitFor("a chosen day", has(s, "Fri, Dec 18"))
	s.WaitFor("the others to go", hasNot(s, "Whole Foods"))
	s = open(t, newExample(), "/activity?day=2026-12-13&q=nothing")
	s.WaitFor("nothing on it", has(s, "No change matches"))
	s.Press("button", "Clear filters")
	s.WaitFor("everything", has(s, "Whole Foods"))
}

func TestReadAChange(t *testing.T) {
	s := open(t, newExample(), "/activity?open=budget")
	for _, text := range []string{
		"Alex did this today at 2:05 PM.", "$600.00, was $550.00", "Starts again", "every month, was every week",
		"Holidays, was empty", "1 other detail", "Later changes",
	} {
		s.WaitFor(text, has(s, text))
	}
	if link := s.Find("link", "Open the budget"); link != nil {
		if href, _ := link.Attr("href"); href != "/budgets?open=Groceries" {
			t.Errorf("the budget is at %q", href)
		}
	}
	s.Press("button", "Close")
	s.WaitFor("the drawer to close", closed(s))
}

func TestWhyAChangeStays(t *testing.T) {
	for address, want := range map[string]string{
		"/activity?open=old":    "It was recorded by an earlier version of CashFlux",
		"/activity?open=backup": "This cannot be undone.",
		"/activity?open=bill":   "It is too long ago to undo.",
		"/activity?open=role":   "You are not allowed to undo this.",
		"/activity?open=undid":  "To take this back, go to the earlier change.",
		"/activity?undo=role":   "You are not allowed to undo this.",
		"/activity?undo=house":  "This cannot be undone, because Tile shop still uses it.",
		"/activity?open=gone":   "This no longer exists",
		"/activity?undo=gone":   "This no longer exists",
	} {
		t.Run(address, func(t *testing.T) {
			s := open(t, newExample(), address)
			s.WaitFor("the reason", has(s, want))
			for _, button := range s.QueryAll(`[role="dialog"] button`) {
				if name := button.Text(); strings.HasPrefix(name, "Undo") {
					t.Errorf("%q is offered all the same", name)
				}
			}
		})
	}
}

func TestUndoWithWhatDependsOnIt(t *testing.T) {
	s := open(t, newExample(), "/activity?undo=budget")
	s.WaitFor("what happens", has(s, "Groceries goes back to how it was. 1 later change depends on it and will be undone too."))
	s.WaitFor("the amounts", has(s, "$550.00, now $600.00"))
	s.Press("button", "Undo 2 changes")
	s.WaitFor("the drawer to close", closed(s))
	s.WaitFor("the entry", has(s, "7 changes were made today, 4 of them by you."))
	s.WaitFor("the mark", has(s, "Undone by you"))
}

func TestPutBack(t *testing.T) {
	s := open(t, newExample(), "/activity?open=gym")
	s.WaitFor("who undid it", has(s, "Alex undid it today at 9:40 AM."))
	s.Press("button", "Close")
	s.WaitFor("the drawer to close", closed(s))
	s.Press("button", "Put back: Cancel the gym trial")
	s.WaitFor("what happens", has(s, "Yes, now No"))
	s.Press("button", "Put it back")
	s.WaitFor("the drawer to close", closed(s))
	s.WaitFor("the entry", has(s, "An undone change put back"))
	s.WaitFor("the mark to go", hasNot(s, "Undone by Alex"))
}

func TestBalances(t *testing.T) {
	s := open(t, newExample(), "/activity?undo=paid")
	for _, text := range []string{
		"Payment to Visa will be removed.", "The statement of Dec 19 for Everyday checking has to be matched again.",
		"The balance of Visa was typed in on Dec 19, after this. Check it afterwards.",
		"$1,264.50", "Now $1,204.50", "You owe $540.20", "You owe $480.20 now",
	} {
		s.WaitFor(text, has(s, text))
	}
	s = open(t, newExample(), "/activity?undo=file")
	s.WaitFor("the unknown balance", has(s, "Its balance cannot be worked out"))
}

type favorBalances struct{ activity.API }

func (f favorBalances) Plan(ctx context.Context, id string) (activity.Plan, error) {
	p, err := f.API.Plan(ctx, id)
	if err == nil && id == "paid" {
		p.Balances = []activity.Balance{
			{AccountID: "to-owed", Account: "Refund card", Now: dollars(10000), After: dollars(-5000), Debt: true},
			{AccountID: "to-favor", Account: "Charge card", Now: dollars(-5000), After: dollars(10000), Debt: true},
			{AccountID: "both-favor", Account: "Overpaid card", Now: dollars(8000), After: dollars(12000), Debt: true},
		}
	}
	return p, err
}

func TestDebtBalancesInFavor(t *testing.T) {
	s := open(t, favorBalances{newExample()}, "/activity?undo=paid")
	for _, text := range []string{
		"You owe $50", "$100 in your favor now",
		"$100 in your favor", "You owe $50 now",
		"$120 in your favor", "$80 in your favor now",
	} {
		s.WaitFor(text, has(s, text))
	}
}

// busy is an example whose undo is refused as long as conflicts are left. Then it says it has
// written something, as the kernel does.
type busy struct {
	activity.API
	conflicts atomic.Int32
	stamp     atomic.Value
}

func (b *busy) Undo(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error) {
	if b.conflicts.Add(-1) >= 0 {
		return kernel.Receipt{}, kernel.ErrConflict
	}
	b.stamp.Store(string(stamp))
	receipt, err := b.API.Undo(ctx, id, stamp)
	receipt.Changes = []kernel.Change{{Table: "budgets", ID: "groceries", After: json.RawMessage("{}")}}
	return receipt, err
}

func TestChangedMeanwhile(t *testing.T) {
	api := &busy{API: newExample()}
	api.conflicts.Store(1)
	s := open(t, api, "/activity?undo=bought")
	s.Press("button", "Undo this change")
	s.WaitFor("the explanation", has(s, "This changed meanwhile. Look at it again. Whole Foods will be removed."))
	s.Press("button", "Undo this change")
	s.WaitFor("the message", has(s, "Change undone"))
	s.WaitFor("the drawer to close", closed(s))
	if got := api.stamp.Load(); got != "0" {
		t.Errorf("the stamp of the plan is lost: %v", got)
	}
}

func TestFilters(t *testing.T) {
	s := open(t, newExample(), "/activity?member=alex&kind=rule")
	s.WaitFor("nothing", has(s, "No change matches"))
	s.Press("button", "Clear filters")
	s.WaitFor("everything", has(s, "Whole Foods"))

	s = open(t, newExample(), "/activity?source=rule&days=7")
	s.WaitFor("the rule's change", has(s, "Costco and 11 more"))
	s.WaitFor("the others to go", hasNot(s, "Whole Foods"))

	s = open(t, newExample(), "/activity?q=whole")
	s.WaitFor("what was searched", has(s, "Whole Foods"))
	s.WaitFor("the others to go", hasNot(s, "Costco"))
}

// asked remembers the last view it was asked for.
type asked struct {
	activity.API
	view atomic.Pointer[activity.View]
}

func (a *asked) Page(ctx context.Context, view activity.View) (activity.Page, error) {
	a.view.Store(&view)
	page, err := a.API.Page(ctx, view)
	page.HasOlder = view.Limit < 100
	return page, err
}

func TestAddressAndOlderChanges(t *testing.T) {
	api := &asked{API: newExample()}
	s := open(t, api, "/activity?budget=Groceries&days=no")
	s.WaitFor("one record", has(s, "Groceries has changed 2 times."))
	if got, want := *api.view.Load(), (activity.View{Record: activity.Ref{Kind: activity.Budget, ID: "Groceries"}}); got != want {
		t.Errorf("asked for %+v, want %+v", got, want)
	}
	s.Press("button", "Show older changes")
	s.WaitFor("more", func() bool { return api.view.Load().Limit == 100 })
	s.WaitFor("the end", hasNot(s, "Show older changes"))
	s.Press("link", "Show all changes")
	s.WaitFor("all of them", has(s, "Whole Foods"))
}

// final is an example whose restored backup says what to do instead of undoing it.
type final struct{ activity.API }

func (f final) Change(ctx context.Context, id string) (activity.Details, error) {
	out, err := f.API.Change(ctx, id)
	out.Change.Final = "test.final" // a code without words is shown as it is
	return out, err
}

func TestWhatToDoInstead(t *testing.T) {
	s := open(t, final{newExample()}, "/activity?open=backup")
	s.WaitFor("why", has(s, "This cannot be undone. test.final"))
}

// ruled is an example in which a rule between records stands in the way of undoing the house.
type ruled struct{ activity.API }

func (r ruled) Plan(ctx context.Context, id string) (activity.Plan, error) {
	out, err := r.API.Plan(ctx, id)
	out.Blocked, out.BlockedBy, out.Broken = activity.BreaksRule, "", kernel.Problem{Code: categories.RuleCircle, Args: []any{"Bathroom", "House"}}
	return out, err
}

func TestWhatWouldNotGoTogether(t *testing.T) {
	s := open(t, ruled{newExample()}, "/activity?undo=house")
	s.WaitFor("why", has(s, "This cannot be undone now, because of what was changed since."))
	s.WaitFor("what", has(s, "“Bathroom” and “House” would be part of each other."))
	for _, button := range s.QueryAll(`[role="dialog"] button`) {
		if name := button.Text(); strings.HasPrefix(name, "Undo") {
			t.Errorf("%q is offered all the same", name)
		}
	}
}

// looker is an example for a member who may only look.
type looker struct{ activity.API }

func (l looker) Page(ctx context.Context, view activity.View) (activity.Page, error) {
	page, err := l.API.Page(ctx, view)
	page.CanEdit = false
	for _, day := range page.Days {
		for i := range day.Changes {
			day.Changes[i].State = activity.NotAllowed
		}
	}
	return page, err
}

func TestViewersOnlyLook(t *testing.T) {
	s := open(t, looker{newExample()}, "/activity")
	s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
	for _, button := range s.QueryAll("button") {
		if name := button.Text(); name == "Undo" || name == "Put back" {
			t.Errorf("a viewer is offered %q", name)
		}
	}
}

// broken fails until it is mended.
type broken struct {
	activity.API
	mended atomic.Bool
}

func (b *broken) Page(ctx context.Context, view activity.View) (activity.Page, error) {
	if !b.mended.Load() {
		return activity.Page{}, errors.New("disk")
	}
	return b.API.Page(ctx, view)
}

func (b *broken) Change(ctx context.Context, id string) (activity.Details, error) {
	if !b.mended.Load() {
		return activity.Details{}, errors.New("disk")
	}
	return b.API.Change(ctx, id)
}

func TestAHistoryThatCannotBeReadIsNotEmpty(t *testing.T) {
	api := &broken{API: newExample()}
	s := open(t, api, "/activity")
	s.WaitFor("the failure", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
	if has(s, "Nothing has changed yet")() {
		t.Error("it says that nothing has changed")
	}
	api.mended.Store(true)
	s.Press("button", "Try again")
	s.WaitFor("the changes", has(s, "Whole Foods"))
}

type wholeExample struct {
	activity.API
	page   activity.Page
	detail activity.Details
}

func (w wholeExample) Page(context.Context, activity.View) (activity.Page, error) {
	return w.page, nil
}

func (w wholeExample) Change(context.Context, string) (activity.Details, error) {
	return w.detail, nil
}

func TestWholeHouseholdChangeCopy(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	change := activity.Change{
		ID: "own-1", Command: "setup.startOwn", Day: today, At: today.Add(9 * time.Hour),
		Action: activity.Removed, Kind: activity.Other, Records: 3776, State: activity.Fixed,
	}
	api := wholeExample{
		page: activity.Page{
			Today: today, CanEdit: true, Matching: 1,
			Opening: activity.Opening{Case: activity.OnlyYou, Count: 1, Mine: 1},
			Days:    []activity.Day{{Day: today, Changes: []activity.Change{change}}},
		},
		detail: activity.Details{Change: change, Today: today},
	}
	s := open(t, api, "/activity?open=own-1")
	s.WaitFor("title", has(s, "Started with your own household"))
	s.WaitFor("record count", has(s, "3,776 records"))
	s.WaitFor("reason", has(s, "This replaced the whole household, so it can only be undone right afterwards."))
}

func TestPartialIndexSaysPreparingAndHidesFinalCounts(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	change := activity.Change{
		ID: "p-1", Command: "transactions.add", Day: today, At: today.Add(9 * time.Hour),
		Action: activity.Added, Kind: activity.Transaction, Name: "Coffee", State: activity.Possible,
	}
	s := open(t, answers{page: activity.Page{
		Today: today, CanEdit: true, Partial: true, Matching: 1,
		Opening: activity.Opening{Case: activity.OnlyYou, Count: 1, Mine: 1},
		Lately:  []activity.DayCount{{Day: today, Count: 1, Mine: 1}},
		Days:    []activity.Day{{Day: today, Changes: []activity.Change{change}}},
	}}, "/activity")
	s.WaitFor("preparing notice", has(s, "Older entries are still being prepared."))
	if has(s, "You made 1 change today.")() {
		t.Fatalf("partial page must not show final opening count")
	}
	if has(s, "Show 1 change")() {
		t.Fatalf("partial page must not show final match count")
	}
	if has(s, "Changes in the last four weeks")() {
		t.Fatalf("partial page must not show incomplete 28-day strip counts")
	}

	s2 := open(t, answers{page: activity.Page{
		Today: today, CanEdit: true, Partial: true,
		Opening: activity.Opening{Case: activity.Empty},
	}}, "/activity")
	s2.WaitFor("empty partial preparing notice", has(s2, "Older entries are still being prepared."))
	if has(s2, "Nothing has changed yet")() {
		t.Fatalf("partial empty page must not claim nothing has changed yet")
	}
}
