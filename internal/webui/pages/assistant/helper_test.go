// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package assistant_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/assistant"
)

// told is the example with a record of what helpers were allowed and told, in order.
type told struct {
	assistant.API
	stuck error // no helper can be switched

	mu   sync.Mutex
	done []string
}

func (w *told) Allow(ctx context.Context, id string, share assistant.Share) (kernel.Receipt, error) {
	w.note("allow", id, string(share))
	return w.API.Allow(ctx, id, share)
}

func (w *told) SetHelper(ctx context.Context, id string, often assistant.Often) (kernel.Receipt, error) {
	w.note("set", id, string(often))
	if w.stuck != nil {
		return kernel.Receipt{}, w.stuck
	}
	return w.API.SetHelper(ctx, id, often)
}

func (w *told) SwitchOn(ctx context.Context, id string, share assistant.Share, often assistant.Often) (kernel.Receipt, error) {
	w.note("allow and set", id, string(share), string(often))
	if w.stuck != nil {
		return kernel.Receipt{}, w.stuck
	}
	return w.API.SwitchOn(ctx, id, share, often)
}

func (w *told) note(words ...string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.done = append(w.done, strings.Join(words, " "))
}

// was fails the test unless exactly this was allowed and told until now.
func (w *told) was(t *testing.T, want ...string) {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	if !slices.Equal(w.done, want) {
		t.Errorf("did %q, not %q", w.done, want)
	}
}

// Nothing is allowed before the button is pressed. Then the helper may see the data and is switched on,
// in one change with one Undo. Switching it off keeps what it may see.
func TestSwitchingAHelper(t *testing.T) {
	api := &told{API: page.Example()}
	s := open(t, api, "/assistant?view=automations")
	s.Press("switch", "Look back at the week")
	s.Find("button", "Allow and switch on")
	api.was(t)
	s.Press("button", "Allow and switch on")
	s.WaitFor("it to be on", isOn(s, "Look back at the week"))
	s.Press("switch", "Look back at the week")
	s.WaitFor("it to be off", func() bool { return !isOn(s, "Look back at the week")() })
	api.was(t, "allow and set week totals monthly", "set week never")
}

// A helper that belongs to a workflow runs when that does.
func TestHelperOfAWorkflow(t *testing.T) {
	api := &told{API: page.Example()}
	s := open(t, api, "/assistant?view=automations&send=workflow")
	s.Press("button", "Allow and switch on")
	s.WaitFor("it to be on", isOn(s, "Ask what to cook from what is left"))
	api.was(t, "allow and set workflow totals "+string(assistant.WithWorkflow))
}

// When a helper cannot be switched on the choice stays open, and the switch says off.
func TestAHelperThatCannotBeSwitchedOn(t *testing.T) {
	api := &told{API: page.Example(), stuck: errors.New("disk")}
	s := open(t, api, "/assistant?view=automations&send=week")
	s.Press("button", "Allow and switch on")
	s.WaitFor("the attempt to end", func() bool {
		api.mu.Lock()
		defer api.mu.Unlock()
		busy, _ := s.Find("button", "Allow and switch on").Attr("aria-busy")
		return len(api.done) == 1 && busy != "true"
	})
	if isOn(s, "Look back at the week")() {
		t.Error("the switch says that the helper is on")
	}
}

// Changing what a helper may see leaves alone how often it runs.
func TestWhatAHelperMaySee(t *testing.T) {
	api := &told{API: page.Example()}
	s := open(t, api, "/assistant?view=automations&send=month")
	s.Press("radio", "Payments and shops too")
	s.Press("button", "Save changes")
	s.WaitFor("the new choice", has(s, "It may send payments and shops to OpenAI"))
	api.was(t, "allow month detail")
}
