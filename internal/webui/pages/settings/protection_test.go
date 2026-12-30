// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

func (f *fake) Reprotect(context.Context) error { f.called("reprotect"); return nil }

// TestTheProtectionOfTheServersCopy: whoever syncs with a short passcode reads it below the state, and the way to a
// longer one is there. Nothing about it stands anywhere else.
func TestTheProtectionOfTheServersCopy(t *testing.T) {
	const short = "The passcode of the copy on the server is shorter than sync asks for today."
	done := baseStartStatus()
	done.On, done.State, done.Step, done.Last = true, settings.SyncDone, "", done.Today
	cloud := func(protection settings.SyncProtection, own bool) func(*fake) {
		return func(f *fake) {
			st := done
			st.Protection, st.ShortPasscode = protection, own
			f.status, f.lock = &st, &settings.LockStatus{On: true, NeedsOld: true, Syncing: true}
		}
	}

	s, _ := open(t, "/settings?view=cloud", cloud(settings.ProtectionFine, false))
	if has(s, short)() {
		t.Error("the notice is there without a reason")
	}

	s, _ = open(t, "/settings?view=cloud", cloud(settings.ProtectionShort, true))
	s.WaitFor("the notice", has(s, short))
	if href, _ := s.Find("link", "Choose a longer passcode").Attr("href"); href != "/settings?view=vault&open=passcode" {
		t.Errorf("it leads to %q", href)
	}

	s, f := open(t, "/settings?view=cloud", cloud(settings.ProtectionShort, false))
	s.WaitFor("the notice", has(s, short))
	s.Press("button", "Use the passcode of this device")
	s.WaitFor("the command", f.has("reprotect"))

	s, _ = open(t, "/settings?view=cloud", cloud(settings.ProtectionWaits, false))
	s.WaitFor("the notice", has(s, "The copy on the server still opens with your passcode of before."))
}

// TestAPasscodeForSync: the form says before anybody types how long a passcode has to be, and why.
func TestAPasscodeForSync(t *testing.T) {
	const long, usual = "12 characters or more.", "4 characters or more. Letters"
	s, _ := open(t, "/settings?view=vault&open=passcode", func(f *fake) { f.lock = &settings.LockStatus{On: true, NeedsOld: true, Syncing: true} })
	s.WaitFor("what the passcode is for", has(s, "The copy on the server gets the new passcode too."))
	if !has(s, long)() || has(s, usual)() {
		t.Errorf("with sync:\n%s", s.Text())
	}
	s, _ = open(t, "/settings?view=vault&open=passcode", func(f *fake) { f.lock = &settings.LockStatus{On: true, NeedsOld: true} })
	s.WaitFor("the usual rule", has(s, usual))

	step := baseStartStatus()
	step.Step, step.Steps, step.ShortPasscode = settings.StepLock, append(step.Steps, settings.StepLock), true
	s, _ = open(t, "/settings?view=cloud&open=connect", func(f *fake) {
		f.status, f.lock = &step, &settings.LockStatus{On: true, NeedsOld: true}
	})
	s.WaitFor("the step", has(s, "It also protects the copy on the server, so sync asks for a longer one."))
	if !has(s, long)() || !has(s, "Present passcode")() {
		t.Errorf("the step:\n%s", s.Text())
	}
}

// protectedHousehold opens with one passcode only.
type protectedHousehold struct {
	settings.API
	joined chan string
}

func (protectedHousehold) StartSync(context.Context, string) error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: "passcode", Code: settings.ProblemOtherPasscode}}}
}

func (p protectedHousehold) JoinSync(_ context.Context, id, passcode string) error {
	p.joined <- id + " " + passcode
	return nil
}

// TestAHouseholdWithAnotherPasscode: the field for its passcode comes when the one of this device does not open it.
func TestAHouseholdWithAnotherPasscode(t *testing.T) {
	st, joined := baseStartStatus(), make(chan string, 1)
	st.Empty, st.HouseholdsState, st.Households = true, settings.HouseholdsReady, []settings.ServerHousehold{{ID: "ws-home", Name: "Family Home"}}
	s, _ := open(t, "/settings?view=cloud&open=connect", func(f *fake) {
		f.status, f.API = &st, protectedHousehold{f.API, joined}
	})
	s.WaitFor("the form", has(s, "Family Home on sync.example will be fetched to this device."))
	if has(s, "Passcode of this household")() {
		t.Fatal("it asks for the passcode before that is needed")
	}
	s.Press("button", "Start sync")
	s.WaitFor("the reason", has(s, "This household has another passcode on the server. Enter that one."))
	s.Fill("Passcode of this household", "7391")
	s.Press("button", "Start sync")
	s.WaitFor("joining", func() bool { return len(joined) == 1 })
	if got := <-joined; got != "ws-home 7391" {
		t.Errorf("joined %q", got)
	}
}

// TestWhatTheServerSees: a person reads it before the first sync as well as with it.
func TestWhatTheServerSees(t *testing.T) {
	done := baseStartStatus()
	done.On, done.State, done.Step, done.Last = true, settings.SyncDone, "", done.Today
	for name, st := range map[string]settings.SyncStatus{"without sync": {Today: done.Today, State: settings.SyncOff}, "with it": done} {
		s, _ := open(t, "/settings?view=cloud", func(f *fake) { f.status = &st })
		s.WaitFor(name+": what it sees", has(s, "Whoever runs the server can see your user name, the names of your devices"))
		if !has(s, "They cannot see what is in your household")() {
			t.Errorf("%s: what it does not see is missing", name)
		}
	}
}
