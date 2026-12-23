// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
)

// elsewhere is a service that sends every request to moved on to another address, and answers the
// others with what says holds for their path.
func elsewhere(t *testing.T, moved string, says map[string]string) (address string, arrived *atomic.Int32) {
	t.Helper()
	arrived = new(atomic.Int32)
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { arrived.Add(1) }))
	t.Cleanup(other.Close)
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == moved {
			http.Redirect(w, r, other.URL+r.URL.Path, http.StatusTemporaryRedirect)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(says[r.URL.Path]))
	}))
	t.Cleanup(service.Close)
	return service.URL, arrived
}

func TestSignInStaysAtItsAddress(t *testing.T) {
	for _, moved := range []string{"/token", "/user"} {
		address, arrived := elsewhere(t, moved, map[string]string{"/token": `{"access_token":"provider-token"}`, "/user": `{"id":42}`})
		store := openTestStore(t)
		mux := NewMux(Config{AuthMode: "oauth", MasterKey: "0123456789abcdef0123456789abcdef", OAuthProviders: map[string]OAuthProviderConfig{
			"github": {ClientID: "id", ClientSecret: "secret", RedirectURL: "http://127.0.0.1/v1/auth/github/callback", TokenURL: address + "/token", UserURL: address + "/user"},
		}}, store)
		request := httptest.NewRequest(http.MethodGet, "/v1/auth/github/callback?code=oauth-code&state=state-1", nil)
		request.AddCookie(&http.Cookie{Name: oauthStateCookie, Value: "state-1.verifier-1.nonce-1"})
		got := httptest.NewRecorder()
		mux.ServeHTTP(got, request)
		if got.Code != http.StatusBadGateway || !strings.Contains(got.Body.String(), "You are not signed in.") {
			t.Errorf("%s: %d %s", moved, got.Code, got.Body)
		}
		if arrived.Load() != 0 {
			t.Errorf("%s: %d requests went to the other address", moved, arrived.Load())
		}
		if cookies := got.Result().Cookies(); len(cookies) != 0 {
			t.Errorf("%s: it left %v", moved, cookies)
		}
		if _, there, err := store.GetUserByID("github:42"); err != nil || there {
			t.Errorf("%s: there is an account: %v", moved, err)
		}
	}
}

func TestBuyingStaysAtItsAddress(t *testing.T) {
	const token, buy, webhook = "/v1/oauth2/token", "/v1/billing/subscriptions", "/v1/notifications/verify-webhook-signature"
	for name, c := range map[string]struct {
		provider, moved, page string
	}{
		"stripe":            {"stripe", "/checkout/sessions", "checkout"},
		"stripe, manage":    {"stripe", "/billing_portal/sessions", "portal"},
		"paypal, its token": {"paypal", token, "checkout"},
		"paypal":            {"paypal", buy, "checkout"},
	} {
		address, arrived := elsewhere(t, c.moved, map[string]string{token: `{"access_token":"provider-token"}`})
		store := openTestStore(t)
		cfg := paypalTestConfig(address)
		cfg.AuthMode, cfg.Token, cfg.Billing, cfg.AppOrigin = "token", "dev-token", true, "*"
		cfg.StripeAPIBaseURL, cfg.StripeSecretKey, cfg.StripePriceAnnual = address, "sk_test", "price_annual"
		user, _ := authUserForToken("dev-token", cfg, store)
		if err := store.UpsertUser(User{ID: user.ID, Provider: "token", Subject: user.ID, CreatedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
		had := false
		if c.page == "portal" {
			had = true
			if err := store.PutSubscription(Subscription{UserID: user.ID, Provider: "stripe", ProviderCustomer: "cus_1", ProviderSubscription: "sub_1", Status: "active", Plan: "annual"}); err != nil {
				t.Fatal(err)
			}
		}
		request := httptest.NewRequest(http.MethodPost, "/v1/billing/"+c.page+"?provider="+c.provider, strings.NewReader(`{}`))
		request.Header.Set("Authorization", "Bearer dev-token")
		request.Header.Set("Content-Type", "application/json")
		request.Header.Set(idempotencyKeyHeader, "again")
		got := httptest.NewRecorder()
		NewMux(cfg, store).ServeHTTP(got, request)
		if got.Code != http.StatusBadGateway || !strings.Contains(got.Body.String(), "Nothing was bought or changed.") {
			t.Errorf("%s: %d %s", name, got.Code, got.Body)
		}
		if arrived.Load() != 0 {
			t.Errorf("%s: %d requests went to the other address", name, arrived.Load())
		}
		if _, there, err := store.GetSubscription(user.ID); err != nil || there != had {
			t.Errorf("%s: a subscription is there: %t, %v", name, there, err)
		}
		if _, there, err := store.GetIdempotencyResult(user.ID, request.URL.Path, "again"); err != nil || there {
			t.Errorf("%s: a second try would get the first answer: %v", name, err)
		}
		if c.page != "checkout" {
			continue
		}
		ctx := ContextWithAuthUser(context.Background(), user)
		_, err := newBillingService(store, cfg).CreateCheckoutSession(ctx, backendrpc.CreateCheckoutSessionRequest{Provider: c.provider, Plan: "annual"})
		if status.Code(err) != codes.Unavailable || !strings.Contains(err.Error(), "Nothing was bought or changed.") {
			t.Errorf("%s in the app: %v", name, err)
		}
	}

	// News from PayPal that cannot be verified changes nothing.
	address, arrived := elsewhere(t, webhook, map[string]string{token: `{"access_token":"provider-token"}`})
	if got, err := (paypalProvider{}).VerifyWebhook(t.Context(), paypalTestConfig(address), http.Header{}, []byte(`{"id":"e"}`), time.Now()); err == nil || arrived.Load() != 0 {
		t.Errorf("%+v, %v, %d requests at the other address", got, err, arrived.Load())
	}
}

// Every request of the server to another service goes through newOutboundClient.
func TestOneWayOut(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal(files, err)
	}
	own := map[string]bool{"DefaultClient": true, "Client": true, "Get": true, "Head": true, "Post": true, "PostForm": true, "DefaultTransport": true, "Transport": true}
	found := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		set := token.NewFileSet()
		file, err := parser.ParseFile(set, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			at, ok := n.(*ast.SelectorExpr)
			if !ok || !own[at.Sel.Name] {
				return true
			}
			if from, ok := at.X.(*ast.Ident); !ok || from.Name != "http" {
				return true
			}
			if found++; name != "outbound.go" {
				t.Errorf("%s: http.%s is not newOutboundClient", set.Position(at.Pos()), at.Sel.Name)
			}
			return true
		})
	}
	if found == 0 {
		t.Error("the test finds nothing, not even the client of outbound.go")
	}
}
