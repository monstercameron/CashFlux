// SPDX-License-Identifier: MIT

package admin_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// TestContractErrorViewerCacheAndEmptyHousehold verifies the Part 2 contract for admin (which has
// no mutating kernel commands): error handling, access refusal and viewer role without mutating the
// household store, Forget cache reset, and clean behavior on an empty household.
func TestContractErrorViewerCacheAndEmptyHousehold(t *testing.T) {
	ctx := t.Context()

	t.Run("errors leave store unchanged on Overview and Users", func(t *testing.T) {
		f := kerneltest.New(t)
		before := f.Store.Dump()

		for name, tc := range map[string]struct {
			says said
			want string
		}{
			"unreachable": {said{err: errors.New("offline")}, admin.ProblemUnreachable},
			"failed":      {said{status: 500}, admin.ProblemFailed},
			"unreadable":  {said{status: 200, body: "<html>"}, admin.ProblemUnreadable},
		} {
			s := newServer()
			s.says[overview] = tc.says
			s.says[users("", 50, 0)] = tc.says
			api := admin.New(f.Kernel, s)

			_, err := api.Overview(ctx)
			if !errors.Is(err, kernel.ErrInvalid) || problemOf(t, err).Code != tc.want {
				t.Errorf("Overview %s: got %v, want %s", name, err, tc.want)
			}
			_, err = api.Users(ctx, admin.View{})
			if !errors.Is(err, kernel.ErrInvalid) || problemOf(t, err).Code != tc.want {
				t.Errorf("Users %s: got %v, want %s", name, err, tc.want)
			}
		}

		canceled, cancel := context.WithCancel(ctx)
		cancel()
		s := newServer()
		s.says[users("", 50, 0)] = said{200, `{"users":[],"hasMore":false}`, nil}
		api := admin.New(f.Kernel, s)
		if _, err := api.Overview(canceled); !errors.Is(err, context.Canceled) {
			t.Errorf("Overview canceled: got %v, want context.Canceled", err)
		}
		if _, err := api.Users(canceled, admin.View{}); !errors.Is(err, context.Canceled) {
			t.Errorf("Users canceled: got %v, want context.Canceled", err)
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Error("error calls mutated the store")
		}
	})

	t.Run("access refusal, viewer role and Forget", func(t *testing.T) {
		f := kerneltest.New(t)
		f.Identity.Become(domain.RoleViewer)
		before := f.Store.Dump()

		for status, want := range map[int]admin.Access{401: admin.SignedOut, 403: admin.Refused} {
			s := newServer()
			s.says[overview] = said{status: status}
			s.says[users("", 50, 0)] = said{status: status}
			api := admin.New(f.Kernel, s)
			if ov, err := api.Overview(ctx); err != nil || ov.Access != want {
				t.Errorf("Overview %d: got %+v, %v, want %q", status, ov, err, want)
			}
			if us, err := api.Users(ctx, admin.View{}); err != nil || us.Access != want {
				t.Errorf("Users %d: got %+v, %v, want %q", status, us, err, want)
			}
			if now, ask := api.Access(); now != want || ask {
				t.Errorf("Access %d: got %q, %v, want %q, false", status, now, ask, want)
			}
		}

		s := newServer()
		api := admin.New(f.Kernel, s)
		if ov, err := api.Overview(ctx); err != nil || ov.Access != admin.Granted {
			t.Fatalf("Overview granted: got %+v, %v", ov, err)
		}
		s.asked = nil
		if _, err := api.Overview(ctx); err != nil || len(s.asked) != 0 {
			t.Errorf("cached Overview asked %v, %v", s.asked, err)
		}
		api.Forget()
		if now, ask := api.Access(); now != admin.Granted || ask {
			t.Errorf("Access after Forget: got %q, %v, want Granted, false", now, ask)
		}
		if _, err := api.Overview(ctx); err != nil || len(s.asked) != 2 {
			t.Errorf("Overview after Forget asked %v, %v, want 2 requests", s.asked, err)
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Error("admin calls mutated the store")
		}
	})

	t.Run("empty household with nil and stub server", func(t *testing.T) {
		f := kerneltest.New(t)
		before := f.Store.Dump()

		noSrv := admin.New(f.Kernel, nil)
		if now, ask := noSrv.Access(); now != admin.NoServer || ask {
			t.Errorf("nil Access: got %q, %v", now, ask)
		}
		if ov, err := noSrv.Overview(ctx); err != nil || !reflect.DeepEqual(ov, admin.Overview{Access: admin.NoServer}) {
			t.Errorf("nil Overview: got %+v, %v", ov, err)
		}
		if us, err := noSrv.Users(ctx, admin.View{}); err != nil || !reflect.DeepEqual(us, admin.Users{Access: admin.NoServer}) {
			t.Errorf("nil Users: got %+v, %v", us, err)
		}
		noSrv.Forget()

		s := newServer()
		s.says[overview] = said{200, `{"totalUsers":0}`, nil}
		s.says[users("", 50, 0)] = said{200, `{"users":[],"hasMore":false}`, nil}
		api := admin.New(f.Kernel, s)
		if now, ask := api.Access(); now != "" || !ask {
			t.Errorf("fresh Access: got %q, %v, want empty, true", now, ask)
		}
		if ov, err := api.Overview(ctx); err != nil || ov.Access != admin.Granted || ov.Users != 0 {
			t.Errorf("stub Overview: got %+v, %v", ov, err)
		}
		if us, err := api.Users(ctx, admin.View{}); err != nil || us.Access != admin.Granted || len(us.Rows) != 0 || us.More {
			t.Errorf("stub Users: got %+v, %v", us, err)
		}
		api.Forget()
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Error("empty-household calls mutated the store")
		}
	})
}
