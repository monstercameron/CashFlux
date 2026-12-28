// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goals"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// This file knows the ids that the app works out from something else, such as the due date of a bill or a month. When that
// is called something else in the target, so is what was made for it. Otherwise the app would take the payment of one bill for
// that of another one, or move the money of a month twice.

// taskPrefix starts the id of a to-do that a workflow added. It follows from the run and nothing says of which.
const taskPrefix = "workflow-task-"

func (j *join) readMade() error {
	made := make(map[string]maker) // by the hash in the ids of a transfer
	remember := func(id string, m maker) { made[transfer.RowID(id, "")] = m }
	for name := range j.from.ds.KV {
		if item, day, ok := cutBooked(name); ok {
			remember(bills.BookingID(item, day), j.booking(item, day))
		}
	}
	for _, link := range j.from.ds.TxnLinks {
		if item, day, ok := link.OccurrenceRef(); ok {
			remember(bills.BookingID(item, day), j.booking(item, day))
		}
	}
	for _, run := range j.from.ds.WorkflowRuns {
		for place, effect := range run.Effects {
			if effect.DedupeKey != "" {
				remember(effect.DedupeKey, j.keyed(effect.DedupeKey, run.WorkflowID, effect.TransferFromAccountID))
				continue
			}
			from := key{kernel.WorkflowRuns.Table(), run.ID}
			remember(run.ID+":"+strconv.Itoa(place), maker{func() string { return j.now(from.table, from.id) + ":" + strconv.Itoa(place) }, []key{from}})
		}
	}
	for _, rule := range j.from.ds.SweepRules {
		from := key{kernel.SweepRules.Table(), rule.ID}
		for _, last := range j.occasions(rule) {
			remember("sweep|"+rule.ID+"|"+last, maker{func() string { return "sweep|" + j.now(from.table, from.id) + "|" + last }, []key{from}})
		}
	}
	for _, t := range j.from.ds.Transactions {
		if !strings.HasPrefix(t.ID, transfer.RowPrefix) {
			continue
		}
		for _, one := range []string{transfer.MonthlySweep, transfer.MonthlyRoundUp} {
			for months := -1; months <= 1; months++ { // its day may have been corrected
				month := one + "|" + dateutil.AddMonths(dateutil.MonthStart(t.Date), months).Format("2006-01")
				if t.ID == transfer.RowID(month, "out") {
					remember(month, j.keyed(month, "", t.AccountID))
				}
			}
		}
	}
	for _, goal := range j.from.ds.Goals {
		for _, entry := range goal.Contributions {
			if stem := transfer.RowID(entry.ID, ""); entry.ID != "" && made[stem].now == nil {
				made[stem] = maker{now: func() string { return entry.ID }}
			}
		}
	}
	for _, n := range j.order {
		j.setMade(n, made)
	}
	return nil
}

// maker says what the id of a record was worked out from. now returns that as the target calls it, and from are the records
// that it depends on.
type maker struct {
	now  func() string
	from []key
}

func (j *join) booking(item string, day time.Time) maker {
	return maker{func() string { return bills.BookingID(j.now(kernel.Recurring.Table(), item), day) }, []key{{kernel.Recurring.Table(), item}}}
}

func (j *join) keyed(name, workflowID, payingID string) maker {
	return maker{func() string { return j.scoped(name, workflowID, payingID) },
		[]key{{kernel.Workflows.Table(), workflowID}, {kernel.Accounts.Table(), payingID}}}
}

// occasions are the days after which a rule can have proposed what was moved. The rule only keeps the last one.
func (j *join) occasions(rule domain.SweepRule) []string {
	out := []string{"", rule.LastProposed}
	for _, t := range j.from.ds.Transactions {
		if t.AccountID == rule.SourceAccountID && strings.HasPrefix(t.ID, transfer.RowPrefix) {
			out = append(out, dateutil.FormatDate(t.Date))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (j *join) setMade(n *node, made map[string]maker) {
	switch n.table {
	case kernel.Transactions.Table(), kernel.TransferGroups:
		if at := strings.LastIndex(n.id, "-") + 1; strings.HasPrefix(n.id, transfer.RowPrefix) && at > 0 {
			m, known := made[n.id[:at]]
			if known {
				side := n.id[at:]
				n.made, n.from = func() string { return transfer.RowID(m.now(), side) }, m.from
			}
			if n.table == kernel.Transactions.Table() {
				j.addTo(n.id[:at], n, m.now)
			}
			return
		}
		account := text(n.record, "accountId")
		for _, prefix := range []string{repay.InterestPrefix, repay.IncludedPrefix} {
			if month, ok := strings.CutPrefix(n.id, prefix+account+"-"); ok {
				n.made = func() string { return prefix + j.now(kernel.Accounts.Table(), account) + "-" + month }
			}
		}
	case kernel.TxnLinks.Table():
		item := text(n.record, "recurringId")
		if day, ok := strings.CutPrefix(n.id, "billmatch-"+item+"|"); ok && item != "" {
			n.made = func() string { return "billmatch-" + j.now(kernel.Recurring.Table(), item) + "|" + day }
		}
	case kernel.Artifacts.Table():
		if document, ok := strings.CutSuffix(n.id, "-file"); ok && j.nodes[key{kernel.Documents.Table(), document}] != nil {
			n.made = func() string { return j.now(kernel.Documents.Table(), document) + "-file" }
			n.from = []key{{kernel.Documents.Table(), document}}
		}
	case kernel.Tasks.Table():
		if account := text(n.record, "relatedId"); strings.HasPrefix(n.id, reminderPrefix) {
			n.made = func() string { return j.reminder(n.id, account) }
		}
	case kernel.Placements.Table():
		j.setMadeTile(n)
	}
}

func (j *join) addTo(stem string, row *node, now func() string) {
	b := j.bookings[stem]
	if b == nil {
		b = &booking{now: now}
		j.bookings[stem] = b
	}
	b.rows = append(b.rows, row)
	row.booking = b
}

// entries gives the entries of a goal the ids that the transfers behind them have now.
func (j *join) entries(goal tree) {
	list, _ := goal["contributions"].([]any)
	for _, each := range list {
		entry := asTree(each)
		id := text(entry, "id")
		b := j.bookings[transfer.RowID(id, "")]
		if id == "" || b == nil {
			continue
		}
		entry["id"] = b.now()
		if step := b.rows[0].step; step > 0 {
			entry["id"] = b.again(step)
		}
	}
}

// paid gives what a goal remembers of its purchases the ids that those have now, see goals.BasisWith. Without that every
// purchase on an account with a new id would look like one that somebody corrected, and the goal would pay for it anew.
func (j *join) paid(goal tree) error {
	list, _ := goal["spent"].([]any)
	if !slices.ContainsFunc(list, func(e any) bool { return text(asTree(e), "basis") != "" }) {
		return nil
	}
	was, err := typed[domain.Goal](goal)
	if err != nil {
		return err
	}
	for i, e := range was.Spent {
		purchase := j.nodes[key{kernel.Transactions.Table(), e.TransactionID}]
		if e.Basis == "" || purchase == nil {
			continue
		}
		t, err := typed[domain.Transaction](purchase.record)
		if err != nil {
			return err
		}
		basis, err := goals.BasisWith(was, e, &t, j.now(kernel.Accounts.Table(), t.AccountID), j.now(kernel.Goals.Table(), t.GoalID))
		if err != nil {
			return err
		}
		asTree(list[i])["basis"] = basis
	}
	return nil
}

// setMadeTile follows the page that a tile is on. Tiles of earlier versions have its id or its address in theirs.
func (j *join) setMadeTile(n *node) {
	surface, id, _ := strings.Cut(n.id, "/")
	for _, page := range j.from.ds.CustomPages {
		from := key{kernel.CustomPages.Table(), page.ID}
		widget, ofPage := strings.CutPrefix(id, "pw:"+page.ID+":")
		onPage := surface == "page:"+page.Slug
		if !ofPage && !onPage {
			continue
		}
		n.from = append(n.from, from)
		n.made = func() string {
			board, tile := surface, id
			if onPage {
				board = "page:" + j.slug(j.nodes[from])
			}
			if ofPage {
				tile = "pw:" + j.now(from.table, from.id) + ":" + widget
			}
			return board + "/" + tile
		}
		return
	}
}

const reminderPrefix = "docexpiry:"

// reminder returns the key of the reminder to renew a paper of an account. Its last part is the paper or what it is called.
func (j *join) reminder(name, accountID string) string {
	rest, ok := strings.CutPrefix(name, reminderPrefix+accountID+":")
	if !ok || accountID == "" {
		return name
	}
	paper, day, dated := strings.Cut(rest, "@")
	if j.nodes[key{kernel.Artifacts.Table(), paper}] != nil {
		paper = j.now(kernel.Artifacts.Table(), paper)
	}
	name = reminderPrefix + j.now(kernel.Accounts.Table(), accountID) + ":" + paper
	if dated {
		name += "@" + day
	}
	return name
}

// scoped returns the key that keeps a transfer from being made twice in a month: of a workflow, or one of the two monthly ones.
func (j *join) scoped(name, workflowID, payingID string) string {
	for _, one := range []string{transfer.MonthlySweep, transfer.MonthlyRoundUp} {
		if strings.HasPrefix(name, one+"|") {
			return j.ofMonth(one, name, payingID)
		}
	}
	now := j.now(kernel.Workflows.Table(), workflowID)
	if now == workflowID || workflowID == "" {
		return name
	}
	if strings.Contains(name, workflowID) {
		return strings.ReplaceAll(name, workflowID, now)
	}
	return now + ":" + name // the two would keep each other from moving money
}

// ofMonth returns the key of a monthly transfer. Every household has the same one for a month. The target must not take the
// transfer from an account of the source for its own, and must not make one again that the source has made from the same account.
func (j *join) ofMonth(one, name, payingID string) string {
	paying := j.now(kernel.Accounts.Table(), payingID)
	of := func(id string) string {
		if j.there[key{kernel.Transactions.Table(), transfer.RowID(id, "out")}] == nil {
			return ""
		}
		return text(j.there[key{kernel.Transactions.Table(), transfer.RowID(id, "out")}], "accountId")
	}
	long := name + "|" + paying
	mine := of(name)
	switch chosen := j.paying(one); {
	case of(long) != "":
		return long
	case mine == paying:
		return name
	case mine != "", chosen != "" && chosen != paying:
		return long
	}
	return name
}

// paying returns the account that the monthly transfer of the target takes money from, or "" when it has none.
func (j *join) paying(one string) string {
	p, err := prefs.Parse(j.into.ds.SettingsKV[prefs.StorageKey])
	if err != nil {
		return "" // the app moves nothing with settings that it cannot read
	}
	if one == transfer.MonthlySweep {
		return p.SweepFromAccountID
	}
	return p.RoundUpFromAccountID
}

// needsNew reports whether a record gets another id although nothing in the target has its own one. The id of a run says which
// workflow ran and when, so that of another workflow, or of another transfer of the month, would keep one of the target from
// running.
func (j *join) needsNew(n *node) bool {
	switch n.table {
	case kernel.WorkflowRuns.Table():
		id := text(n.record, "workflowId")
		if j.now(kernel.Workflows.Table(), id) != id {
			return true
		}
		effects, _ := n.record["effects"].([]any)
		return slices.ContainsFunc(effects, func(effect any) bool {
			e, _ := effect.(tree)
			name := text(e, "dedupeKey")
			return name != "" && j.scoped(name, id, text(e, "transferFromAccountId")) != name
		})
	case kernel.Tasks.Table():
		return strings.HasPrefix(n.id, taskPrefix) && j.there[n.key] == nil
	}
	return false
}

// cutBooked reads the name of the value that says that the app has booked a due date.
func cutBooked(name string) (item string, day time.Time, ok bool) {
	rest, ok := strings.CutPrefix(name, bookedPrefix)
	if !ok {
		return "", day, false
	}
	quoted, err := strconv.QuotedPrefix(rest)
	if err != nil {
		return "", day, false
	}
	item, err = strconv.Unquote(quoted)
	if err != nil {
		return "", day, false
	}
	day, err = dateutil.ParseDate(strings.TrimPrefix(rest[len(quoted):], ":"))
	return item, day, err == nil && bills.BookedKey(item, day) == name
}

const bookedPrefix = "recurring-occurrence:recurring:"
