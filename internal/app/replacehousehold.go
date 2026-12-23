// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/restorepreview"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

// replaceHousehold runs replace, which puts other data in the place of the open household, once a
// copy of the household is saved (#651). label is the name of the copy. When no copy can be saved it
// asks whether to go on without one. An empty household needs no copy. copied says whether there is
// one, for the message afterwards.
func replaceHousehold(label string, replace func(copied bool)) {
	app, workspace := appstate.Default, activeWorkspaceID()
	if app == nil {
		return
	}
	if !uistate.CanEdit() {
		uistate.PostNotice(uistate.T("replace.viewing"), true)
		return
	}
	if householdEmpty() {
		replace(false)
		return
	}
	same := func() bool {
		if appstate.Default == app && activeWorkspaceID() == workspace && !tabSuperseded() {
			return true
		}
		uistate.PostNotice(uistate.T("settings.importSQLiteWorkspaceChanged"), true)
		return false
	}
	uistate.SaveWholeCheckpointThen(label, same, func(whole bool) {
		if whole {
			replace(true)
			return
		}
		uistate.ConfirmModalLabeled(uistate.T("replace.noCopy"), uistate.T("replace.noCopyBtn"), true, func(ok bool) {
			if ok && same() {
				replace(false)
			}
		})
	})
}

// householdEmpty reports whether the open household has nothing a person would miss. Categories do
// not count: every household starts with some.
func householdEmpty() bool {
	now, ok := currentSide()
	now.Counts.Categories = 0
	return ok && now.Counts == (restorepreview.Counts{})
}

// replaced is the message after the household was replaced.
func replaced(key string, copied bool) string {
	if !copied {
		return uistate.T(key)
	}
	return uistate.T(key) + " " + uistate.T("replace.copied")
}
