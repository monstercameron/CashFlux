// SPDX-License-Identifier: MIT

package keep_test

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// start is the start of a version that was just installed. It counts once it is noted.
type start struct {
	asked chan struct{} // gets one for everybody who waits
	begun chan struct{}
	note  func()
}

func newStart() *start {
	s := &start{asked: make(chan struct{}, 100), begun: make(chan struct{})}
	s.note = sync.OnceFunc(func() { close(s.begun) })
	return s
}

func (s *start) ready(ctx context.Context) error {
	select {
	case <-s.begun:
		return nil
	default:
	}
	s.asked <- struct{}{}
	select {
	case <-s.begun:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// starting is a window on d whose start is not noted. It has asked for the household.
func starting(t *testing.T, d *disk, k *key) (*window, *start, error) {
	t.Helper()
	s := newStart()
	w := closedUntil(t, keep.NewPlace(d, nil).WithKey(k), s.ready)
	return w, s, w.open(t)
}

// Whoever wants to write waits, and does it when the start is noted.
func TestNothingIsWrittenBeforeTheStart(t *testing.T) {
	nothing := func(*disk) {}
	for name, test := range map[string]struct {
		spoil func(*disk)
		act   func(*testing.T, *window) error
	}{
		"a save": {nothing, func(t *testing.T, w *window) error { return w.Save(t.Context()) }},
		"a save by the clock": {nothing, func(t *testing.T, w *window) error {
			w.clock.ring(t)
			return nil
		}},
		"a save before the page is loaded again": {nothing, func(t *testing.T, w *window) error { return w.SaveAll(t.Context()) }},
		"a setting":                              {nothing, func(_ *testing.T, w *window) error { return w.place.Set(map[string]string{"cashflux:prefs": "x"}) }},
		"another workspace":                      {nothing, func(t *testing.T, w *window) error { return w.home.AddBook(t.Context(), "car", "Car") }},
		"a new passcode":                         {nothing, func(t *testing.T, w *window) error { return w.setCode(t, "new code") }},
		"a new passcode past the keeper": {nothing, func(t *testing.T, w *window) error {
			err := w.place.ChangeLock(t.Context(), func(map[string]string, string, string) (*saved.LockChange, error) { return nil, errDamaged })
			if errors.Is(err, errDamaged) {
				return w.place.Set(map[string]string{"cashflux:prefs": "x"}) // so that there is something to see
			}
			return err
		}},
		"starting over": {func(d *disk) { d.damaged[saved.DatasetKey], d.damaged[saved.BackupKey] = true, true },
			func(t *testing.T, w *window) error { return w.StartOver(t.Context()) }},
		"starting over past the keeper": {func(d *disk) { d.damaged[saved.DatasetKey], d.damaged[saved.BackupKey] = true, true },
			func(t *testing.T, w *window) error { return w.place.StartOver(t.Context(), []byte("{}")) }},
	} {
		t.Run(name, func(t *testing.T) {
			d := aged(t)
			test.spoil(d)
			before, writes := maps.Clone(d.values), d.writes
			w, s, err := starting(t, d, &key{})
			if err != nil && !errors.Is(err, keep.ErrDamaged) {
				t.Fatal(err)
			}
			w.change(t, "two")
			done := make(chan error, 1)
			go func() { done <- test.act(t, w) }()
			<-s.asked
			d.mu.Lock()
			same := maps.Equal(before, d.values) && d.writes == writes
			d.mu.Unlock()
			if !same {
				t.Error("something was written")
			}
			s.note()
			ok(t, <-done)
			if maps.Equal(before, d.values) {
				t.Error("nothing is written after the start")
			}
		})
	}
}

// A window that does not save anyway says so at once.
func TestAClosedPlaceDoesNotWait(t *testing.T) {
	d := aged(t)
	d.unread = errDamaged
	w, s, err := starting(t, d, &key{})
	if !errors.Is(err, errDamaged) {
		t.Fatal(err)
	}
	if err := w.place.Set(map[string]string{"cashflux:prefs": "x"}); !errors.Is(err, keep.ErrClosed) {
		t.Errorf("Set = %v", err)
	}
	if err := w.place.ChangeLock(t.Context(), nil); !errors.Is(err, keep.ErrClosed) {
		t.Errorf("ChangeLock = %v", err)
	}
	if err := w.Save(t.Context()); !errors.Is(err, keep.ErrUnsaved) {
		t.Errorf("Save = %v", err)
	}
	ok(t, w.Tidy(t.Context()))
	if len(s.asked) > 0 {
		t.Error("somebody waited")
	}
}

func TestAStartThatTakesTooLong(t *testing.T) {
	d := aged(t)
	before := maps.Clone(d.values)
	w, s, err := starting(t, d, &key{})
	ok(t, err)
	w.change(t, "two")
	ctx, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	for what, act := range map[string]func(context.Context) error{
		"Save": w.Save, "SaveAll": w.SaveAll,
		"Alone": func(ctx context.Context) error {
			return w.Alone(ctx, func() error { t.Error("it goes on"); return nil })
		},
	} {
		if err := act(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s = %v", what, err)
		}
	}
	w.is(t, settings.SavingStatus{State: settings.SavingFails, Trouble: settings.TroubleOther, Unsaved: 1})
	if !maps.Equal(before, d.values) {
		t.Error("something was written")
	}
	s.note()
	w.clock.ring(t) // it tries again by itself
	w.is(t, settings.SavingStatus{})
	d.holds(t, "journal one two")
	d.restored(t, saved.DefaultWorkspace).holds(t, "journal one")
}

// Somebody who went to another page in the first seconds read "Your latest changes are not saved", because the page
// that had asked for the save was gone while it waited. The change is saved as soon as the start is noted.
func TestLeavingThePageBeforeTheStartIsNoTrouble(t *testing.T) {
	d := aged(t)
	w, s, err := starting(t, d, &key{})
	ok(t, err)
	w.change(t, "two")
	ctx, leave := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.Save(ctx) }()
	<-s.asked
	leave()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("Save = %v", err)
	}
	if got := w.Status(); got.State != settings.SavingQuiet || got.Trouble != "" {
		t.Errorf("the person hears %+v", got)
	}
	s.note()
	w.clock.ring(t)
	d.holds(t, "journal one two")
}

func (d *disk) copies() int {
	n := 0
	for name := range d.values {
		if strings.HasPrefix(name, saved.RecoveryPrefix) {
			n++
		}
	}
	return n
}

// What is damaged shows repaired at once, and is written when the start is noted.
func TestARepairWaitsForTheStart(t *testing.T) {
	for name, spoil := range map[string]func(*disk){
		"the head of the journal":  func(d *disk) { d.damaged[saved.HeadKey] = true },
		"the generation":           func(d *disk) { d.damaged[saved.GenerationKey] = true },
		"the list of workspaces":   func(d *disk) { d.values[saved.WorkspacesKey] = "{" },
		"something in the journal": func(d *disk) { d.values[saved.WorkspacePrefix(saved.DefaultWorkspace)+"old:batch"] = "{" },
	} {
		for what, act := range map[string]func(*testing.T, *window){
			"nobody does anything": func(*testing.T, *window) {},
			"a change":             func(t *testing.T, w *window) { w.change(t, "two") },
			"a setting": func(t *testing.T, w *window) {
				ok(t, w.place.Set(map[string]string{"cashflux:prefs": "x"}))
			},
		} {
			t.Run(name+", "+what, func(t *testing.T) {
				d := aged(t)
				spoil(d)
				before := maps.Clone(d.values)
				w, s, err := starting(t, d, &key{})
				ok(t, err)
				w.shows(t, "journal one")
				ok(t, w.Elsewhere(t.Context())) // it is not another household
				w.is(t, settings.SavingStatus{Copied: true})
				if !maps.Equal(before, d.values) {
					t.Fatal("something was written")
				}
				s.note()
				act(t, w)
				w.clock.ring(t)
				w.is(t, settings.SavingStatus{Copied: what != "a change"})
				if d.copies() != 1 {
					t.Errorf("%d copies of what was damaged, want one", d.copies())
				}
				d.holds(t, map[bool]string{false: "journal one", true: "journal one two"}[what == "a change"])
				d.restored(t, saved.DefaultWorkspace).holds(t, "journal one")
				writes := d.writes
				open(t, d).shows(t, map[bool]string{false: "journal one", true: "journal one two"}[what == "a change"])
				if d.writes != writes {
					t.Error("it is repaired once more")
				}
			})
		}
	}
}

// Between the opening and the start something else happens on the device.
func TestARepairThatWaitsMeetsAnotherWindow(t *testing.T) {
	for name, test := range map[string]struct {
		meanwhile func(*testing.T, *disk)
		changes   bool
		want      string
		state     settings.SavingState
		trouble   settings.Trouble
	}{
		"which has repaired it":                {func(t *testing.T, d *disk) { open(t, d) }, true, "journal one two", settings.SavingQuiet, ""},
		"which has saved more":                 {func(t *testing.T, d *disk) { o := open(t, d); o.change(t, "more"); ok(t, o.Save(t.Context())) }, false, "journal more one", settings.SavingQuiet, ""},
		"and both have changed something":      {func(t *testing.T, d *disk) { o := open(t, d); o.change(t, "more"); ok(t, o.Save(t.Context())) }, true, "journal more one", settings.SavingStopped, ""},
		"which has written beside the records": {func(_ *testing.T, d *disk) { d.values[saved.WorkspacesKey] += " " }, true, "journal one two", settings.SavingQuiet, ""},
		"which has deleted everything": {func(_ *testing.T, d *disk) {
			clear(d.values)
			clear(d.damaged)
		}, false, "", settings.SavingStopped, settings.TroubleGone},
	} {
		t.Run(name, func(t *testing.T) {
			d := aged(t)
			d.damaged[saved.HeadKey] = true
			w, s, err := starting(t, d, &key{})
			ok(t, err)
			test.meanwhile(t, d)
			if test.changes {
				w.change(t, "two")
			}
			s.note()
			w.clock.ring(t)
			if got := w.Status(); got.State != test.state || got.Trouble != test.trouble {
				t.Errorf("Status = %+v", got)
			}
			d.holds(t, test.want)
			if test.state == settings.SavingQuiet {
				w.shows(t, test.want)
			}
			if test.trouble == settings.TroubleGone {
				w.shows(t, "journal one")
			}
		})
	}
}

func TestARepairWithoutRoom(t *testing.T) {
	d := aged(t)
	d.damaged[saved.HeadKey] = true
	before := maps.Clone(d.values)
	w, s, err := starting(t, d, &key{})
	ok(t, err)
	s.note()
	d.fails = keep.ErrFull
	w.clock.ring(t)
	w.is(t, settings.SavingStatus{State: settings.SavingFails, Trouble: settings.TroubleNoRoom, Copied: true})
	if err := w.place.Set(map[string]string{"cashflux:prefs": "x"}); err == nil {
		t.Error("a setting goes beside a household that is not repaired")
	}
	if err := w.setCode(t, "new code"); err == nil || d.values[saved.LockChangeKey] != "" {
		t.Errorf("a new passcode begins: %v", err)
	}
	if !maps.Equal(before, d.values) {
		t.Error("something was written")
	}
	d.fails = nil
	w.clock.ring(t)
	w.is(t, settings.SavingStatus{Copied: true})
	d.holds(t, "journal one")
}

// ageAll returns the records as the version before would have written them.
func ageAll(t *testing.T, values map[string]string) map[string]string {
	t.Helper()
	out := make(map[string]string, len(values))
	for name, raw := range values {
		switch name {
		case saved.LockChangeKey:
			var c saved.LockChange
			ok(t, json.Unmarshal([]byte(raw), &c))
			c.Values, c.Expected = ageAll(t, c.Values), ageAll(t, c.Expected)
			aged, err := json.Marshal(c)
			ok(t, err)
			out[name] = string(aged)
		case saved.BackupKey:
			var b saved.Backup
			ok(t, json.Unmarshal([]byte(raw), &b))
			b.Checkpoint = age(b.Checkpoint)
			out[name] = b.Encode()
		default:
			out[name] = age(raw)
		}
	}
	return out
}

// The version before was stopped while it changed the passcode. This one has to finish that to read the
// household. Wherever either of them stops, the device holds exactly what the version before would have
// left there, so that it can come back. That is compared with what this version does with its own change.
func TestAChangeThatTheVersionBeforeBegan(t *testing.T) {
	stops := map[string]func(*disk, *key){
		"before the key changes":    func(_ *disk, k *key) { k.fails = errDamaged },
		"before the records change": func(d *disk, k *key) { k.during = func() { d.fails = errDamaged } },
		"nowhere":                   func(*disk, *key) {},
	}
	for first, stopFirst := range stops {
		if first == "nowhere" {
			continue
		}
		for second, stopSecond := range stops {
			for _, saves := range []bool{false, true} {
				name := "stopped " + first + ", then " + second
				if saves {
					name += ", and another window has saved"
				}
				t.Run(name, func(t *testing.T) {
					began, k := newDisk(), &key{}
					w := withKey(t, began, k)
					w.change(t, "one")
					ok(t, w.Save(t.Context()))
					w.change(t, "journal")
					ok(t, w.Save(t.Context()))
					if began.values[saved.HeadKey] == "" {
						t.Fatal("there are no changes beside the household")
					}
					other := open(t, began)
					stopFirst(began, k)
					if err := w.setCode(t, "new code"); !errors.Is(err, keep.ErrPending) {
						t.Fatal(err)
					}
					began.fails, k.fails = nil, nil
					want := "journal one"
					if saves {
						other.change(t, "other")
						ok(t, other.Save(t.Context()))
						want = "journal one other"
					}

					// Each goes on with a key of its own. The change has the same generation in both.
					finish := func(values map[string]string) (*disk, *window, *start, error) {
						d, own := newDisk(), &key{passcode: k.passcode}
						d.values = values
						stopSecond(d, own)
						w, s, err := starting(t, d, own)
						d.fails, own.fails = nil, nil
						return d, w, s, err
					}
					same, _, _, _ := finish(maps.Clone(began.values))
					d, w, s, err := finish(ageAll(t, began.values))
					if second == "nowhere" {
						if !saves || !errors.Is(err, keep.ErrMissing) { // see below
							ok(t, err)
						}
						d.lockIs(t, "new code")
					} else if !errors.Is(err, keep.ErrPending) {
						t.Fatal(err)
					}
					if expected := ageAll(t, same.values); !maps.Equal(expected, d.values) {
						t.Errorf("the version before would have left\n%v\nand there is\n%v", expected, d.values)
					}
					if got := saved.Version(d.values[saved.DatasetKey]); got != earlier {
						t.Errorf("the household is in version %d", got)
					}
					if err != nil || saves {
						return // aged changes beside an aged household do not name it any more
					}
					w.shows(t, want)
					w.change(t, "two")
					s.note()
					ok(t, w.Save(t.Context()))
					d.holds(t, "journal one two")
					d.restored(t, saved.DefaultWorkspace).holds(t, want)
				})
			}
		}
	}
}

// Nothing goes back to an earlier form that was in the newer one already.
func TestANewPasscodeKeepsTheNewerForm(t *testing.T) {
	d, k := aged(t), &key{}
	w := withKey(t, d, k)
	w.change(t, "two")
	ok(t, w.Save(t.Context()))
	copied, _ := d.before(t, saved.DefaultWorkspace)
	other := open(t, d)
	ok(t, w.setCode(t, "new code"))
	if got, _ := d.before(t, saved.DefaultWorkspace); saved.Version(d.values[saved.DatasetKey]) != store.SchemaVersion || got.Encode() != copied.Encode() {
		t.Error("the household or its copy is another one")
	}
	ok(t, other.Elsewhere(t.Context()))
	other.shows(t, "journal one two")
}

// Whoever decides whether the version before should look at a damaged household learns whether this one
// has everything, before anything is written.
func TestWhetherARepairedHouseholdLacksSomething(t *testing.T) {
	batch := func(d *disk) string {
		for name := range d.values {
			if strings.HasSuffix(name, ":batch") {
				return name
			}
		}
		t.Fatal("there is no journal")
		return ""
	}
	for name, test := range map[string]struct {
		spoil func(*disk)
		shows string
		lacks bool
	}{
		"nothing is damaged":                {func(*disk) {}, "one two", false},
		"the head of the journal":           {func(d *disk) { d.damaged[saved.HeadKey] = true }, "one two", false},
		"the generation":                    {func(d *disk) { d.damaged[saved.GenerationKey] = true }, "one two", false},
		"the last save":                     {func(d *disk) { d.damaged[batch(d)] = true }, "one", true},
		"the household, which has a backup": {func(d *disk) { d.damaged[saved.DatasetKey] = true }, "one two", false},
		"the list of workspaces":            {func(d *disk) { d.values[saved.WorkspacesKey] = "{" }, "one two", true},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDisk()
			w := open(t, d)
			w.change(t, "one")
			ok(t, w.Save(t.Context()))
			w = open(t, d)
			w.change(t, "two")
			ok(t, w.Save(t.Context()))
			test.spoil(d)
			before := maps.Clone(d.values)
			waits, s, err := starting(t, d, &key{})
			at := closed(t, d)
			if name == "the last save" { // a person decides, and so nothing is written
				waits.decided(t, err)
				at.decided(t, at.open(t))
			} else {
				ok(t, err)
			}
			waits.shows(t, test.shows)
			if waits.Lacks() != test.lacks || !maps.Equal(before, d.values) {
				t.Errorf("Lacks = %v, or something was written", waits.Lacks())
			}
			if name == "the last save" {
				at.clock.ring(t)
			} else {
				ok(t, at.open(t)) // repairs it at once
			}
			if at.Lacks() != test.lacks {
				t.Errorf("without waiting Lacks = %v", at.Lacks())
			}
			s.note()
			if next := open(t, d); next.Lacks() {
				t.Error("it is told again after the repair")
			}
		})
	}
	if w := closed(t, newDisk()); w.Lacks() {
		t.Error("a household that was not read lacks something")
	}
}
