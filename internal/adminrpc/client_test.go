// SPDX-License-Identifier: MIT

package adminrpc

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestRegistryContainsAllProcedures(t *testing.T) {
	want := []string{
		ProcGetOverview,
		ProcListUsers,
		ProcCreateUser,
		ProcGetUser,
		ProcGetUserUsage,
		ProcUpdateUser,
		ProcDeleteUser,
		ProcSetUserPlan,
		ProcRevokeUserSessions,
		ProcSetUserSuspended,
		ProcGetUserAccess,
		ProcDeleteProvisionalUser,
		ProcListPendingDevices,
		ProcApprovePendingDevice,
		ProcRejectPendingDevice,
		ProcAttachPendingDevice,
		ProcReissuePendingDevice,
		ProcListDevices,
		ProcGetUsage,
		ProcListAuditEvents,
		ProcPreviewMigration,
		ProcCommitMigration,
		ProcRollbackMigration,
	}
	got := Registry.RPCNames()
	if len(got) != len(want) {
		t.Fatalf("registry has %d procedures, want %d: %v", len(got), len(want), got)
	}
	seen := make(map[string]bool, len(got))
	for _, name := range got {
		seen[name] = true
	}
	for _, name := range want {
		if !seen[name] {
			t.Fatalf("missing procedure %q from registry", name)
		}
	}
}

func TestWorkspaceInfoExcludesReadableName(t *testing.T) {
	typ := reflect.TypeOf(WorkspaceInfo{})
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		tag := strings.ToLower(strings.Split(f.Tag.Get("json"), ",")[0])
		if strings.EqualFold(f.Name, "name") || tag == "name" || strings.Contains(tag, "name") {
			t.Fatalf("WorkspaceInfo must not expose readable household name field %q (json %q)", f.Name, f.Tag.Get("json"))
		}
	}
	raw, err := json.Marshal(WorkspaceInfo{
		WorkspaceID: "ws-1",
		Deleted:     false,
		Version:     3,
		UpdatedAt:   "2026-12-24T00:00:00Z",
		DeviceID:    "dev-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if _, has := fields["name"]; has {
		t.Fatalf("marshaled WorkspaceInfo contains name field: %s", raw)
	}
}

func TestMigrationPreviewExcludesReadableName(t *testing.T) {
	typ := reflect.TypeOf(MigrationPreviewResponse{})
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		tag := strings.ToLower(strings.Split(f.Tag.Get("json"), ",")[0])
		if strings.Contains(strings.ToLower(f.Name), "name") || strings.Contains(tag, "name") {
			t.Fatalf("MigrationPreviewResponse must not expose readable household name field %q (json %q)", f.Name, f.Tag.Get("json"))
		}
	}
}

func TestClientUnauthorizedRetryAndNoNetworkRetry(t *testing.T) {
	attempts := 0
	var gotCSRF []string
	csrf := "csrf-1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		gotCSRF = append(gotCSRF, r.Header.Get("X-CashFlux-CSRF"))
		if attempts == 1 {
			w.Header().Set("X-CashFlux-CSRF", "csrf-2")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"status":401,"code":"unauthenticated","message":"expired"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"totalUsers":7}`))
	}))
	defer srv.Close()

	refreshed := 0
	c := NewClient(srv.URL, nil,
		WithPathPrefix("/v1/admin/rpc/"),
		WithHeaderFunc(func() map[string]string { return map[string]string{"X-CashFlux-CSRF": csrf} }),
		WithResponseHeaderFunc(func(h http.Header) {
			if v := h.Get("X-CashFlux-CSRF"); v != "" {
				csrf = v
			}
		}),
		WithUnauthorizedRetry(func() bool {
			refreshed++
			return true
		}),
	)
	ov, err := c.GetOverview(context.Background())
	if err != nil || ov.TotalUsers != 7 || attempts != 2 || refreshed != 1 {
		t.Fatalf("ov=%+v err=%v attempts=%d refreshed=%d", ov, err, attempts, refreshed)
	}
	if len(gotCSRF) != 2 || gotCSRF[0] != "csrf-1" || gotCSRF[1] != "csrf-2" {
		t.Fatalf("CSRF headers = %v, want [csrf-1 csrf-2]", gotCSRF)
	}

	// Lost connection must NOT trigger retry callback.
	srv.Close()
	refreshed = 0
	if _, err := c.DeleteUser(context.Background(), "u1"); err == nil {
		t.Fatal("expected network error")
	}
	if refreshed != 0 {
		t.Fatalf("network error triggered retry callback %d times, want 0", refreshed)
	}
}

func TestClientSendsBearerAndClassifiesErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		code   string
		want   error
	}{
		{name: "unauthenticated", status: http.StatusUnauthorized, code: "unauthenticated", want: ErrUnauthenticated},
		{name: "forbidden", status: http.StatusForbidden, code: "permission_denied", want: ErrForbidden},
		{name: "not found", status: http.StatusNotFound, code: "not_found", want: ErrNotFound},
		{name: "precondition", status: http.StatusPreconditionFailed, code: "failed_precondition", want: ErrPreconditionFailed},
		{name: "rate limited", status: http.StatusTooManyRequests, code: "resource_exhausted", want: ErrRateLimited},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotAuth string
			var gotPath string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotAuth = r.Header.Get("Authorization")
				gotPath = r.URL.Path
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"status":  tc.status,
					"code":    tc.code,
					"message": "refused",
				})
			}))
			defer srv.Close()
			c := NewClient(srv.URL, func() string { return "tok-secret" }, WithBuildVersion("1.2.3"))
			_, err := c.GetOverview(context.Background())
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if gotAuth != "Bearer tok-secret" {
				t.Fatalf("Authorization = %q, want Bearer tok-secret", gotAuth)
			}
			if gotPath != "/_fw/rpc/"+ProcGetOverview {
				t.Fatalf("path = %q, want /_fw/rpc/%s", gotPath, ProcGetOverview)
			}
		})
	}
}
