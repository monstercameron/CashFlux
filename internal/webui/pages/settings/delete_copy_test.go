// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// silentServer never answers when its copy is to be deleted. Sync is off while it is asked, and the
// page reads that.
type silentServer struct {
	settings.API
	off    atomic.Bool
	tell   func()
	giveUp chan struct{}
}

func (s *silentServer) SyncStatus(context.Context) (settings.SyncStatus, error) {
	return settings.SyncStatus{CanEdit: true, State: settings.SyncDone, On: !s.off.Load(), Account: "ana", Server: "sync.example", Household: "Home"}, nil
}

func (s *silentServer) StopSync(context.Context) error { return nil }

func (s *silentServer) DeleteServerCopy(context.Context, string) error {
	s.off.Store(true)
	s.tell()
	<-s.giveUp
	s.off.Store(false)
	s.tell()
	return &kernel.InvalidError{Problems: []kernel.Problem{{Code: settings.ProblemSilentDelete}}}
}

// The reason says "Press Delete copy to try again". So it stands in the row of that button, where it
// covers nothing, and the next command takes it away.
func TestWhyTheServersCopyIsStillThere(t *testing.T) {
	const why = "The server has not answered yet."
	app := webuitest.New(t)
	api := &silentServer{API: page.WholeExample(), tell: func() { app.Tell(t.Context(), "test") }, giveUp: make(chan struct{})}
	s := app.Open(t, "/settings", "/settings?view=cloud", router.PageFunc(page.Page(api)), page.Copy)

	s.Press("button", "Delete copy")
	s.Fill("Type Home to go on", "Home")
	inDialog := s.QueryAll(`[role="alertdialog"] button`)
	s.User.Click(inDialog[len(inDialog)-1])
	s.WaitFor("sync to be off", gone(s, "Delete copy"))
	close(api.giveUp)
	s.WaitFor("the reason", has(s, why))

	if n := strings.Count(s.Text(), why); n != 1 {
		t.Errorf("the reason is there %d times", n)
	}
	inRow := false
	for _, row := range s.QueryAll("li") {
		inRow = inRow || strings.Contains(row.Text(), why) && strings.Contains(row.Text(), "Delete copy")
	}
	if !inRow {
		t.Errorf("the reason is not in the row of its button:\n%s", s.Text())
	}
	s.Press("button", "Turn off")
	s.WaitFor("the reason to go", gone(s, why))
}
