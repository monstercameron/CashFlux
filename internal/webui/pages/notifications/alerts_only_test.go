// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package notifications_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/notifications"
)

// TestAlertsLoadNoOtherPageAgain runs every command that changes only alerts while a page is open that
// shows none. The app looks for alerts a moment after each save, and the page used to work everything out a
// second time whenever the text of an alert had changed.
func TestAlertsLoadNoOtherPageAgain(t *testing.T) {
	app, api := household(t)
	var others, alerts atomic.Int64
	s := app.Open(t, "/other", "/other", func(ctx context.Context, _ *router.Context) h.Node {
		other := design.Read(ctx, func(context.Context) (int64, error) { return others.Add(1), nil })
		bell := design.ReadAlertsBy(ctx, rx.Const(""), func(ctx context.Context, _ string) (notifications.Bell, error) {
			alerts.Add(1)
			return api.Bell(ctx)
		})
		return h.Div(h.BindAttr("data-state", func(t *rx.Track) string {
			_, first := other.Get(t)
			got, second := bell.Get(t)
			return fmt.Sprintf("other %t, alerts %t, new %d", first, second, got.New)
		}))
	}, page.Copy)
	settled := func() (int64, int64) { // what both loaded, once nothing loads any more
		t.Helper()
		var a, b int64
		for quiet := 0; quiet < 5; quiet++ {
			time.Sleep(5 * time.Millisecond)
			s.Flush()
			if x, y := others.Load(), alerts.Load(); x != a || y != b {
				a, b, quiet = x, y, 0
			}
		}
		return a, b
	}
	s.WaitFor("both", func() bool { return others.Load() > 0 && alerts.Load() > 0 })
	was, _ := settled()
	ctx := t.Context()
	raised, err := api.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	id := raised.New[0].ID
	var gone notifications.Dismissed
	_, read := settled()
	for _, step := range []struct {
		name string
		do   func() error
	}{
		{"the check", func() error { return nil }}, // it ran above, and its answer is counted here
		{"read", func() error { _, err := api.SetRead(ctx, true, id); return err }},
		{"later", func() error { _, err := api.Snooze(ctx, 1, id); return err }},
		{"now", func() error { _, err := api.Wake(ctx, id); return err }},
		{"away", func() (err error) { gone, err = api.Dismiss(ctx, id); return err }},
		{"back", func() error { _, err := api.Restore(ctx, gone); return err }},
		{"a visit", func() error { _, err := api.Visit(ctx, "a win"); return err }},
	} {
		if err := step.do(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		if _, got := settled(); step.name != "the check" && got == read {
			t.Errorf("%s: what shows alerts was not read again", step.name)
		} else {
			read = got
		}
	}
	now, before := settled()
	if now != was {
		t.Errorf("a page without alerts loaded %d more times, want none", now-was)
	}
	app.Tell(ctx, "members.add")
	s.WaitFor("a save to reach both", func() bool { return others.Load() > now && alerts.Load() > before })
}
