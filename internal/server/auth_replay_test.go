// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
)

// What is kept for a retry says nothing by itself, and still answers the retry with the same session.
func TestRememberedSignInsAreSealed(t *testing.T) {
	for _, way := range signIns {
		t.Run(way.name, func(t *testing.T) {
			s := newTestAuthServer(t)
			registered, err := s.Register(context.Background(), backendrpc.RegisterRequest{Username: "cam", Password: operatorPassword})
			if err != nil {
				t.Fatal(err)
			}
			send := way.prepare(t, s, registered.RecoveryCode)
			first, err := send(s)
			if err != nil {
				t.Fatal(err)
			}
			var kept []byte
			if err := s.store.db.QueryRow(`SELECT response_body FROM idempotency_keys`).Scan(&kept); err != nil {
				t.Fatal(err)
			}
			for name, secret := range map[string]string{"access": first.AccessToken, "refresh": first.RefreshToken, "device": first.DeviceID} {
				if secret == "" || bytes.Contains(kept, []byte(secret)) {
					t.Errorf("the %s value is empty or can be read in what is kept", name)
				}
			}
			again, err := send(s)
			if err != nil || again != first {
				t.Fatalf("the retry got another answer: %v", err)
			}
			// An answer that somebody changed is refused.
			if _, err := s.store.db.Exec(`UPDATE idempotency_keys SET response_body = ?`, append(kept[:len(kept)-1:len(kept)-1], kept[len(kept)-1]^1)); err != nil {
				t.Fatal(err)
			}
			if _, err := send(s); err == nil {
				t.Error("a changed answer was accepted")
			}
		})
	}
}

// Readable answers of earlier versions go when the store is opened. Others stay.
func TestOpenStoreForgetsReadableSignIns(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cashflux-server.db")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := store.UpsertUser(User{ID: "u1", Provider: "github", Subject: "alice", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	readable, err := json.Marshal(backendrpc.TokenPairResponse{AccessToken: "a", RefreshToken: "r"})
	if err != nil {
		t.Fatal(err)
	}
	const checkout = "/v1/billing/checkout"
	rows := map[string][]byte{backendrpc.MethodAuthLogin: readable, backendrpc.MethodAuthRedeemPairingCode: readable,
		backendrpc.MethodAuthResetPassword: readable, checkout: []byte(`{"url":"x"}`)}
	for route, body := range rows {
		if err := store.PutIdempotencyResult(IdempotencyResult{UserID: "u1", Route: route, Key: "old", RequestHash: "h", ResponseBody: body, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.PutIdempotencyResult(IdempotencyResult{UserID: "u1", Route: backendrpc.MethodAuthLogin, Key: "sealed", RequestHash: "h", ResponseBody: []byte{1, '{'}, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if store, err = OpenStore(path); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	for route := range rows {
		if _, found, err := store.GetIdempotencyResult("u1", route, "old"); err != nil || found != (route == checkout) {
			t.Errorf("%s: found %v, %v", route, found, err)
		}
	}
	if _, found, err := store.GetIdempotencyResult("u1", backendrpc.MethodAuthLogin, "sealed"); err != nil || !found {
		t.Errorf("a sealed answer is gone: %v", err)
	}
}
