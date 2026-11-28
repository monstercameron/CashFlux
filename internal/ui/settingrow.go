// SPDX-License-Identifier: MIT

//go:build js && wasm

package ui

import (
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// SettingRowProps configures one Settings action or status row.
type SettingRowProps struct {
	// Title is the primary label on the left.
	Title string
	// Description is an optional supporting sentence beneath Title.
	Description string
	// Meta is an optional secondary caption or inline status node beneath Description.
	Meta uic.Node
	// Action is an optional trailing node placed on the right (button, pill, toggle).
	// Pass pre-built interactive components so SettingRow stays hook-free and safe in loops.
	Action uic.Node
	// Danger tones the title with the theme's danger color for destructive actions.
	Danger bool
	// TestID is an optional data-testid on the row container.
	TestID string
	// Class adds extra classes to the row root.
	Class string
}

// SettingRow renders one two-column settings row: label and description on the
// left, action or status control aligned on the right. It owns no hooks, so it
// is safe to call inside variable-length loops.
func SettingRow(props SettingRowProps) uic.Node {
	titleClasses := []any{"setting-row-title"}
	if props.Danger {
		titleClasses = append(titleClasses, "is-danger")
	}
	mainArgs := []any{css.Class("setting-row-main"), Div(css.Class(titleClasses...), props.Title)}
	if props.Description != "" {
		mainArgs = append(mainArgs, Div(css.Class("setting-row-desc"), props.Description))
	}
	if props.Meta != nil {
		mainArgs = append(mainArgs, Div(css.Class("setting-row-meta"), props.Meta))
	}
	rowClasses := []any{"setting-row"}
	if props.Class != "" {
		rowClasses = append(rowClasses, props.Class)
	}
	rowArgs := []any{css.Class(rowClasses...)}
	if props.TestID != "" {
		rowArgs = append(rowArgs, Attr("data-testid", props.TestID))
	}
	rowArgs = append(rowArgs, Div(mainArgs...))
	if props.Action != nil {
		rowArgs = append(rowArgs, Div(css.Class("setting-row-action"), props.Action))
	}
	return Div(rowArgs...)
}

// SettingList groups SettingRow nodes with clean hairline dividers between rows.
func SettingList(rows ...uic.Node) uic.Node {
	args := []any{css.Class("setting-rows")}
	for _, row := range rows {
		if row != nil {
			args = append(args, row)
		}
	}
	return Div(args...)
}
