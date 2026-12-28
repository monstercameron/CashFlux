// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// Somebody has forgotten the password of the account and chooses another one on a new device, against the real server.
// Nothing is lost: the other device signs in again and goes on with what it had. The new password opens the account and
// not the household, which stays closed with the passcode.
func TestAForgottenPasswordLosesNoData(t *testing.T) {
	ctx, srv := t.Context(), newRealSyncServer(t, true)
	at := srv.secure.URL
	home, away := newRealDeviceRig(t, srv, "dev-home", true), newRealDeviceRig(t, srv, "dev-away", true)
	putTestAccount(t, home.app, "acc-1", "Wallet", 10000, "USD")
	if err := away.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: realPasscode, New: "green boat 9"}); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		home.syncer.FindServer(ctx, at), home.syncer.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: realPassword, New: true}),
		home.syncer.Unlock(ctx, realPasscode), home.syncer.StartSync(ctx, ""), away.syncer.FindServer(ctx, at),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	code, err := home.syncer.RecoveryCode(ctx)
	if err != nil || code.Code == "" {
		t.Fatalf("the code of the new account: %v", err)
	}

	forgot := settings.ResetDraft{Name: "ana", Code: code.Code, New: "another-horse-battery"}
	for name, draft := range map[string]settings.ResetDraft{
		"a wrong code": {Name: "ana", Code: "MFRGG2LTEBUW4IDP", New: forgot.New}, "nobody": {Name: "bo", Code: code.Code, New: forgot.New},
	} {
		if err := away.syncer.ResetPassword(ctx, draft); !refusedAt(err, "code", settings.ProblemCodeRefused) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := away.syncer.ResetPassword(ctx, settings.ResetDraft{Name: "ana", Code: code.Code, New: "short"}); !refusedAt(err, "new", settings.ProblemPassword) {
		t.Errorf("a short password: %v", err)
	}
	if err := away.syncer.ResetPassword(ctx, forgot); err != nil {
		t.Fatal(err)
	}
	if next, err := away.syncer.RecoveryCode(ctx); err != nil || next.Code == "" || next.Code == code.Code {
		t.Errorf("there is no new code: %v", err)
	}

	// The other device is signed out when it renews its sign-in, which it does every quarter of an hour. It keeps what it
	// has and what it did not send yet.
	if _, err := home.tab.Check(ctx); err != nil {
		t.Fatal(err)
	}
	putTestAccount(t, home.app, "acc-2", "Savings", 5000, "USD")
	if err := home.syncer.SyncNow(ctx); err == nil {
		t.Error("the other device still syncs")
	}
	now, err := home.syncer.SyncStatus(ctx)
	if err != nil || now.State != settings.SyncSignedOut || !now.On || now.Step != settings.StepSignIn {
		t.Errorf("the other device: %q, on %v, next %q, %v", now.State, now.On, now.Step, err)
	}
	if err := home.syncer.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: realPassword}); !refusedAt(err, "password", settings.ProblemSignIn) {
		t.Errorf("the old password: %v", err)
	}
	if err := home.syncer.SignIn(ctx, settings.SignInDraft{Name: "ana", Password: forgot.New}); err != nil {
		t.Fatal(err)
	}
	if err := home.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("syncing goes on: %v", err)
	}

	// The new device sees that there is a household, and opens it only with the passcode.
	household := waitServerHouseholds(t, ctx, away)[0].ID
	if err := away.syncer.StartSync(ctx, household); err == nil || accountsOf(away.app) != "" {
		t.Errorf("the new password alone opens %q, %v", accountsOf(away.app), err)
	}
	if err := away.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: "green boat 9", New: realPasscode}); err != nil {
		t.Fatal(err)
	}
	if err := away.syncer.StartSync(ctx, household); err != nil || accountsOf(away.app) != "Savings Wallet" {
		t.Errorf("with the passcode it has %q, %v", accountsOf(away.app), err)
	}
}

func refusedAt(err error, field, code string) bool {
	var invalid *kernel.InvalidError
	return errors.As(err, &invalid) && invalid.Problems[0].Field == field && invalid.Problems[0].Code == code
}

// A server that does not answer may have changed the password, and the form says so.
func TestAResetWithoutAnAnswer(t *testing.T) {
	s, tab, _ := newSilentSync(t)
	forgot := settings.ResetDraft{Name: " ana ", Code: "CODE", New: "another-horse-battery"}
	for code, want := range map[string]string{
		connection.ProblemSilent: settings.ProblemSilentReset, connection.ProblemBusy: settings.ProblemBusy,
	} {
		tab.code = code
		if err := s.ResetPassword(t.Context(), forgot); !refusedAs(err, want) {
			t.Errorf("%s: %v", code, err)
		}
	}
	tab.code = ""
	if err := s.ResetPassword(t.Context(), settings.ResetDraft{Name: "ana", New: forgot.New}); !refusedAt(err, "code", settings.ProblemCodeRefused) {
		t.Errorf("without a code: %v", err)
	}
	if err := s.ResetPassword(t.Context(), settings.ResetDraft{Code: "CODE", New: forgot.New}); !refusedAt(err, "name", settings.ProblemCodeRefused) {
		t.Errorf("without a name: %v", err)
	}
	if err := s.ResetPassword(t.Context(), forgot); err != nil {
		t.Errorf("in the end: %v", err)
	}
}
