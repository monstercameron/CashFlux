// SPDX-License-Identifier: MIT

package connection

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func withGoogle(t *testing.T) (*world, Tab) {
	w := newWorld(t, 1)
	w.servers["https://one.example"].ways = []WayKind{WithGoogle}
	return w, w.tabs[0]
}

// A browser lets a window open only at once after the press of a button, so it opens before anything
// that can take time.
func TestTheWindowOpensFirst(t *testing.T) {
	w, s := withGoogle(t)
	found, err := s.Find(t.Context(), "one.example", false)
	if err != nil {
		t.Fatal(err)
	}
	w.between = func(what string) error {
		if len(w.windows) != 1 {
			t.Errorf("%s comes before the window", what)
		}
		return nil
	}
	entry, err := s.SignIn(t.Context(), found, Way{Kind: WithGoogle})
	if err != nil || entry.State.Account.ID != "somebody" || !w.windows[0].closed {
		t.Fatalf("%+v, %v", entry, err)
	}
	w.kinds(SignedIn)
}

func TestTheWindowThatComesToNothing(t *testing.T) {
	for _, c := range []struct {
		name string
		err  error
		is   func(error) bool
	}{
		{"nobody finished", ErrLate, func(err error) bool { return problem(err, "", ProblemLate) }},
		{"something else", errLost, func(err error) bool { return problem(err, "address", ProblemUnreachable) }},
	} {
		w, s := withGoogle(t)
		w.between = func(what string) error {
			if what == "the window" {
				return c.err
			}
			return nil
		}
		if err := w.signIn(s, "one.example", Way{Kind: WithGoogle}); !c.is(err) {
			t.Errorf("%s: %v", c.name, err)
		}
		if !w.windows[0].closed || w.held {
			t.Errorf("%s: the window is open or the turn goes on", c.name)
		}
		w.kinds(NoServer)
	}

	w, s := withGoogle(t)
	ctx, cancel := context.WithCancel(t.Context())
	w.between = func(what string) error {
		if what == "the window" {
			cancel()
		}
		return nil
	}
	found, err := s.Find(t.Context(), "one.example", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.SignIn(ctx, found, Way{Kind: WithGoogle}); !errors.Is(err, context.Canceled) || !w.windows[0].closed {
		t.Errorf("the person gave up: %v", err)
	}
}

func TestNoWindow(t *testing.T) {
	w, s := withGoogle(t)
	w.blocked = true
	if err := w.signIn(s, "one.example", Way{Kind: WithGoogle}); !problem(err, "", ProblemWindow) {
		t.Errorf("a blocked window: %v", err)
	}
	if open := (&service{}).open(); open != nil {
		t.Errorf("without the port: %v", open)
	}
	w.blocked = false
	w.servers["https://one.example"].ways = []WayKind{WithPassword}
	if err := w.signIn(s, "one.example", Way{Kind: WithGitHub}); !problem(err, "", ProblemWay) || !w.windows[0].closed {
		t.Errorf("a way that the server does not have: %v", err)
	}
	if err := w.signIn(s, "one.example", ana); err != nil || len(w.windows) != 1 {
		t.Errorf("a password opens %d windows, %v", len(w.windows), err)
	}
	if !slices.Contains(w.trace, "a window opens") {
		t.Error("no window at all")
	}
}
