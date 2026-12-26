// SPDX-License-Identifier: MIT

package keep_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// beforeWin is one window as formal/saved/Before.tla models it, paired with the real keep window.
type beforeWin struct {
	*window
	on     bool
	form   string // "old" or "new"
	gen    string
	before bool // ghost: was open in the new form when GoBack happened
	memory set
}

// beforeModel runs two windows against formal/saved/Before.tla, checking ThereIsAWayBack,
// NothingOldIsLost, and GoingBackHolds after every transition.
type beforeModel struct {
	t         *testing.T
	disk      *disk
	diskForm  string // "old" or "new"
	diskState set
	diskGen   string
	copyState set // nil means None
	copyRaw   string
	oldState  set // ghost: last state in the old form
	undone    bool
	win       [2]*beforeWin
	next      int
}

func newBeforeModel(t *testing.T) *beforeModel {
	t.Helper()
	d := aged(t)
	initState := set{"journal": true, "one": true}
	return &beforeModel{
		t:         t,
		disk:      d,
		diskForm:  "old",
		diskState: initState,
		diskGen:   d.values[saved.GenerationKey],
		oldState:  initState,
		win:       [2]*beforeWin{{}, {}},
	}
}

// saveOld models Before.tla SaveOld: the earlier version writes a new old-form state and leaves copy alone.
func (m *beforeModel) saveOld() {
	m.t.Helper()
	m.next++
	name := fmt.Sprintf("old%02d", m.next)
	nextState := m.diskState.with(name)
	scratch := newDisk()
	tmp := open(m.t, scratch)
	for ev := range nextState {
		tmp.change(m.t, ev)
	}
	ok(m.t, tmp.Save(m.t.Context()))
	agedData := age(scratch.values[saved.DatasetKey])
	gen := scratch.values[saved.GenerationKey]
	maps.DeleteFunc(m.disk.values, func(k, _ string) bool { return strings.HasPrefix(k, saved.RecordPrefix) })
	m.disk.values[saved.DatasetKey] = agedData
	m.disk.values[saved.HeadKey] = ""
	m.disk.values[saved.GenerationKey] = gen
	m.disk.values[saved.BackupKey] = saved.Backup{Workspace: saved.DefaultWorkspace, Checkpoint: agedData}.Encode()
	m.diskForm, m.diskState, m.diskGen = "old", nextState, gen
	m.oldState = nextState
}

// openWin models Before.tla Open(w). Opening writes nothing to disk and clears w from before.
func (m *beforeModel) openWin(i int) {
	m.t.Helper()
	was := maps.Clone(m.disk.values)
	w := open(m.t, m.disk)
	if !maps.Equal(was, m.disk.values) {
		m.t.Fatalf("Open(%d) wrote to disk", i)
	}
	if got, want := w.place.FromEarlier(), m.diskForm == "old"; got != want {
		m.t.Fatalf("Open(%d) FromEarlier = %v, want %v", i, got, want)
	}
	m.win[i] = &beforeWin{
		window: w,
		on:     true,
		form:   m.diskForm,
		gen:    m.diskGen,
		before: false,
		memory: maps.Clone(m.diskState),
	}
}

// closeWin models Before.tla Close(w).
func (m *beforeModel) closeWin(i int) {
	m.win[i] = &beforeWin{}
}

// verifyEarlierStopped checks that a window halted by ErrEarlier refuses every further write.
func (m *beforeModel) verifyEarlierStopped(w *beforeWin) {
	m.t.Helper()
	was := maps.Clone(m.disk.values)
	if err := w.Save(m.t.Context()); err == nil {
		m.t.Fatal("stopped window allowed Save after GoBack")
	}
	if err := w.OpenSaved(m.t.Context(), true); !errors.Is(err, keep.ErrEarlier) {
		m.t.Fatalf("OpenSaved after GoBack = %v, want ErrEarlier", err)
	}
	if err := w.home.RenameBook(m.t.Context(), "boat", "Ship"); err == nil {
		m.t.Fatal("stopped window allowed RenameBook after GoBack")
	}
	if !maps.Equal(was, m.disk.values) {
		m.t.Fatal("stopped window modified disk after GoBack")
	}
}

// saveWin models Before.tla Save(w), including atomic failure (Together) and stale-gen refusal (Stays).
func (m *beforeModel) saveWin(i int, fails bool) string {
	m.t.Helper()
	w := m.win[i]
	m.next++
	name := fmt.Sprintf("new%02d", m.next)
	was := maps.Clone(m.disk.values)
	w.change(m.t, name)
	w.memory = w.memory.with(name)
	if fails {
		m.disk.fails = keep.ErrFull
		err := w.Save(m.t.Context())
		m.disk.fails = nil
		if err == nil {
			m.t.Fatal("Save succeeded despite ErrFull")
		}
		if !maps.Equal(was, m.disk.values) {
			m.t.Fatal("Together violated: failed Save modified disk")
		}
		// Recover window to clean saved state via retry or close later; here we roll back the local test state by closing.
		m.win[i] = &beforeWin{}
		return "saveFailed"
	}
	err := w.Save(m.t.Context())
	if w.gen != m.diskGen {
		if !maps.Equal(was, m.disk.values) {
			m.t.Fatal("stale Save modified disk")
		}
		if w.form == "new" && m.diskForm == "old" {
			if !errors.Is(err, keep.ErrEarlier) {
				m.t.Fatalf("Stays violated: stale new-form Save over old disk = %v, want ErrEarlier", err)
			}
			m.verifyEarlierStopped(w)
			m.win[i] = &beforeWin{}
			return "saveStaleEarlier"
		}
		// Stale generation against same/newer form halts with unsaved changes; close it cleanly.
		if w.Status().State != settings.SavingStopped {
			m.t.Fatalf("stale Save left state %v, want SavingStopped", w.Status().State)
		}
		m.win[i] = &beforeWin{}
		return "saveStale"
	}
	ok(m.t, err)
	wasOld := m.diskForm == "old"
	if w.before && wasOld {
		m.undone = true
	}
	if wasOld {
		m.copyState = maps.Clone(m.oldState)
		m.copyRaw = m.disk.values[saved.BeforeName(earlier, saved.DefaultWorkspace)]
	} else if got := m.disk.values[saved.BeforeName(earlier, saved.DefaultWorkspace)]; got != m.copyRaw {
		m.t.Fatal("Once violated: subsequent new-form Save modified the Before copy")
	}
	m.diskForm = "new"
	m.diskState = maps.Clone(w.memory)
	m.diskGen = m.disk.values[saved.GenerationKey]
	w.form = "new"
	w.gen = m.diskGen
	if wasOld {
		return "saveFirst"
	}
	return "saveAgain"
}

// followWin models Before.tla Follow(w). With Stays=TRUE, a new-form window finding old disk stops.
func (m *beforeModel) followWin(i int) string {
	m.t.Helper()
	w := m.win[i]
	was := maps.Clone(m.disk.values)
	err := w.Elsewhere(m.t.Context())
	if w.form == "new" && m.diskForm == "old" {
		if !errors.Is(err, keep.ErrEarlier) {
			m.t.Fatalf("Stays violated: Follow over old disk = %v, want ErrEarlier", err)
		}
		if got := w.Status(); got.State != settings.SavingStopped || got.Trouble != settings.TroubleEarlier {
			m.t.Fatalf("Follow over old disk status = %+v, want SavingStopped/TroubleEarlier", got)
		}
		if !maps.Equal(was, m.disk.values) {
			m.t.Fatal("Follow over old disk modified disk")
		}
		m.verifyEarlierStopped(w)
		m.win[i] = &beforeWin{}
		return "followEarlier"
	}
	ok(m.t, err)
	w.form = m.diskForm
	w.gen = m.diskGen
	w.memory = maps.Clone(m.diskState)
	w.shows(m.t, m.diskState.String())
	return "followNormal"
}

// goBack models Before.tla GoBack: restores the earlier form from the Before copy with a fresh generation.
func (m *beforeModel) goBack() {
	m.t.Helper()
	b, there := m.disk.before(m.t, saved.DefaultWorkspace)
	if !there {
		m.t.Fatal("GoBack called without a Before copy")
	}
	plain, _, _, err := saved.Snapshot{Values: b.Values, Workspace: saved.DefaultWorkspace}.Recover()
	ok(m.t, err)
	// Simulate the earlier binary's saved.GoBack, which exports recovered journals at schemaVersion=earlier.
	plain = age(plain)
	if got := saved.Version(plain); got != earlier {
		m.t.Fatalf("recovered Before copy has schema version %d, want %d", got, earlier)
	}
	var journal []string
	for name := range m.disk.values {
		if strings.HasPrefix(name, saved.RecordPrefix) {
			journal = append(journal, name)
		}
	}
	m.next++
	gen := fmt.Sprintf("goback-%d", m.next)
	whole := saved.WholeAsItWas(saved.DefaultWorkspace, m.disk.values[saved.OwnerKey], gen, []byte(plain), journal)
	for name, val := range whole {
		if val == "" {
			delete(m.disk.values, name)
		} else {
			m.disk.values[name] = val
		}
	}
	for _, w := range m.win {
		if w.on && w.form == "new" {
			w.before = true
		}
	}
	m.diskForm = "old"
	m.diskState = maps.Clone(m.copyState)
	m.diskGen = gen
}

// check verifies all three formal/saved/Before.tla invariants against the real disk and windows.
func (m *beforeModel) check(step string) {
	m.t.Helper()
	// GoingBackHolds: ~undone
	if m.undone {
		m.t.Fatalf("after %s: GoingBackHolds violated", step)
	}
	gotVer := saved.Version(m.disk.values[saved.DatasetKey])
	if m.diskForm == "new" {
		if gotVer != store.SchemaVersion {
			m.t.Fatalf("after %s: disk version = %d, want %d", step, gotVer, store.SchemaVersion)
		}
		// ThereIsAWayBack: (Idle /\ disk.form = "new") => copy = old
		b, there := m.disk.before(m.t, saved.DefaultWorkspace)
		if !there || b.Version != earlier {
			m.t.Fatalf("after %s: ThereIsAWayBack violated: before=%v ver=%d", step, there, b.Version)
		}
		m.disk.restored(m.t, saved.DefaultWorkspace).holds(m.t, m.oldState.String())
		if at, err := keep.NewPlace(m.disk, nil).Before(m.t.Context()); err != nil || at.IsZero() {
			m.t.Fatalf("after %s: Place.Before = (%v, %v), want non-zero", step, at, err)
		}
	} else {
		// NothingOldIsLost: disk.form = "old" => disk.state = old
		if gotVer != earlier {
			m.t.Fatalf("after %s: old disk version = %d, want %d", step, gotVer, earlier)
		}
		m.disk.holds(m.t, m.oldState.String())
	}
	m.disk.holds(m.t, m.diskState.String())
}

// TestBeforeWalksModel runs randomized interleavings of formal/saved/Before.tla across two real
// keep windows and checks ThereIsAWayBack, NothingOldIsLost, and GoingBackHolds after every step.
func TestBeforeWalksModel(t *testing.T) {
	happened := map[string]int{}
	for seed := range uint64(16) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 755))
			m := newBeforeModel(t)
			m.check("init")
			for range 50 {
				step := m.step(r)
				if step == "" {
					continue
				}
				happened[step]++
				m.check(step)
			}
		})
	}
	for _, want := range []string{"saveOld", "open", "close", "saveFirst", "saveAgain", "saveFailed", "saveStaleEarlier", "followNormal", "followEarlier", "goBack"} {
		if happened[want] < 2 {
			t.Errorf("%q happened only %d times", want, happened[want])
		}
	}
}

func (m *beforeModel) step(r *rand.Rand) string {
	i := r.IntN(2)
	w := m.win[i]
	switch r.IntN(10) {
	case 0:
		if m.diskForm == "old" {
			m.saveOld()
			return "saveOld"
		}
	case 1, 2:
		if !w.on {
			m.openWin(i)
			return "open"
		}
	case 3:
		if w.on {
			m.closeWin(i)
			return "close"
		}
	case 4, 5:
		if w.on {
			return m.saveWin(i, r.IntN(5) == 0)
		}
	case 6, 7:
		if w.on && w.gen != m.diskGen {
			return m.followWin(i)
		}
	case 8, 9:
		if m.diskForm == "new" && m.copyState != nil {
			m.goBack()
			return "goBack"
		}
	}
	return ""
}

// TestBeforeModelGuards verifies each broken-config guard of formal/saved/Before.tla directly:
// Together (no-together), Once (no-once), and Stays (no-stays), plus saved.GoBack round-trip.
func TestBeforeModelGuards(t *testing.T) {
	t.Run("Together and Once", func(t *testing.T) {
		m := newBeforeModel(t)
		m.openWin(0)
		m.saveWin(0, true) // fails atomically -> neither dataset nor Before written
		m.check("failed first save")
		if _, there := m.disk.before(t, saved.DefaultWorkspace); there {
			t.Fatal("Together violated: failed first save left a Before copy")
		}
		m.openWin(0)
		if got := m.saveWin(0, false); got != "saveFirst" {
			t.Fatalf("got %q, want saveFirst", got)
		}
		m.check("first save")
		// Second save (journal path) and second window save must not disturb the copy (Once).
		if got := m.saveWin(0, false); got != "saveAgain" {
			t.Fatalf("got %q, want saveAgain", got)
		}
		m.openWin(1)
		if got := m.saveWin(1, false); got != "saveAgain" {
			t.Fatalf("got %q, want saveAgain", got)
		}
		m.check("subsequent saves")
	})

	t.Run("Stays keeps old window following while stopping new window", func(t *testing.T) {
		m := newBeforeModel(t)
		m.openWin(0)
		m.openWin(1) // w1 stays on old form
		m.saveWin(0, false)
		m.goBack()
		m.check("after goBack")
		// w0 was on new form -> Follow must stop it with ErrEarlier (Stays).
		if got := m.followWin(0); got != "followEarlier" {
			t.Fatalf("w0 follow = %q, want followEarlier", got)
		}
		// w1 was never on new form -> Follow succeeds onto the restored old form.
		if got := m.followWin(1); got != "followNormal" {
			t.Fatalf("w1 follow = %q, want followNormal", got)
		}
		m.check("after w1 follow")
	})

	t.Run("saved.GoBack restores Before copy", func(t *testing.T) {
		m := newBeforeModel(t)
		m.openWin(0)
		m.saveWin(0, false)
		// saved.GoBack runs on the earlier binary (whose SchemaVersion == earlier), so re-key for it.
		raw := m.disk.values[saved.BeforeName(earlier, saved.DefaultWorkspace)]
		var b saved.Before
		ok(t, json.Unmarshal([]byte(raw), &b))
		now := maps.Clone(m.disk.values)
		delete(now, saved.BeforeName(earlier, saved.DefaultWorkspace))
		now[saved.BeforeName(store.SchemaVersion, saved.DefaultWorkspace)] = raw
		back, err := saved.GoBack(now, "goback-direct", "rec-1")
		ok(t, err)
		if back[saved.BeforeName(store.SchemaVersion, saved.DefaultWorkspace)] != "" {
			t.Error("GoBack did not clear the Before copy it restored")
		}
		if back[saved.RecoveryPrefix+"rec-1"] == "" {
			t.Error("GoBack did not keep a recovery copy of the newer state")
		}
	})
}
