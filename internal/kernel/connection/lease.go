// SPDX-License-Identifier: MIT

package connection

import (
	"encoding/json"
	"net/url"
	"strings"
	"time"
)

// Lease is a timed cross-tab claim held while renewing a session credential.
type Lease struct {
	Owner     string
	ExpiresAt time.Time
}

type wireLease struct {
	Owner     string    `json:"owner"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// NewLease returns a lease owned by owner lasting for ttl from now.
func NewLease(owner string, now time.Time, ttl time.Duration) Lease {
	return Lease{Owner: owner, ExpiresAt: now.Add(ttl)}
}

// ParseLease decodes a stored lease. Empty or malformed data reports false.
func ParseLease(raw string) (Lease, bool) {
	if strings.TrimSpace(raw) == "" {
		return Lease{}, false
	}
	var w wireLease
	if err := json.Unmarshal([]byte(raw), &w); err != nil || w.Owner == "" {
		return Lease{}, false
	}
	return Lease{Owner: w.Owner, ExpiresAt: w.ExpiresAt}, true
}

// Available reports whether owner may claim or renew this lease at now.
func (l Lease) Available(owner string, now time.Time) bool {
	return l.Owner == "" || l.Owner == owner || !l.ExpiresAt.After(now)
}

// HeldBy reports whether the lease is currently owned by owner.
func (l Lease) HeldBy(owner string) bool {
	return owner != "" && l.Owner == owner
}

// Encode serializes the lease for shared browser storage.
func (l Lease) Encode() (string, error) {
	raw, err := json.Marshal(wireLease{Owner: l.Owner, ExpiresAt: l.ExpiresAt})
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// NormalizeOrigin normalizes raw to "scheme://host[:port]" (omitting default ports
// 80 for http and 443 for https) and returns "" for invalid or non-HTTP URLs.
func NormalizeOrigin(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return ""
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port != "" {
		return scheme + "://" + host + ":" + port
	}
	return scheme + "://" + host
}

// SameOrigin reports whether both endpoints are valid HTTP(S) URLs with the same origin.
func SameOrigin(a, b string) bool {
	oa, ob := NormalizeOrigin(a), NormalizeOrigin(b)
	return oa != "" && oa == ob
}
