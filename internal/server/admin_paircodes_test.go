// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
)

// A code for an account is given by one set of rules, for a new device and for one whose code is issued
// again, and the lists offer the second only where it would be given.
func TestWhoGetsAPairingCode(t *testing.T) {
	for _, test := range []struct {
		name, caller, account string
		change                func(*Store, string) error
		want                  int
	}{
		{"a member", "listed", "member", nil, http.StatusOK},
		{"an owner, for a listed admin", "listed", "cam", nil, http.StatusForbidden},
		{"an owner, for another owner", "other", "cam", nil, http.StatusForbidden},
		{"an owner, for themselves", "cam", "cam", nil, http.StatusOK},
		{"an owner, for the server's token", "", "cam", nil, http.StatusOK},
		{"an account that became an owner", "listed", "member", func(s *Store, id string) error { return s.UpdateUserIdentity(id, "", RoleOwner) }, http.StatusForbidden},
		{"a suspended account", "cam", "member", func(s *Store, id string) error { return s.SetUserSuspended(id, true, time.Now().UTC()) }, http.StatusPreconditionFailed},
		{"a deleted account", "cam", "member", func(s *Store, id string) error { _, err := s.DeleteAccount(id); return err }, http.StatusNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			h, cfg, store := operatorServer(t)
			createAdminSessionUser(t, store, "other", operatorPassword, RoleOwner)
			send := func(method, path, body string) (int, []byte) {
				if test.caller == "" {
					w := adminReq(t, h, method, path, cfg.Token, body)
					return w.Code, w.Body.Bytes()
				}
				w := operatorRequest(t, cfg, store, h, "local:"+test.caller, method, path, body)
				return w.Code, w.Body.Bytes()
			}
			now, account := time.Now().UTC(), "local:"+test.account
			device, _, err := store.MintPendingDevice("Laptop", now)
			if err != nil {
				t.Fatal(err)
			}
			waiting, _, err := store.MintPendingDevice("Tablet", now)
			if err != nil {
				t.Fatal(err)
			}
			// The account itself attached the laptop, and its code was not used.
			attached, first, err := attachPendingDeviceToUser(store, device, account, accountCaller{ID: account}, now)
			if err != nil || !attached {
				t.Fatalf("attach: %v, %v", attached, err)
			}
			if test.change != nil {
				if err := test.change(store, account); err != nil {
					t.Fatal(err)
				}
			}

			_, body := send(http.MethodGet, "/v1/admin/devices", "")
			var devices []AdminDeviceResponse
			if err := json.Unmarshal(body, &devices); err != nil || len(devices) != 2 {
				t.Fatalf("devices are %s, %v", body, err)
			}
			for _, row := range devices {
				if row.Reissuable != (row.DeviceID == device && test.want == http.StatusOK) {
					t.Errorf("the list offers it for %s: %v, the answer would be %d", row.Label, row.Reissuable, test.want)
				}
			}
			if code, body := send(http.MethodPost, "/v1/admin/pending-devices/"+waiting+"/attach", `{"userId":"`+account+`"}`); code != test.want {
				t.Errorf("a new device: got %d %s, want %d", code, body, test.want)
			}
			if row, _, err := store.GetPendingDevice(waiting); err != nil || (row.PairingCode != "") != (test.want == http.StatusOK) {
				t.Errorf("the new device has a code: %v, %v", row.PairingCode != "", err)
			}
			if code, body := send(http.MethodPost, "/v1/admin/pending-devices/"+device+"/reissue", ""); code != test.want {
				t.Errorf("a code again: got %d %s, want %d", code, body, test.want)
			}
			if row, _, err := store.GetPendingDevice(device); err != nil || (row.PairingCode != first) != (test.want == http.StatusOK) {
				t.Errorf("a new code was given: %v, %v", row.PairingCode != first, err)
			}
		})
	}
}

// A device has one code: a new one ends the one before, and a used one cannot be issued again.
func TestANewCodeEndsTheOneBefore(t *testing.T) {
	h, cfg, store := operatorServer(t)
	now := time.Now().UTC()
	device, _, err := store.MintPendingDevice("Laptop", now)
	if err != nil {
		t.Fatal(err)
	}
	reissue := func() (int, string) {
		w := adminReq(t, h, http.MethodPost, "/v1/admin/pending-devices/"+device+"/reissue", cfg.Token, "")
		var answer AdminPendingDeviceDecisionResponse
		if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil {
			t.Fatal(err)
		}
		return w.Code, answer.PairingCode
	}
	attached, first, err := attachPendingDeviceToUser(store, device, "local:member", accountCaller{ID: "local:member"}, now)
	if err != nil || !attached {
		t.Fatalf("attach: %v, %v", attached, err)
	}
	_, second := reissue()
	status, third := reissue()
	if status != http.StatusOK || third == "" {
		t.Fatalf("reissue: %d %q", status, third)
	}
	service := newAuthService(store, cfg)
	for _, code := range []struct {
		name, code string
		works      bool
	}{{"the first", first, false}, {"the second", second, false}, {"the last", third, true}} {
		_, err := service.RedeemPairingCode(context.Background(), backendrpc.RedeemPairingCodeRequest{PairingCode: code.code, DeviceLabel: code.name})
		if (err == nil) != code.works {
			t.Errorf("%s code: %v", code.name, err)
		}
	}
	if status, code := reissue(); status != http.StatusPreconditionFailed || code != "" {
		t.Errorf("after it was used: %d %q", status, code)
	}
}
