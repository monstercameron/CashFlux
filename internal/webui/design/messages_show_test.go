// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// Concurrent Show calls (such as a finishing command racing with Undo) must not race or lose the
// latest message or its Undo action.
func TestConcurrentShowKeepsMessagesAndUndo(t *testing.T) {
	var says *design.Toaster
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		says = design.Use(ctx).Toasts
		return h.Fragment()
	})
	var undone atomic.Int32
	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range 25 {
				n := worker*100 + i
				says.Show(widgets.Toast{
					ID:          "outcome",
					Text:        kit.Lit(fmt.Sprintf("Saved %d", n)),
					Duration:    -1,
					ActionLabel: kit.Lit("Undo"),
					OnAction:    func() { undone.Add(1) },
				})
			}
		}(g)
	}
	wg.Wait()
	s.Flush()
	if !strings.Contains(s.Text(), "Saved ") {
		t.Fatalf("latest message missing after concurrent Show calls: %q", s.Text())
	}
	s.Press("button", "Undo")
	s.Flush()
	if got := undone.Load(); got != 1 {
		t.Fatalf("Undo ran %d times, want 1", got)
	}
}

// A message takes the place of one with its name that is up. One that is leaving still has its id in the
// document, so the next one gets another.
func TestAMessageThatLeavesKeepsItsID(t *testing.T) {
	var says *design.Toaster
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		says = design.Use(ctx).Toasts
		return h.Fragment()
	})
	show := func(text string) string {
		id := says.Show(widgets.Toast{ID: "outcome", Text: kit.Lit(text), Duration: -1, ActionLabel: kit.Lit("Undo"), OnAction: func() {}})
		s.Flush()
		return id
	}
	first := show("To-do done")
	if again := show("Another one done"); again != first {
		t.Errorf("a message that is up is not replaced: %s and %s", first, again)
	}
	s.Press("button", "Undo")
	second := show("Undone")
	if second == first {
		t.Error("after its button a message comes back under the id of the one that leaves")
	}
	says.Dismiss(second)
	if third := show("Saved"); third == second || third == first {
		t.Errorf("after Dismiss a message comes back as %s", third)
	}
	says.Dismiss("outcome")
	s.Flush()
	s.WaitFor("the message to go by its name", func() bool { return !strings.Contains(s.Text(), "Saved") })
}
