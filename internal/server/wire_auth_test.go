// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/authrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc/grpccodec"
	"github.com/monstercameron/CashFlux/internal/syncbridge"
)

func newAuthWireTestServer(t *testing.T, cfg Config, times timing) (*Frame, *httptest.Server, *Store, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "auth-wire.db")
	st, err := OpenStore(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if cfg.DataDir == "" {
		cfg.DataDir = dir
	}
	if cfg.AuthMode == "" {
		cfg.AuthMode = "token"
	}
	if cfg.SessionKey == "" {
		cfg.SessionKey = "0123456789abcdef0123456789abcdef"
	}
	frame, handler, err := newServer(cfg, st, times)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = frame.Shutdown(ctx)
	})
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return frame, srv, st, dbPath
}

func postRawRPC(t *testing.T, url, body, origin, token string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// TestAuthRPCPublicSetMatchesSkipMap guards against any procedure accidentally
// becoming public or losing its auth/entitlement requirement.
func TestAuthRPCPublicSetMatchesSkipMap(t *testing.T) {
	procToGRPC := map[string]string{
		authrpc.ProcEnroll:               backendrpc.MethodAuthEnroll,
		authrpc.ProcRedeemPairingCode:    backendrpc.MethodAuthRedeemPairingCode,
		authrpc.ProcRegister:             backendrpc.MethodAuthRegister,
		authrpc.ProcLogin:                backendrpc.MethodAuthLogin,
		authrpc.ProcResetPassword:        backendrpc.MethodAuthResetPassword,
		authrpc.ProcRefreshToken:         backendrpc.MethodAuthRefreshToken,
		authrpc.ProcLogout:               backendrpc.MethodAuthLogout,
		authrpc.ProcListDevices:          backendrpc.MethodAuthListDevices,
		authrpc.ProcRevokeDevice:         backendrpc.MethodAuthRevokeDevice,
		authrpc.ProcRequestDevicePairing: backendrpc.MethodAuthRequestDevicePairing,
		authrpc.ProcCancelDevicePairing:  backendrpc.MethodAuthCancelDevicePairing,
		authrpc.ProcSetPassword:          backendrpc.MethodAuthSetPassword,
		authrpc.ProcWatchPairingStatus:   backendrpc.MethodAuthWatchPairingStatus,
		authrpc.ProcGetEntitlement:       backendrpc.MethodAccountGetEntitlement,
		authrpc.ProcUploadBlob:           backendrpc.MethodBlobUploadBlob,
		authrpc.ProcDownloadBlob:         backendrpc.MethodBlobDownloadBlob,
	}
	// Every declared procedure must appear in the mapping above.
	for _, name := range append(authrpc.Registry.RPCNames(), authrpc.PublicStreamRegistry.RPCNames()...) {
		if _, ok := procToGRPC[name]; !ok {
			t.Fatalf("unmapped authrpc procedure %q", name)
		}
	}
	// Every public auth procedure must be in authInterceptorSkipMethods and vice versa.
	for proc, grpcMethod := range procToGRPC {
		isPublic := skipsAuthAndEntitlement(grpcMethod)
		if grpcMethod == backendrpc.MethodAccountGetEntitlement {
			if isPublic || !skipsEntitlementCheck(grpcMethod) {
				t.Fatalf("GetEntitlement must require auth and skip entitlement only")
			}
			continue
		}
		if strings.HasPrefix(grpcMethod, "/cashflux.v1.AuthService/") {
			wantPublic := authInterceptorSkipMethods[grpcMethod]
			if isPublic != wantPublic {
				t.Fatalf("%s (%s): isPublic=%v, want %v", proc, grpcMethod, isPublic, wantPublic)
			}
		} else if isPublic {
			t.Fatalf("non-auth procedure %s (%s) must not be public", proc, grpcMethod)
		}
	}
	// Build a real server with Billing=true and verify every non-public call refuses no token.
	frame, srv, st, _ := newAuthWireTestServer(t, Config{Billing: true, RegistrationOpen: true}, timing{})
	_ = frame
	now := time.Now().UTC()
	if err := st.UpsertUser(User{ID: "ent-unpaid", Provider: "test", Subject: "unpaid", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertUser(User{ID: "ent-paid", Provider: "test", Subject: "paid", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutSubscription(Subscription{
		UserID: "ent-paid", Provider: "stripe", ProviderCustomer: "c-paid",
		ProviderSubscription: "s-paid", Plan: "cloud", Status: "active",
		CurrentPeriodEnd: now.Add(time.Hour), UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertUser(User{ID: "ent-susp", Provider: "test", Subject: "susp", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserSuspended("ent-susp", true, now); err != nil {
		t.Fatal(err)
	}

	anon := authrpc.NewClient(srv.URL, nil)
	ctx := context.Background()
	if _, err := anon.ListDevices(ctx, backendrpc.ListDevicesRequest{}); !errors.Is(err, authrpc.ErrUnauthenticated) {
		t.Fatalf("anon ListDevices = %v, want ErrUnauthenticated", err)
	}
	if _, err := anon.RevokeDevice(ctx, backendrpc.RevokeDeviceRequest{FamilyID: "x"}); !errors.Is(err, authrpc.ErrUnauthenticated) {
		t.Fatalf("anon RevokeDevice = %v, want ErrUnauthenticated", err)
	}
	if _, err := anon.SetPassword(ctx, backendrpc.SetPasswordRequest{Username: "u", Password: "password123"}); !errors.Is(err, authrpc.ErrUnauthenticated) {
		t.Fatalf("anon SetPassword = %v, want ErrUnauthenticated", err)
	}
	if _, err := anon.GetEntitlement(ctx, backendrpc.GetEntitlementRequest{}); !errors.Is(err, authrpc.ErrUnauthenticated) {
		t.Fatalf("anon GetEntitlement = %v, want ErrUnauthenticated", err)
	}

	// GetEntitlement requires auth, skips entitlement, reports Active=false for unpaid & suspended.
	unpaidTok := mintTestSession(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, "ent-unpaid", time.Minute)
	unpaidClient := authrpc.NewClient(srv.URL, func() string { return unpaidTok })
	ent, err := unpaidClient.GetEntitlement(ctx, backendrpc.GetEntitlementRequest{})
	if err != nil || ent.Active || ent.Reason != backendrpc.EntitlementReasonPlanTierInsufficient {
		t.Fatalf("unpaid GetEntitlement = (%+v, %v)", ent, err)
	}
	if _, err := unpaidClient.ListDevices(ctx, backendrpc.ListDevicesRequest{}); !errors.Is(err, authrpc.ErrForbidden) {
		t.Fatalf("unpaid ListDevices = %v, want ErrForbidden", err)
	}
	suspTok := mintTestSession(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, "ent-susp", time.Minute)
	suspEnt, err := authrpc.NewClient(srv.URL, func() string { return suspTok }).GetEntitlement(ctx, backendrpc.GetEntitlementRequest{})
	if err != nil || suspEnt.Active || suspEnt.Reason != backendrpc.EntitlementReasonAdminSuspended {
		t.Fatalf("suspended GetEntitlement = (%+v, %v)", suspEnt, err)
	}
	paidTok := mintTestSession(t, Config{SessionKey: "0123456789abcdef0123456789abcdef"}, "ent-paid", time.Minute)
	paidEnt, err := authrpc.NewClient(srv.URL, func() string { return paidTok }).GetEntitlement(ctx, backendrpc.GetEntitlementRequest{})
	if err != nil || !paidEnt.Active || paidEnt.Reason != backendrpc.EntitlementReasonOK {
		t.Fatalf("paid GetEntitlement = (%+v, %v)", paidEnt, err)
	}
}

func TestAuthWireRegistrationPolicyClosedAndOpen(t *testing.T) {
	ctx := context.Background()
	_, closedSrv, _, _ := newAuthWireTestServer(t, Config{RegistrationOpen: false}, timing{})
	closedClient := authrpc.NewClient(closedSrv.URL, nil)
	if _, err := closedClient.Enroll(ctx, backendrpc.EnrollRequest{DeviceLabel: "dev"}); !errors.Is(err, authrpc.ErrUnimplemented) {
		t.Fatalf("Enroll err = %v, want ErrUnimplemented", err)
	}
	if _, err := closedClient.Register(ctx, backendrpc.RegisterRequest{
		Username: "closed-u", Password: "correct-horse-battery", DeviceLabel: "dev",
	}); !errors.Is(err, authrpc.ErrUnimplemented) {
		t.Fatalf("closed Register err = %v, want ErrUnimplemented", err)
	}

	_, openSrv, _, _ := newAuthWireTestServer(t, Config{RegistrationOpen: true}, timing{})
	openClient := authrpc.NewClient(openSrv.URL, nil)
	pair, err := openClient.Register(ctx, backendrpc.RegisterRequest{
		Username: "open-u", Password: "correct-horse-battery", DeviceLabel: "dev",
	})
	if err != nil || pair.AccessToken == "" || pair.RefreshToken == "" || pair.RecoveryCode == "" {
		t.Fatalf("open Register = (%+v, %v)", pair, err)
	}
}

func TestAuthWireFullDeviceLifecycleAndRevokeSemantics(t *testing.T) {
	cfg := Config{RegistrationOpen: false}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{watchPairingPoll: 20 * time.Millisecond})
	ctx := context.Background()
	deviceID := "browser-device-bind-1"
	anon := authrpc.NewClient(srv.URL, nil, authrpc.WithDeviceID(func() string { return deviceID }))

	// 1. Request device pairing.
	reqResp, err := anon.RequestDevicePairing(ctx, backendrpc.RequestDevicePairingRequest{DeviceLabel: "Laptop A"})
	if err != nil || reqResp.DeviceID == "" {
		t.Fatalf("RequestDevicePairing = (%+v, %v)", reqResp, err)
	}
	// Cancel works on a separate request.
	cancelReq, err := anon.RequestDevicePairing(ctx, backendrpc.RequestDevicePairingRequest{DeviceLabel: "Laptop Cancel"})
	if err != nil {
		t.Fatal(err)
	}
	if cr, err := anon.CancelDevicePairing(ctx, backendrpc.CancelDevicePairingRequest{DeviceID: cancelReq.DeviceID}); err != nil || !cr.Canceled {
		t.Fatalf("CancelDevicePairing = (%+v, %v)", cr, err)
	}

	// 2. WatchPairingStatus receives approval after admin approves.
	evCh := make(chan backendrpc.PairingStatusEvent, 1)
	watchDone := make(chan error, 1)
	go func() {
		watchDone <- anon.WatchPairingStatus(ctx, backendrpc.WatchPairingStatusRequest{DeviceID: reqResp.DeviceID}, func(ev backendrpc.PairingStatusEvent) {
			evCh <- ev
		})
	}()
	now := time.Now().UTC()
	if err := st.UpsertUser(User{ID: "paired-owner", Provider: "test", Subject: "owner", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	code, _, err := st.MintPairingCode("paired-owner", now)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := st.ApprovePendingDevice(reqResp.DeviceID, code, now); err != nil || !ok {
		t.Fatalf("ApprovePendingDevice = (%v, %v)", ok, err)
	}
	var approved backendrpc.PairingStatusEvent
	select {
	case approved = <-evCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for approved PairingStatusEvent")
	}
	if approved.Status != PendingDeviceStatusApproved || approved.PairingCode != code {
		t.Fatalf("approved event = %+v, want code %q", approved, code)
	}
	if err := <-watchDone; err != nil {
		t.Fatalf("WatchPairingStatus err = %v", err)
	}

	// 3. Redeem pairing code.
	pair1, err := anon.RedeemPairingCode(ctx, backendrpc.RedeemPairingCodeRequest{
		PairingCode: approved.PairingCode, DeviceLabel: "Laptop A",
	})
	if err != nil || pair1.AccessToken == "" || pair1.RefreshToken == "" {
		t.Fatalf("RedeemPairingCode = (%+v, %v)", pair1, err)
	}
	// Single-use: second redeem refused.
	if _, err := anon.RedeemPairingCode(ctx, backendrpc.RedeemPairingCodeRequest{
		PairingCode: approved.PairingCode, DeviceLabel: "Laptop B",
	}); !errors.Is(err, authrpc.ErrUnauthenticated) {
		t.Fatalf("reused pairing code err = %v, want ErrUnauthenticated", err)
	}

	// 4. SetPassword (bootstrap first password, no current password needed).
	tok := pair1.AccessToken
	authed := authrpc.NewClient(srv.URL, func() string { return tok }, authrpc.WithDeviceID(func() string { return deviceID }))
	setResp, err := authed.SetPassword(ctx, backendrpc.SetPasswordRequest{
		Username: "alice", Password: "correct-horse-battery",
	})
	if err != nil || setResp.RecoveryCode == "" || setResp.AccessToken == "" || setResp.RefreshToken == "" {
		t.Fatalf("SetPassword = (%+v, %v)", setResp, err)
	}
	tok = setResp.AccessToken

	// ResetPassword rotates password & recovery code and revokes old refresh token.
	resetResp, err := anon.ResetPassword(ctx, backendrpc.ResetPasswordRequest{
		Username: "alice", RecoveryCode: setResp.RecoveryCode, NewPassword: "new-correct-horse-battery", DeviceLabel: "Laptop Reset",
	})
	if err != nil || resetResp.RecoveryCode == "" || resetResp.RefreshToken == "" {
		t.Fatalf("ResetPassword = (%+v, %v)", resetResp, err)
	}
	if _, err := anon.RefreshToken(ctx, backendrpc.RefreshTokenRequest{RefreshToken: setResp.RefreshToken}); !errors.Is(err, authrpc.ErrUnauthenticated) {
		t.Fatalf("old refresh after ResetPassword = %v, want ErrUnauthenticated", err)
	}

	// 5. Login with new password.
	loginPair, err := anon.Login(ctx, backendrpc.LoginRequest{
		Username: "alice", Password: "new-correct-horse-battery", DeviceLabel: "Phone B",
	})
	if err != nil || loginPair.AccessToken == "" || loginPair.RefreshToken == "" {
		t.Fatalf("Login = (%+v, %v)", loginPair, err)
	}

	// 6. RefreshToken rotation + bound grace window + reuse detection.
	rot1, err := anon.RefreshToken(ctx, backendrpc.RefreshTokenRequest{RefreshToken: loginPair.RefreshToken})
	if err != nil || rot1.RefreshToken == loginPair.RefreshToken {
		t.Fatalf("first RefreshToken = (%+v, %v)", rot1, err)
	}
	// Same bound device within grace gets fresh access + same successor refresh.
	grace, err := anon.RefreshToken(ctx, backendrpc.RefreshTokenRequest{RefreshToken: loginPair.RefreshToken})
	if err != nil || grace.RefreshToken != rot1.RefreshToken || grace.AccessToken == rot1.AccessToken {
		t.Fatalf("grace RefreshToken = (%+v, %v)", grace, err)
	}
	// Different device replaying the consumed token revokes the entire family.
	otherDev := authrpc.NewClient(srv.URL, nil, authrpc.WithDeviceID(func() string { return "attacker-device" }))
	if _, err := otherDev.RefreshToken(ctx, backendrpc.RefreshTokenRequest{RefreshToken: loginPair.RefreshToken}); !errors.Is(err, authrpc.ErrUnauthenticated) {
		t.Fatalf("unbound replay err = %v, want ErrUnauthenticated", err)
	}
	if _, err := anon.RefreshToken(ctx, backendrpc.RefreshTokenRequest{RefreshToken: rot1.RefreshToken}); !errors.Is(err, authrpc.ErrUnauthenticated) {
		t.Fatalf("successor after reuse revocation err = %v, want ErrUnauthenticated", err)
	}

	// 7. Login again, list devices, revoke device, verify refresh refused.
	victimPair, err := anon.Login(ctx, backendrpc.LoginRequest{
		Username: "alice", Password: "new-correct-horse-battery", DeviceLabel: "Tablet C",
	})
	if err != nil {
		t.Fatal(err)
	}
	victimClient := authrpc.NewClient(srv.URL, func() string { return victimPair.AccessToken })
	list, err := victimClient.ListDevices(ctx, backendrpc.ListDevicesRequest{})
	if err != nil || len(list.Devices) < 2 {
		t.Fatalf("ListDevices = (%+v, %v)", list, err)
	}
	rev, err := victimClient.RevokeDevice(ctx, backendrpc.RevokeDeviceRequest{FamilyID: victimPair.DeviceID})
	if err != nil || !rev.Revoked {
		t.Fatalf("RevokeDevice = (%+v, %v)", rev, err)
	}
	if _, err := anon.RefreshToken(ctx, backendrpc.RefreshTokenRequest{RefreshToken: victimPair.RefreshToken}); !errors.Is(err, authrpc.ErrUnauthenticated) {
		t.Fatalf("refresh after RevokeDevice = %v, want ErrUnauthenticated", err)
	}
	// Access tokens are stateless JWTs (15m TTL) with no family revocation check:
	// the already-issued access token stays accepted until it expires.
	if _, err := victimClient.ListDevices(ctx, backendrpc.ListDevicesRequest{}); err != nil {
		t.Fatalf("stateless access token after RevokeDevice unexpectedly failed: %v", err)
	}

	// 8. Logout revokes its refresh family idempotently.
	out1, err := anon.Logout(ctx, backendrpc.LogoutRequest{RefreshToken: resetResp.RefreshToken})
	if err != nil || !out1.Revoked {
		t.Fatalf("Logout = (%+v, %v)", out1, err)
	}
	out2, err := anon.Logout(ctx, backendrpc.LogoutRequest{RefreshToken: resetResp.RefreshToken})
	if err != nil || out2.Revoked {
		t.Fatalf("second Logout = (%+v, %v), want Revoked=false", out2, err)
	}
}

func TestAuthWireCrossTransportPairingAndSharedLimits(t *testing.T) {
	cfg := Config{RegistrationOpen: true, AppOrigin: "*"}
	_, srv, st, _ := newAuthWireTestServer(t, cfg, timing{})
	ctx := context.Background()
	wireClient := authrpc.NewClient(srv.URL, nil)

	conn, err := syncbridge.Dial(ctx, syncbridge.Config{ServerURL: srv.URL, Token: "unauth-placeholder"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	// Pairing code created for an account registered over /grpc is redeemed over Wire.
	var regResp backendrpc.TokenPairResponse
	if err := conn.Invoke(ctx, backendrpc.MethodAuthRegister, backendrpc.RegisterRequest{
		Username: "cross-u", Password: "correct-horse-battery", DeviceLabel: "grpc-dev",
	}, &regResp, grpccodec.CallOptions()...); err != nil {
		t.Fatalf("/grpc Register: %v", err)
	}
	code, _, err := st.MintPairingCode(localUserID("cross-u"), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if pair, err := wireClient.RedeemPairingCode(ctx, backendrpc.RedeemPairingCodeRequest{
		PairingCode: code, DeviceLabel: "wire-dev",
	}); err != nil || pair.AccessToken == "" {
		t.Fatalf("Wire RedeemPairingCode of /grpc account = (%+v, %v)", pair, err)
	}

	// Cross-transport: pairing code attempts are counted together across /grpc and Wire.
	for range 5 {
		var tmp backendrpc.TokenPairResponse
		_ = conn.Invoke(ctx, backendrpc.MethodAuthRedeemPairingCode, backendrpc.RedeemPairingCodeRequest{
			PairingCode: "000000", DeviceLabel: "shared-label",
		}, &tmp, grpccodec.CallOptions()...)
	}
	for range 5 {
		_, _ = wireClient.RedeemPairingCode(ctx, backendrpc.RedeemPairingCodeRequest{
			PairingCode: "000000", DeviceLabel: "shared-label",
		})
	}
	if _, err := wireClient.RedeemPairingCode(ctx, backendrpc.RedeemPairingCodeRequest{
		PairingCode: "000000", DeviceLabel: "shared-label",
	}); !errors.Is(err, authrpc.ErrRateLimited) {
		t.Fatalf("11th pairing redeem over Wire err = %v, want ErrRateLimited", err)
	}
	var tmpPair backendrpc.TokenPairResponse
	if err := conn.Invoke(ctx, backendrpc.MethodAuthRedeemPairingCode, backendrpc.RedeemPairingCodeRequest{
		PairingCode: "000000", DeviceLabel: "shared-label",
	}, &tmpPair, grpccodec.CallOptions()...); err == nil || !strings.Contains(err.Error(), "too many pairing attempts") {
		t.Fatalf("12th pairing redeem over /grpc err = %v, want rate limit", err)
	}

	// Shared Register limiter (short passwords skip bcrypt, still count against limiter).
	for range 3 {
		var tmp backendrpc.TokenPairResponse
		_ = conn.Invoke(ctx, backendrpc.MethodAuthRegister, backendrpc.RegisterRequest{
			Username: "reg-lim", Password: "x", DeviceLabel: "shared-reg-dev",
		}, &tmp, grpccodec.CallOptions()...)
	}
	for range 2 {
		_, _ = wireClient.Register(ctx, backendrpc.RegisterRequest{
			Username: "reg-lim", Password: "x", DeviceLabel: "shared-reg-dev",
		})
	}
	if _, err := wireClient.Register(ctx, backendrpc.RegisterRequest{
		Username: "reg-lim", Password: "x", DeviceLabel: "shared-reg-dev",
	}); !errors.Is(err, authrpc.ErrRateLimited) {
		t.Fatalf("6th Register over Wire err = %v, want ErrRateLimited", err)
	}

	// Shared ResetPassword limiter (unknown username hits dummy bcrypt only for first 5, wait: count 3+2).
	for range 3 {
		var tmp backendrpc.TokenPairResponse
		_ = conn.Invoke(ctx, backendrpc.MethodAuthResetPassword, backendrpc.ResetPasswordRequest{
			Username: "rst-lim", RecoveryCode: "WRONG", NewPassword: "new-password-123",
		}, &tmp, grpccodec.CallOptions()...)
	}
	for range 2 {
		_, _ = wireClient.ResetPassword(ctx, backendrpc.ResetPasswordRequest{
			Username: "rst-lim", RecoveryCode: "WRONG", NewPassword: "new-password-123",
		})
	}
	if _, err := wireClient.ResetPassword(ctx, backendrpc.ResetPasswordRequest{
		Username: "rst-lim", RecoveryCode: "WRONG", NewPassword: "new-password-123",
	}); !errors.Is(err, authrpc.ErrRateLimited) {
		t.Fatalf("6th ResetPassword over Wire err = %v, want ErrRateLimited", err)
	}

	// Shared login attempt limiter: 5 over /grpc + 5 over Wire = 10 allowed, 11th refused on both.
	for range 5 {
		var tmp backendrpc.TokenPairResponse
		_ = conn.Invoke(ctx, backendrpc.MethodAuthLogin, backendrpc.LoginRequest{
			Username: "limit-target", Password: "wrong-password",
		}, &tmp, grpccodec.CallOptions()...)
	}
	for range 5 {
		_, _ = wireClient.Login(ctx, backendrpc.LoginRequest{
			Username: "limit-target", Password: "wrong-password",
		})
	}
	if _, err := wireClient.Login(ctx, backendrpc.LoginRequest{
		Username: "limit-target", Password: "wrong-password",
	}); !errors.Is(err, authrpc.ErrRateLimited) {
		t.Fatalf("11th login over Wire err = %v, want ErrRateLimited", err)
	}
	var tmp backendrpc.TokenPairResponse
	if err := conn.Invoke(ctx, backendrpc.MethodAuthLogin, backendrpc.LoginRequest{
		Username: "limit-target", Password: "wrong-password",
	}, &tmp, grpccodec.CallOptions()...); err == nil || !strings.Contains(err.Error(), "too many login attempts") {
		t.Fatalf("12th login over /grpc err = %v, want rate limit", err)
	}
}
