// SPDX-License-Identifier: MIT

// Package billmatches takes payments off the due dates that they were matched to, in one way for every page
// and area that offers it.
package billmatches

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

const (
	// ProblemNone refuses to take apart what is not matched.
	ProblemNone = "recurring.problem.matched"
	// NoticeSeveral says that a payment was taken off more than one due date. Args: how many.
	NoticeSeveral = "recurring.notice.unmatched"
)

// Match says which matches of a payment are meant.
type Match struct {
	TransactionID string
	// ItemID is the bill. Without it, those of every bill are meant.
	ItemID string
	// Due is the day that names the due date, as in dues.Due.Named. Without it, every due date is meant.
	Due time.Time
}

// TakeApart says that a payment is not the one of the due dates that m means: with a day of that one only, and
// without a day of all of them, which the receipt then counts. They are not matched a second time.
func TakeApart(tx *kernel.Tx, m Match) error {
	links, err := kernel.List(tx, kernel.TxnLinks)
	if err != nil {
		return err
	}
	refused, _, err := kernel.Value(tx, kernel.Values, billmatch.RefusedKey)
	if err != nil {
		return err
	}
	count := 0
	for _, link := range links {
		itemID, due, ok := link.OccurrenceRef()
		if !ok || !link.HasTxn(m.TransactionID) || !m.means(itemID, due) {
			continue
		}
		if refused, err = billmatch.Refuse(refused, itemID, due, m.TransactionID); err != nil {
			return err
		}
		if _, err := kernel.Delete(tx, kernel.TxnLinks, link.ID); err != nil {
			return err
		}
		count++
	}
	switch count {
	case 0:
		var problems kernel.Problems
		problems.Add("transaction", ProblemNone)
		return problems.Err()
	case 1:
	default:
		tx.Notify(NoticeSeveral, count)
	}
	return kernel.SetValue(tx, kernel.Values, billmatch.RefusedKey, refused)
}

func (m Match) means(itemID string, due time.Time) bool {
	return (m.ItemID == "" || m.ItemID == itemID) && (m.Due.IsZero() || billmatch.Key(itemID, m.Due) == billmatch.Key(itemID, due))
}
