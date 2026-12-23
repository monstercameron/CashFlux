// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package shell_test

import (
	"context"
	"fmt"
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
