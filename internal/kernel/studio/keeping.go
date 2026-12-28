// SPDX-License-Identifier: MIT

package studio

import (
	"errors"
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// What would be wrong with the figures of the household after an Undo. Each has the name of a figure.
const (
	RuleUsed   = "studio.rule.used"   // it would be gone, and in how many places it stands
	RuleFigure = "studio.rule.figure" // it could not be worked out any more
)

// keepFigures refuses an Undo that takes away a figure which something that came later uses, or that brings
// a formula which can't be worked out by now, because it names a figure that is gone or one that names it.
func keepFigures(tx *kernel.Tx) error {
	if !tx.Undoing() {
		return nil
	}
	since, err := tx.Since()
	if err != nil || !slices.ContainsFunc([]string{
		kernel.Molecules.Table(), kernel.Placements.Table(), kernel.CustomPages.Table(), kernel.Workflows.Table(),
	}, since.ChangedAny) {
		return err // It puts back what stood together.
	}
	deltas, err := kernel.Deltas(tx, kernel.Molecules)
	if err != nil {
		return err
	}
	now, err := read(tx, tx.Now(), "")
	if err != nil {
		return err
	}
	for _, d := range deltas {
		if d.After == nil {
			used, err := now.usedBeside(d.ID)
			if err != nil {
				return err
			}
			if used > 0 && !now.exists(d.ID) {
				return kernel.Breaks(kernel.Problem{Code: RuleUsed, Args: []any{titleOf(d.Before.Title, d.ID), used}})
			}
			continue
		}
		wrong, err := now.wrong(d.ID)
		if err != nil {
			return err
		}
		if !wrong {
			continue
		}
		before, err := read(tx.Before(), tx.Now(), "")
		if err != nil {
			return err
		}
		if already, err := before.wrong(d.ID); err != nil {
			return err
		} else if !already {
			return kernel.Breaks(kernel.Problem{Field: "formula", Code: RuleFigure, Args: []any{titleOf(d.After.Title, d.ID)}})
		}
	}
	return nil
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
