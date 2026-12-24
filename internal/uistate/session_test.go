// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// The bug this encodes: the Cloud pane decided "signed in" from the STATIC
// preference token while sync authenticated with the ROTATING one. A device
// holding only a rotating session — which is every device paired by approval or
// by an activation code — was told to request access while it was syncing
// happily, and offered "Set a password" in the same breath, which is only shown
// to a device that is already authorized.

func clearTestAuthTokens() {
	browserstore.Remove(AuthAccessTokenKey)
	browserstore.Remove(AuthAccessTokenOriginKey)
	ClearAuthAccessToken()
}

func TestSessionPrefersTheCredentialSyncActuallySends(t *testing.T) {
	clearTestAuthTokens()
	t.Cleanup(clearTestAuthTokens)

	const server = "https://cashflux.example"
	// A rotating session with NO static token is the hosted/paired case that was
	// being reported as signed out.
	SetAuthAccessToken(server, "rotating-abc")
	s := Session(server, "")
	if !s.Present() {
		t.Fatal("a device holding a rotating session must read as signed in")
	}
	if s.Source != CredentialRotating || s.Token != "rotating-abc" {
		t.Fatalf("session = %+v, want the rotating credential", s)
	}

	// The rotating credential outranks a stale static one for the same origin,
	// matching what EffectiveServerToken sends on the wire — the two must not disagree.
	s = Session(server, "static-xyz")
	if s.Source != CredentialRotating || s.Token != "rotating-abc" {
		t.Fatalf("session = %+v, want the rotating credential to win", s)
	}
	if s.Token != EffectiveServerToken(server, "static-xyz") {
		t.Fatalf("Session and EffectiveServerToken disagree: %q vs %q", s.Token, EffectiveServerToken(server, "static-xyz"))
	}
}

func TestTokenIsBoundToServerOrigin(t *testing.T) {
	clearTestAuthTokens()
	t.Cleanup(clearTestAuthTokens)

	SetAuthAccessToken("https://one.example:443/v1", "rotating-one")

	// Same origin (case, default port, and path normalized) receives the rotating token.
	for _, same := range []string{"https://one.example", "https://ONE.EXAMPLE:443/", "https://one.example/v1/me"} {
		if got := EffectiveServerToken(same, "static-fallback"); got != "rotating-one" {
			t.Errorf("EffectiveServerToken(%q) = %q, want rotating-one", same, got)
		}
		if s := Session(same, ""); s.Source != CredentialRotating || s.Token != "rotating-one" {
			t.Errorf("Session(%q) = %+v, want rotating-one", same, s)
		}
	}

	// Different host, scheme, port, or empty target must never receive the rotating token.
	for _, other := range []string{"https://two.example", "http://one.example", "https://one.example:8443", ""} {
		if got := EffectiveServerToken(other, "static-fallback"); got != "static-fallback" {
			t.Errorf("EffectiveServerToken(%q) = %q, want static-fallback", other, got)
		}
		if s := Session(other, ""); s.Present() {
			t.Errorf("Session(%q) = %+v, want absent", other, s)
		}
	}

	// A rotating token with no recorded origin is never handed out.
	clearTestAuthTokens()
	browserstore.SetMemory(AuthAccessTokenKey, "unbound-token")
	if got := EffectiveServerToken("https://one.example", ""); got != "" {
		t.Fatalf("unbound rotating token was returned: %q", got)
	}
	if s := Session("https://one.example", ""); s.Present() {
		t.Fatalf("Session returned unbound token: %+v", s)
	}
}

func TestBackendConnectionActiveRecognizesMemoryOnlySession(t *testing.T) {
	clearTestAuthTokens()
	SetAuthAccessToken("https://cashflux.example", "memory-access")
	t.Cleanup(clearTestAuthTokens)
	pr := prefs.Default()
	pr.ServerURL = "https://cashflux.example"
	pr.BackendDisabled = false
	if !BackendConnectionActive(pr) {
		t.Fatal("backend should be active with a configured URL and memory-only access token")
	}
	pr.ServerURL = "https://other.example"
	if BackendConnectionActive(pr) {
		t.Fatal("backend must not be active when ServerURL points to a different origin")
	}
	pr.ServerURL = "https://cashflux.example"
	pr.BackendDisabled = true
	if BackendConnectionActive(pr) {
		t.Fatal("disabled backend must not be active")
	}
	pr.BackendDisabled = false
	pr.ServerURL = " "
	if BackendConnectionActive(pr) {
		t.Fatal("backend without a configured URL must not be active")
	}
}

func TestAIProviderSwitchDoesNotDisableCloudSync(t *testing.T) {
	clearTestAuthTokens()
	SetAuthAccessToken("https://cashflux.example", "memory-access")
	t.Cleanup(clearTestAuthTokens)
	pr := prefs.Default()
	pr.ServerURL = "https://cashflux.example"
	pr.BackendDisabled = false
	if !BackendConnectionActive(pr) || !BackendAIActive(pr) {
		t.Fatal("connected device should use sync and server AI initially")
	}
	pr.AIProxyDisabled = true
	if !BackendConnectionActive(pr) {
		t.Fatal("direct AI preference must leave cloud sync connected")
	}
	if BackendAIActive(pr) {
		t.Fatal("direct AI preference must turn off only server AI")
	}
	pr.AIProxyDisabled = false
	if !BackendAIActive(pr) {
		t.Fatal("switching back should restore server AI")
	}
	pr.AIDisabled = true
	if !BackendConnectionActive(pr) {
		t.Fatal("turning AI off must leave cloud sync connected")
	}
	if BackendAIActive(pr) || !AIDisabled(pr) {
		t.Fatal("turning AI off must disable server AI")
	}
}

func TestSessionFallsBackToTheStaticToken(t *testing.T) {
	clearTestAuthTokens()
	t.Cleanup(clearTestAuthTokens)

	s := Session("https://cashflux.example", "static-xyz")
	if !s.Present() || s.Source != CredentialStatic || s.Token != "static-xyz" {
		t.Fatalf("session = %+v, want the self-host token", s)
	}
	if s.Token != EffectiveServerToken("https://cashflux.example", "static-xyz") {
		t.Fatalf("Session and EffectiveServerToken disagree: %q vs %q", s.Token, EffectiveServerToken("https://cashflux.example", "static-xyz"))
	}
}

func TestSessionIsAbsentOnlyWhenThereIsNoCredentialAtAll(t *testing.T) {
	clearTestAuthTokens()
	t.Cleanup(clearTestAuthTokens)

	const server = "https://cashflux.example"
	if s := Session(server, ""); s.Present() || s.Source != CredentialNone {
		t.Fatalf("session = %+v, want none", s)
	}
	// Whitespace is not a credential; treating it as one would show a signed-out
	// device the signed-in surface, which is the same class of error inverted.
	if s := Session(server, "   "); s.Present() {
		t.Fatalf("session = %+v, want none for a blank token", s)
	}
	SetAuthAccessToken(server, "   ")
	if s := Session(server, ""); s.Present() {
		t.Fatalf("session = %+v, want none for a blank rotating token", s)
	}
}

func TestAuthWatchFiresOncePerCredentialNotOncePerWrite(t *testing.T) {
	// A rotation writes BOTH the access and the refresh key. Reacting to writes
	// made every other tab drop its socket, rebuild the watch stream and
	// re-flush the queue twice for one rotation. Reacting to the CREDENTIAL
	// collapses that back to one, whichever order the two writes land in.
	clearTestAuthTokens()
	browserstore.Remove(AuthRefreshTokenKey)
	t.Cleanup(func() {
		clearTestAuthTokens()
		browserstore.Remove(AuthRefreshTokenKey)
		authWatchStarted = false
	})

	authWatchStarted = false
	fired := 0
	WatchAuthAcrossTabs(func() { fired++ })

	// One rotation, delivered as two key notifications.
	browserstore.Set(AuthAccessTokenKey, "rotated-1")
	browserstore.Set(AuthRefreshTokenKey, "refresh-1")
	notifyAuthWatchersForTest(AuthAccessTokenKey)
	notifyAuthWatchersForTest(AuthRefreshTokenKey)
	if fired != 1 {
		t.Fatalf("fired %d times for one rotation, want 1", fired)
	}

	// A second, genuinely different credential fires again.
	browserstore.Set(AuthAccessTokenKey, "rotated-2")
	notifyAuthWatchersForTest(AuthAccessTokenKey)
	if fired != 2 {
		t.Fatalf("fired %d times, want 2 after a second rotation", fired)
	}

	// A repeat notification for an unchanged credential does nothing.
	notifyAuthWatchersForTest(AuthRefreshTokenKey)
	if fired != 2 {
		t.Fatalf("fired %d times, want 2 — an unchanged credential must not churn", fired)
	}
}
