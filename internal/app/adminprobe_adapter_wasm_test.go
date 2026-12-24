// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/screens"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

// adminServer answers in place of the server and notes what it was asked. It has the users of its
// overview, or it repeats itself: the same two users to every question, and always more of them.
type adminServer struct {
	repeats        bool
	mu             sync.Mutex
	asked          []string
	credentials    []string
	overviewStatus int
	usersStatus    int
}

func (s *adminServer) RoundTrip(r *http.Request) (*http.Response, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, r.URL.RequestURI())
	s.credentials = append(s.credentials, r.Header.Get("Authorization"))
	status, body := http.StatusOK, `[]`
	switch r.URL.Path {
	case "/v1/admin/overview":
		status, body = s.overviewStatus, `{"totalUsers":70}`
	case "/v1/admin/users":
		status, body = s.usersStatus, s.users(r.URL.Query())
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
}

func (s *adminServer) users(asked url.Values) string {
	all := []map[string]any{
		{"id": "user-0001", "username": "sam", "role": "owner", "workspaces": 1},
		{"id": "user-0002", "provider": "device", "role": "member", "workspaces": 1, "suspended": true},
	}
	from, to := 0, len(all)
	if !s.repeats {
		for n := len(all) + 1; n <= 70; n++ {
			all = append(all, map[string]any{"id": fmt.Sprintf("user-%04d", n), "role": "member", "workspaces": 1})
		}
		offset, _ := strconv.Atoi(asked.Get("offset"))
		limit, _ := strconv.Atoi(asked.Get("limit"))
		from = min(offset, len(all))
		to = min(from+limit, len(all))
	}
	body, _ := json.Marshal(map[string]any{"hasMore": s.repeats || to < len(all), "users": all[from:to]})
	return string(body)
}

func (s *adminServer) requests() (asked, credentials []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.asked), slices.Clone(s.credentials)
}

// connectAdmin opens an empty household that is signed in to server with a session.
func connectAdmin(t *testing.T, server *adminServer) {
	t.Helper()
	app, err := appstate.New(&bytes.Buffer{}, false)
	if err != nil {
		t.Fatal(err)
	}
	oldApp, oldPrefs := appstate.Default, uistate.LoadPrefs()
	oldOrigin := browserstore.GetString(uistate.AuthAccessTokenOriginKey)
	oldToken, oldTransport := browserstore.GetString(uistate.AuthAccessTokenKey), http.DefaultClient.Transport
	appstate.Default = app
	t.Cleanup(func() {
		_ = uistate.PersistPrefs(oldPrefs)
		appstate.Default = oldApp
		browserstore.SetMemory(uistate.AuthAccessTokenOriginKey, oldOrigin)
		browserstore.SetMemory(uistate.AuthAccessTokenKey, oldToken)
		http.DefaultClient.Transport = oldTransport
		_ = app.Store().Close()
	})
	p := prefs.Default()
	p.ServerURL, p.ServerToken = "https://admin-adapter.example.test", "from-the-settings"
	p.ServerMode, p.BackendDisabled = prefs.ServerSelfHosted, false
	if err := uistate.PersistPrefs(p); err != nil {
		t.Fatal(err)
	}
	uistate.SetAuthAccessToken(p.ServerURL, "from-the-session")
	http.DefaultClient.Transport = server
}

func adminProbeCaptureHost() uic.Node {
	uistate.CaptureAdminConsole(uistate.UseAdminConsoleAvailable())
	return Div()
}

func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); !done(); time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("still waiting for %s", what)
		}
	}
}

// The menu entry and the page ask with the same credential, the one of the session, and the page
// opens on the answer the menu entry got.
func TestAdminEntryAndPageUseTheSession(t *testing.T) {
	server := &adminServer{overviewStatus: http.StatusOK, usersStatus: http.StatusOK}
	connectAdmin(t, server)
	f := render.New(t)
	defer f.Cleanup()
	f.Render(uic.CreateElement(adminProbeCaptureHost))
	f.Stabilize()
	uistate.SetAdminConsoleAvailable(false)
	probeAdminAccess()
	waitFor(t, "the menu entry", uistate.AdminConsoleAvailable)

	f.Render(uic.CreateElement(screens.AdminConsole))
	waitFor(t, "the users", func() bool { f.Stabilize(); return strings.Contains(f.Text(), "sam") })
	for _, want := range []string{"70", "Device user, ends in 0002", "Suspended", "Show more"} {
		if !strings.Contains(f.Text(), want) {
			t.Errorf("the page lacks %q: %s", want, f.Text())
		}
	}
	asked, credentials := server.requests()
	if want := []string{"/v1/admin/overview", "/v1/admin/pending-devices", "/v1/admin/users?limit=50&offset=0"}; !slices.Equal(asked, want) {
		t.Errorf("asked %v, want %v", asked, want)
	}
	for _, credential := range credentials {
		if credential != "Bearer from-the-session" {
			t.Errorf("asked with %q", credential)
		}
	}
}

// A server that repeats itself does not hold the page: it shows whom it was told about, once, and says
// that the list may not be complete.
func TestAdminPageEndsWithAServerThatRepeatsItself(t *testing.T) {
	server := &adminServer{repeats: true, overviewStatus: http.StatusOK, usersStatus: http.StatusOK}
	connectAdmin(t, server)
	f := render.New(t)
	defer f.Cleanup()
	f.Render(uic.CreateElement(screens.AdminConsole))
	waitFor(t, "the users", func() bool { f.Stabilize(); return strings.Contains(f.Text(), "sam") })
	if text := f.Text(); !strings.Contains(text, uistate.T("admin.usersIncomplete")) || strings.Contains(text, "Show more") {
		t.Errorf("the page does not say that the list may not be complete, or offers more: %s", text)
	}
	if n := strings.Count(f.Text(), "ends in 0002"); n != 1 {
		t.Errorf("the second user is there %d times", n)
	}
	asked, _ := server.requests()
	asked = slices.DeleteFunc(asked, func(uri string) bool { return !strings.HasPrefix(uri, "/v1/admin/users") })
	if want := []string{"/v1/admin/users?limit=50&offset=0", "/v1/admin/users?limit=48&offset=2"}; !slices.Equal(asked, want) {
		t.Errorf("asked %v, want %v", asked, want)
	}
}

func TestAdminPageWithoutItsUsersKeepsTheOverview(t *testing.T) {
	connectAdmin(t, &adminServer{overviewStatus: http.StatusOK, usersStatus: http.StatusInternalServerError})
	f := render.New(t)
	defer f.Cleanup()
	f.Render(uic.CreateElement(screens.AdminConsole))
	waitFor(t, "the problem", func() bool { f.Stabilize(); return strings.Contains(f.Text(), "error (500)") })
	if !strings.Contains(f.Text(), "70") {
		t.Errorf("the overview went away too: %s", f.Text())
	}
}

func TestAdminEntryStaysAwayFromOthers(t *testing.T) {
	server := &adminServer{overviewStatus: http.StatusForbidden}
	connectAdmin(t, server)
	f := render.New(t)
	defer f.Cleanup()
	f.Render(uic.CreateElement(adminProbeCaptureHost))
	f.Stabilize()
	uistate.SetAdminConsoleAvailable(true)
	probeAdminAccess()
	waitFor(t, "the menu entry to go", func() bool { return !uistate.AdminConsoleAvailable() })
}
