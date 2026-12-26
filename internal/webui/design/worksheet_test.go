// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func over(_ context.Context, r record) ([]design.Sentence, error) {
	return []design.Sentence{design.Say("t.over", design.Figure("name", r.Name, design.Plain))}, nil
}

func TestWorksheetFollowsTheFields(t *testing.T) {
	var mu sync.Mutex
	var tried []string
	last := func() string {
		mu.Lock()
		defer mu.Unlock()
		return tried[len(tried)-1]
	}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Worksheet(ctx, design.WorksheetOpts[record]{
			Title: kit.Lit("Try something"), Start: savings(), Fields: recordFields, Result: over,
			Notes: func(_ context.Context, r record) []string { return []string{"In " + r.Currency} },
			Link:  &widgets.Action{ID: "how", Label: kit.Lit("How this is worked out"), Href: "/help"},
			Tried: func(r record) {
				mu.Lock()
				defer mu.Unlock()
				tried = append(tried, r.Name)
			},
		})
	})
	s.WaitFor("the result", func() bool {
		return strings.Contains(s.Text(), "Savings is over.") && strings.Contains(s.Text(), "In USD")
	})
	s.Fill("Name", "Holiday")
	s.WaitFor("the next result", func() bool { return strings.Contains(s.Text(), "Holiday is over.") })
	if got := last(); got != "Holiday" {
		t.Errorf("the page heard of %q", got)
	}
	s.Find("link", "How this is worked out")
	if len(s.QueryAll("form")) != 0 || strings.Contains(s.Text(), "Back to saved") {
		t.Error("it offers to save")
	}
}

func TestWorksheetCanBeKept(t *testing.T) {
	store, now := &saver{}, rx.New(0)
	versions := []record{savings(), {Name: "Holiday", Currency: "USD"}, {Name: "Trip", Currency: "USD"}}
	var app *design.Runtime
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		app = design.Use(ctx)
		return design.Worksheet(ctx, design.WorksheetOpts[record]{
			Fields: recordFields, Result: over, SaveLabel: kit.Lit("Use this"), Done: kit.Lit("Changed"),
			Saved: func(t *rx.Track) record { return versions[now.Get(t)] },
			Save:  func(ctx context.Context, r record) (kernel.Receipt, error) { return store.save(ctx, r) },
		})
	})
	s.WaitFor("what is saved", func() bool { return s.Field("Name").Value() == "Savings" })
	if strings.Contains(s.Text(), "Use this") {
		t.Error("there is nothing to save yet")
	}
	if app.Unsaved() {
		t.Error("an untouched sheet counts as unsaved")
	}
	s.Fill("Name", "Holiday")
	if !app.Unsaved() {
		t.Error("a sheet that could be saved does not count as unsaved")
	}
	s.Press("button", "Back to saved")
	s.WaitFor("what was saved", func() bool { return s.Field("Name").Value() == "Savings" && !strings.Contains(s.Text(), "Use this") })
	if app.Unsaved() {
		t.Error("a sheet that went back to what is saved counts as unsaved")
	}

	s.Fill("Name", "Holiday")
	s.Press("button", "Use this")
	s.WaitFor("saving", func() bool { return store.count() == 1 })
	if got := store.last(t).Name; got != "Holiday" {
		t.Errorf("saved %q", got)
	}
}

// Somebody else changes what is saved: an untouched sheet follows, a draft stays.
func TestWorksheetFollowsWhatIsSaved(t *testing.T) {
	now := rx.New(0)
	versions := []record{{Name: "Savings"}, {Name: "Rainy day"}, {Name: "Trip"}}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Worksheet(ctx, design.WorksheetOpts[record]{
			Fields: recordFields, SaveLabel: kit.Lit("Use this"),
			Saved: func(t *rx.Track) record { return versions[now.Get(t)] },
			Save:  func(context.Context, record) (kernel.Receipt, error) { return kernel.Receipt{}, nil },
		})
	})
	s.WaitFor("what is saved", func() bool { return s.Field("Name").Value() == "Savings" })
	now.Set(1)
	s.WaitFor("what the other person saved", func() bool { return s.Field("Name").Value() == "Rainy day" })
	s.Fill("Name", "Mine")
	now.Set(2)
	s.Flush()
	if got := s.Field("Name").Value(); got != "Mine" {
		t.Errorf("the draft became %q", got)
	}
}

func TestWorksheetShowsAndClearsInvalidErrors(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Worksheet(ctx, design.WorksheetOpts[record]{
			Start: record{Currency: "USD"},
			Fields: func(m *validate.TypedForm[record]) []widgets.FormField[record] {
				return []widgets.FormField[record]{
					design.NumberInput(m, field("days", "Days"), func(r record) *int { return r.Days }, func(r *record, v *int) { r.Days = v }),
				}
			},
			Result: func(_ context.Context, r record) ([]design.Sentence, error) {
				if r.Days != nil && *r.Days <= 0 {
					return nil, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "days", Code: "kernel.notFound"}}}
				}
				return over(context.Background(), r)
			},
		})
	})
	s.Fill("Days", "0")
	s.WaitFor("field marked invalid", func() bool {
		v, _ := s.Field("Days").Attr("aria-invalid")
		return v == "true"
	})
	s.Fill("Days", "12")
	s.WaitFor("field error cleared", func() bool {
		v, _ := s.Field("Days").Attr("aria-invalid")
		return v != "true"
	})
	s.Fill("Days", "abc")
	s.WaitFor("localized unread error", func() bool {
		return strings.Contains(s.Text(), "Type a number")
	})
	if strings.Contains(s.Text(), "the number cannot be read") {
		t.Fatalf("raw errUnread leaked into worksheet: %q", s.Text())
	}
}

func TestWorksheetClearsStaleResultAndDisablesControlsOnUnreadInput(t *testing.T) {
	days := 12
	var unreadCalls atomic.Int32
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.Worksheet(ctx, design.WorksheetOpts[record]{
			Saved:     rx.Const(record{Name: "Savings", Currency: "USD", Days: &days}),
			Save:      func(context.Context, record) (kernel.Receipt, error) { return kernel.Receipt{}, nil },
			SaveLabel: kit.Lit("Save plan"),
			Done:      kit.Lit("Saved"),
			OnUnread:  func() { unreadCalls.Add(1) },
			Link:      &widgets.Action{ID: "share", Label: kit.Lit("Share plan"), Href: "/planning"},
			Fields: func(m *validate.TypedForm[record]) []widgets.FormField[record] {
				return []widgets.FormField[record]{
					design.NumberInput(m, field("days", "Days"), func(r record) *int { return r.Days }, func(r *record, v *int) { r.Days = v }),
				}
			},
			Result: func(_ context.Context, r record) ([]design.Sentence, error) {
				if r.Days == nil {
					return nil, nil
				}
				return []design.Sentence{design.Say("t.over", design.Figure("name", "Plan", design.Plain))}, nil
			},
			Notes: func(_ context.Context, _ record) []string { return []string{"Fresh note"} },
		})
	})
	s.WaitFor("initial result", func() bool {
		return strings.Contains(s.Text(), "Plan is over.") && strings.Contains(s.Text(), "Fresh note")
	})
	for _, bad := range []string{"51,67", "abc"} {
		before := unreadCalls.Load()
		s.Fill("Days", bad)
		s.WaitFor("stale result cleared for "+bad, func() bool {
			return !strings.Contains(s.Text(), "Plan is over.") && !strings.Contains(s.Text(), "Fresh note")
		})
		s.WaitFor("OnUnread called for "+bad, func() bool { return unreadCalls.Load() > before })
		save := s.Find("button", "Save plan")
		if _, ok := save.Attr("disabled"); !ok {
			t.Fatalf("expected Save plan disabled for %q", bad)
		}
		link := s.QueryAll(`a[href="/planning"]`)
		if len(link) != 1 {
			t.Fatalf("expected share link present, got %d", len(link))
		}
		if aria, _ := link[0].Attr("aria-disabled"); aria != "true" {
			t.Fatalf("expected Share plan aria-disabled=true for %q, got %q", bad, aria)
		}
	}
}
