// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/tiles"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// key names one record.
type key struct{ table, id string }

// node is one record of the source.
type node struct {
	key
	record tree
	// step says which id it has in the target: at 0 its own one, and from 1 on one that is worked out from its contents. It
	// goes up while the target has another record with that id.
	step int
	// made is set when the id says what the record is for, such as a due date, and returns it for what that is called now. from
	// are the records that it depends on.
	made func() string
	from []key
	sum  string
	// booking is set for a row of a transfer.
	booking *booking
}

// booking is what the app has booked at once. The ids of its rows begin alike, because all of them are worked out from the id of
// what was booked. now returns that id as the target calls it, and is nil when nothing says what it was. An entry of a goal is
// known by the same id, and finds its transfer with it, so the rows of a transfer change their ids together.
type booking struct {
	now  func() string
	rows []*node
}

// again returns the id of what was booked at a step after the first one.
func (b *booking) again(step int) string {
	parts := []string{strconv.Itoa(step)}
	for _, row := range b.rows {
		parts = append(parts, essence(row.table, row.record))
	}
	sum := hashOf(parts...)
	if b.now == nil {
		return sum
	}
	return b.now() + "~" + sum[:8]
}

// join puts the records of the source among those of the target.
//
// Which record of the source is one that the target has can depend on others: a payment with the same contents is another one
// when its account is another one. So the records are settled in groups, after everything that they name. Records that name each
// other are one group.
type join struct {
	into, from *household
	nodes      map[key]*node
	order      []*node
	// there are the records of the target.
	there map[key]tree
	// kept are the same as text, once somebody asked for it.
	kept map[key]string
	names
	carries  []carried
	bookings map[string]*booking // by how the ids of their rows begin
}

func newJoin(into, from *household) (*join, error) {
	j := &join{into: into, from: from, nodes: make(map[key]*node), there: make(map[key]tree), kept: make(map[key]string),
		carries: carriedValues(), bookings: make(map[string]*booking)}
	target, err := into.records()
	if err != nil {
		return nil, err
	}
	source, err := from.records()
	if err != nil {
		return nil, err
	}
	for _, k := range kinds {
		for _, record := range target[k.table] {
			j.there[key{k.table, idOf(k.table, record)}] = record
		}
		for _, record := range source[k.table] {
			if !isMade(k.table, record) {
				continue
			}
			j.add(key{k.table, idOf(k.table, record)}, record)
		}
	}
	for id, group := range groups(target[kernel.Transactions.Table()]) {
		j.there[key{kernel.TransferGroups, id}] = group
	}
	theirs := groups(source[kernel.Transactions.Table()])
	for _, record := range source[kernel.Transactions.Table()] { // in their order, so that every run is the same
		id := text(record, "transferGroupId")
		if group, ok := theirs[id]; ok {
			j.add(key{kernel.TransferGroups, id}, group)
		}
	}
	j.names = j.readNames()
	return j, j.readMade()
}

// isMade reports whether a record is something that the household made. The tiles of the app itself, and where a tile stands on
// Home, are how the target arranged its app.
func isMade(table string, record tree) bool {
	if table != kernel.Placements.Table() || text(record, "surface") != "dashboard" {
		return true
	}
	p, err := typed[domain.Placement](record)
	return err != nil || dashlayout.IsCustomID(p.ID) && !tiles.Kept(p)
}

func (j *join) add(k key, record tree) {
	if before, twice := j.nodes[k]; twice {
		before.record = record // the store keeps the last one as well
		return
	}
	n := &node{key: k, record: record}
	j.nodes[k] = n
	j.order = append(j.order, n)
}

// groups returns the sides of every transfer by the id that they share. No record says that, so this stands for one.
func groups(transactions []tree) map[string]tree {
	out := make(map[string]tree)
	for _, record := range transactions {
		id := text(record, "transferGroupId")
		if id == "" {
			continue
		}
		if out[id] == nil {
			out[id] = tree{"id": id, "sides": tree{}}
		}
		out[id]["sides"].(tree)[text(record, "id")] = true
	}
	return out
}

// gone is put behind the id of something that is not among the records of the source any more, when the target has a record
// with that id: what remembers it must not be taken to mean the other one.
const gone = "~gone"

// now returns the id that a record of the source has in the target.
func (j *join) now(table, id string) string {
	if n := j.nodes[key{table, id}]; n != nil {
		return j.current(n)
	}
	if _, other := j.there[key{table, id}]; other && id != domain.GroupOwnerID {
		return id + gone
	}
	return id
}

func (j *join) current(n *node) string { return j.at(n, n.step) }

// at returns the id of a record at a step. It follows from the contents, so that joining the same source again finds what is
// there already.
func (j *join) at(n *node, step int) string {
	base := n.id
	if n.made != nil {
		base = n.made()
	}
	if step == 0 {
		return base
	}
	if n.booking != nil {
		return transfer.RowID(n.booking.again(step), base[strings.LastIndex(base, "-")+1:])
	}
	if n.sum == "" {
		n.sum = essence(n.table, n.record)
	}
	sum := hashOf(n.sum, strconv.Itoa(step))
	switch {
	case n.table == kernel.Molecules.Table():
		return base + "_" + sum[:6] // it is a name in formulas
	case n.table != kernel.Transactions.Table():
	case strings.HasPrefix(base, repay.InterestPrefix), strings.HasPrefix(base, repay.IncludedPrefix):
		return "joined-" + sum // the month of a loan is taken, and such an id is only for the one that the app keeps up to date
	}
	return base + "~" + sum[:8]
}

func hashOf(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return hex.EncodeToString(sum[:16])
}

// settle finds the id of every record.
func (j *join) settle() error {
	for _, group := range j.grouped() {
		if err := j.settleGroup(group); err != nil {
			return err
		}
	}
	return nil
}

func (j *join) settleGroup(group []*node) error {
	for _, n := range group {
		if j.needsNew(n) {
			n.step = 1
		}
	}
	for {
		var others, waiting []*node
		for _, n := range group {
			met, err := j.meets(n, group)
			switch {
			case err != nil:
				return err
			case met == another:
				others = append(others, n)
			case met == waits:
				waiting = append(waiting, n)
			}
		}
		if len(others) == 0 {
			if len(waiting) == 0 {
				return nil
			}
			// They name what the target has at the next step of a record, and that record stays where it is.
			first := slices.MinFunc(waiting, func(a, b *node) int { return cmp.Compare(a.step, b.step) }).step
			others = slices.DeleteFunc(waiting, func(n *node) bool { return n.step != first })
		}
		for _, n := range others {
			n.step++
			if n.booking == nil {
				continue
			}
			for _, row := range n.booking.rows {
				if slices.Contains(group, row) && !slices.Contains(others, row) {
					row.step = max(row.step, n.step)
				}
			}
		}
	}
}

// meeting is what a record of the source finds in the target under its id.
type meeting int

const (
	free    meeting = iota // nothing
	same                   // itself
	waits                  // itself, once a record of its group has the id of the next step
	another                // another record
)

func (j *join) meets(n *node, group []*node) (meeting, error) {
	k := key{n.table, j.current(n)}
	if k.id != n.id && j.nodes[k] != nil {
		return another, nil // the source has a record with that id as well
	}
	there, ok := j.there[k]
	if !ok {
		return free, nil
	}
	record, err := j.render(n)
	if err != nil {
		return another, err
	}
	own := essence(n.table, j.byMark(n.table, record))
	if j.kept[k] == "" {
		if n.table == kernel.History.Table() {
			if there, err = older(there); err != nil {
				return another, err
			}
		}
		j.kept[k] = essence(n.table, j.byMark(n.table, there))
	}
	switch {
	case own == j.kept[k]:
		return same, nil
	case len(group) == 1:
		return another, nil
	}
	next := make(map[key]string)
	for _, each := range group {
		for step := each.step + 1; step <= each.step+3; step++ {
			next[key{each.table, j.at(each, step)}] = j.current(each)
		}
	}
	early := clone(there)
	followIDs(n.table, early, func(table, id string) string {
		if now, ok := next[key{table, id}]; ok {
			return now
		}
		return id
	})
	if essence(n.table, j.byMark(n.table, early)) == own {
		return waits, nil
	}
	return another, nil
}

// grouped returns the records in groups that name each other, each after everything that it names (Tarjan's algorithm).
func (j *join) grouped() [][]*node {
	type mark struct {
		number, low int
		open        bool
	}
	var out [][]*node
	var stack []*node
	marks := make(map[*node]*mark, len(j.order))
	var visit func(n *node) *mark
	visit = func(n *node) *mark {
		m := &mark{number: len(marks), low: len(marks), open: true}
		marks[n] = m
		stack = append(stack, n)
		for _, k := range j.namedBy(n) {
			to := j.nodes[k]
			if to == nil {
				continue
			}
			if seen := marks[to]; seen == nil {
				m.low = min(m.low, visit(to).low)
			} else if seen.open {
				m.low = min(m.low, seen.number)
			}
		}
		if m.low == m.number {
			at := slices.Index(stack, n)
			group := slices.Clone(stack[at:])
			stack = stack[:at]
			for _, each := range group {
				marks[each].open = false
			}
			out = append(out, group)
		}
		return m
	}
	for _, n := range j.order {
		if marks[n] == nil {
			visit(n)
		}
	}
	return out
}

// namedBy returns the records that one names.
func (j *join) namedBy(n *node) []key {
	out := slices.Clone(n.from)
	if n.table == kernel.TransferGroups {
		for side := range n.record["sides"].(tree) {
			out = append(out, key{kernel.Transactions.Table(), side})
		}
		slices.SortFunc(out, func(a, b key) int { return strings.Compare(a.id, b.id) })
		return out
	}
	note := func(table, id string) string {
		out = append(out, key{table, id})
		return id
	}
	if entries, ok := n.record["contributions"].([]any); ok {
		for _, entry := range entries {
			if b := j.bookings[transfer.RowID(text(asTree(entry), "id"), "")]; b != nil {
				for _, row := range b.rows {
					out = append(out, row.key)
				}
			}
		}
	}
	copied := clone(n.record)
	followIDs(n.table, copied, note)
	j.followNames(n.table, copied, func(k key) { out = append(out, k) })
	return out
}
