// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/adminrpc"
)

type adminMatrixSpec struct {
	method string
	path   string
	body   string
}

// adminProcParitySpecs maps every procedure in adminrpc.Registry to its legacy
// HTTP route so the matrix test covers the entire contract automatically.
func adminProcParitySpecs() map[string]adminMatrixSpec {
	return map[string]adminMatrixSpec{
		adminrpc.ProcGetOverview:           {http.MethodGet, "/v1/admin/overview", `{}`},
		adminrpc.ProcListUsers:             {http.MethodGet, "/v1/admin/users", `{}`},
		adminrpc.ProcCreateUser:            {http.MethodPost, "/v1/admin/users", `{}`},
		adminrpc.ProcGetUser:               {http.MethodGet, "/v1/admin/users/local:viewer", `{"userId":"local:viewer"}`},
		adminrpc.ProcGetUserUsage:          {http.MethodGet, "/v1/admin/users/local:viewer/usage", `{"userId":"local:viewer"}`},
		adminrpc.ProcUpdateUser:            {http.MethodPatch, "/v1/admin/users/local:viewer", `{"userId":"local:viewer"}`},
		adminrpc.ProcDeleteUser:            {http.MethodDelete, "/v1/admin/users/local:viewer", `{"userId":"local:viewer"}`},
		adminrpc.ProcSetUserPlan:           {http.MethodPost, "/v1/admin/users/local:viewer/plan", `{"userId":"local:viewer"}`},
		adminrpc.ProcRevokeUserSessions:    {http.MethodPost, "/v1/admin/users/local:viewer/revoke-sessions", `{"userId":"local:viewer"}`},
		adminrpc.ProcSetUserSuspended:      {http.MethodPost, "/v1/admin/users/local:viewer/suspend", `{"userId":"local:viewer"}`},
		adminrpc.ProcGetUserAccess:         {http.MethodGet, "/v1/admin/users/local:viewer/access", `{"userId":"local:viewer"}`},
		adminrpc.ProcDeleteProvisionalUser: {http.MethodDelete, "/v1/admin/users/local:viewer/provisional", `{"userId":"local:viewer"}`},
		adminrpc.ProcListPendingDevices:    {http.MethodGet, "/v1/admin/pending-devices", `{}`},
		adminrpc.ProcApprovePendingDevice:  {http.MethodPost, "/v1/admin/pending-devices/missing-dev/approve", `{"deviceId":"missing-dev"}`},
		adminrpc.ProcRejectPendingDevice:   {http.MethodPost, "/v1/admin/pending-devices/missing-dev/reject", `{"deviceId":"missing-dev"}`},
		adminrpc.ProcAttachPendingDevice:   {http.MethodPost, "/v1/admin/pending-devices/missing-dev/attach", `{"deviceId":"missing-dev","userId":"local:viewer"}`},
		adminrpc.ProcReissuePendingDevice:  {http.MethodPost, "/v1/admin/pending-devices/missing-dev/reissue", `{"deviceId":"missing-dev"}`},
		adminrpc.ProcListDevices:           {http.MethodGet, "/v1/admin/devices", `{}`},
		adminrpc.ProcGetUsage:              {http.MethodGet, "/v1/admin/usage", `{}`},
		adminrpc.ProcListAuditEvents:       {http.MethodGet, "/v1/audit", `{}`},
		adminrpc.ProcPreviewMigration:      {http.MethodPost, "/v1/admin/migrations/preview", `{"sourceUserId":"local:viewer","targetUserId":"local:member","workspaceId":"ws-none"}`},
		adminrpc.ProcCommitMigration:       {http.MethodPost, "/v1/admin/migrations/commit", `{"sourceUserId":"local:viewer","targetUserId":"local:member","workspaceId":"ws-none","confirm":"ws-none"}`},
		adminrpc.ProcRollbackMigration:     {http.MethodPost, "/v1/admin/migrations/rollback", `{"userId":"local:viewer","workspaceId":"ws-none","version":1,"confirm":"ws-none"}`},
	}
}

type adminTestActors struct {
	owner        string
	admin        string
	member       string
	payer        string
	viewer       string
	suspended    string
	deleted      string
	endedSession string
	expired      string
	static       string
}

func setupAdminParityActors(t *testing.T, cfg Config, st *Store) adminTestActors {
	t.Helper()
	now := time.Now().UTC()
	owner := createAdminSessionUser(t, st, "owner", operatorPassword, RoleOwner)
	admin := createAdminSessionUser(t, st, "listed", operatorPassword, RoleMember)
	member := createAdminSessionUser(t, st, "member", operatorPassword, RoleMember)
	payer := createAdminSessionUser(t, st, "payer", operatorPassword, RoleMember)
	viewer := createAdminSessionUser(t, st, "viewer", operatorPassword, RoleViewer)
	suspended := createAdminSessionUser(t, st, "suspadmin", operatorPassword, RoleMember)
	deleted := createAdminSessionUser(t, st, "deladmin", operatorPassword, RoleMember)
	ended := createAdminSessionUser(t, st, "endedadmin", operatorPassword, RoleMember)
	if err := st.PutSubscription(Subscription{
		UserID: payer.ID, Provider: "stripe", ProviderCustomer: "cus_p", ProviderSubscription: "sub_p",
		Status: "active", Plan: planAnnual, CurrentPeriodEnd: now.Add(24 * time.Hour), UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserSuspended(suspended.ID, true, now); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DeleteAccount(deleted.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.RevokeRefreshSessionsForUser(ended.ID, now); err != nil {
		t.Fatal(err)
	}
	tok := func(id string, ttl time.Duration) string {
		s, err := issueSessionToken(cfg, id, "access", ttl, now)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	return adminTestActors{
		owner:        tok(owner.ID, time.Hour),
		admin:        tok(admin.ID, time.Hour),
		member:       tok(member.ID, time.Hour),
		payer:        tok(payer.ID, time.Hour),
		viewer:       tok(viewer.ID, time.Hour),
		suspended:    tok(suspended.ID, time.Hour),
		deleted:      tok(deleted.ID, time.Hour),
		endedSession: tok(ended.ID, time.Hour),
		expired:      tok(admin.ID, -time.Minute),
		static:       cfg.Token,
	}
}

func isAuthRefused(code int) bool {
	return code == http.StatusUnauthorized || code == http.StatusForbidden
}

// TestAdminWireAuthMatrixMatchesLegacyRoutes pulls every procedure from
// adminrpc.Registry (never a hand-copied list) and verifies that every actor
// gets the exact same allow/refuse outcome as the legacy HTTP route.
func TestAdminWireAuthMatrixMatchesLegacyRoutes(t *testing.T) {
	specs := adminProcParitySpecs()
	regNames := adminrpc.Registry.RPCNames()
	for _, name := range regNames {
		if _, ok := specs[name]; !ok {
			t.Fatalf("adminrpc procedure %q has no parity rule in TestAdminWireAuthMatrixMatchesLegacyRoutes", name)
		}
	}
	if len(specs) != len(regNames) {
		t.Fatalf("parity spec has %d entries, registry has %d", len(specs), len(regNames))
	}

	cfg := Config{
		AuthMode:     "token",
		Token:        "break-glass-secret",
		SessionKey:   "0123456789abcdef0123456789abcdef",
		AdminUserIDs: []string{"local:listed", "local:suspadmin", "local:deladmin", "local:endedadmin"},
		AppOrigin:    "https://console.example.test",
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	actors := setupAdminParityActors(t, cfg, st)

	actorList := []struct {
		name  string
		token string
	}{
		{"nobody", ""},
		{"member", actors.member},
		{"payer", actors.payer},
		{"viewer", actors.viewer},
		{"suspended_admin", actors.suspended},
		{"deleted_admin", actors.deleted},
		{"ended_admin_session", actors.endedSession},
		{"expired_admin", actors.expired},
		{"admin", actors.admin},
		{"owner", actors.owner},
		{"static_token", actors.static},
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
				ensureViewer()
				oldReq, err := http.NewRequest(spec.method, srv.URL+spec.path, strings.NewReader(spec.body))
				if err != nil {
					t.Fatal(err)
				}
				oldReq.Header.Set("Content-Type", "application/json")
				if actor.token != "" {
					oldReq.Header.Set("Authorization", "Bearer "+actor.token)
				}
				oldResp, err := http.DefaultClient.Do(oldReq)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = io.Copy(io.Discard, oldResp.Body)
				oldResp.Body.Close()

				ensureViewer()
				wireResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+procName, spec.body, "", actor.token)
				_, _ = io.Copy(io.Discard, wireResp.Body)
				wireResp.Body.Close()

				if cc := wireResp.Header.Get("Cache-Control"); cc != "private, no-store" {
					t.Errorf("%s Cache-Control = %q, want private, no-store", actor.name, cc)
				}
				if isAuthRefused(oldResp.StatusCode) != isAuthRefused(wireResp.StatusCode) {
					t.Errorf("%s auth mismatch: old=%d wire=%d", actor.name, oldResp.StatusCode, wireResp.StatusCode)
				}
				if oldResp.StatusCode != wireResp.StatusCode {
					t.Errorf("%s status mismatch: old=%d wire=%d", actor.name, oldResp.StatusCode, wireResp.StatusCode)
				}
			}
		})
	}
}

func TestAdminWireRejectsCookies(t *testing.T) {
	cfg := Config{
		AuthMode:   "token",
		Token:      "break-glass-secret",
		SessionKey: "0123456789abcdef0123456789abcdef",
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	createAdminSessionUser(t, st, "owner", operatorPassword, RoleOwner)

	loginBody := `{"username":"owner","password":"` + operatorPassword + `"}`
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/v1/admin/session/login", strings.NewReader(loginBody))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	loginResp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer loginResp.Body.Close()
	if loginResp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d", loginResp.StatusCode)
	}
	cookies := loginResp.Cookies()
	if len(cookies) == 0 {
		t.Fatal("expected session cookies")
	}

	// Cookie only (no Authorization header) must be rejected on Wire.
	for _, procName := range adminrpc.Registry.RPCNames() {
		wireReq, err := http.NewRequest(http.MethodPost, srv.URL+"/_fw/rpc/"+procName, strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		wireReq.Header.Set("Content-Type", "application/json")
		for _, c := range cookies {
			wireReq.AddCookie(c)
		}
		resp, err := http.DefaultClient.Do(wireReq)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s accepted cookie-only auth: status %d", procName, resp.StatusCode)
		}
	}
}

func TestAdminWireAccessViewHidesHouseholdName(t *testing.T) {
	cfg := Config{
		AuthMode:   "token",
		Token:      "break-glass-secret",
		SessionKey: "0123456789abcdef0123456789abcdef",
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	now := time.Now().UTC()
	owner := createAdminSessionUser(t, st, "owner", operatorPassword, RoleOwner)
	if err := st.PutWorkspace(Workspace{
		ID: "ws-secret-0123456789", UserID: owner.ID, Name: "Secret Family Budget",
		Version: 4, UpdatedAt: now, DeviceID: "dev-1",
	}); err != nil {
		t.Fatal(err)
	}

	// Old HTTP route still returns the readable name.
	oldReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/v1/admin/users/"+owner.ID+"/access", nil)
	oldReq.Header.Set("Authorization", "Bearer "+cfg.Token)
	oldResp, err := http.DefaultClient.Do(oldReq)
	if err != nil {
		t.Fatal(err)
	}
	oldBody, _ := io.ReadAll(oldResp.Body)
	oldResp.Body.Close()
	if !strings.Contains(string(oldBody), "Secret Family Budget") {
		t.Fatalf("legacy route should still contain name, got %s", oldBody)
	}

	// New Wire route must omit readable household names completely.
	wireResp := postRawRPC(t, srv.URL+"/_fw/rpc/"+adminrpc.ProcGetUserAccess, `{"userId":"`+owner.ID+`"}`, "", cfg.Token)
	wireBody, _ := io.ReadAll(wireResp.Body)
	wireResp.Body.Close()
	if wireResp.StatusCode != http.StatusOK {
		t.Fatalf("wire access status = %d body=%s", wireResp.StatusCode, wireBody)
	}
	if strings.Contains(string(wireBody), "Secret Family Budget") {
		t.Fatalf("wire access leaked readable household name: %s", wireBody)
	}
	var parsed map[string]any
	if err := json.Unmarshal(wireBody, &parsed); err != nil {
		t.Fatal(err)
	}
	wsList, _ := parsed["workspaces"].([]any)
	if len(wsList) != 1 {
		t.Fatalf("workspaces = %v", parsed["workspaces"])
	}
	ws, _ := wsList[0].(map[string]any)
	if _, hasName := ws["name"]; hasName {
		t.Fatalf("wire access workspace contains name key: %v", ws)
	}
}

func TestAdminWireSecretsNeverLoggedAtDebug(t *testing.T) {
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	cfg := Config{
		AuthMode:   "token",
		Token:      "super-secret-static-admin-token",
		SessionKey: "0123456789abcdef0123456789abcdef",
		Logger:     logger,
	}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	now := time.Now().UTC()
	password := "VerySecretPassword!987"
	client := adminrpc.NewClient(srv.URL, func() string { return cfg.Token })
	ctx := context.Background()

	created, err := client.CreateUser(ctx, adminrpc.CreateUserRequest{
		Username: "audit-bob", Password: password, Role: RoleMember,
	})
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	devID, _, err := st.MintPendingDevice("Phone", now)
	if err != nil {
		t.Fatal(err)
	}
	approved, err := client.ApprovePendingDevice(ctx, devID)
	if err != nil {
		t.Fatalf("ApprovePendingDevice: %v", err)
	}
	if _, err := client.AttachPendingDevice(ctx, adminrpc.AttachDeviceRequest{DeviceID: "missing", UserID: created.ID}); !errors.Is(err, adminrpc.ErrPreconditionFailed) {
		t.Fatalf("expected precondition failed, got %v", err)
	}
	logs := logBuf.String()
	for _, secret := range []string{cfg.Token, password, created.RecoveryCode, approved.PairingCode} {
		if secret != "" && strings.Contains(logs, secret) {
			t.Fatalf("debug logs leaked secret %q: %s", secret, logs)
		}
	}
	events, err := st.LatestAuditEvents(50)
	if err != nil {
		t.Fatal(err)
	}
	auditJSON, _ := json.Marshal(events)
	for _, secret := range []string{cfg.Token, password, created.RecoveryCode, approved.PairingCode} {
		if secret != "" && strings.Contains(string(auditJSON), secret) {
			t.Fatalf("audit log leaked secret %q: %s", secret, auditJSON)
		}
	}
}
