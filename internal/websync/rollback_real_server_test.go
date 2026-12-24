// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/server"
	"github.com/monstercameron/CashFlux/internal/serverlink"
)

type swapHTTPHandler struct {
	mu sync.RWMutex
	h  http.Handler
}

func (s *swapHTTPHandler) set(next http.Handler) {
	s.mu.Lock()
	s.h = next
	s.mu.Unlock()
}

func (s *swapHTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	h := s.h
	s.mu.RUnlock()
	h.ServeHTTP(w, r)
}

// rollbackRealServer runs the real internal/server SQLite database behind stable
// HTTPS/HTTP URLs so a test can take a real SQLite backup and restore it between syncs.
type rollbackRealServer struct {
	t          *testing.T
	dbPath     string
	backupPath string
	cfg        server.Config
	wire       bool
	mu         sync.Mutex
	store      *server.Store
	frame      *server.Frame
	handler    *swapHTTPHandler
	r2         *r2Server
	callers    []*r2Caller
}

func (rs *rollbackRealServer) buildHandlerLocked(st *server.Store) http.Handler {
	if rs.frame != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = rs.frame.Shutdown(ctx)
		cancel()
		rs.frame = nil
	}
	if rs.wire {
		frame, h, err := server.NewServer(rs.cfg, st)
		if err != nil {
			rs.t.Fatalf("server.NewServer: %v", err)
		}
		rs.frame = frame
		return h
	}
	return server.NewMux(rs.cfg, st)
}

func newRollbackRealServer(t *testing.T, useWire bool) *rollbackRealServer {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "server.db")
	backupPath := filepath.Join(dir, "server-backup.db")
	st, err := server.OpenStore(dbPath)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	cfg := server.Config{
		AuthMode:         "token",
		Token:            "rb-static-token",
		SessionKey:       "rb-websync-test-session-key",
		RegistrationOpen: true,
		AppOrigin:        "*",
		DataDir:          filepath.Join(dir, "data"),
	}
	rs := &rollbackRealServer{
		t:          t,
		dbPath:     dbPath,
		backupPath: backupPath,
		cfg:        cfg,
		wire:       useWire,
		store:      st,
	}
	h := &swapHTTPHandler{h: rs.buildHandlerLocked(st)}
	secure := httptest.NewUnstartedServer(h)
	secure.StartTLS()
	plain := httptest.NewServer(h)
	rs.handler = h
	rs.r2 = &r2Server{store: st, secure: secure, plain: plain, wire: useWire}
	t.Cleanup(func() {
		secure.Close()
		plain.Close()
		rs.mu.Lock()
		if rs.frame != nil {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = rs.frame.Shutdown(ctx)
			cancel()
			rs.frame = nil
		}
		if rs.store != nil {
			_ = rs.store.Close()
			rs.store = nil
		}
		rs.mu.Unlock()
	})
	return rs
}

func (rs *rollbackRealServer) track(d *r2Device) *r2Device {
	rs.mu.Lock()
	rs.callers = append(rs.callers, d.caller)
	rs.mu.Unlock()
	return d
}

func (rs *rollbackRealServer) closeCallersLocked() {
	for _, c := range rs.callers {
		c.close()
	}
}

func (rs *rollbackRealServer) takeBackup() {
	rs.t.Helper()
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.closeCallersLocked()
	if err := rs.store.Close(); err != nil {
		rs.t.Fatalf("close store for backup: %v", err)
	}
	data, err := os.ReadFile(rs.dbPath)
	if err != nil {
		rs.t.Fatalf("read server.db for backup: %v", err)
	}
	if err := os.WriteFile(rs.backupPath, data, 0o600); err != nil {
		rs.t.Fatalf("write backup db: %v", err)
	}
	st, err := server.OpenStore(rs.dbPath)
	if err != nil {
		rs.t.Fatalf("reopen store after backup: %v", err)
	}
	rs.store = st
	rs.r2.store = st
	rs.handler.set(rs.buildHandlerLocked(st))
}

func (rs *rollbackRealServer) restoreBackup() {
	rs.t.Helper()
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.closeCallersLocked()
	if err := rs.store.Close(); err != nil {
		rs.t.Fatalf("close store before restore: %v", err)
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(rs.dbPath + suffix)
	}
	data, err := os.ReadFile(rs.backupPath)
	if err != nil {
		rs.t.Fatalf("read backup db: %v", err)
	}
	if err := os.WriteFile(rs.dbPath, data, 0o600); err != nil {
		rs.t.Fatalf("restore server.db: %v", err)
	}
	st, err := server.OpenStore(rs.dbPath)
	if err != nil {
		rs.t.Fatalf("reopen restored store: %v", err)
	}
	rs.store = st
	rs.r2.store = st
	rs.handler.set(rs.buildHandlerLocked(st))
}

func (rs *rollbackRealServer) ageChangeLogAndCount(cutoff string, maxSeq int64) int {
	rs.t.Helper()
	rs.mu.Lock()
	defer rs.mu.Unlock()
	rs.closeCallersLocked()
	if err := rs.store.Close(); err != nil {
		rs.t.Fatalf("close store to age change_log: %v", err)
	}
	db, err := sql.Open("sqlite3", rs.dbPath)
	if err != nil {
		rs.t.Fatalf("open sqlite3 to age change_log: %v", err)
	}
	if _, err := db.Exec(`UPDATE change_log SET created_at = ?`, cutoff); err != nil {
		_ = db.Close()
		rs.t.Fatalf("age change_log: %v", err)
	}
	var count int
	if maxSeq > 0 {
		if err := db.QueryRow(`SELECT COUNT(*) FROM change_log WHERE seq <= ?`, maxSeq).Scan(&count); err != nil {
			_ = db.Close()
			rs.t.Fatalf("count change_log: %v", err)
		}
	}
	if err := db.Close(); err != nil {
		rs.t.Fatalf("close sqlite3 after aging change_log: %v", err)
	}
	st, err := server.OpenStore(rs.dbPath)
	if err != nil {
		rs.t.Fatalf("reopen store after aging change_log: %v", err)
	}
	rs.store = st
	rs.r2.store = st
	rs.handler.set(rs.buildHandlerLocked(st))
	return count
}

// TestRealServerBackupRollbackReconcilesWithoutLoss proves #752 end-to-end against the real
// internal/server SQLite database across all four scenarios under -race:
//   - server restored from an older backup without waiting local changes;
//   - server restored with waiting local changes AND another device writing to the restored server;
//   - window closed between noticing the rollback and resolving it;
//   - a brand-new device joining afterwards and converging with every record from both sides.
func TestRealServerBackupRollbackReconcilesWithoutLoss(t *testing.T) {
	forBothWays(t, testRealServerBackupRollbackReconcilesWithoutLoss)
}

func testRealServerBackupRollbackReconcilesWithoutLoss(t *testing.T, useWire bool) {
	t.Run("without waiting changes, new device joining afterwards gets post-backup data", func(t *testing.T) {
		r2WithTimeout(t, 20*time.Second, func(ctx context.Context) {
			srv := newRollbackRealServer(t, useWire)

			devA := srv.track(bootR2Device(t, ctx, srv.r2, "rb1-a", r2BootOpts{setPasscode: true}))
			if err := devA.app.PutAccount(edgeAccount("acc-base", "Base", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv.r2, "rb-user-1", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := srv.track(bootR2Device(t, ctx, srv.r2, "rb1-b", r2BootOpts{setPasscode: true}))
			devB.signInAndStart(ctx, srv.r2, "rb-user-1", false, wsID)

			// Take real SQLite backup at seq 1 (acc-base only).
			srv.takeBackup()

			// Advance server to seq 2 (acc-after-backup) and pull on devB.
			if err := devA.app.PutAccount(edgeAccount("acc-after-backup", "After Backup", 41000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devA SyncNow post-backup: %v", err)
			}
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow post-backup: %v", err)
			}
			if got := accountIDsAndBalances(devB.app); got["acc-after-backup"] != 41000 {
				t.Fatalf("devB did not receive acc-after-backup: %v", got)
			}

			// Restore the server database back to the seq 1 backup.
			srv.restoreBackup()

			// Device B (with zero waiting changes) syncs: must notice the rollback and
			// enter SyncConflict rather than reporting SyncDone or silently overwriting server.
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow after server rollback: %v", err)
			}
			stB, err := devB.syncer.SyncStatus(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if stB.State != settings.SyncConflict {
				t.Fatalf("devB state after server rollback = %q, want SyncConflict (must not say up to date)", stB.State)
			}

			// Server must still hold only acc-base before person resolves.
			probe := srv.track(bootR2Device(t, ctx, srv.r2, "rb1-probe", r2BootOpts{setPasscode: true}))
			probe.signInAndStart(ctx, srv.r2, "rb-user-1", false, wsID)
			if got := accountIDsAndBalances(probe.app); got["acc-after-backup"] != 0 {
				t.Fatalf("server was overwritten before user resolved rollback conflict: %v", got)
			}
			probe.syncer.Close()

			// Person combines copies on devB: server receives acc-after-backup again.
			conflict, err := devB.syncer.Conflict(ctx)
			if err != nil || conflict.ID == "" {
				t.Fatalf("Conflict() = (%+v, %v), want active rollback conflict", conflict, err)
			}
			if err := devB.syncer.Resolve(ctx, conflict.ID, settings.ResolveCombine); err != nil {
				t.Fatalf("devB ResolveCombine: %v", err)
			}

			// Brand-new Device C joins afterwards and receives both acc-base and acc-after-backup.
			devC := srv.track(bootR2Device(t, ctx, srv.r2, "rb1-c", r2BootOpts{setPasscode: true}))
			devC.signInAndStart(ctx, srv.r2, "rb-user-1", false, wsID)
			gotB := accountIDsAndBalances(devB.app)
			gotC := accountIDsAndBalances(devC.app)
			if !maps.Equal(gotB, gotC) || gotC["acc-base"] != 10000 || gotC["acc-after-backup"] != 41000 {
				t.Fatalf("new device C did not converge after rollback recovery: devB=%v devC=%v", gotB, gotC)
			}
		})
	})

	t.Run("with waiting changes and restored-server edit, nothing is lost on either side", func(t *testing.T) {
		r2WithTimeout(t, 20*time.Second, func(ctx context.Context) {
			srv := newRollbackRealServer(t, useWire)

			devA := srv.track(bootR2Device(t, ctx, srv.r2, "rb2-a", r2BootOpts{setPasscode: true}))
			if err := devA.app.PutAccount(edgeAccount("acc-base", "Base", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv.r2, "rb-user-2", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := srv.track(bootR2Device(t, ctx, srv.r2, "rb2-b", r2BootOpts{setPasscode: true}))
			devB.signInAndStart(ctx, srv.r2, "rb-user-2", false, wsID)

			// Take backup at seq 1.
			srv.takeBackup()

			// Advance to seq 3 (two synced post-backup changes) so even after another device
			// writes seq 2 to the restored server, server head (2) < devB AppliedSeq (3).
			for _, item := range []struct {
				id   string
				name string
				amt  int64
			}{
				{"acc-post-1", "Post Backup 1", 42000},
				{"acc-post-2", "Post Backup 2", 43000},
			} {
				if err := devA.app.PutAccount(edgeAccount(item.id, item.name, item.amt)); err != nil {
					t.Fatal(err)
				}
				devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
				if err := devA.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				if err := devA.syncer.SyncNow(ctx); err != nil {
					t.Fatalf("devA SyncNow(%s): %v", item.id, err)
				}
			}
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow to seq 3: %v", err)
			}

			// Device B queues an offline waiting edit while at AppliedSeq=3.
			devB.caller.setHook(func(context.Context, string) error { return errors.New("offline") })
			if err := devB.app.PutAccount(edgeAccount("acc-waiting", "Waiting Offline", 44000)); err != nil {
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devB.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}

			// Restore server to seq 1 backup; another device joins the restored server and adds acc-on-restored (seq 2).
			srv.restoreBackup()
			devOther := srv.track(bootR2Device(t, ctx, srv.r2, "rb2-other", r2BootOpts{setPasscode: true}))
			devOther.signInAndStart(ctx, srv.r2, "rb-user-2", false, wsID)
			if err := devOther.app.PutAccount(edgeAccount("acc-on-restored", "Added On Restored Server", 45000)); err != nil {
				t.Fatal(err)
			}
			devOther.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devOther.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			if err := devOther.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devOther SyncNow on restored server: %v", err)
			}

			// Device B comes back online: head (2) < AppliedSeq (3) -> must enter SyncConflict.
			devB.caller.setHook(nil)
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow after rollback+edit: %v", err)
			}
			stB, err := devB.syncer.SyncStatus(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if stB.State != settings.SyncConflict {
				t.Fatalf("devB state = %q, want SyncConflict", stB.State)
			}

			// ResolveCombine must keep ALL five accounts from both sides!
			conflict, err := devB.syncer.Conflict(ctx)
			if err != nil || conflict.ID == "" {
				t.Fatalf("Conflict() = (%+v, %v)", conflict, err)
			}
			if err := devB.syncer.Resolve(ctx, conflict.ID, settings.ResolveCombine); err != nil {
				t.Fatalf("devB ResolveCombine: %v", err)
			}
			if err := devOther.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devOther SyncNow after resolve: %v", err)
			}

			// Brand-new Device C joins afterwards and must also see all five accounts.
			devC := srv.track(bootR2Device(t, ctx, srv.r2, "rb2-c", r2BootOpts{setPasscode: true}))
			devC.signInAndStart(ctx, srv.r2, "rb-user-2", false, wsID)

			want := map[string]int64{
				"acc-base":        10000,
				"acc-post-1":      42000,
				"acc-post-2":      43000,
				"acc-waiting":     44000,
				"acc-on-restored": 45000,
			}
			for label, got := range map[string]map[string]int64{
				"devB":     accountIDsAndBalances(devB.app),
				"devOther": accountIDsAndBalances(devOther.app),
				"devC":     accountIDsAndBalances(devC.app),
			} {
				if !maps.Equal(got, want) {
					t.Fatalf("%s accounts = %v, want %v", label, got, want)
				}
			}
		})
	})

	t.Run("window closed between noticing rollback and resolving still recovers cleanly", func(t *testing.T) {
		r2WithTimeout(t, 20*time.Second, func(ctx context.Context) {
			srv := newRollbackRealServer(t, useWire)

			devA := srv.track(bootR2Device(t, ctx, srv.r2, "rb3-a", r2BootOpts{setPasscode: true}))
			if err := devA.app.PutAccount(edgeAccount("acc-base", "Base", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv.r2, "rb-user-3", true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			diskB := newR2Disk()
			ckB := &r2ConnKeeper{}
			devB := srv.track(bootR2Device(t, ctx, srv.r2, "rb3-b", r2BootOpts{disk: diskB, ck: ckB, setPasscode: true}))
			devB.signInAndStart(ctx, srv.r2, "rb-user-3", false, wsID)
			jarB := devB.jar

			srv.takeBackup()

			if err := devA.app.PutAccount(edgeAccount("acc-post", "Post Backup", 46000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatal(err)
			}
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatal(err)
			}

			// Restore server to backup, notice conflict on devB, then close window before resolving.
			srv.restoreBackup()
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatal(err)
			}
			if st, err := devB.syncer.SyncStatus(ctx); err != nil || st.State != settings.SyncConflict {
				t.Fatalf("devB state before close = (%+v, %v), want SyncConflict", st, err)
			}
			devB.syncer.Close()

			// Reopen fresh Sync on the same diskB: must still show SyncConflict (never SyncDone).
			reopened := srv.track(bootR2Device(t, ctx, srv.r2, "rb3-b", r2BootOpts{disk: diskB, ck: ckB, jar: jarB}))
			if err := reopened.syncer.Unlock(ctx, r2Passcode); err != nil {
				t.Fatalf("reopened Unlock: %v", err)
			}
			if st, err := reopened.syncer.SyncStatus(ctx); err != nil || st.State != settings.SyncConflict {
				t.Fatalf("reopened state = (%+v, %v), want SyncConflict", st, err)
			}
			conflict, err := reopened.syncer.Conflict(ctx)
			if err != nil || conflict.ID == "" {
				t.Fatalf("reopened Conflict() = (%+v, %v)", conflict, err)
			}
			if err := reopened.syncer.Resolve(ctx, conflict.ID, settings.ResolveCombine); err != nil {
				t.Fatalf("reopened ResolveCombine: %v", err)
			}

			// New Device C joins afterwards and sees both acc-base and acc-post.
			devC := srv.track(bootR2Device(t, ctx, srv.r2, "rb3-c", r2BootOpts{setPasscode: true}))
			devC.signInAndStart(ctx, srv.r2, "rb-user-3", false, wsID)
			gotC := accountIDsAndBalances(devC.app)
			if gotC["acc-base"] != 10000 || gotC["acc-post"] != 46000 {
				t.Fatalf("devC accounts after closed-window recovery = %v", gotC)
			}
		})
	})

	t.Run("caught-up and passed restored server when another device writes first", func(t *testing.T) {
		for _, extra := range []struct {
			name   string
			writes int
		}{
			{name: "exact head", writes: 2},
			{name: "past head", writes: 3},
		} {
			t.Run(extra.name, func(t *testing.T) {
				r2WithTimeout(t, 20*time.Second, func(ctx context.Context) {
					srv := newRollbackRealServer(t, useWire)
					userID := "rb-890-" + extra.name

					devA := srv.track(bootR2Device(t, ctx, srv.r2, "rb890-a-"+extra.name, r2BootOpts{setPasscode: true}))
					if err := devA.app.PutAccount(edgeAccount("acc-base", "Base", 10000)); err != nil {
						t.Fatal(err)
					}
					devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
					if err := devA.keeper.Save(ctx); err != nil {
						t.Fatal(err)
					}
					devA.signInAndStart(ctx, srv.r2, userID, true, "")
					wsID := r2ServerWorkspaceID(t, ctx, devA)

					devB := srv.track(bootR2Device(t, ctx, srv.r2, "rb890-b-"+extra.name, r2BootOpts{setPasscode: true}))
					devB.signInAndStart(ctx, srv.r2, userID, false, wsID)

					// Backup at seq 1 (acc-base only).
					srv.takeBackup()

					// Advance both devA and devB to seq 3.
					for _, item := range []struct {
						id   string
						name string
						amt  int64
					}{
						{"acc-post-1", "Post Backup 1", 42000},
						{"acc-post-2", "Post Backup 2", 43000},
					} {
						if err := devA.app.PutAccount(edgeAccount(item.id, item.name, item.amt)); err != nil {
							t.Fatal(err)
						}
						devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
						if err := devA.keeper.Save(ctx); err != nil {
							t.Fatal(err)
						}
						if err := devA.syncer.SyncNow(ctx); err != nil {
							t.Fatalf("devA SyncNow(%s): %v", item.id, err)
						}
					}
					if err := devB.syncer.SyncNow(ctx); err != nil {
						t.Fatalf("devB SyncNow to seq 3: %v", err)
					}

					// Restore server back to seq 1 backup.
					srv.restoreBackup()

					// Another device writes to the restored server FIRST, pushing head to 3 (exact) or 4 (past).
					devOther := srv.track(bootR2Device(t, ctx, srv.r2, "rb890-other-"+extra.name, r2BootOpts{setPasscode: true}))
					devOther.signInAndStart(ctx, srv.r2, userID, false, wsID)
					want := map[string]int64{
						"acc-base":   10000,
						"acc-post-1": 42000,
						"acc-post-2": 43000,
					}
					for i := 1; i <= extra.writes; i++ {
						id := "acc-other-" + string(rune('0'+i))
						amt := int64(50000 + i*1000)
						want[id] = amt
						if err := devOther.app.PutAccount(edgeAccount(id, "Other "+id, amt)); err != nil {
							t.Fatal(err)
						}
						devOther.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
						if err := devOther.keeper.Save(ctx); err != nil {
							t.Fatal(err)
						}
						if err := devOther.syncer.SyncNow(ctx); err != nil {
							t.Fatalf("devOther SyncNow(%s): %v", id, err)
						}
					}

					// Device B syncs: must detect the diverging history and enter SyncConflict.
					if err := devB.syncer.SyncNow(ctx); err != nil {
						t.Fatalf("devB SyncNow after caught-up restore: %v", err)
					}
					stB, err := devB.syncer.SyncStatus(ctx)
					if err != nil {
						t.Fatal(err)
					}
					if stB.State != settings.SyncConflict {
						t.Fatalf("devB state = %q, want SyncConflict (must detect caught-up restore)", stB.State)
					}

					conflict, err := devB.syncer.Conflict(ctx)
					if err != nil || conflict.ID == "" {
						t.Fatalf("Conflict() = (%+v, %v)", conflict, err)
					}
					if err := devB.syncer.Resolve(ctx, conflict.ID, settings.ResolveCombine); err != nil {
						t.Fatalf("devB ResolveCombine: %v", err)
					}
					if err := devOther.syncer.SyncNow(ctx); err != nil {
						t.Fatalf("devOther SyncNow after resolve: %v", err)
					}
					devC := srv.track(bootR2Device(t, ctx, srv.r2, "rb890-c-"+extra.name, r2BootOpts{setPasscode: true}))
					devC.signInAndStart(ctx, srv.r2, userID, false, wsID)

					for label, got := range map[string]map[string]int64{
						"devB":     accountIDsAndBalances(devB.app),
						"devOther": accountIDsAndBalances(devOther.app),
						"devC":     accountIDsAndBalances(devC.app),
					} {
						if !maps.Equal(got, want) {
							t.Fatalf("%s accounts = %v, want %v", label, got, want)
						}
					}
				})
			})
		}
	})

	t.Run("three devices with unsent changes converge after caught-up restore", func(t *testing.T) {
		r2WithTimeout(t, 30*time.Second, func(ctx context.Context) {
			srv := newRollbackRealServer(t, useWire)
			userID := "rb-890-3dev"

			devA := srv.track(bootR2Device(t, ctx, srv.r2, "rb890-3-a", r2BootOpts{setPasscode: true}))
			if err := devA.app.PutAccount(edgeAccount("acc-base", "Base", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv.r2, userID, true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := srv.track(bootR2Device(t, ctx, srv.r2, "rb890-3-b", r2BootOpts{setPasscode: true}))
			devB.signInAndStart(ctx, srv.r2, userID, false, wsID)
			devC := srv.track(bootR2Device(t, ctx, srv.r2, "rb890-3-c", r2BootOpts{setPasscode: true}))
			devC.signInAndStart(ctx, srv.r2, userID, false, wsID)

			// Backup at seq 1.
			srv.takeBackup()

			// Advance all three devices to seq 2 (acc-post).
			if err := devA.app.PutAccount(edgeAccount("acc-post", "Post", 20000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatal(err)
			}
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatal(err)
			}
			if err := devC.syncer.SyncNow(ctx); err != nil {
				t.Fatal(err)
			}

			// Both B and C make offline edits while at seq 2.
			for _, pair := range []struct {
				d   *r2Device
				id  string
				amt int64
			}{
				{devB, "acc-b-offline", 30000},
				{devC, "acc-c-offline", 40000},
			} {
				pair.d.caller.setHook(func(context.Context, string) error { return errors.New("offline") })
				if err := pair.d.app.PutAccount(edgeAccount(pair.id, pair.id, pair.amt)); err != nil {
					t.Fatal(err)
				}
				pair.d.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
				if err := pair.d.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
			}

			// Restore server to seq 1; another device writes two new entries (head=3 > seq 2).
			srv.restoreBackup()
			devOther := srv.track(bootR2Device(t, ctx, srv.r2, "rb890-3-other", r2BootOpts{setPasscode: true}))
			devOther.signInAndStart(ctx, srv.r2, userID, false, wsID)
			for _, item := range []struct {
				id  string
				amt int64
			}{
				{"acc-other-1", 51000},
				{"acc-other-2", 52000},
			} {
				if err := devOther.app.PutAccount(edgeAccount(item.id, item.id, item.amt)); err != nil {
					t.Fatal(err)
				}
				devOther.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
				if err := devOther.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				if err := devOther.syncer.SyncNow(ctx); err != nil {
					t.Fatal(err)
				}
			}

			// Both B and C come online: each must enter SyncConflict and keep all records on combine.
			for _, d := range []*r2Device{devB, devC} {
				d.caller.setHook(nil)
				if err := d.syncer.SyncNow(ctx); err != nil {
					t.Fatal(err)
				}
				st, err := d.syncer.SyncStatus(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if st.State != settings.SyncConflict {
					t.Fatalf("device state = %q, want SyncConflict", st.State)
				}
				cf, err := d.syncer.Conflict(ctx)
				if err != nil || cf.ID == "" {
					t.Fatalf("Conflict() = (%+v, %v)", cf, err)
				}
				if err := d.syncer.Resolve(ctx, cf.ID, settings.ResolveCombine); err != nil {
					t.Fatalf("ResolveCombine: %v", err)
				}
			}
			for _, d := range []*r2Device{devB, devC, devOther} {
				if err := d.syncer.SyncNow(ctx); err != nil {
					t.Fatal(err)
				}
			}
			want := map[string]int64{
				"acc-base":      10000,
				"acc-post":      20000,
				"acc-b-offline": 30000,
				"acc-c-offline": 40000,
				"acc-other-1":   51000,
				"acc-other-2":   52000,
			}
			for label, d := range map[string]*r2Device{"devB": devB, "devC": devC, "devOther": devOther} {
				if got := accountIDsAndBalances(d.app); !maps.Equal(got, want) {
					t.Fatalf("%s accounts = %v, want %v", label, got, want)
				}
			}
		})
	})
}

// TestRealServerLongAwayAfterRetention verifies that a device returning after old change_log
// entries were pruned past retention does not hit a false rollback conflict when the server
// was never restored — both with and without local edits made while away.
func TestRealServerLongAwayAfterRetention(t *testing.T) {
	t.Run("without own changes takes snapshot cleanly with no conflict", func(t *testing.T) {
		r2WithTimeout(t, 20*time.Second, func(ctx context.Context) {
			srv := newRollbackRealServer(t, true)
			const userID = "ret-no-edits"

			devA := srv.track(bootR2Device(t, ctx, srv.r2, "ret1-a", r2BootOpts{setPasscode: true}))
			if err := devA.app.PutAccount(edgeAccount("acc-1", "One", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv.r2, userID, true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			// devB syncs at seq 1 and saves its chain hash for seq 1.
			devB := srv.track(bootR2Device(t, ctx, srv.r2, "ret1-b", r2BootOpts{setPasscode: true}))
			devB.signInAndStart(ctx, srv.r2, userID, false, wsID)

			// devA advances to seq 4 while devB stays away.
			for _, item := range []struct {
				id  string
				amt int64
			}{
				{"acc-2", 20000},
				{"acc-3", 30000},
				{"acc-4", 40000},
			} {
				if err := devA.app.PutAccount(edgeAccount(item.id, item.id, item.amt)); err != nil {
					t.Fatal(err)
				}
				devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
				if err := devA.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				if err := devA.syncer.SyncNow(ctx); err != nil {
					t.Fatalf("devA SyncNow(%s): %v", item.id, err)
				}
			}

			// Age all existing change_log rows past the 30-day retention window and put a
			// snapshot at seq 4 through the real server, pruning seq 1..4 from change_log.
			snapData, err := devA.app.ExportJSON()
			if err != nil {
				t.Fatal(err)
			}
			sealedSnap, err := (r2Cipher{}).Close(snapData, r2Passcode)
			if err != nil {
				t.Fatal(err)
			}
			srv.ageChangeLogAndCount("2020-01-01T00:00:00.000000000Z", 0)
			var putResp backendrpc.PutSnapshotResponse
			meta := struct {
				Workspace string `json:"workspace"`
				CoversSeq int64  `json:"coversSeq"`
			}{Workspace: wsID, CoversSeq: 4}
			if err := (serverlink.Calls{Door: devA.tab}).SendFile(ctx, devA.tab.Who(), backendrpc.MethodBlobSyncPutSnapshot, meta, sealedSnap, &putResp); err != nil {
				t.Fatalf("PutSnapshot at seq 4: %v", err)
			}
			if !putResp.Accepted {
				t.Fatal("PutSnapshot at seq 4 was not accepted")
			}
			if remaining := srv.ageChangeLogAndCount("2020-01-01T00:00:00.000000000Z", 4); remaining != 0 {
				t.Fatalf("change_log still has %d rows <= 4 after retention prune", remaining)
			}

			// devB returns with no own changes: must take the snapshot cleanly without conflict.
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow after retention prune: %v", err)
			}
			stB, err := devB.syncer.SyncStatus(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if stB.State != settings.SyncDone {
				t.Fatalf("devB state = %q, want SyncDone (false conflict after normal retention prune)", stB.State)
			}
			want := map[string]int64{"acc-1": 10000, "acc-2": 20000, "acc-3": 30000, "acc-4": 40000}
			if got := accountIDsAndBalances(devB.app); !maps.Equal(got, want) {
				t.Fatalf("devB accounts = %v, want %v", got, want)
			}
		})
	})

	t.Run("with own changes keeps local edit and matches server history without false rollback", func(t *testing.T) {
		r2WithTimeout(t, 20*time.Second, func(ctx context.Context) {
			srv := newRollbackRealServer(t, true)
			const userID = "ret-with-edits"

			devA := srv.track(bootR2Device(t, ctx, srv.r2, "ret2-a", r2BootOpts{setPasscode: true}))
			if err := devA.app.PutAccount(edgeAccount("acc-1", "One", 10000)); err != nil {
				t.Fatal(err)
			}
			devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devA.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}
			devA.signInAndStart(ctx, srv.r2, userID, true, "")
			wsID := r2ServerWorkspaceID(t, ctx, devA)

			devB := srv.track(bootR2Device(t, ctx, srv.r2, "ret2-b", r2BootOpts{setPasscode: true}))
			devB.signInAndStart(ctx, srv.r2, userID, false, wsID)

			// devB goes offline and makes its own edit while at seq 1.
			devB.caller.setHook(func(context.Context, string) error { return errors.New("offline") })
			if err := devB.app.PutAccount(edgeAccount("acc-b-own", "B Own", 55000)); err != nil {
				t.Fatal(err)
			}
			devB.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
			if err := devB.keeper.Save(ctx); err != nil {
				t.Fatal(err)
			}

			// devA advances to seq 4 and prunes seq 1..4 past retention.
			for _, item := range []struct {
				id  string
				amt int64
			}{
				{"acc-2", 20000},
				{"acc-3", 30000},
				{"acc-4", 40000},
			} {
				if err := devA.app.PutAccount(edgeAccount(item.id, item.id, item.amt)); err != nil {
					t.Fatal(err)
				}
				devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
				if err := devA.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				if err := devA.syncer.SyncNow(ctx); err != nil {
					t.Fatalf("devA SyncNow(%s): %v", item.id, err)
				}
			}
			snapData, err := devA.app.ExportJSON()
			if err != nil {
				t.Fatal(err)
			}
			sealedSnap, err := (r2Cipher{}).Close(snapData, r2Passcode)
			if err != nil {
				t.Fatal(err)
			}
			srv.ageChangeLogAndCount("2020-01-01T00:00:00.000000000Z", 0)
			var putResp backendrpc.PutSnapshotResponse
			meta := struct {
				Workspace string `json:"workspace"`
				CoversSeq int64  `json:"coversSeq"`
			}{Workspace: wsID, CoversSeq: 4}
			if err := (serverlink.Calls{Door: devA.tab}).SendFile(ctx, devA.tab.Who(), backendrpc.MethodBlobSyncPutSnapshot, meta, sealedSnap, &putResp); err != nil {
				t.Fatalf("PutSnapshot at seq 4: %v", err)
			}

			// Confirm the server still returns seq 1's hash (not empty/unknown) after pruning.
			var listResp backendrpc.ListChangesResponse
			if err := (serverlink.Calls{Door: devA.tab}).Invoke(ctx, devA.tab.Who(), backendrpc.MethodBlobSyncListChanges, backendrpc.ListChangesRequest{Workspace: wsID, Since: 1, Limit: 10}, &listResp); err != nil {
				t.Fatal(err)
			}
			if listResp.SinceHash == "" || listResp.SinceHashUnknown {
				t.Fatalf("after retention prune, ListChanges(since=1) sinceHash=%q unknown=%v; want saved hash", listResp.SinceHash, listResp.SinceHashUnknown)
			}

			// devB comes back online and combines cleanly with all five accounts preserved.
			devB.caller.setHook(nil)
			if err := devB.syncer.SyncNow(ctx); err != nil {
				t.Fatalf("devB SyncNow after retention prune with own edit: %v", err)
			}
			stB, err := devB.syncer.SyncStatus(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if stB.State == settings.SyncConflict {
				cf, err := devB.syncer.Conflict(ctx)
				if err != nil || cf.ID == "" {
					t.Fatalf("Conflict() = (%+v, %v)", cf, err)
				}
				if err := devB.syncer.Resolve(ctx, cf.ID, settings.ResolveCombine); err != nil {
					t.Fatalf("ResolveCombine: %v", err)
				}
			}
			if err := devA.syncer.SyncNow(ctx); err != nil {
				t.Fatal(err)
			}
			want := map[string]int64{"acc-1": 10000, "acc-2": 20000, "acc-3": 30000, "acc-4": 40000, "acc-b-own": 55000}
			for label, d := range map[string]*r2Device{"devA": devA, "devB": devB} {
				if got := accountIDsAndBalances(d.app); !maps.Equal(got, want) {
					t.Fatalf("%s accounts = %v, want %v", label, got, want)
				}
			}
		})
	})
}

// TestReopenedWindowResolvesAndSyncsDuringConcurrentRefresh deterministically
// holds the first RefreshToken call after reopening a window so Unlock/Resolve/SyncNow
// and the background listener overlap on renewal, and verifies all three resolve
// choices (ResolveCombine, ResolveServer, ResolveHere) plus SyncNow succeed without
// tripping refresh-token reuse revocation.
func TestReopenedWindowResolvesAndSyncsDuringConcurrentRefresh(t *testing.T) {
	choices := []struct {
		name string
		how  settings.Resolution
	}{
		{name: "ResolveCombine", how: settings.ResolveCombine},
		{name: "ResolveServer", how: settings.ResolveServer},
		{name: "ResolveHere", how: settings.ResolveHere},
	}
	for _, tc := range choices {
		t.Run(tc.name, func(t *testing.T) {
			r2WithTimeout(t, 20*time.Second, func(ctx context.Context) {
				srv := newRollbackRealServer(t, false) // gRPC transport where the race struck in CI

				devA := srv.track(bootR2Device(t, ctx, srv.r2, "rb-race-a-"+tc.name, r2BootOpts{setPasscode: true}))
				if err := devA.app.PutAccount(edgeAccount("acc-base", "Base", 10000)); err != nil {
					t.Fatal(err)
				}
				devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
				if err := devA.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				devA.signInAndStart(ctx, srv.r2, "rb-race-"+tc.name, true, "")
				wsID := r2ServerWorkspaceID(t, ctx, devA)

				diskB := newR2Disk()
				ckB := &r2ConnKeeper{}
				devB := srv.track(bootR2Device(t, ctx, srv.r2, "rb-race-b-"+tc.name, r2BootOpts{disk: diskB, ck: ckB, setPasscode: true}))
				devB.signInAndStart(ctx, srv.r2, "rb-race-"+tc.name, false, wsID)
				jarB := devB.jar

				srv.takeBackup()

				if err := devA.app.PutAccount(edgeAccount("acc-post", "Post Backup", 46000)); err != nil {
					t.Fatal(err)
				}
				devA.keeper.Committed(ctx, kernel.Receipt{Command: "accounts.add"})
				if err := devA.keeper.Save(ctx); err != nil {
					t.Fatal(err)
				}
				if err := devA.syncer.SyncNow(ctx); err != nil {
					t.Fatal(err)
				}
				if err := devB.syncer.SyncNow(ctx); err != nil {
					t.Fatal(err)
				}

				srv.restoreBackup()
				if err := devB.syncer.SyncNow(ctx); err != nil {
					t.Fatal(err)
				}
				devB.syncer.Close()

				// Reopen fresh Sync and hold the first RefreshToken call briefly so Unlock,
				// SyncStatus (background Devices), direct Devices, label listing, Resolve,
				// and the background Watch listener deterministically collide on renewal.
				reopened := srv.track(bootR2Device(t, ctx, srv.r2, "rb-race-b-"+tc.name, r2BootOpts{disk: diskB, ck: ckB, jar: jarB}))
				var refreshes atomic.Int32
				reopened.caller.setHook(func(hctx context.Context, method string) error {
					if method == "/cashflux.v1.AuthService/RefreshToken" && refreshes.Add(1) == 1 {
						select {
						case <-time.After(60 * time.Millisecond):
						case <-hctx.Done():
							return hctx.Err()
						}
					}
					return nil
				})
				if err := reopened.syncer.Unlock(ctx, r2Passcode); err != nil {
					t.Fatalf("reopened Unlock: %v", err)
				}
				if _, err := reopened.syncer.SyncStatus(ctx); err != nil {
					t.Fatalf("reopened SyncStatus: %v", err)
				}
				conflict, err := reopened.syncer.Conflict(ctx)
				if err != nil || conflict.ID == "" {
					t.Fatalf("reopened Conflict() = (%+v, %v)", conflict, err)
				}
				// Race Devices, ServerHouseholds (label listing), and Resolve concurrently
				// while SyncStatus's background Devices refresh and Watch are also active.
				var raceWG sync.WaitGroup
				raceErrs := make(chan error, 3)
				raceWG.Add(3)
				go func() {
					defer raceWG.Done()
					_, err := reopened.tab.Devices(ctx)
					raceErrs <- err
				}()
				go func() {
					defer raceWG.Done()
					var lr backendrpc.ListSealedWorkspacesResponse
					raceErrs <- (serverlink.Calls{Door: reopened.tab}).Invoke(ctx, reopened.tab.Who(), backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, &lr)
				}()
				go func() {
					defer raceWG.Done()
					raceErrs <- reopened.syncer.Resolve(ctx, conflict.ID, tc.how)
				}()
				raceWG.Wait()
				close(raceErrs)
				for err := range raceErrs {
					if err != nil {
						t.Fatalf("reopened concurrent %s race: %v", tc.name, err)
					}
				}
				if err := reopened.syncer.SyncNow(ctx); err != nil {
					t.Fatalf("reopened SyncNow after %s: %v", tc.name, err)
				}
				reopened.caller.setHook(nil)
				if got := refreshes.Load(); got != 1 {
					t.Fatalf("reopened RefreshToken calls = %d, want 1 (concurrent refresh must serialize within the tab)", got)
				}
			})
		})
	}
}
