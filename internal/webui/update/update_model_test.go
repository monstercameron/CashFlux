// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package update_test

import (
	"context"
	"math/rand/v2"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/cache"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/update"
)

const modelLast = 3

type updateConfig struct {
	name       string
	whenClosed bool
	broken     map[int]bool
	damaged    map[int]bool
}

type modelWin struct {
	*window
	dispose func()
	state   string // "closed", "page", or "open"
	page    int
	program int
	guided  bool
}

// updateModel walks formal/offline/Update.tla against real update.Updates, update.Start,
// and cache.MemoryStorage, checking all 9 TLA+ invariants after every transition.
type updateModel struct {
	t          *testing.T
	cfg        updateConfig
	b          *browser
	lock       sync.Mutex
	served     int
	store      map[int]string // "none", "part", "whole", "mixed"
	active     int
	waiting    int
	before     int
	bad        map[int]bool
	asked      int
	turns      int
	alone      bool
	installing int
	win        [2]*modelWin
	lost       bool
	unasked    bool
}

func newUpdateModel(t *testing.T, cfg updateConfig) *updateModel {
	t.Helper()
	b := newBrowser(t, "1")
	m := &updateModel{
		t:      t,
		cfg:    cfg,
		b:      b,
		served: 1,
		store:  map[int]string{1: "none", 2: "none", 3: "none"},
		bad:    map[int]bool{},
		alone:  true,
		win:    [2]*modelWin{{state: "closed"}, {state: "closed"}},
	}
	return m
}

func storeName(v int) string { return "cashflux-web-" + strconv.Itoa(v) }

func parseStore(name string) int {
	rest, ok := strings.CutPrefix(name, "cashflux-web-")
	if !ok {
		return 0
	}
	v, err := strconv.Atoi(rest)
	if err != nil {
		return 0
	}
	return v
}

func (m *updateModel) isWholeCache(v int) bool {
	if v == 0 {
		return false
	}
	names, err := cache.CacheNames(m.b.ctx)
	if err != nil {
		m.t.Fatal(err)
	}
	target := storeName(v)
	found := false
	for _, n := range names {
		if n == target {
			found = true
			break
		}
	}
	if !found {
		return false
	}
	c, err := cache.Open(m.b.ctx, target)
	if err != nil {
		m.t.Fatal(err)
	}
	_, ok, err := c.Match(m.b.ctx, "/whole")
	if err != nil {
		m.t.Fatal(err)
	}
	return ok
}

func (m *updateModel) delNote(path string) {
	m.t.Helper()
	c, err := cache.Open(m.b.ctx, note)
	if err != nil {
		m.t.Fatal(err)
	}
	if _, err := c.Delete(m.b.ctx, path); err != nil {
		m.t.Fatal(err)
	}
}

func (m *updateModel) delStore(v int) {
	m.t.Helper()
	if v == 0 {
		return
	}
	_, _ = cache.DeleteCache(m.b.ctx, storeName(v))
	m.store[v] = "none"
}

func (m *updateModel) clearOtherStores(keep map[int]bool) {
	m.t.Helper()
	for v := 1; v <= modelLast; v++ {
		if !keep[v] {
			m.delStore(v)
		}
	}
}

// deploy models Update.tla Deploy.
func (m *updateModel) deploy() {
	m.served++
	m.b.served = strconv.Itoa(m.served)
}

// begin models Update.tla Begin(w): open window calls Look and sw.js begins downloading served.
func (m *updateModel) begin(i int) {
	m.t.Helper()
	w := m.win[i]
	w.Look(m.b.ctx)
	m.installing = m.served
	keep := map[int]bool{m.served: true, m.active: true, m.waiting: true, m.before: true, m.asked: true}
	m.clearOtherStores(keep)
	m.b.put(m.t, storeName(m.served), "/index.html", strconv.Itoa(m.served))
	m.store[m.served] = "part"
	// While only "part" (no /whole), Look must not offer the partial store.
	w.Look(m.b.ctx)
	if m.active == w.program && w.Status(rx.Untracked()).Ready {
		m.t.Fatalf("ReadyIsWhole violated: offered partial version %d", m.served)
	}
}

// swTakeOver models Update.tla TakeOver(v, stored) as executed by sw.js activate / choose.
func (m *updateModel) swTakeOver(v int) {
	m.t.Helper()
	m.lock.Lock()
	defer m.lock.Unlock()
	kept := 0
	switch {
	case m.before == v:
		m.delNote("/before")
	case m.before != 0:
		kept = m.before
	case m.active != 0 && m.active != v:
		kept = m.active
		m.b.put(m.t, note, "/before", storeName(m.active))
	}
	m.delNote("/asked")
	m.b.put(m.t, note, "/chosen", storeName(v))
	m.alone = m.active == 0
	m.active = v
	m.waiting = 0
	m.before = kept
	m.asked = 0
	m.turns = 0
	m.clearOtherStores(map[int]bool{v: true, kept: true, m.installing: true})
}

// stored models Update.tla Stored (with CheckFiles=TRUE and Waits=TRUE).
func (m *updateModel) stored() string {
	m.t.Helper()
	v := m.installing
	if m.served != v {
		// CheckFiles: mismatch aborts install (sw.js isRight throws).
		m.fails()
		return "checkFilesAbort"
	}
	m.b.put(m.t, storeName(v), "/whole", strconv.Itoa(v))
	m.delNote("/failed")
	m.store[v] = "whole"
	m.installing = 0
	if m.active == 0 {
		for _, w := range m.win {
			if w.state != "closed" && w.guided {
				m.unasked = true
			}
		}
		m.swTakeOver(v)
		return "storedFirst"
	}
	m.waiting = v
	return "storedWaiting"
}

// fails models Update.tla Fails (with Whole=TRUE): partial store deleted, waiting unchanged.
func (m *updateModel) fails() {
	m.t.Helper()
	v := m.installing
	m.delStore(v)
	m.b.put(m.t, note, "/failed", "other")
	m.installing = 0
}

// noWindow models Update.tla NoWindow (WhenClosed + Remember).
func (m *updateModel) noWindow() string {
	m.t.Helper()
	if m.bad[m.waiting] || m.asked == m.waiting {
		return "noWindowRefused"
	}
	m.swTakeOver(m.waiting)
	return "noWindow"
}

// openRealWindow wires a real update.Updates with shared version lock and BroadcastHub listener.
func (m *updateModel) openRealWindow(i, ver int) {
	m.t.Helper()
	w := m.b.open(strconv.Itoa(ver))
	w.Answer = 2 * time.Millisecond
	w.Patience = 40 * time.Millisecond
	w.Alone = func(_ context.Context, do func()) error {
		m.lock.Lock()
		defer m.lock.Unlock()
		do()
		return nil
	}
	winCtx, owner := rx.NewRootContext(m.b.ctx)
	w.Listen(winCtx)
	m.win[i].window = w
	m.win[i].dispose = owner.Dispose
	m.win[i].state = "open"
	m.win[i].program = ver
}

func (m *updateModel) closeWin(i int) {
	w := m.win[i]
	if w.window != nil {
		w.typing.Store(false)
		w.unsaved.Store(false)
	}
	if w.dispose != nil {
		w.dispose()
	}
	m.win[i] = &modelWin{state: "closed"}
}

// agree models Update.tla Agree(w) using the REAL update.Updates.Update path.
func (m *updateModel) agree(i int) string {
	m.t.Helper()
	w, other := m.win[i], m.win[1-i]
	if m.waiting == 0 {
		return ""
	}
	w.Look(m.b.ctx)
	remembered := m.bad[m.waiting] || m.asked == m.waiting
	if remembered && m.active == w.program && w.Status(rx.Untracked()).Ready {
		m.t.Fatalf("Remember violated: Ready=true for bad/asked version %d", m.waiting)
	}
	otherBusy := other.state == "open" && (other.typing.Load() || other.unsaved.Load())
	wasTyping := w.typing.Load()
	wasBroken := w.broken.Load()
	prevLoaded := w.loaded.Load()

	w.Update(m.b.ctx)
	reloaded := w.loaded.Load() > prevLoaded

	if wasTyping || wasBroken || otherBusy || (remembered && m.active == w.program) {
		if reloaded {
			m.lost = true
			m.t.Fatalf("Agree guard violated: reloaded=%v (typing=%v broken=%v otherBusy=%v remembered=%v)", reloaded, wasTyping, wasBroken, otherBusy, remembered)
		}
		return "agreeRefused"
	}
	if !reloaded {
		m.t.Fatalf("clean Agree did not reload: status=%+v", w.Status(rx.Untracked()))
	}
	if w.unsaved.Load() {
		m.lost = true
		m.t.Fatal("SaveFirst violated: reloaded with unsaved changes")
	}
	// OnlyMine: only w closes to reload; other window stays open untouched.
	m.syncModelFromNote()
	m.closeWin(i)
	return "agree"
}

// syncModelFromNote aligns model ghost state with the real /chosen, /before, /asked notes after Update.
func (m *updateModel) syncModelFromNote() {
	m.t.Helper()
	nextActive := parseStore(m.b.chosen(m.t))
	if nextActive != m.active {
		m.alone = m.active == 0
		m.active = nextActive
		m.before = parseStore(m.b.noted(m.t, "/before"))
		m.asked = parseStore(m.b.noted(m.t, "/asked"))
		if m.waiting == nextActive {
			m.waiting = 0
		}
		m.turns = 0
		m.clearOtherStores(map[int]bool{m.active: true, m.before: true, m.installing: true})
	}
}

// openPage models Update.tla OpenPage(w).
func (m *updateModel) openPage(i int) {
	m.t.Helper()
	chosen := parseStore(m.b.chosen(m.t))
	w := m.win[i]
	w.state = "page"
	w.guided = chosen != 0
	if chosen != 0 {
		w.page = chosen
	} else {
		w.page = m.served
	}
	w.program = 0
}

// loadProgram models Update.tla LoadProgram(w) driving REAL update.Start + index.html note transitions.
func (m *updateModel) loadProgram(i int) string {
	m.t.Helper()
	w := m.win[i]
	// Names = TRUE: page only finds its own version's program.
	found := 0
	if (w.guided && w.page == m.active) || w.page == m.served {
		found = w.page
	}
	w.program = found
	if found == 0 {
		w.state = "closed"
		return "loadMissing"
	}
	mine := w.guided && w.page == m.active
	if m.cfg.broken[found] {
		return m.loadBroken(i, found, mine)
	}
	status := settings.SavingStatus{}
	if m.cfg.damaged[found] {
		status = settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleDamaged}
	}
	reloaded := false
	s := update.NewStart(update.StartOptions{
		Status: func() settings.SavingStatus { return status },
		CanAsk: func(damaged bool) bool {
			if !damaged || !mine {
				return false
			}
			reloaded = m.indexCanAsk(found)
			return reloaded
		},
		Note: func() {
			if mine {
				m.indexHasStarted(found)
			}
		},
	})
	s.Drawn(m.b.ctx)
	if reloaded {
		ctx, cancel := context.WithCancel(m.b.ctx)
		cancel()
		if s.Ready(ctx) == nil {
			m.t.Fatal("Start closed Ready despite CanAsk returning true")
		}
		w.state = "closed"
		return "loadRollbackDamaged"
	}
	if err := s.Ready(m.b.ctx); err != nil {
		m.t.Fatalf("Start did not become Ready: %v", err)
	}
	m.openRealWindow(i, found)
	return "loadOpen"
}

func (m *updateModel) loadBroken(i, found int, mine bool) string {
	m.t.Helper()
	m.win[i].state = "closed"
	if !mine {
		return "loadBrokenUnmatched"
	}
	m.lock.Lock()
	defer m.lock.Unlock()
	if m.asked != 0 {
		m.comesBack(found)
		return "loadReturnFromBroken"
	}
	if m.before != 0 {
		m.goesBack(found, true)
		return "loadRollbackBroken"
	}
	return "loadBrokenAlone"
}

// indexCanAsk mirrors index.html canAsk(true) under the version lock.
func (m *updateModel) indexCanAsk(found int) bool {
	m.lock.Lock()
	defer m.lock.Unlock()
	if m.asked != 0 {
		m.comesBack(found)
		return true
	}
	if m.before != 0 {
		m.goesBack(found, false)
		return true
	}
	return false
}

func (m *updateModel) comesBack(_ int) {
	asked := m.asked
	m.b.put(m.t, note, "/chosen", storeName(asked))
	m.delNote("/asked")
	m.delNote("/before") // Once = TRUE
	m.active = asked
	m.asked = 0
	m.before = 0
	m.turns++
	if m.waiting == asked {
		m.waiting = 0
	}
}

func (m *updateModel) goesBack(found int, fails bool) {
	prev := m.before
	if fails {
		m.b.put(m.t, note, "/bad", storeName(found))
		m.bad[found] = true
		m.asked = 0
	} else {
		m.b.put(m.t, note, "/asked", storeName(found))
		m.asked = found
	}
	m.b.put(m.t, note, "/chosen", storeName(prev))
	m.delNote("/before")
	m.active = prev
	m.before = 0
	m.alone = false
	m.turns++
	if m.waiting == 0 {
		m.waiting = found
	}
}

// indexHasStarted mirrors index.html hasStarted() under the version lock.
func (m *updateModel) indexHasStarted(found int) {
	m.lock.Lock()
	defer m.lock.Unlock()
	if m.active != found {
		return
	}
	if m.before != 0 {
		prev := m.before
		m.delNote("/before")
		m.before = 0
		if prev != m.active {
			m.delStore(prev)
		}
	}
	if m.asked != 0 {
		m.b.put(m.t, note, "/bad", storeName(m.asked))
		m.bad[m.asked] = true
		m.delNote("/asked")
		m.asked = 0
	}
}

// cleared models Update.tla Cleared: browser evicts all caches while all windows are closed.
func (m *updateModel) cleared() {
	m.t.Helper()
	names, err := cache.CacheNames(m.b.ctx)
	if err != nil {
		m.t.Fatal(err)
	}
	for _, n := range names {
		_, _ = cache.DeleteCache(m.b.ctx, n)
	}
	m.active, m.waiting, m.installing, m.before, m.asked, m.turns = 0, 0, 0, 0, 0, 0
	m.alone = true
	m.bad = map[int]bool{}
	for v := 1; v <= modelLast; v++ {
		m.store[v] = "none"
	}
}

// check verifies all 9 invariants of formal/offline/Update.tla after every transition.
func (m *updateModel) check(step string) {
	m.t.Helper()
	// 1. StartsAlone
	if m.active != 0 && (m.store[m.active] != "whole" || !m.isWholeCache(m.active)) {
		m.t.Fatalf("%s: StartsAlone violated: active=%d store=%q", step, m.active, m.store[m.active])
	}
	// 2. ReadyIsWhole
	if m.waiting != 0 && (m.store[m.waiting] != "whole" || !m.isWholeCache(m.waiting)) {
		m.t.Fatalf("%s: ReadyIsWhole violated: waiting=%d store=%q", step, m.waiting, m.store[m.waiting])
	}
	// 3. NeverMixed
	for i, w := range m.win {
		if w.state == "open" && w.program != w.page {
			m.t.Fatalf("%s: NeverMixed violated on w%d: page=%d program=%d", step, i, w.page, w.program)
		}
		if w.state == "open" && w.program == m.active && m.active != 0 && w.Stored(m.b.ctx) != update.StoredYes {
			m.t.Fatalf("%s: StoredYes violated on w%d for active=%d: got %q", step, i, m.active, w.Stored(m.b.ctx))
		}
	}
	// 4. ComesBack
	if m.cfg.broken[m.active] && !m.alone && (m.before == 0 || m.store[m.before] != "whole" || !m.isWholeCache(m.before)) {
		m.t.Fatalf("%s: ComesBack violated: active=%d before=%d store=%q", step, m.active, m.before, m.store[m.before])
	}
	// 5. NotAgain
	if m.bad[m.active] {
		m.t.Fatalf("%s: NotAgain violated: active=%d is in bad", step, m.active)
	}
	// 6. AskedIsWhole
	if m.asked != 0 && (m.store[m.asked] != "whole" || !m.isWholeCache(m.asked)) {
		m.t.Fatalf("%s: AskedIsWhole violated: asked=%d store=%q", step, m.asked, m.store[m.asked])
	}
	// 7. NoToAndFro
	if m.turns > 2 {
		m.t.Fatalf("%s: NoToAndFro violated: turns=%d", step, m.turns)
	}
	// 8. NothingLost & 9. NobodySurprised
	if m.lost || m.unasked {
		m.t.Fatalf("%s: lost=%v unasked=%v", step, m.lost, m.unasked)
	}
}

func (m *updateModel) enabledActions() []func() string {
	var acts []func() string
	if m.served < modelLast && (m.active >= m.served || m.bad[m.served] || m.asked == m.served || m.installing == m.served) {
		acts = append(acts, func() string { m.deploy(); return "deploy" })
	}
	if m.installing != 0 {
		acts = append(acts, m.stored, m.stored, func() string { m.fails(); return "fails" })
	}
	if m.cfg.whenClosed && m.waiting != 0 && m.allUnguidedOrClosed() {
		acts = append(acts, m.noWindow, m.noWindow)
	}
	for i := range 2 {
		idx := i
		w := m.win[idx]
		if w.state == "open" && m.installing == 0 && m.served != m.active && m.served != m.waiting {
			acts = append(acts, func() string { m.begin(idx); return "begin" })
		}
		if w.state == "open" && m.waiting != 0 {
			acts = append(acts, func() string { return m.agree(idx) }, func() string { return m.agree(idx) })
		}
		if w.state == "closed" {
			acts = append(acts, func() string { m.openPage(idx); return "openPage" })
		}
		if w.state == "page" {
			acts = append(acts, func() string { return m.loadProgram(idx) }, func() string { return m.loadProgram(idx) })
		}
		if w.state == "open" {
			acts = append(acts, func() string { return "dirty:" + strconv.Itoa(idx) })
			acts = append(acts, func() string { m.closeWin(idx); return "close" })
		}
	}
	if m.win[0].state == "closed" && m.win[1].state == "closed" && m.active != 0 && m.waiting == 0 {
		acts = append(acts, func() string { m.cleared(); return "cleared" })
	}
	return acts
}

func (m *updateModel) step(r *rand.Rand) string {
	acts := m.enabledActions()
	if len(acts) == 0 {
		return ""
	}
	res := acts[r.IntN(len(acts))]()
	if idxStr, ok := strings.CutPrefix(res, "dirty:"); ok {
		idx, _ := strconv.Atoi(idxStr)
		m.toggleDirty(m.win[idx], r)
		return "dirty"
	}
	return res
}

func (m *updateModel) allUnguidedOrClosed() bool {
	for _, w := range m.win {
		if w.state != "closed" && w.guided {
			return false
		}
	}
	return true
}

func (m *updateModel) toggleDirty(w *modelWin, r *rand.Rand) {
	switch r.IntN(4) {
	case 0:
		w.unsaved.Store(true)
	case 1:
		w.typing.Store(true)
	case 2:
		w.broken.Store(true)
	case 3:
		w.unsaved.Store(false)
		w.typing.Store(false)
		w.broken.Store(false)
	}
}

// TestUpdateWalksModel walks all four valid configurations of formal/offline/Update.tla
// (Update.cfg, Update.closed.cfg, Update.damaged-new.cfg, Update.damaged-both.cfg) against
// real update.Updates and update.Start, checking all 9 invariants after every transition.
func TestUpdateWalksModel(t *testing.T) {
	configs := []updateConfig{
		{name: "Update.cfg", whenClosed: false, broken: map[int]bool{2: true}, damaged: map[int]bool{}},
		{name: "Update.closed.cfg", whenClosed: true, broken: map[int]bool{2: true}, damaged: map[int]bool{}},
		{name: "Update.damaged-new.cfg", whenClosed: true, broken: map[int]bool{}, damaged: map[int]bool{2: true}},
		{name: "Update.damaged-both.cfg", whenClosed: true, broken: map[int]bool{}, damaged: map[int]bool{1: true, 2: true}},
	}
	happened := map[string]int{}
	for cIdx, cfg := range configs {
		t.Run(cfg.name, func(t *testing.T) {
			for seed := range uint64(16) {
				r := rand.New(rand.NewPCG(seed+uint64(cIdx*100), 2026))
				m := newUpdateModel(t, cfg)
				m.check("init")
				for range 60 {
					if step := m.step(r); step != "" {
						happened[step]++
						m.check(step)
					}
				}
				m.closeWin(0)
				m.closeWin(1)
			}
		})
	}
	for _, want := range []string{"deploy", "begin", "storedFirst", "storedWaiting", "fails", "agree", "agreeRefused", "openPage", "loadOpen", "loadRollbackBroken", "loadRollbackDamaged", "noWindow", "noWindowRefused", "cleared"} {
		if happened[want] < 1 {
			t.Errorf("%q never happened during Update.tla walks (counts: %v)", want, happened)
		}
	}
}

// TestStaleWindowCannotReActivateBadOrAskedVersion is a regression test for the Update.tla
// NotAgain / Remember invariant: a second window holding a stale update banner must not
// re-choose a version that already rolled back into /bad or /asked, nor overwrite a newer /chosen.
func TestStaleWindowCannotReActivateBadOrAskedVersion(t *testing.T) {
	for _, marker := range []string{"/bad", "/asked"} {
		t.Run("refuses "+marker, func(t *testing.T) {
			b := newBrowser(t, "2")
			b.stores(t, "1", true)
			b.stores(t, "2", false)
			w1, w2 := b.open("1"), b.open("1")
			w1.Look(b.ctx)
			w2.Look(b.ctx)
			if !w2.Status(rx.Untracked()).Ready {
				t.Fatal("w2 should see version 2 ready initially")
			}
			// w1 activates version 2, which rolls back to 1 and records marker = cashflux-web-2.
			w1.Update(b.ctx)
			w1.held(t, "", 1)
			b.put(t, note, "/chosen", "cashflux-web-1")
			b.put(t, note, marker, "cashflux-web-2")

			// w2 still holds stale Ready=true and clicks Update without calling Look again.
			w2.Update(b.ctx)
			w2.held(t, update.HeldFailed, 0)
			if got := b.chosen(t); got != "cashflux-web-1" {
				t.Fatalf("NotAgain/Remember violated: /chosen = %q, want cashflux-web-1", got)
			}
			if got := b.noted(t, marker); got != "cashflux-web-2" {
				t.Fatalf("stale Update cleared %s: got %q", marker, got)
			}
		})
	}

	t.Run("does not overwrite newer chosen under lock", func(t *testing.T) {
		b := newBrowser(t, "2")
		b.stores(t, "1", true)
		b.stores(t, "2", false)
		b.stores(t, "3", false)
		w := b.open("1")
		w.Look(b.ctx)
		w.Alone = func(_ context.Context, do func()) error {
			// Another window wins the lock first and advances /chosen to version 3.
			b.put(t, note, "/chosen", "cashflux-web-3")
			do()
			return nil
		}
		w.Update(b.ctx)
		w.held(t, "", 1)
		if got := b.chosen(t); got != "cashflux-web-3" {
			t.Fatalf("stale window overwrote /chosen: got %q, want cashflux-web-3", got)
		}
	})
}
