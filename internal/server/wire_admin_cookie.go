// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"net/http"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/adminrpc"
)

type adminProcMeta struct {
	action       string
	resource     string
	maxBodyBytes int64
	auditDenial  bool
}

// adminProcMetaTable maps every procedure in adminrpc.Registry to its audit
// metadata and request body limit for the cookie RPC door (/v1/admin/rpc/{name}).
func adminProcMetaTable() map[string]adminProcMeta {
	return map[string]adminProcMeta{
		adminrpc.ProcGetOverview:           {"admin.overview", "overview", adminrpc.MaxQueryBodyBytes, true},
		adminrpc.ProcListUsers:             {"admin.users", "users", adminrpc.MaxQueryBodyBytes, true},
		adminrpc.ProcCreateUser:            {"admin.user.create", "users", adminrpc.MaxCreateUserBodyBytes, true},
		adminrpc.ProcGetUser:               {"admin.user.detail", "user", adminrpc.MaxQueryBodyBytes, true},
		adminrpc.ProcGetUserUsage:          {"admin.user.usage", "user", adminrpc.MaxQueryBodyBytes, true},
		adminrpc.ProcUpdateUser:            {"admin.user.update", "user", adminrpc.MaxUpdateBodyBytes, true},
		adminrpc.ProcDeleteUser:            {"admin.user.delete", "user", adminrpc.MaxUpdateBodyBytes, true},
		adminrpc.ProcSetUserPlan:           {"admin.user.setPlan", "user", adminrpc.MaxUpdateBodyBytes, true},
		adminrpc.ProcRevokeUserSessions:    {"admin.user.revokeSessions", "user", adminrpc.MaxUpdateBodyBytes, true},
		adminrpc.ProcSetUserSuspended:      {"admin.user.suspend", "user", adminrpc.MaxSuspendBodyBytes, true},
		adminrpc.ProcGetUserAccess:         {"admin.user.access", "user", adminrpc.MaxQueryBodyBytes, true},
		adminrpc.ProcDeleteProvisionalUser: {"admin.user.delete_provisional", "user", adminrpc.MaxUpdateBodyBytes, true},
		adminrpc.ProcListPendingDevices:    {"admin.access.list", "pending_devices", adminrpc.MaxQueryBodyBytes, true},
		adminrpc.ProcApprovePendingDevice:  {"admin.access.approve", "pending_device", adminrpc.MaxUpdateBodyBytes, true},
		adminrpc.ProcRejectPendingDevice:   {"admin.access.reject", "pending_device", adminrpc.MaxUpdateBodyBytes, true},
		adminrpc.ProcAttachPendingDevice:   {"admin.access.attach", "pending_device", adminrpc.MaxUpdateBodyBytes, true},
		adminrpc.ProcReissuePendingDevice:  {"admin.access.reissue", "pending_device", adminrpc.MaxUpdateBodyBytes, true},
		adminrpc.ProcListDevices:           {"admin.device.list", "devices", adminrpc.MaxQueryBodyBytes, true},
		adminrpc.ProcGetUsage:              {"admin.usage", "usage", adminrpc.MaxQueryBodyBytes, true},
		adminrpc.ProcListAuditEvents:       {"admin.audit", "audit", adminrpc.MaxQueryBodyBytes, false},
		adminrpc.ProcPreviewMigration:      {"admin.migration.preview", "workspace", adminrpc.MaxMigrationBodyBytes, true},
		adminrpc.ProcCommitMigration:       {"admin.migration.commit", "workspace", adminrpc.MaxMigrationBodyBytes, true},
		adminrpc.ProcRollbackMigration:     {"admin.migration.rollback", "workspace", adminrpc.MaxMigrationBodyBytes, true},
	}
}

func adminMountHandler(cfg Config, mounts []wireMount, watchPing time.Duration) http.Handler {
	for _, m := range mounts {
		if m.server != nil && m.reg == adminrpc.Registry {
			return m.server.Wrap(wireRPCHandler(cfg, m.server, watchPing))
		}
	}
	return nil
}

// handleAdminCookieRPCPreflight allows only the same origins permitted on
// legacy operator cookie mutations.
func handleAdminCookieRPCPreflight(cfg Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !adminSessionOriginAllowed(w, r, cfg) {
			return
		}
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-CashFlux-CSRF, X-FW-Build, X-FW-Correlation-ID")
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		w.Header().Set("Access-Control-Expose-Headers", "X-CashFlux-CSRF, X-FW-Build, X-FW-Reload-Max, X-FW-Revalidate, Retry-After")
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleAdminCookieRPC serves POST /v1/admin/rpc/{name} as the HttpOnly cookie
// door onto adminrpc.Registry. It stays under /v1 so the access cookie keeps
// Path=/v1 and never leaves HttpOnly storage.
func handleAdminCookieRPC(cfg Config, store *Store, wireHandler http.Handler) http.HandlerFunc {
	allowed := adminProcMetaTable()
	// Restrict strictly to names present in adminrpc.Registry.
	registryNames := make(map[string]adminProcMeta, len(allowed))
	for _, name := range adminrpc.Registry.RPCNames() {
		if meta, ok := allowed[name]; ok {
			registryNames[name] = meta
		}
	}
	return func(w http.ResponseWriter, r *http.Request) {
		if !adminSessionOriginAllowed(w, r, cfg) {
			return
		}
		name := strings.TrimSpace(r.PathValue("name"))
		meta, ok := registryNames[name]
		if !ok || wireHandler == nil {
			writeErrorJSON(w, ErrorReasonNotFound, "rpc procedure not found")
			return
		}
		if len(r.Header.Values("Authorization")) > 0 {
			writeErrorJSON(w, ErrorReasonInvalidArgument, "authorization header is not allowed on the cookie rpc route")
			return
		}
		if !checkAdminCookieOriginCSRF(w, r, cfg) {
			return
		}
		if store == nil {
			writeErrorJSON(w, ErrorReasonFailedPrecondition, "store is not configured")
			return
		}
		user, ok := httpAdminCookieUser(r, cfg, store)
		if !ok {
			writeErrorJSON(w, ErrorReasonUnauthenticated, "operator session is missing or invalid")
			return
		}
		// Check operator authority before forwarding so non-operators (including
		// ListAuditEvents through cookies) get 403, cleared cookies, and exactly
		// one denial audit entry matching the legacy routes.
		authorized, _, authErr := adminOperatorAuthorized(user, cfg, store)
		if authErr != nil {
			writeErrorJSON(w, ErrorReasonInternal, "role lookup failed")
			return
		}
		if !authorized {
			if meta.auditDenial {
				auditFromRequest(r, store, user, meta.action+".denied", "admin", meta.resource)
			}
			clearAdminSessionCookies(w, requestIsSecure(r))
			msg := "admin access required"
			if !meta.auditDenial {
				msg = "owner access required"
			}
			writeErrorJSON(w, ErrorReasonPermissionDenied, msg)
			return
		}
		// Enforce the procedure's body limit before anything is read into memory.
		if meta.maxBodyBytes > 0 && r.ContentLength > meta.maxBodyBytes {
			writeErrorJSON(w, ErrorReasonPayloadTooLarge, "request body exceeds size limit")
			return
		}
		clone := r.Clone(r.Context())
		clone.URL.Path = "/_fw/rpc/" + name
		clone.URL.RawPath = ""
		clone.RequestURI = clone.URL.RequestURI()
		clone.Header = r.Header.Clone()
		clone.Header.Set("Authorization", "Bearer "+user.Token)
		clone.Header.Del("Cookie")
		if meta.maxBodyBytes > 0 && clone.Body != nil {
			clone.Body = http.MaxBytesReader(w, clone.Body, meta.maxBodyBytes)
		}
		// Clear Origin/Sec-Fetch-Site only when sameRequestOrigin already approved
		// a loopback alias so Werks's exact-match CSRF guard does not disagree.
		if origin := clone.Header.Get("Origin"); origin != "" && needsOriginBridge(origin, cfg) {
			clone.Header.Del("Origin")
			clone.Header.Del("Sec-Fetch-Site")
		}
		pw := &privateNoStoreWriter{ResponseWriter: w}
		wireHandler.ServeHTTP(pw, clone)
	}
}
