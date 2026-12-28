// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// operatorRequest sends a request with the session token of an account.
func operatorRequest(t *testing.T, cfg Config, store *Store, h http.Handler, userID, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	token := signedInAs(t, cfg, store, userID, sessionAccessTTL)
	return adminReq(t, h, method, path, token, body)
}

// operatorServer is a server with an owner, "cam", a listed admin, "listed", and two plain accounts,
// "member" and "viewer". Everybody has the same password, and the server's own token is "break-glass".
func operatorServer(t *testing.T) (http.Handler, Config, *Store) {
	t.Helper()
	store := openTestStore(t)
	createAdminSessionUser(t, store, "cam", operatorPassword, RoleOwner)
	listed := createAdminSessionUser(t, store, "listed", operatorPassword, RoleMember)
	createAdminSessionUser(t, store, "member", operatorPassword, RoleMember)
	createAdminSessionUser(t, store, "viewer", operatorPassword, RoleViewer)
	cfg := Config{AuthMode: "token", Token: "break-glass", SessionKey: "admin-session-test-key", AdminUserIDs: []string{listed.ID}, DataDir: t.TempDir(), Metrics: NewMetrics(), DevMode: true}
	return NewMux(cfg, store), cfg, store
}

const operatorPassword = "a-long-enough-password"

// operatorRoutes reads every route for operators out of the source, so that a new one is tested too.
func operatorRoutes(t *testing.T) [][2]string {
	t.Helper()
	// The doors to the console itself. They have their own rules and tests.
	open := map[string]bool{
		"GET /v1/admin/setup": true, "POST /v1/admin/setup": true,
		"POST /v1/admin/session/login": true, "POST /v1/admin/session/logout": true,
		// Mounted by NewServer (with Wire), not NewMux; tested by
		// TestAdminCookieDoorMatrixMatchesLegacyRoutes.
		"POST /v1/admin/rpc/{name}": true,
	}
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	route := regexp.MustCompile(`"(GET|HEAD|POST|PUT|PATCH|DELETE) (/v1/admin/[^"]*|/v1/audit|/metrics)"`)
	var routes [][2]string
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".go") || strings.HasSuffix(file.Name(), "_test.go") {
			continue
		}
		source, err := os.ReadFile(file.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range route.FindAllStringSubmatch(string(source), -1) {
			if !open[match[1]+" "+match[2]] {
				routes = append(routes, [2]string{match[1], match[2]})
			}
		}
	}
	if len(routes) < 25 {
		t.Fatalf("only %d routes were found: %v", len(routes), routes)
	}
	return routes
}

// Every route for operators answers one, and refuses a plain account, a suspended operator and nobody.
func TestOperatorRoutesAreForActiveOperators(t *testing.T) {
	for _, route := range operatorRoutes(t) {
		t.Run(route[0]+" "+route[1], func(t *testing.T) {
			h, cfg, store := operatorServer(t)
			cookies, _ := loginAdminSession(t, h, "listed", operatorPassword)
			all := []*http.Cookie{cookies[adminAccessCookie], cookies[adminRefreshCookie], cookies[adminCSRFCookie]}
			send := func(who string) *httptest.ResponseRecorder {
				path := strings.ReplaceAll(route[1], "{id}", "local:viewer")
				switch {
				case who == "":
					return adminReq(t, h, route[0], path, "", "{}")
				case who == "listed" && path != "/metrics":
					return adminSessionRequest(t, h, route[0], path, "{}", all, cookies[adminCSRFCookie].Value)
				default:
					return operatorRequest(t, cfg, store, h, "local:"+who, route[0], path, "{}")
				}
			}
			refused := func(code int) bool { return code == http.StatusForbidden || code == http.StatusUnauthorized }
			if w := send(""); !refused(w.Code) {
				t.Errorf("nobody: %d %s", w.Code, w.Body)
			}
			if route[1] != "/v1/audit" { // which gives everybody their own events
				if w := send("member"); !refused(w.Code) {
					t.Errorf("a plain account: %d %s", w.Code, w.Body)
				}
			}
			if err := store.SetUserSuspended("local:listed", true, time.Now().UTC()); err != nil {
				t.Fatal(err)
			}
			w := send("listed")
			if w.Code != http.StatusForbidden {
				t.Errorf("a suspended operator: %d %s", w.Code, w.Body)
			}
			if cleared := cookiesByName(w.Result().Cookies())[adminAccessCookie]; route[1] != "/metrics" && (cleared == nil || cleared.Value != "") {
				t.Errorf("the cookies of the console are left: %v", cleared)
			}
			if route[1] == "/v1/admin/session/refresh" { // which ended the session
				return
			}
			if err := store.SetUserSuspended("local:listed", false, time.Now().UTC()); err != nil {
				t.Fatal(err)
			}
			if w := send("listed"); refused(w.Code) {
				t.Errorf("an operator: %d %s", w.Code, w.Body)
			}
		})
	}
}

// A suspension holds from the next request on, and only somebody else lifts it.
func TestSuspendedOperatorsMayDoNothing(t *testing.T) {
	requests := []struct{ name, method, path, body string }{
		{"lift the suspension", http.MethodPost, "/v1/admin/users/{self}/suspend", `{"suspended":false}`},
		{"create an owner", http.MethodPost, "/v1/admin/users", `{"username":"second","password":"a-long-enough-password","role":"owner"}`},
		{"change a role", http.MethodPatch, "/v1/admin/users/local:member", `{"role":"viewer"}`},
		{"delete an account", http.MethodDelete, "/v1/admin/users/local:member", ""},
	}
	for _, who := range []string{"cam", "listed"} {
		for _, with := range []string{"token", "cookies"} {
			t.Run(who+" "+with, func(t *testing.T) {
				h, cfg, store := operatorServer(t)
				if err := store.SetUserRole("local:viewer", RoleOwner); err != nil { // so that cam is not the last
					t.Fatal(err)
				}
				self := "local:" + who
				cookies, _ := loginAdminSession(t, h, who, operatorPassword)
				all := []*http.Cookie{cookies[adminAccessCookie], cookies[adminRefreshCookie], cookies[adminCSRFCookie]}
				send := func(method, path, body string) int {
					path = strings.ReplaceAll(path, "{self}", self)
					if with == "token" {
						return operatorRequest(t, cfg, store, h, self, method, path, body).Code
					}
					return adminSessionRequest(t, h, method, path, body, all, cookies[adminCSRFCookie].Value).Code
				}
				for _, body := range []string{`{"suspended":true}`, `{"suspended":false}`} {
					if code := send(http.MethodPost, "/v1/admin/users/{self}/suspend", body); code != http.StatusPreconditionFailed {
						t.Errorf("their own suspension, %s: %d", body, code)
					}
				}
				if w := adminReq(t, h, http.MethodPost, "/v1/admin/users/"+self+"/suspend", "break-glass", `{"suspended":true}`); w.Code != http.StatusOK {
					t.Fatalf("suspend: %d %s", w.Code, w.Body)
				}
				want := http.StatusForbidden
				if with == "cookies" {
					want = http.StatusUnauthorized // the suspension has ended the sign-in of the browser
				}
				for _, r := range requests {
					if code := send(r.method, r.path, r.body); code != want {
						t.Errorf("%s: got %d, want %d", r.name, code, want)
					}
				}
				if suspended, err := store.IsUserSuspended(self); err != nil || !suspended {
					t.Errorf("suspended = %v, %v", suspended, err)
				}
				if _, found, err := store.GetUserByID("local:second"); err != nil || found {
					t.Errorf("an account was created: %v", err)
				}
				if member, found, err := store.GetUserByID("local:member"); err != nil || !found || member.Role != RoleMember {
					t.Errorf("the member is %+v, %v", member, err)
				}
				if w := adminReq(t, h, http.MethodPost, "/v1/admin/users/"+self+"/suspend", "break-glass", `{"suspended":false}`); w.Code != http.StatusOK {
					t.Fatalf("lift: %d %s", w.Code, w.Body)
				}
				if code := operatorRequest(t, cfg, store, h, self, http.MethodGet, "/v1/admin/overview", "").Code; code != http.StatusOK {
					t.Errorf("after the suspension: %d", code)
				}
			})
		}
	}
}

// The log of everybody is for operators, and a suspended one reads their own events only.
func TestSuspendedOperatorsReadTheirOwnEvents(t *testing.T) {
	h, cfg, store := operatorServer(t)
	if _, err := store.AppendAuditEvent(AuditEvent{ActorID: "somebody-else", Action: "test", TargetType: "user"}); err != nil {
		t.Fatal(err)
	}
	for _, suspended := range []bool{false, true} {
		if err := store.SetUserSuspended("local:listed", suspended, time.Now().UTC()); err != nil {
			t.Fatal(err)
		}
		log := operatorRequest(t, cfg, store, h, "local:listed", http.MethodGet, "/v1/audit", "").Body.String()
		if strings.Contains(log, "somebody-else") == suspended {
			t.Errorf("suspended %v: the log is %s", suspended, log)
		}
	}
}
