// SPDX-License-Identifier: MIT

package studio

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// subjects are in the order the groups have.
var subjects = []Subject{Yours, Money, OfAccounts, OfBudgets, OfGoals, OfDebts, OfEvents, OfPlans, OfPayments, OfFields, EverythingOf}

func blank(text string) bool { return strings.TrimSpace(text) == "" }

// present returns the figures of today for the whole household, over the current month.
func (m *moment) present() (*figures.Household, error) { return m.figures(m.period(OnPage, View{})) }

// text returns the words of a label. A page translates it by its key.
func (l Label) text() string {
	if l.Code == "" {
		return l.Text
	}
	return kerneltext.Say(l.Code, l.Args...)
}

// about returns the sentence that explains a figure, which may be empty.
func (m *moment) aboutFigure(name string) Label {
	if own, ok := m.own[name]; ok {
		return Label{Text: own.Doc}
	}
	about := m.builtIn[name]
	about.Of = ""
	label := builtInLabel(about, ".about")
	if label.text() == label.Code {
		return Label{}
	}
	return label
}

// byTitle returns the names of all figures by their titles, without the built-in ones that have no meaning with
// the present method of budgeting.
func (m *moment) byTitle() []string {
	names := slices.Collect(maps.Keys(m.own))
	for name, about := range m.builtIn {
		if !about.Idle {
			names = append(names, name)
		}
	}
	titles := make(map[string]string, len(names))
	for _, name := range names {
		titles[name] = strings.ToLower(m.label(name).text())
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(strings.Compare(titles[a], titles[b]), strings.Compare(a, b)) })
	// An own figure that has the name of a built-in one is there once.
	return slices.Compact(names)
}

func (s service) Figures(ctx context.Context, search string) (Figures, error) {
	out, err := ask(ctx, s, "", func(m *moment) (Figures, error) {
		found := map[Subject][]FigureRow{}
		words := strings.Fields(strings.ToLower(search))
		names := m.byTitle()
		if len(names) > 0 {
			if _, err := m.uses(); err != nil {
				return Figures{}, err
			}
		}
		for _, name := range names {
			_, own := m.own[name]
			title, about := m.label(name), m.aboutFigure(name)
			if len(words) > 0 {
				all := strings.ToLower(title.text() + "\n" + about.text() + "\n" + name)
				if slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(all, word) }) {
					continue
				}
			}
			row, err := m.row(name)
			if err != nil {
				return Figures{}, err
			}
			subject := Yours
			if !own {
				subject = Subject(m.builtIn[name].Subject)
			}
			found[subject] = append(found[subject], row)
		}
		out := Figures{Own: len(m.own)}
		for _, subject := range subjects {
			if len(found[subject]) > 0 {
				out.Groups = append(out.Groups, FigureGroup{Subject: subject, Figures: found[subject]})
			}
		}
		return out, nil
	})
	out.CanEdit = s.k.Allows(kernel.EditRecords)
	return out, err
}

// row returns one figure with its value of today.
func (m *moment) row(name string) (FigureRow, error) {
	_, own := m.own[name]
	out := FigureRow{Name: name, Title: m.label(name), About: m.aboutFigure(name), Own: own}
	uses, err := m.uses()
	if err != nil {
		return out, err
	}
	out.Uses = len(uses[name])
	if out.Value, out.Missing, err = m.valueOf(name); err != nil {
		// Whoever has one sum that cannot be done still has to get at the figures, to mend them.
		if out.Problem, _, _ = problemOf(err); out.Problem == nil {
			out.Problem = &kernel.Problem{Code: ProblemFailed}
		}
	}
	return out, nil
}

// valueOf returns what a figure is today and the currencies that are left out of it.
func (m *moment) valueOf(name string) (*Value, []string, error) {
	book, err := m.present()
	if err != nil {
		return nil, nil, err
	}
	v, err := book.Value(name)
	if err != nil {
		return nil, nil, err
	}
	value, err := m.value(v, m.shownAs(name))
	return value, v.Missing, err
}

// ownTroubles returns troubles on the household's own figures in title order without sorting all
// built-in figures or scanning workflows and tiles for Uses counts.
func (m *moment) ownTroubles() ([]Trouble, error) {
	if len(m.own) == 0 {
		return nil, nil
	}
	names := slices.Collect(maps.Keys(m.own))
	titles := make(map[string]string, len(names))
	for _, name := range names {
		titles[name] = strings.ToLower(m.label(name).text())
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(strings.Compare(titles[a], titles[b]), strings.Compare(a, b)) })
	var out []Trouble
	for _, name := range names {
		_, missing, err := m.valueOf(name)
		var prob *kernel.Problem
		if err != nil {
			if prob, _, _ = problemOf(err); prob == nil {
				prob = &kernel.Problem{Code: ProblemFailed}
			}
		}
		var trouble *Trouble
		switch {
		case prob != nil:
			trouble = troubleFrom(prob)
		case len(missing) > 0:
			trouble = &Trouble{Kind: NoRate, Currencies: missing}
		default:
			continue
		}
		trouble.ID, trouble.Title, trouble.Figure = name, m.label(name).Text, true
		out = append(out, *trouble)
	}
	return out, nil
}

func (s service) Figure(ctx context.Context, name string) (FigureDetails, error) {
	out, err := ask(ctx, s, "", func(m *moment) (FigureDetails, error) {
		var out FigureDetails
		if !m.exists(name) {
			return out, fmt.Errorf("studio: figure %q: %w", name, kernel.ErrNotFound)
		}
		row, err := m.row(name)
		if err != nil {
			return out, err
		}
		book, failed := m.present()
		out.FigureRow, out.Shown = row, m.shownAs(name)
		if own, ok := m.own[name]; ok {
			out.Formula = own.Formula
			if out.Stamp, err = made.StampOf(draftOf(own)); err != nil {
				return out, err
			}
		} else if failed == nil {
			if formula, ok := book.Definition(name); ok {
				out.Formula = formula.String()
			}
		}
		if failed == nil {
			out.Parts = m.parts(out.Formula, book)
		}
		uses, err := m.uses()
		out.Used = uses[name]
		return out, err
	})
	out.CanEdit = s.k.Allows(kernel.EditRecords)
	return out, err
}

// uses returns where each figure stands: in tiles, workflows, first sentences of pages and own figures,
// in this order.
func (m *moment) uses() (map[string][]Use, error) {
	if m.used != nil {
		return m.used, nil
	}
	flows, err := kernel.List(m.r, kernel.Workflows)
	if err != nil {
		return nil, err
	}
	m.used = map[string][]Use{}
	add := func(use Use, formulas ...string) {
		for _, formula := range formulas {
			for _, name := range names(formula) {
				// Each place counts once.
				if at := m.used[name]; len(at) == 0 || at[len(at)-1] != use {
					m.used[name] = append(at, use)
				}
			}
		}
	}
	for _, tile := range m.made.Tiles {
		add(Use{InTile, tile.ID, tile.Title}, usedIn(tile)...)
	}
	theirs := kernelread.Replacing(m.records.Data.Molecules)
	for _, flow := range flows {
		formulas := []string{flow.Condition}
		for _, action := range flow.Actions {
			formulas = append(formulas, action.ResolveCondition)
			formulas = append(formulas, inBraces(action.Title, action.Notes, action.Message, action.Prompt)...)
		}
		for i, formula := range formulas {
			formulas[i] = kernelread.Follow(theirs, formula)
		}
		add(Use{InWorkflow, flow.ID, flow.Name}, formulas...)
	}
	for _, page := range m.made.Pages {
		add(Use{InPage, page.ID, page.Name}, inBraces(page.Opening)...)
	}
	for _, name := range m.byTitle() {
		if own, ok := m.own[name]; ok {
			add(Use{InFigure, name, own.Title}, own.Formula)
		}
	}
	return m.used, nil
}

// inBraces returns the formulas in texts.
func inBraces(texts ...string) []string {
	var out []string
	for _, text := range texts {
		for _, piece := range tiles.Pieces(text) {
			if piece.Formula {
				out = append(out, piece.Text)
			}
		}
	}
	return out
}

// usedIn returns the formulas of a tile, with nothing but figures in them: a name that means another
// step of the tile is no figure.
func usedIn(t tiles.Tile) []string {
	steps := t.Steps
	t.Steps = nil
	out := t.Formulas()
	for i, step := range steps {
		for _, formula := range (tiles.Tile{Steps: []tiles.Step{step}}).Formulas() {
			for _, name := range names(formula) {
				if !slices.ContainsFunc(steps, func(s tiles.Step) bool { return s.Name == name && s.ID != steps[i].ID }) {
					out = append(out, name)
				}
			}
		}
	}
	return out
}
