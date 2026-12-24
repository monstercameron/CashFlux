// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package gate_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/gate"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// lock opens with "blue kite" and counts the tries.
type lock struct {
	mu     sync.Mutex
	locked *rx.Signal[bool]
	tried  []string
	wait   bool
}

func (l *lock) Unlock(_ context.Context, passcode string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.tried = append(l.tried, passcode)
	var problems kernel.Problems
	switch {
	case l.wait:
		problems.Add("passcode", settings.ProblemWait, 2)
	case passcode != "blue kite":
		problems.Add("passcode", settings.ProblemPasscode)
	default:
		l.locked.Set(false)
	}
	return problems.Err()
}

func (l *lock) LockNow(context.Context) error { l.locked.Set(true); return nil }

func (l *lock) makeWait(wait bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.wait = wait
}

func open(t *testing.T, locked bool) (*webuitest.Screen, *lock) {
	t.Helper()
	l := &lock{locked: rx.New(locked)}
	frame := gate.Frame(gate.Options{Gate: l, Locked: l.locked.Get}, func(_ context.Context, _ *router.Context, outlet h.Node) h.Node {
		return h.Div(h.P(h.T("Kim's menu")), outlet)
	})
	return webuitest.New(t).Open(t, "/t", "/t", func(ctx context.Context, rc *router.Context) h.Node {
		return frame(ctx, rc, h.P(h.T("Balance 1,234.56")))
	}, gate.Copy), l
}

func says(t *testing.T, s *webuitest.Screen, want string) {
	t.Helper()
	s.WaitFor(want, func() bool { return strings.Contains(s.Text(), want) })
}

func TestNothingOfTheHouseholdIsThereWhileItIsLocked(t *testing.T) {
	s, l := open(t, true)
	says(t, s, "CashFlux is locked")
	if text := s.Text(); strings.Contains(text, "Balance") || strings.Contains(text, "Kim") {
		t.Errorf("it shows %q", text)
	}
	s.Fill("Passcode", "red kite")
	s.Press("button", "Unlock")
	says(t, s, "The passcode is wrong.")
	l.makeWait(true)
	s.Press("button", "Unlock")
	says(t, s, "You can try again in 2 min.")
	s.Press("button", "I have forgotten the passcode")
	says(t, s, "If you have a backup file")
}

func TestThePasscodeOpensThePageThatWasAskedFor(t *testing.T) {
	s, _ := open(t, true)
	s.Fill("Passcode", "blue kite")
	s.Press("button", "Unlock")
	says(t, s, "Balance 1,234.56")
	if strings.Contains(s.Text(), "locked") {
		t.Error("the screen is still there")
	}
}

// The right passcode, given while the person has to wait, opens without being typed again.
func TestTheSamePasscodeAfterTheWait(t *testing.T) {
	s, l := open(t, true)
	l.makeWait(true)
	s.Fill("Passcode", "blue kite")
	s.Press("button", "Unlock")
	says(t, s, "You can try again in 2 min.")
	l.makeWait(false)
	s.Press("button", "Unlock")
	says(t, s, "Balance 1,234.56")
}

func TestItLocksWhileAPageIsOpen(t *testing.T) {
	s, l := open(t, false)
	says(t, s, "Balance 1,234.56")
	if err := l.LockNow(t.Context()); err != nil {
		t.Fatal(err)
	}
	says(t, s, "CashFlux is locked")
	if strings.Contains(s.Text(), "Balance") {
		t.Error("the page is still there")
	}
}

func TestLockedScreenSaysWhenSomethingIsUnsaved(t *testing.T) {
	l := &lock{locked: rx.New(true)}
	unsaved := rx.New(true)
	frame := gate.Frame(gate.Options{Gate: l, Locked: l.locked.Get, Unsaved: unsaved.Get}, func(_ context.Context, _ *router.Context, outlet h.Node) h.Node {
		return h.Div(h.P(h.T("Kim's menu")), outlet)
	})
	s := webuitest.New(t).Open(t, "/t", "/t", func(ctx context.Context, rc *router.Context) h.Node {
		return frame(ctx, rc, h.P(h.T("Balance 1,234.56")))
	}, gate.Copy)
	says(t, s, "CashFlux is locked")
	says(t, s, "Some changes are not saved yet")
	if strings.Contains(s.Text(), "Balance") || strings.Contains(s.Text(), "Kim") {
		t.Errorf("page leaked behind lock: %q", s.Text())
	}
	unsaved.Set(false)
	s.WaitFor("notice clears", func() bool { return !strings.Contains(s.Text(), "Some changes are not saved yet") })
	s.Fill("Passcode", "blue kite")
	s.Press("button", "Unlock")
	says(t, s, "Balance 1,234.56")
}
