// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package gate_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/gate"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

const soon = "CashFlux is about to lock"

// typing opens a page on which typed says whether something is typed that is not saved.
func typing(t *testing.T, typed bool, minutes time.Duration) (s *webuitest.Screen, l *lock, draft *rx.Signal[bool], left *atomic.Int64) {
	t.Helper()
	l, draft, left = &lock{locked: rx.New(false)}, rx.New(typed), &atomic.Int64{}
	left.Store(int64(minutes))
	frame := gate.Frame(gate.Options{
		Gate: l, Locked: l.locked.Get,
		Left: func() (time.Duration, bool) { d := left.Load(); return time.Duration(d), d >= 0 },
		Stay: func(context.Context) error { left.Store(int64(5 * time.Minute)); return nil },
	}, func(_ context.Context, _ *router.Context, outlet h.Node) h.Node { return outlet })
	s = webuitest.New(t).Open(t, "/t", "/t", func(ctx context.Context, rc *router.Context) h.Node {
		return frame(ctx, rc, h.If(func(*rx.Track) bool { return true }, func(ctx context.Context) h.Node {
			design.GuardDirty(ctx, draft.Get)
			return h.P(h.T("Balance 1,234.56"))
		}))
	}, gate.Copy)
	says(t, s, "Balance 1,234.56")
	return s, l, draft, left
}

func gone(t *testing.T, s *webuitest.Screen) {
	t.Helper()
	s.WaitFor("no message", func() bool { return !strings.Contains(s.Text(), soon) })
}

func TestItSaysBeforeWhatTheLockTakes(t *testing.T) {
	s, _, _, left := typing(t, true, 20*time.Second)
	says(t, s, soon)
	s.Press("button", "Stay open")
	gone(t, s)
	s.WaitFor("it stays open", func() bool { return time.Duration(left.Load()) == 5*time.Minute })
	left.Store(int64(10 * time.Second))
	says(t, s, soon)
	left.Store(int64(5 * time.Minute)) // somebody has moved the pointer
	gone(t, s)
}

func TestTheMessageGoesWithTheLock(t *testing.T) {
	s, l, _, left := typing(t, true, 20*time.Second)
	says(t, s, soon)
	if err := l.LockNow(t.Context()); err != nil {
		t.Fatal(err)
	}
	says(t, s, "CashFlux is locked")
	gone(t, s)
	left.Store(int64(5 * time.Minute))
	s.Fill("Passcode", "blue kite")
	s.Press("button", "Unlock")
	says(t, s, "Balance 1,234.56")
	gone(t, s)
}

// With nothing typed, with more time left, or without a lock that comes by itself nobody is told.
func TestItSaysNothingWithoutNeed(t *testing.T) {
	for name, c := range map[string]struct {
		typed bool
		left  time.Duration
	}{"nothing typed": {false, time.Second}, "time left": {true, time.Minute}, "no lock by itself": {true, -1}} {
		t.Run(name, func(t *testing.T) {
			s, _, _, _ := typing(t, c.typed, c.left)
			for range 10 {
				time.Sleep(5 * time.Millisecond)
				s.Flush()
			}
			if strings.Contains(s.Text(), soon) {
				t.Error("it says that it is about to lock")
			}
		})
	}
}
