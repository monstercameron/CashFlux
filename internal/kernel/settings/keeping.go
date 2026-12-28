// SPDX-License-Identifier: MIT

package settings

import (
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// What would be wrong with the fields of the household after an Undo. Each has the name of a field.
const (
	RuleField       = "settings.rule.field"       // the names of two that nobody can tell apart
	RuleFieldUsed   = "settings.rule.fieldUsed"   // a formula needs it
	RuleFieldFilled = "settings.rule.fieldFilled" // records have a value for it
	RuleChoice      = "settings.rule.choice"      // the choice that a record has, and the field
)

var twoFields = kernel.Twins(kernel.CustomFields, func(a, b customfields.Def) bool {
	return a.EntityType == b.EntityType && (sameKey(a, b) || sameLabel(a, b))
}, func(a, b customfields.Def) kernel.Problem {
	return kernel.Problem{Field: "key", Code: RuleField, Args: []any{a.Label, b.Label}}
})

// keepFields refuses an Undo that takes away a field, its name in formulas or one of its choices while
// something that came later uses it. When a form does this, it asks the same and takes the values along.
func keepFields(tx *kernel.Tx) error {
	if !tx.Undoing() {
		return nil
	}
	deltas, err := kernel.Deltas(tx, kernel.CustomFields)
	if err != nil {
		return err
	}
	for _, d := range deltas {
		if d.Before == nil {
			continue
		}
		found, err := unkept(tx, *d.Before, d.After)
		if err != nil {
			return err
		}
		if err := tx.Refuse(found...); err != nil {
			return err
		}
	}
	return nil
}

// unkept returns what uses a field that is gone or was changed. after is nil when it is gone.
func unkept(tx *kernel.Tx, before customfields.Def, after *customfields.Def) ([]kernel.Breach, error) {
	others, err := othersOf(tx, before.EntityType, before.ID)
	if err != nil {
		return nil, err
	}
	var out []kernel.Breach
	field := kernel.RefOf(kernel.CustomFields, before.ID)
	gone := (after == nil || after.Key != before.Key) && !sharesKey(others, before.Key)
	if gone {
		used, err := usedNames(tx)
		if err != nil {
			return nil, err
		}
		if used.has(before) {
			formulas, err := changedFormulas(tx)
			if err != nil {
				return nil, err
			}
			if formulas {
				return nil, kernel.Breaks(kernel.Problem{Field: "key", Code: RuleFieldUsed, Args: []any{before.Label}})
			}
		}
	}
	holder := holders[before.EntityType]
	if holder == nil {
		return nil, nil
	}
	err = holder.each(tx, func(record kernel.RecordRef, values map[string]any) {
		if gone && values[before.Key] != nil {
			out = append(out, kernel.Breach{
				Problem: kernel.Problem{Field: "key", Code: RuleFieldFilled, Args: []any{before.Label}}, Records: []kernel.RecordRef{field, record}})
		} else if after != nil {
			if choice := unlisted(before, *after, values); choice != "" {
				out = append(out, kernel.Breach{
					Problem: kernel.Problem{Field: "choices", Code: RuleChoice, Args: []any{choice, before.Label}}, Records: []kernel.RecordRef{field, record}})
			}
		}
	})
	return out, err
}

// changedFormulas reports whether something that can hold a formula changed after what an Undo takes back.
func changedFormulas(tx *kernel.Tx) (bool, error) {
	since, err := tx.Since()
	if err != nil {
		return false, err
	}
	for _, table := range formulaTables {
		if since.ChangedAny(table) {
			return true, nil
		}
	}
	for _, name := range []string{cardsKey, boardKey} {
		if since.Changed(kernel.Values.Ref(name)) || since.Changed(kernel.SettingValues.Ref(name)) {
			return true, nil
		}
	}
	return false, nil
}
