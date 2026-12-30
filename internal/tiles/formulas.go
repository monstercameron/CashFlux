// SPDX-License-Identifier: MIT

package tiles

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/figures"
)

// Piece is a part of a text with formulas in double braces: words, or a formula.
type Piece struct {
	Text    string
	Formula bool
}

// Pieces splits a text like "for {{days_left}} more days". Braces that are never closed are words.
func Pieces(text string) []Piece {
	var out []Piece
	words := func(s string) {
		if s != "" {
			out = append(out, Piece{Text: s})
		}
	}
	for {
		before, rest, opened := strings.Cut(text, "{{")
		formula, after, closed := strings.Cut(rest, "}}")
		if !opened || !closed {
			words(text)
			return out
		}
		words(before)
		out = append(out, Piece{Text: strings.TrimSpace(formula), Formula: true})
		text = after
	}
}

// JoinPieces is the text of pieces.
func JoinPieces(pieces []Piece) string {
	var b strings.Builder
	for _, piece := range pieces {
		if piece.Formula {
			b.WriteString("{{" + piece.Text + "}}")
			continue
		}
		b.WriteString(piece.Text)
	}
	return b.String()
}

// EachFormula calls change with every formula in the tile, and puts what it returns in its place.
func (t Tile) EachFormula(change func(formula string) string) Tile {
	inText := func(text string) string { return eachIn(text, change) }
	whole := func(formula string) string {
		if strings.TrimSpace(formula) == "" {
			return formula
		}
		return change(formula)
	}
	inLine := func(line Line) Line {
		line.Formula, line.Target, line.Below = whole(line.Formula), whole(line.Target), inText(line.Below)
		return line
	}
	t.Lines = append([]Line(nil), t.Lines...)
	for i, line := range t.Lines {
		t.Lines[i] = inLine(line)
	}
	t.Chart.Formula, t.Text = whole(t.Chart.Formula), inText(t.Text)
	t.Steps = append([]Step(nil), t.Steps...)
	for i, step := range t.Steps {
		t.Steps[i].Formula, t.Steps[i].Line, t.Steps[i].Chart.Formula = whole(step.Formula), inLine(step.Line), whole(step.Chart.Formula)
	}
	return t
}

// Formulas returns every formula in the tile.
func (t Tile) Formulas() []string {
	var out []string
	t.EachFormula(func(formula string) string {
		out = append(out, formula)
		return formula
	})
	return out
}

// formulaFields hold a formula, whatever record they are in, and every other text can have one between double braces.
var formulaFields = []string{"expr", "formula", "condition", "resolvecondition", "amountformula", "weightformula", "target"}

// RenameIn puts other names in every formula of a record as it is stored: a tile, a page, a figure, a workflow, a budget or
// a to-do of this version or an earlier one. value is what encoding/json makes of the record.
func RenameIn(value any, to func(name string) string) {
	switch v := value.(type) {
	case []any:
		for i, each := range v {
			if s, ok := each.(string); ok {
				v[i] = RenameText(s, to)
				continue
			}
			RenameIn(each, to)
		}
	case map[string]any:
		for name, each := range v {
			s, ok := each.(string)
			switch {
			case !ok:
				RenameIn(each, to)
			case slices.Contains(formulaFields, strings.ToLower(name)):
				v[name] = figures.Rename(s, to)
			default:
				v[name] = RenameText(s, to)
			}
		}
	}
}

// RenameText puts other names in the formulas between double braces of a text.
func RenameText(s string, to func(string) string) string {
	return eachIn(s, func(formula string) string { return figures.Rename(formula, to) })
}

// eachIn calls change with every formula in a text, and leaves everything else as it was typed.
func eachIn(text string, change func(formula string) string) string {
	var b strings.Builder
	for {
		before, rest, opened := strings.Cut(text, "{{")
		formula, after, closed := strings.Cut(rest, "}}")
		if !opened || !closed {
			b.WriteString(text)
			return b.String()
		}
		typed := strings.TrimSpace(formula)
		b.WriteString(before + "{{" + strings.Replace(formula, typed, change(typed), 1) + "}}")
		text = after
	}
}
