// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/lock"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/routines"
	"github.com/monstercameron/CashFlux/internal/websync"
)

type spyTab struct {
	connection.Tab
	state connection.State
	who   connection.Who
	mu    sync.Mutex
	sent  []string
}

func (s *spyTab) Now() connection.State { return s.state }
func (s *spyTab) Who() connection.Who   { return s.who }
func (s *spyTab) Send(_ context.Context, _ connection.Who, req connection.Request) (connection.Answer, error) {
	s.mu.Lock()
	s.sent = append(s.sent, req.Path)
	s.mu.Unlock()
	return connection.Answer{Status: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
}

func (s *spyTab) calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.sent...)
}

type stubLock struct{ on bool }

func (l stubLock) LockStatus(context.Context) (settings.LockStatus, error) {
	return settings.LockStatus{On: l.on}, nil
}
func (stubLock) Locked() bool                         { return false }
func (stubLock) Unlock(context.Context, string) error { return nil }
func (stubLock) Verify(context.Context, string) error { return nil }
func (stubLock) Open(b []byte) ([]byte, error)        { return b, nil }

type stubCipher struct{}

func (stubCipher) Close(plain []byte, _ string) ([]byte, error) { return plain, nil }
func (stubCipher) Open(closed []byte, _ string) ([]byte, error) { return closed, nil }

// TestNewWebSyncNilWhenSavingOff verifies A11: while keepsHousehold is false,
// newWebSync returns nil so device.Options.Sync stays nil, and canEditHost(nil) is false.
func TestNewWebSyncNilWhenSavingOff(t *testing.T) {
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	var passcode *lock.Lock
	var host *apphost.Host
	if canEditHost(host) {
		t.Fatal("canEditHost(nil) = true, want false")
	}
	if got := newWebSync(syncConfig{
		App:         app,
		Tab:         connection.NewTab(connection.Ports{}),
		Lock:        passcode,
		AllowUpload: false,
	}); got != nil {
		got.Close()
		t.Fatal("newWebSync returned non-nil while AllowUpload is false")
	}
}

// TestSyncNeverUploadsWhileSavingSwitchIsOff verifies defense-in-depth: even if
// websync.New is constructed directly with AllowUpload: false, nothing is ever
// uploaded to any server.
func TestSyncNeverUploadsWhileSavingSwitchIsOff(t *testing.T) {
	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	tab := &spyTab{
		Tab: connection.NewTab(connection.Ports{}),
		state: connection.State{
			Kind:    connection.SignedIn,
			Server:  connection.Server{ID: "srv-1", Address: "https://sync.example"},
			Account: connection.Account{ID: "acct-1", Name: "ana"},
		},
		who: connection.Who{Server: "srv-1", Account: "acct-1", SignIn: "sign-1"},
	}
	var host *apphost.Host
	syncer := websync.New(websync.Options{
		App:         app,
		Tab:         tab,
		Lock:        stubLock{on: true},
		Cipher:      stubCipher{},
		CanEdit:     func() bool { return canEditHost(host) },
		AllowUpload: false,
		SameSite:    "https://sync.example",
	})
	t.Cleanup(syncer.Close)

	own := routines.New(routines.Options{
		Unsynced: syncer.Unsynced,
	})
	here := device.New(app, device.Options{
		Sync:      syncer,
		Observers: []kernel.Observer{syncer, own},
	})
	host, err = apphost.New(app, apphost.Options{
		Settings:  here,
		Observers: []kernel.Observer{syncer, own},
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := syncer.Start(t.Context()); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if syncer.Syncing() {
		t.Fatal("Syncing() = true while saving switch is off")
	}
	if yes, _ := syncer.Unsynced(); yes {
		t.Fatal("Unsynced() = true while saving switch is off")
	}

	st, err := host.Settings.SyncStatus(t.Context())
	if err != nil {
		t.Fatalf("SyncStatus: %v", err)
	}
	if st.Server != "sync.example" || st.Account != "ana" {
		t.Fatalf("SyncStatus = %+v, want sync.example / ana", st)
	}

	if err := host.Settings.StartSync(t.Context(), ""); !settings.NotHere(err) {
		t.Fatalf("StartSync err = %v, want ProblemNotHere while saving is off", err)
	}
	if err := host.Settings.SyncNow(t.Context()); !settings.NotHere(err) {
		t.Fatalf("SyncNow err = %v, want ProblemNotHere while saving is off", err)
	}
	if err := host.Settings.DeleteServerCopy(t.Context(), "Household"); !settings.NotHere(err) {
		t.Fatalf("DeleteServerCopy err = %v, want ProblemNotHere while saving is off", err)
	}
	if _, err := host.Kernel.Do(t.Context(), kernel.Command{
		Name:  "accounts.add",
		Needs: kernel.EditRecords,
		Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Accounts, domain.Account{
				ID: "acc-1", Name: "Checking", OwnerID: domain.GroupOwnerID,
				Scope: domain.ScopeShared, Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking,
				OpeningBalance: money.New(0, "USD"),
			})
		},
	}); err != nil {
		t.Fatalf("household commit: %v", err)
	}
	if got := tab.calls(); len(got) != 0 {
		t.Fatalf("sync contacted server while saving switch is off: %v", got)
	}
}
