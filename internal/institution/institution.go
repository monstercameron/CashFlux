// SPDX-License-Identifier: MIT

// Package institution holds the pure rules for the institution directory: how a
// colour and a website are checked on save, and how the directory is ordered.
package institution

import (
	"errors"
	"net/url"
	"sort"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// ErrInvalidColor reports a colour that is not a plain #rgb or #rrggbb value.
var ErrInvalidColor = errors.New("institution: colour must be #rgb or #rrggbb")

// ErrInvalidURL reports a website address that is not an http or https host.
var ErrInvalidURL = errors.New("institution: website must be an http or https address")

// NormalizeURL validates a bank website address and returns it trimmed. A blank
// value stays blank. People may omit the scheme (e.g. "beaconbank.example"), so
// validation checks with "https://" prepended when no "://" is present. Only
// http and https URLs with a dotted hostname or localhost are accepted.
func NormalizeURL(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return "", ErrInvalidURL
	}
	probe := s
	if !strings.Contains(s, "://") {
		if idx := strings.IndexByte(s, ':'); idx >= 0 {
			if slash := strings.IndexByte(s, '/'); slash < 0 || idx < slash {
				rest := s[idx+1:]
				if slash >= 0 {
					rest = s[idx+1 : slash]
				}
				if rest == "" || strings.ContainsFunc(rest, func(r rune) bool { return r < '0' || r > '9' }) {
					return "", ErrInvalidURL
				}
			}
		}
		probe = "https://" + s
	}
	u, err := url.Parse(probe)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", ErrInvalidURL
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || (!strings.Contains(host, ".") && host != "localhost") || strings.HasPrefix(host, ".") || strings.HasSuffix(host, ".") {
		return "", ErrInvalidURL
	}
	return s, nil
}

// IsHexColor reports whether s is a #rgb or #rrggbb colour.
func IsHexColor(s string) bool {
	if len(s) != 4 && len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		switch {
		case r >= '0' && r <= '9', r >= 'a' && r <= 'f', r >= 'A' && r <= 'F':
		default:
			return false
		}
	}
	return true
}

// NormalizeColor validates a colour typed or picked for an institution and returns
// it trimmed. A blank colour is valid and stays blank, meaning the default swatch.
// The colour is stored data that ends up in a generated style, so anything other
// than a plain hex value is rejected with ErrInvalidColor.
func NormalizeColor(raw string) (string, error) {
	c := strings.TrimSpace(raw)
	if c == "" {
		return "", nil
	}
	if !IsHexColor(c) {
		return "", ErrInvalidColor
	}
	return c, nil
}

// GroupID returns the stable filter ID for a bank known only by name, matching the format used by
// Accounts so links and filters agree across pages.
func GroupID(name string) string { return "bank:" + strings.ToLower(strings.TrimSpace(name)) }

// SortByName orders institutions by trimmed name, case-insensitively, in place.
// Institutions with a blank name sort last, in their incoming order, whatever
// placeholder the view shows for them.
func SortByName(insts []domain.Institution) {
	sort.SliceStable(insts, func(i, j int) bool {
		a, b := insts[i].CleanName(), insts[j].CleanName()
		if (a == "") != (b == "") {
			return b == ""
		}
		return domain.NameLess(a, b)
	})
}
