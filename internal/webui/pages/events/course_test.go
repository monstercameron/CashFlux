// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package events_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// plannedTrip has a trip of three days that cost $125.50 today and $40 yesterday, and may cost most.
func plannedTrip(t *testing.T, most int64) (*webuitest.App, events.API) {
	t.Helper()
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "train", AccountID: "card", Date: app.Today().AddDate(0, 0, -1), Amount: money.New(-4000, "USD")})
	if _, err := api.SetTagged(t.Context(), "trip", "train", true); err != nil {
		t.Fatal(err)
	}
	row := first(t, api)
	row.Planned = new(money.New(most, "USD"))
	if _, err := api.Edit(t.Context(), events.Edit{Draft: row.Draft, Stamp: row.Stamp}); err != nil {
		t.Fatal(err)
	}
	return app, api
}

func TestCostAgainstThePlan(t *testing.T) {
	for _, c := range []struct {
		name               string
		planned            int64
		answer, title, row string
	}{
		{"within", 20000, "$34.50 of the $200 planned is left.", "Portugal is $34.50 below its plan", "$34.50 left of $200 planned"},
		{"over", 15000, "That is $15.50 more than the $150 planned.", "Portugal went $15.50 over its plan", "$15.50 over the $150 planned"},
		{"even", 16550, "That is exactly the $165.50 planned.", "Portugal cost exactly what was planned", "$0 left of $165.50 planned"},
	} {
		t.Run(c.name, func(t *testing.T) {
			app, api := plannedTrip(t, c.planned)
			s := open(t, app, api, "/events")
			s.WaitFor("the answer", has(s, "Portugal has cost $165.50 so far."))
			s.WaitFor("the plan in the answer", has(s, c.answer))
			s.WaitFor("the plan in the row", has(s, c.row))
			s.WaitFor("the title of the picture", has(s, c.title))
			if got := len(s.QueryAll(`[role="meter"]`)); got != 1 {
				t.Errorf("%d bars for one plan", got)
			}
		})
	}
}

func TestWithoutAPlanNothingIsSaidAboutOne(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/events")
	s.WaitFor("the picture", has(s, "How the cost of Portugal grew"))
	if strings.Contains(s.Text(), "planned") || len(s.QueryAll(`[role="meter"]`)) > 0 {
		t.Errorf("a plan nobody made: %s", s.Text())
	}
}

func TestThePictureLeadsToThePayments(t *testing.T) {
	app, api := plannedTrip(t, 20000)
	s := open(t, app, api, "/events")
	s.WaitFor("the picture", has(s, "Portugal is $34.50 below its plan"))
	s.Press("button", "Show its payments")
	s.WaitFor("the payments", has(s, "Payments of Portugal"))
}

func TestAnotherEventInThePicture(t *testing.T) {
	app, api := household(t)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "cabin", AccountID: "card", Date: app.Today().AddDate(0, 0, -30), Amount: money.New(-9000, "USD")})
	draft := events.Draft{ID: "hike", Name: "Hiking", FirstDay: app.Today().AddDate(0, 0, -30), LastDay: app.Today().AddDate(0, 0, -29)}
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/events")
	s.WaitFor("the event of the answer", has(s, "How the cost of Portugal grew"))
	s = open(t, app, api, "/events?show=hike")
	s.WaitFor("the other event", has(s, "How the cost of Hiking grew"))
	s = open(t, app, api, "/events?show=nothing")
	s.WaitFor("the event of the answer again", has(s, "How the cost of Portugal grew"))
}

func TestPlanInTheForm(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/events?open=trip")
	s.Fill("Planned cost", "150")
	s.Press("button", "Save changes")
	s.WaitFor("the plan", has(s, "$24.50 of the $150 planned is left."))
	if got := first(t, api).Planned; got == nil || !got.Equal(money.New(15000, "USD")) {
		t.Errorf("planned %v", got)
	}
	s.Press("button", "Edit Portugal")
	s.Fill("Planned cost", "")
	s.Press("button", "Save changes")
	s.WaitFor("the plan to go", func() bool { return !strings.Contains(s.Text(), "$150") })
	if got := first(t, api).Planned; got != nil {
		t.Errorf("still planned: %v", got)
	}
}
