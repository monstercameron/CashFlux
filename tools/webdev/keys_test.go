// SPDX-License-Identifier: MIT

package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/airelay"
)

func TestTheKeyIsPutInOnTheWayOut(t *testing.T) {
	keys := map[string]string{airelay.Jev: "real"}
	for name, test := range map[string]struct{ host, service, sent, want string }{
		"the stand-in":         {"localhost:8091", airelay.Jev, "Bearer " + standIn, "Bearer real"},
		"by its number":        {"127.0.0.1:8091", airelay.Jev, "Bearer " + standIn, "Bearer real"},
		"a key of the person":  {"localhost:8091", airelay.Jev, "Bearer own", "Bearer own"},
		"a service without":    {"localhost:8091", airelay.OpenAI, "Bearer " + standIn, "Bearer " + standIn},
		"a name that leads us": {"evil.example:8091", airelay.Jev, "Bearer " + standIn, "Bearer " + standIn},
		"nothing":              {"localhost:8091", airelay.Jev, "", ""},
	} {
		var got string
		next := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.Header.Get("Authorization") })
		r := httptest.NewRequest("GET", "http://"+test.host+airelay.Path+test.service+"/models", nil)
		r.Header.Set("Authorization", test.sent)
		withKeys(keys, next).ServeHTTP(httptest.NewRecorder(), r)
		if got != test.want {
			t.Errorf("%s: %q went out, want %q", name, got, test.want)
		}
	}
}

func TestThePageLearnsWhichServicesThereAre(t *testing.T) {
	for _, variable := range variables {
		t.Setenv(variable, "")
	}
	if got := connected(known()); got != "" {
		t.Errorf("without keys: %q", got)
	}
	for _, variable := range variables {
		t.Setenv(variable, " key ")
	}
	if got := connected(known()); got != "openai typesafe" || known()[airelay.Jev] != "key" {
		t.Errorf("with keys: %q", got)
	}
}

func TestThemeInitScriptServedWithStrictCSP(t *testing.T) {
	rec := httptest.NewRecorder()
	themeInit(rec, httptest.NewRequest("GET", "/theme-init.js", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("Content-Type = %q", ct)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); strings.Contains(csp, "unsafe-inline") && strings.Contains(csp, "script-src 'self' 'unsafe-inline'") {
		t.Errorf("CSP must not allow unsafe-inline scripts: %q", csp)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `cashflux.mode`) || !strings.Contains(body, `dataset.theme`) {
		t.Errorf("unexpected theme-init script: %q", body)
	}
	if !strings.Contains(shell, `<script src="/theme-init.js"></script>`) {
		t.Errorf("dev shell missing /theme-init.js script tag")
	}
}
