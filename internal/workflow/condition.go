// SPDX-License-Identifier: MIT

package workflow

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/formula"
)

// Comparison is how a Clause compares.
type Comparison string

// The comparisons a clause can make.
const (
	Over     Comparison = ">"
	AtLeast  Comparison = ">="
	Under    Comparison = "<"
	AtMost   Comparison = "<="
	Equals   Comparison = "=="
	Differs  Comparison = "!="
	Contains Comparison = "contains"
)

// Clause is a condition that says one simple thing about one variable, so that it can be put in
// plain words.
type Clause struct {
	Variable string
	Compare  Comparison
	Value    string
}

// SimpleClause takes a condition apart. It reports false for anything longer or less clear than a
// single comparison, which has to be shown as it was typed.
func SimpleClause(condition string) (Clause, bool) {
	c := strings.TrimSpace(condition)
	if inner, ok := strings.CutPrefix(c, "contains("); ok {
		inner, ok = strings.CutSuffix(inner, ")")
		variable, value, two := strings.Cut(inner, ",")
		variable, value = strings.TrimSpace(variable), unquote(value)
		if !ok || !two || !isName(variable) || value == "" || strings.ContainsAny(value, `"'(),`) {
			return Clause{}, false
		}
		return Clause{variable, Contains, value}, true
	}
	at := strings.IndexAny(c, "<>=!")
	if at <= 0 {
		return Clause{}, false
	}
	for _, compare := range []Comparison{AtLeast, AtMost, Equals, Differs, Over, Under} {
		rest, ok := strings.CutPrefix(c[at:], string(compare))
		if !ok {
			continue
		}
		variable, value := strings.TrimSpace(c[:at]), strings.TrimSpace(rest)
		if !isName(variable) || strings.ContainsAny(value, "<>=&|(),") {
			return Clause{}, false
		}
		if value = unquote(value); value == "" {
			return Clause{}, false
		}
		return Clause{variable, compare, value}, true
	}
	return Clause{}, false
}

func unquote(s string) string { return strings.Trim(strings.TrimSpace(s), `"'`) }

func isName(s string) bool {
	if s == "" || s[0] >= '0' && s[0] <= '9' {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool {
		return r != '_' && (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
}

// Variables returns the names that a workflow's condition and texts refer to. A formula that
// cannot be read refers to nothing.
func Variables(w Workflow) []string {
	names, _ := formula.References(w.Condition)
	for _, action := range w.Actions {
		for _, text := range []string{action.Title, action.Notes, action.Message, action.Prompt} {
			for _, expr := range templates(text) {
				more, _ := formula.References(expr)
				names = append(names, more...)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// Missing returns the first figure in the texts of an action that has no value in a context, or "".
func Missing(action Action, ctx Context) string {
	for _, text := range []string{action.Title, action.Notes, action.Message, action.Prompt} {
		for _, expr := range templates(text) {
			if _, written := ctx.Amounts[expr]; written {
				continue // Expand writes it as it is, in its own currency
			}
			names, _ := formula.References(expr)
			for _, name := range names {
				_, number := ctx.Vars[name]
				_, words := ctx.Strs[name]
				if !number && !words {
					return name
				}
			}
		}
	}
	return ""
}

// templates returns the formulas between {{ and }} in a text.
func templates(text string) []string {
	var out []string
	for {
		_, rest, ok := strings.Cut(text, "{{")
		if !ok {
			return out
		}
		expr, after, ok := strings.Cut(rest, "}}")
		if !ok {
			return out
		}
		out, text = append(out, strings.TrimSpace(expr)), after
	}
}

// ChangeTransaction makes the change an effect asks for to the transaction it is about, and reports
// whether anything changed. A transaction that somebody already confirmed is not flagged for review.
func ChangeTransaction(t domain.Transaction, e Effect) (domain.Transaction, bool) {
	switch e.Kind {
	case ActionSetCategory:
		if t.CategoryID == e.CategoryID {
			return t, false
		}
		t.CategoryID = e.CategoryID
	case ActionAddTag, ActionFlagReview:
		tag := strings.TrimSpace(e.Tag)
		if tag == "" || slices.Contains(t.Tags, tag) || e.Kind == ActionFlagReview && t.Reviewed {
			return t, false
		}
		t.Tags = append(slices.Clone(t.Tags), tag)
	default:
		return t, false
	}
	return t, true
}
