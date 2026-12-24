// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/keyring"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
)

func testKeyringBlob(t *testing.T, deviceID string) (*keyring.WorkspaceKey, []byte) {
	t.Helper()
	wk, err := keyring.NewWorkspaceKey()
	if err != nil {
		t.Fatal(err)
	}
	kr, err := keyring.NewKeyring(wk)
	if err != nil {
		t.Fatal(err)
	}
	if err := kr.AddDeviceWrap(wk, deviceID, keyring.AESGCMWrapper{Key: bytes.Repeat([]byte{0x55}, keyring.KeySize)}); err != nil {
		t.Fatal(err)
	}
	blob, err := kr.Marshal(wk)
	if err != nil {
		t.Fatal(err)
	}
	return wk, blob
}

func TestKeyringCASAndReadableRefusal(t *testing.T) {
	cfg := Config{Token: "keyring-cas-token"}
	_, srv, _, _ := newWireTestServer(t, cfg)
	client := syncrpc.NewClient(srv.URL, func() string { return cfg.Token })
	ctx := context.Background()

	// Create workspace first so requireLiveWorkspace passes.
	if _, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws-kr",
		Changes:   []backendrpc.BlobChange{{ChangeID: "seed", DeviceID: "d1", Blob: sealedBlob(t, "s")}},
	}); err != nil {
		t.Fatal(err)
	}

	wk1, blob1 := testKeyringBlob(t, "dev-a")
	defer wk1.Destroy()
	wk2, blob2 := testKeyringBlob(t, "dev-b")
	defer wk2.Destroy()

	// Readable / malformed keyring blobs refused and not stored.
	for name, bad := range map[string][]byte{
		"empty":        nil,
		"plain text":   []byte("my secret passcode"),
		"plain json":   []byte(`{"passcode":"123456"}`),
		"cryptobox":    sealedBlob(t, "not-a-keyring"),
		"extra field":  []byte(strings.TrimSuffix(string(blob1), "}") + `,"leak":"Joint Checking"}`),
		"trailing txt": append(append([]byte(nil), blob1...), 'x'),
	} {
		if _, err := client.PutKeyring(ctx, backendrpc.PutKeyringRequest{
			Workspace: "ws-kr", ExpectedVersion: 0, Blob: bad,
		}); !errors.Is(err, syncrpc.ErrUnsealedData) {
			t.Errorf("%s: PutKeyring err = %v, want ErrUnsealedData", name, err)
		}
	}
	gotEmpty, err := client.GetKeyring(ctx, backendrpc.GetKeyringRequest{Workspace: "ws-kr"})
	if err != nil || gotEmpty.Found {
		t.Fatalf("refused keyring leaked into store: %+v err=%v", gotEmpty, err)
	}

	// First CAS succeeds (version 0 -> 1).
	put1, err := client.PutKeyring(ctx, backendrpc.PutKeyringRequest{
		Workspace: "ws-kr", ExpectedVersion: 0, Blob: blob1,
	})
	if err != nil || !put1.Updated || put1.Version != 1 {
		t.Fatalf("first PutKeyring = %+v err=%v, want version=1 updated=true", put1, err)
	}
	// Stale CAS fails without overwriting (expected 0 while current is 1).
	stale, err := client.PutKeyring(ctx, backendrpc.PutKeyringRequest{
		Workspace: "ws-kr", ExpectedVersion: 0, Blob: blob2,
	})
	if err != nil || stale.Updated || stale.Version != 1 {
		t.Fatalf("stale PutKeyring = %+v err=%v, want version=1 updated=false", stale, err)
	}
	got1, err := client.GetKeyring(ctx, backendrpc.GetKeyringRequest{Workspace: "ws-kr"})
	if err != nil || !got1.Found || got1.Version != 1 || !bytes.Equal(got1.Blob, blob1) {
		t.Fatalf("GetKeyring after stale CAS = found:%v v:%d err:%v", got1.Found, got1.Version, err)
	}
	// Advancing CAS succeeds (version 1 -> 2).
	put2, err := client.PutKeyring(ctx, backendrpc.PutKeyringRequest{
		Workspace: "ws-kr", ExpectedVersion: 1, Blob: blob2,
	})
	if err != nil || !put2.Updated || put2.Version != 2 {
		t.Fatalf("second PutKeyring = %+v err=%v, want version=2 updated=true", put2, err)
	}
}

func TestPairingEndToEndRulesAndReadableRefusal(t *testing.T) {
	cfg := Config{
		Token:                   "pair-e2e-token",
		BlobSyncPairingMaxBytes: 4096,
		BlobSyncRatePerSecond:   100,
		BlobSyncRateBurst:       100,
	}
	_, srv, st, _ := newWireTestServer(t, cfg)
	client := syncrpc.NewClient(srv.URL, func() string { return cfg.Token })
	ctx := context.Background()

	// Seed workspace and keyring for Device A.
	if _, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws-pair",
		Changes:   []backendrpc.BlobChange{{ChangeID: "seed", DeviceID: "dev-a", Blob: sealedBlob(t, "x")}},
	}); err != nil {
		t.Fatal(err)
	}
	wkA, krBlob := testKeyringBlob(t, "dev-a")
	defer wkA.Destroy()
	if _, err := client.PutKeyring(ctx, backendrpc.PutKeyringRequest{
		Workspace: "ws-pair", ExpectedVersion: 0, Blob: krBlob,
	}); err != nil {
		t.Fatal(err)
	}

	// Readable / malformed pairing payloads refused and not stored.
	for name, bad := range map[string][]byte{
		"empty":      nil,
		"plain text": []byte("hello secret"),
		"plain json": []byte(`{"key":"raw-key"}`),
		"extra json": []byte(strings.TrimSuffix(string(sealedBlob(t, "p")), "}") + `,"extra":"x"}`),
	} {
		if _, err := client.CreatePairing(ctx, backendrpc.CreatePairingRequest{Blob: bad}); !errors.Is(err, syncrpc.ErrUnsealedData) {
			t.Errorf("%s: CreatePairing err = %v, want ErrUnsealedData", name, err)
		}
	}
	var count int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM pairing_relay`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("refused pairing payloads stored %d rows", count)
	}

	// End-to-end cryptographic pairing between Device A and Device B relayed over Wire.
	scope := keyring.Scope{ServerID: "srv-1", AccountID: "acct-1"}
	info := keyring.PairingInfo(scope, "ws-pair")
	reqB, err := keyring.NewPairingRequest()
	if err != nil {
		t.Fatal(err)
	}
	respA, err := keyring.NewPairingChallenge(reqB.Commitment(), info)
	if err != nil {
		t.Fatal(err)
	}
	revealB, sessB, err := reqB.Reveal(respA.Challenge(), info)
	if err != nil {
		t.Fatal(err)
	}
	sessA, err := respA.Finish(revealB)
	if err != nil {
		t.Fatal(err)
	}
	if err := sessA.Confirm(sessB.ConfirmationCode()); err != nil {
		t.Fatal(err)
	}
	if err := sessB.Confirm(sessA.ConfirmationCode()); err != nil {
		t.Fatal(err)
	}
	enc, ct, tag, err := keyring.SealWorkspaceKeyForDevice(sessA, wkA, krBlob, 1)
	if err != nil {
		t.Fatal(err)
	}
	transferEnv := sealedBlob(t, "wrapped-transfer")
	created, err := client.CreatePairing(ctx, backendrpc.CreatePairingRequest{Blob: transferEnv, TTLSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	if len(created.ID) != 48 {
		t.Fatalf("server-generated pairing id len = %d, want 48 hex chars", len(created.ID))
	}
	// Device B claims the relay once (succeeds), then fetches the keyring and opens WDK.
	claimed, err := client.ClaimPairing(ctx, backendrpc.ClaimPairingRequest{ID: created.ID})
	if err != nil || !claimed.Found || !bytes.Equal(claimed.Blob, transferEnv) {
		t.Fatalf("ClaimPairing = found:%v err:%v", claimed.Found, err)
	}
	fetchedKR, err := client.GetKeyring(ctx, backendrpc.GetKeyringRequest{Workspace: "ws-pair"})
	if err != nil || !fetchedKR.Found {
		t.Fatalf("GetKeyring on Device B = %+v err=%v", fetchedKR, err)
	}
	wkB, err := keyring.OpenWorkspaceKeyOnDevice(sessB, enc, ct, tag, fetchedKR.Blob, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer wkB.Destroy()
	if !bytes.Equal(wkA.Material(), wkB.Material()) {
		t.Fatal("paired device B opened a different workspace key")
	}

	// Single-use: second claim returns constant Found=false with no error.
	replayed, err := client.ClaimPairing(ctx, backendrpc.ClaimPairingRequest{ID: created.ID})
	if err != nil || replayed.Found {
		t.Fatalf("replayed ClaimPairing = %+v err=%v, want Found=false nil", replayed, err)
	}
	// Missing id returns the same constant Found=false answer.
	missing, err := client.ClaimPairing(ctx, backendrpc.ClaimPairingRequest{ID: "nonexistent-id"})
	if err != nil || missing.Found {
		t.Fatalf("missing ClaimPairing = %+v err=%v, want Found=false nil", missing, err)
	}
	// Expired pairing returns the same constant Found=false answer.
	expCreated, err := client.CreatePairing(ctx, backendrpc.CreatePairingRequest{Blob: transferEnv, TTLSeconds: 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`UPDATE pairing_relay SET expires_at=? WHERE id=?`, formatSortableTime(time.Now().Add(-time.Minute)), expCreated.ID); err != nil {
		t.Fatal(err)
	}
	expired, err := client.ClaimPairing(ctx, backendrpc.ClaimPairingRequest{ID: expCreated.ID})
	if err != nil || expired.Found {
		t.Fatalf("expired ClaimPairing = %+v err=%v, want Found=false nil", expired, err)
	}
	// TTL over 600s is clamped to 300s (never exceeds 600s).
	clamped, err := client.CreatePairing(ctx, backendrpc.CreatePairingRequest{Blob: transferEnv, TTLSeconds: 99999})
	if err != nil {
		t.Fatal(err)
	}
	expTime, err := time.Parse(blobSyncTimeFormat, clamped.ExpiresAt)
	if err != nil {
		t.Fatal(err)
	}
	if until := time.Until(expTime); until > 305*time.Second || until < 280*time.Second {
		t.Fatalf("clamped TTL = %v, want ~300s", until)
	}

	// Concurrent claims: exactly one succeeds.
	raceCreated, err := client.CreatePairing(ctx, backendrpc.CreatePairingRequest{Blob: transferEnv, TTLSeconds: 60})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var wonMu sync.Mutex
	won := 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, err := client.ClaimPairing(ctx, backendrpc.ClaimPairingRequest{ID: raceCreated.ID})
			if err == nil && r.Found {
				wonMu.Lock()
				won++
				wonMu.Unlock()
			}
		}()
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("concurrent ClaimPairing winners = %d, want exactly 1", won)
	}
}

func TestPairingAttemptRateLimitAndDeleteWorkspaceNotifiesWatcher(t *testing.T) {
	cfg := Config{
		Token:                 "rate-delete-token",
		BlobSyncRatePerSecond: 1,
		BlobSyncRateBurst:     3,
	}
	frame, srv, _, _ := newWireTestServer(t, cfg)
	client := syncrpc.NewClient(srv.URL, func() string { return cfg.Token })
	ctx := context.Background()

	// Seed + open watcher on ws-del, then delete workspace -> watcher ends with ErrPreconditionFailed.
	if _, err := client.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws-del",
		Changes:   []backendrpc.BlobChange{{ChangeID: "c1", DeviceID: "d1", Blob: sealedBlob(t, "x")}},
	}); err != nil {
		t.Fatal(err)
	}
	watchDone := make(chan error, 1)
	go func() { watchDone <- client.Watch(ctx, backendrpc.WatchRequest{Workspace: "ws-del"}, nil) }()
	waitForWatcherCount(t, frame.blobs, authUserFromToken(cfg.Token).ID, 1)

	delResp, err := client.DeleteWorkspace(ctx, backendrpc.BlobSyncDeleteWorkspaceRequest{Workspace: "ws-del"})
	if err != nil || !delResp.Deleted {
		t.Fatalf("DeleteWorkspace = %+v err=%v", delResp, err)
	}
	select {
	case err := <-watchDone:
		if !errors.Is(err, syncrpc.ErrPreconditionFailed) {
			t.Fatalf("Watch after DeleteWorkspace err = %v, want ErrPreconditionFailed", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Watch did not stop after DeleteWorkspace")
	}

	// Fourth immediate call (ClaimPairing attempt) hits rate limit (burst=3).
	if _, err := client.ClaimPairing(ctx, backendrpc.ClaimPairingRequest{ID: "guess-1"}); !errors.Is(err, syncrpc.ErrRateLimited) {
		t.Fatalf("rate-limited ClaimPairing err = %v, want ErrRateLimited", err)
	}
}

func TestNewCallsAuthMatrixLimitsOriginsAndLogs(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	logger := slog.New(slog.NewTextHandler(syncWriter{mu: &mu, w: &buf}, &slog.HandlerOptions{Level: slog.LevelDebug}))
	now := time.Now().UTC()
	cfg := Config{
		Billing:    true,
		SessionKey: "0123456789abcdef0123456789abcdef",
		AppOrigin:  "https://app.example.test",
		Logger:     logger,
	}
	_, srv, st, _ := newWireTestServer(t, cfg)
	for _, u := range []User{
		{ID: "k-active", Provider: "test", Subject: "active", CreatedAt: now},
		{ID: "k-viewer", Provider: "test", Subject: "viewer", CreatedAt: now},
		{ID: "k-unpaid", Provider: "test", Subject: "unpaid", CreatedAt: now},
	} {
		if err := st.UpsertUser(u); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"k-active", "k-viewer"} {
		if err := st.PutSubscription(Subscription{
			UserID: id, Provider: "stripe", ProviderCustomer: "c-" + id,
			ProviderSubscription: "s-" + id, Plan: "cloud", Status: "active",
			CurrentPeriodEnd: now.Add(time.Hour), UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SetUserRole("k-viewer", RoleViewer); err != nil {
		t.Fatal(err)
	}

	wk, krBlob := testKeyringBlob(t, "dev-auth")
	defer wk.Destroy()
	activeTok := mintTestSession(t, cfg, "k-active", time.Minute)
	activeClient := syncrpc.NewClient(srv.URL, func() string { return activeTok })
	ctx := context.Background()
	if _, err := activeClient.AppendChanges(ctx, backendrpc.AppendChangesRequest{
		Workspace: "ws-auth",
		Changes:   []backendrpc.BlobChange{{ChangeID: "seed", DeviceID: "d", Blob: sealedBlob(t, "s")}},
	}); err != nil {
		t.Fatal(err)
	}
	// Seed a pairing for k-active to verify cross-tenant ClaimPairing gets constant Found=false.
	pairEnv := sealedBlob(t, "SENSITIVE_PAIR_MARKER_7731")
	pCreated, err := activeClient.CreatePairing(ctx, backendrpc.CreatePairingRequest{ID: "pair-auth-id-made-by-a-client", Blob: pairEnv})
	if err != nil {
		t.Fatal(err)
	}

	callAll := func(tok string) [6]error {
		c := syncrpc.NewClient(srv.URL, func() string { return tok })
		wCtx, wCancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
		defer wCancel()
		e0 := c.Watch(wCtx, backendrpc.WatchRequest{Workspace: "ws-auth"}, nil)
		_, e1 := c.GetKeyring(ctx, backendrpc.GetKeyringRequest{Workspace: "ws-auth"})
		_, e2 := c.PutKeyring(ctx, backendrpc.PutKeyringRequest{Workspace: "ws-auth", ExpectedVersion: 0, Blob: krBlob})
		_, e3 := c.DeleteWorkspace(ctx, backendrpc.BlobSyncDeleteWorkspaceRequest{Workspace: "ws-auth"})
		_, e4 := c.CreatePairing(ctx, backendrpc.CreatePairingRequest{Blob: pairEnv})
		_, e5 := c.ClaimPairing(ctx, backendrpc.ClaimPairingRequest{ID: pCreated.ID})
		return [6]error{e0, e1, e2, e3, e4, e5}
	}
	names := [6]string{"Watch", "GetKeyring", "PutKeyring", "DeleteWorkspace", "CreatePairing", "ClaimPairing"}
	cases := []struct {
		name  string
		token string
		want  [6]error
	}{
		{"unauthenticated", "", [6]error{syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated, syncrpc.ErrUnauthenticated}},
		{"not entitled", mintTestSession(t, cfg, "k-unpaid", time.Minute), [6]error{syncrpc.ErrForbidden, syncrpc.ErrForbidden, syncrpc.ErrForbidden, syncrpc.ErrForbidden, syncrpc.ErrForbidden, syncrpc.ErrForbidden}},
		// Viewer is read-only for workspace writes/delete; GetKeyring returns NotFound (no workspace row for viewer).
		// Note: CreatePairing/ClaimPairing are currently allowed for viewer (reported in security observations).
		{"viewer", mintTestSession(t, cfg, "k-viewer", time.Minute), [6]error{context.DeadlineExceeded, syncrpc.ErrNotFound, syncrpc.ErrForbidden, syncrpc.ErrForbidden, nil, nil}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := callAll(tc.token)
			for i := range 6 {
				if tc.want[i] == nil {
					if got[i] != nil {
						t.Errorf("%s err = %v, want nil", names[i], got[i])
					}
					continue
				}
				if !errors.Is(got[i], tc.want[i]) {
					t.Errorf("%s err = %v, want errors.Is(%v)", names[i], got[i], tc.want[i])
				}
			}
		})
	}

	// Oversized id (>200 bytes) rejected with invalid_argument on every new call.
	longID := strings.Repeat("x", maxNameBytes+1)
	for _, check := range []struct {
		name string
		err  error
	}{
		{"Watch", activeClient.Watch(ctx, backendrpc.WatchRequest{Workspace: longID}, nil)},
		{"GetKeyring", func() error {
			_, e := activeClient.GetKeyring(ctx, backendrpc.GetKeyringRequest{Workspace: longID})
			return e
		}()},
		{"PutKeyring", func() error {
			_, e := activeClient.PutKeyring(ctx, backendrpc.PutKeyringRequest{Workspace: longID, Blob: krBlob})
			return e
		}()},
		{"DeleteWorkspace", func() error {
			_, e := activeClient.DeleteWorkspace(ctx, backendrpc.BlobSyncDeleteWorkspaceRequest{Workspace: longID})
			return e
		}()},
		{"CreatePairing", func() error {
			_, e := activeClient.CreatePairing(ctx, backendrpc.CreatePairingRequest{ID: longID, Blob: pairEnv})
			return e
		}()},
		{"ClaimPairing", func() error {
			_, e := activeClient.ClaimPairing(ctx, backendrpc.ClaimPairingRequest{ID: longID})
			return e
		}()},
	} {
		if check.err == nil || !strings.Contains(check.err.Error(), "invalid_argument") {
			t.Errorf("%s oversized id err = %v, want invalid_argument", check.name, check.err)
		}
	}

	// Foreign origin rejected on a new call.
	foreignReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/_fw/rpc/"+syncrpc.ProcGetKeyring, strings.NewReader(`{"workspace":"ws-auth"}`))
	foreignReq.Header.Set("Content-Type", "application/json")
	foreignReq.Header.Set("Origin", "https://evil.example.test")
	foreignResp, err := http.DefaultClient.Do(foreignReq)
	if err != nil {
		t.Fatal(err)
	}
	foreignResp.Body.Close()
	if foreignResp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin GetKeyring status = %d, want 403", foreignResp.StatusCode)
	}

	// Logs must omit bearer token and pairing/keyring blobs.
	mu.Lock()
	logged := buf.String()
	mu.Unlock()
	if strings.Contains(logged, activeTok) {
		t.Fatalf("logs leaked session token:\n%s", logged)
	}
	if strings.Contains(logged, "SENSITIVE_PAIR_MARKER_7731") {
		t.Fatalf("logs leaked pairing blob:\n%s", logged)
	}
	if strings.Contains(logged, "dev-auth") {
		t.Fatalf("logs leaked keyring content:\n%s", logged)
	}
}

// TestPairingIDsAndWaitingPairingsAreBounded keeps ids from being guessed, and
// one account from filling the relay.
func TestPairingIDsAndWaitingPairingsAreBounded(t *testing.T) {
	cfg := Config{Token: "pair-bounds-token"}
	_, srv, _, _ := newWireTestServer(t, cfg)
	client := syncrpc.NewClient(srv.URL, func() string { return cfg.Token })
	ctx := context.Background()
	env := sealedBlob(t, "pair")
	for _, id := range []string{"1", strings.Repeat("a", minPairingIDBytes-1), strings.Repeat("a", maxNameBytes+1)} {
		if _, err := client.CreatePairing(ctx, backendrpc.CreatePairingRequest{ID: id, Blob: env}); err == nil {
			t.Errorf("an id of %d characters was taken", len(id))
		}
	}
	first := strings.Repeat("a", minPairingIDBytes)
	if _, err := client.CreatePairing(ctx, backendrpc.CreatePairingRequest{ID: first, Blob: env}); err != nil {
		t.Fatal(err)
	}
	for range maxWaitingPairings - 1 {
		if _, err := client.CreatePairing(ctx, backendrpc.CreatePairingRequest{Blob: env}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := client.CreatePairing(ctx, backendrpc.CreatePairingRequest{Blob: env}); !errors.Is(err, syncrpc.ErrRateLimited) {
		t.Fatalf("one more than %d: err = %v, want ErrRateLimited", maxWaitingPairings, err)
	}
	if got, err := client.ClaimPairing(ctx, backendrpc.ClaimPairingRequest{ID: first}); err != nil || !got.Found {
		t.Fatalf("claim: found = %v, err = %v", got.Found, err)
	}
	if _, err := client.CreatePairing(ctx, backendrpc.CreatePairingRequest{Blob: env}); err != nil {
		t.Fatalf("after one was claimed: %v", err)
	}
}
