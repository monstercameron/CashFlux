// SPDX-License-Identifier: MIT

package kernel

import (
	"cmp"
	"maps"
	"slices"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// link says that records of one kind point to records of another by id.
type link struct {
	from, to string
	decode   func(raw []byte) (any, error)
	// ids are what a decoded record points to. Some may be empty.
	ids func(value any) []string
	// stays is set when a command removes the record and leaves the name of it on purpose, so that an Undo may
	// put that back.
	stays bool
	// pointing returns the records that point to one of the wanted, with what they point to.
	pointing func(r Reader, wanted map[string]bool) (map[string]string, error)
}

func linked[T, U any](from Collection[T], to Collection[U], ids func(T) []string) link {
	return link{
		from: from.table, to: to.table,
		decode: func(raw []byte) (any, error) { return decode[T](from.table, "", raw) },
		ids:    func(value any) []string { return ids(value.(T)) },
		pointing: func(r Reader, wanted map[string]bool) (map[string]string, error) {
			values, err := List(r, from)
			if err != nil {
				return nil, err
			}
			out := make(map[string]string)
			for _, value := range values {
				for _, id := range ids(value) {
					if wanted[id] {
						out[from.id(value)] = id
					}
				}
			}
			return out, nil
		},
	}
}

// staying marks a link whose name a command leaves behind on purpose.
func staying(l link) link {
	l.stays = true
	return l
}

// links are the places where a record points to another one that has to exist. Undoing never leaves
// one of them pointing to nothing. A new field that holds an id belongs here, or in the list of the
// test that finds it.
var links = []link{
	linked(Accounts, Members, func(v domain.Account) []string {
		return append(owner(v.OwnerID), slices.Collect(maps.Keys(v.OwnershipShares))...)
	}),
	linked(Accounts, Institutions, func(v domain.Account) []string { return []string{v.InstitutionID} }),
	linked(Accounts, Artifacts, func(v domain.Account) []string {
		return each(v.DocRefs, func(d domain.AccountDocRef) []string { return []string{d.ArtifactID} })
	}),
	linked(AccountGroups, Accounts, func(v domain.AccountGroup) []string { return v.AccountIDs }),
	linked(BalanceSnapshots, Accounts, func(v domain.BalanceSnapshot) []string { return []string{v.AccountID} }),
	linked(Categories, Categories, func(v domain.Category) []string { return []string{v.ParentID} }),
	linked(Transactions, Accounts, func(v domain.Transaction) []string {
		return []string{v.AccountID, v.TransferAccountID, v.BillAccountID}
	}),
	linked(Transactions, Categories, func(v domain.Transaction) []string {
		return append(each(v.Splits, func(s domain.CategorySplit) []string { return []string{s.CategoryID} }), v.CategoryID)
	}),
	linked(Transactions, Members, func(v domain.Transaction) []string {
		return append(each(v.Splits, func(s domain.CategorySplit) []string { return owner(s.MemberID) }), append(owner(v.MemberID), each(v.MemberIDs, owner)...)...)
	}),
	linked(Transactions, Goals, func(v domain.Transaction) []string { return []string{v.GoalID} }),
	linked(Transactions, Artifacts, func(v domain.Transaction) []string {
		return each(v.Attachments, func(a domain.AttachmentRef) []string { return []string{a.ArtifactID} })
	}),
	linked(TxnLinks, Transactions, func(v domain.TxnLink) []string { return v.TxnIDs }),
	linked(TxnLinks, Recurring, func(v domain.TxnLink) []string { return []string{v.RecurringID} }),
	linked(TxnLinks, Events, func(v domain.TxnLink) []string { return []string{v.EventID} }),
	linked(Rules, Categories, func(v rules.Rule) []string { return []string{v.SetCategoryID} }),
	linked(Rules, Accounts, func(v rules.Rule) []string { return []string{v.SetBillAccountID} }),
	linked(Rules, Members, func(v rules.Rule) []string { return owner(v.SetMemberID) }),
	linked(Documents, Accounts, func(v domain.Document) []string { return []string{v.AccountID} }),
	linked(Documents, Members, func(v domain.Document) []string { return owner(v.MemberID) }),
	linked(Recurring, Accounts, func(v domain.Recurring) []string { return []string{v.AccountID, v.PaysAccountID} }),
	staying(linked(Recurring, Categories, func(v domain.Recurring) []string { return []string{v.CategoryID} })),                      // removed bills keep a deleted category
	staying(linked(Cancellations, Recurring, func(v domain.SubscriptionCancellation) []string { return []string{v.ItemID} })),        // cancellations may outlive a removed schedule
	staying(linked(Budgets, Categories, func(v domain.Budget) []string { return append([]string{v.CategoryID}, v.CategoryIDs...) })), // ended budgets keep a deleted category
	linked(Budgets, Members, func(v domain.Budget) []string { return owner(v.OwnerID) }),
	linked(Budgets, Goals, func(v domain.Budget) []string { return []string{v.LinkedGoalID} }),
	linked(Budgets, Budgets, func(v domain.Budget) []string {
		if v.RecurringCover == nil {
			return nil
		}
		return each(v.RecurringCover.Sources, func(s domain.CoverShare) []string { return []string{s.BudgetID} })
	}),
	linked(Goals, Accounts, func(v domain.Goal) []string {
		return append(each(v.Allocations, func(a domain.GoalAllocation) []string { return []string{a.AccountID} }), append([]string{v.AccountID}, v.AccountIDs...)...)
	}),
	linked(Goals, Budgets, func(v domain.Goal) []string { return v.BudgetIDs }),
	linked(Goals, Categories, func(v domain.Goal) []string { return []string{v.CategoryID} }),
	linked(Goals, Members, func(v domain.Goal) []string {
		return append(owner(v.OwnerID), slices.Collect(maps.Keys(v.Pledges))...)
	}),
	linked(Goals, Artifacts, func(v domain.Goal) []string { return []string{v.GoalImageArtifactID} }),
	linked(Goals, Transactions, func(v domain.Goal) []string {
		return append(each(v.Contributions, func(c domain.GoalContribution) []string { return []string{c.TxnID} }),
			append(each(v.Spent, func(s domain.GoalSpending) []string { return []string{s.TransactionID} }),
				each(v.Moves, func(m domain.GoalMove) []string { return []string{m.TransactionID} })...)...)
	}),
	linked(Earmarks, Accounts, func(v domain.Earmark) []string { return []string{v.DestinationID, v.FromID} }),
	linked(SweepRules, Accounts, func(v domain.SweepRule) []string { return []string{v.SourceAccountID, v.DestAccountID} }),
	linked(DebtPayments, Accounts, func(v domain.DebtPaymentLink) []string { return []string{v.DebtAccountID} }),
	linked(DebtPayments, Transactions, func(v domain.DebtPaymentLink) []string { return v.TransactionIDs }),
	linked(DebtPayeeRules, Accounts, func(v domain.DebtPayeeRule) []string { return []string{v.DebtAccountID, v.SourceAccountID} }),
	linked(Holdings, Accounts, func(v domain.Holding) []string { return []string{v.AccountID} }),
	linked(RealizedSales, Accounts, func(v domain.RealizedSale) []string { return []string{v.AccountID} }),
	staying(linked(SharedExpenses, Members, func(v domain.SharedExpense) []string {
		return append(each(v.Shares, func(s domain.SharedExpenseShare) []string { return owner(s.MemberID) }), v.PayerID)
	})), // the costs of a person who has left still say who it was
	linked(SharedExpenses, Transactions, func(v domain.SharedExpense) []string { return []string{v.TransactionID} }),
	staying(linked(Settlements, Members, func(v domain.Settlement) []string { return []string{v.FromID, v.ToID} })),
	linked(Tasks, Tasks, func(v domain.Task) []string { return []string{v.ParentID} }),
	linked(Tasks, Members, func(v domain.Task) []string { return owner(v.MemberID) }),
	linked(Tasks, Accounts, about(domain.RelatedAccount)),
	linked(Tasks, Budgets, about(domain.RelatedBudget)),
	linked(Tasks, Goals, about(domain.RelatedGoal)),
	linked(Tasks, Transactions, about(domain.RelatedTransaction)),
	linked(Workflows, Categories, func(v workflow.Workflow) []string {
		return each(v.Actions, func(a workflow.Action) []string { return []string{a.CategoryID} })
	}),
	linked(Workflows, Accounts, func(v workflow.Workflow) []string {
		return each(v.Actions, func(a workflow.Action) []string { return []string{a.TransferFromAccountID, a.TransferToAccountID} })
	}),
}

// Naming lists what can name a record of a table: the tables of records that point to one, and the named values, each as
// its table and its name. An area that has to know every one of them compares its own list with this one in a test.
func Naming(table string) []string {
	var out []string
	for _, l := range links {
		if l.to == table {
			out = append(out, l.from)
		}
	}
	for _, n := range namedValues {
		if n.rest == table || n.has(table) {
			out = append(out, n.space.table+"/"+n.name)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// owner returns the member an id belongs to, and nobody for what is shared by the household.
func owner(id string) []string {
	if id == domain.GroupOwnerID {
		return nil
	}
	return []string{id}
}

// about returns what a to-do is about when it is a record of one kind.
func about(kind domain.RelatedType) func(domain.Task) []string {
	return func(v domain.Task) []string {
		if v.RelatedType != kind {
			return nil
		}
		return []string{v.RelatedID}
	}
}

func each[T any](values []T, ids func(T) []string) []string {
	var out []string
	for _, value := range values {
		out = append(out, ids(value)...)
	}
	return out
}

// loose is a record that points to one that is not there.
type loose struct {
	table, id string
	to        recordKey
	// absent says that the record it points to was not there to begin with, so it is not gone
	// because of the transaction.
	absent bool
}

// loosened returns the records that point to nothing after what tx has staged. Those that did so
// before and are not staged are left out, and names that a command had left behind on purpose, when an Undo only
// puts that back.
func loosened(tx *Tx) ([]loose, error) {
	gone := make(map[string]map[string]bool)
	for _, s := range tx.order {
		if s.after == nil && s.before != nil {
			if gone[s.table] == nil {
				gone[s.table] = make(map[string]bool)
			}
			gone[s.table][s.id] = true
		}
	}
	var out []loose
	for _, l := range links {
		if len(gone[l.to]) == 0 {
			continue
		}
		found, err := l.pointing(tx, gone[l.to])
		if err != nil {
			return nil, err
		}
		for _, id := range slices.Sorted(maps.Keys(found)) {
			out = append(out, loose{table: l.from, id: id, to: recordKey{l.to, found[id]}})
		}
	}
	missing, err := pointless(tx, gone)
	if err != nil {
		return nil, err
	}
	var failed error
	out = slices.DeleteFunc(append(out, missing...), func(l loose) bool {
		left, err := leftBehind(tx, l)
		failed = cmp.Or(failed, err)
		return left
	})
	return out, failed
}

// leftBehind reports whether an Undo puts a name back that led nowhere before the change that it takes back:
// what it names had been removed by then, and nothing has changed one of the two since.
func leftBehind(tx *Tx, l loose) (bool, error) {
	if !slices.ContainsFunc(links, func(of link) bool { return of.stays && of.from == l.table && of.to == l.to.table }) {
		return false, nil
	}
	stood, err := tx.PutsBack(RecordRef{l.table, l.id}, RecordRef{l.to.table, l.to.id})
	if err != nil || !stood {
		return false, err
	}
	entries, err := List(tx, History)
	if err != nil {
		return false, err
	}
	oldest, ok := oldestOf(entries, tx.undoes)
	return ok && slices.ContainsFunc(entries, func(e auditlog.Entry) bool {
		return oldest.Later(e) && touches(e, l.to) && changeOf(e, l.to).Removed()
	}), nil
}

// pointless returns the staged records that point to something nobody has, and did not before. What
// is gone because of tx is left out: loosened finds that from the other end.
func pointless(tx *Tx, gone map[string]map[string]bool) ([]loose, error) {
	byTable := make(map[string][]link)
	for _, l := range links {
		byTable[l.from] = append(byTable[l.from], l)
	}
	exists := make(map[recordKey]bool)
	var out []loose
	for _, s := range tx.order {
		of := byTable[s.table]
		if s.after == nil || len(of) == 0 {
			continue
		}
		now, err := of[0].decode(s.after)
		if err != nil {
			continue // what cannot be read points to nothing
		}
		var before any
		if s.before != nil {
			if before, err = of[0].decode(s.before); err != nil {
				before = nil
			}
		}
		for _, l := range of {
			for _, id := range l.ids(now) {
				to := recordKey{l.to, id}
				if id == "" || gone[l.to][id] || before != nil && slices.Contains(l.ids(before), id) {
					continue
				}
				if _, known := exists[to]; !known {
					raw, err := tx.record(l.to, id)
					if err != nil {
						return nil, err
					}
					exists[to] = raw != nil
				}
				if !exists[to] {
					out = append(out, loose{table: s.table, id: s.id, to: to, absent: true})
				}
			}
		}
	}
	return out, nil
}
