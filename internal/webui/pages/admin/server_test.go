// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package admin_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/admin"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// standIn is a server nobody has to run. The page asks it through the real kernel area, so these tests
// are about what a person sees when a server says this or that.
type standIn struct {
	mu     sync.Mutex
	on     admin.Connection
	status int
	silent bool
	// gate holds every answer back until it is closed.
	gate     chan struct{}
	users    int
	overview string // the figures beside the number of users
	// held is how many users the server speaks of and never sends.
	held int
	// none sends no users, whatever it speaks of.
	none bool
}

func (s *standIn) Connection() admin.Connection {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.on
}

func (s *standIn) Get(ctx context.Context, _ admin.Connection, path string) (int, []byte, error) {
	s.mu.Lock()
	gate := s.gate
	s.mu.Unlock()
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return 0, nil, ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.silent {
		return 0, nil, errors.New("no answer")
	}
	at, err := url.Parse(path)
	if err != nil || s.status != 200 {
		return s.status, nil, err
	}
	switch at.Path {
	case "/v1/admin/overview":
		return 200, []byte(fmt.Sprintf(`{"totalUsers":%d%s}`, s.users, s.overview)), nil
	case "/v1/admin/pending-devices":
		return 200, []byte(`[]`), nil
	case "/v1/admin/users":
		return 200, []byte(s.list(at.Query())), nil
	}
	return 404, nil, nil
}

// list answers like the server does: a part of the users, and whether there are more.
func (s *standIn) list(asked url.Values) string {
	limit, _ := strconv.Atoi(asked.Get("limit"))
	offset, _ := strconv.Atoi(asked.Get("offset"))
	var rows []string
	for i := offset; i < min(s.users, offset+limit) && !s.none; i++ {
		made := time.Date(2025, time.June, 1, 12, 0, 0, 0, time.UTC).AddDate(0, 0, -i)
		rows = append(rows, fmt.Sprintf(`{"id":"id-%03d","username":"user%03d","createdAt":%q}`, i, i, made.Format(time.RFC3339)))
	}
	return fmt.Sprintf(`{"users":[%s],"hasMore":%t}`, strings.Join(rows, ","), offset+limit < s.users+s.held)
}

func (s *standIn) change(do func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	do()
}

func newStandIn(users int) *standIn {
	return &standIn{on: admin.Connection{Address: "https://money.example.com", SignIn: "mine"}, status: 200, users: users}
}

func visit(t *testing.T, server admin.Server) *webuitest.Screen {
	t.Helper()
	app := webuitest.New(t)
	return app.Open(t, "/admin", "/admin", page.Page(admin.New(app.Kernel, server)), page.Copy)
}

func TestAllRight(t *testing.T) {
	server := newStandIn(3)
	server.overview = `,"totalBlobBytes":3200000000,"todayRequests":12`
	s := visit(t, server)
	for _, text := range []string{"Your server is running, and nobody is waiting for access.", "It has 3 users.", "user000", "3.2 GB"} {
		s.WaitFor(text, has(s, text))
	}
	// The server left these out, so nobody knows them.
	for _, text := range []string{"AI requests", "Subscriptions", "devices", "Synced"} {
		if has(s, text)() {
			t.Errorf("%q is shown although the server did not say", text)
		}
	}
}

func TestSlowServer(t *testing.T) {
	server := newStandIn(3)
	first := make(chan struct{})
	server.gate = first
	s := visit(t, server)
	s.WaitFor("the title", has(s, "Server admin"))
	if has(s, "Your server")() || len(s.QueryAll(`[role="alert"]`)) > 0 {
		t.Error("the page says something about the server before that has answered")
	}
	close(first)
	s.WaitFor("the users", has(s, "user002"))
	second := make(chan struct{})
	server.change(func() { server.gate = second })
	checkAgain(s)
	s.WaitFor("a sign that it asks", has(s, "Checking"))
	if !has(s, "user002")() || !has(s, "Your server is running")() {
		t.Error("what was loaded went away while the page asks again")
	}
	server.change(func() { server.users = 4 })
	close(second)
	s.WaitFor("the new answer", has(s, "It has 4 users."))
	s.WaitFor("the new user", has(s, "user003"))
	s.Find("button", "Check again")
}

func TestServerIsSilent(t *testing.T) {
	server := newStandIn(3)
	server.silent = true
	s := visit(t, server)
	s.WaitFor("what is wrong", has(s, "Your server does not answer."))
	s.WaitFor("what to do", has(s, "Check that it is running and that you are online."))
	if has(s, "Last answer")() || has(s, "users")() {
		t.Error("the page tells of an answer there never was")
	}
	server.change(func() { server.silent = false })
	s.Press("button", "Try again")
	s.WaitFor("the answer", has(s, "It has 3 users."))
	s.WaitFor("the users", has(s, "user002"))

	server.change(func() { server.silent = true })
	checkAgain(s)
	s.WaitFor("since when", has(s, "Last answer: "))
	hold := make(chan struct{})
	server.change(func() { server.gate = hold })
	s.Press("button", "Try again")
	s.WaitFor("a sign that it asks", has(s, "Checking"))
	close(hold)
	s.WaitFor("the button again", has(s, "Try again"))
	if !has(s, "user002")() || !has(s, "Your server does not answer.")() {
		t.Error("the last answer is gone, or nobody says that it is old")
	}
	if got := len(s.QueryAll(`[role="alert"]`)); got > 1 {
		t.Errorf("the same trouble is told %d times", got)
	}
}

func TestServerFails(t *testing.T) {
	server := newStandIn(3)
	server.status = 500
	s := visit(t, server)
	s.WaitFor("what is wrong", has(s, "Something is wrong with your server."))
	s.WaitFor("the reason", has(s, "(500)"))
}

func TestServerRefuses(t *testing.T) {
	for status, want := range map[int]string{401: "Sign in to see your server", 403: "Only for the owner of the server", 404: "This server has no admin page"} {
		server := newStandIn(3)
		s := visit(t, server)
		s.WaitFor("the users", has(s, "user002"))
		server.change(func() { server.status = status })
		checkAgain(s)
		s.WaitFor(want, has(s, want))
		if has(s, "user002")() || has(s, "It has")() || has(s, "Open the console")() {
			t.Errorf("%d: what was loaded is still there", status)
		}
	}
	s := visit(t, nil)
	s.WaitFor("an app without a server", has(s, "This app has no server"))
}

func TestManyUsersAndNone(t *testing.T) {
	s := visit(t, newStandIn(200))
	s.WaitFor("the first fifty", has(s, "user049"))
	for _, last := range []string{"user099", "user149", "user199"} {
		s.Press("button", "Show more users")
		s.WaitFor(last, has(s, last))
	}
	s.WaitFor("the button to go", gone(s, "Show more users"))

	s = visit(t, newStandIn(0))
	s.WaitFor("the answer", has(s, "It has no users yet."))
	if len(s.QueryAll("input")) > 0 {
		t.Error("there is a search although there is nobody")
	}
}

// Only the list fails here, so the top of the page is right and the list says that it is old.
func TestOnlyTheListFails(t *testing.T) {
	api := running()
	s := open(t, api, "/admin")
	s.WaitFor("the users", has(s, "maya"))
	api.change(func() { api.usersErr = errors.New("no answer") })
	checkAgain(s)
	s.WaitFor("the message", has(s, "This list is older"))
	if !has(s, "maya")() || !has(s, "Your server is running")() {
		t.Error("the message took more away than it had to")
	}
	api.change(func() { api.usersErr = nil })
	s.Press("button", "Try again")
	s.WaitFor("the message to go", gone(s, "This list is older"))
}

// A server that speaks of more users than it sends must not make the page ask for ever, or pass a
// part of the list off as all of it.
func TestServerSendsOnlyAPart(t *testing.T) {
	const says = "Your server did not send all of its users, so this list may not be complete."
	server := newStandIn(3)
	server.held = 1000
	s := visit(t, server)
	s.WaitFor("the message", has(s, says))
	if !has(s, "user002")() || has(s, "Show more users")() {
		t.Error("the users that came are gone, or the page offers more that never come")
	}
	server.change(func() { server.none = true })
	checkAgain(s)
	s.WaitFor("the users to go", gone(s, "user002"))
	if !has(s, says)() || has(s, "No user matches")() {
		t.Error("the page says that nobody matches, and nobody knows that")
	}
}
