// SPDX-License-Identifier: MIT

package activity

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// RuleBooks is the start of the code of what would not add up after an Undo. The integrity.Check follows. The
// first argument is the name of the record that it is about.
const RuleBooks = "activity.rule."

// tiesOut is the rule that the books add up on a day. It is asked before an Undo, with kernel.Reversal.Keep.
func tiesOut(today time.Time) func(kernel.Reader, kernel.Touched) ([]kernel.Breach, error) {
	return func(r kernel.Reader, _ kernel.Touched) ([]kernel.Breach, error) {
		in, err := kernelread.Books(r, today)
		if err != nil {
			return nil, err
		}
		var out []kernel.Breach
		b := books{Input: in}
		for _, finding := range integrity.Run(in) {
			// A statement that has to be matched again is said in the plan, and is no reason to refuse.
			if finding.Severity == integrity.SevWarning && finding.Check != integrity.CheckReconcileDrift {
				out = append(out, b.breach(finding))
			}
		}
		return out, nil
	}
}

// books are the records that findings are about.
type books struct {
	integrity.Input
	rows map[string]domain.Transaction // the transactions by id, once a finding asks
}

func (b *books) row(id string) (domain.Transaction, bool) {
	if b.rows == nil {
		b.rows = make(map[string]domain.Transaction, len(b.Transactions))
		for _, t := range b.Transactions {
			b.rows[t.ID] = t
		}
	}
	t, ok := b.rows[id]
	return t, ok
}

// breach says what is wrong with what. Same leaves out the amounts: a finding is the same when they differ.
func (b *books) breach(f integrity.Finding) kernel.Breach {
	args := []any{f.Name}
	switch f.Check {
	case integrity.CheckCategoryDirection:
		args = append(args, b.incomeOf(f.EntityID))
	case integrity.CheckNetWorth, integrity.CheckReserved:
		args = nil // they are about no record that has a name
	case integrity.CheckPaidTwice:
		if at := strings.LastIndex(f.EntityID, "|"); at >= 0 {
			if due, err := dateutil.ParseDate(f.EntityID[at+1:]); err == nil {
				args = append(args, due)
			}
		}
	}
	return kernel.Breach{
		Problem: kernel.Problem{Code: RuleBooks + string(f.Check), Args: args},
		Records: b.about(f),
		Same:    fmt.Sprintf("%s %s %v", f.EntityType, f.EntityID, f.Records),
	}
}

// incomeOf returns the name of the category for income that a payment is in.
func (b *books) incomeOf(transactionID string) string {
	names := b.categoriesOf(transactionID)
	for _, c := range b.Categories {
		if c.Kind == domain.KindIncome && slices.Contains(names, c.ID) {
			return c.Name
		}
	}
	return ""
}

func (b *books) categoriesOf(transactionID string) []string {
	t, _ := b.row(transactionID)
	out := []string{t.CategoryID}
	for _, split := range t.Splits {
		out = append(out, split.CategoryID)
	}
	return slices.DeleteFunc(out, func(id string) bool { return id == "" })
}

// about returns the records of a finding: whatever has one of its ids, the categories that decide whether a payment
// is right, and the matches that say what a payment is for.
func (b *books) about(f integrity.Finding) []kernel.RecordRef {
	var out []kernel.RecordRef
	for _, id := range f.Records {
		if _, ok := b.row(id); ok {
			out = append(out, kernel.RefOf(kernel.Transactions, id))
		}
		out = add(out, kernel.Accounts.Table(), b.Accounts, id, func(a domain.Account) string { return a.ID })
		out = add(out, kernel.Budgets.Table(), b.Budgets, id, func(budget domain.Budget) string { return budget.ID })
		out = add(out, kernel.Goals.Table(), b.Goals, id, func(g domain.Goal) string { return g.ID })
	}
	switch f.Check {
	case integrity.CheckCategoryDirection, integrity.CheckMoneyBackCategory:
		for _, id := range b.categoriesOf(f.EntityID) {
			out = append(out, kernel.RefOf(kernel.Categories, id))
		}
	case integrity.CheckPaidTwice, integrity.CheckPaysTwoDates:
		for _, link := range b.Links {
			item, due, ok := link.OccurrenceRef()
			if ok && slices.Contains(f.Records, domain.OccurrenceKey(item, dateutil.CalendarDayUTC(due))) && slices.ContainsFunc(link.TxnIDs, func(id string) bool { return slices.Contains(f.Records, id) }) {
				out = append(out, kernel.RefOf(kernel.TxnLinks, link.ID))
			}
		}
	}
	return out
}

func add[T any](refs []kernel.RecordRef, table string, all []T, id string, idOf func(T) string) []kernel.RecordRef {
	if slices.ContainsFunc(all, func(one T) bool { return idOf(one) == id }) {
		return append(refs, kernel.RecordRef{Table: table, ID: id})
	}
	return refs
}
