// SPDX-License-Identifier: MIT

package kernel_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// model does to the program what formal/activity/History.tla does to its variables, with the same
// names. Its category "t" stands under "a" and must not be left without it.
type model struct {
	*testing.T
	f       *kerneltest.Fixture
	dice    dice
	mixed   bool // something was written by somebody else
	outside bool // writes without an entry instead of changes from other devices, as in History.outside.cfg
	at      string

	shown       []string // the entries that the person was told will be taken back
	asked       string   // the entry they looked at
	landed      []landed // every write in the order it happened
	taken       map[string]bool
	undos       map[string]bool
	undone, put int
	refused     map[string]int
}

type landed struct {
	id           string // empty for a write without an entry
	at           time.Time
	change, left values
}

// values are the names of the two categories, "" for one that is not there.
type values map[string]string

func (v values) dangling() bool { return v["t"] != "" && v["a"] == "" }

func named(id, name string) domain.Category {
	c := domain.Category{ID: id, Name: name}
	if id == "t" {
		c.ParentID = "a"
	}
	return c
}

func (m *model) db() values {
	out := values{}
	for _, c := range kerneltest.All(m.T, m.f, kernel.Categories) {
		out[c.ID] = c.Name
	}
	return out
}

func (m *model) land(id string, at time.Time, change values) {
	m.landed = append(m.landed, landed{id, at, change, m.db()})
}

// Command is one change, or two at once. What starts it makes no difference to the history.
func (m *model) command() {
	db, next, change := m.db(), values{}, values{}
	for _, id := range []string{"a", "t"} {
		if next[id] = []string{"", "1", "2"}[m.dice.roll(3)]; next[id] != db[id] {
			change[id] = next[id]
		}
	}
	if next.dangling() {
		return
	}
	ctx, kinds := m.Context(), []kernel.CauseKind{"", kernel.CauseRule, kernel.CauseAssistant}
	cause := kinds[m.dice.roll(len(kinds))]
	if cause != "" {
		ctx = kernel.Through(ctx, kernel.Cause{Kind: cause, ID: "it"})
	}
	before := len(entries(m.T, m.f))
	receipt, err := m.f.Do(ctx, kernel.Command{Name: "test.model", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, id := range slices.Sorted(maps.Keys(change)) {
			err := kernel.Put(tx, kernel.Categories, named(id, change[id]))
			if change[id] == "" {
				_, err = kernel.Delete(tx, kernel.Categories, id)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}})
	if err != nil {
		m.Fatalf("%s: %v", m.at, err)
	}
	now := entries(m.T, m.f)
	if len(change) == 0 {
		if len(now) != before || receipt.EntryID != "" {
			m.Fatalf("%s: a command that changed nothing is in the history", m.at)
		}
		return
	}
	i := slices.IndexFunc(now, func(e auditlog.Entry) bool { return e.ID == receipt.EntryID })
	if len(now) != before+1 || i < 0 || now[i].Cause != string(cause) {
		m.Fatalf("%s: %d entries became %d, started by %q", m.at, before, len(now), cause)
	}
	m.land(receipt.EntryID, m.f.Now(), change)
}

// Outside writes without an entry, as old code does. It does so once, as in the model: two such writes
// can leave the very value that was there, and nobody can see that.
func (m *model) write() {
	id, name := []string{"a", "t"}[m.dice.roll(2)], []string{"1", "2"}[m.dice.roll(2)]
	db := m.db()
	if m.mixed || db[id] == name || id == "t" && db["a"] == "" {
		return
	}
	kerneltest.Seed(m.T, m.f, kernel.Categories, named(id, name))
	m.mixed = true
	m.land("", m.f.Now(), values{id: name})
}

// Arrive brings the change of a device that had seen only the first writes, together with its entry.
func (m *model) arrive() {
	id, name := []string{"a", "t"}[m.dice.roll(2)], []string{"1", "2"}[m.dice.roll(2)]
	seen, was, at := m.dice.roll(len(m.landed)+1), "", m.f.Now().AddDate(0, 0, -1)
	if seen > 0 {
		was, at = m.landed[seen-1].left[id], m.landed[seen-1].at.Add(time.Second)
	}
	if was == name || id == "t" && m.db()["a"] == "" {
		return
	}
	raw := func(name string) json.RawMessage {
		if name == "" {
			return nil
		}
		out, err := json.Marshal(named(id, name))
		if err != nil {
			m.Fatal(err)
		}
		return out
	}
	entry := auditlog.Entry{ID: fmt.Sprintf("away-%d", len(m.landed)), At: at, Command: "test.model", Needs: "records",
		Changes: kernel.Describe([]kernel.Change{{Table: "categories", ID: id, Before: raw(was), After: raw(name)}})}
	kerneltest.Seed(m.T, m.f, kernel.Categories, named(id, name))
	kerneltest.Seed(m.T, m.f, kernel.History, entry)
	m.mixed = true
	m.land(entry.ID, at, values{id: name})
}

// Show opens an entry, which says what will be taken back.
func (m *model) show() {
	if all := entries(m.T, m.f); len(all) > 0 {
		m.asked = all[m.dice.roll(len(all))].ID
		m.shown = ids(reversal(m.T, m.f, m.asked).Entries)
	}
}

var errNotShown = errors.New("not what was shown")

// Press takes back what was shown, or nothing.
func (m *model) press() {
	before, puts := m.db(), false
	receipt, err := m.f.Reverse(m.Context(), m.asked, func(_ *kernel.Tx, plan kernel.Reversal) error {
		puts = plan.PutsBack
		if !slices.Equal(ids(plan.Entries), m.shown) {
			return errNotShown
		}
		return nil
	})
	if err != nil {
		if !errors.Is(err, kernel.ErrInvalid) && !errors.Is(err, errNotShown) {
			m.Fatalf("%s: %v", m.at, err)
		}
		m.refused[problem(err)]++
		return
	}
	if !receipt.Changed() {
		return
	}
	change := values{}
	for _, c := range receipt.Changes {
		change[c.ID] = m.db()[c.ID]
	}
	m.land(receipt.EntryID, m.f.Now(), change)
	if puts {
		m.put++
		return
	}
	m.undone++
	m.undos[receipt.EntryID] = true
	for _, id := range m.shown {
		m.taken[id] = true
	}
	if m.dice.roll(3) > 0 {
		return
	}

	// Undo, then redo at once: the data is what it was.
	m.f.Clock.Set(m.f.Now().Add(2 * time.Second))
	back, err := m.f.Reverse(m.Context(), receipt.EntryID, yes)
	if m.mixed && problem(err) == kernel.ProblemUndo+string(kernel.ChangedSince) {
		m.refused["at once"]++ // nobody can say which of two writes at the same time came last
		return
	}
	if err != nil {
		m.Fatalf("%s: what was undone cannot be put back at once: %v", m.at, err)
	}
	if got := m.db(); !maps.Equal(got, before) {
		m.Fatalf("%s: undone and put back it is %v, before it was %v", m.at, got, before)
	}
	m.put++
	for id := range change {
		change[id] = before[id]
	}
	m.land(back.EntryID, m.f.Now(), change)
}

// trace writes down what happened, for somebody who has to find out why.
func (m *model) trace() {
	for _, l := range m.landed {
		m.Logf("%q at %s wrote %v, which left %v; taken back %v, an undo %v", l.id, l.at.Format(time.TimeOnly), l.change, l.left, m.taken[l.id], m.undos[l.id])
	}
	for _, e := range entries(m.T, m.f) {
		m.Logf("entry %s at %s %s %v: %+v", e.ID, e.At.Format(time.TimeOnly), e.Action, e.Undoes, e.Changes)
	}
}

// check holds the invariants of the model against the program.
func (m *model) check() {
	want := values{}
	written := map[string]bool{}
	for _, l := range m.landed {
		if l.id != "" {
			written[l.id] = true
		}
		if m.taken[l.id] || m.undos[l.id] {
			continue
		}
		maps.Copy(want, l.change)
	}
	maps.DeleteFunc(want, func(_, name string) bool { return name == "" })
	db := m.db()
	if !maps.Equal(db, want) {
		m.trace()
		m.Fatalf("%s: ExactlyWhatIsInForce: the household has %v, the changes in force make %v", m.at, db, want)
	}
	if db.dangling() {
		m.Fatalf("%s: NoLooseEnds: %v", m.at, db)
	}
	all := entries(m.T, m.f)
	trail := auditlog.NewTrail(all)
	for _, e := range all {
		if !written[e.ID] {
			m.Fatalf("%s: HistoryComplete: nobody made %s", m.at, e.ID)
		}
		if want := !m.undos[e.ID] && !m.taken[e.ID]; trail.InForce(e) != want {
			m.Fatalf("%s: HistoryTrue: %s is in force %v, want %v", m.at, e.ID, !want, want)
		}
	}
	if len(all) != len(written) {
		m.Fatalf("%s: HistoryComplete: %d entries for %d changes", m.at, len(all), len(written))
	}
}

// The steps of formal/activity/History.tla in random orders, done by the program itself, with the
// invariants of the model checked after each one (#436).
func TestTheHistoryKeepsWhatItsModelSays(t *testing.T) {
	undone, put, refused := 0, 0, map[string]int{}
	for seed := range uint64(3000) {
		m := &model{T: t, f: kerneltest.New(t), dice: dice(seed), outside: seed%4 == 0, taken: map[string]bool{}, undos: map[string]bool{}, refused: refused}
		for step := range 16 {
			m.at = fmt.Sprintf("seed %d, step %d", seed, step)
			m.f.Clock.Set(m.f.Now().Add(2 * time.Second))
			switch roll := m.dice.roll(12); {
			case roll < 4:
				m.command()
			case roll < 6 && m.outside:
				m.write()
			case roll < 6:
				m.arrive()
			case roll < 8 || m.shown == nil:
				m.show()
			case roll == 8: // the app was closed, and forgets what is on the screen
				m.shown = nil
			default:
				m.press()
				m.shown = nil
			}
			m.check()
		}
		undone, put = undone+m.undone, put+m.put
	}
	t.Logf("%d undone, %d put back, refused %v", undone, put, refused)
	for _, why := range []string{kernel.ProblemUndo + string(kernel.ChangedSince), errNotShown.Error()} {
		if refused[why] == 0 {
			t.Errorf("no undo was refused with %q", why)
		}
	}
	if undone < 200 || put < 50 {
		t.Errorf("only %d undone and %d put back", undone, put)
	}
}

// Another device had given a record the same name as the change that is undone, and its change arrived
// after that one. What the record goes back to is then not known, though somebody changed it since.
func TestAnUndoDoesNotTakeBackTheSameValueOfAnotherDevice(t *testing.T) {
	for _, theirs := range []string{"2", "4"} {
		m := &model{T: t, f: kerneltest.New(t)}
		do(t, m.f, put("test.add", named("a", "1")))
		renamed := do(t, m.f, rename("a", func(string) string { return "2" }))
		raw, err := json.Marshal(named("a", theirs))
		if err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, m.f, kernel.History, auditlog.Entry{ID: "away", At: m.f.Now().Add(-time.Hour), Command: "test.add", Needs: "records",
			Changes: kernel.Describe([]kernel.Change{{Table: "categories", ID: "a", After: raw}})})
		do(t, m.f, rename("a", func(string) string { return "3" }))
		want := kernel.NoObstacle
		if theirs == "2" { // one that was never seen here lost its place for good
			want = kernel.ChangedSince
		}
		if got := reversal(t, m.f, renamed.EntryID).Obstacle; got != want {
			t.Errorf("theirs was %q: the obstacle is %q, want %q", theirs, got, want)
		}
	}
}
