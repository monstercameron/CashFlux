// SPDX-License-Identifier: MIT

package adminclient

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/admin"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

type stubConnAPI struct {
	connection.API
	state connection.State
}

func (s *stubConnAPI) Now() connection.State { return s.state }

type stubDoor struct {
	who     connection.Who
	gotWho  connection.Who
	gotReq  connection.Request
	answer  connection.Answer
	sendErr error
}

func (d *stubDoor) Who() connection.Who { return d.who }

func (d *stubDoor) Send(_ context.Context, who connection.Who, req connection.Request) (connection.Answer, error) {
	d.gotWho = who
	d.gotReq = req
	if d.sendErr != nil {
		return connection.Answer{}, d.sendErr
	}
	return d.answer, nil
}

func TestThroughMapsConnectionAndSendsGet(t *testing.T) {
	api := &stubConnAPI{state: connection.State{
		Kind:   connection.SignedIn,
		Server: connection.Server{ID: "srv-1", Address: "https://server.test/"},
	}}
	door := &stubDoor{
		who: connection.Who{Server: "srv-1", Account: "acct-1", SignIn: "sign-1"},
		answer: connection.Answer{
			Status: http.StatusOK,
			Body:   io.NopCloser(strings.NewReader(`{"ok":true}`)),
		},
	}
	srv := Through(api, door)

	on := srv.Connection()
	if on.Address != "https://server.test" || on.SignIn == "" {
		t.Fatalf("Connection() = %+v", on)
	}

	status, body, err := srv.Get(t.Context(), on, "/v1/admin/overview")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if status != http.StatusOK || string(body) != `{"ok":true}` {
		t.Fatalf("got status %d body %q", status, body)
	}
	if door.gotWho != door.who || door.gotReq.Method != http.MethodGet || door.gotReq.Path != "/v1/admin/overview" {
		t.Fatalf("sent who=%+v req=%+v", door.gotWho, door.gotReq)
	}
}

func TestThroughErrorsAndSignInChanges(t *testing.T) {
	api := &stubConnAPI{state: connection.State{
		Kind:   connection.SignedOut,
		Server: connection.Server{Address: "https://server.test"},
	}}
	door := &stubDoor{}
	srv := Through(api, door)

	// Signed out: address is kept, SignIn is empty, Get fails with ErrChanged.
	on := srv.Connection()
	if on != (admin.Connection{Address: "https://server.test"}) {
		t.Fatalf("signed-out Connection() = %+v", on)
	}
	if _, _, err := srv.Get(t.Context(), on, "/v1/admin/overview"); !errors.Is(err, ErrChanged) {
		t.Fatalf("signed-out Get err = %v, want ErrChanged", err)
	}

	// Sign-in changes between Connection() and Get(): fails with ErrChanged.
	api.state.Kind = connection.SignedIn
	door.who = connection.Who{Server: "srv-1", Account: "acct-1", SignIn: "sign-1"}
	on1 := srv.Connection()
	door.who = connection.Who{Server: "srv-1", Account: "acct-2", SignIn: "sign-2"}
	if _, _, err := srv.Get(t.Context(), on1, "/v1/admin/overview"); !errors.Is(err, ErrChanged) {
		t.Fatalf("stale connection Get err = %v, want ErrChanged", err)
	}

	// Door errors map to adminclient errors cleanly.
	on2 := srv.Connection()
	for name, tc := range map[string]struct {
		sendErr error
		want    error
	}{
		"changed": {connection.ErrChanged, ErrChanged},
		"expired": {connection.ErrExpired, ErrChanged},
		"path":    {connection.ErrPath, ErrAddress},
		"network": {errors.New("dial failed"), ErrNoAnswer},
	} {
		t.Run(name, func(t *testing.T) {
			door.sendErr = tc.sendErr
			if _, _, err := srv.Get(t.Context(), on2, "/v1/admin/overview"); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}

	// Oversized response returns ErrTooLong.
	door.sendErr = nil
	door.answer = connection.Answer{
		Status: http.StatusOK,
		Body:   io.NopCloser(bytes.NewReader(bytes.Repeat([]byte{'a'}, maxAnswer+1))),
	}
	if _, _, err := srv.Get(t.Context(), on2, "/v1/admin/users"); !errors.Is(err, ErrTooLong) {
		t.Fatalf("oversized Get err = %v, want ErrTooLong", err)
	}

	// Context cancellation propagates ctx.Err().
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	door.sendErr = context.Canceled
	if _, _, err := srv.Get(ctx, on2, "/v1/admin/overview"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Get err = %v, want context.Canceled", err)
	}
}
