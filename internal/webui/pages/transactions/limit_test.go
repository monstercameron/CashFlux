// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

const overTheLimit = "“Eating in” is at $40, over the $30 you set for it."

// overLimit is the household with a view of the former page that spent more than its limit.
func overLimit(t *testing.T) *webuitest.App {
	t.Helper()
	app := household(t)
	view := `{\"id\":\"v\",\"name\":\"Eating in\",\"criteria\":{\"text\":\"corner\",\"periodPreset\":\"this-month\"},\"threshold\":3000}`
	app.Store.Write(t, "settingskv", "cashflux:saved-txn-views", `{"v":"`+view+`"}`)
	return app
}

func TestRemoveTheLimitOfAView(t *testing.T) {
	s := real(t, overLimit(t), "/transactions")
	s.WaitFor("the warning", has(s, overTheLimit))
	s.Press("button", "Remove the limit")
	s.WaitFor("no warning", func() bool { return has(s, "Limit removed")() && without(s, overTheLimit)() })
	s.Press("button", "Undo")
	s.WaitFor("the warning again", has(s, overTheLimit))
}

func TestAViewerKeepsTheLimit(t *testing.T) {
	app := overLimit(t)
	app.Identity.Become(domain.RoleViewer)
	s := real(t, app, "/transactions")
	s.WaitFor("the warning", has(s, overTheLimit, "Show them"))
	if !without(s, "Remove the limit")() {
		t.Error("a viewer can remove the limit")
	}
}
