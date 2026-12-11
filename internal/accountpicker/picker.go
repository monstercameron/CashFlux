// SPDX-License-Identifier: MIT

//go:build js && wasm

package accountpicker

import (
	"github.com/monstercameron/CashFlux/internal/acctsort"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// Props configures an account Picker.
type Props struct {
	// ID names the trigger; the list and search field derive their ids from it.
	ID string
	// Label is the accessible name of the trigger and the list.
	Label string
	// Accounts are the accounts the person may choose from. Filter them first
	// (for example, liquid accounts only); the picker groups and sorts them and
	// hides archived ones unless selected.
	Accounts []domain.Account
	// Selected is the chosen account id, or "" for none.
	Selected string
	// OnChange receives the id the person picks, or "" for ClearLabel.
	OnChange func(id string)
	// ClearLabel, when set, leads the list with a choice that picks no account,
	// such as "All accounts" or "No account".
	ClearLabel string
	// Placeholder is shown while nothing is chosen. Empty means "Choose an account".
	Placeholder string
	// LabelFor, when set, decorates each account's label.
	LabelFor LabelFunc
	// Disabled greys out the picker.
	Disabled bool
	// DescribedBy is the id of a hint or error describing the picker.
	DescribedBy string
	// TestID is the data-testid of the trigger.
	TestID string
	// Required and Invalid set aria-required and aria-invalid on the trigger.
	Required, Invalid bool
	// Class adds classes to the trigger, for a screen that styles the field.
	Class string
}

// Picker is the searchable, grouped account picker every screen uses.
func Picker(p Props) uic.Node {
	options := Options(p.Accounts, p.Selected, func(g acctsort.Group) string { return uistate.T(g.LabelKey()) }, p.LabelFor)
	// The trigger keeps the full-width field look of the select it replaces,
	// unless the screen styles it itself.
	class := "field cf-account-picker"
	if p.Class != "" {
		class = p.Class + " cf-account-picker"
	}
	placeholder := p.Placeholder
	if placeholder == "" {
		placeholder = uistate.T("acctPicker.placeholder")
	}
	return ui.Picker(ui.PickerProps{
		ID:            p.ID,
		Label:         p.Label,
		Placeholder:   placeholder,
		SelectedLabel: SelectedLabel(options, p.Selected, p.ClearLabel),
		Options:       options,
		Searchable:    true,
		OnCommit:      p.OnChange,
		ClearLabel:    p.ClearLabel,
		Disabled:      p.Disabled,
		DescribedBy:   p.DescribedBy,
		TestID:        p.TestID,
		Required:      p.Required,
		Invalid:       p.Invalid,
		Class:         class,
		Selected:      p.Selected,
	})
}
