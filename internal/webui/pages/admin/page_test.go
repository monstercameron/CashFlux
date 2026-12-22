// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package admin_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/admin"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// server is a small server whose answers a test can change while the page is open.
type server struct {
	mu        sync.Mutex
	overview  admin.Overview
	access    admin.Access // of the users; the one of the overview when empty
	users     []admin.User
	err       error
	forgotten int
	asked     []admin.View
}

func (s *server) Overview(context.Context) (admin.Overview, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.overview, s.err
}

func (s *server) Users(_ context.Context, view admin.View) (admin.Users, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = append(s.asked, view)
	out := admin.Users{Access: s.overview.Access, Today: s.overview.Today}
	if s.access != "" {
		out.Access = s.access
	}
	if out.Access != admin.Granted {
		return out, s.err
	}
	for _, user := range s.users {
		if strings.Contains(user.Name, view.Search) {
			out.Rows = append(out.Rows, user)
		}
	}
	if out.More = len(out.Rows) > view.Count; out.More {
		out.Rows = out.Rows[:view.Count]
	}
	return out, s.err
}

func (s *server) Forget() { s.change(func() { s.forgotten++ }) }

func (s *server) change(do func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	do()
}

func (s *server) queries() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.asked)
}

var now = time.Date(2026, time.December, 19, 14, 24, 0, 0, time.UTC)

func day(month time.Month, day int) time.Time {
	return time.Date(2026, month, day, 0, 0, 0, 0, time.UTC)
}

// running is a server with two users and nobody waiting.
func running() *server {
	three := 3
	return &server{
		overview: admin.Overview{
			Access: admin.Granted, ConsoleURL: "https://money.example.com/console/", Checked: now, Today: day(time.December, 19),
			Users: 2, Waiting: &admin.Waiting{},
		},
		users: []admin.User{
			{ID: "u2", Name: "sam", Role: admin.RoleViewer, Status: admin.StatusSuspended, Joined: day(time.November, 9), Plan: admin.PlanNone},
			{ID: "u1", Name: "maya", Role: admin.RoleOwner, Status: admin.StatusSynced, Synced: day(time.December, 19), Joined: day(time.March, 2), Plan: admin.PlanYearly, Devices: &three},
		},
	}
}

func open(t *testing.T, api admin.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/admin", address, page.Page(api), page.Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func gone(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

func checkAgain(s *webuitest.Screen) {
	s.Press("button", "More▾") // testkit reads the arrow too, although it is hidden
	s.Press("menuitem", "Check again")
}

func TestAnswer(t *testing.T) {
	for _, c := range []struct {
		name    string
		waiting *admin.Waiting
		users   int
		want    string
	}{
		{"nobody waits", &admin.Waiting{}, 1204, "Nobody is waiting for access. Your server has 1,204 users."},
		{"one waits", &admin.Waiting{Count: 1}, 1, "1 device is waiting for access. Your server has 1 user."},
		{"several wait", &admin.Waiting{Count: 12}, 2, "12 devices are waiting for access. Your server has 2 users."},
		{"nobody is there", &admin.Waiting{}, 0, "Nobody is waiting for access. Your server has no users yet."},
		{"the server does not say", nil, 2, "Your server has 2 users. Who is waiting could not be checked."},
	} {
		t.Run(c.name, func(t *testing.T) {
			api := running()
			api.overview.Waiting, api.overview.Users = c.waiting, c.users
			s := open(t, api, "/admin")
			s.WaitFor("the answer", has(s, c.want))
			if c.users == 0 && (has(s, "Search users")() || len(s.QueryAll("input")) > 0) {
				t.Error("there is a list of users although there are none")
			}
		})
	}
}

func TestWaitingAndTheConsole(t *testing.T) {
	api := running()
	api.overview.Waiting = &admin.Waiting{Count: 2, Requests: []admin.Request{
		{ID: "a", Name: "<b>Firefox</b>", Asked: now, Ends: now.Add(10 * time.Minute)}, {ID: "b", Asked: now, Ends: now},
	}}
	s := open(t, api, "/admin")
	for _, text := range []string{"<b>Firefox</b>", "Asked at 2:24 PM", "Ends at 2:34 PM", "Device without a name"} {
		s.WaitFor(text, has(s, text))
	}
	link := s.Find("link", "Open the console")
	for name, want := range map[string]string{"href": "https://money.example.com/console/", "target": "_blank", "rel": "noopener"} {
		if got, _ := link.Attr(name); got != want {
			t.Errorf("%s of the link is %q", name, got)
		}
	}
}

func TestUsers(t *testing.T) {
	api := running()
	api.users = append(api.users,
		admin.User{ID: "u3", End: "7fK2", Device: true, Status: admin.StatusNeverSynced},
		admin.User{ID: "u4", End: "b0Lw", Status: admin.StatusUnknown, Plan: admin.PlanOther, PlanName: "Founder"},
		admin.User{ID: "u5", Name: "late", Status: admin.StatusLate, Plan: admin.PlanMonthly})
	s := open(t, api, "/admin")
	for _, text := range []string{
		"Suspended", "Can only look", "Joined Nov 9", "Synced today", "Owner", "Pays yearly", "3 devices",
		"Device user, ends in 7fK2", "Never synced", "User, ends in b0Lw", "Plan: Founder", "Payment late", "Pays monthly",
	} {
		s.WaitFor(text, has(s, text))
	}
}

func TestSearch(t *testing.T) {
	s := open(t, running(), "/admin?q=may")
	s.WaitFor("the user", has(s, "maya"))
	if has(s, "Suspended")() {
		t.Error("the address did not search")
	}
	field := s.Find("searchbox", "Search users")
	s.User.Clear(field)
	s.User.Type(field, "nobody")
	s.WaitFor("the empty list", has(s, "No user matches"))
	s.WaitFor("the answer to stay", has(s, "Your server has 2 users."))
	s.Press("button", "Clear search")
	s.WaitFor("everybody", has(s, "Suspended"))
}

func TestShowMore(t *testing.T) {
	api := running()
	api.users = nil
	for i := range 120 {
		api.users = append(api.users, admin.User{ID: fmt.Sprint(i), Name: fmt.Sprintf("user%03d", i)})
	}
	s := open(t, api, "/admin")
	s.WaitFor("fifty users", has(s, "user049"))
	if has(s, "user050")() {
		t.Error("more than fifty at once")
	}
	s.Press("button", "Show 50 more")
	s.WaitFor("a hundred", has(s, "user099"))
	s.Press("button", "Show 50 more")
	s.WaitFor("all of them", has(s, "user119"))
	s.WaitFor("the button to go", gone(s, "Show 50 more"))
}

func TestFigures(t *testing.T) {
	api := running()
	s := open(t, api, "/admin")
	s.WaitFor("when it was checked", has(s, "2:24 PM"))
	for _, text := range []string{"Stored files", "AI requests", "Subscriptions"} {
		if has(s, text)() {
			t.Errorf("%q is shown although the server did not send it", text)
		}
	}
	files, income := int64(3_200_000_000), money.New(3560, "USD")
	api.change(func() {
		api.overview.Files, api.overview.AI = &files, &admin.AIUse{Requests: 1204, Tokens: 96300}
		api.overview.Billing = &admin.Billing{Active: 31, Trial: 4, Late: 2, Canceled: 6, Unpriced: 1, Income: &income}
	})
	checkAgain(s)
	for _, text := range []string{"3.2 GB", "1,204", "96,300", "31", "$35.60", "It leaves out 1 subscription that has no known price."} {
		s.WaitFor(text, has(s, text))
	}
	api.change(func() {
		if api.forgotten != 1 {
			t.Errorf("the kept answers were dropped %d times", api.forgotten)
		}
		api.overview.Billing = &admin.Billing{Active: 31}
	})
	checkAgain(s)
	s.WaitFor("the income to go", gone(s, "Income per month"))
}

func TestWhoMayNotLook(t *testing.T) {
	for access, want := range map[admin.Access][3]string{
		admin.NoServer:    {"This app has no server", "Connect a server", "/settings?view=cloud"},
		admin.SignedOut:   {"Sign in to see your server", "Sign in", "/settings?view=cloud"},
		admin.Refused:     {"Only for the owner of the server", "Go to Home", "/"},
		admin.Unsupported: {"This server has no admin page"},
	} {
		t.Run(string(access), func(t *testing.T) {
			api := &server{overview: admin.Overview{Access: access}}
			s := open(t, api, "/admin")
			s.WaitFor("the reason", has(s, want[0]))
			if want[1] != "" {
				if href, _ := s.Find("link", want[1]).Attr("href"); href != want[2] {
					t.Errorf("%q leads to %q", want[1], href)
				}
			}
			if api.queries() > 0 {
				t.Error("the page asked for the users")
			}
		})
	}
}

// What was loaded must not stay on the screen of somebody who may no longer see it.
func TestAccessIsLost(t *testing.T) {
	for name, lose := range map[string]func(*server){
		"in both answers":      func(s *server) { s.overview = admin.Overview{Access: admin.SignedOut} },
		"in the users' answer": func(s *server) { s.access = admin.SignedOut },
	} {
		t.Run(name, func(t *testing.T) {
			api := running()
			s := open(t, api, "/admin")
			s.WaitFor("the users", has(s, "maya"))
			api.change(func() { lose(api) })
			checkAgain(s)
			s.WaitFor("the reason", has(s, "Sign in to see your server"))
			for _, text := range []string{"maya", "Your server has", "Open the console", "The server"} {
				if has(s, text)() {
					t.Errorf("%q is still there", text)
				}
			}
		})
	}
}

func TestServerDoesNotAnswer(t *testing.T) {
	api := running()
	api.err = &kernel.InvalidError{Problems: []kernel.Problem{{Code: admin.ProblemUnreachable}}}
	s := open(t, api, "/admin")
	s.WaitFor("the problem", func() bool { return len(s.QueryAll(`[role="alert"]`)) > 0 })
	api.change(func() { api.err = nil })
	s.Press("button", "Try again")
	s.WaitFor("the answer", has(s, "Your server has 2 users."))
	s.WaitFor("the users", has(s, "maya"))
}
