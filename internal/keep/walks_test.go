// SPDX-License-Identifier: MIT

package keep_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// set is some of the changes that were made.
type set map[string]bool

func (s set) String() string { return strings.Join(slices.Sorted(maps.Keys(s)), " ") }

func (s set) with(change string) set {
	out := maps.Clone(s)
	out[change] = true
	return out
}

// pane is a window as formal/saved/Windows.tla has it, with the real one beside it.
type pane struct {
	*window
	state           string // "closed", "open", "failed" or "stopped"
	memory, counted set
	known           int
}

func (p *pane) unsaved() bool { return !maps.Equal(p.memory, p.counted) }

// panes runs two windows beside the model of formal/saved/Windows.tla. What the app does by itself is not
// in it: TestTheAppsOwnWorkInTwoWindows has an example of that.
type panes struct {
	t         *testing.T
	disk      *disk
	holds     set
	version   int
	confirmed set
	both      [2]*pane
	number    int
}

func (m *panes) take(p *pane) {
	p.state, p.memory, p.counted, p.known = "open", m.holds, m.holds, m.version
}

func (m *panes) open(p *pane, fails bool) {
	m.t.Helper()
	p.window = closed(m.t, m.disk)
	if fails {
		m.disk.unread = errDamaged
	}
	err := p.window.open(m.t)
	m.disk.unread = nil
	if fails != (err != nil) {
		m.t.Fatal(err)
	}
	if m.take(p); fails {
		p.state, p.memory, p.counted = "failed", set{}, set{}
	}
}

// again opens the household in a window that could not.
func (m *panes) again(p *pane) {
	m.t.Helper()
	err := p.Try(m.t.Context())
	if gives := len(p.memory) == 0; gives != (err == nil) {
		m.t.Fatalf("it opens over %q: %v", p.memory, err)
	} else if gives {
		m.take(p)
	}
}

func (m *panes) change(p *pane) {
	m.t.Helper()
	m.number++
	name := fmt.Sprintf("c%03d", m.number)
	p.window.change(m.t, name)
	p.memory = p.memory.with(name)
}

// saves lets the window save, by itself when it has planned that. during runs while it writes.
func (m *panes) saves(p *pane, during func()) {
	m.t.Helper()
	captured, wrote := p.memory, false
	m.disk.during = func() {
		wrote = true
		if during != nil {
			during()
		}
	}
	unsaved := p.unsaved()
	if p.clock.planned != nil && m.number%2 == 0 {
		p.clock.ring(m.t)
	} else if err := p.Save(m.t.Context()); p.state != "open" && !errors.Is(err, keep.ErrUnsaved) {
		m.t.Fatalf("a window that is %s saves: %v", p.state, err)
	}
	m.disk.during = nil
	if want := p.state == "open" && unsaved; wrote != want {
		m.t.Fatalf("it is %s and writes: %v", p.state, wrote)
	} else if !want || m.disk.fails != nil {
		return
	}
	if p.known != m.version {
		p.state = "stopped"
		return
	}
	m.holds, m.version = captured, m.version+1
	p.counted, p.known = captured, m.version
	m.confirmed = maps.Clone(m.confirmed)
	maps.Copy(m.confirmed, captured)
}

func (m *panes) hears(p *pane) {
	m.t.Helper()
	err := p.Elsewhere(m.t.Context())
	stops := p.state == "open" && p.known != m.version && p.unsaved()
	if stops != (err != nil) {
		m.t.Fatalf("it hears of another save: %v", err)
	}
	switch {
	case stops:
		p.state = "stopped"
	case p.state == "open" && p.known != m.version:
		m.take(p)
	}
}

func (m *panes) check(step string) {
	m.t.Helper()
	m.disk.holds(m.t, m.holds.String())
	for change := range m.confirmed {
		if !m.holds[change] {
			m.t.Errorf("%s was called saved and is lost", change)
		}
	}
	for i, p := range m.both {
		if p.state == "closed" {
			continue
		}
		p.shows(m.t, p.memory.String())
		is, want := p.Status().State, map[string][]settings.SavingState{
			"open": {settings.SavingQuiet, settings.SavingFails}, "failed": {settings.SavingUnopened}, "stopped": {settings.SavingStopped},
		}[p.state]
		if !slices.Contains(want, is) {
			m.t.Errorf("window %d is %s and says %v", i, p.state, is)
		}
		if p.state != "open" {
			continue
		}
		if p.Unsaved() != p.unsaved() {
			m.t.Errorf("window %d says that something is unsaved: %v", i, p.Unsaved())
		}
		if p.unsaved() && p.clock.planned == nil {
			m.t.Errorf("window %d holds a change and will not save it", i)
		}
	}
	if m.t.Failed() {
		m.t.Fatalf("after %s", step)
	}
}

// Two windows change, save, fail, stop, follow, close and open at random, also while the other one writes.
// They do what the model says, and nothing is lost that was called saved.
func TestTwoWindowsGoAsTheModelSays(t *testing.T) {
	happened := map[string]int{}
	for seed := range uint64(8) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 299))
			m := &panes{t: t, disk: newDisk(), holds: set{}, confirmed: set{}, both: [2]*pane{{state: "closed"}, {state: "closed"}}}
			m.open(m.both[0], false)
			m.change(m.both[0])
			m.saves(m.both[0], nil)
			for range 60 {
				i := r.IntN(2)
				p, other := m.both[i], m.both[1-i]
				step := []string{"change", "change", "save", "save", "failed save", "change in a save", "other save in a save", "hear", "close"}[r.IntN(9)]
				switch {
				case p.state == "closed":
					step = []string{"open", "open", "open", "fail to open"}[r.IntN(4)]
				case p.state == "stopped" && r.IntN(3) == 0:
					step = "decide"
				case p.state == "failed" && r.IntN(3) == 0:
					step = "try again"
				}
				was := p.state
				switch step {
				case "open", "fail to open":
					m.open(p, step == "fail to open")
				case "try again":
					m.again(p)
				case "change":
					m.change(p)
				case "save":
					m.saves(p, nil)
				case "failed save":
					m.disk.fails = keep.ErrFull
					m.saves(p, nil)
					m.disk.fails = nil
				case "change in a save":
					m.saves(p, func() { m.change(p) })
				case "other save in a save":
					if other.state != "open" {
						continue
					}
					m.change(other)
					m.saves(p, func() { m.saves(other, nil) })
				case "hear":
					m.hears(p)
				case "decide":
					ok(t, p.OpenSaved(t.Context(), true))
					m.take(p)
				case "close":
					p.state = "closed"
				}
				happened[step]++
				if was != p.state {
					happened["now "+p.state]++
				}
				m.check(step)
			}
		})
	}
	for _, step := range []string{"failed save", "change in a save", "other save in a save", "hear", "decide", "try again", "now stopped", "now failed"} {
		if happened[step] < 2 {
			t.Errorf("%q happened only %d times", step, happened[step])
		}
	}
}

// signIn is what the sign-ins of the accounts are in the following test.
const signIn = `{"checking":{"username":"me"}}`

// under closes and opens the sign-ins like a passcode does.
func under(code string) func([]byte) ([]byte, error) {
	return func(plain []byte) ([]byte, error) { return []byte(code + ":" + string(plain)), nil }
}

func opens(code, raw string) bool {
	closed, err := base64.StdEncoding.DecodeString(raw)
	return err == nil && string(closed) == code+":"+signIn
}

// codes runs changes of the passcode beside the model of formal/saved/LockChange.tla.
type codes struct {
	t      *testing.T
	disk   *disk
	key    *key
	window *window // the one that changes the passcode, or nil when it was stopped
	other  *window
	code   string // the one that was asked for last
	signed string // the one that opens the sign-ins
	saves  set
}

func (m *codes) otherSaves() {
	m.t.Helper()
	ok(m.t, m.other.Elsewhere(m.t.Context()))
	name := fmt.Sprintf("c%03d", len(m.saves))
	m.other.change(m.t, name)
	ok(m.t, m.other.Save(m.t.Context()))
	m.saves = m.saves.with(name)
}

// stops lets the next change stop at a random place, with a save of the other window in between.
func (m *codes) stops(r *rand.Rand) string {
	how, saves := []string{"nowhere", "before the key", "after the key"}[r.IntN(3)], r.IntN(2) == 0
	if how == "before the key" {
		m.key.fails = errDamaged
		return how
	}
	after := how == "after the key"
	m.key.during = func() {
		if saves {
			m.otherSaves()
		}
		if after {
			m.disk.fails = errDamaged
		}
	}
	if saves {
		how += ", and the other window saves"
	}
	return how
}

// ended notes what became of a change that began or went on.
func (m *codes) ended(how string, err error) {
	m.t.Helper()
	stopped := strings.HasPrefix(how, "before") || strings.HasPrefix(how, "after")
	if stopped != errors.Is(err, keep.ErrPending) || !stopped && err != nil {
		m.t.Fatalf("stopped %s: %v", how, err)
	}
	m.key.fails, m.key.during, m.disk.fails = nil, nil, nil
	if stopped {
		m.window = nil
		return
	}
	m.signed = m.code
	// The other window opens again, because the key is another one.
	m.other = open(m.t, m.disk)
}

func (m *codes) begin(code, how string) {
	m.t.Helper()
	ok(m.t, m.window.Elsewhere(m.t.Context())) // so that it knows what the other window has saved
	before := m.code
	m.code = code
	m.ended(how, m.window.Alone(m.t.Context(), func() error {
		return m.window.place.ChangeLock(m.t.Context(), func(now map[string]string, dataset, generation string) (*saved.LockChange, error) {
			lock := applock.Config{}
			if code != "" {
				lock = lock.WithPasscode(code, "salt", 5, "")
			}
			return saved.NewLockChange(code, lock, now, dataset, generation, saved.Passcodes{Close: under(code), Open: func(raw []byte) ([]byte, error) {
				plain, fits := strings.CutPrefix(string(raw), before+":")
				if !fits {
					return nil, errDamaged
				}
				return []byte(plain), nil
			}}, false)
		})
	}))
}

// start opens the app again, which goes on with the change.
func (m *codes) start(how string) {
	m.t.Helper()
	m.window = closed(m.t, m.disk)
	m.window.place.WithKey(m.key)
	m.ended(how, m.window.open(m.t))
}

func (m *codes) check() {
	m.t.Helper()
	d := m.disk
	d.holds(m.t, m.saves.String())
	pending := d.values[saved.LockChangeKey] != ""
	if pending != (m.window == nil) {
		m.t.Errorf("a change is not finished: %v", pending)
	}
	if !opens(m.signed, d.values[saved.SignInsKey]) {
		m.t.Errorf("%q does not open the sign-ins", m.signed)
	}
	if key := m.key.passcode; key != m.signed && !(pending && key == m.code) {
		m.t.Errorf("%q opens the storage, %q the sign-ins, and nothing says why", key, m.signed)
	}
	var lock applock.Config
	if raw := d.values[saved.LockKey]; raw != "" {
		ok(m.t, json.Unmarshal([]byte(raw), &lock))
	}
	if lock.Enabled != (m.signed != "") || lock.Enabled && !lock.Verify(m.signed) {
		m.t.Errorf("the lock does not ask for %q", m.signed)
	}
}

// The passcode changes again and again, stops at any place, goes on, and stops there once more, while another
// window saves. The storage and the sign-ins open with one passcode, or the change that explains it is there.
func TestThePasscodeChangesAsTheModelSays(t *testing.T) {
	happened := map[string]int{}
	for seed := range uint64(8) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 441))
			d := newDisk()
			raw, _ := under("")([]byte(signIn))
			d.values[saved.SignInsKey] = base64.StdEncoding.EncodeToString(raw)
			m := &codes{t: t, disk: d, key: &key{}, saves: set{}}
			m.window = withKey(t, d, m.key)
			m.other = open(t, d)
			m.otherSaves()
			for i := range 30 {
				step := "begin"
				if r.IntN(3) == 0 {
					step = "another window saves"
					m.otherSaves()
				} else {
					how := m.stops(r)
					if m.window == nil {
						step = "go on"
						m.start(how)
					} else {
						m.begin([]string{"", fmt.Sprint("code ", i)}[min(r.IntN(4), 1)], how)
					}
					step += ", stopped " + how
				}
				happened[step]++
				if m.check(); t.Failed() {
					t.Fatalf("step %d: %s", i, step)
				}
			}
		})
	}
	for _, step := range []string{"begin", "go on"} {
		for _, how := range []string{"before the key", "after the key", "after the key, and the other window saves", "nowhere", "nowhere, and the other window saves"} {
			if n := happened[step+", stopped "+how]; n < 2 {
				t.Errorf("%s, stopped %s: only %d times", step, how, n)
			}
		}
	}
}
