// SPDX-License-Identifier: MIT

package websync_test

import (
	"context"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/websync"
)

// quietTab carries calls to the server. The answer to one of them never comes, although the server has done it.
type quietTab struct {
	*unitTab
	calls atomic.Int32
	quiet int32 // the number of that call, or 0
}

func (f *quietTab) Send(ctx context.Context, who connection.Who, request connection.Request) (connection.Answer, error) {
	n := f.calls.Add(1)
	answer, err := f.unitTab.Send(ctx, who, request)
	if n == f.quiet {
		<-ctx.Done()
		return connection.Answer{}, ctx.Err()
	}
	return answer, err
}

// member is a device with an account of its own.
func member(t *testing.T, srv *unitServer, name string) (*websync.Sync, *quietTab, *appstate.App) {
	t.Helper()
	tab := &quietTab{unitTab: newUnitTab(srv)}
	app, _ := newTestApp(nil, false)
	t.Cleanup(func() { _ = app.Store().Close() })
	if name != "" {
		if err := app.PutAccount(makeAccount("acc-"+name, name, 10000, "USD")); err != nil {
			t.Fatal(err)
		}
	}
	var ids atomic.Int32
	s := websync.New(websync.Options{
		App: app, Tab: tab, Drawer: newUnitDrawer("Family"), Lock: &unitLock{on: true, passcode: "secret-pass"}, Cipher: unitCipher{},
		Copies: &unitCopies{}, AllowUpload: true, NewID: func() string { return name + "-" + string(rune('a'+ids.Add(1))) },
		After: func(time.Duration, func()) {}, ListenAfter: func(time.Duration, func()) func() { return func() {} },
	})
	t.Cleanup(s.Close)
	for _, err := range []error{s.FindServer(t.Context(), "https://sync.example"), s.SignIn(t.Context(), settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"}), s.Unlock(t.Context(), "secret-pass")} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return s, tab, app
}

func accountsOf(app *appstate.App) string {
	var names []string
	for _, a := range app.Accounts() {
		names = append(names, a.Name)
	}
	slices.Sort(names)
	return strings.Join(names, " ")
}

// Whatever answer never comes while a household is sent or joined, the form says so, and pressing the button again gives
// what it would have given at once: one household on the server, with everything that both devices had.
func TestStartingAgainAfterALostAnswer(t *testing.T) {
	for _, joins := range []bool{false, true} {
		for quiet := int32(1); quiet <= 12; quiet++ {
			synctest.Test(t, func(t *testing.T) {
				srv := newUnitServer()
				id, want := "", "Wallet"
				if joins {
					other, _, _ := member(t, srv, "Savings")
					if err := other.StartSync(t.Context(), ""); err != nil {
						t.Fatal(err)
					}
					for id = range srv.workspaces {
					}
					want = "Savings Wallet"
				}
				s, tab, app := member(t, srv, "Wallet")
				tab.calls.Store(0)
				tab.quiet = quiet
				began := time.Now()
				err := s.StartSync(t.Context(), id)
				if tab.calls.Load() < quiet {
					return
				}
				if quiet == 1 && time.Since(began) != 15*time.Second || err != nil && !refusedAs(err, settings.ProblemSilentStart) && !refusedAs(err, settings.ProblemUnreachable) {
					t.Errorf("joins %v, answer %d lost: after %s: %v", joins, quiet, time.Since(began), err)
				}
				if err != nil {
					if err := s.StartSync(t.Context(), id); err != nil {
						t.Errorf("joins %v, answer %d lost: again: %v", joins, quiet, err)
					}
				}
				if now, _ := s.SyncStatus(t.Context()); joins != (now.State == settings.SyncConflict) {
					t.Errorf("joins %v, answer %d lost: sync is %q", joins, quiet, now.State)
				}
				if joins { // both devices have something, so the person is asked
					both, _ := s.Conflict(t.Context())
					if err := s.Resolve(t.Context(), both.ID, settings.ResolveCombine); err != nil {
						t.Errorf("answer %d lost: combining both: %v", quiet, err)
					}
				}
				if len(srv.workspaces) != 1 {
					t.Errorf("joins %v, answer %d lost: the server has %d households", joins, quiet, len(srv.workspaces))
				}
				if got := accountsOf(app); got != want {
					t.Errorf("joins %v, answer %d lost: this device has %q, want %q", joins, quiet, got, want)
				}
				third, _, seen := member(t, srv, "")
				for id = range srv.workspaces {
				}
				if err := third.StartSync(t.Context(), id); err != nil || accountsOf(seen) != want {
					t.Errorf("joins %v, answer %d lost: another device has %q, want %q, %v", joins, quiet, accountsOf(seen), want, err)
				}
			})
		}
	}
}

// A sync that waits for a silent server holds up nobody who presses something else for more than 15 seconds.
func TestASilentSyncHoldsNobodyUp(t *testing.T) {
	for what, press := range map[string]func(*websync.Sync, context.Context) error{
		"signing out": func(s *websync.Sync, ctx context.Context) error { _, err := s.SignOut(ctx); return err },
		"turning off": (*websync.Sync).StopSync,
		"new password": func(s *websync.Sync, ctx context.Context) error {
			return s.SetPassword(ctx, settings.PasswordDraft{Old: "old-secret-password", New: "another-horse-battery"})
		},
	} {
		synctest.Test(t, func(t *testing.T) {
			s, tab, app := member(t, newUnitServer(), "Wallet")
			if err := s.StartSync(t.Context(), ""); err != nil {
				t.Fatal(err)
			}
			if err := app.PutAccount(makeAccount("acc-2", "Savings", 100, "USD")); err != nil {
				t.Fatal(err)
			}
			synctest.Wait() // the device listens now, and the next call is that of the sync
			tab.quiet = tab.calls.Load() + 1
			synced := make(chan error)
			go func() { synced <- s.SyncNow(t.Context()) }()
			synctest.Wait()
			began := time.Now()
			if err := press(s, t.Context()); err != nil {
				t.Errorf("%s: %v", what, err)
			}
			if waited := time.Since(began); waited != 15*time.Second {
				t.Errorf("%s waited %s", what, waited)
			}
			if err := <-synced; err == nil {
				t.Errorf("%s: the sync without an answer says that it worked", what)
			}
			if got := accountsOf(app); got != "Savings Wallet" {
				t.Errorf("%s: this device has %q", what, got)
			}
		})
	}
}

// What the server or this device says no to has words, and they are not about something else.
func TestARefusedSignInSaysWhy(t *testing.T) {
	for code, want := range map[string]string{
		connection.ProblemBusy: settings.ProblemBusy, connection.ProblemSuspended: settings.ProblemSuspended,
		connection.ProblemNotSaved: settings.ProblemNotKept, connection.ProblemWay: settings.ProblemOtherWay,
	} {
		tab := &refusingTab{unitTab: newUnitTab(newUnitServer()), code: code}
		s := websync.New(websync.Options{Tab: tab, Drawer: newUnitDrawer("Family"), AllowUpload: true})
		t.Cleanup(s.Close)
		if err := s.FindServer(t.Context(), "https://sync.example"); err != nil {
			t.Fatal(err)
		}
		if err := s.SignIn(t.Context(), settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"}); !refusedAs(err, want) {
			t.Errorf("signing in with %s: %v", code, err)
		}
		if err := s.SetPassword(t.Context(), settings.PasswordDraft{Old: "old-secret-password", New: "another-horse-battery"}); !refusedAs(err, want) {
			t.Errorf("a new password with %s: %v", code, err)
		}
	}
}

// refusingTab refuses signing in and a new password for one reason, and hears nothing about signing out.
type refusingTab struct {
	*unitTab
	code string
}

func (f *refusingTab) refuse() error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Code: f.code}}}
}

func (f *refusingTab) SignIn(context.Context, connection.Server, connection.Way) (connection.State, error) {
	return connection.State{}, f.refuse()
}

func (f *refusingTab) SetPassword(context.Context, connection.PasswordDraft) (connection.State, error) {
	return connection.State{}, f.refuse()
}

// leavingTab signs out as far as it says.
type leavingTab struct {
	*unitTab
	exit connection.Exit
}

func (f leavingTab) SignOut(context.Context) (connection.Exit, error) { return f.exit, nil }

func TestSigningOutSaysHowFarItCame(t *testing.T) {
	for _, exit := range []connection.Exit{{Deleted: true, Told: true}, {Deleted: true}, {Told: true}, {}} {
		s := websync.New(websync.Options{Tab: leavingTab{newUnitTab(newUnitServer()), exit}, Drawer: newUnitDrawer("Family")})
		t.Cleanup(s.Close)
		if got, err := s.SignOut(t.Context()); got != settings.Exit(exit) || err != nil {
			t.Errorf("the sign-in ends with %+v, and the page hears %+v, %v", exit, got, err)
		}
	}
}
