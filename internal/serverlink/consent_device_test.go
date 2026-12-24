// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package serverlink

import (
	"errors"
	"net/http"
	"testing"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/server"
)

func TestWirePlainHTTPWithLinkConsent(t *testing.T) {
	hits := 0
	wc := Wire(WithTransport(tripper(func(r *http.Request) (*http.Response, error) {
		hits++
		return says(200, `{"workspaces":[]}`), nil
	})))
	link := New(Options{Caller: wc})
	short := connection.NewSecret(secret)

	// Without consent, plain non-loopback HTTP is refused by both Link and direct Wire().
	if err := wc.Invoke(t.Context(), "http://192.168.1.4", secret, backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, nil); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("direct Wire plain HTTP = %v, want ErrUnsafe", err)
	}
	if _, err := link.Send(t.Context(), connection.Server{Address: "http://192.168.1.4", Plain: false}, short, connection.Request{
		Method: http.MethodPost, Path: backendrpc.MethodBlobSyncListWorkspaces, Body: []byte(`{}`),
	}); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("Link Plain=false = %v, want ErrUnsafe", err)
	}
	if hits != 0 {
		t.Fatalf("unconsented plain HTTP sent %d requests", hits)
	}

	// With explicit consent (Server.Plain=true), Link passes consent to Wire.
	ans, err := link.Send(t.Context(), connection.Server{Address: "http://192.168.1.4", Plain: true}, short, connection.Request{
		Method: http.MethodPost, Path: backendrpc.MethodBlobSyncListWorkspaces, Body: []byte(`{}`),
	})
	if err != nil {
		t.Fatalf("Link Plain=true failed: %v", err)
	}
	_ = ans.Body.Close()
	if hits != 1 {
		t.Fatalf("Link Plain=true sent %d requests, want 1", hits)
	}
}

func TestWireRefreshTokenDeviceIDBinding(t *testing.T) {
	cfg := server.Config{AuthMode: "token", Token: "tok-devid", RegistrationOpen: true}
	secure, _, _, _ := newWireRealServer(t, cfg)
	ctx := t.Context()

	register := func(name string) backendrpc.TokenPairResponse {
		t.Helper()
		wc := Wire(WithTransport(secure.Client().Transport))
		var pair backendrpc.TokenPairResponse
		if err := wc.Invoke(ctx, secure.URL, nobody, backendrpc.MethodAuthRegister, backendrpc.RegisterRequest{
			Username: name, Password: "a-very-long-devid-password-1234", DeviceLabel: "dev",
		}, &pair); err != nil {
			t.Fatal(err)
		}
		return pair
	}
	refresh := func(devID, token string) (backendrpc.TokenPairResponse, error) {
		var opts []WireOption
		opts = append(opts, WithTransport(secure.Client().Transport))
		if devID != "" {
			id := devID
			opts = append(opts, WithDeviceID(func() string { return id }))
		}
		wc := Wire(opts...)
		var out backendrpc.TokenPairResponse
		err := wc.Invoke(ctx, secure.URL, nobody, backendrpc.MethodAuthRefreshToken, backendrpc.RefreshTokenRequest{RefreshToken: token}, &out)
		return out, err
	}

	// Same device ID: retry within grace window succeeds.
	p1 := register("dev-right")
	if _, err := refresh("device-A", p1.RefreshToken); err != nil {
		t.Fatalf("first refresh: %v", err)
	}
	if _, err := refresh("device-A", p1.RefreshToken); err != nil {
		t.Fatalf("grace retry with matching device ID failed: %v", err)
	}

	// Wrong device ID: grace retry is refused and family is revoked.
	p2 := register("dev-wrong")
	next2, err := refresh("device-A", p2.RefreshToken)
	if err != nil {
		t.Fatalf("first refresh p2: %v", err)
	}
	if _, err := refresh("device-B", p2.RefreshToken); code(err) != "Unauthenticated" {
		t.Fatalf("wrong device ID replay = %v, want Unauthenticated", err)
	}
	if _, err := refresh("device-A", next2.RefreshToken); code(err) != "Unauthenticated" {
		t.Fatalf("after wrong-device replay, successor should be revoked: %v", err)
	}

	// No device ID: grace retry is refused and family is revoked.
	p3 := register("dev-none")
	next3, err := refresh("", p3.RefreshToken)
	if err != nil {
		t.Fatalf("first refresh p3: %v", err)
	}
	if _, err := refresh("", p3.RefreshToken); code(err) != "Unauthenticated" {
		t.Fatalf("no device ID replay = %v, want Unauthenticated", err)
	}
	if _, err := refresh("", next3.RefreshToken); code(err) != "Unauthenticated" {
		t.Fatalf("after no-device replay, successor should be revoked: %v", err)
	}
}
