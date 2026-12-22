// SPDX-License-Identifier: MIT

package kernel

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
)

// draft prepares a command's entry. Its id and time stay the same when the command has to start
// over because other data arrived.
func (k *Kernel) draft(cmd Command, now time.Time) entryDraft {
	d := entryDraft{id: NewID(), at: now, undoes: cmd.undoes}
	if !d.at.After(k.entryAt) {
		d.at = k.entryAt.Add(1)
	}
	if len(cmd.undoes) > 0 {
		d.action = auditlog.ActionUndone
		if cmd.putsBack {
			d.action = auditlog.ActionRedone
		}
		d.id = auditlog.UndoID(d.action, cmd.undoes...)
	}
	return d
}

// Undo reverses a command that was just run, and nothing else. It changes nothing and returns
// ErrConflict if any record the command wrote has been changed since, or if it was undone already.
// When a record that stays would point to one that is gone, the error is also an InvalidError with
// the code of InUse. Reactions do not run; invariants do. Undoing the returned receipt is a redo.
func (k *Kernel) Undo(ctx context.Context, receipt Receipt) (Receipt, error) {
	if !receipt.Changed() {
		return Receipt{}, nil
	}
	cmd := Command{Name: receipt.Command + ".undo", Needs: receipt.needs, putsBack: receipt.takesBack}
	if receipt.EntryID != "" {
		cmd.undoes = []string{receipt.EntryID}
	}
	cmd.Plan = func(tx *Tx) error {
		removed := make(map[recordKey]bool)
		if receipt.EntryID != "" {
			var err error
			if removed, err = onlyOwn(tx, receipt); err != nil {
				return err
			}
		}
		for _, change := range receipt.Changes {
			current, err := tx.record(change.Table, change.ID)
			if err != nil {
				return err
			}
			if !sameRecord(current, change.After) {
				return recordError(ErrConflict, change.Table, change.ID)
			}
		}
		if err := tx.reverse(receipt.Changes); err != nil {
			return err
		}
		found, err := loosened(tx)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(found, func(l loose) bool { return !l.absent || removed[l.to] }) {
			return fmt.Errorf("%w: %w", ErrConflict, InUse.err())
		}
		return nil
	}
	return k.Do(ctx, cmd)
}

// onlyOwn checks that a receipt has the last word on its records, and still stands. That they look
// the same is not enough: somebody can have changed them and changed them back (#594). It returns
// the records that were removed since.
func onlyOwn(tx *Tx, receipt Receipt) (map[recordKey]bool, error) {
	entries, err := List(tx, History)
	if err != nil {
		return nil, err
	}
	trail := auditlog.NewTrail(entries)
	own, ok := trail.Entry(receipt.EntryID)
	if !ok {
		return nil, recordError(ErrConflict, historyTable, receipt.EntryID)
	}
	standing, undone := trail.Standing(own.ID)
	if receipt.takesBack && len(own.Undoes) > 0 {
		// The undo itself is still the last word when the change it took back stands undone by it.
		standing, undone = trail.Standing(own.Undoes[0])
		undone = !undone
	}
	if undone || standing.ID != own.ID {
		return nil, recordError(ErrConflict, historyTable, own.ID)
	}
	removed := make(map[recordKey]bool)
	written := make(map[recordKey]bool, len(receipt.Changes))
	for _, change := range receipt.Changes {
		written[recordKey{change.Table, change.ID}] = true
	}
	for _, e := range entries {
		if !trail.InForce(e) || !e.Later(own) {
			continue
		}
		for _, change := range e.Changes {
			key := recordKey{change.Table, change.ID}
			if written[key] {
				return nil, recordError(ErrConflict, change.Table, change.ID)
			}
			if change.Removed() {
				removed[key] = true
			}
		}
	}
	return removed, nil
}

// reverse stages the opposite of changes. Reactions stay out of it.
func (tx *Tx) reverse(changes []Change) error {
	tx.reversing = true
	for _, change := range changes {
		if err := tx.stage(change.Table, change.ID, change.Before); err != nil {
			return err
		}
	}
	return nil
}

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
		for _, change := range e.Changes {
			key := recordKey{change.Table, change.ID}
			p.touching[key] = append(p.touching[key], e)
		}
	}
	p.out = Reversal{Entries: []auditlog.Entry{target}, PutsBack: undone}
	if err := p.plan(); err != nil {
		return Reversal{}, err
	}
	return p.out, nil
}

type planner struct {
	r        Reader
	now      time.Time
	trail    auditlog.Trail
	touching map[recordKey][]auditlog.Entry // every entry on a record
	taken    map[string]bool                // the ids of out.Entries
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
			p.out.Changes = tx.changes()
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
// back takes nothing along.
func (p *planner) addLater() {
	if p.out.PutsBack {
		return
	}
	for todo := slices.Clone(p.out.Entries); len(todo) > 0; {
		e := todo[0]
		todo = todo[1:]
		for _, change := range e.Changes {
			for _, other := range p.touching[recordKey{change.Table, change.ID}] {
				if !p.taken[other.ID] && p.trail.InForce(other) && other.Later(e) {
					p.add(other)
					todo = append(todo, other) // which can have changed other records too
				}
			}
		}
	}
}

// removedSince reports whether a change in force has removed a record after the oldest of the entries.
func (p *planner) removedSince(key recordKey) bool {
	oldest := p.out.Entries[len(p.out.Entries)-1]
	return slices.ContainsFunc(p.touching[key], func(e auditlog.Entry) bool {
		return p.trail.InForce(e) && e.Later(oldest) && changeOf(e, key).Removed()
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
		switch {
		case len(e.Changes) == 0:
			return obstacle{NoValues, historyTable, e.ID}
		case tooOld(e, p.now):
			return obstacle{TooOld, historyTable, e.ID}
		case e.Dropped, !restorable(e.Changes):
			return obstacle{NoValues, historyTable, e.ID}
		}
	}
	return obstacle{}
}

// restorable reports whether changes have the values an undo needs, in the form this version records
// them. The history also comes from other devices, from backups and from other versions of the app,
// so it is not taken at its word.
func restorable(changes []auditlog.RecordChange) bool {
	seen := make(map[recordKey]bool, len(changes))
	for _, c := range changes {
		key, as := recordKey{c.Table, c.ID}, recordedOf(c.Table, c.ID)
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
// there is the one the record has now: then that one may have arrived last, and it is not ours.
func (p *planner) disturbed() (obstacle, error) {
	seen := make(map[recordKey]bool)
	for _, e := range p.out.Entries { // newest first
		for _, change := range e.Changes {
			key := recordKey{change.Table, change.ID}
			if seen[key] {
				continue
			}
			seen[key] = true
			raw, err := p.r.record(key.table, key.id)
			if err != nil {
				return obstacle{}, err
			}
			current := check(raw, recordedOf(key.table, key.id), key.table)
			if current != change.After || !p.unbroken(key, current) {
				return obstacle{ChangedSince, key.table, key.id}, nil
			}
		}
	}
	return obstacle{}, nil
}

func (p *planner) unbroken(key recordKey, current string) bool {
	chain := slices.Clone(p.touching[key])
	slices.SortFunc(chain, func(a, b auditlog.Entry) int {
		if a.Later(b) {
			return 1
		}
		return -1
	})
	reached := false // the oldest entry that is taken back, or anything after it
	for i, e := range chain {
		reached = reached || p.taken[e.ID]
		if p.out.PutsBack && i > 0 && p.taken[chain[i-1].ID] {
			return false // something came after the undo
		}
		if i == 0 {
			continue
		}
		left := changeOf(chain[i-1], key).After
		if left != changeOf(e, key).Before && (reached || left == current) {
			return false
		}
	}
	return true
}

// apply stages what the records go back to, on a transaction of its own.
func (p *planner) apply() (*Tx, obstacle, error) {
	tx := scratch(p.r, p.now)
	for _, e := range p.out.Entries { // newest first
		for _, change := range e.Changes {
			current, err := tx.record(change.Table, change.ID)
			if err != nil {
				return nil, obstacle{}, err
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

// before returns a record as it was before a restorable change, starting from how it is after it. It
// returns false when the values do not make a record that this version can read.
func before(change auditlog.RecordChange, current json.RawMessage) (json.RawMessage, bool) {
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

// Reverse undoes an entry of the history, however old, together with those that have to go with it,
// or puts it back when it is undone. It is one command with one entry. agree sees what it will do and
// refuses with an error, for example because the person was shown something else. Whoever may not run
// one of the commands gets ErrForbidden, and an Obstacle gives an InvalidError.
func (k *Kernel) Reverse(ctx context.Context, entryID string, agree func(tx *Tx, reversal Reversal) error) (Receipt, error) {
	reversal, err := Query(ctx, k, func(r Reader) (Reversal, error) { return ReversalOf(r, k.Now(), entryID) })
	if err != nil {
		return Receipt{}, err
	}
	if reversal.Obstacle != NoObstacle {
		return Receipt{}, reversal.Obstacle.err()
	}
	cmd := Command{Name: "history.undo", Needs: EditOwn, putsBack: reversal.PutsBack}
	for _, e := range reversal.Entries {
		cmd.undoes = append(cmd.undoes, e.ID)
		needs := AccessOf(e, k.Actor())
		if !k.Allows(needs) {
			return Receipt{}, fmt.Errorf("%w (%s)", ErrForbidden, e.Command)
		}
		// The undo needs what the strictest of them needed, also when it is itself undone.
		if cmd.Needs == EditOwn || needs == ManageMembers {
			cmd.Needs = needs
		}
	}
	cmd.Plan = func(tx *Tx) error {
		now, err := ReversalOf(tx, tx.Now(), entryID)
		if err != nil {
			return err
		}
		same := slices.EqualFunc(now.Entries, reversal.Entries, func(a, b auditlog.Entry) bool { return a.ID == b.ID })
		if !same || now.PutsBack != reversal.PutsBack {
			return recordError(ErrConflict, historyTable, entryID)
		}
		if now.Obstacle != NoObstacle {
			return now.Obstacle.err()
		}
		if err := tx.reverse(opposite(now.Changes)); err != nil {
			return err
		}
		return agree(tx, now)
	}
	return k.Do(ctx, cmd)
}

// opposite returns changes with before and after exchanged.
func opposite(changes []Change) []Change {
	out := make([]Change, len(changes))
	for i, c := range changes {
		out[i] = Change{Table: c.Table, ID: c.ID, Before: c.After, After: c.Before}
	}
	return out
}
