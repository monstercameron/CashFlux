// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/serverlink"
)

const (
	shortPasscode  = "7391"
	longPasscode   = "copper owl 42 lamp"
	secondPasscode = "seven grey herons"
)

// answers lets a test come between the app and the server.
type answers struct {
	serverlink.Caller
	of func(method string, call func() error) error
}

func (a *answers) Invoke(ctx context.Context, endpoint, token, method string, req, resp any) error {
	call := func() error { return a.Caller.Invoke(ctx, endpoint, token, method, req, resp) }
	if a.of == nil {
		return call()
	}
	return a.of(method, call)
}

func between(srv *realSyncServer) *answers {
	a := &answers{Caller: srv.calls.wire}
	srv.calls.wire = a
	return a
}

// signedInDevice has a passcode, short or not, and an account on the server.
func signedInDevice(t *testing.T, srv *realSyncServer, id, passcode string, first bool) *realDeviceRig {
	t.Helper()
	ctx, rig := t.Context(), newRealDeviceRig(t, srv, id, true)
	rig.earlier.Store(true)
	if passcode != realPasscode {
		if err := rig.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: realPasscode, New: passcode}); err != nil {
			t.Fatal(err)
		}
	}
	if err := rig.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.SignIn(ctx, settings.SignInDraft{Name: "family", Password: realPassword, New: first}); err != nil {
		t.Fatal(err)
	}
	return rig
}

// syncedWith is a household that an earlier version of the app put on the server, on two devices.
func syncedWith(t *testing.T, srv *realSyncServer, passcode string) (one, two *realDeviceRig) {
	t.Helper()
	ctx := t.Context()
	one = signedInDevice(t, srv, "dev-one", passcode, true)
	putTestAccount(t, one.app, "acc-one", "Checking", 100, "USD")
	if err := one.syncer.StartSync(ctx, ""); err != nil {
		t.Fatal(err)
	}
	two = signedInDevice(t, srv, "dev-two", passcode, false)
	if err := two.syncer.StartSync(ctx, waitServerHouseholds(t, ctx, two)[0].ID); err != nil {
		t.Fatal(err)
	}
	record(t, one, "acc-a", "Savings")
	record(t, two, "acc-b", "Cash")
	syncs(t, one, two)
	one.earlier.Store(false)
	two.earlier.Store(false)
	return one, two
}

func record(t *testing.T, rig *realDeviceRig, id, name string) {
	t.Helper()
	putTestAccount(t, rig.app, id, name, 500, "USD")
	rig.keeper.Committed(t.Context(), kernel.Receipt{Command: "account.put"})
	if err := rig.keeper.Save(t.Context()); err != nil {
		t.Fatal(err)
	}
	rig.syncer.Committed(t.Context(), kernel.Receipt{Command: "account.put"})
}

func syncs(t *testing.T, rigs ...*realDeviceRig) {
	t.Helper()
	for range 2 {
		for i, rig := range rigs {
			if err := rig.syncer.SyncNow(t.Context()); err != nil {
				t.Fatalf("device %d: %v", i+1, err)
			}
		}
	}
}

func wantAccounts(t *testing.T, rig *realDeviceRig, want int) {
	t.Helper()
	if got := len(rig.app.Accounts()); got != want {
		t.Errorf("%d accounts, want %d", got, want)
	}
}

func statusOf(t *testing.T, rig *realDeviceRig) settings.SyncStatus {
	t.Helper()
	st, err := rig.syncer.SyncStatus(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// protectedWith counts what the server keeps of all households, and how much of it opens with passcode.
func (srv *realSyncServer) protectedWith(passcode string) (all, with int) {
	srv.t.Helper()
	db, err := sql.Open("sqlite3", "file:"+srv.dbPath)
	if err != nil {
		srv.t.Fatal(err)
	}
	defer db.Close()
	salt := []byte(realBoxSalt(passcode))
	for _, query := range []string{"SELECT blob FROM change_log", "SELECT blob FROM ws_snapshot", "SELECT label FROM workspaces WHERE label != X''"} {
		rows, err := db.Query(query)
		if err != nil {
			srv.t.Fatalf("%s: %v", query, err)
		}
		for rows.Next() {
			var blob []byte
			if err := rows.Scan(&blob); err != nil {
				srv.t.Fatal(err)
			}
			all++
			if bytes.Contains(blob, salt) {
				with++
			}
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			srv.t.Fatal(err)
		}
	}
	return all, with
}

func wantOnly(t *testing.T, srv *realSyncServer, passcode, before string) {
	t.Helper()
	if all, with := srv.protectedWith(passcode); all == 0 || with != all {
		t.Errorf("%d of %d things on the server open with the new passcode", with, all)
	}
	if _, with := srv.protectedWith(before); with != 0 {
		t.Errorf("%d things on the server still open with the passcode of before", with)
	}
}

// TestALongerPasscodeReachesTheServer: whoever syncs with a short passcode goes on, is told of it, and choosing a
// longer one replaces everything on the server. The other device enters it once and keeps its own.
func TestALongerPasscodeReachesTheServer(t *testing.T) {
	ctx, srv := t.Context(), newRealSyncServer(t, true)
	one, two := syncedWith(t, srv, shortPasscode)
	if st := statusOf(t, one); !st.On || st.State != settings.SyncDone || st.Protection != settings.ProtectionShort || !st.ShortPasscode {
		t.Fatalf("with a short passcode: %+v", st)
	}
	record(t, one, "acc-c", "Travel")
	syncs(t, one, two)
	wantAccounts(t, two, 4)

	for draft, want := range map[string]string{"9317": settings.ProblemWeak + "|" + settings.ProblemPassphrase, "aaaaaaaaaaaaaaaa": settings.ProblemPassphraseEasy + "|" + settings.ProblemWeak} {
		err := one.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: shortPasscode, New: draft})
		if got := sampleProblemCode(err); got == "" || !bytes.Contains([]byte(want), []byte(got)) {
			t.Errorf("%q: %v, want %s", draft, err, want)
		}
	}
	if err := one.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: shortPasscode, New: longPasscode}); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, one); st.Protection != settings.ProtectionWaits {
		t.Errorf("before the next sync: %q", st.Protection)
	}
	record(t, one, "acc-d", "Garden")
	syncs(t, one)
	if st := statusOf(t, one); st.State != settings.SyncDone || st.Protection != settings.ProtectionFine || st.ShortPasscode {
		t.Errorf("after it: %+v", st)
	}
	wantOnly(t, srv, longPasscode, shortPasscode)

	record(t, two, "acc-e", "Books") // not sent yet when the other device sealed the household
	if err := two.syncer.SyncNow(ctx); err == nil {
		t.Fatal("the other device was not asked for the new passcode")
	}
	if st := statusOf(t, two); st.State != settings.SyncOtherCode {
		t.Fatalf("the other device: %q", st.State)
	}
	if err := two.syncer.Unlock(ctx, "not the passcode"); sampleProblemCode(err) != settings.ProblemPasscode {
		t.Errorf("a wrong one: %v", err)
	}
	if err := two.syncer.Unlock(ctx, longPasscode); err != nil {
		t.Fatal(err)
	}
	syncs(t, two, one)
	wantAccounts(t, one, 6)
	wantAccounts(t, two, 6)
	wantOnly(t, srv, longPasscode, shortPasscode)

	if err := two.lck.LockNow(ctx); err != nil {
		t.Fatal(err)
	}
	if err := two.lck.Unlock(ctx, shortPasscode); err != nil {
		t.Fatal(err)
	}
	record(t, one, "acc-f", "Repairs")
	syncs(t, one, two)
	wantAccounts(t, two, 7)

	three := signedInDevice(t, srv, "dev-three", longPasscode, false)
	three.earlier.Store(false)
	if err := three.syncer.StartSync(ctx, waitServerHouseholds(t, ctx, three)[0].ID); err != nil {
		t.Fatal(err)
	}
	wantAccounts(t, three, 7)
}

// TestTheServersAnswerToANewPasscodeGetsLost: the server can have the household with the new passcode without this
// device knowing it, or refuse because it is of an earlier version. Sync goes on in both cases.
func TestTheServersAnswerToANewPasscodeGetsLost(t *testing.T) {
	for name, tc := range map[string]struct {
		fault    func(call func() error) error
		sealed   bool // on the server
		finishes bool // with a sync once the fault is gone
	}{
		"no answer":          {func(call func() error) error { _ = call(); return &rpcprotocol.Error{Code: "Unavailable"} }, true, true},
		"not sent":           {func(func() error) error { return &rpcprotocol.Error{Code: "Unavailable"} }, false, true},
		"an earlier version": {func(func() error) error { return &rpcprotocol.Error{Code: "Unimplemented"} }, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, srv := t.Context(), newRealSyncServer(t, true)
			one, two := syncedWith(t, srv, shortPasscode)
			faulty := between(srv)
			faulty.of = func(method string, call func() error) error {
				if method == backendrpc.MethodBlobSyncReseal {
					return tc.fault(call)
				}
				return call()
			}
			if err := one.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: shortPasscode, New: longPasscode}); err != nil {
				t.Fatal(err)
			}
			if err := one.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("sync after the fault: %v", err)
			}
			if !tc.sealed {
				record(t, two, "acc-c", "Travel")
				syncs(t, two, one)
				wantAccounts(t, one, 4)
			}
			faulty.of = nil
			record(t, one, "acc-d", "Garden")
			syncs(t, one)
			if st := statusOf(t, one); st.State != settings.SyncDone || (st.Protection == settings.ProtectionFine) != tc.finishes {
				t.Fatalf("status %q, protection %q", st.State, st.Protection)
			}
			if tc.finishes {
				wantOnly(t, srv, longPasscode, shortPasscode)
				if err := two.syncer.SyncNow(ctx); err == nil {
					t.Fatal("the other device was not asked for the new passcode")
				}
				if err := two.syncer.Unlock(ctx, longPasscode); err != nil {
					t.Fatal(err)
				}
			}
			syncs(t, two, one)
			wantAccounts(t, two, len(one.app.Accounts()))
		})
	}
}

// TestTwoDevicesChooseANewPasscode: the first one that reaches the server wins, and the other asks for it.
func TestTwoDevicesChooseANewPasscode(t *testing.T) {
	ctx, srv := t.Context(), newRealSyncServer(t, true)
	one, two := syncedWith(t, srv, shortPasscode)
	for rig, passcode := range map[*realDeviceRig]string{one: longPasscode, two: secondPasscode} {
		if err := rig.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: shortPasscode, New: passcode}); err != nil {
			t.Fatal(err)
		}
	}
	record(t, two, "acc-c", "Travel")
	syncs(t, one)
	if err := two.syncer.SyncNow(ctx); err == nil {
		t.Fatal("the second device was not asked")
	}
	if err := two.syncer.Unlock(ctx, longPasscode); err != nil {
		t.Fatal(err)
	}
	syncs(t, two, one, two)
	for i, rig := range []*realDeviceRig{one, two} {
		if st := statusOf(t, rig); st.State != settings.SyncDone || st.Protection != settings.ProtectionFine {
			t.Errorf("device %d: %q, protection %q", i+1, st.State, st.Protection)
		}
		wantAccounts(t, rig, 4)
	}
	wantOnly(t, srv, longPasscode, shortPasscode)
	if _, with := srv.protectedWith(secondPasscode); with != 0 {
		t.Errorf("%d things on the server open with the passcode that came second", with)
	}
}

// TestSyncStartsWithALongPasscode: a short one is refused before anything is sent, and the steps lead to a longer.
func TestSyncStartsWithALongPasscode(t *testing.T) {
	ctx, srv := t.Context(), newRealSyncServer(t, true)
	rig := signedInDevice(t, srv, "dev-one", shortPasscode, true)
	rig.earlier.Store(false)
	if st := statusOf(t, rig); st.Step != settings.StepLock || !st.ShortPasscode {
		t.Errorf("step %q, short %v", st.Step, st.ShortPasscode)
	}
	if err := rig.syncer.StartSync(ctx, ""); sampleProblemCode(err) != settings.ProblemSyncPasscode {
		t.Errorf("start: %v", err)
	}
	if all, _ := srv.protectedWith(shortPasscode); all != 0 {
		t.Errorf("%d things were sent", all)
	}
	if err := rig.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: shortPasscode, New: "93175", ForSync: true}); sampleProblemCode(err) != settings.ProblemPassphrase {
		t.Errorf("another short one: %v", err)
	}
	if err := rig.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: shortPasscode, New: "93175"}); err != nil {
		t.Errorf("only for the lock: %v", err)
	}
	if err := rig.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: "93175", New: longPasscode, ForSync: true}); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.StartSync(ctx, ""); err != nil {
		t.Fatal(err)
	}
}

// TestJoinAHouseholdWithAnotherPasscode: this device has a long passcode and the household a short one from before.
func TestJoinAHouseholdWithAnotherPasscode(t *testing.T) {
	ctx, srv := t.Context(), newRealSyncServer(t, true)
	one, _ := syncedWith(t, srv, shortPasscode)
	three := signedInDevice(t, srv, "dev-three", longPasscode, false)
	three.earlier.Store(false)
	there := waitServerHouseholds(t, ctx, three)[0].ID
	if err := three.syncer.StartSync(ctx, there); sampleProblemCode(err) != settings.ProblemOtherPasscode {
		t.Fatalf("with its own passcode: %v", err)
	}
	if err := three.syncer.JoinSync(ctx, there, "7392"); sampleProblemCode(err) != settings.ProblemPasscode {
		t.Fatalf("with a wrong one: %v", err)
	}
	if err := three.syncer.JoinSync(ctx, there, shortPasscode); err != nil {
		t.Fatal(err)
	}
	wantAccounts(t, three, 3)
	if st := statusOf(t, three); st.Protection != settings.ProtectionShort || st.ShortPasscode {
		t.Errorf("protection %q, own short %v", st.Protection, st.ShortPasscode)
	}
	if err := three.syncer.Reprotect(ctx); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, three); st.State != settings.SyncDone || st.Protection != settings.ProtectionFine {
		t.Errorf("%q, protection %q", st.State, st.Protection)
	}
	wantOnly(t, srv, longPasscode, shortPasscode)
	if err := one.syncer.Reprotect(ctx); sampleProblemCode(err) != settings.ProblemSyncPasscode {
		t.Errorf("with a short passcode: %v", err)
	}
}

// TestNoPasscodeStaysBehind: what this device wrote down about the server's passcode goes with sync and with the lock.
func TestNoPasscodeStaysBehind(t *testing.T) {
	for name, leave := range map[string]func(context.Context, *realDeviceRig) error{
		"stop":     func(ctx context.Context, rig *realDeviceRig) error { return rig.syncer.StopSync(ctx) },
		"sign out": func(ctx context.Context, rig *realDeviceRig) error { _, err := rig.syncer.SignOut(ctx); return err },
		"no lock":  func(ctx context.Context, rig *realDeviceRig) error { return rig.lck.RemoveLock(ctx, longPasscode) },
	} {
		t.Run(name, func(t *testing.T) {
			ctx, srv := t.Context(), newRealSyncServer(t, true)
			syncedWith(t, srv, shortPasscode)
			rig := signedInDevice(t, srv, "dev-three", longPasscode, false)
			rig.earlier.Store(false)
			if err := rig.syncer.JoinSync(ctx, waitServerHouseholds(t, ctx, rig)[0].ID, shortPasscode); err != nil {
				t.Fatal(err)
			}
			if !keeps(t, rig, shortPasscode) {
				t.Fatal("it is not written down in the first place")
			}
			if err := leave(ctx, rig); err != nil {
				t.Fatal(err)
			}
			if keeps(t, rig, shortPasscode) {
				t.Error("the passcode is still there")
			}
		})
	}
}

func keeps(t *testing.T, rig *realDeviceRig, passcode string) bool {
	t.Helper()
	raw, err := rig.place.Get("cashflux:websync-state:default")
	if err != nil || raw == "" {
		t.Fatalf("no state of sync: %v", err)
	}
	return strings.Contains(raw, passcode)
}

// TestTheNameOfAHouseholdTakesTheSameRoom: a short name looks like a long one on the server. One from before is as
// long as it was written, and it can still be read.
func TestTheNameOfAHouseholdTakesTheSameRoom(t *testing.T) {
	ctx, srv := t.Context(), newRealSyncServer(t, true)
	one := signedInDevice(t, srv, "dev-one", realPasscode, true)
	if err := one.syncer.StartSync(ctx, ""); err != nil {
		t.Fatal(err)
	}
	rooms := map[int]string{}
	const last = "The household of three generations by the lake, with the allotment"
	for _, name := range []string{"A", "Family Grün", last} {
		renameActiveBook(t, one, name)
		syncs(t, one)
		rooms[len(srv.label())] = name
	}
	if len(rooms) != 1 {
		t.Errorf("the names take different room: %v", rooms)
	}
	waitForHouseholdName(t, ctx, signedInDevice(t, srv, "dev-two", realPasscode, false).syncer, last)

	before, err := realBoxCipher{}.Close([]byte(`{"name":"From before"}`), realPasscode)
	if err != nil {
		t.Fatal(err)
	}
	srv.exec("UPDATE workspaces SET label = ?", before)
	waitForHouseholdName(t, ctx, signedInDevice(t, srv, "dev-three", realPasscode, false).syncer, "From before")
}

func (srv *realSyncServer) label() []byte {
	srv.t.Helper()
	db, err := sql.Open("sqlite3", "file:"+srv.dbPath)
	if err != nil {
		srv.t.Fatal(err)
	}
	defer db.Close()
	var label []byte
	if err := db.QueryRow("SELECT label FROM workspaces").Scan(&label); err != nil {
		srv.t.Fatal(err)
	}
	return label
}

func (srv *realSyncServer) exec(query string, args ...any) {
	srv.t.Helper()
	db, err := sql.Open("sqlite3", "file:"+srv.dbPath)
	if err != nil {
		srv.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		srv.t.Fatal(err)
	}
}
