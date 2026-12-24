// SPDX-License-Identifier: MIT

package routines_test

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
)

// helper is the one that sums up the week.
func (w *window) helper(t *testing.T) assistant.Helper { return w.helperOf(t, assistant.HelperWeek) }

func (w *window) helperOf(t *testing.T, kind assistant.HelperKind) assistant.Helper {
	t.Helper()
	page, err := w.host.Assistant.Automations(t.Context())
	ok(t, err)
	at := slices.IndexFunc(page.Senders, func(h assistant.Helper) bool { return h.Kind == kind })
	if at < 0 {
		t.Fatalf("there is no helper %s", kind)
	}
	return page.Senders[at]
}

// agree looks at what the helper of the week would send, allows it and switches it on.
func (w *window) agree(t *testing.T) { w.agreeTo(t, assistant.HelperWeek) }

func (w *window) agreeTo(t *testing.T, kind assistant.HelperKind) {
	t.Helper()
	helper := w.helperOf(t, kind)
	_, err := w.host.Assistant.Preview(t.Context(), helper.ID, helper.Least)
	ok(t, err)
	_, err = w.host.Assistant.Allow(t.Context(), helper.ID, helper.Least)
	ok(t, err)
	_, err = w.host.Assistant.SetHelper(t.Context(), helper.ID, assistant.Daily)
	ok(t, err)
}

// A helper that is on asks once on the next day, however often and in however many windows the app is open.
func TestAHelperAsksOnceADay(t *testing.T) {
	c := newComputer()
	first := c.window(t)
	first.household(t)
	first.agree(t)
	first.pass(time.Minute)
	second := c.window(t)
	c.pass(2 * time.Hour) // still the same day
	if c.service.asked != 0 {
		t.Fatalf("it asks %d times on the day it was switched on", c.service.asked)
	}
	c.pass(4 * time.Hour)
	if c.service.asked != 1 {
		t.Fatalf("two windows ask %d times, want once", c.service.asked)
	}
	for i, w := range []*window{first, second} {
		ok(t, w.keeper.Elsewhere(t.Context()))
		if w.helper(t).Last == nil || w.keeper.Status().State != settings.SavingQuiet {
			t.Errorf("window %d: %+v, %+v", i, w.helper(t).Last, w.keeper.Status())
		}
	}
	c.close()
	c.window(t)
	c.pass(5 * time.Minute)
	if c.service.asked != 1 {
		t.Errorf("opened again, it has asked %d times", c.service.asked)
	}
}

// Nobody is asked without consent, for another service than the agreed one, while AI is off, or while this
// window may not work.
func TestAHelperAsksNobody(t *testing.T) {
	for name, block := range map[string]func(*testing.T, *window){
		"nobody agreed": func(t *testing.T, w *window) {
			helper := w.helper(t)
			_, err := w.host.Assistant.Allow(t.Context(), helper.ID, assistant.Nothing)
			ok(t, err)
		},
		"it was switched off": func(t *testing.T, w *window) {
			_, err := w.host.Assistant.SetHelper(t.Context(), w.helper(t).ID, assistant.Never)
			ok(t, err)
		},
		"AI is off":                  func(_ *testing.T, w *window) { w.service.state = aidesk.Off },
		"the service is another one": func(_ *testing.T, w *window) { w.service.address = "https://other.example/v1" },
		"the household is locked":    func(_ *testing.T, w *window) { w.locked = true },
	} {
		t.Run(name, func(t *testing.T) {
			c := newComputer()
			w := c.window(t)
			w.household(t)
			w.agree(t)
			block(t, w)
			w.pass(time.Minute)
			c.pass(2 * day)
			if c.service.asked != 0 {
				t.Errorf("it asks %d times", c.service.asked)
			}
		})
	}
}

// A service that could not be reached is asked within the hour in which it is back.
func TestAHelperTriesAgain(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.agree(t)
	c.service.state = aidesk.Offline
	c.pass(12 * time.Hour)
	if c.service.asked != 0 {
		t.Fatal("it asks although there is no connection")
	}
	c.service.state = aidesk.Ready
	c.pass(time.Hour + 2*time.Minute)
	if c.service.asked != 1 {
		t.Errorf("it asks %d times, want once", c.service.asked)
	}
}

// While an answer is on its way, a bill that comes due is booked, and the app asks nobody else.
func TestAnAnswerHoldsUpNothing(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.agree(t)
	w.pass(time.Minute)
	booked := 0
	c.service.during = func() {
		w.bill(t, "Rent", "checking", date(9))
		w.own.Look()
		c.pass(5 * time.Minute)
		booked = w.count("Rent")
	}
	c.sleep(day)
	if booked != 1 || c.service.asked != 1 {
		t.Errorf("booked %d times during the answer, asked %d times", booked, c.service.asked)
	}
	if w.helper(t).Last == nil || w.keeper.Status().State != settings.SavingQuiet {
		t.Errorf("%+v, %+v", w.helper(t).Last, w.keeper.Status())
	}
}

// A person saves something in the other window after a helper noted that it asks. Nothing is sent. This window
// stops saving and asks the person, and the other one asks the service once.
//
// The note is work of the app itself, but it changes only what the history leaves out, so the device does not
// know that it could give it up. The question to the person loses nothing, while giving up the wrong changes
// would. It is rare, because the window saves right before and after the note.
func TestTheOtherWindowSavesBeforeItAsks(t *testing.T) {
	for at, name := range []string{"the first window asks", "the second window asks"} {
		t.Run(name, func(t *testing.T) {
			c := newComputer()
			first := c.window(t)
			first.household(t)
			first.agree(t)
			first.pass(time.Minute)
			windows := []*window{first, c.window(t)}
			asks, other := windows[at], windows[1-at]
			other.locked = true // it does nothing by itself for now
			overtaken := false
			asks.noted = func() {
				overtaken = true
				ok(t, other.app.PutTask(domain.Task{ID: "mine", Title: "Mine", Status: domain.StatusOpen, Priority: domain.PriorityLow}))
				ok(t, other.keeper.Save(t.Context()))
			}
			c.now = c.now.Add(day)
			for range 90 { // seconds
				c.pass(time.Second)
				if overtaken {
					break
				}
			}
			if !overtaken || c.service.asked != 0 || asks.keeper.Status().State != settings.SavingStopped {
				t.Fatalf("overtaken: %v, asked %d times, %+v", overtaken, c.service.asked, asks.keeper.Status())
			}
			other.locked = false
			c.pass(10 * time.Minute)
			if c.service.asked != 1 || len(other.app.Conversations()) != 1 || len(other.app.Tasks()) != 1 || other.keeper.Status().State != settings.SavingQuiet {
				t.Errorf("asked %d times, %d conversations, %d tasks, %+v", c.service.asked, len(other.app.Conversations()), len(other.app.Tasks()), other.keeper.Status())
			}
			// The person takes what the other window saved.
			ok(t, asks.keeper.OpenSaved(t.Context(), true))
			c.pass(90 * time.Minute) // still the same day
			if c.service.asked != 1 || asks.helper(t).Last == nil || asks.keeper.Status().State != settings.SavingQuiet {
				t.Errorf("asked %d times, %+v, %+v", c.service.asked, asks.helper(t).Last, asks.keeper.Status())
			}
		})
	}
}

// The app is locked while the first helper asks. The second one waits until it is open again.
func TestLockedBetweenTwoHelpers(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.agree(t)
	w.agreeTo(t, assistant.HelperMonth)
	w.pass(time.Minute)
	c.service.during = func() { w.locked = true }
	c.sleep(day)
	if c.service.asked != 1 {
		t.Fatalf("it asks %d times while it is locked", c.service.asked)
	}
	c.service.during, w.locked = nil, false
	c.pass(3 * time.Minute)
	if c.service.asked != 2 || w.keeper.Status().State != settings.SavingQuiet {
		t.Errorf("it asks %d times, want twice: %+v", c.service.asked, w.keeper.Status())
	}
}

// Another household is opened while an answer is on its way. Nothing of the answer gets into that one.
func TestAnotherHouseholdDuringAnAnswer(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.agree(t)
	w.agreeTo(t, assistant.HelperMonth)
	w.pass(time.Minute)
	c.service.during = func() { ok(t, w.home.Enter(t.Context(), nil)) }
	c.sleep(day)
	c.pass(2 * time.Hour)
	if c.service.asked != 1 || len(w.app.Conversations()) != 0 || w.helper(t).Last != nil {
		t.Errorf("asked %d times, %d conversations, %+v", c.service.asked, len(w.app.Conversations()), w.helper(t).Last)
	}
}

// While the app books what is due, no helper asks: its answer would be about the day before.
func TestAHelperWaitsForWhatIsDue(t *testing.T) {
	c := newComputer()
	w := c.window(t)
	w.household(t)
	w.agree(t)
	w.pass(time.Minute)
	during := -1
	w.errand = func() {
		c.pass(5 * time.Second)
		during = c.service.asked
	}
	c.sleep(day)
	if during != 0 || c.service.asked != 1 {
		t.Errorf("asked %d times while it worked, and %d times in all", during, c.service.asked)
	}
}

// While saving is off (unopened), no helper asks, even when one is due and routines have started.
// Once saving opens, the due helper runs and its result is saved.
func TestAHelperWaitsWhileSavingIsOff(t *testing.T) {
	c := newComputer()
	w := c.closed(t)
	w.household(t)
	w.agree(t)
	w.own.Start(w.host)
	c.pass(2 * day)
	if c.service.asked != 0 || w.helper(t).Last != nil {
		t.Fatalf("asked %d times while saving is off: %+v", c.service.asked, w.helper(t).Last)
	}
	_, err := w.keeper.Open(t.Context(), w.home)
	ok(t, err)
	c.pass(2 * time.Minute)
	if c.service.asked != 1 || w.helper(t).Last == nil || w.keeper.Status().State != settings.SavingQuiet {
		t.Errorf("asked %d times after saving opened: %+v, %+v", c.service.asked, w.helper(t).Last, w.keeper.Status())
	}
}
