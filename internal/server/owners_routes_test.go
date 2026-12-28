// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// seedOwnerWorkspace creates a workspace with an archived history version so migration preview,
// transfer, replace, merge, and rollback all have real data to operate on.
func seedOwnerWorkspace(t *testing.T, store *Store, userID, wsID, v1, v2 string) {
	t.Helper()
	now := time.Now().UTC()
	if err := store.PutWorkspace(Workspace{
		ID: wsID, UserID: userID, Name: "Books " + wsID, Version: 1, UpdatedAt: now,
	}); err != nil {
		t.Fatalf("PutWorkspace(%s, %s): %v", userID, wsID, err)
	}
	if err := store.PutSnapshot(Snapshot{
		UserID: userID, WorkspaceID: wsID, Version: 1, Dataset: []byte(v1), UpdatedAt: now,
	}, 0, 10); err != nil {
		t.Fatalf("PutSnapshot v1: %v", err)
	}
	if err := store.PutSnapshot(Snapshot{
		UserID: userID, WorkspaceID: wsID, Version: 2, Dataset: []byte(v2), UpdatedAt: now.Add(time.Second),
	}, 0, 10); err != nil {
		t.Fatalf("PutSnapshot v2: %v", err)
	}
}

// Every mutating operator route in the source either operates on no target account or refuses a
// listed admin when an owner account is involved. A new route added without an entry here fails.
func TestEveryAdminAccountRouteProtectsOwners(t *testing.T) {
	// Routes that never act on a named target account.
	noAccount := map[string]bool{
		"POST /v1/admin/setup": true,
		// Wire cookie door forwards to the shared admin handlers, whose owner
		// checks are tested in TestAdminWireOwnerLastOwnerAndSelfGuards and
		// TestAdminCookieDoorMatrixMatchesLegacyRoutes.
		"POST /v1/admin/rpc/{name}":                   true,
		"POST /v1/admin/session/login":                true,
		"POST /v1/admin/session/refresh":              true,
		"POST /v1/admin/session/logout":               true,
		"POST /v1/admin/pending-devices/{id}/approve": true,
		"POST /v1/admin/pending-devices/{id}/reject":  true,
		"POST /v1/admin/dev/seed":                     true,
	}

	type routeCase struct {
		name     string
		routeKey string // "METHOD /pattern" as registered in http.go
		// setup prepares state for the requested target userID and returns the request path and body.
		setup func(t *testing.T, store *Store, target string) (path, body string)
		// ownerOnlySelf is true for pairing routes that even another owner cannot call for a different owner.
		ownerOnlySelf bool
	}

	cases := []routeCase{
		{
			name:     "create owner account",
			routeKey: "POST /v1/admin/users",
			setup: func(t *testing.T, _ *Store, target string) (string, string) {
				role := RoleMember
				if target == "local:other" {
					role = RoleOwner
				}
				return "/v1/admin/users", newAccount(role)
			},
		},
		{
			name:     "update account identity",
			routeKey: "PATCH /v1/admin/users/{id}",
			setup: func(_ *testing.T, _ *Store, target string) (string, string) {
				return "/v1/admin/users/" + target, `{"username":"renamed-target"}`
			},
		},
		{
			name:     "delete account",
			routeKey: "DELETE /v1/admin/users/{id}",
			setup: func(_ *testing.T, _ *Store, target string) (string, string) {
				return "/v1/admin/users/" + target, ""
			},
		},
		{
			name:     "set account plan",
			routeKey: "POST /v1/admin/users/{id}/plan",
			setup: func(_ *testing.T, _ *Store, target string) (string, string) {
				return "/v1/admin/users/" + target + "/plan", `{"plan":"comp","status":"canceled"}`
			},
		},
		{
			name:     "revoke account sessions",
			routeKey: "POST /v1/admin/users/{id}/revoke-sessions",
			setup: func(t *testing.T, store *Store, target string) (string, string) {
				if _, _, err := issueStoredSessionPair(Config{SessionKey: "admin-session-test-key"}, store, target, time.Now().UTC(), "fam-"+target, "Laptop"); err != nil {
					t.Fatal(err)
				}
				return "/v1/admin/users/" + target + "/revoke-sessions", ""
			},
		},
		{
			name:     "suspend account",
			routeKey: "POST /v1/admin/users/{id}/suspend",
			setup: func(_ *testing.T, _ *Store, target string) (string, string) {
				return "/v1/admin/users/" + target + "/suspend", suspendBody
			},
		},
		{
			name:          "attach pending device",
			routeKey:      "POST /v1/admin/pending-devices/{id}/attach",
			ownerOnlySelf: true,
			setup: func(t *testing.T, store *Store, target string) (string, string) {
				dev, _, err := store.MintPendingDevice("Tablet", time.Now().UTC())
				if err != nil {
					t.Fatal(err)
				}
				return "/v1/admin/pending-devices/" + dev + "/attach", fmt.Sprintf(`{"userId":%q}`, target)
			},
		},
		{
			name:          "reissue pairing code",
			routeKey:      "POST /v1/admin/pending-devices/{id}/reissue",
			ownerOnlySelf: true,
			setup: func(t *testing.T, store *Store, target string) (string, string) {
				now := time.Now().UTC()
				dev, _, err := store.MintPendingDevice("Phone", now)
				if err != nil {
					t.Fatal(err)
				}
				if ok, _, err := attachPendingDeviceToUser(store, dev, target, accountCaller{ID: target}, now); err != nil || !ok {
					t.Fatalf("seed attach: ok=%v err=%v", ok, err)
				}
				return "/v1/admin/pending-devices/" + dev + "/reissue", ""
			},
		},
		{
			name:     "delete provisional account",
			routeKey: "DELETE /v1/admin/users/{id}/provisional",
			setup: func(t *testing.T, store *Store, target string) (string, string) {
				id := "device:prov-member"
				role := RoleMember
				if target == "local:other" {
					id = "device:prov-owner"
					role = RoleOwner
				}
				if err := store.UpsertUser(User{ID: id, Provider: "device", Subject: id, CreatedAt: time.Now().UTC()}); err != nil {
					t.Fatal(err)
				}
				if err := store.SetUserRole(id, role); err != nil {
					t.Fatal(err)
				}
				return "/v1/admin/users/" + id + "/provisional", ""
			},
		},
		{
			name:     "migration preview (owner as source)",
			routeKey: "POST /v1/admin/migrations/preview",
			setup: func(t *testing.T, store *Store, target string) (string, string) {
				seedOwnerWorkspace(t, store, target, "ws-src", `{"accounts":[]}`, `{"accounts":[{"id":"a1"}]}`)
				return "/v1/admin/migrations/preview", fmt.Sprintf(`{"mode":"transfer","sourceUserId":%q,"targetUserId":"local:viewer","workspaceId":"ws-src"}`, target)
			},
		},
		{
			name:     "migration preview (owner as target)",
			routeKey: "POST /v1/admin/migrations/preview",
			setup: func(t *testing.T, store *Store, target string) (string, string) {
				seedOwnerWorkspace(t, store, "local:viewer", "ws-src", `{"accounts":[]}`, `{"accounts":[{"id":"a1"}]}`)
				return "/v1/admin/migrations/preview", fmt.Sprintf(`{"mode":"transfer","sourceUserId":"local:viewer","targetUserId":%q,"workspaceId":"ws-src"}`, target)
			},
		},
		{
			name:     "migration commit transfer (owner as source)",
			routeKey: "POST /v1/admin/migrations/commit",
			setup: func(t *testing.T, store *Store, target string) (string, string) {
				seedOwnerWorkspace(t, store, target, "ws-xfer", `{"accounts":[]}`, `{"accounts":[{"id":"a1"}]}`)
				now := time.Now().UTC()
				if err := store.SetUserSuspended(target, true, now); err != nil {
					t.Fatal(err)
				}
				if err := store.SetUserSuspended("local:viewer", true, now); err != nil {
					t.Fatal(err)
				}
				return "/v1/admin/migrations/commit", fmt.Sprintf(`{"mode":"transfer","sourceUserId":%q,"targetUserId":"local:viewer","workspaceId":"ws-xfer","confirm":"ws-xfer"}`, target)
			},
		},
		{
			name:     "migration commit transfer (owner as target)",
			routeKey: "POST /v1/admin/migrations/commit",
			setup: func(t *testing.T, store *Store, target string) (string, string) {
				seedOwnerWorkspace(t, store, "local:viewer", "ws-xfer-in", `{"accounts":[]}`, `{"accounts":[{"id":"a1"}]}`)
				now := time.Now().UTC()
				if err := store.SetUserSuspended("local:viewer", true, now); err != nil {
					t.Fatal(err)
				}
				if err := store.SetUserSuspended(target, true, now); err != nil {
					t.Fatal(err)
				}
				return "/v1/admin/migrations/commit", fmt.Sprintf(`{"mode":"transfer","sourceUserId":"local:viewer","targetUserId":%q,"workspaceId":"ws-xfer-in","confirm":"ws-xfer-in"}`, target)
			},
		},
		{
			name:     "migration commit replace (owner as source)",
			routeKey: "POST /v1/admin/migrations/commit",
			setup: func(t *testing.T, store *Store, target string) (string, string) {
				seedOwnerWorkspace(t, store, target, "ws-src", `{"accounts":[]}`, `{"accounts":[{"id":"a1"}]}`)
				seedOwnerWorkspace(t, store, "local:viewer", "ws-dst", `{"accounts":[]}`, `{"accounts":[{"id":"b1"}]}`)
				now := time.Now().UTC()
				if err := store.SetUserSuspended(target, true, now); err != nil {
					t.Fatal(err)
				}
				if err := store.SetUserSuspended("local:viewer", true, now); err != nil {
					t.Fatal(err)
				}
				return "/v1/admin/migrations/commit", fmt.Sprintf(`{"mode":"replace","sourceUserId":%q,"targetUserId":"local:viewer","workspaceId":"ws-src","targetWorkspaceId":"ws-dst","confirm":"ws-dst"}`, target)
			},
		},
		{
			name:     "migration commit merge (owner as target)",
			routeKey: "POST /v1/admin/migrations/commit",
			setup: func(t *testing.T, store *Store, target string) (string, string) {
				seedOwnerWorkspace(t, store, "local:viewer", "ws-src", `{"accounts":[]}`, `{"accounts":[{"id":"b1","name":"Checking"}]}`)
				seedOwnerWorkspace(t, store, target, "ws-dst", `{"accounts":[]}`, `{"accounts":[{"id":"a1","name":"Savings"}]}`)
				now := time.Now().UTC()
				if err := store.SetUserSuspended("local:viewer", true, now); err != nil {
					t.Fatal(err)
				}
				if err := store.SetUserSuspended(target, true, now); err != nil {
					t.Fatal(err)
				}
				return "/v1/admin/migrations/commit", fmt.Sprintf(`{"mode":"merge","sourceUserId":"local:viewer","targetUserId":%q,"workspaceId":"ws-src","targetWorkspaceId":"ws-dst","policy":"prefer-target","confirm":"ws-dst"}`, target)
			},
		},
		{
			name:     "migration rollback (active owner)",
			routeKey: "POST /v1/admin/migrations/rollback",
			setup: func(t *testing.T, store *Store, target string) (string, string) {
				seedOwnerWorkspace(t, store, target, "ws-rb", `{"accounts":[{"id":"old"}]}`, `{"accounts":[{"id":"new"}]}`)
				return "/v1/admin/migrations/rollback", fmt.Sprintf(`{"userId":%q,"workspaceId":"ws-rb","version":1,"confirm":"ws-rb"}`, target)
			},
		},
	}

	// Verify every mutating /v1/admin/* route registered in the server source is covered above.
	covered := make(map[string]bool)
	for _, tc := range cases {
		covered[tc.routeKey] = true
	}
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	routePattern := regexp.MustCompile(`"(POST|PUT|PATCH|DELETE) (/v1/admin/[^"]*)"`)
	foundCount := 0
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".go") || strings.HasSuffix(file.Name(), "_test.go") {
			continue
		}
		source, err := os.ReadFile(file.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range routePattern.FindAllStringSubmatch(string(source), -1) {
			key := match[1] + " " + match[2]
			foundCount++
			if !noAccount[key] && !covered[key] {
				t.Errorf("operator route %q is missing from the owner-protection table test", key)
			}
		}
	}
	if foundCount < 15 {
		t.Fatalf("expected at least 15 mutating admin routes, found %d", foundCount)
	}

	for _, tc := range cases {
		method, _, _ := strings.Cut(tc.routeKey, " ")
		t.Run(tc.name, func(t *testing.T) {
			// 1. Listed admin targeting an owner must be refused.
			t.Run("listed admin on owner", func(t *testing.T) {
				h, cfg, store := operatorServer(t)
				createAdminSessionUser(t, store, "other", operatorPassword, RoleOwner)
				path, body := tc.setup(t, store, "local:other")
				w := operatorRequest(t, cfg, store, h, "local:listed", method, path, body)
				want := http.StatusForbidden
				if tc.routeKey == "DELETE /v1/admin/users/{id}/provisional" {
					// Provisional delete already refuses RoleOwner with 412 before the store call.
					want = http.StatusPreconditionFailed
				}
				if w.Code != want {
					t.Errorf("listed admin on owner: got %d %s, want %d", w.Code, w.Body, want)
				}
			})

			// 2. Listed admin targeting a plain member succeeds.
			t.Run("listed admin on member", func(t *testing.T) {
				h, cfg, store := operatorServer(t)
				path, body := tc.setup(t, store, "local:member")
				w := operatorRequest(t, cfg, store, h, "local:listed", method, path, body)
				if w.Code != http.StatusOK {
					t.Errorf("listed admin on member: got %d %s, want 200", w.Code, w.Body)
				}
			})

			// 3. Static server token targeting an owner succeeds (except provisional delete, which always forbids RoleOwner).
			if tc.routeKey != "DELETE /v1/admin/users/{id}/provisional" {
				t.Run("server token on owner", func(t *testing.T) {
					h, cfg, store := operatorServer(t)
					createAdminSessionUser(t, store, "other", operatorPassword, RoleOwner)
					path, body := tc.setup(t, store, "local:other")
					w := adminReq(t, h, method, path, cfg.Token, body)
					if w.Code != http.StatusOK {
						t.Errorf("server token on owner: got %d %s, want 200", w.Code, w.Body)
					}
				})
			}

			// 4. Saved active owner targeting another owner succeeds (except pairing routes, which are owner-self-only, and provisional delete).
			if !tc.ownerOnlySelf && tc.routeKey != "DELETE /v1/admin/users/{id}/provisional" {
				t.Run("owner on owner", func(t *testing.T) {
					h, cfg, store := operatorServer(t)
					createAdminSessionUser(t, store, "other", operatorPassword, RoleOwner)
					path, body := tc.setup(t, store, "local:other")
					w := operatorRequest(t, cfg, store, h, "local:cam", method, path, body)
					if w.Code != http.StatusOK {
						t.Errorf("owner on owner: got %d %s, want 200", w.Code, w.Body)
					}
				})
			}
		})
	}
}

// Owners may still end their own sessions, and a listed admin cannot end an owner's sessions or
// change an owner's subscription plan.
func TestOwnerMayRevokeOwnSessionsAndListedAdminCannot(t *testing.T) {
	h, cfg, store := operatorServer(t)
	now := time.Now().UTC()
	if _, _, err := issueStoredSessionPair(cfg, store, "local:cam", now, "cam-fam", "Desktop"); err != nil {
		t.Fatal(err)
	}
	if w := operatorRequest(t, cfg, store, h, "local:listed", http.MethodPost, "/v1/admin/users/local:cam/revoke-sessions", ""); w.Code != http.StatusForbidden {
		t.Fatalf("listed admin revoking owner: got %d %s, want 403", w.Code, w.Body)
	}
	sessions, err := store.ListRefreshSessionFamilies("local:cam", now)
	if err != nil || len(sessions) != 1 {
		t.Fatalf("owner sessions after denied revoke = %d, err=%v; want 1", len(sessions), err)
	}
	if w := operatorRequest(t, cfg, store, h, "local:cam", http.MethodPost, "/v1/admin/users/local:cam/revoke-sessions", ""); w.Code != http.StatusOK {
		t.Fatalf("owner revoking own sessions: got %d %s, want 200", w.Code, w.Body)
	}
	sessions, err = store.ListRefreshSessionFamilies("local:cam", now)
	if err != nil || len(sessions) != 0 {
		t.Fatalf("owner sessions after own revoke = %d, err=%v; want 0", len(sessions), err)
	}
}

// Ensure rollback reads workspace ownership from the database and leaves an owner's snapshot untouched
// when a listed admin asks to roll it back.
func TestRollbackPreservesOwnerWorkspaceSnapshot(t *testing.T) {
	h, cfg, store := operatorServer(t)
	seedOwnerWorkspace(t, store, "local:cam", "ws-1", `{"accounts":[{"id":"v1"}]}`, `{"accounts":[{"id":"v2"}]}`)

	w := operatorRequest(t, cfg, store, h, "local:listed", http.MethodPost, "/v1/admin/migrations/rollback",
		`{"userId":"local:cam","workspaceId":"ws-1","version":1,"confirm":"ws-1"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("listed admin rollback on owner: got %d %s, want 403", w.Code, w.Body)
	}
	snap, ok, err := store.GetSnapshotForUser("local:cam", "ws-1")
	if err != nil || !ok || string(snap.Dataset) != `{"accounts":[{"id":"v2"}]}` {
		t.Fatalf("snapshot after denied rollback = %q (ok=%v, err=%v), want v2", string(snap.Dataset), ok, err)
	}

	var ownerResp *httptest.ResponseRecorder = operatorRequest(t, cfg, store, h, "local:cam", http.MethodPost, "/v1/admin/migrations/rollback",
		`{"userId":"local:cam","workspaceId":"ws-1","version":1,"confirm":"ws-1"}`)
	if ownerResp.Code != http.StatusOK {
		t.Fatalf("owner rollback: got %d %s, want 200", ownerResp.Code, ownerResp.Body)
	}
	snap, ok, err = store.GetSnapshotForUser("local:cam", "ws-1")
	if err != nil || !ok || string(snap.Dataset) != `{"accounts":[{"id":"v1"}]}` {
		t.Fatalf("snapshot after owner rollback = %q (ok=%v, err=%v), want v1", string(snap.Dataset), ok, err)
	}
}

// A server with one owner can still migrate that owner's workspace with the server's static token:
// suspend the only owner, transfer / replace / merge, and reinstate. Deleting or demoting the only
// owner stays refused even for the static token.
func TestServerTokenCanMigrateSoleOwnersWorkspace(t *testing.T) {
	for _, tc := range []struct {
		name       string
		setup      func(t *testing.T, store *Store)
		preview    string
		commit     string
		checkAfter func(t *testing.T, store *Store)
	}{
		{
			name: "transfer out of sole owner",
			setup: func(t *testing.T, store *Store) {
				seedOwnerWorkspace(t, store, "local:cam", "ws-xfer", `{"accounts":[{"id":"a1"}]}`, `{"accounts":[{"id":"a2"}]}`)
			},
			preview: `{"mode":"transfer","sourceUserId":"local:cam","targetUserId":"local:member","workspaceId":"ws-xfer"}`,
			commit:  `{"mode":"transfer","sourceUserId":"local:cam","targetUserId":"local:member","workspaceId":"ws-xfer","confirm":"ws-xfer"}`,
			checkAfter: func(t *testing.T, store *Store) {
				snap, ok, err := store.GetSnapshotForUser("local:member", "ws-xfer")
				if err != nil || !ok || string(snap.Dataset) != `{"accounts":[{"id":"a2"}]}` {
					t.Fatalf("transferred snapshot = %q (ok=%v, err=%v)", string(snap.Dataset), ok, err)
				}
			},
		},
		{
			name: "replace into sole owner",
			setup: func(t *testing.T, store *Store) {
				seedOwnerWorkspace(t, store, "local:member", "ws-src", `{"accounts":[{"id":"m1"}]}`, `{"accounts":[{"id":"m2"}]}`)
				seedOwnerWorkspace(t, store, "local:cam", "ws-dst", `{"accounts":[{"id":"c1"}]}`, `{"accounts":[{"id":"c2"}]}`)
			},
			preview: `{"mode":"replace","sourceUserId":"local:member","targetUserId":"local:cam","workspaceId":"ws-src","targetWorkspaceId":"ws-dst"}`,
			commit:  `{"mode":"replace","sourceUserId":"local:member","targetUserId":"local:cam","workspaceId":"ws-src","targetWorkspaceId":"ws-dst","confirm":"ws-dst"}`,
			checkAfter: func(t *testing.T, store *Store) {
				snap, ok, err := store.GetSnapshotForUser("local:cam", "ws-dst")
				if err != nil || !ok || string(snap.Dataset) != `{"accounts":[{"id":"m2"}]}` {
					t.Fatalf("replaced snapshot = %q (ok=%v, err=%v)", string(snap.Dataset), ok, err)
				}
			},
		},
		{
			name: "merge into sole owner",
			setup: func(t *testing.T, store *Store) {
				seedOwnerWorkspace(t, store, "local:member", "ws-src", `{"accounts":[{"id":"m1"}]}`, `{"accounts":[{"id":"m2"}]}`)
				seedOwnerWorkspace(t, store, "local:cam", "ws-dst", `{"accounts":[{"id":"c1"}]}`, `{"accounts":[{"id":"c2"}]}`)
			},
			preview: `{"mode":"merge","sourceUserId":"local:member","targetUserId":"local:cam","workspaceId":"ws-src","targetWorkspaceId":"ws-dst","policy":"prefer-target"}`,
			commit:  `{"mode":"merge","sourceUserId":"local:member","targetUserId":"local:cam","workspaceId":"ws-src","targetWorkspaceId":"ws-dst","policy":"prefer-target","confirm":"ws-dst"}`,
			checkAfter: func(t *testing.T, store *Store) {
				snap, ok, err := store.GetSnapshotForUser("local:cam", "ws-dst")
				if err != nil || !ok || !strings.Contains(string(snap.Dataset), `"m2"`) || !strings.Contains(string(snap.Dataset), `"c2"`) {
					t.Fatalf("merged snapshot = %q (ok=%v, err=%v)", string(snap.Dataset), ok, err)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, cfg, store := operatorServer(t)
			tc.setup(t, store)

			if w := adminReq(t, h, http.MethodPost, "/v1/admin/users/local:cam/suspend", cfg.Token, suspendBody); w.Code != http.StatusOK {
				t.Fatalf("suspend sole owner with token: got %d %s, want 200", w.Code, w.Body)
			}
			if w := adminReq(t, h, http.MethodPost, "/v1/admin/users/local:member/suspend", cfg.Token, suspendBody); w.Code != http.StatusOK {
				t.Fatalf("suspend member with token: got %d %s, want 200", w.Code, w.Body)
			}
			if w := adminReq(t, h, http.MethodPost, "/v1/admin/migrations/preview", cfg.Token, tc.preview); w.Code != http.StatusOK {
				t.Fatalf("migration preview: got %d %s, want 200", w.Code, w.Body)
			}
			if w := adminReq(t, h, http.MethodPost, "/v1/admin/migrations/commit", cfg.Token, tc.commit); w.Code != http.StatusOK {
				t.Fatalf("migration commit: got %d %s, want 200", w.Code, w.Body)
			}
			tc.checkAfter(t, store)

			if w := adminReq(t, h, http.MethodPost, "/v1/admin/users/local:cam/suspend", cfg.Token, liftBody); w.Code != http.StatusOK {
				t.Fatalf("reinstate sole owner with token: got %d %s, want 200", w.Code, w.Body)
			}
			if w := adminReq(t, h, http.MethodPost, "/v1/admin/users/local:member/suspend", cfg.Token, liftBody); w.Code != http.StatusOK {
				t.Fatalf("reinstate member with token: got %d %s, want 200", w.Code, w.Body)
			}
			if suspended, err := store.IsUserSuspended("local:cam"); err != nil || suspended {
				t.Fatalf("sole owner still suspended after reinstate: %v, %v", suspended, err)
			}
		})
	}
}
