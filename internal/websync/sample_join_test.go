// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/serverlink"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

type sentRecord struct {
	method string
	raw    []byte
	file   []byte
}

type spyCaller struct {
	next serverlink.Caller
	mu   sync.Mutex
	sent []sentRecord
}

func (c *spyCaller) record(method string, req any, file []byte) {
	raw, _ := json.Marshal(req)
	c.mu.Lock()
	c.sent = append(c.sent, sentRecord{method: method, raw: raw, file: append([]byte(nil), file...)})
	c.mu.Unlock()
}

func (c *spyCaller) snapshot() []sentRecord {
	c.mu.Lock()
	defer c.mu.Unlock()
	return slices.Clone(c.sent)
}

func (c *spyCaller) clear() {
	c.mu.Lock()
	c.sent = nil
	c.mu.Unlock()
}

func (c *spyCaller) Invoke(ctx context.Context, endpoint, token, method string, request, response any) error {
	c.record(method, request, nil)
	return c.next.Invoke(ctx, endpoint, token, method, request, response)
}

func (c *spyCaller) InvokeWithBinaryRequest(ctx context.Context, endpoint, token, method string, request, response any, file []byte) error {
	c.record(method, request, file)
	return c.next.InvokeWithBinaryRequest(ctx, endpoint, token, method, request, response, file)
}

func (c *spyCaller) InvokeWithBinaryResponse(ctx context.Context, endpoint, token, method string, request, response any) ([]byte, error) {
	c.record(method, request, nil)
	return c.next.InvokeWithBinaryResponse(ctx, endpoint, token, method, request, response)
}

func (c *spyCaller) UploadBlob(ctx context.Context, endpoint, token, method string, request, response any, file []byte) error {
	return c.next.UploadBlob(ctx, endpoint, token, method, request, response, file)
}

func (c *spyCaller) DownloadBlob(ctx context.Context, endpoint, token, method string, request any) ([]byte, error) {
	return c.next.DownloadBlob(ctx, endpoint, token, method, request)
}

func (c *spyCaller) Stream(ctx context.Context, endpoint, token, method string, request any) (serverlink.Events, error) {
	return c.next.Stream(ctx, endpoint, token, method, request)
}

func assertNoSampleSent(t *testing.T, records []sentRecord, passcode string, forbidden ...string) {
	t.Helper()
	cipher := realBoxCipher{}
	for _, rec := range records {
		switch rec.method {
		case backendrpc.MethodBlobSyncAppendChanges,
			backendrpc.MethodBlobSyncPutSnapshot,
			backendrpc.MethodBlobSyncPutWorkspace,
			backendrpc.MethodSyncPutWorkspace:
			t.Fatalf("sample device sent mutating RPC %s", rec.method)
		}
		if len(rec.file) > 0 {
			plain := rec.file
			if opened, err := cipher.Open(rec.file, passcode); err == nil {
				plain = opened
			}
			for _, word := range forbidden {
				if bytes.Contains(plain, []byte(word)) {
					t.Fatalf("sent file in %s contained forbidden sample marker %q", rec.method, word)
				}
			}
		}
		for _, word := range forbidden {
			if bytes.Contains(rec.raw, []byte(word)) {
				t.Fatalf("sent request in %s contained forbidden sample marker %q", rec.method, word)
			}
		}
	}
}

func loadSampleOnRig(t *testing.T, rig *realDeviceRig, bookName, markerAcct string) {
	t.Helper()
	ctx := t.Context()
	sample := store.SampleDatasetAt(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	sample.KV = map[string]string{"cashflux:sampleActive": "1"}
	sample.Accounts = append(sample.Accounts, domain.Account{
		ID:             "sample-marker-acc",
		Name:           markerAcct,
		OwnerID:        domain.GroupOwnerID,
		Scope:          domain.ScopeShared,
		Currency:       "USD",
		Class:          domain.ClassAsset,
		Type:           domain.TypeChecking,
		OpeningBalance: money.New(77777, "USD"),
	})
	raw, err := store.Export(sample)
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.app.OpenJSON(raw); err != nil {
		t.Fatal(err)
	}
	// Persist the renamed local book name in the workspace registry.
	regRaw, err := rig.place.Get("cashflux:workspaces")
	if err != nil {
		t.Fatal(err)
	}
	var reg workspace.Registry
	if regRaw != "" {
		if err := json.Unmarshal([]byte(regRaw), &reg); err != nil {
			t.Fatal(err)
		}
		reg = reg.Rename(reg.ActiveID, bookName)
		encoded, err := json.Marshal(reg)
		if err != nil {
			t.Fatal(err)
		}
		if err := rig.place.Set(map[string]string{"cashflux:workspaces": string(encoded)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := rig.keeper.Save(ctx); err != nil {
		t.Fatal(err)
	}
}

func sampleProblemCode(err error) string {
	var inv *kernel.InvalidError
	if errors.As(err, &inv) && len(inv.Problems) > 0 {
		return inv.Problems[0].Code
	}
	return ""
}

func TestSampleJoinsExistingHousehold(t *testing.T) {
	forBothWays(t, testSampleJoinsExistingHousehold)
}

func testSampleJoinsExistingHousehold(t *testing.T, useWire bool) {
	const (
		sampleBook = "SAMPLEBOOK9991"
		sampleAcct = "SAMPLEACCT4428"
		realAcct   = "REALACCT7315"
	)
	ctx := t.Context()
	srv := newRealSyncServer(t, useWire)

	devA := newRealDeviceRig(t, srv, "dev-a-sample", true)
	putTestAccount(t, devA.app, "acc-real", realAcct, 42000, "USD")
	if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "sampler", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.StartSync(ctx, ""); err != nil {
		t.Fatalf("devA StartSync: %v", err)
	}

	// Spy on everything Device B sends to the server.
	spy := &spyCaller{next: srv.calls}
	srvB := &realSyncServer{t: t, store: srv.store, secure: srv.secure, calls: &realGRPCaller{
		endpoint: srv.calls.endpoint,
		failBlob: &srv.failBlob,
		wire:     spy,
	}}

	devB := newRealDeviceRig(t, srvB, "dev-b-sample", true)
	loadSampleOnRig(t, devB, sampleBook, sampleAcct)
	if val, ok := devB.app.GetKV("cashflux:sampleActive"); !ok || val != "1" {
		t.Fatal("expected sample flag on devB")
	}

	if err := devB.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: "sampler", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}

	// StartSync("") and SyncNow stay refused with ProblemSample while sample is open.
	if err := devB.syncer.StartSync(ctx, ""); sampleProblemCode(err) != settings.ProblemSample {
		t.Fatalf("StartSync(\"\") on sample = %v, want ProblemSample", err)
	}
	if err := devB.syncer.SyncNow(ctx); sampleProblemCode(err) != settings.ProblemSample {
		t.Fatalf("SyncNow on sample = %v, want ProblemSample", err)
	}

	// SyncStatus must report Sample == true, Empty == false, and HouseholdsState transitions.
	st0, err := devB.syncer.SyncStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !st0.Sample || st0.Empty {
		t.Fatalf("SyncStatus sample/empty = (%v, %v), want (true, false)", st0.Sample, st0.Empty)
	}
	there := waitServerHouseholds(t, ctx, devB)
	if len(there) != 1 {
		t.Fatalf("expected 1 household, got %+v", there)
	}
	stReady, err := devB.syncer.SyncStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if stReady.HouseholdsState != settings.HouseholdsReady {
		t.Fatalf("HouseholdsState = %q, want ready", stReady.HouseholdsState)
	}
	spy.clear()

	// Joining while server fails leaves sample intact and sync off; retry succeeds.
	srv.failBlob.Store(true)
	if err := devB.syncer.StartSync(ctx, there[0].ID); err == nil {
		t.Fatal("StartSync succeeded during server outage")
	}
	srv.failBlob.Store(false)
	if devB.syncer.Syncing() {
		t.Fatal("devB Syncing() true after failed StartSync")
	}
	if val, ok := devB.app.GetKV("cashflux:sampleActive"); !ok || val != "1" {
		t.Fatal("sample flag disappeared after failed StartSync")
	}
	if !slices.ContainsFunc(devB.app.Accounts(), func(a domain.Account) bool { return a.Name == sampleAcct }) {
		t.Fatal("sample account missing after failed StartSync")
	}
	assertNoSampleSent(t, spy.snapshot(), realPasscode, sampleBook, sampleAcct)

	spy.clear()
	if err := devB.syncer.StartSync(ctx, there[0].ID); err != nil {
		t.Fatalf("retry StartSync from sample: %v", err)
	}
	assertNoSampleSent(t, spy.snapshot(), realPasscode, sampleBook, sampleAcct)

	// Sample flag and all sample records must be gone; only Device A's records remain.
	if val, ok := devB.app.GetKV("cashflux:sampleActive"); ok && val == "1" {
		t.Fatal("sample flag still active after joining")
	}
	accts := devB.app.Accounts()
	if len(accts) != 1 || accts[0].Name != realAcct {
		t.Fatalf("devB accounts after join = %+v, want only %s", accts, realAcct)
	}

	// A later change syncs normally in both directions.
	putTestAccount(t, devB.app, "acc-from-b", "B Real", 15000, "USD")
	devB.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})
	if err := devB.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devB SyncNow after join: %v", err)
	}
	if err := devA.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devA pull from B: %v", err)
	}
	if len(devA.app.Accounts()) != 2 {
		t.Fatalf("devA accounts after B change = %d, want 2", len(devA.app.Accounts()))
	}

	putTestAccount(t, devA.app, "acc-from-a", "A Real", 25000, "USD")
	devA.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})
	if err := devA.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devA SyncNow second: %v", err)
	}
	if err := devB.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devB pull from A: %v", err)
	}
	if len(devB.app.Accounts()) != 3 {
		t.Fatalf("devB accounts after A change = %d, want 3", len(devB.app.Accounts()))
	}
}

// Somebody who tried things out in the sample still finds them after joining. An untouched sample is not kept.
func TestWhatWasEnteredIntoTheSampleIsKept(t *testing.T) {
	for _, entered := range []bool{true, false} {
		t.Run(fmt.Sprintf("entered %v", entered), func(t *testing.T) {
			ctx, srv := t.Context(), newRealSyncServer(t, true)
			start := func(name string, fresh bool) *realDeviceRig {
				rig := newRealDeviceRig(t, srv, name, true)
				if err := rig.syncer.FindServer(ctx, srv.secure.URL); err != nil {
					t.Fatal(err)
				}
				if err := rig.syncer.SignIn(ctx, settings.SignInDraft{Name: "keeper", Password: realPassword, New: fresh}); err != nil {
					t.Fatal(err)
				}
				if err := rig.syncer.Unlock(ctx, realPasscode); err != nil {
					t.Fatal(err)
				}
				return rig
			}
			first := start("dev-first", true)
			putTestAccount(t, first.app, "acc-real", "Checking", 42000, "USD")
			if err := first.syncer.StartSync(ctx, ""); err != nil {
				t.Fatal(err)
			}
			second := start("dev-second", false)
			loadSampleOnRig(t, second, "Sample", "Tried out")
			history := []auditlog.Entry{{ID: "app", Command: "bills.match", Needs: "app"}, {ID: "sample", Command: "setup.loadSample", Needs: "records"}}
			if entered {
				history = append(history, auditlog.Entry{ID: "person", Command: "accounts.add", Needs: "records"})
			}
			for _, entry := range history {
				if err := second.app.Store().PutAuditEntry(entry); err != nil {
					t.Fatal(err)
				}
			}
			if err := second.syncer.StartSync(ctx, waitServerHouseholds(t, ctx, second)[0].ID); err != nil {
				t.Fatal(err)
			}
			safety, err := second.dev.Safety(ctx)
			if err != nil {
				t.Fatal(err)
			}
			kept := slices.DeleteFunc(safety.Copies, func(c settings.Copy) bool { return c.Why != settings.CopyJoined })
			if (len(kept) == 1) != entered {
				t.Fatalf("copies = %+v", safety.Copies)
			}
			if entered {
				file, err := second.dev.CopyFile(ctx, kept[0].ID)
				if err != nil || !bytes.Contains(file.Data, []byte("Tried out")) {
					t.Fatalf("the copy does not have what was entered (%v)", err)
				}
			}
		})
	}
}

func TestSampleJoinsWrongPasscodeLeavesSampleIntact(t *testing.T) {
	const (
		sampleBook = "SAMPLEWRONG8811"
		sampleAcct = "SAMPLEWACCT3311"
	)
	ctx := t.Context()
	srv := newRealSyncServer(t, true)

	devA := newRealDeviceRig(t, srv, "dev-a-wp", true)
	putTestAccount(t, devA.app, "acc-real", "Secret Real", 10000, "USD")
	if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "wrongpw", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.StartSync(ctx, ""); err != nil {
		t.Fatal(err)
	}

	spy := &spyCaller{next: srv.calls}
	srvB := &realSyncServer{t: t, store: srv.store, secure: srv.secure, calls: &realGRPCaller{endpoint: srv.calls.endpoint, wire: spy}}
	devB := newRealDeviceRig(t, srvB, "dev-b-wp", true)
	// Device B uses a different passcode than the server copy.
	if err := devB.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: realPasscode, New: "different code 9"}); err != nil {
		t.Fatal(err)
	}
	loadSampleOnRig(t, devB, sampleBook, sampleAcct)
	if err := devB.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: "wrongpw", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.Unlock(ctx, "different code 9"); err != nil {
		t.Fatal(err)
	}
	there := waitServerHouseholds(t, ctx, devB)
	spy.clear()

	if err := devB.syncer.StartSync(ctx, there[0].ID); sampleProblemCode(err) != settings.ProblemOtherPasscode {
		t.Fatalf("StartSync with wrong passcode = %v, want ProblemOtherPasscode", err)
	}
	if devB.syncer.Syncing() {
		t.Fatal("devB Syncing() true after wrong passcode")
	}
	if val, ok := devB.app.GetKV("cashflux:sampleActive"); !ok || val != "1" {
		t.Fatal("sample flag lost after wrong passcode")
	}
	if !slices.ContainsFunc(devB.app.Accounts(), func(a domain.Account) bool { return a.Name == sampleAcct }) {
		t.Fatal("sample account lost after wrong passcode")
	}
	assertNoSampleSent(t, spy.snapshot(), "different code 9", sampleBook, sampleAcct)

	// Retry after entering the server's passcode succeeds.
	if err := devB.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatalf("Unlock with server passcode: %v", err)
	}
	spy.clear()
	if err := devB.syncer.StartSync(ctx, there[0].ID); err != nil {
		t.Fatalf("retry StartSync with server passcode: %v", err)
	}
	assertNoSampleSent(t, spy.snapshot(), realPasscode, sampleBook, sampleAcct)
	if len(devB.app.Accounts()) != 1 || devB.app.Accounts()[0].Name != "Secret Real" {
		t.Fatalf("devB accounts = %+v, want Secret Real", devB.app.Accounts())
	}
}

func TestSampleJoinsEmptyServerHousehold(t *testing.T) {
	const (
		sampleBook = "SAMPLEEMPTY7711"
		sampleAcct = "SAMPLEEACCT2211"
	)
	ctx := t.Context()
	srv := newRealSyncServer(t, true)

	// Register a user and create an empty sealed workspace row on the server (head 0, no snapshot).
	devA := newRealDeviceRig(t, srv, "dev-a-empty", true)
	if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "emptyjoin", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	label, err := (realBoxCipher{}).Close([]byte(`{"name":"Empty Real"}`), realPasscode)
	if err != nil {
		t.Fatal(err)
	}
	var putOut backendrpc.PutSealedWorkspaceResponse
	if err := (serverlink.Calls{Door: devA.tab}).Invoke(ctx, devA.tab.Who(), backendrpc.MethodBlobSyncPutWorkspace, backendrpc.PutSealedWorkspaceRequest{
		ID: "ws-empty", DeviceID: "dev-a-empty", Label: label,
	}, &putOut); err != nil {
		t.Fatalf("create empty workspace: %v", err)
	}

	spy := &spyCaller{next: srv.calls}
	srvB := &realSyncServer{t: t, store: srv.store, secure: srv.secure, calls: &realGRPCaller{endpoint: srv.calls.endpoint, wire: spy}}
	devB := newRealDeviceRig(t, srvB, "dev-b-empty", true)
	loadSampleOnRig(t, devB, sampleBook, sampleAcct)
	if err := devB.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: "emptyjoin", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	there := waitServerHouseholds(t, ctx, devB)
	if len(there) != 1 || there[0].ID != "ws-empty" {
		t.Fatalf("households = %+v, want ws-empty", there)
	}
	spy.clear()

	if err := devB.syncer.StartSync(ctx, "ws-empty"); err != nil {
		t.Fatalf("StartSync empty household from sample: %v", err)
	}
	assertNoSampleSent(t, spy.snapshot(), realPasscode, sampleBook, sampleAcct)
	if val, ok := devB.app.GetKV("cashflux:sampleActive"); ok && val == "1" {
		t.Fatal("sample flag still active after joining empty household")
	}
	if len(devB.app.Accounts()) != 0 {
		t.Fatalf("sample accounts remained after joining empty household: %d", len(devB.app.Accounts()))
	}

	// SyncNow with no changes must still send nothing (no seeding safety net).
	spy.clear()
	if err := devB.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("SyncNow after empty join: %v", err)
	}
	assertNoSampleSent(t, spy.snapshot(), realPasscode, sampleBook, sampleAcct)

	// A real change added afterwards syncs cleanly.
	putTestAccount(t, devB.app, "acc-after-empty", "First Real", 3000, "USD")
	devB.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})
	if err := devB.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("SyncNow real change: %v", err)
	}
	var listResp backendrpc.ListChangesResponse
	if err := (serverlink.Calls{Door: devA.tab}).Invoke(ctx, devA.tab.Who(), backendrpc.MethodBlobSyncListChanges, backendrpc.ListChangesRequest{
		Workspace: "ws-empty", Since: 0, Limit: 50,
	}, &listResp); err != nil {
		t.Fatal(err)
	}
	if listResp.Head == 0 {
		t.Fatal("real change after empty join did not reach server")
	}
	for _, ch := range listResp.Changes {
		plain, err := (realBoxCipher{}).Open(ch.Blob, realPasscode)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(plain), sampleAcct) || strings.Contains(string(plain), sampleBook) {
			t.Fatalf("server change contained sample marker: %s", plain)
		}
	}
}

func TestSyncStatusHouseholdsReadyEmptyAndFailed(t *testing.T) {
	ctx := t.Context()
	srv := newRealSyncServer(t, true)
	rig := newRealDeviceRig(t, srv, "dev-hs", true)
	if err := rig.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.SignIn(ctx, settings.SignInDraft{Name: "hsuser", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	st, err := rig.syncer.SyncStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Step != settings.StepStart {
		t.Fatalf("Step = %q, want StepStart", st.Step)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st, err = rig.syncer.SyncStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.HouseholdsState == settings.HouseholdsReady {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if st.HouseholdsState != settings.HouseholdsReady || len(st.Households) != 0 {
		t.Fatalf("empty server status = (state=%q, households=%+v), want (ready, [])", st.HouseholdsState, st.Households)
	}
	if !st.Empty {
		t.Fatal("fresh rig expected Empty == true")
	}

	// Failed lookup reports HouseholdsFailed.
	srv.failBlob.Store(true)
	rig2 := newRealDeviceRig(t, srv, "dev-hs-fail", true)
	if err := rig2.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := rig2.syncer.SignIn(ctx, settings.SignInDraft{Name: "hsuser", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := rig2.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st, err = rig2.syncer.SyncStatus(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if st.HouseholdsState == settings.HouseholdsFailed {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if st.HouseholdsState != settings.HouseholdsFailed {
		t.Fatalf("failed lookup HouseholdsState = %q, want failed", st.HouseholdsState)
	}
}

func TestSampleJoinReportsNoDroppedChangesOrReplacedCopy(t *testing.T) {
	ctx := t.Context()
	srv := newRealSyncServer(t, true)

	devA := newRealDeviceRig(t, srv, "dev-a-sample-clean", true)
	putTestAccount(t, devA.app, "acc-real", "Household Checking", 100000, "USD")
	if err := devA.app.PutTransaction(domain.Transaction{
		ID:        "tx-real-1",
		AccountID: "acc-real",
		Payee:     "Real Grocery",
		Desc:      "Groceries",
		Date:      time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
		Amount:    money.New(-4200, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "cleansample", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.StartSync(ctx, ""); err != nil {
		t.Fatalf("devA StartSync: %v", err)
	}

	devB := newRealDeviceRig(t, srv, "dev-b-sample-clean", true)
	loadSampleOnRig(t, devB, "Sample Household", "Sample Checking")
	if err := devB.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: "cleansample", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	there := waitServerHouseholds(t, ctx, devB)
	if len(there) != 1 {
		t.Fatalf("expected 1 household on server, got %+v", there)
	}

	if err := devB.syncer.StartSync(ctx, there[0].ID); err != nil {
		t.Fatalf("devB StartSync join: %v", err)
	}

	st, err := devB.syncer.SyncStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Replaced != 0 || len(st.ReplacedNames) != 0 || st.Arrived != 0 {
		t.Fatalf("after untouched sample join: Replaced=%d ReplacedNames=%+v Arrived=%d, want all zero",
			st.Replaced, st.ReplacedNames, st.Arrived)
	}
	safety, err := devB.dev.Safety(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(safety.Copies) != 0 {
		t.Fatalf("after untouched sample join: Safety.Copies=%+v, want none", safety.Copies)
	}
}
