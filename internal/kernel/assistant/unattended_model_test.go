// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/smart"
)

// These tests walk through formal/assistant/Unattended.tla with two windows sharing one disk and one
// device AI service setting, checking AskedOnce, OnlyTheAgreed and StaysDue after every step.

var (
	errWindowOvertaken = errors.New("test: another window saved first")
	errWindowClosed    = errors.New("test: window closed")
)

type unattendedPhase int

const (
	phaseIdle unattendedPhase = iota
	phaseStarting
	phaseNoting
	phaseKept
	phaseSending
)

type storeSnapshot map[string]map[string]string

func cloneSnapshot(src map[string]map[string]string) storeSnapshot {
	out := make(storeSnapshot, len(src))
	for table, rows := range src {
		out[table] = maps.Clone(rows)
	}
	return out
}

func loadSnapshot(t *testing.T, dst *kerneltest.Store, snap storeSnapshot) {
	t.Helper()
	cur := dst.Dump()
	for table, rows := range cur {
		for id := range rows {
			if _, ok := snap[table][id]; !ok {
				dst.Write(t, table, id, nil)
			}
		}
	}
	for table, rows := range snap {
		for id, raw := range rows {
			if cur[table][id] != raw {
				dst.Write(t, table, id, json.RawMessage(raw))
			}
		}
	}
}

func diskHelperState(t *testing.T, snap storeSnapshot) smart.Helper {
	t.Helper()
	raw := snap[kernel.SettingValues.Table()][keySmart]
	if raw == "" {
		return smart.Helper{}
	}
	var encoded string
	if err := json.Unmarshal([]byte(raw), &encoded); err != nil {
		t.Fatalf("decode stored smart settings string: %v", err)
	}
	var s smart.Settings
	if err := json.Unmarshal([]byte(encoded), &s); err != nil {
		t.Fatalf("decode smart settings: %v", err)
	}
	return s.Helpers[string(HelperWeek)]
}

type unattendedWindow struct {
	*home
	diskVersion int
	step        string // "idle", "noted", "kept"

	mu     sync.Mutex
	phase  unattendedPhase
	paused chan string
	resume chan error
	done   chan error
	cancel context.CancelFunc
}

type windowTalker struct {
	world *unattendedWorld
	win   *unattendedWindow
}

func (wt *windowTalker) Connection(ctx context.Context) (aidesk.Connection, error) {
	wt.win.mu.Lock()
	phase := wt.win.phase
	switch phase {
	case phaseStarting:
		wt.win.phase = phaseNoting
		wt.win.mu.Unlock()
		return wt.world.currentService(), nil
	case phaseKept:
		wt.win.mu.Unlock()
		wt.win.paused <- "kept"
		err := <-wt.win.resume
		wt.win.mu.Lock()
		wt.win.phase = phaseSending
		wt.win.mu.Unlock()
		if err != nil {
			return aidesk.Connection{}, err
		}
		return wt.world.currentService(), nil
	default:
		wt.win.mu.Unlock()
		return wt.world.currentService(), nil
	}
}

func (wt *windowTalker) Ask(ctx context.Context, request aidesk.Talk, words func(string)) (aidesk.Answer, error) {
	now := wt.world.currentService()
	wt.world.mu.Lock()
	wt.world.sent++
	if request.To != now.To() {
		wt.world.wrong = true
	}
	wt.world.sentTo = append(wt.world.sentTo, string(request.To))
	wt.world.mu.Unlock()
	words("All good.")
	return aidesk.Answer{Text: "All good.", Counted: true, In: 100, Out: 20}, nil
}

type unattendedWorld struct {
	t           *testing.T
	services    [2]aidesk.Connection
	nowIndex    int
	disk        storeSnapshot
	diskVersion int
	wins        [2]*unattendedWindow

	mu     sync.Mutex
	sent   int
	wrong  bool
	cut    bool
	sentTo []string
}

func newUnattendedWorld(t *testing.T) *unattendedWorld {
	t.Helper()
	price := &aidesk.Price{In: 100, Out: 1000}
	w := &unattendedWorld{
		t: t,
		services: [2]aidesk.Connection{
			{State: Ready, Name: "Service A", Address: "https://api.openai.com/v1", Model: "small", Price: price},
			{State: Ready, Name: "Service B", Address: elsewhere, Model: "small", Price: price},
		},
		diskVersion: 1,
	}
	seed := due(t, HelperWeek)
	w.disk = cloneSnapshot(seed.Store.Dump())
	now := seed.Clock.Now()
	for i := range w.wins {
		win := &unattendedWindow{
			home:        household(t),
			diskVersion: w.diskVersion,
			step:        "idle",
			paused:      make(chan string),
			resume:      make(chan error),
			done:        make(chan error, 1),
		}
		win.Clock.Set(now)
		loadSnapshot(t, win.Store, w.disk)
		talker := &windowTalker{world: w, win: win}
		win.API = NewWith(win.Kernel, Outside{
			Talker: talker,
			Keep: func(ctx context.Context) error {
				win.mu.Lock()
				phase := win.phase
				win.mu.Unlock()
				if phase != phaseNoting {
					return nil
				}
				win.paused <- "noted"
				err := <-win.resume
				win.mu.Lock()
				if err == nil {
					win.phase = phaseKept
				} else {
					win.phase = phaseIdle
				}
				win.mu.Unlock()
				return err
			},
		})
		w.wins[i] = win
	}
	return w
}

func (w *unattendedWorld) currentService() aidesk.Connection {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.services[w.nowIndex]
}

func (w *unattendedWorld) switchService() {
	w.mu.Lock()
	w.nowIndex = 1 - w.nowIndex
	w.mu.Unlock()
}

func (w *unattendedWorld) fresh(i int) bool {
	return w.wins[i].diskVersion == w.diskVersion
}

func (w *unattendedWorld) save(i int) {
	w.disk = cloneSnapshot(w.wins[i].Store.Dump())
	w.diskVersion++
	w.wins[i].diskVersion = w.diskVersion
}

func (w *unattendedWorld) load(i int) {
	loadSnapshot(w.t, w.wins[i].Store, w.disk)
	w.wins[i].diskVersion = w.diskVersion
}

func (w *unattendedWorld) memHelper(i int) smart.Helper {
	w.t.Helper()
	s := must(kernel.Query(w.t.Context(), w.wins[i].Kernel, func(r kernel.Reader) (smart.Settings, error) {
		return hints(r)
	}))(w.t)
	return s.Helpers[string(HelperWeek)]
}

func (w *unattendedWorld) agree(i int) bool {
	win := w.wins[i]
	if win.step != "idle" || !w.fresh(i) {
		return false
	}
	now := string(w.currentService().To())
	if w.memHelper(i).Service == now {
		return false
	}
	must(win.Preview(w.t.Context(), string(HelperWeek), Totals))(w.t)
	must(win.Allow(w.t.Context(), string(HelperWeek), Totals))(w.t)
	w.save(i)
	return true
}

func (w *unattendedWorld) reload(i int) bool {
	if w.wins[i].step != "idle" || w.fresh(i) {
		return false
	}
	w.load(i)
	return true
}

// note runs Unattended.tla's Note(w) by starting RunDue until it either pauses after noting the run
// or exits immediately because the helper is not due or agreed for another service.
func (w *unattendedWorld) note(i int) (noted bool, alreadyRan bool) {
	win := w.wins[i]
	if win.step != "idle" {
		return false, false
	}
	beforeHelper := w.memHelper(i)
	ctx, cancel := context.WithCancel(w.t.Context())
	win.cancel = cancel
	win.mu.Lock()
	win.phase = phaseStarting
	win.mu.Unlock()
	go func() {
		win.done <- win.RunDue(ctx)
	}()
	select {
	case got := <-win.paused:
		if got != "noted" {
			w.t.Fatalf("expected noted pause, got %q", got)
		}
		win.step = "noted"
		return true, false
	case err := <-win.done:
		cancel()
		win.cancel = nil
		win.mu.Lock()
		win.phase = phaseIdle
		win.mu.Unlock()
		if err != nil {
			w.t.Fatalf("RunDue failed before noting: %v", err)
		}
		return false, beforeHelper.LastRun > 0
	}
}

// keepNote runs Unattended.tla's KeepNote(w): when fresh, saves to disk and advances to "kept";
// when stale, reloads from disk, fails Keep, and returns to "idle".
func (w *unattendedWorld) keepNote(i int) (kept bool) {
	win := w.wins[i]
	if win.step != "noted" {
		return false
	}
	if w.fresh(i) {
		w.save(i)
		win.resume <- nil
		got := <-win.paused
		if got != "kept" {
			w.t.Fatalf("expected kept pause, got %q", got)
		}
		win.step = "kept"
		return true
	}
	// Another window saved first: take what is on disk and abort before asking.
	w.load(i)
	win.resume <- errWindowOvertaken
	err := <-win.done
	win.cancel()
	win.cancel = nil
	isError(w.t, err, errWindowOvertaken)
	win.step = "idle"
	return false
}

// finish runs Unattended.tla's Send(w) or GiveUp(w) once the note is kept on disk.
func (w *unattendedWorld) finish(i int) (outcome string) {
	win := w.wins[i]
	if win.step != "kept" {
		return ""
	}
	sentBefore := w.sentCount()
	win.resume <- nil
	err := <-win.done
	win.cancel()
	win.cancel = nil
	win.mu.Lock()
	win.phase = phaseIdle
	win.mu.Unlock()
	if err != nil {
		w.t.Fatalf("RunDue finish failed: %v", err)
	}
	win.step = "idle"
	if w.sentCount() > sentBefore {
		if w.fresh(i) {
			w.save(i)
		}
		return "sent"
	}
	// GiveUp: service changed before sending, so takeBack cleared the note in memory.
	if w.fresh(i) {
		w.save(i)
		return "gave up fresh"
	}
	w.load(i)
	w.cut = true
	return "gave up stale"
}

// closeWindow runs Unattended.tla's Close(w): abandons the in-progress helper without saving,
// reloads from disk as if reopened, and marks cut = true.
func (w *unattendedWorld) closeWindow(i int) bool {
	win := w.wins[i]
	if win.step == "idle" {
		return false
	}
	win.cancel()
	win.resume <- errWindowClosed
	<-win.done
	win.cancel = nil
	win.mu.Lock()
	win.phase = phaseIdle
	win.mu.Unlock()
	w.load(i)
	win.step = "idle"
	w.cut = true
	return true
}

func (w *unattendedWorld) sentCount() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.sent
}

func (w *unattendedWorld) cleanup() {
	for i := range w.wins {
		if w.wins[i].step != "idle" {
			w.closeWindow(i)
		}
	}
}

// checkInvariants verifies every invariant of formal/assistant/Unattended.tla:
// AskedOnce, OnlyTheAgreed, and StaysDue.
func (w *unattendedWorld) checkInvariants() {
	w.t.Helper()
	w.mu.Lock()
	sent, wrong := w.sent, w.wrong
	w.mu.Unlock()
	if sent > 1 {
		w.t.Fatalf("AskedOnce violated: sent %d requests on one day", sent)
	}
	if wrong {
		w.t.Fatalf("OnlyTheAgreed violated: sent to a service that did not match settings")
	}
	diskRan := diskHelperState(w.t, w.disk).LastRun > 0
	if diskRan && sent == 0 && !w.cut && w.wins[0].step != "kept" && w.wins[1].step != "kept" {
		w.t.Fatalf("StaysDue violated: disk.ran=true, sent=0, cut=false, steps=(%s, %s)", w.wins[0].step, w.wins[1].step)
	}
}

// The actions of formal/assistant/Unattended.tla: Switch, Agree, Reload, Note, KeepNote (fresh and
// overtaken), Send, GiveUp (fresh and stale), and Close across two windows sharing one disk and one
// device service setting.
func TestUnattendedFollowsTheSpecification(t *testing.T) {
	random := chance(1301)
	seen := map[string]int{}
	type action struct {
		kind string
		win  int
	}
	for range 200 {
		w := newUnattendedWorld(t)
		switches := 0
		for range 30 {
			now := string(w.currentService().To())
			var actions []action
			if switches < 4 {
				actions = append(actions, action{kind: "switch"})
			}
			for i := range w.wins {
				switch w.wins[i].step {
				case "idle":
					h := w.memHelper(i)
					if w.fresh(i) {
						if h.Service != now {
							actions = append(actions, action{kind: "agree", win: i}, action{kind: "agree", win: i})
						}
					} else {
						actions = append(actions, action{kind: "reload", win: i}, action{kind: "reload", win: i})
					}
					if h.LastRun == 0 && h.Service == now || random.under(4) == 0 {
						actions = append(actions, action{kind: "note", win: i})
					}
				case "noted":
					actions = append(actions, action{kind: "keep", win: i})
					if random.under(4) == 0 {
						actions = append(actions, action{kind: "close", win: i})
					}
				case "kept":
					actions = append(actions, action{kind: "finish", win: i})
					if random.under(4) == 0 {
						actions = append(actions, action{kind: "close", win: i})
					}
				}
			}
			if len(actions) == 0 {
				break
			}
			act := actions[random.under(int64(len(actions)))]
			switch act.kind {
			case "switch":
				w.switchService()
				switches++
				seen["switched"]++
			case "agree":
				if w.agree(act.win) {
					seen["agreed"]++
					// Agreeing sets Since to today so the helper does not fire immediately on the
					// same day. When nothing has run yet and both windows are idle, advance one day
					// so the newly agreed service can also be exercised in this walk.
					if w.sentCount() == 0 && diskHelperState(t, w.disk).LastRun == 0 &&
						w.wins[0].step == "idle" && w.wins[1].step == "idle" {
						nextDay := w.wins[0].Clock.Now().AddDate(0, 0, 1)
						w.wins[0].Clock.Set(nextDay)
						w.wins[1].Clock.Set(nextDay)
					}
				}
			case "reload":
				if w.reload(act.win) {
					seen["reloaded"]++
				}
			case "note":
				noted, alreadyRan := w.note(act.win)
				if noted {
					seen["noted"]++
				} else if alreadyRan {
					seen["already ran"]++
				}
			case "keep":
				if w.keepNote(act.win) {
					seen["kept"]++
				} else {
					seen["overtaken at keep"]++
				}
			case "finish":
				if out := w.finish(act.win); out != "" {
					seen[out]++
				}
			case "close":
				if w.closeWindow(act.win) {
					seen["closed"]++
				}
			}
			w.checkInvariants()
		}
		w.cleanup()
		w.checkInvariants()
	}
	often(t, seen,
		"switched", "agreed", "reloaded", "noted", "kept", "overtaken at keep",
		"sent", "gave up fresh", "gave up stale", "closed", "already ran",
	)
}

// Explicit deterministic scenarios covering every guard in formal/assistant/Unattended.tla:
// Fresh, KeepFirst, LookAgain, and TakeBack.
func TestUnattendedGuards(t *testing.T) {
	t.Run("fresh_and_keep_first_prevent_double_send", func(t *testing.T) {
		w := newUnattendedWorld(t)
		defer w.cleanup()

		if noted, _ := w.note(0); !noted {
			t.Fatal("window 0 did not note")
		}
		if noted, _ := w.note(1); !noted {
			t.Fatal("window 1 did not note")
		}
		if !w.keepNote(0) {
			t.Fatal("window 0 should save its note first")
		}
		if w.keepNote(1) {
			t.Fatal("window 1 must be overtaken because it is stale")
		}
		if out := w.finish(0); out != "sent" {
			t.Fatalf("window 0 finish = %q, want sent", out)
		}
		if noted, alreadyRan := w.note(1); noted || !alreadyRan {
			t.Fatalf("window 1 after reload: noted=%v alreadyRan=%v, want false/true", noted, alreadyRan)
		}
		w.checkInvariants()
		if w.sentCount() != 1 {
			t.Fatalf("sent %d requests, want 1", w.sentCount())
		}
	})

	t.Run("look_again_and_take_back_keep_helper_due", func(t *testing.T) {
		w := newUnattendedWorld(t)
		defer w.cleanup()

		if noted, _ := w.note(0); !noted {
			t.Fatal("window 0 did not note")
		}
		if !w.keepNote(0) {
			t.Fatal("window 0 did not keep its note")
		}
		// Settings switch to service B after the note is on disk and before Send.
		w.switchService()
		if out := w.finish(0); out != "gave up fresh" {
			t.Fatalf("window 0 finish = %q, want gave up fresh", out)
		}
		w.checkInvariants()
		if w.sentCount() != 0 {
			t.Fatalf("sent %d requests to unagreed service, want 0", w.sentCount())
		}
		if diskHelperState(t, w.disk).LastRun != 0 {
			t.Fatal("TakeBack did not clear LastRun on disk")
		}

		// Switching back to service A lets the helper run because it stayed due.
		w.switchService()
		if noted, _ := w.note(0); !noted {
			t.Fatal("helper did not stay due after TakeBack")
		}
		if !w.keepNote(0) {
			t.Fatal("window 0 did not keep its second note")
		}
		if out := w.finish(0); out != "sent" {
			t.Fatalf("window 0 finish = %q, want sent", out)
		}
		w.checkInvariants()
		if w.sentCount() != 1 {
			t.Fatalf("sent %d requests, want 1", w.sentCount())
		}
	})

	t.Run("gave_up_stale_after_other_window_agreed", func(t *testing.T) {
		w := newUnattendedWorld(t)
		defer w.cleanup()

		if noted, _ := w.note(0); !noted {
			t.Fatal("window 0 did not note")
		}
		if !w.keepNote(0) {
			t.Fatal("window 0 did not keep its note")
		}
		// Settings switch to service B, window 1 reloads and agrees to service B, making window 0 stale.
		w.switchService()
		if !w.reload(1) {
			t.Fatal("window 1 should reload the kept note")
		}
		if !w.agree(1) {
			t.Fatal("window 1 should agree to the new service")
		}
		if out := w.finish(0); out != "gave up stale" {
			t.Fatalf("window 0 finish = %q, want gave up stale", out)
		}
		w.checkInvariants()
		if w.sentCount() != 0 || !w.cut {
			t.Fatalf("sent=%d cut=%v, want 0/true", w.sentCount(), w.cut)
		}
	})
}
