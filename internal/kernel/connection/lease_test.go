// SPDX-License-Identifier: MIT

package connection_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/connection"
)

func TestLeaseLifecycle(t *testing.T) {
	t0 := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	if _, ok := connection.ParseLease(""); ok {
		t.Fatal("empty string parsed as lease")
	}
	if _, ok := connection.ParseLease("{not json"); ok {
		t.Fatal("malformed JSON parsed as lease")
	}
	if _, ok := connection.ParseLease(`{"owner":"","expiresAt":"2026-12-23T12:00:15Z"}`); ok {
		t.Fatal("empty owner parsed as lease")
	}

	lease := connection.NewLease("tab-a", t0, 15*time.Second)
	raw, err := lease.Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	parsed, ok := connection.ParseLease(raw)
	if !ok || !parsed.HeldBy("tab-a") || parsed.HeldBy("tab-b") || !parsed.ExpiresAt.Equal(t0.Add(15*time.Second)) {
		t.Fatalf("ParseLease(%s) = (%+v, %v)", raw, parsed, ok)
	}

	// Active lease is available to its own owner, not to another tab.
	if !parsed.Available("tab-a", t0.Add(5*time.Second)) {
		t.Fatal("active lease should be available to its own owner")
	}
	if parsed.Available("tab-b", t0.Add(5*time.Second)) {
		t.Fatal("active lease should not be available to another tab")
	}

	// At and after expiry, another tab may take over.
	if !parsed.Available("tab-b", t0.Add(15*time.Second)) {
		t.Fatal("expired lease at boundary should be available")
	}
	if !parsed.Available("tab-b", t0.Add(20*time.Second)) {
		t.Fatal("expired lease should be available")
	}

	// Zero lease is always free.
	if !(connection.Lease{}).Available("tab-b", t0) {
		t.Fatal("zero lease should be available")
	}
}

func TestNormalizeAndSameOrigin(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"https://sync.example", "https://SYNC.EXAMPLE:443/v1/me", true},
		{"http://localhost:80", "http://localhost/path", true},
		{"https://[::1]:443/a", "https://[::1]/b", true},
		{"https://sync.example:8443", "https://sync.example", false},
		{"http://sync.example", "https://sync.example", false},
		{"https://one.example", "https://two.example", false},
		{"ftp://sync.example", "ftp://sync.example", false},
		{"", "https://sync.example", false},
	}
	for _, tc := range cases {
		if got := connection.SameOrigin(tc.a, tc.b); got != tc.want {
			t.Errorf("SameOrigin(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
	if got := connection.NormalizeOrigin("https://[::1]:8443/x"); got != "https://[::1]:8443" {
		t.Errorf("NormalizeOrigin IPv6 with port = %q", got)
	}
}
