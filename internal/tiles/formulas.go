// SPDX-License-Identifier: MIT

package tiles

import "strings"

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
	inText := func(text string) string {
		if !strings.Contains(text, "{{") {
			return text
		}
		pieces := Pieces(text)
		for i, piece := range pieces {
			if piece.Formula {
				pieces[i].Text = change(piece.Text)
			}
		}
		return JoinPieces(pieces)
	}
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
