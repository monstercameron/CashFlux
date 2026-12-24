// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/server"
	"github.com/monstercameron/CashFlux/internal/serverlink"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) Bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf.Bytes()...)
}

// TestWireSyncLeaksNoReadableData creates a household, account, and payment with
// unique secret words, syncs two devices over real Wire, and searches the server
// database file, WAL, blob folder, and debug log for those words: none may appear.
func TestWireSyncLeaksNoReadableData(t *testing.T) {
	const (
		houseWord = "KESTRELHOUSE8412"
		acctWord  = "OSPREYACCT5539"
		payWord   = "FALCONPAY9127"
	)

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "server.db")
	dataDir := filepath.Join(dir, "data")
	st, err := server.OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var logBuf lockedBuffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cfg := server.Config{
		AuthMode:         "token",
		Token:            "leak-test-token",
		SessionKey:       "real-websync-leak-test-session-key",
		RegistrationOpen: true,
		AppOrigin:        "*",
		DataDir:          dataDir,
		Logger:           logger,
	}
	frame, handler, err := server.NewServer(cfg, st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = frame.Shutdown(context.Background()) })

	secure := httptest.NewTLSServer(handler)
	t.Cleanup(secure.Close)
	srv := &realSyncServer{
		t:      t,
		store:  st,
		secure: secure,
		calls: &realGRPCaller{
			endpoint: secure.URL,
			wire: serverlink.Wire(serverlink.WithTransport(originRT{
				page: "https://app.example",
				next: secure.Client().Transport,
			})),
		},
	}

	ctx := t.Context()
	devA := newRealDeviceRig(t, srv, "dev-leak-a", true)
	renameActiveBook(t, devA, houseWord)
	putTestAccount(t, devA.app, "acc-leak", acctWord, 12345, "USD")
	if err := devA.app.PutTransaction(domain.Transaction{
		ID:        "tx-leak",
		AccountID: "acc-leak",
		Date:      time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		Desc:      payWord,
		Payee:     payWord,
		Amount:    money.New(-4200, "USD"),
	}); err != nil {
		t.Fatal(err)
	}
	devA.keeper.Committed(ctx, kernel.Receipt{Command: "transaction.put"})
	if err := devA.keeper.Save(ctx); err != nil {
		t.Fatal(err)
	}

	if err := devA.syncer.FindServer(ctx, secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "blinduser", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.StartSync(ctx, ""); err != nil {
		t.Fatal(err)
	}

	// Device B (with default local name "Household") sees the opened household name
	// and joining must NOT overwrite the server's label.
	devB := newRealDeviceRig(t, srv, "dev-leak-b", true)
	if err := devB.syncer.FindServer(ctx, secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: "blinduser", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	households := waitServerHouseholds(t, ctx, devB)
	if len(households) != 1 || households[0].Name != houseWord {
		t.Fatalf("devB households = %+v, want opened name %q", households, houseWord)
	}
	if err := devB.syncer.StartSync(ctx, households[0].ID); err != nil {
		t.Fatal(err)
	}
	user, _, ok, err := st.GetLocalUserByUsername("blinduser")
	if err != nil || !ok {
		t.Fatalf("GetLocalUserByUsername(blinduser): ok=%v err=%v", ok, err)
	}
	wsAfterJoin, ok, err := st.GetWorkspace(user.ID, households[0].ID)
	if err != nil || !ok {
		t.Fatalf("GetWorkspace after join: ok=%v err=%v", ok, err)
	}
	plainAfterJoin, err := (realBoxCipher{}).Open(wsAfterJoin.Label, realPasscode)
	if err != nil || !bytes.Contains(plainAfterJoin, []byte(houseWord)) {
		t.Fatalf("joining device B overwrote server label with %q (err=%v)", plainAfterJoin, err)
	}

	// A third device with a different passcode sees neutral empty name (page shows "Household").
	devC := newRealDeviceRig(t, srv, "dev-leak-c", true)
	if err := devC.lck.SetPasscode(ctx, settings.PasscodeDraft{Old: realPasscode, New: "other passcode 99"}); err != nil {
		t.Fatal(err)
	}
	if err := devC.syncer.FindServer(ctx, secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devC.syncer.SignIn(ctx, settings.SignInDraft{Name: "blinduser", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := devC.syncer.Unlock(ctx, "other passcode 99"); err != nil {
		t.Fatal(err)
	}
	wrongList := waitServerHouseholds(t, ctx, devC)
	if len(wrongList) != 1 || wrongList[0].Name != "" {
		t.Fatalf("devC (wrong passcode) households = %+v, want empty neutral name", wrongList)
	}

	// Rename household on Device A and sync: new sealed label must also stay blind.
	const renamedWord = "MERLINRENAME7731"
	renameActiveBook(t, devA, renamedWord)
	if err := devA.syncer.SyncNow(ctx); err != nil {
		t.Fatal(err)
	}

	secrets := [][]byte{[]byte(houseWord), []byte(renamedWord), []byte(acctWord), []byte(payWord)}
	// Search DB file and WAL file.
	for _, path := range []string{dbPath, dbPath + "-wal"} {
		data, err := os.ReadFile(path)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			t.Fatal(err)
		}
		for _, w := range secrets {
			if bytes.Contains(data, w) {
				t.Errorf("secret word %q found in %s", w, filepath.Base(path))
			}
		}
	}
	// Search blob folder if present.
	if _, err := os.Stat(dataDir); err == nil {
		_ = filepath.WalkDir(dataDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			for _, w := range secrets {
				if bytes.Contains(data, w) {
					t.Errorf("secret word %q found in blob %s", w, path)
				}
			}
			return nil
		})
	}
	// Search captured debug log.
	logs := logBuf.Bytes()
	for _, w := range secrets {
		if bytes.Contains(logs, w) {
			t.Errorf("secret word %q found in server debug log", w)
		}
	}
}

func renameActiveBook(t *testing.T, rig *realDeviceRig, newName string) {
	t.Helper()
	raw, err := rig.place.Get("cashflux:workspaces")
	if err != nil {
		t.Fatal(err)
	}
	var reg workspace.Registry
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &reg); err != nil {
			t.Fatal(err)
		}
	}
	if len(reg.Workspaces) == 0 {
		reg = workspace.Registry{ActiveID: "default", Workspaces: []workspace.Workspace{{ID: "default", Name: newName}}}
	} else {
		for i := range reg.Workspaces {
			if reg.Workspaces[i].ID == reg.ActiveID {
				reg.Workspaces[i].Name = newName
			}
		}
	}
	out, err := json.Marshal(reg)
	if err != nil {
		t.Fatal(err)
	}
	if err := rig.place.Set(map[string]string{"cashflux:workspaces": string(out)}); err != nil {
		t.Fatal(err)
	}
}
