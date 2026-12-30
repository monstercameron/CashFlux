// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package saving_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/saving"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

var errDevice = errors.New("device")

// keeper notes what it is asked to do, and fails when fails is set.
type keeper struct {
	mu     sync.Mutex
	status *rx.Signal[settings.SavingStatus]
	calls  []string
	fails  error
	left   []string
}

func (k *keeper) call(name string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.calls = append(k.calls, name)
	return k.fails
}

func (k *keeper) fail(err error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.fails = err
}

func (k *keeper) called(name string) int {
	k.mu.Lock()
	defer k.mu.Unlock()
	n := 0
	for _, each := range k.calls {
		if each == name {
			n++
		}
	}
	return n
}

func (k *keeper) Try(context.Context) error { return k.call("try") }

func (k *keeper) Copy(context.Context) (settings.File, int, error) {
	return settings.File{Name: "window.json", Type: "application/json", Data: []byte("{}"), Left: k.left}, 7, k.call("copy")
}

func (k *keeper) Copied(through int) {
	if through == 7 {
		_ = k.call("copied")
	}
	now := k.status.Peek()
	now.Copied = true
	k.status.Set(now)
}

func (k *keeper) OpenSaved(_ context.Context, sure bool) error {
	if !sure && !k.status.Peek().Copied {
		return k.call("opened without asking")
	}
	return k.call("open")
}

func (k *keeper) Rescue(context.Context) (settings.File, error) {
	return settings.File{Name: "damaged.json", Data: []byte("{}")}, k.call("rescue")
}

func (k *keeper) StartOver(context.Context) error { return k.call("new") }

func (k *keeper) OpenRest(context.Context) error { return k.call("rest") }

func (k *keeper) SaveAgain(context.Context) error { return k.call("save-again") }

type screen struct {
	*webuitest.Screen
	*keeper
	browser *device.Mock
	loaded  int // how often the page was loaded again
	at      *router.Context
}

func open(t *testing.T, status settings.SavingStatus) *screen {
	t.Helper()
	return openWith(t, status, nil)
}

func openWith(t *testing.T, status settings.SavingStatus, lasting *saving.Lasting) *screen {
	t.Helper()
	k, browser := &keeper{status: rx.New(status)}, &device.Mock{}
	out := &screen{keeper: k, browser: browser}
	frame := saving.Frame(saving.Options{Saving: k, Status: k.status.Get, Reload: func() { out.loaded++ }, Lasting: lasting}, func(_ context.Context, _ *router.Context, outlet h.Node) h.Node {
		return h.Fragment(h.Button(h.T("Add")), outlet)
	})
	out.Screen = webuitest.New(t).Open(t, "/t/{page}", "/t/one", func(ctx context.Context, rc *router.Context) h.Node {
		out.at = rc
		return frame(device.WithMock(ctx, browser), rc, h.P(h.T("The page")))
	}, saving.Copy)
	return out
}

func (s *screen) says(t *testing.T, want string) {
	t.Helper()
	s.WaitFor(want, func() bool { return strings.Contains(s.Text(), want) })
}

func (s *screen) waits(t *testing.T, call string) {
	t.Helper()
	s.WaitFor(call, func() bool { return s.called(call) == 1 })
}

func TestNothingIsShownWhileAllIsWell(t *testing.T) {
	s := open(t, settings.SavingStatus{})
	if got := strings.TrimSpace(s.Text()); got != "AddThe page" {
		t.Errorf("it says %q", got)
	}
}

func TestASaveFails(t *testing.T) {
	for trouble, want := range map[settings.Trouble]string{
		settings.TroubleNoRoom: "no room left", settings.TroubleRefused: "does not let CashFlux save", settings.TroubleLocked: "until you unlock it",
		settings.TroubleUnread: "does not write over it", settings.TroubleOther: "Something went wrong while saving",
	} {
		t.Run(string(trouble), func(t *testing.T) {
			s := open(t, settings.SavingStatus{State: settings.SavingFails, Trouble: trouble, Unsaved: 1})
			s.says(t, "Your latest changes are not saved")
			s.says(t, want)
			s.says(t, "The page")
			s.Press("button", "Try again")
			s.waits(t, "try")
			s.status.Set(settings.SavingStatus{})
			s.WaitFor("the message to go", func() bool { return !strings.Contains(s.Text(), "not saved") })
		})
	}
}

func TestACopy(t *testing.T) {
	s := open(t, settings.SavingStatus{State: settings.SavingFails, Trouble: settings.TroubleOther, Unsaved: 1})
	s.Press("button", "Download a copy")
	s.waits(t, "copied")
	s.says(t, "Copy downloaded. You can bring it back")
	if len(s.browser.Downloads) != 1 || s.browser.Downloads[0].Filename != "window.json" {
		t.Errorf("downloaded %+v", s.browser.Downloads)
	}

	s = open(t, settings.SavingStatus{State: settings.SavingFails, Trouble: settings.TroubleOther, Unsaved: 1})
	s.left = []string{"receipt.jpg"}
	s.Press("button", "Download a copy")
	s.says(t, "without these files: receipt.jpg")

	s = open(t, settings.SavingStatus{State: settings.SavingFails, Trouble: settings.TroubleOther, Unsaved: 1})
	s.fail(errDevice)
	s.Press("button", "Download a copy")
	s.says(t, "The copy could not be made")
	if s.called("copied") != 0 {
		t.Error("a copy that failed counts")
	}
	s.Press("button", "Try again")
	s.says(t, "That did not work yet.")
}

func TestAnotherWindowHasSaved(t *testing.T) {
	stopped := settings.SavingStatus{State: settings.SavingStopped, Unsaved: 2}
	s := open(t, stopped)
	s.says(t, "2 changes in this window are not saved")
	s.Press("button", "Open what is saved")
	s.says(t, "2 changes are only in this window and in no copy")
	s.Press("button", "Keep them")
	if s.called("open")+s.called("opened without asking") != 0 {
		t.Fatal("it opened what is saved without a yes")
	}
	s.Press("button", "Open what is saved")
	s.Press("button", "Give them up")
	s.waits(t, "open")

	s = open(t, stopped)
	s.Press("button", "Download a copy of this window")
	s.says(t, "You have a copy of this window.")
	s.fail(errDevice)
	s.Press("button", "Open what is saved")
	s.waits(t, "open")
	s.says(t, "Nothing was changed.")
	if strings.Contains(s.Text(), "Give up the changes") {
		t.Error("it asks although there is a copy")
	}
}

func TestTheHouseholdCannotBeOpened(t *testing.T) {
	for trouble, want := range map[settings.Trouble]string{
		settings.TroubleUnread: "did not hand it out", settings.TroubleLocked: "locked with a passcode", settings.TroublePasscode: "locked with a passcode",
	} {
		t.Run(string(trouble), func(t *testing.T) {
			s := open(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: trouble})
			s.says(t, want)
			if text := s.Text(); strings.Contains(text, "The page") || strings.Contains(text, "Start a new household") {
				t.Errorf("it says %q", text)
			}
			s.Press("button", "Try again")
			s.waits(t, "try")
		})
	}
}

// What somebody entered into the empty household would go when the real one opens.
func TestNothingCanBeEnteredBeforeTheHouseholdIsOpen(t *testing.T) {
	s := open(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleUnread, Copied: true})
	s.says(t, "could not be opened")
	if text := s.Text(); strings.Contains(text, "Add") || strings.Contains(text, "nowhere else") {
		t.Errorf("it says %q", text)
	}
	s.status.Set(settings.SavingStatus{})
	s.Find("button", "Add")
	s.says(t, "The page")
}

// The app can make changes by itself.
func TestAnUnopenedWindowWithChanges(t *testing.T) {
	s := open(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleUnread, Unsaved: 1})
	s.says(t, "1 change would be lost when the household opens.")
	s.Press("button", "Download a copy of this window")
	s.waits(t, "copied")
	s.WaitFor("the message to go", func() bool { return !strings.Contains(s.Text(), "nowhere else") })
	s.says(t, "Copy downloaded.")
	s.Press("button", "Try again")
	s.waits(t, "try")
}

// The household was read, so asking the device again is not all that is offered.
func TestAHouseholdThatThisVersionCannotShow(t *testing.T) {
	s := open(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleUnusable})
	s.says(t, "handed everything out, but CashFlux could not open it")
	s.Press("button", "Download what is saved")
	s.waits(t, "rescue")
	s.Press("button", "Try again")
	s.waits(t, "try")
	if text := s.Text(); strings.Contains(text, "Start a new household") || strings.Contains(text, "damaged") {
		t.Errorf("it says %q", text)
	}
}

func TestNobodyKnowsWhetherTheHouseholdIsOnAServer(t *testing.T) {
	s := open(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleOwner})
	s.says(t, "cannot read whether this household belongs to a server account")
	s.Press("button", "Download what is saved")
	s.waits(t, "rescue")
	s.Press("button", "Try again")
	s.waits(t, "try")
	if text := s.Text(); strings.Contains(text, "Start a new household") || strings.Contains(text, "damaged") {
		t.Errorf("it says %q", text)
	}
}

func TestANewerCashFluxHasSaved(t *testing.T) {
	for state, copied := range map[settings.SavingState]string{settings.SavingUnopened: "rescue", settings.SavingStopped: "copied"} {
		t.Run(copied, func(t *testing.T) {
			s := open(t, settings.SavingStatus{State: state, Trouble: settings.TroubleNewer, Copied: true})
			s.says(t, "A newer CashFlux has saved this household")
			s.says(t, "Reload this page")
			if text := s.Text(); strings.Contains(text, "Start a new household") || strings.Contains(text, "damaged") || strings.Contains(text, "Open what is saved") ||
				strings.Contains(text, "The page") != (state == settings.SavingStopped) {
				t.Errorf("it says %q", text)
			}
			if state == settings.SavingUnopened {
				s.Press("button", "Download what is saved")
			} else {
				s.Press("button", "Download a copy of this window")
			}
			s.waits(t, copied)
			s.Press("button", "Reload")
			s.WaitFor("the page to load again", func() bool { return s.loaded == 1 })
		})
	}
	s := open(t, settings.SavingStatus{State: settings.SavingStopped, Trouble: settings.TroubleNewer, Unsaved: 2})
	s.says(t, "2 changes in this window are not saved, because this version is too old")
	s.Press("button", "Download a copy of this window")
	s.says(t, "Nothing was deleted or changed.")
}

func TestAHouseholdOnAServer(t *testing.T) {
	s := open(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleServer, Copied: true})
	s.says(t, "This household is kept on a server")
	s.says(t, "This version of CashFlux cannot save there yet.")
	if text := s.Text(); strings.Contains(text, "The page") || strings.Contains(text, "Reload") || strings.Contains(text, "Start a new household") || strings.Contains(text, "damaged") {
		t.Errorf("it says %q", text)
	}
	s.Press("button", "Download what is saved")
	s.waits(t, "rescue")

	s = open(t, settings.SavingStatus{State: settings.SavingStopped, Trouble: settings.TroubleServer, Unsaved: 1})
	s.says(t, "1 change in this window is not saved, because this version of CashFlux cannot save on a server yet.")
	s.says(t, "The page")
	s.Press("button", "Download a copy of this window")
	s.waits(t, "copied")
}

// Going back to the earlier app is not undone by a window of the new one, and a copy of that window is of no
// use there.
func TestTheEarlierCashFluxIsBack(t *testing.T) {
	s := open(t, settings.SavingStatus{State: settings.SavingStopped, Trouble: settings.TroubleEarlier, Copied: true})
	s.says(t, "The earlier CashFlux is in use again")
	s.says(t, "You can close it.")
	if text := s.Text(); strings.Contains(text, "Reload") || strings.Contains(text, "Open what is saved") || strings.Contains(text, "newer CashFlux") {
		t.Errorf("it says %q", text)
	}
	s = open(t, settings.SavingStatus{State: settings.SavingStopped, Trouble: settings.TroubleEarlier, Unsaved: 2})
	s.says(t, "2 changes in this window are not saved")
	s.says(t, "Only the new CashFlux can open that copy.")
	s.Press("button", "Download a copy of this window")
	s.waits(t, "copied")
}

func TestWhatWasSavedIsGone(t *testing.T) {
	s := open(t, settings.SavingStatus{State: settings.SavingStopped, Trouble: settings.TroubleGone, Unsaved: 1})
	s.says(t, "What was saved on this device is gone")
	s.says(t, "This window still has your household, and nothing is written by itself.")
	if text := s.Text(); strings.Contains(text, "Open what is saved") || strings.Contains(text, "Start a new household") {
		t.Errorf("it says %q", text)
	}
	s.fail(errDevice)
	s.Press("button", "Save it here again")
	s.waits(t, "save-again")
	s.says(t, "Nothing was changed.")

	s.fail(nil)
	s.Press("button", "Download a copy of this window")
	s.waits(t, "copied")
	s.says(t, "You have a copy of this window. You can still save this household here again")

	s.Press("button", "Save it here again")
	s.WaitFor("save-again twice", func() bool { return s.called("save-again") == 2 })
	s.status.Set(settings.SavingStatus{})
	s.WaitFor("the message to go", func() bool { return !strings.Contains(s.Text(), "is gone") })
}

// Some of what was saved cannot be read. The person hears how much and until when before anything opens, and can have
// the file with everything first.
func TestAHouseholdInWhichChangesAreMissing(t *testing.T) {
	s := open(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleMissing, Missing: 4, Until: time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)})
	s.says(t, "Some of what you saved cannot be read any more")
	s.says(t, "At least 4 saved changes cannot be read. The newest change that is still there is from Dec 21, 2026.")
	s.says(t, "CashFlux saves nothing until you decide what to do")
	if strings.Contains(s.Text(), "The page") {
		t.Error("the household is shown before anybody chose")
	}
	s.Press("button", "Download what is saved")
	s.waits(t, "rescue")
	s.fail(errDevice)
	s.Press("button", "Open what is left")
	s.waits(t, "rest")
	s.says(t, "Nothing was changed.")
	s.status.Set(settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleMissing, Missing: 1})
	s.says(t, "At least 1 saved change cannot be read. Download")
	s.status.Set(settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleMissing})
	s.says(t, "CashFlux cannot tell how much is missing.")
	s.status.Set(settings.SavingStatus{})
	s.says(t, "The page")
}

func TestADamagedHousehold(t *testing.T) {
	s := open(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleDamaged})
	s.says(t, "is damaged, and so is its backup. Nothing was deleted")
	s.Press("button", "Download the damaged data")
	s.waits(t, "rescue")
	s.Press("button", "Start a new household") // it can be pressed once the download is over
	if len(s.browser.Downloads) != 1 {
		t.Errorf("downloaded %+v", s.browser.Downloads)
	}
	s.says(t, "The damaged data stays on this device")
	s.Press("button", "Cancel")
	if s.called("new") != 0 {
		t.Fatal("it starts over without a yes")
	}
	s.Press("button", "Start a new household")
	s.fail(errDevice)
	s.Press("button", "Start new")
	s.waits(t, "new")
	s.says(t, "Nothing was changed.")
	s.fail(nil)
	s.status.Set(settings.SavingStatus{})
	s.says(t, "The page")
}

func TestRescueDownloadNotesWhatItContains(t *testing.T) {
	const note = "everything as saved on this device, including connection details, and is meant for you only"
	for _, trouble := range []settings.Trouble{
		settings.TroubleDamaged,
		settings.TroubleNewer,
		settings.TroubleServer,
		settings.TroubleUnusable,
		settings.TroubleOwner,
	} {
		t.Run("shown_"+string(trouble), func(t *testing.T) {
			s := open(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: trouble})
			s.says(t, note)
		})
	}
	for _, trouble := range []settings.Trouble{
		settings.TroubleUnread,
		settings.TroubleLocked,
		settings.TroublePasscode,
		settings.TroublePending,
	} {
		t.Run("absent_"+string(trouble), func(t *testing.T) {
			s := open(t, settings.SavingStatus{State: settings.SavingUnopened, Trouble: trouble})
			if strings.Contains(s.Text(), note) {
				t.Errorf("unexpected rescue note for %s: %q", trouble, s.Text())
			}
		})
	}
}

func TestTheBrowserIsAskedOnce(t *testing.T) {
	for name, c := range map[string]struct {
		press  string
		answer settings.Permission
		fails  bool
		says   string
	}{
		"it agrees":      {"Ask the browser", settings.PermissionOn, false, "Your browser keeps your household now."},
		"it does not":    {"Ask the browser", settings.PermissionRefused, false, "Your browser did not agree. Make a backup"},
		"it cannot say":  {"Ask the browser", settings.PermissionNone, true, "That did not work."},
		"later":          {"Not now", "", false, ""},
		"later, and not": {"Not now", "", true, "That did not work."},
	} {
		t.Run(name, func(t *testing.T) {
			var broken error
			if c.fails {
				broken = errDevice
			}
			offer := rx.New(false)
			done := func(err error) error { offer.Set(false); return err }
			s := openWith(t, settings.SavingStatus{}, &saving.Lasting{Offer: offer.Get,
				Ask:   func(context.Context) (settings.Permission, error) { return c.answer, done(broken) },
				Later: func(context.Context) error { return done(broken) },
			})
			if strings.Contains(s.Text(), "Ask your browser") {
				t.Error("it is offered before there is a reason")
			}
			offer.Set(true)
			s.Flush()
			s.at.Navigate("/t/one?open=new")
			s.Flush()
			if strings.Contains(s.Text(), "Ask your browser") {
				t.Error("it pushes the page down while somebody works on it")
			}
			s.at.Navigate("/t/two")
			s.says(t, "Ask your browser to keep your household?")
			s.says(t, "The page")
			s.status.Set(settings.SavingStatus{State: settings.SavingFails, Trouble: settings.TroubleOther, Unsaved: 1})
			s.WaitFor("only what is urgent", func() bool { return !strings.Contains(s.Text(), "Ask your browser") })
			s.status.Set(settings.SavingStatus{})
			s.says(t, "Ask your browser to keep your household?")
			s.Press("button", c.press)
			s.WaitFor("the offer to go", func() bool { return !strings.Contains(s.Text(), "Ask your browser") })
			s.says(t, c.says)
		})
	}
}

func TestSwitchedNoticeShownOnceAndWaitsLasting(t *testing.T) {
	k, browser := &keeper{status: rx.New(settings.SavingStatus{})}, &device.Mock{}
	switched, kept, lasting := rx.New(true), rx.New(false), rx.New(true)
	dismissed := 0
	var fail error
	frame := saving.Frame(saving.Options{
		Saving: k, Status: k.status.Get,
		Lasting: &saving.Lasting{
			Offer: lasting.Get,
			Ask:   func(context.Context) (settings.Permission, error) { return settings.PermissionOn, nil },
			Later: func(context.Context) error { return nil },
		},
		Switched: &saving.Switched{
			Offer: switched.Get,
			Kept:  kept.Get,
			Done: func(context.Context) error {
				if fail != nil {
					return fail
				}
				dismissed++
				switched.Set(false)
				return nil
			},
		},
	}, func(_ context.Context, _ *router.Context, outlet h.Node) h.Node {
		return h.Fragment(h.Button(h.T("Add")), outlet)
	})
	var at *router.Context
	s := &screen{Screen: webuitest.New(t).Open(t, "/t/{page}", "/t/one", func(ctx context.Context, rc *router.Context) h.Node {
		at = rc
		return frame(device.WithMock(ctx, browser), rc, h.P(h.T("The page")))
	}, saving.Copy)}

	s.says(t, "Welcome to the new CashFlux")
	s.says(t, "Before anything is saved in the new format, a copy of your old data is kept on this device")
	if strings.Contains(s.Text(), "Ask your browser to keep your household?") {
		t.Fatal("lasting offer should wait until the switch notice is dismissed")
	}

	kept.Set(true)
	s.says(t, "you can see when it was kept under Settings, Backup and files")

	fail = errDevice
	s.Press("button", "Got it")
	s.says(t, "That did not work. This note stays until it does.")
	s.says(t, "Welcome to the new CashFlux")

	fail = nil
	s.Press("button", "Got it")
	s.WaitFor("switch notice dismissed", func() bool { return !strings.Contains(s.Text(), "Welcome to the new CashFlux") && dismissed == 1 })
	at.Navigate("/t/two")
	s.says(t, "Ask your browser to keep your household?")
}

// Whatever keeps a window from saving, no message after a change may call the change saved.
func TestOnlyAWindowThatSavesCallsAChangeSaved(t *testing.T) {
	status := rx.New(settings.SavingStatus{})
	stuck := (&saving.Options{Status: status.Get}).CannotSave()
	for state, want := range map[settings.SavingState]bool{
		settings.SavingQuiet: false, settings.SavingFails: true, settings.SavingStopped: true, settings.SavingUnopened: true,
	} {
		status.Set(settings.SavingStatus{State: state})
		if got := stuck(rx.Untracked()); got != want {
			t.Errorf("state %v: cannot save is %v", state, got)
		}
	}
	if (*saving.Options)(nil).CannotSave() != nil {
		t.Error("an app that keeps nothing has nothing to say about saving")
	}
}

// A recovery code can come when the person is on any page, and it is there until somebody has saved it.
func TestANewRecoveryCodeIsAnnounced(t *testing.T) {
	status, code := rx.New(settings.SavingStatus{}), rx.New(false)
	frame := saving.Frame(saving.Options{Status: status.Get, NewCode: code.Get}, func(_ context.Context, _ *router.Context, outlet h.Node) h.Node { return outlet })
	s := webuitest.New(t).Open(t, "/t", "/t", func(ctx context.Context, rc *router.Context) h.Node {
		return frame(ctx, rc, h.P(h.T("The page")))
	}, saving.Copy)
	if strings.Contains(s.Text(), "recovery code") {
		t.Errorf("without a code: %s", s.Text())
	}
	code.Set(true)
	s.WaitFor("the message", func() bool { return strings.Contains(s.Text(), "Save your new recovery code") })
	if href, _ := s.Find("link", "Show it").Attr("href"); href != "/settings?view=cloud&open=recovery" {
		t.Errorf("it leads to %q", href)
	}
	code.Set(false)
	s.WaitFor("the message to go", func() bool { return !strings.Contains(s.Text(), "recovery code") })
}
