// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// sourceOf is where a transaction comes from that a command writes. The kernel knows what started the
// command, so a draft neither says it nor can say something else. It is empty for what has no source of
// its own, such as a workflow.
func sourceOf(ctx context.Context) domain.TxnSource {
	cause, ok := kernel.CauseOf(ctx)
	switch {
	case !ok:
		return domain.TxnSourceManual
	case cause.Kind == kernel.CauseAssistant:
		return domain.TxnSourceAssistant
	case cause.Kind == kernel.CauseImport:
		return domain.TxnSourceImported
	}
	return ""
}

// agreedBy names the member who agreed to what the assistant added, as far as the history goes back.
func (b *books) agreedBy(t domain.Transaction) (string, error) {
	if t.Source != domain.TxnSourceAssistant {
		return "", nil
	}
	history, err := kernel.List(b.r, kernel.History)
	if err != nil {
		return "", err
	}
	name := ""
	for _, entry := range history {
		if entry.Cause != string(kernel.CauseAssistant) {
			continue
		}
		for _, change := range entry.Changes {
			if change.Table == kernel.Transactions.Table() && change.ID == t.ID && change.Added() {
				name = cmp.Or(b.member[entry.MemberID].Name, entry.MemberName)
			}
		}
	}
	return name, nil
}
