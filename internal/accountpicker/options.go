// SPDX-License-Identifier: MIT

// Package accountpicker is the one control every screen uses to pick an
// account: a searchable list with the accounts grouped by kind (bank accounts,
// credit cards, loans, ...) and sorted A to Z inside each group. The option
// building here is pure, so it is tested on native Go; the component lives in
// the wasm-only file beside it.
package accountpicker

import (
	"github.com/monstercameron/CashFlux/internal/acctsort"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ui"
)

// LabelFunc decorates an account's picker label. base is the account name, with
// its type appended when another listed account shares the name.
type LabelFunc func(a domain.Account, base string) string

// Options returns the picker options for accounts, grouped and ordered by
// [acctsort.ForPicker]. Archived accounts are listed only when selected, so a
// record that points at one still shows it. heading names each group; labelFor,
// when set, decorates each label.
func Options(accounts []domain.Account, selected string, heading func(acctsort.Group) string, labelFor LabelFunc) []ui.PickerOption {
	byID := make(map[string]domain.Account, len(accounts))
	for _, a := range accounts {
		byID[a.ID] = a
	}
	choices := acctsort.Choices(accounts, selected)
	out := make([]ui.PickerOption, 0, len(choices))
	for _, c := range choices {
		label := c.Label
		if labelFor != nil {
			label = labelFor(byID[c.ID], label)
		}
		group := ""
		if heading != nil {
			group = heading(c.Group)
		}
		out = append(out, ui.PickerOption{Value: c.ID, Label: label, Group: group})
	}
	return out
}

// SelectedLabel returns the trigger text for selected: its option label, or
// clearLabel when nothing is selected, or "" so the picker shows its
// placeholder.
func SelectedLabel(options []ui.PickerOption, selected, clearLabel string) string {
	if selected == "" {
		return clearLabel
	}
	for _, o := range options {
		if o.Value == selected {
			return o.Label
		}
	}
	return ""
}
