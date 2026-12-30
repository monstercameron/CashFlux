// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

const suspendBody, liftBody = `{"suspended":true}`, `{"suspended":false}`

func newAccount(role string) string {
	return `{"username":"second","password":"` + operatorPassword + `","role":"` + role + `"}`
}

// Everything that makes, changes or removes an owner takes an owner or the server's own token. A listed
// admin does the same with every other account.
func TestOnlyOwnersChangeOwners(t *testing.T) {
	const patch, post, del, users = http.MethodPatch, http.MethodPost, http.MethodDelete, "/v1/admin/users"
	for _, test := range []struct{ name, method, path, body, target string }{
		{"make an owner", post, users, newAccount(RoleOwner), "local:second"},
		{"promote", patch, users + "/local:member", `{"role":"owner"}`, "local:member"},
		{"promote with a name", patch, users + "/local:member", `{"username":"boss","role":"owner"}`, "local:member"},
		{"promote the listed admin", patch, users + "/local:listed", `{"role":"owner"}`, "local:listed"},
		{"demote", patch, users + "/local:other", `{"role":"member"}`, "local:other"},
		{"rename", patch, users + "/local:other", `{"username":"renamed"}`, "local:other"},
		{"suspend", post, users + "/local:other/suspend", suspendBody, "local:other"},
		{"lift the suspension", post, users + "/local:away/suspend", liftBody, "local:away"},
		{"delete", del, users + "/local:other", "", "local:other"},
	} {
		for _, who := range []string{"listed", "cam", "the server's token"} {
			t.Run(test.name+", "+who, func(t *testing.T) {
				h, cfg, store := operatorServer(t)
				createAdminSessionUser(t, store, "other", operatorPassword, RoleOwner)
				createAdminSessionUser(t, store, "away", operatorPassword, RoleOwner)
				if err := store.SetUserSuspended("local:away", true, time.Now().UTC()); err != nil {
					t.Fatal(err)
				}
				state := func() (User, bool) {
					user, _, err := store.GetUserByID(test.target)
					if err != nil {
						t.Fatal(err)
					}
					suspended, err := store.IsUserSuspended(test.target)
					if err != nil {
						t.Fatal(err)
					}
					return user, suspended
				}
				user, suspended := state()
				var w *httptest.ResponseRecorder
				if who == "the server's token" {
					w = adminReq(t, h, test.method, test.path, cfg.Token, test.body)
				} else {
					w = operatorRequest(t, cfg, store, h, "local:"+who, test.method, test.path, test.body)
				}
				want := http.StatusOK
				if who == "listed" {
					want = http.StatusForbidden
				}
				if w.Code != want {
					t.Fatalf("got %d %s, want %d", w.Code, w.Body, want)
				}
				after, afterSuspended := state()
				if changed := after != user || afterSuspended != suspended; changed != (want == http.StatusOK) {
					t.Errorf("the account was %+v (suspended %v) and is %+v (suspended %v)", user, suspended, after, afterSuspended)
				}
			})
		}
	}
	for _, test := range []struct{ name, method, path, body string }{
		{"make a member", post, users, newAccount(RoleMember)},
		{"change a role", patch, users + "/local:member", `{"role":"viewer"}`},
		{"rename", patch, users + "/local:member", `{"username":"renamed"}`},
		{"suspend", post, users + "/local:member/suspend", suspendBody},
		{"delete", del, users + "/local:member", ""},
	} {
		t.Run("a listed admin: "+test.name, func(t *testing.T) {
			h, cfg, store := operatorServer(t)
			if w := operatorRequest(t, cfg, store, h, "local:listed", test.method, test.path, test.body); w.Code != http.StatusOK {
				t.Errorf("got %d %s", w.Code, w.Body)
			}
		})
	}
}

// The last owner who can sign in cannot be deleted or demoted, whoever asks. A suspended owner does
// not count. The server's static token may temporarily suspend the sole active owner (and reinstate
// them), while non-token callers cannot.
func TestTheLastActiveOwnerStays(t *testing.T) {
	for _, test := range []struct{ name, method, path, body string }{
		{"demote", http.MethodPatch, "/v1/admin/users/local:cam", `{"role":"member"}`},
		{"delete", http.MethodDelete, "/v1/admin/users/local:cam", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, cfg, store := operatorServer(t)
			createAdminSessionUser(t, store, "away", operatorPassword, RoleOwner)
			if err := store.SetUserSuspended("local:away", true, time.Now().UTC()); err != nil {
				t.Fatal(err)
			}
			if w := adminReq(t, h, test.method, test.path, cfg.Token, test.body); w.Code != http.StatusPreconditionFailed {
				t.Errorf("got %d %s", w.Code, w.Body)
			}
			user, found, err := store.GetUserByID("local:cam")
			if err != nil || !found || user.Role != RoleOwner {
				t.Errorf("the owner is %+v, %v", user, err)
			}
			if suspended, err := store.IsUserSuspended("local:cam"); err != nil || suspended {
				t.Errorf("suspended = %v, %v", suspended, err)
			}
			if w := adminReq(t, h, http.MethodPost, "/v1/admin/users/local:away/suspend", cfg.Token, liftBody); w.Code != http.StatusOK {
				t.Fatalf("lift: %d %s", w.Code, w.Body)
			}
			if w := adminReq(t, h, test.method, test.path, cfg.Token, test.body); w.Code != http.StatusOK {
				t.Errorf("with another owner: %d %s", w.Code, w.Body)
			}
		})
	}
	t.Run("suspend with token is allowed and reversible", func(t *testing.T) {
		h, cfg, store := operatorServer(t)
		if w := adminReq(t, h, http.MethodPost, "/v1/admin/users/local:cam/suspend", cfg.Token, suspendBody); w.Code != http.StatusOK {
			t.Fatalf("suspend with token: got %d %s, want 200", w.Code, w.Body)
		}
		if suspended, err := store.IsUserSuspended("local:cam"); err != nil || !suspended {
			t.Fatalf("suspended = %v, %v; want true", suspended, err)
		}
		if w := adminReq(t, h, http.MethodPost, "/v1/admin/users/local:cam/suspend", cfg.Token, liftBody); w.Code != http.StatusOK {
			t.Fatalf("reinstate with token: got %d %s, want 200", w.Code, w.Body)
		}
		if suspended, err := store.IsUserSuspended("local:cam"); err != nil || suspended {
			t.Fatalf("suspended after reinstate = %v, %v; want false", suspended, err)
		}
	})
}

// Owners who demote or suspend each other at the same moment leave one of them.
func TestTwoOwnersAtOnceLeaveOne(t *testing.T) {
	for _, test := range []struct{ name, method, suffix, body string }{
		{"demote", http.MethodPatch, "", `{"role":"member"}`},
		{"suspend", http.MethodPost, "/suspend", suspendBody},
		{"delete", http.MethodDelete, "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, cfg, store := operatorServer(t)
			createAdminSessionUser(t, store, "other", operatorPassword, RoleOwner)
			var wait sync.WaitGroup
			for _, pair := range [][2]string{{"local:cam", "local:other"}, {"local:other", "local:cam"}} {
				wait.Go(func() {
					operatorRequest(t, cfg, store, h, pair[0], test.method, "/v1/admin/users/"+pair[1]+test.suffix, test.body)
				})
			}
			wait.Wait()
			var active int
			if err := store.db.QueryRow(`SELECT COUNT(*) FROM users WHERE role = ? AND suspended_at = ''`, RoleOwner).Scan(&active); err != nil || active != 1 {
				t.Errorf("%d active owners are left, %v", active, err)
			}
		})
	}
}

// A server whose only admins are listed in its settings gets its first owner from one of them, and from
// then on owners are for owners.
func TestAListedAdminMakesTheFirstOwner(t *testing.T) {
	for _, test := range []struct{ name, method, path, body, owner string }{
		{"themselves", http.MethodPatch, "/v1/admin/users/local:listed", `{"role":"owner"}`, "local:listed"},
		{"another account", http.MethodPatch, "/v1/admin/users/local:member", `{"role":"owner"}`, "local:member"},
		{"a new account", http.MethodPost, "/v1/admin/users", newAccount(RoleOwner), "local:second"},
	} {
		t.Run(test.name, func(t *testing.T) {
			store := openTestStore(t)
			createAdminSessionUser(t, store, "listed", operatorPassword, RoleMember)
			createAdminSessionUser(t, store, "member", operatorPassword, RoleMember)
			createAdminSessionUser(t, store, "third", operatorPassword, RoleMember)
			cfg := Config{AuthMode: "oauth", SessionKey: "admin-session-test-key", AdminUserIDs: []string{"local:listed"}, Metrics: NewMetrics()}
			h := NewMux(cfg, store)
			if w := operatorRequest(t, cfg, store, h, "local:member", test.method, test.path, test.body); w.Code != http.StatusForbidden {
				t.Errorf("a plain account: %d %s", w.Code, w.Body)
			}
			if w := operatorRequest(t, cfg, store, h, "local:listed", test.method, test.path, test.body); w.Code != http.StatusOK {
				t.Fatalf("the first owner: %d %s", w.Code, w.Body)
			}
			if role, err := store.UserRole(test.owner); err != nil || role != RoleOwner {
				t.Errorf("the account is %q, %v", role, err)
			}
			want := http.StatusForbidden
			if test.owner == "local:listed" {
				want = http.StatusOK // who is an owner now
			}
			if w := operatorRequest(t, cfg, store, h, "local:listed", http.MethodPatch, "/v1/admin/users/local:third", `{"role":"owner"}`); w.Code != want {
				t.Errorf("the second owner: %d %s, want %d", w.Code, w.Body, want)
			}
		})
	}
}

// People delete their own account, but the last active owner not while others are left without one.
func TestTheLastOwnerDeletesTheirAccountLast(t *testing.T) {
	h, cfg, store := operatorServer(t)
	for _, step := range []struct {
		who  string
		want int
	}{
		{"cam", http.StatusPreconditionFailed},
		{"member", http.StatusNoContent},
		{"listed", http.StatusNoContent},
		{"cam", http.StatusPreconditionFailed},
		{"viewer", http.StatusNoContent},
		{"cam", http.StatusNoContent},
	} {
		if w := operatorRequest(t, cfg, store, h, "local:"+step.who, http.MethodDelete, "/v1/account", ""); w.Code != step.want {
			t.Errorf("%s: got %d %s, want %d", step.who, w.Code, w.Body, step.want)
		}
	}
	if users, err := store.ListUsers(10, 0); err != nil || len(users) != 0 {
		t.Errorf("left are %+v, %v", users, err)
	}
}
