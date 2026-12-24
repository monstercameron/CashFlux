// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package gate_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/gate"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func openWithDevice(t *testing.T, can bool, fail bool) (*webuitest.Screen, *lock) {
	t.Helper()
	l := &lock{locked: rx.New(true)}
	opts := gate.Options{
		Gate:            l,
		Locked:          l.locked.Get,
		CanDeviceUnlock: func(context.Context) bool { return can },
		DeviceUnlock: func(context.Context) error {
			if fail {
				var p kernel.Problems
				p.Add("", settings.ProblemDeviceUnlock)
				return p.Err()
			}
			l.locked.Set(false)
			return nil
		},
	}
	frame := gate.Frame(opts, func(_ context.Context, _ *router.Context, outlet h.Node) h.Node {
		return h.Div(h.P(h.T("Kim's menu")), outlet)
	})
	return webuitest.New(t).Open(t, "/t", "/t", func(ctx context.Context, rc *router.Context) h.Node {
		return frame(ctx, rc, h.P(h.T("Balance 1,234.56")))
	}, gate.Copy), l
}

func TestDeviceUnlockButtonHiddenWhenUnavailable(t *testing.T) {
	s, _ := openWithDevice(t, false, false)
	says(t, s, "CashFlux is locked")
	if strings.Contains(s.Text(), "Unlock with this device") {
		t.Errorf("device unlock button shown when unavailable: %q", s.Text())
	}
}

func TestDeviceUnlockOpensThePage(t *testing.T) {
	s, _ := openWithDevice(t, true, false)
	says(t, s, "Unlock with this device")
	s.Press("button", "Unlock with this device")
	says(t, s, "Balance 1,234.56")
	if strings.Contains(s.Text(), "locked") {
		t.Error("lock screen still visible after device unlock")
	}
}

func TestDeviceUnlockFailureKeepsPasscodeFallback(t *testing.T) {
	s, _ := openWithDevice(t, true, true)
	says(t, s, "Unlock with this device")
	s.Press("button", "Unlock with this device")
	says(t, s, "This device could not be used to unlock CashFlux.")
	// Passcode still unlocks cleanly.
	s.Fill("Passcode", "blue kite")
	s.Press("button", "Unlock")
	says(t, s, "Balance 1,234.56")
}
