// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/adminrpc"
	"github.com/monstercameron/CashFlux/internal/syncrpc"
)

func cookieSetForToken(token, csrf string) []*http.Cookie {
	var out []*http.Cookie
	if token != "" {
		out = append(out, &http.Cookie{Name: adminAccessCookie, Value: token})
	}
	if csrf != "" {
		out = append(out, &http.Cookie{Name: adminCSRFCookie, Value: csrf})
	}
	return out
}

func doCookieDoorRequest(t *testing.T, url, origin, body string, cookies []*http.Cookie, csrf, authHeader string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if csrf != "" {
		req.Header.Set(sessionCSRFHeader, csrf)
	}
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// TestAdminCookieDoorMatrixMatchesLegacyRoutes verifies every procedure in
// adminrpc.Registry through POST /v1/admin/rpc/{name} matches its legacy route
// with the same cookies, and fails if a new procedure lacks metadata.
func TestAdminCookieDoorMatrixMatchesLegacyRoutes(t *testing.T) {
	meta := adminProcMetaTable()
	specs := adminProcParitySpecs()
	regNames := adminrpc.Registry.RPCNames()
	for _, name := range regNames {
		if _, ok := meta[name]; !ok {
			t.Fatalf("adminrpc procedure %q missing from adminProcMetaTable", name)
		}
		if _, ok := specs[name]; !ok {
			t.Fatalf("adminrpc procedure %q missing from adminProcParitySpecs", name)
		}
	}
	if len(meta) != len(regNames) {
		t.Fatalf("adminProcMetaTable has %d entries, registry has %d", len(meta), len(regNames))
	}

	cfg := Config{
		AuthMode:     "token",
		Token:        "break-glass-secret",
		SessionKey:   "0123456789abcdef0123456789abcdef",
		AdminUserIDs: []string{"local:listed", "local:suspadmin", "local:deladmin"},
		AppOrigin:    "https://console.example.test",
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	actors := setupAdminParityActors(t, cfg, st)
	const csrf = "csrf-matrix-token"

	actorList := []struct {
		name  string
		token string
	}{
		{"owner", actors.owner},
		{"operator", actors.admin},
		{"non_operator", actors.member},
		{"suspended", actors.suspended},
		{"deleted", actors.deleted},
		{"expired", actors.expired},
		{"no_cookie", ""},
	}

	for _, procName := range regNames {
		spec := specs[procName]
		t.Run(procName, func(t *testing.T) {
			for _, actor := range actorList {
				ensureViewer := func() {
					if _, found, _ := st.GetUserByID("local:viewer"); !found {
						_ = st.ClearAccountTombstone("local:viewer")
						createAdminSessionUser(t, st, "viewer", operatorPassword, RoleViewer)
					}
				}
				cookies := cookieSetForToken(actor.token, csrf)
				ensureViewer()
				oldReq, err := http.NewRequest(spec.method, srv.URL+spec.path, strings.NewReader(spec.body))
				if err != nil {
					t.Fatal(err)
				}
				oldReq.Header.Set("Content-Type", "application/json")
				oldReq.Header.Set("Origin", srv.URL)
				oldReq.Header.Set(sessionCSRFHeader, csrf)
				for _, c := range cookies {
					oldReq.AddCookie(c)
				}
				oldResp, err := http.DefaultClient.Do(oldReq)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = io.Copy(io.Discard, oldResp.Body)
				oldResp.Body.Close()

				ensureViewer()
				doorResp := doCookieDoorRequest(t, srv.URL+"/v1/admin/rpc/"+procName, srv.URL, spec.body, cookies, csrf, "")
				_, _ = io.Copy(io.Discard, doorResp.Body)
				doorResp.Body.Close()

				if cc := doorResp.Header.Get("Cache-Control"); cc != "private, no-store" {
					t.Errorf("%s Cache-Control = %q, want private, no-store", actor.name, cc)
				}
				if oldResp.StatusCode != doorResp.StatusCode {
					t.Errorf("%s status mismatch: old=%d cookie_door=%d", actor.name, oldResp.StatusCode, doorResp.StatusCode)
				}
			}
		})
	}
}

func TestAdminCookieDoorSecurityGuards(t *testing.T) {
	cfg := Config{
		AuthMode:   "token",
		Token:      "break-glass-secret",
		SessionKey: "0123456789abcdef0123456789abcdef",
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	owner := createAdminSessionUser(t, st, "owner", operatorPassword, RoleOwner)
	member := createAdminSessionUser(t, st, "member", operatorPassword, RoleMember)
	now := time.Now().UTC()
	ownerTok, err := issueSessionToken(cfg, owner.ID, "access", time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	memberTok, err := issueSessionToken(cfg, member.ID, "access", time.Hour, now)
	if err != nil {
		t.Fatal(err)
	}
	const csrf = "csrf-guard-token"
	ownerCookies := cookieSetForToken(ownerTok, csrf)
	memberCookies := cookieSetForToken(memberTok, csrf)
	overviewURL := srv.URL + "/v1/admin/rpc/" + adminrpc.ProcGetOverview

	// Missing CSRF refused.
	resp := doCookieDoorRequest(t, overviewURL, srv.URL, `{}`, ownerCookies, "", "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("missing csrf status = %d, want 403", resp.StatusCode)
	}

	// Wrong CSRF refused.
	resp = doCookieDoorRequest(t, overviewURL, srv.URL, `{}`, ownerCookies, "wrong-csrf", "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("wrong csrf status = %d, want 403", resp.StatusCode)
	}

	// Foreign Origin refused.
	resp = doCookieDoorRequest(t, overviewURL, "https://evil.example.test", `{}`, ownerCookies, csrf, "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign origin status = %d, want 403", resp.StatusCode)
	}

	// Authorization header refused at cookie door.
	resp = doCookieDoorRequest(t, overviewURL, srv.URL, `{}`, ownerCookies, csrf, "Bearer "+ownerTok)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("authorization header at cookie door status = %d, want 400", resp.StatusCode)
	}

	// Procedure from another registry refused (404).
	otherURL := srv.URL + "/v1/admin/rpc/" + syncrpc.ProcPutSnapshot
	resp = doCookieDoorRequest(t, otherURL, srv.URL, `{}`, ownerCookies, csrf, "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("other registry proc status = %d, want 404", resp.StatusCode)
	}

	// Body too large refused (413) before reading into memory.
	bigBody := `{"userId":"local:member","suspended":true,"pad":"` + strings.Repeat("x", int(adminrpc.MaxSuspendBodyBytes)+100) + `"}`
	suspendURL := srv.URL + "/v1/admin/rpc/" + adminrpc.ProcSetUserSuspended
	resp = doCookieDoorRequest(t, suspendURL, srv.URL, bigBody, ownerCookies, csrf, "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized body status = %d, want 413", resp.StatusCode)
	}

	// Non-operator on ListAuditEvents refused (403) and cookies cleared.
	auditURL := srv.URL + "/v1/admin/rpc/" + adminrpc.ProcListAuditEvents
	resp = doCookieDoorRequest(t, auditURL, srv.URL, `{}`, memberCookies, csrf, "")
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-operator audit cookie door = %d body=%s, want 403", resp.StatusCode, body)
	}
	if cleared := cookiesByName(resp.Cookies())[adminAccessCookie]; cleared == nil || cleared.Value != "" {
		t.Fatalf("non-operator cookies not cleared: %v", resp.Cookies())
	}

	// Non-operator on GetOverview refused (403), cookies cleared, audited ONCE.
	resp = doCookieDoorRequest(t, overviewURL, srv.URL, `{}`, memberCookies, csrf, "")
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-operator overview = %d, want 403", resp.StatusCode)
	}
	if cleared := cookiesByName(resp.Cookies())[adminAccessCookie]; cleared == nil || cleared.Value != "" {
		t.Fatalf("non-operator cookies not cleared on overview: %v", resp.Cookies())
	}

	// Allowed owner call audited ONCE; denied member call audited ONCE.
	okResp := doCookieDoorRequest(t, overviewURL, srv.URL, `{}`, ownerCookies, csrf, "")
	okResp.Body.Close()
	if okResp.StatusCode != http.StatusOK {
		t.Fatalf("owner cookie door overview = %d, want 200", okResp.StatusCode)
	}
	events, err := st.LatestAuditEvents(50)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, ev := range events {
		counts[ev.Action]++
	}
	if counts["admin.overview.read"] != 1 {
		t.Fatalf("admin.overview.read count = %d, want 1", counts["admin.overview.read"])
	}
	if counts["admin.overview.denied"] != 1 {
		t.Fatalf("admin.overview.denied count = %d, want 1", counts["admin.overview.denied"])
	}
}

func TestAdminCookieDoorSharedUserRateLimit(t *testing.T) {
	cfg := Config{
		AuthMode:                   "token",
		Token:                      "break-glass-secret",
		SessionKey:                 "0123456789abcdef0123456789abcdef",
		HTTPUserRateLimitPerMinute: 3,
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	owner := createAdminSessionUser(t, st, "owner", operatorPassword, RoleOwner)
	ownerTok, err := issueSessionToken(cfg, owner.ID, "access", time.Hour, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	const csrf = "csrf-limit-token"
	ownerCookies := cookieSetForToken(ownerTok, csrf)
	overviewURL := srv.URL + "/v1/admin/rpc/" + adminrpc.ProcGetOverview

	// Limit is 3 per user: 1 legacy cookie + 1 cookie door + 1 /_fw/rpc bearer = 3, 4th = 429.
	oldReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/admin/overview", nil)
	for _, c := range ownerCookies {
		oldReq.AddCookie(c)
	}
	oldResp, err := http.DefaultClient.Do(oldReq)
	if err != nil {
		t.Fatal(err)
	}
	oldResp.Body.Close()
	if oldResp.StatusCode != http.StatusOK {
		t.Fatalf("legacy cookie overview = %d, want 200", oldResp.StatusCode)
	}
	doorResp := doCookieDoorRequest(t, overviewURL, srv.URL, `{}`, ownerCookies, csrf, "")
	doorResp.Body.Close()
	if doorResp.StatusCode != http.StatusOK {
		t.Fatalf("cookie door overview = %d, want 200", doorResp.StatusCode)
	}
	bearerResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+adminrpc.ProcGetOverview, `{}`, "", ownerTok)
	bearerResp.Body.Close()
	if bearerResp.StatusCode != http.StatusOK {
		t.Fatalf("wire bearer overview = %d, want 200", bearerResp.StatusCode)
	}
	fourth := doCookieDoorRequest(t, overviewURL, srv.URL, `{}`, ownerCookies, csrf, "")
	fourth.Body.Close()
	if fourth.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("4th request across shared user limiter = %d, want 429", fourth.StatusCode)
	}
}

// TestTransferPreviewDoesNotCompareBlankNames: households whose names are sealed
// have a blank name on the server, and two of them are not namesakes.
func TestTransferPreviewDoesNotCompareBlankNames(t *testing.T) {
	st, err := OpenStore(filepath.Join(t.TempDir(), "blank.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	now := time.Now().UTC()
	source := createAdminSessionUser(t, st, "src", operatorPassword, RoleMember)
	target := createAdminSessionUser(t, st, "dst", operatorPassword, RoleMember)
	for id, user := range map[string]string{"ws-src": source.ID, "ws-dst": target.ID} {
		if err := st.PutWorkspace(Workspace{ID: id, UserID: user, Name: "Any", Version: 1, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.db.Exec("UPDATE workspaces SET name = ''"); err != nil {
		t.Fatal(err)
	}
	preview, err := st.PreviewMigration(MigrateTransfer, source.ID, target.ID, "ws-src")
	if err != nil {
		t.Fatal(err)
	}
	for _, warning := range preview.Warnings {
		if strings.Contains(warning, "it will have two") {
			t.Errorf("blank names were taken for the same name: %q", warning)
		}
	}
}

func TestAdminWireMigrationPreviewHidesHouseholdName(t *testing.T) {
	cfg := Config{
		AuthMode:   "token",
		Token:      "break-glass-secret",
		SessionKey: "0123456789abcdef0123456789abcdef",
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	now := time.Now().UTC()
	srcUser := createAdminSessionUser(t, st, "src", operatorPassword, RoleMember)
	dstUser := createAdminSessionUser(t, st, "dst", operatorPassword, RoleMember)
	const srcName = "Secret Source Household"
	const dstName = "Secret Target Household"

	if err := st.PutWorkspace(Workspace{ID: "ws-src", UserID: srcUser.ID, Name: srcName, Version: 1, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	// Same name on target triggers transfer's duplicate-name warning!
	if err := st.PutWorkspace(Workspace{ID: "ws-dst-dup", UserID: dstUser.ID, Name: srcName, Version: 1, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutWorkspace(Workspace{ID: "ws-dst", UserID: dstUser.ID, Name: dstName, Version: 1, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSnapshot(Snapshot{
		UserID: srcUser.ID, WorkspaceID: "ws-src", Dataset: []byte(`{"tx":[{"id":"1","amt":10}]}`), Version: 1, UpdatedAt: now,
	}, 1<<20, 5); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSnapshot(Snapshot{
		UserID: dstUser.ID, WorkspaceID: "ws-dst", Dataset: []byte(`{"tx":[{"id":"2","amt":20}]}`), Version: 1, UpdatedAt: now,
	}, 1<<20, 5); err != nil {
		t.Fatal(err)
	}

	modes := []struct {
		mode string
		body string
	}{
		{"transfer", `{"mode":"transfer","sourceUserId":"` + srcUser.ID + `","targetUserId":"` + dstUser.ID + `","workspaceId":"ws-src"}`},
		{"replace", `{"mode":"replace","sourceUserId":"` + srcUser.ID + `","targetUserId":"` + dstUser.ID + `","workspaceId":"ws-src","targetWorkspaceId":"ws-dst"}`},
		{"merge", `{"mode":"merge","sourceUserId":"` + srcUser.ID + `","targetUserId":"` + dstUser.ID + `","workspaceId":"ws-src","targetWorkspaceId":"ws-dst","policy":"prefer-target"}`},
	}

	for _, tc := range modes {
		t.Run(tc.mode, func(t *testing.T) {
			// Legacy HTTP route still includes the name (unchanged contract).
			oldReq, _ := http.NewRequest(http.MethodPost, srv.URL+"/v1/admin/migrations/preview", bytes.NewBufferString(tc.body))
			oldReq.Header.Set("Content-Type", "application/json")
			oldReq.Header.Set("Authorization", "Bearer "+cfg.Token)
			oldResp, err := http.DefaultClient.Do(oldReq)
			if err != nil {
				t.Fatal(err)
			}
			oldBody, _ := io.ReadAll(oldResp.Body)
			oldResp.Body.Close()
			if !strings.Contains(string(oldBody), srcName) {
				t.Fatalf("legacy preview missing expected workspaceName: %s", oldBody)
			}

			// Wire preview must hide both names everywhere (fields and warnings).
			wireResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+adminrpc.ProcPreviewMigration, tc.body, "", cfg.Token)
			wireBody, _ := io.ReadAll(wireResp.Body)
			wireResp.Body.Close()
			if wireResp.StatusCode != http.StatusOK {
				t.Fatalf("wire preview status = %d body=%s", wireResp.StatusCode, wireBody)
			}
			for _, secret := range []string{srcName, dstName} {
				if strings.Contains(string(wireBody), secret) {
					t.Fatalf("wire preview (%s) leaked readable household name %q: %s", tc.mode, secret, wireBody)
				}
			}
			var parsed map[string]any
			if err := json.Unmarshal(wireBody, &parsed); err != nil {
				t.Fatal(err)
			}
			if _, has := parsed["workspaceName"]; has {
				t.Fatalf("wire preview (%s) contains workspaceName key: %s", tc.mode, wireBody)
			}
			if tc.mode == "transfer" {
				warns, _ := parsed["warnings"].([]any)
				if len(warns) == 0 {
					t.Fatalf("expected transfer duplicate-name warning without name: %s", wireBody)
				}
			}
		})
	}
}
