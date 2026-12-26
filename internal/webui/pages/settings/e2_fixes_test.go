// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"strings"
	"testing"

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
		if txt == "Sync keeps a copy on a server and on your other devices." {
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
