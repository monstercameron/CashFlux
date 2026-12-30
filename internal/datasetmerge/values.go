// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// Some named values say something about a record, such as which due dates are paid, and they come along with it. All others are
// choices of the people of a household or the state of its app. Those of the target stay as they are, and those of the source
// are not taken.

// carried is a value that comes along. Its name starts with name, and what follows is the id of a record of a table.
type carried struct {
	name, table string
	// in are the fields of the value that name records, and change does what they cannot say.
	in     []kernel.Pointer
	change func(j *join, value any) (any, error)
	// plain says that the value names nothing.
	plain bool
}

const (
	inSplits = "splits.categoryId:categories splits.memberId:members"
	inParts  = "parts.category:categories parts.proposed:categories"
	inHead   = "id:documents account:accounts fileId:artifacts for:accounts payment:transactions"
	inLine   = "category:categories proposed:categories from:accounts decided.transaction:transactions decided.account:accounts " +
		"decided.payments:transactions decided.beside:transactions done.transaction:transactions done.booked:transactions " +
		"done.print{}:transactions done.link:txnlinks done.divided.id:transactions done.divided.category:categories"
	inJoined = "id:transactions other:transactions becameOther:transactions group:" + kernel.TransferGroups +
		" becameGroup:" + kernel.TransferGroups + " category:categories billAccount:accounts aside.category:categories aside.lines:categories "
)

func carriedValues() []carried {
	return []carried{
		{name: "cashflux:household:left:heir:", table: "members", plain: true, change: func(j *join, value any) (any, error) {
			return j.now("members", value.(string)), nil
		}},
		{name: "cashflux:household:left:", table: "members", plain: true},
		{name: "cashflux:money-back:", table: "transactions", in: kernel.PointersIn("category:categories lines:categories")},
		{name: "cashflux:gone:", table: "transactions", in: kernel.PointersIn("into:transactions")},
		{name: "cashflux:apart:", table: "transactions", change: eachID("transactions")},
		{name: "cashflux:import:", table: "documents", in: kernel.PointersIn(inHead), change: (*join).inHead},
		{name: "cashflux:import-lines:", table: "documents", change: (*join).inLines},
		{name: "cashflux:import-draft:", table: "documents", change: func(j *join, value any) (any, error) {
			draft, _ := value.(tree)
			if head, ok := draft["head"].(tree); ok {
				kernel.Follow(kernel.PointersIn(inHead), head, j.now)
				if _, err := j.inHead(head); err != nil {
					return nil, err
				}
			}
			_, err := j.inLines(draft["lines"])
			return value, err
		}},
		{name: "cashflux:import-file:", table: "documents", plain: true},
		{name: "cashflux:import-trail:", table: "documents", change: (*join).inTrail},
		{name: bills.BookedPrefix, table: "recurring", change: func(j *join, value any) (any, error) {
			rows, _ := value.([]any)
			return value, j.rows(kernel.Transactions.Table(), rows)
		}},
		{name: bills.PaidKey, change: (*join).inPaid},
		{name: billmatch.RefusedKey, change: (*join).inRefused},
		{name: bills.CardDeclinedKey, change: eachID("recurring")},
		{name: kernel.MergesKey, change: func(j *join, value any) (any, error) {
			out := tree{}
			for from, to := range asTree(value) {
				into, _ := to.(string)
				out[j.now("categories", from)] = j.now("categories", into)
			}
			return out, nil
		}},
		{name: "workflow-handled:", table: "workflows", plain: true},
		{name: "workflow-errand:", table: "workflowruns", plain: true},
	}
}

func asTree(value any) tree {
	out, _ := value.(tree)
	return out
}

func (j *join) carriedAs(name string) (carried, bool) {
	at := slices.IndexFunc(j.carries, func(c carried) bool {
		return name == c.name || c.table != "" && strings.HasPrefix(name, c.name)
	})
	if at < 0 {
		return carried{}, false
	}
	return j.carries[at], true
}

// valueName returns the name of a value of the source in the target, or false when it does not come along.
func (j *join) valueName(name string) (string, bool) {
	c, ok := j.carriedAs(name)
	if !ok || c.table == "" {
		return name, ok
	}
	rest := name[len(c.name):]
	switch c.table {
	case kernel.Recurring.Table():
		item, day, ok := bills.BookedOf(name)
		return bills.BookedKey(j.now(c.table, item), day), ok
	case kernel.Workflows.Table():
		for id := rest; id != ""; {
			if j.nodes[key{c.table, id}] != nil {
				bill := strings.TrimPrefix(rest[len(id):], ":")
				if bill == "" {
					return c.name + j.now(c.table, id), true
				}
				return c.name + j.now(c.table, id) + ":" + j.now(kernel.Recurring.Table(), bill), true
			}
			id = id[:max(0, strings.LastIndex(id, ":"))]
		}
		return "", false // the workflow is gone
	case kernel.WorkflowRuns.Table():
		at := strings.LastIndex(rest, ":")
		if at < 0 || j.nodes[key{c.table, rest[:at]}] == nil {
			return "", false
		}
		return c.name + j.now(c.table, rest[:at]) + rest[at:], true
	}
	return c.name + j.now(c.table, rest), true
}

// values returns the named values of the target with those that come along.
func (j *join) values() (map[string]string, error) {
	out := maps.Clone(j.into.ds.KV)
	if out == nil {
		out = make(map[string]string)
	}
	for _, name := range slices.Sorted(maps.Keys(j.from.ds.KV)) {
		to, ok := j.valueName(name)
		if !ok {
			continue
		}
		c, _ := j.carriedAs(name)
		raw, err := j.value(c, j.from.ds.KV[name])
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", name, err)
		}
		if mine, there := out[to]; there {
			raw = united(mine, raw)
		}
		out[to] = raw
	}
	return out, nil
}

func (j *join) value(c carried, raw string) (string, error) {
	if raw == "" || c.plain && c.change == nil {
		return raw, nil
	}
	if c.plain {
		value, err := c.change(j, raw)
		if err != nil {
			return "", err
		}
		return value.(string), nil
	}
	var value any
	if err := decode([]byte(raw), &value); err != nil {
		return raw, nil // damaged there as well, and the page that reads it says so
	}
	kernel.Follow(c.in, value, j.now)
	if c.change != nil {
		var err error
		if value, err = c.change(j, value); err != nil {
			return "", err
		}
	}
	return contents(value), nil
}

// united puts two values with the same name together: what is in only one of two lists or objects of facts is added. Anything
// else stays as the target has it.
func united(mine, theirs string) string {
	var a, b any
	if decode([]byte(mine), &a) != nil || decode([]byte(theirs), &b) != nil {
		return mine
	}
	switch own := a.(type) {
	case []any:
		other, _ := b.([]any)
		for _, each := range other {
			text, isText := each.(string)
			if !isText {
				return mine
			}
			if !slices.Contains(own, any(text)) {
				own = append(own, text)
			}
		}
		return contents(own)
	case tree:
		if !facts(own) || !facts(asTree(b)) {
			return mine
		}
		for name, each := range asTree(b) {
			if _, there := own[name]; !there {
				own[name] = each
			}
		}
		return contents(own)
	}
	return mine
}

// facts reports whether an object says one thing about each of many records, and is not one record itself: its names are those
// of records or due dates.
func facts(value tree) bool {
	for name := range value {
		if strings.Contains(" id head lines at into category print ", " "+name+" ") {
			return false
		}
	}
	return true
}

func eachID(table string) func(*join, any) (any, error) {
	return func(j *join, value any) (any, error) {
		list, _ := value.([]any)
		for i, each := range list {
			if id, ok := each.(string); ok {
				list[i] = j.now(table, id)
			}
		}
		return value, nil
	}
}

// inPaid follows the due dates that somebody dealt with: "recurring:" and the item, or the account of a debt, "|" and the day.
func (j *join) inPaid(value any) (any, error) {
	out := tree{}
	for name, at := range asTree(value) {
		out[j.dueDate(name)] = at
	}
	return out, nil
}

func (j *join) dueDate(name string) string {
	at := strings.LastIndex(name, "|")
	if at < 0 {
		return name
	}
	if item, ok := strings.CutPrefix(name[:at], bills.RecurringBill("")); ok {
		return bills.RecurringBill(j.now(kernel.Recurring.Table(), item)) + name[at:]
	}
	return j.now(kernel.Accounts.Table(), name[:at]) + name[at:]
}

// inRefused follows the matches that somebody took apart: the item, the day and the transaction with "|" between them.
func (j *join) inRefused(value any) (any, error) {
	list, _ := value.([]any)
	for i, each := range list {
		pair, _ := each.(string)
		last := strings.LastIndex(pair, "|")
		if last < 0 {
			continue
		}
		if first := strings.LastIndex(pair[:last], "|"); first >= 0 {
			list[i] = j.now(kernel.Recurring.Table(), pair[:first]) + pair[first:last+1] + j.now(kernel.Transactions.Table(), pair[last+1:])
		}
	}
	return value, nil
}

// rows follows whole records inside a value.
func (j *join) rows(table string, rows []any) error {
	for _, each := range rows {
		row, ok := each.(tree)
		if !ok {
			continue
		}
		id := text(row, "id")
		j.followNames(table, row, func(key) {})
		followIDs(table, row, j.now)
		row["id"] = j.now(table, id)
	}
	return nil
}

func (j *join) inHead(value any) (any, error) {
	if only, ok := asTree(value)["only"].(tree); ok {
		kernel.Follow(kernel.PointersIn(inParts), only, j.now)
	}
	return value, nil
}

func (j *join) inLines(value any) (any, error) {
	list, _ := value.([]any)
	for _, each := range list {
		line := asTree(each)
		done := asTree(line["done"])
		if err := j.reprintAll(asTree(done["print"])); err != nil {
			return nil, err
		}
		kernel.Follow(kernel.PointersIn(inLine), line, j.now)
		if purchase, ok := line["purchase"].(tree); ok {
			kernel.Follow(kernel.PointersIn(inParts), purchase, j.now)
		}
		divided, _ := done["divided"].([]any)
		for _, was := range divided {
			kernel.Follow(kernel.PointersIn(inSplits), was, j.now)
		}
		decided := asTree(line["decided"])
		if document, receipt, ok := strings.Cut(text(decided, "waiting"), "/"); ok {
			decided["waiting"] = j.now(kernel.Documents.Table(), document) + "/" + receipt
		}
		if err := j.inJoined(asTree(done["joined"])); err != nil {
			return nil, err
		}
	}
	return value, nil
}

// inJoined follows what a transaction was before an import made it one side of a transfer.
func (j *join) inJoined(was tree) error {
	kernel.Follow(kernel.PointersIn(inJoined+inSplits), was, j.now)
	links, _ := was["links"].([]any)
	debts, _ := was["debtPayments"].([]any)
	if err := j.rows(kernel.TxnLinks.Table(), links); err != nil {
		return err
	}
	if err := j.rows(kernel.DebtPayments.Table(), debts); err != nil {
		return err
	}
	gained, _ := was["gained"].([]any)
	for i, each := range gained {
		id, _ := each.(string)
		if j.nodes[key{kernel.DebtPayments.Table(), id}] != nil {
			gained[i] = j.now(kernel.DebtPayments.Table(), id)
			continue
		}
		gained[i] = j.now(kernel.TxnLinks.Table(), id)
	}
	return nil
}

func (j *join) inTrail(value any) (any, error) {
	list, _ := value.([]any)
	for _, each := range list {
		line := asTree(each)
		for _, field := range []string{"print", "linkedPrint"} {
			if text(line, field) == "" {
				continue
			}
			now, err := j.reprint(text(line, "id"), text(line, field))
			if err != nil {
				return nil, err
			}
			line[field] = now
		}
		if before, ok := line["linkedBefore"].(tree); ok {
			if err := j.rows(kernel.Transactions.Table(), []any{before}); err != nil {
				return nil, err
			}
		}
	}
	kernel.Follow(kernel.PointersIn("id:transactions linkedGroup:"+kernel.TransferGroups), value, j.now)
	return value, nil
}

// reprintAll does reprint for an object from a transaction to its print.
func (j *join) reprintAll(prints tree) error {
	for id, print := range prints {
		was, _ := print.(string)
		now, err := j.reprint(id, was)
		if err != nil {
			return err
		}
		prints[id] = now
	}
	return nil
}

// reprint returns the print of a transaction that an import booked. It notices whether a person changed the transaction since,
// and other ids of its account or category are no such change.
func (j *join) reprint(id, print string) (string, error) {
	n := j.nodes[key{kernel.Transactions.Table(), id}]
	if n == nil {
		return print, nil
	}
	before, err := typed[domain.Transaction](n.record)
	if err != nil || importtrail.Print(before) != print {
		return print, err
	}
	record, err := j.render(n)
	if err != nil {
		return "", err
	}
	after, err := typed[domain.Transaction](record)
	return importtrail.Print(after), err
}

// typed reads a record like the app does, with its numbers as the app has them.
func typed[T any](record tree) (T, error) {
	var out T
	raw, err := json.Marshal(record)
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}
