// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package events_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// nursery is an event of many weeks: paint for $80 that has its name, and food and fuel beside it.
func nursery(t *testing.T) (*webuitest.App, events.API) {
	t.Helper()
	app := webuitest.New(t)
	api := events.New(app.Kernel)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "card", Name: "Everyday card", Currency: "USD"})
	paid := func(id, payee, text string, daysAgo int, amount int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "card", Payee: payee, Desc: text, Date: app.Today().AddDate(0, 0, -daysAgo), Amount: money.New(-amount, "USD")}
	}
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		paid("paint", "Hardware store", "Nursery paint", 9, 8000), paid("food", "Greengrocer", "", 5, 4550), paid("fuel", "Gas station", "", 3, 6000))
	if _, err := api.Add(t.Context(), events.Draft{ID: "room", Name: "Nursery", FirstDay: app.Today().AddDate(0, 0, -30)}); err != nil {
		t.Fatal(err)
	}
	return app, api
}

func places(t *testing.T, api events.API) map[string]events.Place {
	t.Helper()
	all, err := api.Choosing(t.Context(), "room")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]events.Place{}
	for _, p := range all.Payments {
		out[p.ID] = p.Place
	}
	return out
}

func stand(t *testing.T, api events.API, paint, food, fuel events.Place) {
	t.Helper()
	now := places(t, api)
	if now["paint"] != paint || now["food"] != food || now["fuel"] != fuel {
		t.Errorf("payments stand as %v", now)
	}
}

func noDrawer(s *webuitest.Screen) func() bool {
	return func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 }
}

func TestChooseWhatBelongs(t *testing.T) {
	app, api := nursery(t)
	s := open(t, app, api, "/events")
	s.Press("button", "Choose payments for Nursery")
	s.WaitFor("the cost as it is", has(s, "Nursery costs $80 with 1 payment."))
	s.WaitFor("why food is offered", has(s, "Paid on one of its days."))
	s.Press("checkbox", "Greengrocer belongs to Nursery")
	s.WaitFor("the cost with the food", has(s, "Nursery costs $125.50 with 2 payments."))
	stand(t, api, events.Taken, events.Proposed, events.Proposed)
	s.Press("button", "Save with 2 payments")
	s.WaitFor("the drawer to close", noDrawer(s))
	s.WaitFor("the new cost", has(s, "Nursery has cost $125.50 so far."))
	stand(t, api, events.Taken, events.Taken, events.Left)
	s.Press("button", "Undo") // takes back all of it
	s.WaitFor("the question to return", has(s, "Choose payments"))
	stand(t, api, events.Taken, events.Proposed, events.Proposed)
}

// What was left out is not asked about again, and can still be found and added.
func TestLeftOutCanBeAdded(t *testing.T) {
	app, api := nursery(t)
	s := open(t, app, api, "/events?choose=room")
	s.Press("button", "Save with 1 payment")
	s.WaitFor("the drawer to close", noDrawer(s))
	s.WaitFor("the end of the question", func() bool { return !strings.Contains(s.Text(), "Choose payments") })
	s.Press("button", "Payments for Nursery")
	s.WaitFor("what was left out", has(s, "Left out before"))
	s.Press("button", "Tick all")
	s.Press("button", "Save with 3 payments")
	s.WaitFor("the new cost", has(s, "Nursery has cost $185.50 so far."))
	stand(t, api, events.Taken, events.Taken, events.Taken)
}

// A new event of many weeks leads to the question.
func TestAddAsksForALongEvent(t *testing.T) {
	app, api := nursery(t)
	s := open(t, app, api, "/events?open=new")
	s.Fill("Name", "New kitchen")
	s.Fill("First day", app.Today().AddDate(0, 0, -20).Format(time.DateOnly))
	s.Press("button", "Save event")
	s.WaitFor("the question", has(s, "No payment belongs to New kitchen yet."))
	s.WaitFor("the message", has(s, "Now choose which payments belong to it."))
}

// A short event has the payments of its days already, and asks nothing.
func TestShortEventTakesItsDays(t *testing.T) {
	app, api := nursery(t)
	s := open(t, app, api, "/events?open=new")
	s.Fill("Name", "Seaside")
	s.Fill("First day", app.Today().AddDate(0, 0, -5).Format(time.DateOnly))
	s.Fill("Last day", app.Today().AddDate(0, 0, -3).Format(time.DateOnly))
	s.Press("button", "Save event")
	s.WaitFor("the message", has(s, "Event added with 2 payments"))
	s.WaitFor("the drawer to close", noDrawer(s))
}

// meddler changes something in the moment before a choice is saved.
type meddler struct {
	events.API
	before func()
}

func (m *meddler) Choose(ctx context.Context, choice events.Choice) (events.Tagged, error) {
	if before := m.before; before != nil {
		m.before = nil
		before()
	}
	return m.API.Choose(ctx, choice)
}

// When somebody changes a payment while a person is choosing, that one is named and stays open, and the
// rest is saved.
func TestSomebodyChangedAPayment(t *testing.T) {
	app, api := nursery(t)
	m := &meddler{API: api, before: func() {
		kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: "food", AccountID: "card", Payee: "Greengrocer", Date: app.Today().AddDate(0, 0, -5), Amount: money.New(-99900, "USD")})
	}}
	s := open(t, app, m, "/events?choose=room")
	s.Press("checkbox", "Greengrocer belongs to Nursery")
	s.Press("checkbox", "Gas Station belongs to Nursery")
	s.Press("button", "Save with 3 payments")
	s.WaitFor("the payment that was not taken", has(s, "Not saved for Greengrocer"))
	stand(t, api, events.Taken, events.Proposed, events.Taken)
	s.WaitFor("what it costs now", has(s, "Nursery costs $1,139 with 3 payments."))
	s.Press("button", "Save with 3 payments")
	s.WaitFor("the drawer to close", noDrawer(s))
	stand(t, api, events.Taken, events.Taken, events.Taken)
}

// Reports and Transactions lead to the event itself.
func TestViewersSeeThePayments(t *testing.T) {
	for _, address := range []string{"/events?choose=room", "/events?open=room"} {
		t.Run(address, func(t *testing.T) { viewersSeeThePayments(t, address) })
	}
}

func viewersSeeThePayments(t *testing.T, address string) {
	app, api := nursery(t)
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, api, address)
	s.WaitFor("the payment", has(s, "Hardware Store"))
	if strings.Contains(s.Text(), "Greengrocer") {
		t.Error("a viewer sees what others could choose")
	}
	if boxes := s.QueryAll(`input[type="checkbox"]`); len(boxes) > 0 {
		t.Errorf("a viewer is offered %d ticks", len(boxes))
	}
	for _, button := range s.QueryAll("button") {
		if strings.HasPrefix(button.Text(), "Save") {
			t.Errorf("a viewer is offered %q", button.Text())
		}
	}
}

func TestChooseForAnEventThatIsGone(t *testing.T) {
	app, api := nursery(t)
	s := open(t, app, api, "/events?choose=nothing")
	s.WaitFor("the explanation", has(s, "This no longer exists"))
}

func TestAlreadyPartOfItAppearsBeforeSuggestions(t *testing.T) {
	app, api := nursery(t)
	s := open(t, app, api, "/events?choose=room")
	s.WaitFor("groups shown", has(s, "Already part of it", "Also paid on its days"))
	text := s.QueryAll(`[role="dialog"]`)[0].Text()
	takenPos := strings.Index(text, "Already part of it")
	daysPos := strings.Index(text, "Also paid on its days")
	if takenPos < 0 || daysPos < 0 || takenPos > daysPos {
		t.Fatalf("Already part of it (pos %d) should appear before On its days suggestions (pos %d)", takenPos, daysPos)
	}
}
