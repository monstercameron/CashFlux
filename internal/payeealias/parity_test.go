// SPDX-License-Identifier: MIT

package payeealias

import (
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
)

var (
	oldTrailingRef   = regexp.MustCompile(`(?i)[\s#*]+[A-Z0-9()-]*\d[A-Z0-9()-]*$`)
	oldCollapseSpace = regexp.MustCompile(`\s+`)
)

func oldNormalize(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	upper := strings.ToUpper(s)
	for _, r := range rulePack {
		if !strings.HasPrefix(upper, strings.ToUpper(r.Prefix)) {
			continue
		}
		if r.Canonical != "" {
			return r.Canonical
		}
		rest := strings.TrimSpace(s[len(r.Prefix):])
		rest = strings.TrimLeft(rest, "*#-:—– ")
		if cleaned := oldTidy(rest); cleaned != "" {
			return cleaned
		}
		break
	}
	return oldTidy(s)
}

func oldTidy(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	stripped := s
	for range 4 {
		next := strings.TrimSpace(oldTrailingRef.ReplaceAllString(stripped, ""))
		if next == "" || next == stripped {
			break
		}
		stripped = next
	}
	if stripped == "" {
		stripped = s
	}
	stripped = oldCollapseSpace.ReplaceAllString(stripped, " ")
	if needsTitleCase(stripped) {
		return titleCase(stripped)
	}
	return stripped
}

// TestNormalizeParityMatchesRegexp compares old regexp-based Normalize against the scanner-based
// implementation across edge cases and 2,000 random merchant descriptors.
func TestNormalizeParityMatchesRegexp(t *testing.T) {
	cases := []string{
		"", "   ", "\t\n", "12345", "#1234", "*99", "  *2K4RT0",
		"AMZN Mktp US*2K4RT0", "DD DOORDASH WINGSTOP 855-431-0459",
		"PAYPAL *STEAMGAMES  #90210", "SQ *BLUE BOTTLE 425-6816830",
		"TST* JOES BBQ LLC 00123 #456", "Café\t\tMünich  (2026) #9",
		"Shop\v123", "Shop\u00a0123", "Store #12 #34 #56 #78 #99",
		"Shop -123-", "Shop (555)-1234", "Shop 123abc", "Shop abc",
	}
	for _, c := range cases {
		if got, want := Normalize(c), oldNormalize(c); got != want {
			t.Fatalf("Normalize(%q) = %q, want %q", c, got, want)
		}
	}
	tokens := []string{
		"Market", "AMZN", "MKTP", "PAYPAL", "DD", "DOORDASH", "SQ", "TST*", "MSFT",
		"Café", "BBQ", "LLC", "1234", "#99", "*2K4RT0", "855-431-0459", "(01)",
		" ", "  ", "\t", "*", "#", "-", "abc", "x9",
	}
	rng := rand.New(rand.NewPCG(313, 2026))
	for i := range 2000 {
		var b strings.Builder
		n := rng.IntN(8)
		for range n {
			b.WriteString(tokens[rng.IntN(len(tokens))])
		}
		in := b.String()
		if got, want := Normalize(in), oldNormalize(in); got != want {
			t.Fatalf("seed %d Normalize(%q) = %q, want %q", i, in, got, want)
		}
	}
}
