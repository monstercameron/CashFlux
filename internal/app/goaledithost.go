// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"github.com/monstercameron/CashFlux/internal/screens"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// GoalEditHost is mounted at the shell root (beside BudgetEditHost). It reads the
// goal-editor atom and renders the matching editor (full edit / contribute) inside a
// FlipPanel modal. When the atom is empty no overlay is shown. Mounting at the shell
// root keeps the modal centred on the viewport (a goal card lives under transformed
// bento/tile ancestors, which would push an in-card modal off-centre).
func GoalEditHost() uic.Node {
	edit := uistate.UseGoalEdit()
	e := edit.Get()
	if e.ID == "" || e.Mode == "" {
		return Fragment()
	}
	closeModal := func() { uistate.CloseGoalEdit() }

	// Standard sizes: full edit gets 640px for clean 2-column paired cards;
	// allocate uses Medium; short contribute & pause forms use Small.
	title, width, height := uistate.T("goals.editTitle"), "640px", "720px"
	switch e.Mode {
	case uistate.GoalEditModeContribute:
		title, width, height = uistate.T("goals.contributeTitle"), uiw.FlipSmallW, uiw.FlipSmallH
	case uistate.GoalEditModeAllocate:
		title, width, height = uistate.T("goals.allocateTitle"), uiw.FlipMediumW, uiw.FlipMediumH
	case uistate.GoalEditModePause:
		title, width, height = uistate.T("goals.pauseTitle"), uiw.FlipSmallW, uiw.FlipSmallH
	}

	// Allocate + Pause have their own bodies; edit/contribute share GoalEditForm.
	var back uic.Node
	switch e.Mode {
	case uistate.GoalEditModeAllocate:
		back = uic.CreateElement(screens.GoalAllocateForm, screens.GoalAllocateFormProps{GoalID: e.ID, OnDone: closeModal})
	case uistate.GoalEditModePause:
		back = uic.CreateElement(screens.GoalPauseForm, screens.GoalPauseFormProps{GoalID: e.ID, OnDone: closeModal})
	default:
		back = uic.CreateElement(screens.GoalEditForm, screens.GoalEditFormProps{GoalID: e.ID, Mode: e.Mode, OnDone: closeModal})
	}

	return uiw.FlipPanel(uiw.FlipPanelProps{
		Title:     title,
		Width:     width,
		Height:    height,
		NoFooter:  true,
		FlushBody: true,
		OnClose:   closeModal,
		Back:      back,
	})
}
