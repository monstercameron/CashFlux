// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// notebook keeps what was added.
type notebook struct {
	mu       sync.Mutex
	ids      []string
	lines    []string
	detailed string
	fail     error
}

func (n *notebook) add(_ context.Context, id, line string, asTyped bool) (kernel.Receipt, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.ids = append(n.ids, id)
	if n.fail != nil {
		err := n.fail
		n.fail = nil
		return kernel.Receipt{}, err
	}
	if asTyped {
		line = "just " + line
	}
	n.lines = append(n.lines, line)
	return kernel.Receipt{}, nil
}

func (n *notebook) has(lines ...string) func() bool {
	return func() bool {
		n.mu.Lock()
		defer n.mu.Unlock()
		return slices.Equal(n.lines, lines)
	}
}

func quickAdd(t *testing.T, n *notebook) *webuitest.Screen {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		return design.QuickAdd(ctx, design.QuickAddOpts{
			Label: kit.Lit("Add a to-do"), Added: kit.Lit("To-do added"), Add: n.add,
			Reads: func(_ context.Context, line string) (string, error) {
				if words, friday := strings.CutSuffix(line, " Friday"); friday {
					return "Adds “" + words + "”, due Friday.", nil
				}
				return "", nil
			},
			Details: func(line string) {
				n.mu.Lock()
				defer n.mu.Unlock()
				n.detailed = line
			},
		})
	})
	s.Find("button", "Add")
	return s
}

func TestQuickAddTakesOneAfterAnother(t *testing.T) {
	n := &notebook{}
	s := quickAdd(t, n)
	field := s.Find("textbox", "Add a to-do")
	s.User.Type(field, "Pay rent")
	s.Press("button", "Add")
	s.WaitFor("the first", n.has("Pay rent"))
	s.WaitFor("an empty field with the caret", func() bool { return field.Value() == "" && s.FocusedID() != "" })
	s.User.Type(field, "Call the insurer")
	s.Press("button", "Add")
	s.WaitFor("the second", n.has("Pay rent", "Call the insurer"))
	if n.ids[0] == n.ids[1] {
		t.Error("two records have one id")
	}
}

func TestQuickAddSaysWhatItUnderstood(t *testing.T) {
	n := &notebook{}
	s := quickAdd(t, n)
	s.User.Type(s.Find("textbox", "Add a to-do"), "Call the insurer Friday")
	s.WaitFor("the reading", func() bool { return strings.Contains(s.Text(), "Adds “Call the insurer”, due Friday.") })
	s.Press("button", "More details")
	s.Press("button", "Keep my words")
	s.WaitFor("the words", n.has("just Call the insurer Friday"))
	if n.detailed != "Call the insurer Friday" {
		t.Errorf("the form got %q", n.detailed)
	}
}

func TestQuickAddKeepsWhatFailed(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		says string
	}{
		"refused": {refusal("title"), "no longer exists"},
		"broken":  {errors.New("disk"), "nothing was saved"},
	} {
		t.Run(name, func(t *testing.T) {
			n := &notebook{fail: c.err}
			s := quickAdd(t, n)
			field := s.Find("textbox", "Add a to-do")
			s.User.Type(field, "Pay rent")
			s.Press("button", "Add")
			s.WaitFor("the reason", func() bool { return strings.Contains(s.Text(), c.says) })
			if got := field.Value(); got != "Pay rent" {
				t.Errorf("the field says %q", got)
			}
			s.Press("button", "Add")
			s.WaitFor("the second try", n.has("Pay rent"))
			if n.ids[0] != n.ids[1] {
				t.Error("trying again must not add it twice")
			}
		})
	}
}

func TestQueueRunsAllInOrder(t *testing.T) {
	var mu sync.Mutex
	var ran []string
	free := make(chan struct{})
	step := func(command *design.Command, how func(design.RunOpts), name string, err error) {
		how(design.RunOpts{Do: func(context.Context) (kernel.Receipt, error) {
			<-free
			mu.Lock()
			defer mu.Unlock()
			ran = append(ran, name)
			return kernel.Receipt{}, err
		}})
	}
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
		command := design.NewCommand(ctx)
		return kit.Button(ctx, kit.ButtonOpts{Label: kit.Lit("Go"), OnClick: func() {
			step(command, command.Queue, "first", nil)
			step(command, command.Run, "ignored", nil)
			step(command, command.Queue, "second", errors.New("disk"))
			step(command, command.Queue, "third", nil)
			close(free)
		}})
	})
	s.Press("button", "Go")
	s.WaitFor("all of them", func() bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.Equal(ran, []string{"first", "second", "third"})
	})
}

func TestWording(t *testing.T) {
	s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node { return h.P(h.T(design.Wording(ctx, "kernel.notFound"))) })
	s.WaitFor("the wording", func() bool { return strings.Contains(s.Text(), "no longer exists") })
}

// The drawer of a to-do ends in "Mark as done", and "Add" beside the field for a step was as loud.
func TestAFieldInADrawerHasNoMainButton(t *testing.T) {
	looks := map[bool]string{}
	for _, beside := range []bool{false, true} {
		s := draw(t, webuitest.New(t), func(ctx context.Context) h.Node {
			return design.QuickAdd(ctx, design.QuickAddOpts{Label: kit.Lit("Add a step"), Beside: beside})
		})
		looks[beside], _ = s.Find("button", "Add").Attr("class")
	}
	if looks[true] == looks[false] {
		t.Error("the field in a drawer has the look of the main button")
	}
}
