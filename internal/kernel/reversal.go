// SPDX-License-Identifier: MIT

package kernel

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
)

// Obstacle is why a change in the history cannot be undone or put back. Its text is the end of a
// problem code.
type Obstacle string

// The obstacles.
const (
	// NoObstacle means that nothing is in the way.
	NoObstacle Obstacle = ""
	// NoValues means that the entry does not have the values it needs: it comes from an earlier or
	// another version, has something that is never recorded, was too large, or is damaged.
	NoValues Obstacle = "noValues"
	// Final means that the command has no undo. The entry's Final says why.
	Final Obstacle = "final"
	// TooOld means that the values are no longer kept.
	TooOld Obstacle = "tooOld"
	// InUse means that a record that stays would point to one that is gone, and no change is known
	// that could go with it.
	InUse Obstacle = "inUse"
	// ChangedSince means that a record is not what the history says it is, or that nobody can say
	// what it would go back to.
	ChangedSince Obstacle = "changedSince"
)

// ProblemUndo is the start of the code of a problem with an undo. An Obstacle follows.
const ProblemUndo = "kernel.undo."

func (o Obstacle) err() error {
	return &InvalidError{Problems: []Problem{{Code: ProblemUndo + string(o)}}}
}

// Reversal is what undoing an entry of the history does, or putting it back.
type Reversal struct {
	// Entries are those that are taken back, newest first: the one that was asked for and every other
	// one that has to go with it. When PutsBack it is the one undo that is reversed.
	Entries  []auditlog.Entry
	PutsBack bool
	// Changes are what it writes.
	Changes []Change
	// Obstacle says why it is not possible, and ObstacleTable and ObstacleID which record or entry
	// is in the way.
	Obstacle                  Obstacle
	ObstacleTable, ObstacleID string

	after *Tx
}

// After returns the dataset as the reversal leaves it, for example to work out balances. What the
// reactions with Mends add is missing until Kernel.Settle. It is nil when there is an Obstacle, and only
// valid as long as the Reader the reversal came from.
func (r Reversal) After() Reader {
	if r.after == nil {
		return nil
	}
	return r.after
}

func (r Reversal) err() error {
	if r.Obstacle == Final {
		for _, e := range r.Entries {
			if e.Final != "" {
				return &InvalidError{Problems: []Problem{{Code: e.Final}}}
			}
		}
	}
	return r.Obstacle.err()
}

// ReversalOf works out what undoing an entry does today, or putting it back when it is undone. It
// writes nothing. An entry that is itself an undo is followed to what it took back.
func ReversalOf(r Reader, now time.Time, entryID string) (Reversal, error) {
	entries, err := List(r, History)
	if err != nil {
		return Reversal{}, err
	}
	trail := auditlog.NewTrail(entries)
	asked, ok := trail.Entry(entryID)
	if !ok {
		return Reversal{}, recordError(ErrNotFound, historyTable, entryID)
	}
	if asked.IsUndo() && len(asked.Undoes) > 0 {
		entryID = asked.Undoes[0]
	}
	target, undone := trail.Standing(entryID)
	if _, ok := trail.Entry(target.ID); !ok {
		return Reversal{}, recordError(ErrNotFound, historyTable, target.ID)
	}
	p := planner{r: r, now: now, trail: trail, touching: make(map[recordKey][]auditlog.Entry), taken: map[string]bool{target.ID: true}}
	for _, e := range entries {
		if e.Whole {
			p.whole = append(p.whole, e)
		}
		for _, change := range e.Changes {
			key := recordKey{change.Table, change.ID}
			p.touching[key] = append(p.touching[key], e)
		}
	}
	if undone {
		if target, err = p.putBack(target); err != nil {
			return Reversal{}, err
		}
	}
	p.out = Reversal{Entries: []auditlog.Entry{target}, PutsBack: undone}
	if err := p.plan(); err != nil {
		return Reversal{}, err
	}
	return p.out, nil
}

// StandingOf reads the history and returns what says of an entry whether it is undone today, and whether
// the history has it at all.
func StandingOf(r Reader) (func(entryID string) (undone, known bool), error) {
	entries, err := List(r, History)
	if err != nil {
		return nil, err
	}
	trail := auditlog.NewTrail(entries)
	return func(entryID string) (undone, known bool) {
		_, known = trail.Entry(entryID)
		_, undone = trail.Standing(entryID)
		return undone, known
	}, nil
}

type planner struct {
	r        Reader
	now      time.Time
	trail    auditlog.Trail
	touching map[recordKey][]auditlog.Entry // every entry on a record
	whole    []auditlog.Entry               // entries that replaced the whole household
	taken    map[string]bool                // the ids of out.Entries
	already  recordKey                      // a record that the undo of something else has mended
	out      Reversal
}

func (p *planner) plan() error {
	for {
		p.addLater()
		if p.block(p.unusable()) {
			return nil
		}
		blocked, err := p.disturbed()
		if err != nil || p.block(blocked) {
			return err
		}
		tx, blocked, err := p.apply()
		if err != nil || p.block(blocked) {
			return err
		}
		found, err := loosened(tx)
		if err != nil {
			return err
		}
		// A record that comes back may point to one that was missing all along.
		found = slices.DeleteFunc(found, func(l loose) bool { return l.absent && !p.removedSince(l.to) })
		if len(found) == 0 {
			p.out.Changes, p.out.after = tx.changes(), tx
			if len(p.out.Changes) == 0 && p.already != (recordKey{}) {
				p.block(obstacle{ChangedSince, p.already.table, p.already.id})
				p.out.after = nil
			}
			return nil
		}
		if !p.addFor(found[0]) {
			p.block(obstacle{InUse, found[0].table, found[0].id})
			return nil
		}
	}
}

type obstacle struct {
	kind      Obstacle
	table, id string
}

func (p *planner) block(o obstacle) bool {
	if o.kind == NoObstacle {
		return false
	}
	p.out.Obstacle, p.out.ObstacleTable, p.out.ObstacleID = o.kind, o.table, o.id
	return true
}

func (p *planner) add(e auditlog.Entry) {
	p.taken[e.ID] = true
	at := slices.IndexFunc(p.out.Entries, func(other auditlog.Entry) bool { return e.Later(other) })
	if at < 0 {
		at = len(p.out.Entries)
	}
	p.out.Entries = slices.Insert(p.out.Entries, at, e)
}

// addLater adds every change in force that came after one of the entries on the same record. Putting
// back takes nothing along. What the app worked out ties no two changes together: it works it out again.
func (p *planner) addLater() {
	if p.out.PutsBack {
		return
	}
	for todo := slices.Clone(p.out.Entries); len(todo) > 0; {
		e := todo[0]
		todo = todo[1:]
		for _, change := range e.Changes {
			if change.WorkedOut {
				continue
			}
			key := recordKey{change.Table, change.ID}
			for _, other := range p.touching[key] {
				if !p.taken[other.ID] && p.trail.InForce(other) && other.Later(e) && !changeOf(other, key).WorkedOut {
					p.add(other)
					todo = append(todo, other) // which can have changed other records too
				}
			}
		}
	}
}

// removedSince reports whether a record was removed after the oldest of the entries, also by an undo of
// what had added it.
func (p *planner) removedSince(key recordKey) bool {
	oldest := p.out.Entries[len(p.out.Entries)-1]
	return slices.ContainsFunc(p.touching[key], func(e auditlog.Entry) bool {
		return e.Later(oldest) && changeOf(e, key).Removed()
	})
}

// changeOf returns what an entry did to a record it touched.
func changeOf(e auditlog.Entry, key recordKey) auditlog.RecordChange {
	return e.Changes[slices.IndexFunc(e.Changes, func(c auditlog.RecordChange) bool { return recordKey{c.Table, c.ID} == key })]
}

// addFor adds the change that made a record point to one that would be gone, or that removed the one
// it would point to again. It reports whether there is one.
func (p *planner) addFor(l loose) bool {
	if p.out.PutsBack {
		return false
	}
	oldest := p.out.Entries[len(p.out.Entries)-1]
	var newest auditlog.Entry
	consider := func(key recordKey, fits func(auditlog.RecordChange) bool) {
		for _, e := range p.touching[key] {
			if p.taken[e.ID] || !p.trail.InForce(e) || !e.Later(oldest) || newest.ID != "" && !e.Later(newest) {
				continue
			}
			if fits(changeOf(e, key)) {
				newest = e
			}
		}
	}
	consider(l.to, auditlog.RecordChange.Removed)
	if newest.ID == "" {
		consider(recordKey{l.table, l.id}, func(auditlog.RecordChange) bool { return true })
	}
	if newest.ID == "" {
		return false
	}
	p.add(newest)
	return true
}

// unusable returns an entry that cannot be undone whatever the records look like.
func (p *planner) unusable() obstacle {
	for _, e := range p.out.Entries {
		if o := ObstacleOf(e, p.now); o != NoObstacle {
			return obstacle{o, historyTable, e.ID}
		}
	}
	return obstacle{}
}

// ObstacleOf says what about an entry itself is in the way of taking it back at the given time:
// Final, NoValues, TooOld or nothing. ReversalOf and Reverse start with the same question. The
// records can be in the way too, InUse or ChangedSince, and only those two can say so.
func ObstacleOf(e auditlog.Entry, now time.Time) Obstacle {
	switch {
	case e.Final != "":
		return Final
	case len(e.Changes) == 0:
		return NoValues
	case tooOld(e, now):
		return TooOld
	case e.Dropped, !restorable(e.Changes):
		return NoValues
	}
	return NoObstacle
}

// Recorded returns the present contents of a record that an entry changed, or nil when it is gone,
// and whether it is still as that change left it.
func Recorded(r Reader, change auditlog.RecordChange) (raw json.RawMessage, untouched bool, err error) {
	raw, err = r.record(change.Table, change.ID)
	return bytes.Clone(raw), err == nil && check(raw, recordedIn(change), change.Table) == change.After, err
}

// proposalKeyPrefix is the named-value prefix for assistant proposals. Proposals belong to
// conversations (which are allView), so a history entry that only changes proposals cannot be
// undone from Activity without putting the conversation and proposal out of step. Approvals also
// change real household records in the same entry and keep full Activity undo.
const proposalKeyPrefix = "cashflux:proposal:"

func proposalOnly(changes []auditlog.RecordChange) bool {
	return len(changes) > 0 && !slices.ContainsFunc(changes, func(c auditlog.RecordChange) bool {
		return c.Table != Values.table || !strings.HasPrefix(c.ID, proposalKeyPrefix)
	})
}

// restorable reports whether changes have the values an undo needs, in the form this version records
// them. The history also comes from other devices, from backups and from other versions of the app,
// so it is not taken at its word.
func restorable(changes []auditlog.RecordChange) bool {
	if proposalOnly(changes) {
		return false
	}
	seen := make(map[recordKey]bool, len(changes))
	for _, c := range changes {
		key, as := recordKey{c.Table, c.ID}, recordedIn(c)
		if seen[key] || !as.known || as.skip || len(c.Hidden) > 0 {
			return false
		}
		seen[key] = true
		switch {
		case c.Added() && c.Removed():
			return false
		case c.Added():
		case c.Removed():
			if !sameContents(c, as) {
				return false
			}
		default:
			if !validFields(c.Fields, as) {
				return false
			}
		}
	}
	return true
}

// sameContents reports whether a removed record is the one that was there, without anything that this
// version keeps out of the history.
func sameContents(c auditlog.RecordChange, as recordedAs) bool {
	parts, err := partsOf(c.Table, as, c.Record)
	if err != nil || check(c.Record, as, c.Table) != c.Before {
		return false
	}
	for part := range parts {
		if !as.whole && !as.kept[part] && !as.view[part] {
			return false
		}
	}
	return true
}

// validFields reports whether fields are one value without a name where the whole is recorded, and
// otherwise parts that are recorded, each once.
func validFields(fields []auditlog.FieldValues, as recordedAs) bool {
	if as.whole {
		return len(fields) == 1 && fields[0].Key == "" && fields[0].Before != nil && fields[0].After != nil
	}
	seen := make(map[string]bool, len(fields))
	for _, f := range fields {
		if seen[f.Key] || !as.kept[f.Key] || f.Before == nil && f.After == nil {
			return false
		}
		seen[f.Key] = true
	}
	return len(fields) > 0
}

// disturbed returns a record that is not what the entries left behind, or of which nobody can say
// what it would go back to.
//
// By time, each entry on a record starts from what the one before it left. Where one does not, two
// devices changed the record at once or something wrote without an entry. Such a break from the
// oldest of the entries on is in the way. An older one is not, unless the value that lost its place
// there is one that the record has had since the oldest of the entries: then that one may have arrived
// in between, and what the record goes back to is not what we know.
func (p *planner) disturbed() (obstacle, error) {
	if len(p.out.Entries) > 0 {
		oldest := p.out.Entries[len(p.out.Entries)-1]
		for _, w := range p.whole {
			if w.Later(oldest) && p.trail.InForce(w) {
				return obstacle{ChangedSince, historyTable, w.ID}, nil
			}
		}
	}
	seen := make(map[recordKey]bool)
	for _, e := range p.out.Entries { // newest first
		for _, change := range e.Changes {
			key := recordKey{change.Table, change.ID}
			if seen[key] || change.WorkedOut || recordedIn(change).with != "" {
				continue // a value that goes with its record changes without an entry, and is never in the way
			}
			seen[key] = true
			raw, err := p.r.record(key.table, key.id)
			if err != nil {
				return obstacle{}, err
			}
			current := check(raw, recordedOf(key.table, key.id), key.table)
			if current != change.After {
				if !p.mended(key, current) {
					return obstacle{ChangedSince, key.table, key.id}, nil
				}
				p.already = key
			}
			if !p.unbroken(key) {
				return obstacle{ChangedSince, key.table, key.id}, nil
			}
		}
	}
	return obstacle{}, nil
}

// mends reports whether an undo wrote a record that nothing it took back had touched: a reaction with
// Mends did, because of what came back. Such a change stays when an older one is taken back. It is no
// change that somebody made and could undo, and the same reaction looks again.
func (p *planner) mends(e auditlog.Entry, key recordKey) bool {
	return e.IsUndo() && !slices.ContainsFunc(e.Undoes, func(id string) bool {
		undone, known := p.trail.Entry(id)
		return !known || touches(undone, key)
	})
}

// mended reports whether a record is as the last entry on it left it. That is not how the newest of the
// taken ones did when an undo in between mended the record. Everything in between was undone, or it would
// have been taken along, and unbroken makes sure that nothing else is there.
// formal/activity/HistoryMends.tla has the reasons.
func (p *planner) mended(key recordKey, current string) bool {
	chain := p.chain(key)
	return len(chain) > 0 && changeOf(chain[len(chain)-1], key).After == current
}

// putBack returns an undo that is taken back, without what it mended when that has changed since: a
// record that somebody has worked on in the meantime stays as it is.
func (p *planner) putBack(undo auditlog.Entry) (auditlog.Entry, error) {
	var failed error
	undo.Changes = slices.DeleteFunc(slices.Clone(undo.Changes), func(change auditlog.RecordChange) bool {
		key := recordKey{change.Table, change.ID}
		if failed != nil || !p.mends(undo, key) {
			return false
		}
		_, untouched, err := Recorded(p.r, change)
		failed = err
		return !untouched || !p.lastOn(key, undo.ID)
	})
	return undo, failed
}

// chain returns every entry on a record, oldest first.
func (p *planner) chain(key recordKey) []auditlog.Entry {
	return oldestFirst(slices.Clone(p.touching[key]))
}

func (p *planner) unbroken(key recordKey) bool {
	if p.out.PutsBack && !p.lastOn(key, p.out.Entries[0].ID) {
		return false
	}
	chain := p.chain(key)
	since := false         // the oldest entry that is taken back, or anything after it
	var lost, had []string // values that lost their place before it, and those the record has had since
	for i, e := range chain {
		since = since || p.taken[e.ID]
		change := changeOf(e, key)
		if since {
			had = append(had, change.After)
		}
		if i == 0 {
			continue
		}
		if left := changeOf(chain[i-1], key).After; left != change.Before {
			if since {
				return false
			}
			lost = append(lost, left)
		}
	}
	return !slices.ContainsFunc(lost, func(value string) bool { return slices.Contains(had, value) })
}

// apply stages what the records go back to, on a transaction of its own.
func (p *planner) apply() (*Tx, obstacle, error) {
	tx := scratch(p.r, p.now)
	tx.reversing = true
	for _, e := range p.out.Entries { // newest first
		tx.undoes = append(tx.undoes, e.ID)
		for _, change := range e.Changes {
			current, err := tx.record(change.Table, change.ID)
			if err != nil {
				return nil, obstacle{}, err
			}
			if change.WorkedOut && check(current, recordedOf(change.Table, change.ID), change.Table) != change.After {
				continue // it follows others by now, and a reaction with Mends works it out again
			}
			if change.Removed() && current != nil && recordedIn(change).with != "" {
				continue // somebody began anew since
			}
			raw, ok := before(change, current)
			if !ok {
				return nil, obstacle{NoValues, historyTable, e.ID}, nil
			}
			if err := tx.stage(change.Table, change.ID, raw); err != nil {
				return nil, obstacle{}, err
			}
		}
	}
	return tx, obstacle{}, nil
}

// scratch returns a transaction on the data of r that is never committed.
func scratch(r Reader, now time.Time) *Tx {
	view, ok := r.(*View)
	if !ok {
		view = r.(*Tx).view
	}
	return newTx(view, Actor{}, now)
}

// lookValue is the stored look of the app.
const lookValue = "cashflux:look"

// wholeLook reports whether the history has all of a change of the look. Earlier versions kept the accent, the
// size of text, the distances and the movement in the preferences, where the history left them out. Such an
// entry would put back only half of what somebody changed, and say that it was done. A look that has everything
// says how large the text is, and one side of a complete change always does.
func wholeLook(change auditlog.RecordChange, current json.RawMessage) bool {
	sides := []json.RawMessage{change.Record}
	if change.Added() {
		sides = append(sides, current)
	}
	for _, field := range change.Fields {
		sides = append(sides, field.Before, field.After)
	}
	return slices.ContainsFunc(sides, func(side json.RawMessage) bool {
		var text string
		var look struct{ Scale int }
		return json.Unmarshal(side, &text) == nil && json.Unmarshal([]byte(text), &look) == nil && look.Scale > 0
	})
}

// before returns a record as it was before a restorable change, starting from how it is after it. It
// returns false when the values do not make a record that this version can read.
func before(change auditlog.RecordChange, current json.RawMessage) (json.RawMessage, bool) {
	if change.Table == SettingValues.table && change.ID == lookValue && !wholeLook(change, current) {
		return nil, false
	}
	if change.Added() {
		return nil, true
	}
	as := recordedOf(change.Table, change.ID)
	if isValue(change.Table) && (as.whole || change.Removed()) {
		raw := change.Record
		if !change.Removed() {
			raw = change.Fields[0].Before
		}
		var text string
		return raw, json.Unmarshal(raw, &text) == nil
	}
	if change.Removed() {
		_, err := rewriters[change.Table](change.Record)
		return change.Record, err == nil
	}
	parts, err := partsOf(change.Table, as, current)
	if err != nil || parts == nil {
		return nil, false
	}
	for _, field := range change.Fields {
		if field.Before == nil {
			delete(parts, field.Key)
			continue
		}
		parts[field.Key] = field.Before
	}
	raw, err := json.Marshal(parts)
	if err != nil {
		return nil, false
	}
	if isValue(change.Table) {
		raw, err = json.Marshal(string(raw))
	} else {
		raw, err = rewriters[change.Table](raw)
	}
	return raw, err == nil
}
