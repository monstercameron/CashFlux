// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/copytext"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/webui/shell"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// ring opens a page with this many alerts behind the bell, each an hour after the one before.
func ring(t *testing.T, alerts int) *webuitest.Screen {
	t.Helper()
	app := webuitest.New(t)
	area := notifications.New(app.Kernel)
	for i := range alerts {
		app.Clock.Set(kerneltest.Now.Add(time.Duration(i) * time.Hour))
		note := notifications.Note{ID: fmt.Sprint("note", i), Severity: notifications.Warning, Title: copytext.Plain(fmt.Sprintf("Note %d.", i+1))}
		if _, err := area.Post(t.Context(), note); err != nil {
			t.Fatal(err)
		}
	}
	layout := shell.Frame(shell.Areas{Household: household.New(app.Kernel, new(household.Memory), app.Tell), Pages: pages.New(app.Kernel), Notifications: area})
	return app.Open(t, "/", "/", func(ctx context.Context, rc *router.Context) h.Node {
		return layout(ctx, rc, h.Main(h.H1(h.T("A page"))))
	}, shell.Copy)
}

func TestTheBellListsTheTenNewestAlerts(t *testing.T) {
	s := ring(t, 12)
	s.Press("button", "Notifications, 12 new")
	s.WaitFor("the newest", has(s, "Note 12."))
	if !has(s, "Note 3.")() || has(s, "Note 2.")() {
		t.Errorf("the list has not the ten newest: %q", s.Text())
	}
	if to, _ := s.Find("link", "All notifications").Attr("href"); to != "/notifications" {
		t.Errorf("the link leads to %q", to)
	}
	if to, _ := s.Find("link", "Note 12.").Attr("href"); to != "/notifications?open=note11" {
		t.Errorf("the newest alert leads to %q", to)
	}
	// Whoever closes the list has seen what is in it.
	s.Press("button", "Notifications, 12 new")
	s.Find("button", "Notifications")
}

func TestTheBellSaysWhenThereIsNothing(t *testing.T) {
	s := ring(t, 0)
	s.Press("button", "Notifications")
	s.WaitFor("the empty list", has(s, "Nothing new"))
}

type countingBell struct {
	notifications.API
	checks atomic.Int64
	bells  atomic.Int64
}

func (c *countingBell) Check(ctx context.Context) (notifications.Raised, error) {
	c.checks.Add(1)
	return c.API.Check(ctx)
}

func (c *countingBell) Bell(ctx context.Context) (notifications.Bell, error) {
	c.bells.Add(1)
	return c.API.Bell(ctx)
}

func TestTheBellNeverChecksAndReusesReadAcrossPageChanges(t *testing.T) {
	app := webuitest.New(t)
	counted := &countingBell{API: notifications.New(app.Kernel)}
	layout := shell.Frame(shell.Areas{Household: household.New(app.Kernel, new(household.Memory), app.Tell), Pages: pages.New(app.Kernel), Notifications: counted})
	var at atomic.Pointer[router.Context]
	s := app.Open(t, "/{page...}", "/", func(ctx context.Context, rc *router.Context) h.Node {
		at.Store(rc)
		return h.Key(rc.Path, func(ctx context.Context, path string) h.Node {
			return layout(ctx, rc, h.Main(h.H1(h.T("Page "+path))))
		})
	}, shell.Copy)
	s.WaitFor("initial bell", func() bool { return counted.bells.Load() >= 1 })
	initialBells := counted.bells.Load()
	if got := counted.checks.Load(); got != 0 {
		t.Errorf("checks on initial mount = %d, want 0", got)
	}

	// Moving to other pages remounts the shell, which must not run Check or re-read Bell without a commit.
	for _, next := range []string{"/accounts", "/budgets", "/"} {
		at.Load().Navigate(next)
		s.WaitFor("page "+next, has(s, "Page "+next))
	}
	if got := counted.checks.Load(); got != 0 {
		t.Errorf("checks after page changes = %d, want 0", got)
	}
	if got := counted.bells.Load(); got != initialBells {
		t.Errorf("bells after page changes = %d, want %d", got, initialBells)
	}

	// Posting an alert commits and must refresh Bell (still without running Check).
	note := notifications.Note{ID: "after-nav", Severity: notifications.Warning, Title: copytext.Plain("Fresh alert.")}
	if _, err := counted.Post(t.Context(), note); err != nil {
		t.Fatal(err)
	}
	s.Find("button", "Notifications, 1 new")
	if got := counted.checks.Load(); got != 0 {
		t.Errorf("checks after commit = %d, want 0", got)
	}
	if got := counted.bells.Load(); got != initialBells+1 {
		t.Errorf("bells after commit = %d, want %d", got, initialBells+1)
	}
}
