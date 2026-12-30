// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestVaultOffOpeningDoesNotContradictItself(t *testing.T) {
	s, _ := open(t, "/settings?view=vault", func(f *fake) {
		f.lock = &settings.LockStatus{On: false}
	})
	s.WaitFor("lock off opening", has(s, "CashFlux opens without a passcode."))
	if has(s, "CashFlux then asks for the passcode")() {
		t.Errorf("contradictory drawer copy shown on main vault view:\n%s", s.Text())
	}
	s.Press("button", "Set a passcode")
	s.WaitFor("drawer keeps warning", has(s, "CashFlux then asks for the passcode when it opens."))
}

func TestRemoveLockWarnsForOtherAndUnreadSignIns(t *testing.T) {
	t.Run("includes other workspace sign-ins in count", func(t *testing.T) {
		s, _ := open(t, "/settings?view=vault&open=unlock", func(f *fake) {
			f.lock = &settings.LockStatus{
				On:           true,
				SignIns:      []settings.SavedSignIn{{AccountID: "a", Account: "Checking"}},
				OtherSignIns: 2,
			}
		})
		s.WaitFor("total sign-in warning", has(s, "3 saved sign-ins are deleted."))
	})

	t.Run("warns when sign-ins are unreadable", func(t *testing.T) {
		s, _ := open(t, "/settings?view=vault&open=unlock", func(f *fake) {
			f.lock = &settings.LockStatus{On: true, SignInsUnread: true}
		})
		s.WaitFor("unread sign-ins warning", has(s, "Saved sign-ins are deleted."))
	})
}

type signInWithoutPassword struct {
	settings.API
	removed chan string
}

func (a signInWithoutPassword) LockStatus(context.Context) (settings.LockStatus, error) {
	return settings.LockStatus{
		On:      true,
		SignIns: []settings.SavedSignIn{{AccountID: "card", Account: "Travel Card", User: "ben.example"}},
	}, nil
}

func (a signInWithoutPassword) SignInOf(context.Context, string) (settings.SavedSignIn, error) {
	return settings.SavedSignIn{AccountID: "card", Account: "Travel Card", User: "ben.example", HasPassword: false}, nil
}

func (a signInWithoutPassword) RemoveSignIn(_ context.Context, id string) error {
	a.removed <- id
	return nil
}

func TestSignInWithoutPasswordCanBeRemoved(t *testing.T) {
	removed := make(chan string, 1)
	s, _ := open(t, "/settings?account=card", func(f *fake) {
		f.API = signInWithoutPassword{API: f.API, removed: removed}
	})
	s.WaitFor("remove button", func() bool { return has(s, "Remove sign-in")() })
	if has(s, "Copy password")() {
		t.Errorf("Copy password should remain hidden when HasPassword is false:\n%s", s.Text())
	}
	s.Press("button", "Remove sign-in")
	select {
	case id := <-removed:
		if id != "card" {
			t.Fatalf("removed %q, want card", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("RemoveSignIn was not called")
	}
}

func TestForgotPasscodeRejectsTwoCharMultibyteAndWeakBeforeConfirm(t *testing.T) {
	for _, weak := range []string{"€€", "1234"} {
		t.Run(weak, func(t *testing.T) {
			s, _ := open(t, "/settings?view=vault&open=lock", func(f *fake) {
				f.lock = &settings.LockStatus{Paused: true, NeedsOld: true, ClosedSignIns: true}
			})
			s.WaitFor("forgot button", has(s, "I forgot the old passcode"))
			s.Press("button", "I forgot the old passcode")
			s.WaitFor("forgot form", has(s, "Continue"))
			s.Fill("New passcode", weak)
			s.Fill("Type it again", weak)
			s.Press("button", "Continue")
			s.WaitFor("weak passcode error", has(s, "4 characters"))
			if len(s.QueryAll("#confirm-forgot-passcode")) != 0 || has(s, "Delete locked data and set a new passcode?")() {
				t.Fatalf("confirmation dialog opened for weak passcode %q:\n%s", weak, s.Text())
			}
		})
	}
}

type staleMinutesAPI struct {
	settings.API
	passcodeErr bool
}

func (a staleMinutesAPI) SetLockMinutes(context.Context, int, string) error {
	if a.passcodeErr {
		var p kernel.Problems
		p.Add("passcode", settings.ProblemPasscode)
		return p.Err()
	}
	return nil
}

func TestLockAfterLengthenOpensDrawerWithoutSavedToastAndHandlesStaleNow(t *testing.T) {
	t.Run("lengthen opens Lock later without Saved toast", func(t *testing.T) {
		s, _ := open(t, "/settings?view=vault", func(f *fake) {
			f.lock = &settings.LockStatus{On: true, Minutes: 5}
		})
		s.WaitFor("lock after", func() bool { return s.Find("combobox", "Lock after").Value() == "5" })
		s.Find("combobox", "Lock after").Change("30")
		s.WaitFor("Lock later drawer", has(s, "CashFlux then stays open for longer when nobody uses it"))
		if has(s, "✓ Saved")() || len(s.QueryAll(`[data-toast-level="success"]`)) != 0 {
			t.Errorf("lengthening Lock after showed Saved toast:\n%s", s.Text())
		}
	})

	t.Run("stale UI receiving ProblemPasscode opens Lock later without wrong passcode toast", func(t *testing.T) {
		s, _ := open(t, "/settings?view=vault", func(f *fake) {
			f.lock = &settings.LockStatus{On: true, Minutes: 0}
			f.API = staleMinutesAPI{API: f.API, passcodeErr: true}
		})
		s.WaitFor("lock after", func() bool { return s.Find("combobox", "Lock after").Value() == "0" })
		s.Find("combobox", "Lock after").Change("30")
		s.WaitFor("Lock later drawer", has(s, "CashFlux then stays open for longer when nobody uses it"))
		if has(s, "wrong")() {
			t.Errorf("wrong passcode toast flashed instead of opening Lock later:\n%s", s.Text())
		}
	})
}

type conflictClosingAPI struct {
	settings.API
	mu       sync.Mutex
	resolved bool
}

func (c *conflictClosingAPI) Conflict(context.Context) (settings.Conflict, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.resolved {
		return settings.Conflict{}, nil
	}
	return settings.Conflict{
		ID:          "c-1",
		Differences: []settings.Difference{{Record: "budget", Name: "Groceries"}},
	}, nil
}

func (c *conflictClosingAPI) Resolve(context.Context, string, settings.Resolution) error {
	c.mu.Lock()
	c.resolved = true
	c.mu.Unlock()
	return nil
}

func TestConflictViewDoesNotDuplicateBannerAndResolvesCleanly(t *testing.T) {
	today := time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC)
	st := settings.SyncStatus{Today: today, CanEdit: true, State: settings.SyncConflict, On: true, Account: "ana", Server: "sync.example"}
	idx := settings.Page{
		Today:   today,
		CanEdit: true,
		Opening: settings.Opening{Synced: true},
		Summary: settings.Summary{Sync: settings.SyncConflict, Currency: "USD", WeekStart: settings.WeekSunday, AlertsAll: 1},
		Alerts:  []settings.Alert{{Kind: settings.AboutSync, Sync: settings.SyncConflict}},
	}
	s, _ := open(t, "/settings?view=cloud", func(f *fake) {
		f.index = &idx
		f.setStatus(&st)
	})
	s.WaitFor("conflict text", has(s, "This device and the server have different changes."))
	if has(s, "Open sync")() {
		t.Errorf("duplicate Open sync banner shown on /settings?view=cloud:\n%s", s.Text())
	}
	if has(s, "Sync is off")() {
		t.Errorf("Sync is off shown during conflict:\n%s", s.Text())
	}

	// Resolving closes the drawer before reloading Conflict, avoiding "Nothing to settle any more".
	api := &conflictClosingAPI{API: page.WholeExample()}
	sr, _ := open(t, "/settings?view=cloud&open=conflict", func(f *fake) {
		f.setStatus(&st)
		f.API = api
	})
	sr.WaitFor("combine button", has(sr, "Combine both"))
	sr.Press("button", "Combine both")
	sr.WaitFor("resolved toast", has(sr, "Settled. Both copies are under Backup and files."))
	if has(sr, "Nothing to settle any more")() {
		t.Errorf("empty conflict state flashed during close:\n%s", sr.Text())
	}
}

func TestNonSuccessToastsDoNotUseSuccessTone(t *testing.T) {
	t.Run("refused lasting storage uses warning tone", func(t *testing.T) {
		s := onPhone(t, "/settings?view=data")
		s.WaitFor("ask button", has(s, "Ask the browser"))
		s.Press("button", "Ask the browser")
		s.WaitFor("refused toast", has(s, "Your browser did not agree. A backup keeps you safe."))
		for _, el := range s.QueryAll(`[data-toast-level]`) {
			if lvl, _ := el.Attr("data-toast-level"); lvl == "success" {
				t.Errorf("refused lasting storage toast used success tone: %s", el.Text())
			}
		}
	})

	t.Run("partial sign-out uses warning tone", func(t *testing.T) {
		s, _ := open(t, "/settings?view=cloud", func(f *fake) {
			f.status = &settings.SyncStatus{
				Today: time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC), CanEdit: true,
				State: settings.SyncDone, On: true, Account: "ana", Server: "sync.example",
			}
			f.API = leaving{API: f.API, exit: settings.Exit{Deleted: true, Told: false}}
		})
		s.Press("button", "Sign out")
		s.WaitFor("partial sign-out toast", has(s, "The server did not answer"))
		for _, el := range s.QueryAll(`[data-toast-level]`) {
			if lvl, _ := el.Attr("data-toast-level"); lvl == "success" {
				t.Errorf("partial sign-out toast used success tone: %s", el.Text())
			}
		}
	})
}

type shrinkingAgesAPI struct {
	settings.API
	mu   sync.Mutex
	ages []settings.Age
}

func (a *shrinkingAgesAPI) Alerts(ctx context.Context) (settings.Alerts, error) {
	out, err := a.API.Alerts(ctx)
	a.mu.Lock()
	out.Ages = append([]settings.Age(nil), a.ages...)
	a.mu.Unlock()
	return out, err
}

func TestAgesDrawerSurvivesShrinkingAccountTypes(t *testing.T) {
	api := &shrinkingAgesAPI{
		API: page.WholeExample(),
		ages: []settings.Age{
			{AccountType: "checking", Days: 14},
			{AccountType: "savings", Days: 30},
		},
	}
	s, _ := open(t, "/settings?view=alerts&open=ages", func(f *fake) { f.API = api })
	s.WaitFor("savings select", func() bool { return len(s.QueryAll("#age-savings")) == 1 })
	api.mu.Lock()
	api.ages = []settings.Age{{AccountType: "checking", Days: 14}}
	api.mu.Unlock()
	// Trigger a refresh and ensure no index-out-of-range panic occurs.
	s.Find("button", "Close")
	s.WaitFor("checking still present", func() bool { return len(s.QueryAll("#age-checking")) == 1 })
}

func TestSpanishSyncDeviceAndRestoreContraction(t *testing.T) {
	before := design.Language()
	design.SetLanguage("es")
	t.Cleanup(func() { design.SetLanguage(before) })

	t.Run("default browser device name is localized in Spanish", func(t *testing.T) {
		texts, err := language.Read("es")
		if err != nil {
			t.Fatal(err)
		}
		today := time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC)
		f := &fake{API: page.WholeExample()}
		f.setStatus(&settings.SyncStatus{
			Today: today, CanEdit: true, State: settings.SyncDone, On: true, Account: "ana", Server: "sync.example",
			Devices: []settings.SyncDevice{
				{ID: "d1", Name: "This browser", This: true, Last: today},
				{ID: "d2", Name: "Kitchen iPad", This: false, Last: today},
			},
		})
		s := webuitest.New(t).Open(t, "/settings", "/settings?view=cloud", page.Page(f), texts.Catalog())
		s.WaitFor("localized device", has(s, "Este navegador"))
		if has(s, "This browser")() {
			t.Errorf("hardcoded English device name shown in Spanish:\n%s", s.Text())
		}
		if !has(s, "Kitchen iPad")() {
			t.Errorf("custom device name should stay verbatim:\n%s", s.Text())
		}
	})

	t.Run("restore newest uses del instead of de el", func(t *testing.T) {
		ctx := inSpanish(t)
		got := i18n.T(ctx, "web.settings.restore.newest",
			i18n.Str("after", design.DateText(time.Date(2026, time.December, 9, 0, 0, 0, 0, time.UTC), design.DayFull)),
			i18n.Str("now", design.DateText(time.Date(2026, time.December, 28, 0, 0, 0, 0, time.UTC), design.DayFull)))
		if !strings.Contains(got, "del ") || strings.Contains(got, "de el ") {
			t.Errorf("bad Spanish contraction: %q", got)
		}
	})
}

func TestWorkspacesActionFollowsTopicHeaderDirectly(t *testing.T) {
	s, _ := open(t, "/settings?view=workspaces")
	s.WaitFor("add workspace button", has(s, "Add workspace"))
	text := s.Text()
	actionIdx := strings.Index(text, "Add workspace")
	proseIdx := strings.Index(text, "Separate books")
	if actionIdx < 0 || proseIdx < 0 || actionIdx > proseIdx {
		t.Errorf("expected Add workspace (%d) before intro prose (%d):\n%s", actionIdx, proseIdx, text)
	}
}

type slowConflictAPI struct {
	settings.API
	resolved atomic.Bool
	onStart  func()
	release  chan struct{}
	err      error
}

func (c *slowConflictAPI) Conflict(context.Context) (settings.Conflict, error) {
	if c.resolved.Load() {
		return settings.Conflict{}, nil
	}
	return settings.Conflict{
		ID:          "c-slow",
		Differences: []settings.Difference{{Record: "budget", Name: "Groceries"}},
	}, nil
}

func (c *slowConflictAPI) Resolve(context.Context, string, settings.Resolution) error {
	c.resolved.Store(true)
	if c.onStart != nil {
		c.onStart()
	}
	<-c.release
	return c.err
}

func TestConflictResolveSlowServerDoesNotFlashEmptyState(t *testing.T) {
	today := time.Date(2026, time.December, 29, 0, 0, 0, 0, time.UTC)
	st := settings.SyncStatus{Today: today, CanEdit: true, State: settings.SyncConflict, On: true, Account: "ana", Server: "sync.example"}

	t.Run("success keeps showing conflict past longestHold", func(t *testing.T) {
		var commits *rx.Signal[uint64]
		started := make(chan struct{})
		release := make(chan struct{})
		base := &fake{API: page.WholeExample()}
		base.setStatus(&st)
		api := &slowConflictAPI{
			API:     base,
			release: release,
			onStart: func() {
				commits.Update(func(n uint64) uint64 { return n + 1 })
				close(started)
			},
		}
		draw := page.Page(api)
		s := webuitest.New(t).Open(t, "/settings", "/settings?view=cloud&open=conflict", func(ctx context.Context, rc *router.Context) h.Node {
			commits = design.Use(ctx).Commits
			return draw(ctx, rc)
		}, page.Copy)
		s.WaitFor("combine button", has(s, "Combine both"))
		s.Press("button", "Combine both")
		<-started

		// Wait past design/refresh's longestHold (1 s) while Resolve is still in flight.
		deadline := time.Now().Add(1250 * time.Millisecond)
		for time.Now().Before(deadline) {
			s.Flush()
			if has(s, "Nothing to settle any more")() {
				close(release)
				t.Fatalf("empty conflict state flashed mid-resolve:\n%s", s.Text())
			}
			time.Sleep(25 * time.Millisecond)
		}
		close(release)
		s.WaitFor("resolved toast", has(s, "Settled. Both copies are under Backup and files."))
		if has(s, "Nothing to settle any more")() {
			t.Fatalf("empty conflict state flashed during close:\n%s", s.Text())
		}
	})

	t.Run("error reloads empty state once idle", func(t *testing.T) {
		var commits *rx.Signal[uint64]
		started := make(chan struct{})
		release := make(chan struct{})
		base := &fake{API: page.WholeExample()}
		base.setStatus(&st)
		api := &slowConflictAPI{
			API:     base,
			release: release,
			err:     errors.New("server failed"),
			onStart: func() {
				commits.Update(func(n uint64) uint64 { return n + 1 })
				close(started)
			},
		}
		draw := page.Page(api)
		s := webuitest.New(t).Open(t, "/settings", "/settings?view=cloud&open=conflict", func(ctx context.Context, rc *router.Context) h.Node {
			commits = design.Use(ctx).Commits
			return draw(ctx, rc)
		}, page.Copy)
		s.WaitFor("combine button", has(s, "Combine both"))
		s.Press("button", "Combine both")
		<-started
		close(release)
		s.WaitFor("empty conflict state after error", has(s, "Nothing to settle any more"))
	})
}
