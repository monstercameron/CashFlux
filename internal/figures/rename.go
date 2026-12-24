// SPDX-License-Identifier: MIT

package figures

import (
	"strings"

	"github.com/monstercameron/CashFlux/internal/formula"
)

// Rename puts other names in a formula and leaves everything else as it was typed. A formula that
// cannot be read stays as it is.
func Rename(source string, to func(name string) string) string {
	tokens, err := formula.Tokenize(source)
	if err != nil {
		return source
	}
	var b strings.Builder
	done := 0
	for i, token := range tokens {
		// A name before a bracket is a function.
		if token.Kind != formula.TIdent || tokens[i+1].Kind == formula.TLParen {
			continue
		}
		b.WriteString(source[done:token.Pos])
		b.WriteString(to(token.Text))
		done = token.Pos + len(token.Text)
	}
	b.WriteString(source[done:])
	return b.String()
}
