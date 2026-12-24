// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"github.com/monstercameron/CashFlux/internal/checkpoint"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// checkpointsSection renders the Data tab's safety-checkpoint ring (#55): the
// automatic pre-operation snapshots taken before imports and bulk actions,
// each restorable in one click. Mounted as its own component so the list's
// state lives here, not in the pane renderer.
func checkpointsSection() uic.Node {
	return uic.CreateElement(checkpointsCard)
}

// checkpointsCard lists the saved checkpoints newest-first with per-row
// Restore/Delete. Restores confirm first — a restore replaces the LIVE dataset.
func checkpointsCard() uic.Node {
	_ = uistate.UseDataRevision().Get()
	bump := uic.UseState(0)
	rerender := func() { bump.Set(bump.Get() + 1) }

	onRestore := func(cpID, label string) {
		uistate.ConfirmModal(uistate.T("ckpt.restoreConfirm", label), true, func(ok bool) {
			if !ok {
				return
			}
			if why, ok := uistate.RestoreCheckpoint(cpID); ok {
				uistate.PostNotice(uistate.Restored(uistate.T("ckpt.restored", label)))
			} else {
				uistate.PostNotice(why, true)
			}
		})
	}
	onDelete := func(cpID string) {
		uistate.DeleteCheckpoint(cpID)
		rerender()
	}

	cps := uistate.Checkpoints()
	// Newest first for display; the store keeps oldest-first.
	rows := make([]checkpoint.Checkpoint, 0, len(cps))
	for i := len(cps) - 1; i >= 0; i-- {
		rows = append(rows, cps[i])
	}
	keyOf := func(c checkpoint.Checkpoint) any { return c.ID }
	render := func(c checkpoint.Checkpoint) uic.Node {
		return uic.CreateElement(checkpointRow, checkpointRowProps{CP: c, OnRestore: onRestore, OnDelete: onDelete})
	}

	var countPill uic.Node
	if len(rows) > 0 {
		countPill = uiw.Pill(uiw.PillProps{Label: uistate.T("data1.checkpointsSaved", len(rows)), Tone: uiw.PillNeutral})
	}

	return uiw.Card(uiw.CardProps{
		TestID: "checkpoints-section",
		Header: Div(css.Class("card-head"),
			H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("ckpt.section")),
			countPill,
		),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(css.Class(tw.FontMD, tw.TextDim), uistate.T("ckpt.sectionHint")),
			If(len(rows) == 0, P(css.Class(tw.FontXS, tw.TextDim), Attr("data-testid", "checkpoints-empty"),
				uistate.T("ckpt.empty"))),
			If(len(rows) > 0, Div(css.Class("setting-rows"), MapKeyed(rows, keyOf, render))),
		),
	})
}

// checkpointRowProps feeds one checkpoint row.
type checkpointRowProps struct {
	CP        checkpoint.Checkpoint
	OnRestore func(id, label string)
	OnDelete  func(id string)
}

// checkpointRow is its own component so its click hooks live at stable
// positions per row (framework rule: no On* inside variable-length loops).
func checkpointRow(p checkpointRowProps) uic.Node {
	kb := p.CP.Size / 1024
	if kb < 1 {
		kb = 1
	}
	label := uistate.CheckpointLabel(p.CP)
	return uiw.SettingRow(uiw.SettingRowProps{
		Title:       label,
		Description: p.CP.At.Format("Jan 2, 2006 3:04 PM") + " · " + uistate.T("ckpt.sizeKB", kb),
		TestID:      "checkpoint-row",
		Action: Fragment(
			uiw.ActionButton(uiw.ActionButtonProps{
				Label:   uistate.T("ckpt.restoreBtn"),
				Kind:    uiw.ActionQuiet,
				Class:   "btn-sm",
				TestID:  "checkpoint-restore",
				Title:   uistate.T("ckpt.restoreTitle"),
				OnClick: func() { p.OnRestore(p.CP.ID, label) },
			}),
			uiw.ActionButton(uiw.ActionButtonProps{
				Label:     "✕",
				Kind:      uiw.ActionQuiet,
				Class:     "btn-sm",
				TestID:    "checkpoint-delete",
				AriaLabel: uistate.T("ckpt.deleteAria", label),
				OnClick:   func() { p.OnDelete(p.CP.ID) },
			}),
		),
	})
}
