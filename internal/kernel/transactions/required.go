// SPDX-License-Identifier: MIT

package transactions

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Every payment has a category (#305). Whoever adds or changes one here chooses it, unless it is sure where
// the payment belongs. What arrives without one is kept and waits in the review: a payment from a file, from
// another device or from a workflow is never lost over it. Transfers between own accounts and corrections of
// a balance have none.

// required refuses a payment that a person adds without a category.
func (b *books) required(ctx context.Context, t domain.Transaction) error {
	if byPerson(ctx) && b.unfiled(t) {
		return problem("category", ProblemCategory)
	}
	return nil
}

// byPerson reports whether a person runs a command, and not a file, the assistant, a workflow or a rule.
func byPerson(ctx context.Context) bool {
	_, through := kernel.CauseOf(ctx)
	return !through
}
