// SPDX-License-Identifier: MIT

package main

import (
	"net"
	"net/http"
	"os"
	"strings"

	"github.com/monstercameron/CashFlux/internal/airelay"
)

// standIn is the key the page has while this server knows the real one. The real one never reaches the
// page: it is put into a request on its way out.
const standIn = "dev-server"

// variables name the keys in the environment of fw dev. They are its own, so that a key somebody has for
// something else is not used by accident.
var variables = map[string]string{airelay.OpenAI: "CASHFLUX_DEV_OPENAI_KEY", airelay.Jev: "CASHFLUX_DEV_JEV_KEY"}

// known are the services with a key here, by their name in package airelay.
func known() map[string]string {
	keys := map[string]string{}
	for service, variable := range variables {
		if key := strings.TrimSpace(os.Getenv(variable)); key != "" {
			keys[service] = key
		}
	}
	return keys
}

// connected names those services for the page, separated by spaces.
func connected(keys map[string]string) string {
	var names []string
	for _, service := range []string{airelay.OpenAI, airelay.Jev} {
		if keys[service] != "" {
			names = append(names, service)
		}
	}
	return strings.Join(names, " ")
}

// withKeys replaces the stand-in with the key of the service. It does so only for a page of this computer:
// the name of another host can lead here, and its page must not spend anybody's credit.
func withKeys(keys map[string]string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		service, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, airelay.Path), "/")
		if key := keys[service]; key != "" && r.Header.Get("Authorization") == "Bearer "+standIn && local(r.Host) {
			r = r.Clone(r.Context())
			r.Header.Set("Authorization", "Bearer "+key)
		}
		next.ServeHTTP(w, r)
	})
}

func local(host string) bool {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	return host == "localhost" || net.ParseIP(strings.Trim(host, "[]")).IsLoopback()
}
