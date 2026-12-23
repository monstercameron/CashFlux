// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"errors"
	"syscall/js"
	"testing"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

const lockPasscode = "blue kite 7"

// lockCards shows the cards of the lock in the settings of a device with a passcode.
func lockCards(t *testing.T) (*render.Fixture, asked) {
	t.Helper()
	fixture := solp22Journal(t)
	// The fixture has no localStorage, and the wrong tries are kept there.
	storage := js.Global().Get("localStorage")
	t.Cleanup(func() { js.Global().Set("localStorage", storage) })
	js.Global().Set("localStorage", js.Global().Call("eval", `(() => {
		const kept = new Map()
		return { getItem: (k) => kept.has(k) ? kept.get(k) : null, setItem: (k, v) => { kept.set(k, String(v)) }, removeItem: (k) => { kept.delete(k) } }
	})()`))
	saveAppLock(applock.Config{}.WithPasscode(lockPasscode, "salt", 5, ""))
	ask := asked{t: t}
	fixture.view.Render(uic.CreateElement(func() uic.Node {
		ask.atom = uistate.UseDialog()
		uistate.CaptureDialog(ask.atom)
		appLockSetupHandle = state.UseAtom("cf:applock-setup-open", false)
		appLockSetupMounted = true
		return uic.Fragment(appLockSection(nil), appLockDangerCard(nil))
	}))
	fixture.view.Stabilize()
	ask.atom.Set(nil)
	appLockSetupHandle.Set(false)
	return fixture.view, ask
}

// types answers the open dialog with a text.
func (a asked) types(text string) {
	a.t.Helper()
	request := a.atom.Get()
	if request == nil {
		a.t.Fatal("nothing was asked")
	}
	if !request.Secret {
		a.t.Error("what is typed can be read on the screen")
	}
	a.atom.Set(nil)
	request.OnResult(true, text)
}

func press(t *testing.T, view *render.Fixture, tag, label string) {
	t.Helper()
	all := view.AllByTag(tag)
	// The row around a switch has the same text, so the name of a control comes first.
	for _, named := range []func(*render.QueryNode) bool{
		func(el *render.QueryNode) bool { return el.Attr("aria-label") == label },
		func(el *render.QueryNode) bool { return el.Text() == label },
	} {
		for _, el := range all {
			if named(el) {
				el.Click()
				view.Stabilize()
				return
			}
		}
	}
	t.Fatalf("there is no %q", label)
}

func TestPausingTheLockNeedsThePasscode(t *testing.T) {
	view, ask := lockCards(t)
	press(t, view, "div", uistate.T("applock.toggleActive"))
	if !loadAppLock().Active() {
		t.Fatal("the lock was paused at once")
	}
	ask.types("something else")
	if !loadAppLock().Active() {
		t.Fatal("the lock was paused with a wrong passcode")
	}
	ask.types(" " + lockPasscode)
	if c := loadAppLock(); c.Active() || !c.Enabled {
		t.Fatalf("the lock was not paused: %+v", c)
	}
	if appLockTries.Tries() != "" {
		t.Error("the wrong try still counts")
	}
}

func TestChangingAndRemovingTheLockNeedThePasscode(t *testing.T) {
	view, ask := lockCards(t)
	press(t, view, "button", uistate.T("applock.cmdRemove"))
	if ask.message() != uistate.T("applock.confirmRemove") {
		t.Fatalf("asked %q", ask.message())
	}
	ask.answer(false)
	if !loadAppLock().Active() {
		t.Error("the lock was removed after a no")
	}
	press(t, view, "button", uistate.T("applock.cmdChange"))
	if appLockSetupHandle.Get() {
		t.Fatal("the form for another passcode opened at once")
	}
	ask.types(lockPasscode)
	if !appLockSetupHandle.Get() {
		t.Error("the form for another passcode did not open")
	}
}

func TestWrongPasscodesMakeWait(t *testing.T) {
	_, ask := lockCards(t)
	allowed := 0
	try := func() { confirmPasscode("Passcode", func() { allowed++ }) }
	try()
	for range 5 {
		ask.types("wrong")
	}
	if ask.message() != "" {
		t.Error("it asks again at once after five wrong tries")
	}
	try()
	ask.types(lockPasscode)
	if allowed != 0 {
		t.Error("nobody had to wait")
	}
	_ = appLockTries.KeepTries("")
	try()
	ask.types(lockPasscode)
	if allowed != 1 {
		t.Errorf("allowed %d times", allowed)
	}
}

// A passkey counts as the passcode when it is used for this question. When it is not, the passcode is asked.
func TestAPasskeyAnswersForThePasscode(t *testing.T) {
	_, ask := lockCards(t)
	read, kept := readPasskey, lockedPasskey
	t.Cleanup(func() { readPasskey, lockedPasskey = read, kept })
	lockedPasskey = [3]string{"id", "salt", "vault"}
	asked, allowed, code, failure := 0, 0, lockPasscode, error(nil)
	readPasskey = func(done func(string, error)) { asked++; done(code, failure) }
	try := func() { confirmPasscode("Passcode", func() { allowed++ }) }
	try()
	try()
	if asked != 2 || allowed != 2 || ask.message() != "" {
		t.Errorf("asked %d times, allowed %d", asked, allowed)
	}
	code = "that of an earlier lock"
	try()
	if allowed != 2 || ask.message() != "Passcode" {
		t.Errorf("allowed %d, asked %q", allowed, ask.message())
	}
	ask.answer(false)
	code, failure = "", errors.New("cancelled")
	try()
	ask.types(lockPasscode)
	if allowed != 3 {
		t.Errorf("allowed %d", allowed)
	}
}

// A page that was opened with a recovery key does not know the passcode, and asks for it all the same.
func TestAfterARecoveryKeyThePasscodeIsAsked(t *testing.T) {
	_, ask := lockCards(t)
	activePasscode = ""
	allowed := 0
	confirmPasscode("Passcode", func() { allowed++ })
	if allowed != 0 || ask.message() != "Passcode" {
		t.Fatalf("allowed %d, asked %q", allowed, ask.message())
	}
	ask.types("")
	ask.types(lockPasscode)
	if allowed != 1 {
		t.Errorf("allowed %d", allowed)
	}
}
