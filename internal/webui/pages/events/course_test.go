// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package events_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestThePictureLeadsToThePayments(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/events")
	s.WaitFor("the picture", has(s, "How the cost of Portugal grew"))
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
