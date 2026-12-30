// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package allocate_test

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/allocate"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// The answer to "1,2" came while the next comma was typed, and the field made "1.20" of it.
func TestAnAnswerLeavesWhatIsBeingTyped(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	asked, answer := make(chan struct{}), make(chan struct{})
	s := open(t, app, api, "/allocate?amount=500.00")
	s.WaitFor("the split", has(s, "of $500."))
	var once sync.Once
	api.mu.Lock()
	api.edit = func(*allocation.Plan) { once.Do(func() { close(asked); <-answer }) }
	api.mu.Unlock()
	s.Field("How much?").Input("1,2")
	s.WaitFor("the question about $1.20", func() bool {
		select {
		case <-asked:
			return true
		default:
			return false
		}
	})
	s.Field("How much?").Input("1,2,")
	close(answer)
	s.WaitFor("the split of $1.20", has(s, "$1.20"))
	if got := s.Field("How much?").Value(); got != "1,2," {
		t.Errorf("what was being typed became %q", got)
	}
}

func TestInvalidAmountDisablesShareOut(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	s := open(t, app, api, "/allocate?amount=500.00")
	s.WaitFor("share button enabled", func() bool {
		btn := s.Find("button", "Share out $500")
		if btn == nil {
			return false
		}
		_, disabled := btn.Attr("disabled")
		return !disabled
	})

	s.Field("How much?").Input("51,6,7")
	s.WaitFor("share button disabled on invalid amount", func() bool {
		btn := s.Find("button", "Share out $500")
		if btn == nil {
			return false
		}
		_, disabled := btn.Attr("disabled")
		return disabled
	})
	invalid, _ := s.Field("How much?").Attr("aria-invalid")
	if invalid != "true" {
		t.Errorf("aria-invalid = %q, want true", invalid)
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if len(api.shares) != 0 {
		t.Errorf("unexpected Share call: %+v", api.shares)
	}
}

func TestSaveOwnMixStaysInDirtyDrawer(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	var rt *design.Runtime
	base := page.Page(api, nil)
	wrapped := func(ctx context.Context, rc *router.Context) h.Node {
		rt = design.Use(ctx)
		return base(ctx, rc)
	}
	s := app.Open(t, "/allocate", "/allocate?open=rules", wrapped, page.Copy)
	s.WaitFor("rules drawer", has(s, "What comes first"))
	s.Field("What comes first").Change("")
	s.WaitFor("weights", has(s, "Clears a debt"))
	s.Press("button", "Save changes")
	s.WaitFor("the message", has(s, "Changes saved"))

	s.Press("button", "Change")
	s.WaitFor("name your mix", has(s, "Name your mix"))
	s.Find("combobox", "Clears a debt").Change("40")
	s.Fill("Name your mix", "Card first")
	if !rt.Unsaved() {
		t.Fatal("expected dirty rules form before Save as my own")
	}

	s.Press("button", "Save as my own")
	s.WaitFor("mix saved message", has(s, "Card first saved"))
	time.Sleep(100 * time.Millisecond)

	if len(s.QueryAll(`[role="dialog"]`)) == 0 {
		t.Error("Save as my own closed the rules drawer")
	}
	if got := s.Field("Name your mix").Value(); got != "" {
		t.Errorf("Name your mix = %q, want cleared after save", got)
	}
	if got := s.Find("combobox", "Clears a debt").Value(); got != "40" {
		t.Errorf("unsaved weight edit lost: got %q, want 40", got)
	}
}

func TestSaveAsMyOwnThenSaveChanges(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	s := open(t, app, api, "/allocate?open=rules")
	s.WaitFor("rules drawer", has(s, "What comes first"))
	s.Field("What comes first").Change("")
	s.WaitFor("weights", has(s, "Clears a debt"))
	s.Press("button", "Save changes")
	s.WaitFor("the message", has(s, "Changes saved"))

	s.Press("button", "Change")
	s.WaitFor("name your mix", has(s, "Name your mix"))
	s.Find("combobox", "Clears a debt").Change("40")
	s.Fill("Name your mix", "Debt focus")
	s.Press("button", "Save as my own")
	s.WaitFor("mix saved", has(s, "Debt focus saved"))
	s.WaitFor("new mix in list", func() bool {
		return strings.Contains(s.Field("What comes first").Text(), "Debt focus")
	})
	s.Press("button", "Save changes")
	s.WaitFor("changes saved without conflict", has(s, "Changes saved"))
}

func TestWaitingAndPlaceMenusHaveDistinctAriaLabels(t *testing.T) {
	app := webuitest.New(t)
	api := newFake(app)
	s := open(t, app, api, "/allocate?amount=1000.00")
	s.WaitFor("waiting", has(s, "Still to transfer"))
	s.WaitFor("places", has(s, "All places in their order"))
	for _, sum := range s.QueryAll("summary") {
		if strings.Contains(sum.Text(), "All places in their order") {
			sum.Click()
			break
		}
	}
	s.WaitFor("place rows", has(s, "Sapphire Card"))

	seen := map[string]int{}
	for _, btn := range s.QueryAll(`button[aria-haspopup="menu"]`) {
		label, _ := btn.Attr("aria-label")
		if label == "" {
			label = strings.TrimSpace(btn.Text())
		}
		seen[label]++
	}
	var dups []string
	for label, count := range seen {
		if count > 1 {
			dups = append(dups, label)
		}
	}
	if len(dups) > 0 {
		t.Errorf("duplicate menu button aria-labels on /allocate: %v", dups)
	}
}
