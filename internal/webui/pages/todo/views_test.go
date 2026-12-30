// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package todo_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/todo"
)

func TestBoard(t *testing.T) {
	app, api := household(t, task("Pay the bill", due(0)), task("Buy filters"), task("Sort receipts", done))
	s := open(t, app, api, "/todo")
	s.Press("button", "Board")
	s.WaitFor("the lanes", has(s, "Important 0Normal 2Low 0"))
	// It starts with the first priority that has something in it.
	s.WaitFor("the to-dos", has(s, "Due today"))
	s.Press("button", "More for Buy filters")
	s.Press("menuitemradio", "Important")
	s.WaitFor("the new counts", has(s, "Important 1Normal 1Low 0"))
	s.Press("button", "Important 1")
	s.WaitFor("the other lane", has(s, "Buy filters"))
	s.Press("button", "Low 0")
	s.WaitFor("the empty lane", has(s, "Nothing here"))
}

func TestCalendar(t *testing.T) {
	app, api := household(t, task("Pay the bill", due(0)), task("Call the bank", due(0)), task("Sort receipts", due(-2)), task("Renew the pass", due(9)), task("Book the dentist", due(20)))
	s := open(t, app, api, "/todo?view=calendar")
	s.WaitFor("the whole month", has(s, "Due Mar 27 1Renew the pass"))
	s.WaitFor("today", has(s, "Due today 2"))
	s.WaitFor("a late one, whose heading has said the day", has(s, "Was due Mar 16 1Sort receiptsLate"))
	s = open(t, app, api, "/todo?view=calendar&day=2026-03-27")
	s.WaitFor("the chosen day", has(s, "Due Mar 27 1"))
	if strings.Contains(s.Text(), "Call the bank") {
		t.Error("another day is on the list")
	}
	s.Press("button", "Show the whole month")
	s.WaitFor("the other days", has(s, "Call the bank"))
	s = open(t, app, api, "/todo?view=calendar&day=2026-03-28")
	s.WaitFor("a free day", has(s, "Nothing is due on this day"))
	s.Press("button", "Next month")
	s.WaitFor("everything in that month", has(s, "Due Apr 7 1Book the dentist"))
	s.Press("button", "Next month")
	s.WaitFor("a free month", has(s, "Nothing is due in this month"))
}

func TestSavedViews(t *testing.T) {
	app, api := household(t, task("Pay the bill", important), task("Buy filters"))
	s := open(t, app, api, "/todo?priority=high")
	s.WaitFor("the filter to be named", has(s, "Priority: Important"))
	s.WaitFor("the other one to go", lacks(s, "Buy filters"))
	s.Press("button", "Filters, 1 filter on")
	s.WaitFor("the number", has(s, "Show 1 to-do"))
	s.Press("button", "Save this view")
	s.Fill("Name", "What matters")
	s.Press("button", "Save")
	s.WaitFor("the message", has(s, "View saved"))
	s.WaitFor("the view to be the active one", has(s, "Forget this view"))

	s = open(t, app, api, "/todo?open=filters")
	s.Field("Saved views").Change("What matters")
	s.WaitFor("its filter", has(s, "Priority: Important"))
	s.WaitFor("the drawer to stay", has(s, "Show 1 to-do"))
	s.Press("button", "Forget this view")
	s.WaitFor("the message", has(s, "View forgotten"))
	s.Press("button", "Undo")
	s.WaitFor("the view to return", has(s, "Forget this view"))

	s.Field("Priority").Change("low")
	s.WaitFor("save button returns", has(s, "Save this view"))
	s.Press("button", "Save this view")
	s.Fill("Name", "what matters")
	s.Press("button", "Save")
	s.WaitFor("the replaced message", has(s, "View what matters replaced"))
}

func TestAddWhatWasSearched(t *testing.T) {
	app, api := household(t, task("Buy filters"))
	s := open(t, app, api, "/todo?q=Renew+the+pass")
	s.Press("button", "Add “Renew the pass” as a to-do")
	s.WaitFor("the message", has(s, "To-do added"))
	s.WaitFor("the to-do", has(s, "No day 1Renew the pass"))
}

func TestOneRecord(t *testing.T) {
	app, api := household(t, task("Update the balance", func(t *domain.Task) { t.RelatedType, t.RelatedID = tasks.ToAccount, "checking" }), task("Buy filters"))
	s := open(t, app, api, "/todo?account=checking")
	s.WaitFor("its to-do", has(s, "Update the balance"))
	s.Press("button", "Remove About Everyday checking")
	s.WaitFor("all to-dos", has(s, "Buy filters"))
}

func TestSuggestions(t *testing.T) {
	app, api := household(t, task("Buy filters"))
	old := today.AddDate(0, -6, 0)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "loan", Name: "Car loan", Currency: "USD", BalanceAsOf: old, Class: domain.ClassLiability, Type: domain.TypeLoan},
		domain.Account{ID: "savings", Name: "Rainy day", Currency: "USD", BalanceAsOf: old, Class: domain.ClassAsset, Type: domain.TypeSavings})
	s := app.Open(t, "/todo", "/todo", page.Page(api), page.Copy)
	s.Press("button", "Suggested for you 2")
	s.WaitFor("both", has(s, "Update the balance of Car loan"))
	add := s.QueryAll(`[data-group="suggested"] [role="group"] button`)
	s.User.Click(add[0])
	s.WaitFor("the message", has(s, "To-do added"))
	s.WaitFor("the rest", has(s, "Suggested for you 1"))
	s.WaitFor("the added one to go", func() bool { return len(s.QueryAll(`[data-group="suggested"] [role="group"] button`)) == 2 })
	s.Press("button", "Not now: Update the balance of Rainy day")
	s.WaitFor("the message", has(s, "Hidden for 30 days"))
	s.WaitFor("the list to stand alone", lacks(s, "Suggested for you"))
}

func TestViewersGetNoSuggestions(t *testing.T) {
	app, api := household(t, task("Buy filters"))
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "loan", Name: "Car loan", Currency: "USD", BalanceAsOf: today.AddDate(-1, 0, 0), Class: domain.ClassLiability, Type: domain.TypeLoan})
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, api, "/todo")
	s.WaitFor("the list", has(s, "Buy filters"))
	if strings.Contains(s.Text(), "Suggested") {
		t.Error("a viewer is offered to-dos to add")
	}
}

type gatedSuggestions struct {
	tasks.API
	once     sync.Once
	called   chan struct{}
	gate     chan struct{}
	mu       sync.Mutex
	failOnce error
	canceled chan struct{}
}

func (g *gatedSuggestions) Suggestions(ctx context.Context) ([]tasks.Suggestion, error) {
	g.once.Do(func() { close(g.called) })
	g.mu.Lock()
	fail := g.failOnce
	g.failOnce = nil
	g.mu.Unlock()
	if g.gate != nil {
		select {
		case <-g.gate:
		case <-ctx.Done():
			if g.canceled != nil {
				close(g.canceled)
			}
			return nil, ctx.Err()
		}
	}
	if fail != nil {
		return nil, fail
	}
	return g.API.Suggestions(ctx)
}

func TestSuggestionsKeepListElementsFocusAndTypedText(t *testing.T) {
	app, base := household(t, task("Buy filters"))
	old := today.AddDate(0, -6, 0)
	kerneltest.Seed(t, app.Fixture, kernel.Accounts,
		domain.Account{ID: "loan", Name: "Car loan", Currency: "USD", BalanceAsOf: old, Class: domain.ClassLiability, Type: domain.TypeLoan},
		domain.Account{ID: "savings", Name: "Rainy day", Currency: "USD", BalanceAsOf: old, Class: domain.ClassAsset, Type: domain.TypeSavings})
	api := &gatedSuggestions{API: base, called: make(chan struct{}), gate: make(chan struct{})}
	s := open(t, app, api, "/todo")
	defer func() {
		select {
		case <-api.gate:
		default:
			close(api.gate)
		}
	}()
	s.WaitFor("the task list", has(s, "Buy filters"))
	<-api.called
	if strings.Contains(s.Text(), "Suggested for you") {
		t.Fatal("suggestions appeared before gate opened")
	}

	// Capture DOM handles inside BesideWhen's main column (the task link & checkbox) and the quick-add input.
	linksBefore := s.QueryAllHandles("a")
	if len(linksBefore) == 0 {
		t.Fatal("no task link DOM handles found before suggestions arrived")
	}
	inputsBefore := s.QueryAllHandles("input")
	if len(inputsBefore) == 0 {
		t.Fatal("no input DOM handles found before suggestions arrived")
	}
	addField := s.Find("textbox", "Add a to-do")
	s.User.Type(addField, "Call the bank")
	focusBefore := s.FocusedID()
	if focusBefore == "" {
		t.Fatal("expected quick-add input to hold focus")
	}

	close(api.gate)
	s.WaitFor("suggestions beside the list", has(s, "Suggested for you 2"))

	linksAfter := s.QueryAllHandles("a")
	if len(linksAfter) < len(linksBefore) || !slices.Equal(linksAfter[:len(linksBefore)], linksBefore) {
		t.Fatalf("task link DOM handles changed when suggestions arrived: before=%v after=%v", linksBefore, linksAfter)
	}
	inputsAfter := s.QueryAllHandles("input")
	if len(inputsAfter) < len(inputsBefore) || !slices.Equal(inputsAfter[:len(inputsBefore)], inputsBefore) {
		t.Fatalf("input DOM handles changed when suggestions arrived: before=%v after=%v", inputsBefore, inputsAfter)
	}
	if got := s.FocusedID(); got != focusBefore {
		t.Fatalf("focus moved when suggestions arrived: got %q, want %q", got, focusBefore)
	}
	if got := addField.Value(); got != "Call the bank" {
		t.Fatalf("typed text lost when suggestions arrived: got %q, want %q", got, "Call the bank")
	}
}

func TestSuggestionsFailureRetryAndUnmount(t *testing.T) {
	t.Run("failure shows error, keeps list working, and retries", func(t *testing.T) {
		app, base := household(t, task("Buy filters"))
		old := today.AddDate(0, -6, 0)
		kerneltest.Seed(t, app.Fixture, kernel.Accounts,
			domain.Account{ID: "loan", Name: "Car loan", Currency: "USD", BalanceAsOf: old, Class: domain.ClassLiability, Type: domain.TypeLoan},
			domain.Account{ID: "savings", Name: "Rainy day", Currency: "USD", BalanceAsOf: old, Class: domain.ClassAsset, Type: domain.TypeSavings})
		api := &gatedSuggestions{API: base, called: make(chan struct{}), failOnce: errors.New("disk offline")}
		s := open(t, app, api, "/todo")
		s.WaitFor("error notice", has(s, "This could not be loaded"))
		s.WaitFor("task list stays visible", has(s, "Buy filters"))
		addField := s.Find("textbox", "Add a to-do")
		s.User.Type(addField, "Still works")
		if got := addField.Value(); got != "Still works" {
			t.Fatalf("quick-add value %q, want %q", got, "Still works")
		}
		s.Press("button", "Try again")
		s.WaitFor("suggestions after retry", has(s, "Suggested for you 2"))
		if strings.Contains(s.Text(), "This could not be loaded") {
			t.Fatal("error notice stayed after successful retry")
		}
	})

	t.Run("leaving page while suggestions are pending cancels without updating", func(t *testing.T) {
		app, base := household(t, task("Buy filters"))
		api := &gatedSuggestions{API: base, called: make(chan struct{}), gate: make(chan struct{}), canceled: make(chan struct{})}
		shown := rx.New(true)
		p := page.Page(api)
		s := app.Open(t, "/todo", "/todo", func(ctx context.Context, rc *router.Context) h.Node {
			return h.If(shown.Get, func(ctx context.Context) h.Node { return p(ctx, rc) })
		}, page.Copy)
		s.WaitFor("task list", has(s, "Buy filters"))
		<-api.called
		shown.Set(false)
		s.Flush()
		select {
		case <-api.canceled:
		case <-time.After(3 * time.Second):
			t.Fatal("expected Suggestions context to be canceled on unmount")
		}
		close(api.gate)
		s.Flush()
	})
}

func TestCalendarHasNoDuplicateMonthID(t *testing.T) {
	app, api := household(t, task("Renew the pass", due(9)))
	s := open(t, app, api, "/todo?view=calendar&day=2026-03-27")
	s.WaitFor("back to month button", has(s, "Show the whole month"))
	if n := len(s.QueryAll(`#month`)); n > 1 {
		t.Fatalf("found %d elements with id=\"month\", want at most 1", n)
	}
}

func TestCalendarOutOfMonthClickAndTodayLabel(t *testing.T) {
	app, api := household(t, task("Book the dentist", due(14)))
	s := open(t, app, api, "/todo?view=calendar")
	s.WaitFor("today cell", func() bool { return len(s.QueryAll(`td[data-date="2026-03-18"]`)) == 1 })
	todayLabel, _ := s.QueryAll(`td[data-date="2026-03-18"]`)[0].Attr("aria-label")
	if strings.Contains(strings.ToLower(todayLabel), "today, today") {
		t.Errorf("today aria-label duplicated 'today': %q", todayLabel)
	}
	if !strings.Contains(todayLabel, "Mar 18, 2026") {
		t.Errorf("today aria-label = %q, want full date", todayLabel)
	}
	s.WaitFor("april 1 cell", func() bool { return len(s.QueryAll(`td[data-date="2026-04-01"]`)) == 1 })
	s.QueryAll(`td[data-date="2026-04-01"]`)[0].Click()
	s.Flush()
	s.WaitFor("switches to april with Apr 1 selected", has(s, "Book the dentist"))
	if month, day := s.Router().PeekQuery("month"), s.Router().PeekQuery("day"); month != "2026-04" || day != "2026-04-01" {
		t.Errorf("query = month=%q day=%q, want month=2026-04 and day=2026-04-01", month, day)
	}
}

func TestViewerCannotOpenFormDrawers(t *testing.T) {
	app, api := household(t, task("Pay the bill", due(0)))
	app.Identity.Become(domain.RoleViewer)
	for _, addr := range []string{"/todo?open=new", "/todo?edit=pay", "/todo?open=checklist"} {
		s := open(t, app, api, addr)
		s.WaitFor("viewer notice", has(s, "You can look at to-dos here, but not change them."))
		if len(s.QueryAll(`[role="dialog"] button[type="submit"]`)) > 0 {
			t.Errorf("%s: viewer saw a submit button", addr)
		}
	}
}
