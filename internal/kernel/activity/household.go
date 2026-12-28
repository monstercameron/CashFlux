// SPDX-License-Identifier: MIT

package activity

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

type entry = auditlog.Entry

// household is the history, with what is needed to read it.
type household struct {
	r          kernel.Reader
	allows     func(kernel.Access) bool
	who        kernel.Actor
	now, today time.Time
	entries    []entry // newest first
	trail      auditlog.Trail
	members    []Person
	accounts   map[string]domain.Account
	names      map[string]map[string]string // by table and id

	touching map[record][]entry    // the entries on each record, newest first
	links    map[string][]relinked // by entry, one for each change to a link
}

type record struct{ table, id string }

// household returns a household without its history. lookUp has to follow once the entries are there.
func (s service) household(r kernel.Reader, now time.Time) *household {
	return &household{
		r: r, allows: s.k.Allows, who: s.k.Actor(), now: now, today: dateutil.CalendarDayUTC(now),
		names: make(map[string]map[string]string),
	}
}

func (s service) read(r kernel.Reader, now time.Time) (*household, error) {
	h := s.household(r, now)
	var err error
	if h.entries, err = kernel.List(r, kernel.History); err != nil {
		return nil, err
	}
	auditlog.Sort(h.entries)
	h.trail = auditlog.NewTrail(h.entries)
	// What has a day and no time belongs to that day here, wherever its midnight was. It stands below
	// the changes whose time is known. Sort indices so day/clock are computed once per entry.
	type sortKey struct {
		idx   int
		day   time.Time
		clock time.Time
	}
	keys := make([]sortKey, len(h.entries))
	for i := range h.entries {
		keys[i] = sortKey{idx: i, day: h.day(h.entries[i]), clock: h.clock(h.entries[i])}
	}
	slices.SortStableFunc(keys, func(a, b sortKey) int {
		if days := b.day.Compare(a.day); days != 0 {
			return days
		}
		return b.clock.Compare(a.clock)
	})
	sorted := make([]entry, len(h.entries))
	for i, k := range keys {
		sorted[i] = h.entries[k.idx]
	}
	h.entries = sorted
	return h, h.lookUp()
}

// lookUp reads the members, and what the records that entries name are called.
func (h *household) lookUp() error {
	members, err := kernel.List(h.r, kernel.Members)
	if err != nil {
		return err
	}
	h.names[kernel.Members.Table()] = make(map[string]string)
	for _, member := range members {
		h.names[kernel.Members.Table()][member.ID] = member.Name
		h.members = append(h.members, h.person(member.ID, ""))
	}
	if h.accounts, err = kernel.ByID(h.r, kernel.Accounts); err != nil {
		return err
	}
	h.names[kernel.Accounts.Table()] = make(map[string]string)
	for id, account := range h.accounts {
		h.names[kernel.Accounts.Table()][id] = account.Name
	}
	categories, err := kernel.List(h.r, kernel.Categories)
	if err != nil {
		return err
	}
	h.names[kernel.Categories.Table()] = make(map[string]string)
	for _, category := range categories {
		h.names[kernel.Categories.Table()][category.ID] = category.Name
	}
	return h.readLinks()
}

func (h *household) require(id string) (entry, error) {
	e, ok := h.trail.Entry(id)
	if !ok {
		return entry{}, fmt.Errorf("%w: change %s", kernel.ErrNotFound, id)
	}
	return e, nil
}

// on returns the entries that changed a record, newest first.
func (h *household) on(key record) []entry {
	if h.touching == nil {
		h.touching = make(map[record][]entry)
		for _, e := range h.entries {
			for _, change := range e.Changes {
				at := record{change.Table, change.ID}
				h.touching[at] = append(h.touching[at], e)
			}
		}
	}
	return h.touching[key]
}

// entriesOn returns the entries that changed a record, or that changed a payment by a link to it, newest
// first.
func (h *household) entriesOn(key record) []entry {
	if key.table != kernel.Transactions.Table() {
		return h.on(key)
	}
	var out []entry
	for _, e := range h.entries {
		if slices.ContainsFunc(h.subjects(e), func(s subject) bool { return s.record == key }) {
			out = append(out, e)
		}
	}
	return out
}

// nameOf returns what a record is called today, or was called when it was last changed.
func (h *household) nameOf(table, id string) string {
	if name := strings.TrimSpace(h.names[table][id]); name != "" {
		return name
	}
	for _, e := range h.on(record{table, id}) {
		if change, _ := changeOf(e, record{table, id}); change.Name != "" {
			return change.Name
		}
	}
	return ""
}

func changeOf(e entry, key record) (auditlog.RecordChange, bool) {
	for _, change := range e.Changes {
		if change.Table == key.table && change.ID == key.id {
			return change, true
		}
	}
	return auditlog.RecordChange{}, false
}

// person returns a member by id, with the name of today or else the one given.
func (h *household) person(id, name string) Person {
	if id == "" {
		return Person{}
	}
	if known := h.names[kernel.Members.Table()][id]; known != "" {
		name = known
	}
	return Person{ID: id, Name: name, You: id == h.who.MemberID}
}

// by returns the member an entry belongs to. What the app does by itself, rules and workflows belong
// to nobody.
func (h *household) by(e entry) Person {
	switch {
	case !byPerson(source(e)):
		return Person{}
	case e.MemberID != "":
		return h.person(e.MemberID, e.MemberName)
	}
	return h.signed(e.Actor)
}

// byPerson reports whether changes from a source belong to a member.
func byPerson(from Source) bool { return from != ByRule && from != ByWorkflow && from != ByItself }

// signed returns whom an earlier version wrote down: the name of a member, or a word such as "user"
// that says nothing. A name that nobody has today is still a name.
func (h *household) signed(actor string) Person {
	actor = strings.TrimSpace(actor)
	switch strings.ToLower(actor) {
	case "", "user", "you", "assistant", "import":
		return Person{}
	}
	out := Person{Name: actor}
	for _, member := range h.members {
		if strings.EqualFold(member.Name, actor) || member.ID == actor {
			if out.ID != "" {
				return Person{Name: actor} // two members have this name
			}
			out = member
		}
	}
	return out
}

// importCommand books a file that a person looked through.
const importCommand = "documents.add"

// monthly are the transfers that the app makes once a month when it starts, with the rights of whoever
// opened it.
var monthly = map[string]bool{"accounts.monthly-sweep": true, "accounts.monthly-round-up": true}

// source says how a change came about. Earlier versions wrote it where the member's name goes.
func source(e entry) Source {
	switch kernel.CauseKind(e.Cause) {
	case kernel.CauseRule:
		return ByRule
	case kernel.CauseWorkflow:
		return ByWorkflow
	case kernel.CauseAssistant:
		return ByAssistant
	case kernel.CauseImport:
		return ByImport
	}
	if isReversal(e) {
		return ByHand // whatever it takes back, a person pressed the button
	}
	if e.Command == importCommand {
		return ByImport
	}
	if monthly[e.Command] || kernel.AccessOf(e, kernel.Actor{}) == kernel.Automatic {
		return ByItself
	}
	switch strings.ToLower(e.Actor) {
	case "rule":
		return ByRule
	case "import":
		return ByImport
	case "assistant":
		return ByAssistant
	case "system", "app":
		return ByItself
	}
	return ByHand
}

func isReversal(e entry) bool {
	return (e.Action == auditlog.ActionUndone || e.Action == auditlog.ActionRedone) && len(e.Undoes) > 0
}

// originals follows an undo to the changes it took back, and putting back to the changes that are back,
// and returns them newest first.
func (h *household) originals(e entry) []entry {
	var out []entry
	seen := map[string]bool{e.ID: true}
	for next := []entry{e}; len(next) > 0; next = next[1:] {
		if !isReversal(next[0]) {
			out = append(out, next[0])
			continue
		}
		for _, id := range next[0].Undoes {
			if other, ok := h.trail.Entry(id); ok && !seen[id] {
				seen[id] = true
				next = append(next, other)
			}
		}
	}
	auditlog.Sort(out)
	return out
}

// origin returns the change an undo or a put back is about. Of several it is the oldest: the others
// went along with it.
func (h *household) origin(e entry) entry {
	if all := h.originals(e); len(all) > 0 {
		return all[len(all)-1]
	}
	return e // what it is about is no longer kept
}

// state says whether a change can be undone, and who undid it.
func (h *household) state(e entry) (State, *Undoing) {
	if isReversal(e) {
		return Reversal, nil
	}
	// What was put back stands under the entry that did so.
	standing, undone := h.trail.Standing(e.ID)
	if !undone && e.Command == "" && len(e.Changes) == 0 {
		return EarlierVersion, nil
	}
	obstacle := kernel.ObstacleOf(standing, h.now)
	if undone {
		undoing := &Undoing{By: h.by(standing), At: h.clock(standing), Day: h.day(standing)}
		if obstacle != kernel.NoObstacle || !h.allows(kernel.AccessOf(standing, h.who)) {
			return UndoneForGood, undoing
		}
		return Undone, undoing
	}
	switch {
	case obstacle == kernel.TooOld:
		return TooOld, nil
	case obstacle != kernel.NoObstacle:
		return Fixed, nil
	case !h.allows(kernel.AccessOf(standing, h.who)):
		return NotAllowed, nil
	}
	return Possible, nil
}
