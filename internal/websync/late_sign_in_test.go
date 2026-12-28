// SPDX-License-Identifier: MIT

package websync_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/websync"
)

// silentTab is a sign-in whose next answers do not come in time. The server has heard the question.
type silentTab struct {
	*unitTab
	code string // the next refusal, or empty
}

func refusal(code string) error {
	var p kernel.Problems
	p.Add("", code)
	return p.Err()
}

func (f *silentTab) SignIn(ctx context.Context, server connection.Server, way connection.Way) (connection.State, error) {
	if f.code != "" {
		return connection.State{}, refusal(f.code)
	}
	return f.unitTab.SignIn(ctx, server, way)
}

func (f *silentTab) SetPassword(context.Context, connection.PasswordDraft) (connection.State, error) {
	if f.code == "" {
		return connection.State{}, connection.ErrExpired
	}
	return connection.State{}, refusal(f.code)
}

func refusedAs(err error, code string) bool {
	return err != nil && err.Error() == refusal(code).Error()
}

// heard are the commands that a page hears of, some of them from the background.
type heard struct {
	mu   sync.Mutex
	list []string
}

func (h *heard) add(command string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.list = append(h.list, command)
}

func (h *heard) count(command string) (n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, one := range h.list {
		if one == command {
			n++
		}
	}
	return n
}

func newSilentSync(t *testing.T) (*websync.Sync, *silentTab, *heard) {
	t.Helper()
	tab := &silentTab{unitTab: newUnitTab(newUnitServer())}
	app, _ := newTestApp(nil, false)
	news := &heard{}
	s := websync.New(websync.Options{
		App: app, Tab: tab, Drawer: newUnitDrawer("Family"), Lock: &unitLock{}, Cipher: unitCipher{}, AllowUpload: true,
		After:     func(time.Duration, func()) {},
		Observers: []kernel.Observer{obsFunc(func(_ context.Context, r kernel.Receipt) { news.add(r.Command) })},
	})
	t.Cleanup(s.Close)
	if err := s.FindServer(t.Context(), "https://sync.example"); err != nil {
		t.Fatal(err)
	}
	return s, tab, news
}

// Without an answer the form says what may have happened, and the late answer moves the setup on by itself.
func TestALateSignInMovesTheSetupOn(t *testing.T) {
	s, tab, news := newSilentSync(t)
	ana := settings.SignInDraft{Name: "ana", Password: "correct-horse-battery"}
	tab.code = connection.ProblemSilent
	if err := s.SignIn(t.Context(), ana); !refusedAs(err, settings.ProblemSilentSignIn) {
		t.Errorf("signing in: %v", err)
	}
	fresh := ana
	fresh.New = true
	if err := s.SignIn(t.Context(), fresh); !refusedAs(err, settings.ProblemSilentAccount) {
		t.Errorf("a new account: %v", err)
	}
	if now, err := s.SyncStatus(t.Context()); err != nil || now.Step != settings.StepSignIn {
		t.Fatalf("the next step is %q, %v", now.Step, err)
	}

	_, _ = tab.unitTab.SignIn(t.Context(), tab.Now().Server, connection.Way{Name: "ana"})
	s.NotifyAuthChanged()
	s.NotifyAuthChanged() // the news of something else
	if n := news.count("sync.signIn"); n != 1 {
		t.Errorf("the page hears %d times of the sign-in", n)
	}
	if now, err := s.SyncStatus(t.Context()); err != nil || now.Step == settings.StepSignIn || now.Account != "ana" {
		t.Errorf("the next step is %q for %q, %v", now.Step, now.Account, err)
	}
}

// The late answer can come just before the person presses the button again. That is no second sign-in and no refusal.
func TestTryingAgainWhenTheLateAnswerIsThere(t *testing.T) {
	s, tab, _ := newSilentSync(t)
	_, _ = tab.unitTab.SignIn(t.Context(), tab.Now().Server, connection.Way{Name: "ana"})
	tab.code = connection.ProblemSignedIn
	if err := s.SignIn(t.Context(), settings.SignInDraft{Name: " ana ", Password: "correct-horse-battery"}); err != nil {
		t.Errorf("as the same person: %v", err)
	}
	if err := s.SignIn(t.Context(), settings.SignInDraft{Name: "bo", Password: "correct-horse-battery"}); err == nil {
		t.Error("somebody else is signed in, and nothing says so")
	}
}

func TestANewPasswordWithoutAnAnswerIsNoFailure(t *testing.T) {
	s, tab, _ := newSilentSync(t)
	draft := settings.PasswordDraft{Old: "old-secret-password", New: "new-secret-password"}
	for code, want := range map[string]string{
		connection.ProblemSilent: settings.ProblemSilentPassword, connection.ProblemUnreachable: settings.ProblemUnreachable, "": settings.ProblemSignInAgain,
	} {
		tab.code = code
		if err := s.SetPassword(t.Context(), draft); !refusedAs(err, want) {
			t.Errorf("%q: %v", code, err)
		}
	}
}
