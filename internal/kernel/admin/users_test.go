// SPDX-License-Identifier: MIT

package admin_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func list(t *testing.T, api admin.API, view admin.View) admin.Users {
	t.Helper()
	out, err := api.Users(context.Background(), view)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func rows(from, to int) string {
	var out []string
	for i := from; i < to; i++ {
		out = append(out, fmt.Sprintf(`{"id":"u%04d","createdAt":"2026-01-01T00:00:00Z"}`, i))
	}
	return strings.Join(out, ",")
}

func TestUserRow(t *testing.T) {
	f := kerneltest.New(t)
	day := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	two := 2
	for name, tc := range map[string]struct {
		row  string
		want admin.User
	}{
		"everything": {
			`"id":"user-1234","provider":"password","username":" sam ","email":"s@example.test","createdAt":"2026-03-02T12:00:00Z","role":"owner","subscriptionPlan":"personal_annual","subscriptionStatus":"active","workspaces":1,"devices":2,"lastSyncAt":"2026-03-04T12:00:00Z"`,
			admin.User{ID: "user-1234", Name: "sam", End: "1234", Role: admin.RoleOwner, Status: admin.StatusSynced, Synced: day(4), Joined: day(2), Plan: admin.PlanYearly, Devices: &two},
		},
		"made by a device": {
			`"id":"ab","provider":"device","role":"viewer","workspaces":0,"subscriptionPlan":"personal_monthly"`,
			admin.User{ID: "ab", End: "ab", Device: true, Role: admin.RoleViewer, Status: admin.StatusNeverSynced, Plan: admin.PlanMonthly},
		},
		"older server": {
			`"id":"user-1234","email":"s@example.test","role":"boss"`,
			admin.User{ID: "user-1234", Name: "s@example.test", End: "1234", Role: admin.RoleMember, Status: admin.StatusUnknown, Plan: admin.PlanNone},
		},
		"suspended before late": {
			`"id":"user-1234","suspended":true,"subscriptionPlan":"gold\u0000 plan","subscriptionStatus":"PAST_DUE","workspaces":1`,
			admin.User{ID: "user-1234", End: "1234", Role: admin.RoleMember, Status: admin.StatusSuspended, Plan: admin.PlanOther, PlanName: "gold plan"},
		},
		"late before synced": {
			`"id":"user-1234","subscriptionPlan":"personal_monthly","subscriptionStatus":"past_due","workspaces":1,"lastSyncAt":"2026-03-04T12:00:00Z"`,
			admin.User{ID: "user-1234", End: "1234", Role: admin.RoleMember, Status: admin.StatusLate, Plan: admin.PlanMonthly},
		},
		"on trial, with a day nobody can read": {
			`"id":"user-1234","subscriptionPlan":"personal_monthly","subscriptionStatus":"trialing","workspaces":1,"lastSyncAt":"yesterday"`,
			admin.User{ID: "user-1234", End: "1234", Role: admin.RoleMember, Status: admin.StatusUnknown, Plan: admin.PlanTrial},
		},
		"canceled": {
			`"id":"user-1234","subscriptionPlan":"personal_monthly","subscriptionStatus":"canceled","workspaces":1`,
			admin.User{ID: "user-1234", End: "1234", Role: admin.RoleMember, Status: admin.StatusNeverSynced, Plan: admin.PlanCanceled},
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer()
			s.says[users("", 50, 0)] = said{200, `{"users":[{` + tc.row + `}],"hasMore":false}`, nil}
			out := list(t, admin.New(f.Kernel, s), admin.View{})
			if want := []admin.User{tc.want}; !reflect.DeepEqual(out.Rows, want) {
				t.Errorf("rows = %+v, want %+v", out.Rows, want)
			}
			if out.Access != admin.Granted || out.More || !out.Today.Equal(f.Today()) {
				t.Errorf("users = %+v", out)
			}
		})
	}
}

// Days are the ones on the household's calendar, not on the server's.
func TestUserDaysAreTheHouseholds(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(f.Now().In(time.FixedZone("west", -8*60*60)))
	s := newServer()
	s.says[users("", 50, 0)] = said{200, `{"users":[{"id":"a","createdAt":"2026-03-02T03:00:00Z","workspaces":1,"lastSyncAt":"2026-03-05T07:59:00Z"}]}`, nil}
	row := list(t, admin.New(f.Kernel, s), admin.View{}).Rows[0]
	if want := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC); !row.Joined.Equal(want) || !row.Synced.Equal(want.AddDate(0, 0, 3)) {
		t.Errorf("joined %v, synced %v", row.Joined, row.Synced)
	}
}

func TestUsersComeInOrder(t *testing.T) {
	f := kerneltest.New(t)
	s := newServer()
	s.says[users("sam & co", 50, 0)] = said{200, `{"users":[{"id":"unknown"},{"id":"b","createdAt":"2026-01-01T10:00:00Z"},{"id":"a","createdAt":"2026-01-01T10:00:00Z"},{"id":"new","createdAt":"2026-01-01T11:00:00Z"}]}`, nil}
	var got []string
	for _, row := range list(t, admin.New(f.Kernel, s), admin.View{Search: "  sam & co "}).Rows {
		got = append(got, row.ID)
	}
	if want := []string{"new", "a", "b", "unknown"}; !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
}

func TestManyUsersTakeSeveralRequests(t *testing.T) {
	f := kerneltest.New(t)
	s := newServer()
	s.says[users("", 200, 0)] = said{200, `{"users":[` + rows(0, 200) + `],"hasMore":true}`, nil}
	// Somebody joined meanwhile, so that the last user of the first answer comes again.
	s.says[users("", 50, 200)] = said{200, `{"users":[` + rows(199, 249) + `],"hasMore":true}`, nil}
	s.says[users("", 1, 250)] = said{200, `{"users":[` + rows(249, 250) + `],"hasMore":true}`, nil}
	out := list(t, admin.New(f.Kernel, s), admin.View{Count: 250})
	if len(out.Rows) != 250 || !out.More || out.Rows[0].ID != "u0000" || out.Rows[249].ID != "u0249" {
		t.Errorf("got %d users, more = %v", len(out.Rows), out.More)
	}
	if want := []string{users("", 200, 0), users("", 50, 200), users("", 1, 250)}; !slices.Equal(s.asked, want) {
		t.Errorf("asked %v, want %v", s.asked, want)
	}
}

// endless is a server that always says there are more users, and sends what page returns.
type endless struct {
	server
	page func(request int) string
}

func (s *endless) Get(_ context.Context, _ admin.Connection, path string) (int, []byte, error) {
	s.asked = append(s.asked, path)
	return 200, []byte(`{"users":[` + s.page(len(s.asked)) + `],"hasMore":true}`), nil
}

// The list ends whatever the server says about more, with everybody it did send.
func TestAListOfUsersEnds(t *testing.T) {
	f := kerneltest.New(t)
	for name, tc := range map[string]struct {
		page         func(request int) string
		users, asked int
	}{
		"it repeats itself":               {func(int) string { return rows(0, 2) }, 2, 2},
		"it repeats itself after a while": {func(n int) string { return rows(10*min(n, 3), 10*min(n, 3)+10) }, 30, 4},
		"it sends nobody":                 {func(int) string { return "" }, 0, 1},
		"it sends one user twice":         {func(int) string { return rows(1, 2) + "," + rows(1, 2) }, 1, 2},
		"each page brings one more":       {func(n int) string { return rows(0, n) }, 50, 50},
	} {
		s := &endless{server: *newServer(), page: tc.page}
		out := list(t, admin.New(f.Kernel, s), admin.View{Count: 1000})
		if len(out.Rows) != tc.users || out.More || !out.Incomplete || len(s.asked) != tc.asked {
			t.Errorf("%s: %d users after %d requests, more = %v, incomplete = %v", name, len(out.Rows), len(s.asked), out.More, out.Incomplete)
		}
		seen := map[string]bool{}
		for _, row := range out.Rows {
			if seen[row.ID] {
				t.Errorf("%s: %s is there twice", name, row.ID)
			}
			seen[row.ID] = true
		}
	}
}

// Whoever leaves the page does not go on asking.
func TestLeavingEndsTheList(t *testing.T) {
	f := kerneltest.New(t)
	ctx, leave := context.WithCancel(t.Context())
	s := &endless{server: *newServer()}
	s.page = func(n int) string {
		if n == 2 {
			leave()
		}
		return rows(n, n+1)
	}
	api := admin.New(f.Kernel, s)
	if out, err := api.Users(ctx, admin.View{}); !errors.Is(err, context.Canceled) || len(s.asked) != 2 || len(out.Rows) != 0 {
		t.Errorf("got %+v, %v after %d requests", out, err, len(s.asked))
	}
	// What was kept from before does not go around it either.
	if _, err := api.Users(ctx, admin.View{}); !errors.Is(err, context.Canceled) || len(s.asked) != 2 {
		t.Errorf("got %v after %d requests", err, len(s.asked))
	}
}

func TestWhetherThereAreMoreUsers(t *testing.T) {
	f := kerneltest.New(t)
	for name, tc := range map[string]struct {
		body  string
		count int
		want  int
		more  bool
		short bool // the server keeps some back
	}{
		"the server says so":         {`{"users":[` + rows(0, 2) + `],"hasMore":true}`, 2, 2, true, false},
		"the server says no":         {`{"users":[` + rows(0, 2) + `],"hasMore":false}`, 2, 2, false, false},
		"an older one, full":         {`{"users":[` + rows(0, 2) + `]}`, 2, 2, true, false},
		"an older one, not full":     {`{"users":[` + rows(0, 1) + `]}`, 2, 1, false, false},
		"nobody":                     {`{"users":null,"hasMore":false}`, 2, 0, false, false},
		"more promised, nobody sent": {`{"users":[],"hasMore":true}`, 2, 0, false, true},
		"more than asked for":        {`{"users":[` + rows(0, 5) + `],"hasMore":false}`, 2, 2, true, false},
	} {
		s := newServer()
		s.says[users("", tc.count, 0)] = said{200, tc.body, nil}
		out := list(t, admin.New(f.Kernel, s), admin.View{Count: tc.count})
		if len(out.Rows) != tc.want || out.More != tc.more || out.Incomplete != tc.short {
			t.Errorf("%s: %d users, more = %v, incomplete = %v; want %d, %v, %v", name, len(out.Rows), out.More, out.Incomplete, tc.want, tc.more, tc.short)
		}
	}
}

func TestUsersWithoutAccess(t *testing.T) {
	f := kerneltest.New(t)
	if out := list(t, admin.New(f.Kernel, nil), admin.View{}); !reflect.DeepEqual(out, admin.Users{Access: admin.NoServer}) {
		t.Errorf("without a server = %+v", out)
	}
	for status, want := range map[int]admin.Access{401: admin.SignedOut, 403: admin.Refused} {
		s := newServer()
		api := admin.New(f.Kernel, s)
		look(t, api)
		s.says[users("", 50, 0)], s.asked = said{status: status}, nil
		if out := list(t, api, admin.View{}); !reflect.DeepEqual(out, admin.Users{Access: want}) {
			t.Errorf("%d: %+v", status, out)
		}
		if look(t, api); len(s.asked) != 3 {
			t.Errorf("%d: asked %v, want everything forgotten", status, s.asked)
		}
	}
}
