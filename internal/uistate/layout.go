// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import "github.com/monstercameron/GoWebComponents/v8/state"

const dragSrcAtomID = "dashboard:drag-source"

// UseDragSource returns the shared atom holding the id of the widget currently
// being dragged ("" when none), so the drop target knows what to swap with.
func UseDragSource() state.Atom[string] {
	return state.UseAtom(dragSrcAtomID, "")
}

const (
	currentTileAtomID = "dashboard:current-tile"
	grabbedTileAtomID = "dashboard:grabbed-tile"
)

// UseCurrentTile holds the id of the dashboard tile that is the single keyboard
// Tab stop (roving tabindex). Empty means "use the first tile". Arrow keys move
// this between tiles so the grid is one Tab stop, not 12+ (§6.7 / widget a11y).
func UseCurrentTile() state.Atom[string] { return state.UseAtom(currentTileAtomID, "") }

// UseGrabbedTile holds the id of the tile currently "grabbed" for keyboard
// move/resize (APG grid pattern): empty = navigating focus with arrows; non-empty
// = arrows move/resize that tile until released (Space/Enter/Escape).
func UseGrabbedTile() state.Atom[string] { return state.UseAtom(grabbedTileAtomID, "") }

const dragPreviewAtomID = "dashboard:drag-preview"

// UseDragPreview returns the shared atom holding the id of the widget currently
// dragged *over* ("" when none). The render reorders the dragged tile in front
// of it for a live preview, without touching the persisted layout — so the
// reflow shows during the drag and reverts cleanly if the drop is cancelled (B2).
func UseDragPreview() state.Atom[string] {
	return state.UseAtom(dragPreviewAtomID, "")
}
