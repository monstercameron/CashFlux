// SPDX-License-Identifier: MIT

package assistant

import "github.com/monstercameron/CashFlux/internal/kernel"

// Promise is something a person can rely on about what leaves the device. Both parts are copy keys with
// their arguments.
type Promise struct{ Title, Text kernel.Notice }

// Promises says to whom the assistant sends, when, what goes along, and what never does, in the order to
// read it in. Every page that explains it shows these, so that no two of them say something else. It is
// about the assistant, and not about files that are read or about buttons of other pages. Whoever changes
// compose, clean or Send changes the words too.
func Promises() []Promise {
	promise := func(about string, args ...any) Promise {
		return Promise{Title: kernel.Notice{Code: "assistant.promise." + about + ".title"}, Text: kernel.Notice{Code: "assistant.promise." + about, Args: args}}
	}
	return []Promise{
		promise("whom"), promise("when"), promise("always", sentTurns, sentMonths), promise("detail", sentPayments), promise("never", hiddenDigits), promise("typed", hiddenDigits),
	}
}
