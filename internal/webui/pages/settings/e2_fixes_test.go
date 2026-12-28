// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"
	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

type lockedStatus struct{ settings.API }

func (l lockedStatus) LockStatus(ctx context.Context) (settings.LockStatus, error) {
	out, err := l.API.LockStatus(ctx)
	out.On = true
	return out, err
}

func TestSyncHowItWorksSeparatesParagraphs(t *testing.T) {
	s, _ := open(t, "/settings?view=cloud")
	s.WaitFor("how it works", has(s, "How it works"))
	var foundFirst, foundSecond bool
	for _, p := range s.QueryAll("p") {
		txt := p.Text()
		if txt == "Sync keeps a copy of your records on a server and on your other devices." {
			foundFirst = true
		}
		if txt == "CashFlux Cloud is not available yet. You can use a server of your own." {
			foundSecond = true
		}
	}
	if !foundFirst || !foundSecond {
		t.Fatalf("expected separate <p> elements for sync how-it-works sentences (first=%v second=%v)", foundFirst, foundSecond)
	}
}

func TestLockDrawerWhenAlreadySet(t *testing.T) {
	s := webuitest.New(t).Open(t, "/settings", "/settings?view=vault&open=lock", page.Page(lockedStatus{API: page.WholeExample()}), page.Copy)
	s.WaitFor("already set message", has(s, "A passcode is already set."))
	if strings.Contains(s.Text(), "This no longer exists") {
		t.Fatalf("misleading gone message shown when passcode already set: %s", s.Text())
	}
}

func TestTurnOffLockRejectsEmptyPasscode(t *testing.T) {
	s := webuitest.New(t).Open(t, "/settings", "/settings?view=vault&open=unlock", page.Page(lockedStatus{API: page.WholeExample()}), page.Copy)
	s.WaitFor("turn off lock form", has(s, "Turn off the lock"))
	s.Press("button", "Turn off the lock")
	s.WaitFor("empty passcode message", has(s, "Enter your passcode."))
}

func TestSyncServerHelpMentionsLocalhost(t *testing.T) {
	got := page.Copy.Messages["web.settings.sync.server.help"]
	if !strings.Contains(got, "localhost") {
		t.Fatalf("sync server help should mention http://localhost: %q", got)
	}
}

type deletedWorkspaceStatus struct {
	settings.API
	stopped, retried atomic.Int32
}

func (d *deletedWorkspaceStatus) SyncStatus(ctx context.Context) (settings.SyncStatus, error) {
	out, err := d.API.SyncStatus(ctx)
	out.State = settings.SyncFailed
	out.Reason = settings.ProblemWorkspaceDeleted
	return out, err
}

func (d *deletedWorkspaceStatus) StopSync(context.Context) error {
	d.stopped.Add(1)
	return nil
}

func (d *deletedWorkspaceStatus) SyncNow(context.Context) error {
	d.retried.Add(1)
	return nil
}

func TestDeletedWorkspaceOffersTurnOffSyncNotRetry(t *testing.T) {
	api := &deletedWorkspaceStatus{API: page.WholeExample()}
	s := webuitest.New(t).Open(t, "/settings", "/settings?view=cloud", page.Page(api), page.Copy)
	s.WaitFor("turn off sync button", has(s, "Turn off sync"))
	if strings.Contains(s.Text(), "Try again") {
		t.Fatalf("deleted workspace should not offer Try again: %s", s.Text())
	}
	s.Press("button", "Turn off sync")
	s.WaitFor("sync stopped", func() bool { return api.stopped.Load() == 1 })
	if n := api.retried.Load(); n != 0 {
		t.Fatalf("expected SyncNow not to be called for deleted workspace, got retried=%d", n)
	}
}

func TestPhoneSettingsAIAndCloudHeadingOrder(t *testing.T) {
	for _, route := range []string{"/settings?view=ai", "/settings?view=cloud"} {
		t.Run(route, func(t *testing.T) {
			mocks := observers.NewMocks()
			mocks.SetMediaQuery(ds.BelowMD, true)
			base := page.Page(page.WholeExample())
			wrapped := func(ctx context.Context, rc *router.Context) h.Node {
				return base(observers.WithMocks(ctx, mocks), rc)
			}
			s := webuitest.New(t).Open(t, "/settings", route, wrapped, page.Copy)
			s.WaitFor("section headings", func() bool { return len(s.QueryAll("h2, h3")) > 0 })
			h1s := len(s.QueryAll("h1"))
			h2s := len(s.QueryAll("h2"))
			h3s := len(s.QueryAll("h3"))
			if h1s == 0 || h2s == 0 || h3s != 0 {
				t.Fatalf("%s on phone: expected h1 and h2 with no skipped h3 headings, got h1=%d h2=%d h3=%d", route, h1s, h2s, h3s)
			}
		})
	}
}
