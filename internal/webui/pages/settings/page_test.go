// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// fake is the made-up household, with answers of the test in place of some of its own.
type fake struct {
	settings.API
	mu         sync.Mutex
	index      *settings.Page
	status     *settings.SyncStatus
	conflict   *settings.Conflict
	resolveErr error
	lock       *settings.LockStatus
	forgot     bool
	// calls are the commands that arrived, in order.
	calls []string
}

func (f *fake) called(what string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, what)
}

func (f *fake) has(what string) func() bool {
	return func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, call := range f.calls {
			if call == what {
				return true
			}
		}
		return false
	}
}

func (f *fake) Page(ctx context.Context) (settings.Page, error) {
	f.mu.Lock()
	index := f.index
	f.mu.Unlock()
	if index != nil {
		return *index, nil
	}
	return f.API.Page(ctx)
}

func (f *fake) SyncStatus(ctx context.Context) (settings.SyncStatus, error) {
	f.mu.Lock()
	status := f.status
	f.mu.Unlock()
	if status != nil {
		return *status, nil
	}
	return f.API.SyncStatus(ctx)
}

func (f *fake) setStatus(status *settings.SyncStatus) {
	f.mu.Lock()
	f.status = status
	f.mu.Unlock()
}

func (f *fake) SyncNow(context.Context) error { f.called("sync"); return nil }

func (f *fake) Conflict(ctx context.Context) (settings.Conflict, error) {
	f.mu.Lock()
	c := f.conflict
	f.mu.Unlock()
	if c != nil {
		return *c, nil
	}
	return f.API.Conflict(ctx)
}

func (f *fake) Resolve(_ context.Context, id string, how settings.Resolution) error {
	f.called("resolve " + id + " " + string(how))
	f.mu.Lock()
	err := f.resolveErr
	f.mu.Unlock()
	return err
}

func (f *fake) SetBase(ctx context.Context, draft settings.BaseDraft, stamp kernel.Stamp) (kernel.Receipt, error) {
	f.called("base " + draft.Code)
	return f.API.SetBase(ctx, draft, stamp)
}

func (f *fake) LockStatus(ctx context.Context) (settings.LockStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lock != nil {
		return *f.lock, nil
	}
	return f.API.LockStatus(ctx)
}

func (f *fake) SetPasscode(ctx context.Context, draft settings.PasscodeDraft) error {
	f.mu.Lock()
	if f.lock == nil {
		f.mu.Unlock()
		return f.API.SetPasscode(ctx, draft)
	}
	needsOld := f.lock.NeedsOld && !(f.lock.Paused && draft.Forgot)
	if needsOld && draft.Old == "" {
		f.mu.Unlock()
		var problems kernel.Problems
		problems.Add("old", settings.ProblemPasscode)
		return problems.Err()
	}
	if len(draft.New) < 4 {
		f.mu.Unlock()
		var problems kernel.Problems
		problems.Add("new", settings.ProblemWeak)
		return problems.Err()
	}
	f.forgot = draft.Forgot
	f.lock = &settings.LockStatus{On: true, NeedsOld: true, Minutes: f.lock.Minutes}
	f.mu.Unlock()
	return nil
}

func (f *fake) Erase(ctx context.Context, name string) (settings.Erased, error) {
	out, err := f.API.Erase(ctx, name)
	if err == nil {
		f.called("erase")
	}
	return out, err
}

// open opens the page in a wide window, and onPhone in a narrow one.
func open(t *testing.T, address string, change ...func(*fake)) (*webuitest.Screen, *fake) {
	t.Helper()
	return openAt(t, false, address, change...)
}

func onPhone(t *testing.T, address string) *webuitest.Screen {
	t.Helper()
	s, _ := openAt(t, true, address)
	return s
}

func openAt(t *testing.T, phone bool, address string, change ...func(*fake)) (*webuitest.Screen, *fake) {
	t.Helper()
	api := &fake{API: page.WholeExample()}
	for _, c := range change {
		c(api)
	}
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, phone)
	draw := page.Page(api)
	return webuitest.New(t).Open(t, "/settings", address, func(ctx context.Context, rc *router.Context) h.Node {
		return draw(observers.WithMocks(ctx, window), rc)
	}, page.Copy), api
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func gone(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

func refused(s *webuitest.Screen) func() bool {
	return func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) > 0 }
}

func TestAnswers(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	backup := today.AddDate(0, 0, -7)
	for want, opening := range map[string]settings.Opening{
		"Your records are synced with the server. Your last backup is from Dec 14.": {Synced: true, Backup: backup},
		"Sync is off; only AI features send data. Last backup: Dec 14.":             {Backup: backup},
		"Your records are synced with the server, but there is no backup yet.":      {Synced: true},
		"Sync is off; only AI features send data, and there is no backup yet.":      {},
		"You are looking at the sample household. Nothing here is yours yet.":       {Sample: true, Backup: backup},
	} {
		s, _ := open(t, "/settings", func(f *fake) { f.index = &settings.Page{Today: today, CanEdit: true, Opening: opening} })
		s.WaitFor("the answer", has(s, want))
	}
}

func TestIndexAndAttention(t *testing.T) {
	s := onPhone(t, "/settings")
	s.WaitFor("the missing rate", has(s, "There is no exchange rate for CHF, so 2 accounts are not counted."))
	s.WaitFor("the old rate", has(s, "1 exchange rate is older than 30 days."))
	for _, text := range []string{"How we count", "The app", "Your data", "USD, 3 rates", "13 of 14 are on", "2 workspaces"} {
		if !has(s, text)() {
			t.Errorf("%q is missing in:\n%s", text, s.Text())
		}
	}
	s.Press("link", "Calendar and dates Sunday")
	s.WaitFor("the section alone", func() bool { return has(s, "Weeks start on")() && gone(s, "How we count")() })
	s.Press("link", "Back to Settings")
	s.WaitFor("the index", has(s, "How we count"))
}

// A wide window has the index beside the first section, and marks what needs a look.
func TestIndexBesideTheSection(t *testing.T) {
	s, _ := open(t, "/settings")
	s.WaitFor("the first section", func() bool { return has(s, "Exchange rates")() && has(s, "How we count")() })
	s.Press("link", "Lock and sign-ins")
	s.WaitFor("the other section", func() bool { return has(s, "Everyday Checking")() && gone(s, "Exchange rates")() })
	s.Find("link", "Currencies needs a look")
}

// Each section can be opened by its address, and one that does not exist leads to the index.
func TestEveryAddress(t *testing.T) {
	for address, want := range map[string]string{
		"?view=currencies":           "2 accounts are not counted",
		"?view=calendar":             "Weeks start on",
		"?view=fields":               "Tax year",
		"?view=appearance":           "Colours of pages and texts",
		"?view=alerts":               "Quiet hours",
		"?view=ai":                   "Saved, ends in 4f2a",
		"?view=data":                 "Before importing 214 transactions",
		"?view=cloud":                "Sync is off. Your changes stay on this device.",
		"?view=vault":                "Everyday Checking",
		"?view=workspaces":           "Lantern Street Pottery and Workshops",
		"?view=erase":                "Start with the sample household",
		"?view=nothing":              "Exchange rates",
		"?view=alerts&open=backup":   "How often",
		"?view=currencies&open=CHF":  "1 CHF is worth",
		"?view=currencies&open=XXX":  "Close",
		"?view=data&open=check":      "12 transactions in a category that is gone",
		"?account=everyday":          "For Everyday Checking",
		"?view=workspaces&open=gone": "Close",
	} {
		s, _ := open(t, "/settings"+address)
		s.WaitFor(want+" at "+address, has(s, want))
	}
}

func TestRate(t *testing.T) {
	s, _ := open(t, "/settings?view=currencies&open=CHF")
	s.Fill("1 CHF is worth", "nothing")
	s.Press("button", "Save rate")
	s.WaitFor("the refused rate", refused(s))
	s.Fill("1 CHF is worth", "1.13")
	s.WaitFor("what the rate would do", has(s, "in 2 accounts counts as $2,712"))
	s.Press("button", "Save rate")
	s.WaitFor("the rate", has(s, "1.13 USD"))
	s.WaitFor("the warning to go", gone(s, "are not counted"))
}

// The main currency changes in two steps, and nothing is saved in the first.
func TestMainCurrency(t *testing.T) {
	s, api := open(t, "/settings?view=currencies&open=base")
	s.WaitFor("the currencies", func() bool {
		if len(s.QueryAll(`[role="option"]`)) == 0 {
			s.User.Press(s.Field("New main currency"), "ArrowDown")
		}
		return len(s.QueryAll(`[role="option"]`)) > 0
	})
	s.Fill("New main currency", "eur")
	s.Press("option", "Euro (EUR)")
	s.Press("button", "See what changes")
	s.WaitFor("the preview", has(s, "Totals on every page will be shown in Euro (EUR)."))
	if api.has("base EUR")() {
		t.Error("saved before anybody said so")
	}
	s.Press("button", "Change to Euro (EUR)")
	s.WaitFor("the change", api.has("base EUR"))
	s.WaitFor("the old main currency among the rates", has(s, "US Dollar (USD)"))
}

func TestLookUpLeavesOutWhatIsFar(t *testing.T) {
	s, _ := open(t, "/settings?view=currencies&open=lookup")
	s.WaitFor("what is sent", has(s, "It sends the codes of your currencies."))
	s.Press("button", "Look up rates")
	s.WaitFor("the warning", has(s, "Far from the present rate. Check it first."))
	s.Press("button", "Save rates")
	s.WaitFor("the rates that were ticked", has(s, "1.13 USD"))
	s.WaitFor("the one that was not, as it was", has(s, "0.0064 USD"))
}

// noFields is a household that has no fields of its own yet.
type noFields struct{ settings.API }

func (noFields) Fields(context.Context) (settings.Fields, error) {
	return settings.Fields{CanEdit: true}, nil
}

// On a phone the title of the section is the title of the page, and the next heading is the one below it.
func TestTheFirstFieldIsOfferedRightBelowTheTitle(t *testing.T) {
	for phone, want := range map[bool]string{true: "h2", false: "h3"} {
		s, _ := openAt(t, phone, "/settings?view=fields", func(f *fake) { f.API = noFields{f.API} })
		s.WaitFor("the offer", has(s, "Keep a note of what matters to you"))
		var found bool
		for _, heading := range s.QueryAll(want) {
			found = found || strings.Contains(heading.Text(), "Keep a note")
		}
		if !found {
			t.Errorf("on a phone %t the offer is no %s", phone, want)
		}
	}
}

func TestFields(t *testing.T) {
	s, _ := open(t, "/settings?view=fields")
	s.Press("button", "Add field")
	s.Press("button", "Save field")
	s.WaitFor("the missing name", refused(s))
	s.Fill("Name", "Warranty until")
	s.Press("button", "Save field")
	s.WaitFor("the field", has(s, "Warranty until"))
	s.Press("link", "Card runs out")
	s.Press("button", "Remove field")
	s.WaitFor("the field to go", gone(s, "Card runs out"))
}

func TestAlertAsksAboutAnOldLimit(t *testing.T) {
	s, _ := open(t, "/settings?view=alerts")
	s.WaitFor("the question", has(s, "Was this meant to be $5,000?"))
	s.Press("link", "Unusual charges")
	s.Fill("Amount", "0")
	s.Press("button", "Save alert")
	s.WaitFor("the refused amount", refused(s))
	s.Fill("Amount", "5000")
	s.Press("button", "Save alert")
	s.WaitFor("the new limit", has(s, "From $5,000"))
	s.WaitFor("the question to go", gone(s, "Was this meant to be"))
}

func TestPassphraseTwice(t *testing.T) {
	s, _ := open(t, "/settings?view=data&open=backup")
	s.Fill("Passphrase", "a long enough one")
	s.Fill("Type it again", "something else")
	s.Press("button", "Save backup")
	s.WaitFor("the difference", has(s, "The two are not the same."))
}

func TestSync(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	for state, want := range map[settings.SyncState]string{
		settings.SyncSetup:     "Sync is not set up completely yet.",
		settings.SyncDone:      "All records are synced.",
		settings.SyncRunning:   "Syncing 12 changes.",
		settings.SyncOffline:   "Waiting for a connection. You can go on working.",
		settings.SyncConflict:  "This device and the server have different changes.",
		settings.SyncLocked:    "Enter your passcode so that sync can go on.",
		settings.SyncOtherCode: "The copy on the server is protected with another passcode.",
		settings.SyncOther:     "This household belongs to another account on the server.",
		settings.SyncSignedOut: "Sign in again so that sync can go on.",
		settings.SyncSample:    "The sample household is not synced.",
		settings.SyncFailed:    "Sync did not work. Your changes are safe on this device.",
	} {
		s, _ := open(t, "/settings?view=cloud", func(f *fake) {
			f.status = &settings.SyncStatus{Today: today, State: state, Waiting: 12, Last: today, Account: "ana", Server: "sync.example"}
		})
		s.WaitFor("the state "+string(state), has(s, want))
	}
}

// Sync is set up on each device, but what it does is not "only on this device".
func TestSyncIsNotCalledAMatterOfOneDevice(t *testing.T) {
	s, _ := open(t, "/settings?view=cloud", func(f *fake) {
		f.status = &settings.SyncStatus{State: settings.SyncDone, On: true, Account: "ana", Server: "sync.example"}
	})
	s.WaitFor("the state", has(s, "All records are synced."))
	if !has(s, "Each device is set up on its own.")() || has(s, "Only on this device.")() {
		t.Errorf("the line under the title reads like the opposite of the state:\n%s", s.Text())
	}
}

// The contents of files are not synced (internal/appstate/ownfiles.go). The section says so before
// somebody turns sync on and as long as it is on.
func TestSyncSaysThatFilesAreNotSynced(t *testing.T) {
	const want = "Files you add are not synced. Each one stays on the device where you added it. The rows of a table file do go along, because tiles show them."
	for name, status := range map[string]settings.SyncStatus{
		"off": {State: settings.SyncOff},
		"on":  {State: settings.SyncDone, On: true, Account: "ana", Server: "sync.example"},
	} {
		s, _ := open(t, "/settings?view=cloud", func(f *fake) { f.status = &status })
		s.WaitFor(name, has(s, want))
	}
}

func TestConflict(t *testing.T) {
	s, api := open(t, "/settings?view=cloud&open=conflict")
	s.WaitFor("the difference", has(s, "$400 here, $450 on the server"))
	s.Press("button", "Combine both")
	s.WaitFor("the command", api.has("resolve example combine"))
	s.WaitFor("the message", has(s, "Settled. Both copies are under Backup and files."))
}

func TestConflictEmptyDifferencesShowsFallback(t *testing.T) {
	s, _ := open(t, "/settings?view=cloud&open=conflict", func(f *fake) {
		f.conflict = &settings.Conflict{ID: "kv-only"}
	})
	s.WaitFor("the fallback row", has(s, "Other saved settings"))
	s.WaitFor("the detail", has(s, "Changed here and on the server"))
}

func TestConflictResolveReturningErrConflictDoesNotSaySettled(t *testing.T) {
	s, api := open(t, "/settings?view=cloud&open=conflict", func(f *fake) {
		f.resolveErr = kernel.ErrConflict
	})
	s.WaitFor("the difference", has(s, "$400 here, $450 on the server"))
	s.Press("button", "Keep this device's")
	s.WaitFor("the command", api.has("resolve example here"))
	s.WaitFor("the conflict stays open", has(s, "Settle the differences"))
	if has(s, "Settled. Both copies are under Backup and files.")() {
		t.Fatalf("page falsely said Settled when Resolve returned ErrConflict:\n%s", s.Text())
	}
}

// Setting sync up goes through its steps, and says what will be sent before anything is.
func TestConnect(t *testing.T) {
	s, _ := open(t, "/settings?view=cloud&open=connect")
	s.WaitFor("the first step", has(s, "Step 1 of 3: Choose a server"))
	s.Fill("Address of the server", "http://sync.example")
	s.Press("button", "Next")
	s.WaitFor("the refused address", refused(s))
	s.Fill("Address of the server", "https://sync.example")
	s.Press("button", "Next")
	s.WaitFor("the second step", has(s, "Step 2 of 3: Sign in"))
	s.Fill("User name", "ana")
	s.Fill("Password", "secret words")
	s.Press("button", "Next")
	s.WaitFor("what will be sent", has(s, "Home with 9 accounts and 4,112 transactions will be sent to sync.example."))
	s.Press("button", "Start sync")
	s.WaitFor("sync", has(s, "All records are synced."))
}

func TestLock(t *testing.T) {
	s, _ := open(t, "/settings?view=vault&open=unlock")
	s.WaitFor("what goes with it", has(s, "2 saved sign-ins are deleted."))
	s.Fill("Present passcode", "7294")
	s.Press("button", "Turn off the lock")
	s.WaitFor("no lock", has(s, "CashFlux opens without a passcode."))
}

// The button that opened the drawer goes with the lock, or comes with it. The keyboard goes on at the section.
func TestTheFocusStaysWithTheLock(t *testing.T) {
	s, _ := open(t, "/settings?view=vault")
	led := func() bool {
		title, _ := s.QueryAll("[data-topic-title]")[0].Attr("id")
		return title != "" && s.FocusedID() == title
	}
	s.WaitFor("the lock", has(s, "CashFlux asks for"))
	s.Press("button", "Turn off")
	s.WaitFor("the question", has(s, "2 saved sign-ins are deleted."))
	s.Fill("Present passcode", "7294")
	s.Press("button", "Turn off the lock")
	s.WaitFor("no lock", has(s, "CashFlux opens without a passcode."))
	s.WaitFor("the focus on the section", led)
	s.Press("button", "Set a passcode")
	s.WaitFor("the form", has(s, "Type it again"))
	s.Fill("New passcode", "secret-pass-42")
	s.Fill("Type it again", "secret-pass-42")
	s.Press("button", "Save passcode")
	s.WaitFor("the lock again", has(s, "CashFlux asks for"))
	s.WaitFor("the focus on the section again", led)
}

// Locking sooner is saved at once. Locking later asks for the passcode, and without it nothing changes.
func TestLockingLaterAsksForThePasscode(t *testing.T) {
	s, _ := open(t, "/settings?view=vault")
	after := func(want string) func() bool {
		return func() bool { return s.Find("combobox", "Lock after").Value() == want }
	}
	s.WaitFor("how it is", after("5"))
	s.Find("combobox", "Lock after").Change("1")
	s.WaitFor("one minute", after("1"))
	s.Find("combobox", "Lock after").Change("60")
	s.WaitFor("the question", has(s, "CashFlux then stays open for longer when nobody uses it"))
	s.Press("button", "Save")
	s.WaitFor("the refusal", refused(s))
	s.Fill("Present passcode", "7294")
	s.Press("button", "Save")
	s.WaitFor("the end of the question", gone(s, "CashFlux then stays open for longer when nobody uses it"))
	s.WaitFor("an hour", after("60"))
	s.Find("combobox", "Lock after").Change("0")
	s.WaitFor("the question again", has(s, "CashFlux then stays open for longer when nobody uses it"))
	s.Press("button", "Close")
	s.WaitFor("an hour still", after("60"))
}

// The new lock keeps no hint, so nobody is asked for one, also when there is an old one.
func TestThePasscodeHasNoHint(t *testing.T) {
	s, _ := open(t, "/settings?view=vault&open=passcode")
	s.WaitFor("the form", has(s, "New passcode"))
	if has(s, "Hint")() || has(s, "The street we met in")() {
		t.Errorf("there is a hint:\n%s", s.Text())
	}
	if has(s, "I forgot the old passcode")() {
		t.Error("forgot passcode is offered for an active lock")
	}
}

// A paused lock is shown as paused, asks for the old passcode only when NeedsOld is set, and offers
// "I forgot the old passcode" with a second confirmation only when sign-ins or the AI key are locked.
func TestPausedLock(t *testing.T) {
	t.Run("no closed secrets", func(t *testing.T) {
		s, _ := open(t, "/settings?view=vault", func(f *fake) {
			f.lock = &settings.LockStatus{Paused: true}
		})
		s.WaitFor("paused", has(s, "The lock is paused. What CashFlux saved on this device is not locked by it."))
		s.Press("button", "Turn on with a new passcode")
		s.WaitFor("the form", has(s, "New passcode"))
		if has(s, "Present passcode")() || has(s, "I forgot the old passcode")() {
			t.Errorf("asked for old passcode without NeedsOld:\n%s", s.Text())
		}
		s.Fill("New passcode", "green river")
		s.Fill("Type it again", "green river")
		s.Press("button", "Save passcode")
		s.WaitFor("lock on", has(s, "CashFlux asks for your passcode when it opens."))
	})

	t.Run("forgot deletes both after second confirmation", func(t *testing.T) {
		s, api := open(t, "/settings?view=vault", func(f *fake) {
			f.lock = &settings.LockStatus{Paused: true, NeedsOld: true, ClosedSignIns: true, ClosedAIKey: true}
		})
		s.WaitFor("paused", has(s, "The lock is paused. What CashFlux saved on this device is not locked by it."))
		s.Press("button", "Turn on with a new passcode")
		s.WaitFor("needs old", has(s, "Your old passcode is needed once, because saved sign-ins and the AI key are locked with it."))
		s.Press("button", "I forgot the old passcode")
		s.WaitFor("warning", has(s, "CashFlux will delete all saved sign-ins and the AI key, because they can't be opened without the old passcode."))
		s.Fill("New passcode", "green river")
		s.Fill("Type it again", "green river")
		s.Press("button", "Continue")
		s.WaitFor("confirm dialog", has(s, "Delete locked data and set a new passcode?"))
		s.Press("button", "Cancel")
		s.WaitFor("dialog closed", gone(s, "Delete locked data and set a new passcode?"))
		api.mu.Lock()
		usedForgot := api.forgot
		api.mu.Unlock()
		if usedForgot {
			t.Fatal("SetPasscode ran after Cancel")
		}
		s.Press("button", "Continue")
		s.WaitFor("confirm dialog again", has(s, "Delete locked data and set a new passcode?"))
		s.Press("button", "Delete them and set the new passcode")
		s.WaitFor("lock on", has(s, "CashFlux asks for your passcode when it opens."))
		api.mu.Lock()
		usedForgot = api.forgot
		api.mu.Unlock()
		if !usedForgot {
			t.Error("Forgot was not set")
		}
	})

	t.Run("names only what is closed", func(t *testing.T) {
		s, _ := open(t, "/settings?view=vault&open=lock", func(f *fake) {
			f.lock = &settings.LockStatus{Paused: true, NeedsOld: true, ClosedAIKey: true}
		})
		s.WaitFor("ai only", has(s, "Your old passcode is needed once, because the AI key is locked with it."))
		if has(s, "saved sign-ins")() {
			t.Error("mentions saved sign-ins when only the AI key is closed")
		}
		s.Press("button", "I forgot the old passcode")
		s.WaitFor("ai warning", has(s, "CashFlux will delete the AI key, because it can't be opened without the old passcode."))
		if has(s, "saved sign-ins")() {
			t.Error("warning mentions saved sign-ins when only the AI key is closed")
		}
		s.Fill("New passcode", "green river")
		s.Fill("Type it again", "green river")
		s.Press("button", "Continue")
		s.WaitFor("ai confirm", has(s, "Delete it and set the new passcode"))

		s, _ = open(t, "/settings?view=vault&open=lock", func(f *fake) {
			f.lock = &settings.LockStatus{Paused: true, NeedsOld: true, ClosedSignIns: true}
		})
		s.WaitFor("sign-ins only", has(s, "Your old passcode is needed once, because saved sign-ins are locked with it."))
		if has(s, "AI key")() {
			t.Error("mentions AI key when only sign-ins are closed")
		}
		s.Press("button", "I forgot the old passcode")
		s.WaitFor("sign-ins warning", has(s, "CashFlux will delete all saved sign-ins, because they can't be opened without the old passcode."))
		if has(s, "AI key")() {
			t.Error("warning mentions AI key when only sign-ins are closed")
		}
	})
}

func TestSignInKeepsItsPassword(t *testing.T) {
	s, _ := open(t, "/settings?account=everyday")
	s.WaitFor("the note", has(s, "One is saved. Type to replace it."))
	if value, _ := s.Field("Password").Attr("value"); value != "" {
		t.Error("a password is on the page")
	}
}

func TestWorkspaces(t *testing.T) {
	s, _ := open(t, "/settings?view=workspaces")
	s.Press("button", "Add workspace")
	s.Fill("Name", "Boat club")
	s.Press("button", "Save workspace")
	s.WaitFor("the workspace", has(s, "Boat club"))
}

// Nothing is erased without the name of the household.
func TestErase(t *testing.T) {
	s, api := open(t, "/settings?view=erase")
	s.Press("button", "Erase")
	s.WaitFor("what goes", has(s, "This removes 2 workspaces with 9 accounts and 4,112 transactions from this device"))
	s.Fill("Type Home to go on", "Hom")
	if _, off := s.Find("button", "Erase this device").Attr("disabled"); !off || api.has("erase")() {
		t.Error("the wrong name is enough")
	}
	s.Fill("Type Home to go on", "home")
	s.Press("button", "Erase this device")
	s.WaitFor("the command", api.has("erase"))
}

// A setting is saved as soon as it changes, and one that is refused goes back.
func TestSettingsSaveAtOnce(t *testing.T) {
	s, api := open(t, "/settings?view=calendar")
	s.WaitFor("the control", func() bool { return len(s.QueryAll(`[data-setting="week"] select`)) == 1 })
	week := s.QueryAll(`[data-setting="week"] select`)[0]
	if name, _ := week.Attr("aria-label"); name != "Weeks start on" {
		t.Errorf("the control is called %q", name)
	}
	week.Change("monday")
	s.WaitFor("the new day", func() bool {
		now, err := api.Calendar(context.Background())
		return err == nil && now.WeekStart == settings.WeekMonday
	})
}

// The style with the name of the month was shown as "Dec 21, 2026" in the Spanish app, which writes "21 dic 2026".
func TestTheExampleOfADateIsInTheLanguageOfTheApp(t *testing.T) {
	before := design.Language()
	design.SetLanguage("es")
	t.Cleanup(func() { design.SetLanguage(before) })
	s, _ := open(t, "/settings?view=calendar")
	s.WaitFor("the date styles", has(s, "21/12/2026"))
	if !has(s, "21 dic 2026")() || has(s, "Dec 21, 2026")() {
		t.Errorf("the example is not in Spanish: %s", s.Text())
	}
}

func TestDateStyle(t *testing.T) {
	s, api := open(t, "/settings?view=calendar")
	s.WaitFor("the date style control", func() bool { return len(s.QueryAll(`[data-setting="dateStyle"] select`)) == 1 })
	s.WaitFor("how it relates to a person's own choice", has(s, "Used unless a member chooses their own date style in Household."))
	style := s.QueryAll(`[data-setting="dateStyle"] select`)[0]
	if name, _ := style.Attr("aria-label"); name != "Date style" {
		t.Errorf("the control is called %q", name)
	}
	style.Change("eu")
	s.WaitFor("the new date style", func() bool {
		now, err := api.Calendar(context.Background())
		return err == nil && now.DateStyle == "eu"
	})
}

func TestAlertSwitch(t *testing.T) {
	s, api := open(t, "/settings?view=alerts")
	s.Press("switch", "Unusual charges")
	s.WaitFor("the alert to be off", func() bool {
		now, err := api.Alerts(context.Background())
		return err == nil && slices.ContainsFunc(now.Rules, func(r settings.AlertRule) bool { return r.Kind == settings.AlertUnusual && !r.On })
	})
}

func TestMenu(t *testing.T) {
	s, _ := open(t, "/settings?view=appearance&open=menu")
	s.Press("switch", "Transactions")
	s.WaitFor("one page more", has(s, "3 pages are left out"))
}

// A change of the look is saved at once, and the colour of CashFlux can be had again.
func TestLook(t *testing.T) {
	s, api := open(t, "/settings?view=appearance", func(f *fake) {
		if _, err := f.API.SetLook(t.Context(), settings.Look{Accent: "#123456", Scale: 115}); err != nil {
			t.Fatal(err)
		}
	})
	s.WaitFor("what was saved before", func() bool { return has(s, "The one you chose before")() && has(s, "115%")() })
	s.WaitFor("the colours to choose", func() bool { return has(s, "As the theme")() && has(s, "Teal")() })
	s.Press("switch", "Less room between lines")
	s.WaitFor("the saved change", func() bool {
		now, err := api.Appearance(t.Context())
		return err == nil && now.Look == settings.Look{Accent: "#123456", Scale: 115, Compact: true}
	})
	s.Press("button", "Use it again")
	s.WaitFor("the look of CashFlux", func() bool { return gone(s, "Use it again")() && gone(s, "115%")() })
}

// A theme brings its own colours, and takes the place of those that were chosen for the one before.
func TestThemes(t *testing.T) {
	s, api := open(t, "/settings?view=appearance", func(f *fake) {
		now, err := f.API.Appearance(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.API.SetLook(t.Context(), settings.Look{Accent: "#1f8a94", Scale: 100, Own: &now.Colours}); err != nil {
			t.Fatal(err)
		}
	})
	s.WaitFor("the themes", func() bool { return has(s, "Ledger")() && has(s, "Vault")() })
	s.Press("button", "Vault")
	s.WaitFor("the theme", func() bool {
		now, err := api.Appearance(t.Context())
		return err == nil && now.Look == settings.Look{Theme: "vault", Scale: 100}
	})
}

// Own colours are measured while they are chosen. A faint one names the nearest that can be read.
func TestOwnColours(t *testing.T) {
	s, _ := open(t, "/settings?view=appearance")
	s.WaitFor("the colours of CashFlux", has(s, "The ones of the theme"))
	s, api := open(t, "/settings?view=appearance&open=colours")
	s.WaitFor("both palettes", func() bool { return has(s, "When it is light")() && has(s, "When it is dark")() })
	inputs := s.QueryAll(`input[type="color"]`)
	if len(inputs) != 12 {
		t.Fatalf("%d colours, want 12", len(inputs))
	}
	inputs[3].Input("#999999")
	s.WaitFor("the faint colour", func() bool { return has(s, "2.3, too faint")() && has(s, "1 colour is too faint to save.")() })
	s.Press("button", "Make the quiet text readable")
	s.WaitFor("the readable one", func() bool { return has(s, "5.5, easy to read")() && has(s, "Every colour is easy to read.")() })
	s.Press("button", "Save colours")
	s.WaitFor("the colours", has(s, "Your own"))
	if now, err := api.Appearance(t.Context()); err != nil || now.Look.Own == nil || now.Look.Own.Light.Quiet != "#616161" {
		t.Errorf("got %+v, %v", now.Look, err)
	}
	s.Press("button", "Use it again")
	s.WaitFor("the first look", func() bool { return has(s, "The ones of the theme")() && gone(s, "Use it again")() })
}

type viewer struct{ settings.API }

func (v viewer) Page(ctx context.Context) (settings.Page, error) {
	out, err := v.API.Page(ctx)
	out.CanEdit = false
	return out, err
}

func (v viewer) Currencies(ctx context.Context) (settings.Currencies, error) {
	out, err := v.API.Currencies(ctx)
	out.CanEdit = false
	return out, err
}

func (v viewer) Calendar(ctx context.Context) (settings.Calendar, error) {
	out, err := v.API.Calendar(ctx)
	out.CanEdit = false
	return out, err
}

func (v viewer) Safety(ctx context.Context) (settings.Safety, error) {
	out, err := v.API.Safety(ctx)
	out.CanEdit = false
	return out, err
}

func (v viewer) Fields(ctx context.Context) (settings.Fields, error) {
	out, err := v.API.Fields(ctx)
	out.CanEdit = false
	return out, err
}

func (v viewer) Alerts(ctx context.Context) (settings.Alerts, error) {
	out, err := v.API.Alerts(ctx)
	out.CanEdit = false
	return out, err
}

func (v viewer) Appearance(ctx context.Context) (settings.Appearance, error) {
	out, err := v.API.Appearance(ctx)
	out.CanEdit = false
	return out, err
}

// yen keeps the books of the example in yen, with a dollar and a dinar that still need a rate.
type yen struct{ settings.API }

func (y yen) Currencies(ctx context.Context) (settings.Currencies, error) {
	out, err := y.API.Currencies(ctx)
	out.Base, out.Rates, out.Choices = "JPY", []settings.Rate{{Code: "KWD"}, {Code: "USD"}}, []string{"KWD", "USD", "EUR"}
	return out, err
}

// The form said "In JPY, such as 1.08" for a dollar, which is about 150 yen, so that a rate the wrong way round
// looked right. The example fits the two currencies, and one that is not known is left out.
func TestTheExampleOfARateFitsItsCurrencies(t *testing.T) {
	inYen := func(f *fake) { f.API = yen{f.API} }
	for _, c := range []struct {
		open string
		with []func(*fake)
		want string
	}{
		{"USD", []func(*fake){inYen}, "In JPY, such as 150"},
		{"KWD", []func(*fake){inYen}, "In JPY"},
		{"new", []func(*fake){inYen}, "In JPY. For example, 1 USD is worth about 150."},
		{"EUR", nil, "In USD, such as 1.1"},
		{"new", nil, "In USD. For example, 1 EUR is worth about 1.1."},
	} {
		s, _ := open(t, "/settings?view=currencies&open="+c.open, c.with...)
		s.WaitFor("the form", has(s, "is worth"))
		s.WaitFor(c.want, has(s, c.want))
		if has(s, "such as 1.08")() || c.open == "KWD" && has(s, "In JPY, such as")() {
			t.Errorf("%s: another example", c.open)
		}
	}
}

// Somebody who may only look sees the rates and can back up, but changes and replaces nothing.
func TestViewOnly(t *testing.T) {
	look := func(f *fake) { f.API = viewer{f.API} }
	s, _ := open(t, "/settings?view=currencies", look)
	s.WaitFor("the rates", has(s, "1.08 USD"))
	s.WaitFor("the way to the rates", has(s, "See rates"))
	if has(s, "Add rate")() || has(s, "Change")() || has(s, "Check rates")() {
		t.Error("something can be changed")
	}
	s, _ = open(t, "/settings?view=calendar", look)
	s.WaitFor("how it is", has(s, "Sunday"))
	if len(s.QueryAll("select")) > 0 {
		t.Error("a control is there")
	}
	s, _ = open(t, "/settings?view=data", look)
	s.WaitFor("the backup", has(s, "Back up now"))
	if has(s, "Bring in a file")() || has(s, "Go back")() {
		t.Error("something can be replaced")
	}
	if links := s.QueryAll(`a[href="/settings?view=alerts&open=backup"]`); len(links) > 0 {
		t.Error("the form of the reminder is offered")
	}
	for _, addr := range []string{
		"/settings?view=currencies&open=new",
		"/settings?view=currencies&open=base",
		"/settings?view=fields&open=new",
		"/settings?view=alerts&open=ages",
		"/settings?view=data&open=restore",
		"/settings?view=erase&open=sample",
		"/settings?view=appearance&open=colours",
	} {
		t.Run(addr, func(t *testing.T) {
			s, _ := open(t, addr, look)
			s.WaitFor("view-only drawer", func() bool {
				dialogs := s.QueryAll(`[role="dialog"]`)
				return len(dialogs) == 1 && strings.Contains(dialogs[0].Text(), "You can look at this page, but not change it.")
			})
			if strings.Contains(s.Text(), "This no longer exists") {
				t.Errorf("%s showed 'This no longer exists' to a viewer", addr)
			}
		})
	}
}

// What this version of the app cannot do says so, and offers nothing to press.
func TestNotYet(t *testing.T) {
	first := func(f *fake) { f.API = page.Example() }
	for view, want := range map[string]string{
		"appearance": "You cannot change anything else about the look yet.",
		"ai":         "You cannot choose an AI service here yet.",
		"data":       "You cannot save a backup or bring one back here yet.",
		"cloud":      "Cloud is not available yet.",
		"vault":      "You cannot lock CashFlux with a passcode yet.",
		"workspaces": "You cannot keep more than one workspace here yet.",
		"erase":      "You cannot start over or erase this device here yet.",
	} {
		s, _ := open(t, "/settings?view="+view, first)
		s.WaitFor(want, has(s, want))
		// Light or dark is a choice of this browser, which is always there.
		offers := slices.DeleteFunc(s.QueryAll("main button, input, select"), func(e *testkit.TestEl) bool {
			id, _ := e.Attr("id")
			return id == "mode"
		})
		if len(offers) > 0 {
			t.Errorf("%s offers something:\n%s", view, s.Text())
		}
	}
	s, _ := openAt(t, true, "/settings", first)
	s.WaitFor("the index", has(s, "Coming later"))
	for _, link := range s.QueryAll("main a") {
		if name := link.Text(); strings.Contains(name, "Lock and sign-ins") || strings.Contains(name, "Your data") {
			t.Errorf("the index names what is not there: %s", name)
		}
	}
	s.Press("link", "Coming later")
	s.WaitFor("all of it", func() bool {
		return has(s, "Lock and sign-ins")() && has(s, "You cannot keep more than one workspace here yet.")() && has(s, "Look")()
	})
	s, _ = open(t, "/settings?account=everyday", first)
	s.WaitFor("no sign-ins", has(s, "You cannot lock CashFlux with a passcode yet."))
	s, _ = open(t, "/settings?view=alerts", first)
	s.WaitFor("the alerts", has(s, "Quiet hours"))
	if has(s, "Show alerts outside CashFlux")() || has(s, "A reminder to back up")() {
		t.Error("an alert is offered that cannot come")
	}
}

// A backup or a sync that is not there needs no attention.
func TestNothingToDoAboutWhatIsNotThere(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	index := &settings.Page{Today: today, CanEdit: true, Alerts: []settings.Alert{{Kind: settings.AboutBackup}, {Kind: settings.AboutSync, Sync: settings.SyncFailed}, {Kind: settings.AboutOldRates, Count: 2}}}
	s, _ := open(t, "/settings", func(f *fake) { f.API, f.index = page.Example(), index })
	s.WaitFor("the rates", has(s, "2 exchange rates are older than 30 days."))
	if has(s, "Back up now")() || has(s, "Sync did not work")() {
		t.Error("something is asked that cannot be done")
	}
	s, _ = open(t, "/settings", func(f *fake) { f.index = index })
	s.WaitFor("both", func() bool { return has(s, "Back up now")() && has(s, "Sync did not work")() })
}

// The browser can keep the household when space runs low, and the page says whether it agreed.
func TestKeptWhenSpaceRunsLow(t *testing.T) {
	s := onPhone(t, "/settings?view=data")
	s.WaitFor("nobody asked", has(s, "Not asked yet"))
	s.Press("button", "Ask the browser")
	s.WaitFor("no", has(s, "Your browser did not agree. A backup keeps you safe."))
	s.Press("button", "Ask again")
	s.WaitFor("yes", has(s, "Your browser keeps your household now"))
	s.WaitFor("nothing left to do", gone(s, "Ask again"))
}

func TestDeviceOfflineSentenceUpdatesAndBeforeCopyRow(t *testing.T) {
	offline := rx.New("notYet")
	beforeAt := rx.New(time.Date(2026, time.December, 20, 14, 30, 0, 0, time.UTC))
	var checks atomic.Int32
	s := webuitest.New(t).Open(t, "/settings", "/settings?view=data", func(ctx context.Context, rc *router.Context) h.Node {
		return page.PageWith(page.WholeExample(), page.Device{
			Offline:      offline.Get,
			CheckOffline: func(context.Context) { checks.Add(1) },
			Before:       beforeAt.Get,
		})(ctx, rc)
	}, page.Copy)
	s.WaitFor("initial sentence", has(s, "Your browser has not promised to keep your data when space runs low, and CashFlux is not ready to start without a network yet."))
	s.WaitFor("before copy row", has(s, "Copy from before the switch"))
	s.WaitFor("before copy detail", has(s, "Kept on this device in this browser's storage, separate from your current household"))
	s.WaitFor("checked offline on open", func() bool { return checks.Load() > 0 })

	offline.Set("yes")
	s.WaitFor("updated offline sentence", has(s, "Your browser has not promised to keep your data when space runs low, and CashFlux is ready to start without a network."))

	offline.Set("noRoom")
	s.WaitFor("full device sentence", has(s, "and CashFlux cannot be stored to start without a network because this device is full."))

	s.Press("button", "Ask the browser")
	s.WaitFor("refused sentence", has(s, "Your browser did not agree to keep your data when space runs low, and CashFlux cannot be stored to start without a network because this device is full."))
}

func TestFieldSelectsHaveNoChooseOnePlaceholder(t *testing.T) {
	s, _ := open(t, "/settings?view=fields&open=new")
	s.WaitFor("custom field form", has(s, "Save field"))
	if selects := s.QueryAll(`[role="dialog"] select`); len(selects) < 2 {
		t.Fatalf("got %d selects, want at least 2", len(selects))
	}
	for _, opt := range s.QueryAll(`[role="dialog"] select option`) {
		if strings.TrimSpace(opt.Text()) == "Choose one" {
			t.Errorf("field select contains redundant Choose one option: %q", opt.Text())
		}
	}
}

type slowPageAPI struct {
	settings.API
	gate chan struct{}
}

func (s slowPageAPI) Page(ctx context.Context) (settings.Page, error) {
	select {
	case <-s.gate:
	case <-ctx.Done():
		return settings.Page{}, ctx.Err()
	}
	return s.API.Page(ctx)
}

// TestOpeningPendingWhileLoading pins R7-13-2: Settings reserves opening space while its initial
// reads are in flight so the list of sections does not shift down when the answer arrives.
func TestOpeningPendingWhileLoading(t *testing.T) {
	slow := slowPageAPI{API: page.WholeExample(), gate: make(chan struct{})}
	s := webuitest.New(t).Open(t, "/settings", "/settings", page.Page(slow), page.Copy)
	if len(s.QueryAll(`[data-pending="true"]`)) == 0 {
		close(slow.gate)
		t.Fatal("settings opening did not mark data-pending=true while loading")
	}
	close(slow.gate)
	s.WaitFor("settled opening", func() bool {
		return len(s.QueryAll(`[data-pending="true"]`)) == 0 && len(s.QueryAll("[data-answer]")) == 1
	})
}

type checksAPI struct {
	settings.API
	findings []settings.Finding
}

func (c checksAPI) Checks(context.Context) ([]settings.Finding, error) { return c.findings, nil }

func TestChecksRenderEveryFindingKind(t *testing.T) {
	all := []settings.Finding{
		{ID: "noAccount:a", Kind: settings.FindingNoAccount, Name: "Cinema", Count: 1, Href: "/transactions?month=2026-03&open=t3"},
		{ID: "noCategory:c", Kind: settings.FindingNoCategory, Name: "Corner shop", Count: 3, Href: "/transactions?month=2026-03&open=t1"},
		{ID: "half:t4", Kind: settings.FindingHalf, Name: "To savings", Count: 1, Href: "/transactions?month=2026-03&open=t4"},
		{ID: "noFile:f1", Kind: settings.FindingNoFile, Name: "Lease", Count: 1, Href: "/artifacts"},
		{ID: "files:elsewhere", Kind: settings.FindingElsewhere, Count: 24, Href: "/artifacts?show=elsewhere"},
		{ID: "files:notHere", Kind: settings.FindingNotHere, Count: 1, Href: "/artifacts?show=elsewhere"},
		{ID: "noMember:m1", Kind: settings.FindingNoMember, Name: "Bakery", Count: 2, Href: "/transactions?month=2026-03&open=t2"},
		{ID: "unnamed:g1", Kind: settings.FindingUnnamed, Name: "", Count: 1, Href: "/goals?open=g1"},
		{ID: "emptyBudget:b1", Kind: settings.FindingEmptyBudget, Name: "Hobbies", Count: 1, Href: "/budgets?open=b1"},
		{ID: "paidTwice:rent", Kind: settings.FindingPaidTwice, Name: "Rent", Count: 1, Href: "/recurring?open=rent"},
		{ID: "paidTwice:gym", Kind: settings.FindingPaidTwice, Name: "Gym", Count: 2, Href: "/recurring?open=gym"},
		{ID: "transferExtras:tr1", Kind: settings.FindingTransferExtras, Name: "Move", Count: 1, Href: "/transactions?month=2026-03&open=tr1"},
		{ID: "splitCategory:sp1", Kind: settings.FindingSplitCategory, Name: "Market", Count: 1, Href: "/transactions?month=2026-03&open=sp1"},
		{ID: "categoryDirection:ex1", Kind: settings.FindingCategoryDirection, Name: "Shop", Count: 1, Href: "/transactions?month=2026-03&open=ex1"},
		{ID: "moneyBackCategory:mb1", Kind: settings.FindingMoneyBackCategory, Name: "Refund", Count: 1, Href: "/transactions?month=2026-03&open=mb1"},
	}
	s := webuitest.New(t).Open(t, "/settings", "/settings?view=data&open=check", page.Page(checksAPI{API: page.WholeExample(), findings: all}), page.Copy)
	s.WaitFor("findings loaded", has(s, "Gym"))
	text := s.Text()
	if strings.Contains(text, "web.settings.check.") {
		t.Fatalf("raw copy key rendered in Check the records drawer:\n%s", text)
	}
	for _, want := range []string{
		"A due date paid more than once", "2 due dates paid more than once",
		"24 files are on another device", "1 file is not on this device", "Its file is missing from this device",
		"A transfer with a category, bill or money-back mark",
		"A split payment with an extra category of its own",
		"Spending filed in an income category",
		"Money back in an income category or on outgoing money",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in drawer:\n%s", want, text)
		}
	}
	for _, want := range all {
		if len(s.QueryAll(`a[href="`+want.Href+`"]`)) == 0 {
			t.Errorf("missing link to %s for %s", want.Href, want.ID)
		}
	}
}
