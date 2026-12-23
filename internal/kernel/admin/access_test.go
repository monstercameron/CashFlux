// SPDX-License-Identifier: MIT

package admin_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

func TestWhatIsKnownWithoutAsking(t *testing.T) {
	f := kerneltest.New(t)
	s := newServer()
	api := admin.New(f.Kernel, s)
	know := func(when string, want admin.Access, ask bool) {
		t.Helper()
		if now, again := api.Access(); now != want || again != ask {
			t.Errorf("%s: %q, ask %v; want %q, ask %v", when, now, again, want, ask)
		}
	}
	know("before anything was asked", "", true)
	if len(s.asked) != 0 {
		t.Errorf("it asked the server for %v", s.asked)
	}

	// An error says nothing, and is not tried again and again.
	s.says[overview] = said{err: errors.New("offline")}
	s.before = func(string) { know("while a question is on its way", "", false) }
	if _, err := api.Overview(t.Context()); err == nil {
		t.Fatal("no error")
	}
	s.before = nil
	know("after an error", "", false)
	f.Clock.Set(f.Clock.Now().Add(5*time.Minute - time.Second))
	know("a little later", "", false)
	f.Clock.Set(f.Clock.Now().Add(time.Second))
	know("after five minutes", "", true)

	// Every answer counts, for as long as the sign-in does.
	s.says[overview] = said{200, `{"totalUsers":7}`, nil}
	look(t, api)
	f.Clock.Set(f.Clock.Now().Add(time.Hour))
	know("an owner", admin.Granted, false)
	api.Forget()
	know("after Forget", admin.Granted, false)
	s.says[overview] = said{status: 500}
	if _, err := api.Overview(t.Context()); err == nil {
		t.Fatal("no error")
	}
	know("an owner after an error", admin.Granted, false)
	s.says[users("", 50, 0)] = said{status: 403}
	if out := list(t, api, admin.View{}); out.Access != admin.Refused {
		t.Fatalf("access = %q", out.Access)
	}
	know("refused in the list", admin.Refused, false)
	for status, want := range map[int]admin.Access{401: admin.SignedOut, 404: admin.Unsupported} {
		s.says[overview] = said{status: status}
		look(t, api)
		know("another answer", want, false)
	}

	// Another sign-in or another server starts anew, also without a question in between.
	s.on.SignIn = "another"
	know("another sign-in", "", true)
	s.says[overview] = said{200, `{"totalUsers":7}`, nil}
	look(t, api)
	first := s.on
	s.on.Address = "https://other.example"
	know("another server", "", true)
	s.on.SignIn = ""
	know("signed out", admin.SignedOut, false)
	s.on = admin.Connection{}
	know("no server", admin.NoServer, false)
	s.on = first
	know("back again", "", true)
	if now, ask := admin.New(f.Kernel, nil).Access(); now != admin.NoServer || ask {
		t.Errorf("an app without a server: %q, %v", now, ask)
	}
}

// What a sign-in was told is not noted about the one that took its place meanwhile.
func TestAnAnswerForAnEarlierSignInIsNotKnown(t *testing.T) {
	f := kerneltest.New(t)
	s := newServer()
	s.says[overview] = said{status: 403}
	api := admin.New(f.Kernel, s)
	s.before = func(string) {
		s.before = nil
		s.on.SignIn = "another"
		s.says[overview] = said{err: errors.New("offline")}
	}
	if out, err := api.Overview(context.Background()); err == nil {
		t.Fatalf("got %+v", out)
	}
	if now, ask := api.Access(); now != "" || ask {
		t.Errorf("%q, ask %v", now, ask)
	}
}
