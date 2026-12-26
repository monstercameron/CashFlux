// SPDX-License-Identifier: MIT

// Package institution holds the pure rules for the institution directory: which
// colour an institution is drawn in, how a colour is validated on save, and how
// the directory is ordered and offered as quick picks.
package institution

import (
	"errors"
	"net/url"
	"sort"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// DefaultSwatchColor is the colour used when an institution has none set.
const DefaultSwatchColor = "#7c83ff"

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

// SwatchColor returns the colour an institution's chip or stripe is drawn in.
// A stored colour that is not a plain hex value falls back to DefaultSwatchColor.
func SwatchColor(in domain.Institution) string {
	if c := strings.TrimSpace(in.Color); IsHexColor(c) {
		return c
	}
	return DefaultSwatchColor
}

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

// Choices returns the names of the directory's institutions, trimmed, without
// case-insensitive duplicates and ordered with domain.NameLess, for quick picks in
// a prompt. Of two spellings that differ only in case, the one that sorts first
// by plain string comparison is kept, so the result does not depend on map order.
func Choices(insts map[string]domain.Institution) []string {
	names := make([]string, 0, len(insts))
	for _, in := range insts {
		names = append(names, in.CleanName())
	}
	sort.Strings(names)
	return domain.UniqueNames(names)
}
