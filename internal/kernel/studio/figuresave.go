// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
)

// longestTitle is how many characters a title may have.
const longestTitle = 60

// figureName is what formulas can call a figure.
var figureName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// draftOf returns an own figure as a form has it.
func draftOf(own kernelread.OwnFigure) FigureDraft {
	return FigureDraft{Name: own.Name, Title: own.Title, Formula: own.Formula, Shown: ValueKind(own.Shown), About: own.Doc}.tidy()
}

// tidy returns a draft without spaces around what was typed.
func (d FigureDraft) tidy() FigureDraft {
	d.Name, d.Title, d.Formula, d.About = strings.TrimSpace(d.Name), strings.TrimSpace(d.Title), strings.TrimSpace(d.Formula), strings.TrimSpace(d.About)
	if d.Shown != Amount && !d.Shown.counts() {
		d.Shown = Number
	}
	return d
}

func (d FigureDraft) stored(replaced string) domain.Molecule {
	return domain.Molecule{Name: d.Name, Title: d.Title, Formula: d.Formula, Shown: string(d.Shown), Doc: d.About, Replaced: replaced}
}

func (s service) AddFigure(ctx context.Context, draft FigureDraft) (kernel.Receipt, error) {
	draft = draft.tidy()
	return s.do(ctx, "studio.addFigure", func(tx *kernel.Tx, m *moment) error {
		draft := draft
		unnamed := draft.Name == ""
		for _, own := range m.own {
			there := draftOf(own)
			if unnamed {
				there.Name = ""
			}
			if there == draft {
				return nil // It was added already.
			}
		}
		if unnamed {
			draft.Name = kernelread.FigureName(draft.Title, m.exists)
		}
		var problems kernel.Problems
		switch {
		case !figureName.MatchString(draft.Name):
			problems.Add("name", ProblemName)
		case m.exists(draft.Name):
			problems.Add("name", ProblemNameTaken)
		}
		if err := m.checkFigure(&problems, draft, ""); err != nil {
			return err
		}
		if err := made.SettleFigures(tx, m.builtIn); err != nil {
			return err
		}
		return kernel.Create(tx, kernel.Molecules, draft.stored(""))
	})
}

func (s service) EditFigure(ctx context.Context, edit FigureEdit) (kernel.Receipt, error) {
	draft := edit.tidy()
	return s.do(ctx, "studio.editFigure", func(tx *kernel.Tx, m *moment) error {
		own, err := m.ownFigure(draft.Name)
		if err != nil {
			return err
		}
		before := draftOf(own)
		stamp, err := made.StampOf(before)
		switch {
		case err != nil:
			return err
		case stamp != edit.Stamp:
			return fmt.Errorf("studio: figure %q: %w", draft.Name, kernel.ErrConflict)
		case before == draft:
			return nil
		}
		var problems kernel.Problems
		if err := m.checkFigure(&problems, draft, before.Title); err != nil {
			return err
		}
		if err := made.SettleFigures(tx, m.builtIn); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Molecules, draft.stored(own.Replaced))
	})
}

func (s service) RemoveFigure(ctx context.Context, name string) (kernel.Receipt, error) {
	return s.do(ctx, "studio.removeFigure", func(tx *kernel.Tx, m *moment) error {
		if _, err := m.ownFigure(name); err != nil {
			return err
		}
		used, err := m.usedBeside(name)
		if err != nil {
			return err
		}
		if len(used) > 0 {
			return refuse("", ProblemUsed, len(used))
		}
		if err := made.SettleFigures(tx, m.builtIn); err != nil {
			return err
		}
		_, err = kernel.Delete(tx, kernel.Molecules, name)
		return err
	})
}

// usedBeside returns the places other than itself where a figure stands.
func (m *moment) usedBeside(name string) ([]Use, error) {
	uses, err := m.uses()
	others := slices.DeleteFunc(slices.Clone(uses[name]), func(use Use) bool { return use.Kind == InFigure && use.ID == name })
	return others, err
}

// ownFigure returns a figure of the household's own, or why a command cannot change the one with a name.
func (m *moment) ownFigure(name string) (kernelread.OwnFigure, error) {
	own, ok := m.own[name]
	switch {
	case ok:
		return own, nil
	case m.exists(name):
		return own, refuse("", ProblemBuiltIn)
	}
	return own, fmt.Errorf("studio: figure %q: %w", name, kernel.ErrNotFound)
}

func refuse(field, code string, args ...any) error {
	var problems kernel.Problems
	problems.Add(field, code, args...)
	return problems.Err()
}

// checkTitle reports a title that is empty or too long. One that stays as it was is not refused.
func checkTitle(problems *kernel.Problems, title, before string) {
	switch {
	case title == "":
		problems.Add("title", ProblemTitle)
	case title != before && utf8.RuneCountInString(title) > longestTitle:
		problems.Add("title", ProblemTitleLong)
	}
}

// checkFigure reports what is wrong with a figure. One that has no value today, for example because it
// divides by zero, is fine.
func (m *moment) checkFigure(problems *kernel.Problems, draft FigureDraft, titleBefore string) error {
	checkTitle(problems, draft.Title, titleBefore)
	if strings.TrimSpace(draft.Formula) == "" {
		problems.Add("formula", ProblemText)
		return problems.Err()
	}
	records := m.records
	records.Own = append(slices.DeleteFunc(slices.Clone(records.Own), func(d figures.Definition) bool { return d.Name == draft.Name }),
		figures.Definition{Name: draft.Name, Formula: draft.Formula})
	book, err := figures.Of(records, figures.MonthOf(m.today))
	if err != nil {
		return err
	}
	unit, err := book.Unit(draft.Name)
	if err == nil && unit == figures.Words {
		err = &figures.Problem{Reason: figures.Unreadable}
	}
	problem, _, _ := problemOf(err)
	if problem == nil && err != nil {
		return err
	}
	if problem != nil {
		problems.Add("formula", problem.Code, problem.Args...)
	}
	return problems.Err()
}
