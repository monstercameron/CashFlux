// SPDX-License-Identifier: MIT

package workflow

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/formula"
)

// ConditionNames returns every string literal compared with variable via == or != in condition.
// Calls such as contains(...) and comparisons with other variables are ignored.
func ConditionNames(condition, variable string) []string {
	toks, err := formula.Tokenize(condition)
	if err != nil {
		return nil
	}
	var out []string
	visitConditionNames(toks, variable, func(tok formula.Token) {
		if tok.Text != "" {
			out = append(out, tok.Text)
		}
	})
	return out
}

// RenameCondition replaces string literals compared with variable via == or != from oldName to newName.
// It returns condition unchanged when newName contains a quote, because formula strings have no escaping.
func RenameCondition(condition, variable, oldName, newName string) (string, bool) {
	if oldName == "" || newName == "" || oldName == newName || strings.Contains(newName, `"`) {
		return condition, false
	}
	toks, err := formula.Tokenize(condition)
	if err != nil {
		return condition, false
	}
	var hits []formula.Token
	visitConditionNames(toks, variable, func(tok formula.Token) {
		if tok.Text == oldName {
			hits = append(hits, tok)
		}
	})
	if len(hits) == 0 {
		return condition, false
	}
	out := condition
	for i := len(hits) - 1; i >= 0; i-- {
		tok := hits[i]
		start := tok.Pos + 1
		end := start + len(tok.Text)
		out = out[:start] + newName + out[end:]
	}
	return out, true
}

func visitConditionNames(toks []formula.Token, variable string, fn func(formula.Token)) {
	for i := 0; i+2 < len(toks); i++ {
		a, op, b := toks[i], toks[i+1], toks[i+2]
		if op.Kind != formula.TOp || (op.Text != "==" && op.Text != "!=") {
			continue
		}
		switch {
		case a.Kind == formula.TIdent && a.Text == variable && b.Kind == formula.TString:
			fn(b)
		case a.Kind == formula.TString && b.Kind == formula.TIdent && b.Text == variable:
			fn(a)
		}
	}
}
