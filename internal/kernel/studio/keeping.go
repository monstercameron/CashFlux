// SPDX-License-Identifier: MIT

package studio

import (
	"errors"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// What would be wrong with the figures of the household after an Undo. Each has the name of a figure.
const (
	RuleUsed   = "studio.rule.used"   // it would be gone, and in how many places it stands
	RuleFigure = "studio.rule.figure" // it could not be worked out any more
)

// keepFigures finds figures that are gone while something uses them, and formulas which can't be worked out,
// because they name a figure that is gone or one that names them.
func keepFigures(r kernel.Reader, touched kernel.Touched) ([]kernel.Breach, error) {
	before, err := kernel.Was(touched, kernel.Molecules)
	if err != nil {
		return nil, err
	}
	now, err := read(r, touched.Now(), "")
	if err != nil {
		return nil, err
	}
	var out []kernel.Breach
	for _, was := range before {
		if now.exists(was.Name) {
			continue
		}
		used, err := now.usedBeside(was.Name)
		if err != nil {
			return nil, err
		}
		for _, use := range used { // each on its own, because one of them may be older than the others
			out = append(out, kernel.Breach{
				Problem: kernel.Problem{Code: RuleUsed, Args: []any{titleOf(was.Title, was.Name), len(used)}},
				Records: []kernel.RecordRef{kernel.RefOf(kernel.Molecules, was.Name)},
				Same:    was.Name + "\x00" + string(use.Kind) + "\x00" + use.ID,
			})
		}
	}
	for _, name := range touched.IDs(kernel.Molecules.Table()) {
		wrong, err := now.wrong(name)
		if err != nil {
			return nil, err
		}
		if wrong {
			out = append(out, kernel.Breach{
				Problem: kernel.Problem{Field: "formula", Code: RuleFigure, Args: []any{titleOf(now.own[name].Title, name)}},
				Records: []kernel.RecordRef{kernel.RefOf(kernel.Molecules, name)},
			})
		}
	}
	return out, nil
}

func titleOf(title, name string) string {
	if title == "" {
		return name
	}
	return title
}

// wrong reports whether the form would refuse the formula that an own figure has.
func (m *moment) wrong(name string) (bool, error) {
	own, ok := m.own[name]
	if !ok {
		return false, nil
	}
	err := m.checkFigure(new(kernel.Problems), draftOf(own), own.Title)
	if errors.Is(err, kernel.ErrInvalid) {
		return true, nil
	}
	return false, err
}
