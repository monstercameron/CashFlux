// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// The page tries to add the to-dos for documents that run out. A person who can only look adds none, and each time they
// opened the page the log warned about it.
func TestLookingLeavesNoWarning(t *testing.T) {
	var log bytes.Buffer
	was := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(was) })
	app, api := household(t, checking())
	app.Identity.Become(domain.RoleViewer)
	s := open(t, app, api, "/accounts")
	s.WaitFor("the account", has(s, "Everyday Checking"))
	if log.Len() > 0 {
		t.Errorf("the log says %s", log.String())
	}
}
