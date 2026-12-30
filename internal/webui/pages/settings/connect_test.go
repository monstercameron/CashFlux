// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

type startRecorder struct {
	settings.API
	started chan string
}

func (r *startRecorder) StartSync(_ context.Context, householdID string) error {
	r.started <- householdID
	return nil
}

func baseStartStatus() settings.SyncStatus {
	return settings.SyncStatus{
		Today:     time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC),
		CanEdit:   true,
		State:     settings.SyncSetup,
		Steps:     []settings.SyncStep{settings.StepServer, settings.StepSignIn, settings.StepStart},
		Step:      settings.StepStart,
		Server:    "sync.example",
		Account:   "ana",
		Household: "Home",
		Here:      settings.Amounts{Accounts: 15, Transactions: 3512},
	}
}

func TestConnectStartStepStates(t *testing.T) {
	serverHouseholds := []settings.ServerHousehold{
		{ID: "ws-home", Name: "Family Home"},
		{ID: "ws-cabin", Name: "Cabin"},
	}

	t.Run("unknown list shows lookup and offers no send", func(t *testing.T) {
		st := baseStartStatus()
		st.Sample = true
		st.HouseholdsState = settings.HouseholdsUnknown
		s, _ := open(t, "/settings?view=cloud&open=connect", func(f *fake) { f.status = &st })
		s.WaitFor("lookup message", has(s, "Looking up households on sync.example."))
		if has(s, "Start sync")() || has(s, "will be sent")() {
			t.Fatalf("offered to send while list unknown:\n%s", s.Text())
		}
	})

	t.Run("failed list offers try again and reloads", func(t *testing.T) {
		st := baseStartStatus()
		st.HouseholdsState = settings.HouseholdsFailed
		s, f := open(t, "/settings?view=cloud&open=connect", func(f *fake) { f.status = &st })
		s.WaitFor("failed message", has(s, "Could not ask sync.example for its households."))
		ready := baseStartStatus()
		ready.Sample = true
		ready.HouseholdsState = settings.HouseholdsReady
		ready.Households = serverHouseholds
		f.setStatus(&ready)
		s.Press("button", "Try again")
		s.WaitFor("loaded household", has(s, "Family Home on sync.example will be fetched and replace the sample household. Nothing from the sample is sent."))
	})

	t.Run("sample with no server households leads to setup", func(t *testing.T) {
		st := baseStartStatus()
		st.Sample = true
		st.HouseholdsState = settings.HouseholdsReady
		s, _ := open(t, "/settings?view=cloud&open=connect", func(f *fake) { f.status = &st })
		s.WaitFor("sample none", has(s, "The sample household is not sent to sync.example, and there is no household on the server yet."))
		if has(s, "Start sync")() {
			t.Fatalf("Start sync offered for sample with no server households:\n%s", s.Text())
		}
		link := s.Find("link", "Start with an empty household")
		if href, _ := link.Attr("href"); href != "/setup" {
			t.Fatalf("href = %q, want /setup", href)
		}
	})

	t.Run("sample with server households preselects existing and hides new", func(t *testing.T) {
		st := baseStartStatus()
		st.Sample = true
		st.HouseholdsState = settings.HouseholdsReady
		st.Households = serverHouseholds
		started := make(chan string, 1)
		s, _ := open(t, "/settings?view=cloud&open=connect", func(f *fake) {
			f.status = &st
			f.API = &startRecorder{API: f.API, started: started}
		})
		s.WaitFor("sample join copy", has(s, "Family Home on sync.example will be fetched and replace the sample household. Nothing from the sample is sent."))
		if has(s, "A new one")() {
			t.Fatalf("offered A new one for sample:\n%s", s.Text())
		}
		if has(s, "will be sent to")() {
			t.Fatalf("wrongly says sample will be sent:\n%s", s.Text())
		}
		s.Press("radio", "Cabin")
		s.WaitFor("updated copy for second household", has(s, "Cabin on sync.example will be fetched and replace the sample household. Nothing from the sample is sent."))
		s.Press("button", "Start sync")
		select {
		case got := <-started:
			if got != "ws-cabin" {
				t.Fatalf("StartSync called with %q, want ws-cabin", got)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("StartSync was not called")
		}
	})

	t.Run("own empty household preselects existing and updates with choice", func(t *testing.T) {
		st := baseStartStatus()
		st.Empty = true
		st.Here = settings.Amounts{}
		st.HouseholdsState = settings.HouseholdsReady
		st.Households = serverHouseholds
		s, _ := open(t, "/settings?view=cloud&open=connect", func(f *fake) { f.status = &st })
		s.WaitFor("empty join copy", has(s, "Family Home on sync.example will be fetched to this device. Nothing is sent."))
		s.Press("radio", "A new one")
		s.WaitFor("new household copy", has(s, "Home with 0 accounts and 0 transactions will be sent to sync.example."))
	})

	t.Run("own non-empty household defaults to new and explains bringing together", func(t *testing.T) {
		st := baseStartStatus()
		st.Here = settings.Amounts{Accounts: 9, Transactions: 4112}
		st.HouseholdsState = settings.HouseholdsReady
		st.Households = serverHouseholds
		s, _ := open(t, "/settings?view=cloud&open=connect", func(f *fake) { f.status = &st })
		s.WaitFor("new household default", has(s, "Home with 9 accounts and 4,112 transactions will be sent to sync.example."))
		s.Press("radio", "Family Home")
		s.WaitFor("bring together copy", func() bool {
			text := s.Text()
			return strings.Contains(text, "Family Home on sync.example will be brought together.") &&
				strings.Contains(text, "copies of both are kept first")
		})
	})
}

type stepRecorder struct {
	settings.API
	onFind func()
}

func (r *stepRecorder) FindServer(_ context.Context, _ string) error {
	if r.onFind != nil {
		r.onFind()
	}
	return nil
}

func TestConnectStepTransitionFocusesNextForm(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	steps := []settings.SyncStep{settings.StepServer, settings.StepSignIn, settings.StepStart}
	step1 := settings.SyncStatus{Today: today, CanEdit: true, State: settings.SyncOff, Steps: steps, Step: settings.StepServer, SameSite: "https://sync.example"}
	step2 := settings.SyncStatus{Today: today, CanEdit: true, State: settings.SyncSetup, Steps: steps, Step: settings.StepSignIn, Server: "https://sync.example"}

	var fRef *fake
	s, f := open(t, "/settings?view=cloud&open=connect", func(f *fake) {
		fRef = f
		f.status = &step1
		f.API = &stepRecorder{API: f.API, onFind: func() { fRef.setStatus(&step2) }}
	})
	_ = f
	s.WaitFor("step 1", has(s, "Step 1 of 3"))
	if len(s.QueryAll(`[data-drawer-hold]`)) != 1 {
		t.Fatal("settings connect drawer opened without [data-drawer-hold]; IsForm did not mark it immediate")
	}
	s.Press("button", "Next")
	s.WaitFor("step 2", has(s, "Step 2 of 3"))
	s.WaitFor("focus in step 2", func() bool {
		id := s.FocusedID()
		if id == "" {
			return false
		}
		for _, el := range s.QueryAll(`[role="dialog"] input, [role="dialog"] [role="switch"]`) {
			if got, _ := el.Attr("id"); got == id {
				return true
			}
		}
		return false
	})
}

// leaving signs out as far as it says.
type leaving struct {
	settings.API
	exit settings.Exit
}

func (l leaving) SignOut(context.Context) (settings.Exit, error) { return l.exit, nil }

func TestSigningOutSaysHowFarItCame(t *testing.T) {
	for exit, want := range map[settings.Exit]string{
		{Deleted: true, Told: true}: "Signed out. Your data stays here and on the server.",
		{Deleted: true}:             "The server did not answer, so its list may show this device for up to 30 days.",
		{Told: true}:                "This device could not delete the old sign-in, but the server does not accept it any more.",
		{}:                          "This device could not delete the sign-in, and the server did not answer. Load the page again, and sign out once more.",
	} {
		s, _ := open(t, "/settings?view=cloud", func(f *fake) {
			f.status = &settings.SyncStatus{Today: time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC), CanEdit: true, State: settings.SyncDone, On: true, Account: "ana", Server: "sync.example"}
			f.API = leaving{f.API, exit}
		})
		s.Press("button", "Sign out")
		s.WaitFor(want, has(s, want))
	}
}
