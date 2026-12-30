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

// keepFields finds what still needs a field that is gone, its old name in formulas or a choice that it no
// longer offers. When a form does this, it asks the same and takes the values along.
func keepFields(r kernel.Reader, touched kernel.Touched) ([]kernel.Breach, error) {
	before, err := kernel.Was(touched, kernel.CustomFields)
	if err != nil {
		return nil, err
	}
	fields, err := kernel.ByID(r, kernel.CustomFields)
	if err != nil {
		return nil, err
	}
	var out []kernel.Breach
	for _, was := range before {
		now, there := fields[was.ID]
		others, err := othersOf(r, was.EntityType, was.ID)
		if err != nil {
			return nil, err
		}
		gone := (!there || now.Key != was.Key) && !sharesKey(others, was.Key)
		found := func(record kernel.RecordRef, field, code string, args ...any) {
			out = append(out, kernel.Breach{
				Problem: kernel.Problem{Field: field, Code: code, Args: args},
				Records: []kernel.RecordRef{kernel.RefOf(kernel.CustomFields, was.ID), record},
			})
		}
		if gone {
			used, err := usedNames(r)
			if err != nil {
				return nil, err
			}
			for _, place := range used.places(was) {
				found(place, "key", RuleFieldUsed, was.Label)
			}
		}
		holder := holders[was.EntityType]
		if holder == nil {
			continue
		}
		if err := holder.each(r, func(record kernel.RecordRef, values map[string]any) {
			if gone && values[was.Key] != nil {
				found(record, "key", RuleFieldFilled, was.Label)
			} else if there {
				if choice := unlisted(was, now, values); choice != "" {
					found(record, "choices", RuleChoice, choice, was.Label)
				}
			}
		}); err != nil {
			return nil, err
		}
	}
	return out, nil
}
