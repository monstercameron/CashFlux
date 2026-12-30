// SPDX-License-Identifier: MIT

package kernelread

import (
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// OwnFigure is a figure the household made. Old is true for one that is still stored the way earlier
// versions did: as the saved formula FormulaID, or as the definition named Stored.
type OwnFigure struct {
	domain.Molecule
	Old               bool
	Stored, FormulaID string
}

// yours is what the name of a household's own version of a built-in figure ends with.
const yours = "_yours"

// Renamed returns the built-in figures that a household has ever defined differently, each with the
// name its own version has now. In a tile from before that version had a name of its own, the
// built-in name means it.
func Renamed(stored []domain.Molecule) map[string]string {
	out := Replacing(stored)
	for _, m := range stored {
		if _, again := out[m.Replaced]; m.Replaced != "" && !again {
			out[m.Replaced] = m.Name
		}
	}
	return out
}

// Replacing returns the same for the versions that are still stored under the built-in name. While
// they are, that name also means them in conditions.
func Replacing(stored []domain.Molecule) map[string]string {
	// The month became a figure of CashFlux later than the others.
	standard := map[string]bool{figures.ThisMonth: true}
	for _, m := range engineenv.DefaultMolecules() {
		standard[m.Name] = true
	}
	taken := map[string]bool{}
	for _, m := range stored {
		taken[m.Name] = true
	}
	out := map[string]string{}
	for _, m := range stored {
		if standard[m.Name] {
			out[m.Name] = free(m.Name+yours, func(name string) bool { return taken[name] })
		}
	}
	return out
}

// OwnFigures returns the figures a household made, by name: those with a formula of their own, its
// versions of built-in figures under names of their own, and the formulas it saved. Their formulas are as they are stored:
// see figures.Calls.
func OwnFigures(r kernel.Reader, builtIn map[string]figures.About) ([]OwnFigure, error) {
	stored, err := kernel.List(r, kernel.Molecules)
	if err != nil {
		return nil, err
	}
	formulas, err := kernel.List(r, kernel.Formulas)
	if err != nil {
		return nil, err
	}
	renamed := Renamed(stored)
	taken := map[string]bool{}
	for _, m := range stored {
		taken[m.Name] = true
	}
	inUse := func(name string) bool { return taken[name] || builtIn[name].Name != "" }
	var out []OwnFigure
	for _, m := range stored {
		was, old := m.Name, m.Title == ""
		if old {
			m.Formula = Follow(renamed, m.Formula)
		}
		if now, ok := renamed[m.Name]; ok {
			m.Replaced, m.Name = m.Name, now
			// Its own formula could never use itself: there the name meant the built-in one.
			m.Formula = figures.Rename(m.Formula, func(name string) string {
				if name == now {
					return m.Replaced
				}
				return name
			})
		} else if builtIn[m.Name].Name != "" {
			// The engine never let such a one count, so what names it means the built-in one.
			m.Name = free(m.Name+yours, inUse)
		}
		taken[m.Name] = true
		if m.Title == "" {
			m.Title = inWords(strings.TrimSuffix(m.Name, yours))
			if m.Replaced != "" {
				m.Title += " (yours)"
			}
		}
		out = append(out, OwnFigure{Molecule: m, Old: old || was != m.Name, Stored: was})
	}
	for _, f := range formulas {
		title := strings.TrimSpace(f.Name)
		name := FigureName(title, inUse)
		taken[name] = true
		out = append(out, OwnFigure{Old: true, FormulaID: f.ID, Molecule: domain.Molecule{Name: name, Title: title, Formula: Follow(renamed, f.Expr)}})
	}
	slices.SortFunc(out, func(a, b OwnFigure) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// ShownAs returns what kind of number a formula gives, when it is one figure: of the household's own, by
// name in own, or one of CashFlux. It is one of the kinds in figures, or empty for a plain number and
// for a longer formula.
func ShownAs(own map[string]OwnFigure, builtIn map[string]figures.About, formula string) string {
	name := strings.TrimSpace(formula)
	if figure, ok := own[name]; ok {
		return figure.Shown
	}
	return builtIn[name].Shown
}

// IsPercent reports whether a formula is one figure that is a percentage.
func IsPercent(own map[string]OwnFigure, builtIn map[string]figures.About, formula string) bool {
	return ShownAs(own, builtIn, formula) == figures.AsPercent
}

// Follow puts the new names of a household's own versions in a formula from before.
func Follow(renamed map[string]string, formula string) string {
	if len(renamed) == 0 {
		return formula
	}
	return figures.Rename(formula, func(name string) string {
		if now, ok := renamed[name]; ok {
			return now
		}
		return name
	})
}

// FigureName makes a name for formulas from a title: small letters, digits and underscores, a letter
// first, and one that is not in use.
func FigureName(title string, inUse func(name string) bool) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "_"):
			b.WriteByte('_')
		}
	}
	name := strings.TrimRight(b.String(), "_")
	if name == "" || name[0] <= '9' {
		name = strings.TrimRight("figure_"+name, "_")
	}
	return free(name, inUse)
}

// free returns a name, with a number at the end when it is in use.
func free(name string, inUse func(name string) bool) string {
	out := name
	for n := 2; inUse(out); n++ {
		out = name + "_" + strconv.Itoa(n)
	}
	return out
}

// inWords is a title for a figure that only had a name for formulas.
func inWords(name string) string {
	words := strings.TrimSpace(strings.ReplaceAll(name, "_", " "))
	if words == "" {
		return name
	}
	return strings.ToUpper(words[:1]) + words[1:]
}
