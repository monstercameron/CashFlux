// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package events_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/events"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// household has a trip around today that cost $125.50.
func household(t *testing.T) (*webuitest.App, events.API) {
	t.Helper()
	app := webuitest.New(t)
	api := events.New(app.Kernel)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "card", Name: "Card", Currency: "USD"})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "hotel", AccountID: "card", Date: app.Today(), Amount: money.New(-12550, "USD")})
	draft := events.Draft{ID: "trip", Name: "Portugal", FirstDay: app.Today().AddDate(0, 0, -1), LastDay: app.Today().AddDate(0, 0, 1)}
	if _, err := api.Add(t.Context(), draft); err != nil {
		t.Fatal(err)
	}
	return app, api
}

func open(t *testing.T, app *webuitest.App, api events.API, address string) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/events", address, page.Page(api), page.Copy)
}

// has reports whether the page shows all of these texts.
func has(s *webuitest.Screen, texts ...string) func() bool {
	return func() bool {
		shown := s.Text()
		return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(shown, text) })
	}
}

func TestAnswerAndRows(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/events")
	s.WaitFor("the answer", has(s, "Portugal has cost $125.50 so far."))
	s.WaitFor("the row", has(s, "1 payment"))
	if s.Title() != "Events" {
		t.Errorf("title %q", s.Title())
	}
	s.Press("button", "Payments for Portugal")
	if link := s.Find("link", "Show in Transactions"); link == nil {
		t.Error("no way to the transactions")
	} else if href, _ := link.Attr("href"); href != "/transactions?event=trip" {
		t.Errorf("transactions link goes to %q", href)
	}
}

func TestEmptyThenAdd(t *testing.T) {
	app := webuitest.New(t)
	api := events.New(app.Kernel)
	s := open(t, app, api, "/events")
	s.WaitFor("the empty page", has(s, "Find out what a trip or a project costs"))
	s.Press("button", "Add event")
	s.Press("button", "Save event")
	s.WaitFor("the missing name", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	s.Fill("Name", "Wedding")
	s.Press("button", "Save event")
	s.WaitFor("the new event", has(s, "Wedding has cost $0 so far."))
	s.WaitFor("the message", has(s, "Event added"))
	s.Press("button", "Undo")
	s.WaitFor("the event to go", has(s, "Find out what a trip or a project costs"))
}

func TestEditAndRemove(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/events?open=trip")
	s.Fill("Last day", app.Today().AddDate(0, 0, -5).Format(time.DateOnly))
	s.Press("button", "Save event")
	s.WaitFor("the refused day", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	s.Fill("Last day", app.Today().Format(time.DateOnly))
	s.Fill("Name", "Lisbon")
	s.Press("button", "Save event")
	s.WaitFor("the new name", has(s, "Lisbon has cost $125.50 so far."))
	s.WaitFor("the form to close", func() bool { return !strings.Contains(s.Text(), "Remove event") })
	s.Press("button", "Edit Lisbon")
	s.Press("button", "Remove event")
	s.WaitFor("the event to go", has(s, "Find out what a trip or a project costs"))
	s.WaitFor("the message", has(s, "Event removed")) // the one before it offers Undo as well
	s.Press("button", "Undo")
	s.WaitFor("the event to return", has(s, "Lisbon has cost $125.50 so far."))
}

func TestSomebodyElseChangedIt(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/events?open=trip")
	s.Fill("Name", "Lisbon")
	row := first(t, api)
	row.Name = "Porto"
	if _, err := api.Edit(t.Context(), events.Edit{Draft: row.Draft, Stamp: row.Stamp}); err != nil {
		t.Fatal(err)
	}
	s.Press("button", "Save event")
	s.WaitFor("the question", has(s, "Someone changed this while you were editing", "Use mine", "Use theirs"))
	if got := s.Field("Name").Value(); got != "Lisbon" {
		t.Errorf("the form lost what was typed: %q", got)
	}
	if got := first(t, api).Name; got != "Porto" {
		t.Errorf("the other change was overwritten: %q", got)
	}
	s.Press("button", "Use mine")
	s.WaitFor("my name", func() bool { return first(t, api).Name == "Lisbon" })
}

func first(t *testing.T, api events.API) events.Row {
	t.Helper()
	p, err := api.Page(t.Context())
	if err != nil || len(p.Events) == 0 {
		t.Fatalf("%v, %d events", err, len(p.Events))
	}
	return p.Events[0]
}

func TestViewersOnlyLook(t *testing.T) {
	app, api := household(t)
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, api, "/events")
	s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
	for _, button := range s.QueryAll("button") {
		// Both open the payments, which a viewer sees without ticks.
		if text := button.Text(); text != "Payments" && text != "Show its payments" {
			t.Errorf("a viewer is offered %q", text)
		}
	}
}

func TestGoneEvent(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/events?open=nothing")
	s.WaitFor("the explanation", has(s, "This no longer exists"))
	s.Press("button", "Close")
	s.WaitFor("the drawer to close", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
}

func TestViewerBlockedOnDirectFormAndEmptyState(t *testing.T) {
	app, api := household(t)
	app.Identity.Become(domain.RoleViewer)
	for _, addr := range []string{"/events?open=new", "/events?open=trip"} {
		s := open(t, app, api, addr)
		s.WaitFor("the viewer block", has(s, "You can look at this page, but not change it."))
		if len(s.QueryAll(`[role="dialog"] form`)) > 0 {
			t.Errorf("%s shows an editable form to a viewer", addr)
		}
	}
	emptyApp := webuitest.New(t)
	emptyApp.Identity.Become(domain.RoleViewer)
	emptyAPI := events.New(emptyApp.Kernel)
	s := open(t, emptyApp, emptyAPI, "/events")
	s.WaitFor("the empty page", has(s, "Find out what a trip or a project costs"))
	for _, b := range s.QueryAll("button") {
		if strings.TrimSpace(b.Text()) == "Add event" {
			t.Error("empty state offers Add event to a viewer")
		}
	}
}

func TestRowActionLabelsIncludeEventName(t *testing.T) {
	app, api := household(t)
	s := open(t, app, api, "/events")
	s.WaitFor("the row", has(s, "1 payment"))
	if s.Find("button", "Payments for Portugal") == nil {
		t.Error("Payments button missing record-specific aria-label")
	}
	if s.Find("button", "Edit Portugal") == nil {
		t.Error("Edit button missing record-specific aria-label")
	}
}

type slowCourseAPI struct {
	events.API
	gate chan struct{}
}

func (s slowCourseAPI) Course(ctx context.Context, id string) (events.Course, error) {
	select {
	case <-s.gate:
	case <-ctx.Done():
		return events.Course{}, ctx.Err()
	}
	return s.API.Course(ctx, id)
}

// TestCourseShowpieceKeepsRoomWhileLoading pins R7-13-2: the Events course picture mounts as soon
// as an event with payments is known so row controls below it do not jump down when Course finishes.
func TestCourseShowpieceKeepsRoomWhileLoading(t *testing.T) {
	app, api := household(t)
	slow := slowCourseAPI{API: api, gate: make(chan struct{})}
	s := open(t, app, slow, "/events")
	s.WaitFor("the row", has(s, "1 payment"))
	if len(s.QueryAll(`[data-showpiece="course"]`)) != 1 {
		close(slow.gate)
		t.Fatalf("course showpiece not mounted while Course is loading")
	}
	if len(s.QueryAll(`[data-showpiece="course"] [aria-busy="true"]`)) != 1 {
		close(slow.gate)
		t.Fatalf("course showpiece missing aria-busy while Course is loading")
	}
	close(slow.gate)
	s.WaitFor("course settled", func() bool {
		return len(s.QueryAll(`[data-showpiece="course"] [aria-busy="true"]`)) == 0
	})
}
