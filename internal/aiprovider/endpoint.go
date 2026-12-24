// SPDX-License-Identifier: MIT

package aiprovider

import (
	"errors"
	"net/netip"
	"net/url"
	"strings"
)

// openAI is where requests go while no other address is set.
const openAI = "https://api.openai.com/v1"

// OpenAI returns the address of OpenAI, for the server, which passes requests on to it.
func OpenAI() string { return openAI }

// ErrAddress is returned for an address that cannot be used.
var ErrAddress = errors.New("the address of the AI service cannot be used")

// Address returns the address of the AI service: the one that was set, or that of OpenAI when none
// was. It has no slash at the end. A set address that cannot be used is an error and never replaced by
// another one. It has to start with https, or with http when it is on this device or in the
// household's own network, because everything sent to it can be read on the way.
func Address(set string) (string, error) {
	set = strings.TrimSpace(set)
	if set == "" {
		return openAI, nil
	}
	u, err := url.Parse(set)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", ErrAddress
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !isNear(u.Hostname())) {
		return "", ErrAddress
	}
	u.Host = strings.ToLower(u.Host)
	return strings.TrimRight(u.String(), "/"), nil
}

// Near reports whether an address is on this device or in the household's own network, where it can be
// reached without the internet.
func Near(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.Hostname() != "" && isNear(u.Hostname())
}

// isNear reports whether a host is on this device or in the household's own network: a local name, a
// name without a domain, or a private address.
func isNear(host string) bool {
	host = strings.ToLower(host)
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
	}
	return !strings.Contains(host, ".") || strings.HasSuffix(host, ".local") || host == "host.docker.internal"
}

// SameService reports whether two addresses belong to the same service, whatever their paths.
func SameService(a, b string) bool {
	one, errA := url.Parse(a)
	two, errB := url.Parse(b)
	return errA == nil && errB == nil && one.Host != "" && one.Scheme == two.Scheme && strings.EqualFold(one.Host, two.Host)
}

// IsLocalEndpoint reports whether a base URL points at a loopback/local host — the
// honest "no key leaves the house" path. Used to soften the UI (a local endpoint
// needs no real API key) and to label the active endpoint. It inspects the host
// only, so a path or query never fools the check.
func IsLocalEndpoint(baseURL string) bool {
	s := strings.TrimSpace(strings.ToLower(baseURL))
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if i := strings.IndexAny(s, "/?#"); i >= 0 {
		s = s[:i]
	}
	host := s
	// Bracketed IPv6 literal, e.g. [::1]:8080 -> ::1.
	if strings.HasPrefix(host, "[") {
		if j := strings.Index(host, "]"); j >= 0 {
			host = host[1:j]
		}
	} else if i := strings.LastIndex(host, ":"); i >= 0 {
		host = host[:i]
	}
	switch host {
	case "localhost", "127.0.0.1", "::1", "0.0.0.0", "host.docker.internal":
		return true
	}
	return strings.HasSuffix(host, ".local")
}
