// SPDX-License-Identifier: MIT

// Package payeealias cleans up noisy processor payee strings ("AMZN Mktp
// US*2K4RT0" → "Amazon") and resolves a raw payee to a clean display name (TX1).
//
// It has no syscall/js dependency and imports only internal/domain + stdlib, so
// it compiles and unit-tests on native Go.
//
// Resolution order (see Resolver.Resolve):
//  1. a learned alias (exact match on the raw payee, case-insensitive) — the user
//     renamed this payee once and asked to always show it that way;
//  2. the built-in normalizer rule pack (Normalize) — strips common processor
//     prefixes/suffixes and title-cases the remainder;
//  3. the raw payee unchanged, when nothing cleaner is known.
//
// The mapping is view-layer only: the raw payee is never mutated on the
// transaction (single-source rule). Callers apply it at display and at
// rules/search/recurring matching so one clean name unifies everything.
package payeealias

import (
	"strings"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func isASCIISpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\f' || b == '\r'
}

func isRefSep(b byte) bool {
	return isASCIISpace(b) || b == '#' || b == '*'
}

func isRefChar(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '(' || b == ')' || b == '-'
}

// stripTrailingRef trims one trailing match of (?i)[\s#*]+[A-Z0-9()-]*\d[A-Z0-9()-]*$.
// The separator and token character classes are disjoint, so scanning from the end finds the exact
// same leftmost match as the regexp with no allocation.
func stripTrailingRef(s string) (string, bool) {
	i := len(s)
	hasDigit := false
	for i > 0 && isRefChar(s[i-1]) {
		i--
		if s[i] >= '0' && s[i] <= '9' {
			hasDigit = true
		}
	}
	if !hasDigit {
		return s, false
	}
	sepEnd := i
	for i > 0 && isRefSep(s[i-1]) {
		i--
	}
	if i == sepEnd {
		return s, false
	}
	return s[:i], true
}

// collapseASCIISpace collapses runs of ASCII whitespace (\t\n\f\r ) to a single space.
func collapseASCIISpace(s string) string {
	need := false
	prevSpace := false
	for i := 0; i < len(s); i++ {
		if isASCIISpace(s[i]) {
			if s[i] != ' ' || prevSpace {
				need = true
				break
			}
			prevSpace = true
		} else {
			prevSpace = false
		}
	}
	if !need {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	prevSpace = false
	for i := 0; i < len(s); i++ {
		if isASCIISpace(s[i]) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
		} else {
			b.WriteByte(s[i])
			prevSpace = false
		}
	}
	return b.String()
}

// prefixRule strips a known processor prefix and optionally forces a canonical
// display name. When Canonical is non-empty the whole string resolves to it;
// otherwise the remainder (after the prefix) is cleaned and title-cased.
type prefixRule struct {
	// Prefix is matched case-insensitively at the very start of the trimmed
	// payee. It should include its own trailing separator (space, '*') so it
	// does not swallow a real name character.
	Prefix string
	// Canonical, when set, is the exact display name to use (e.g. an "AMZN Mktp"
	// prefix always means "Amazon"). When empty, the remainder is cleaned.
	Canonical string
}

// rulePack is the starter set of processor-noise rules. Order matters: the first
// matching prefix wins, so longer/more-specific prefixes are listed first.
var rulePack = []prefixRule{
	{Prefix: "AMZN MKTP", Canonical: "Amazon"},
	{Prefix: "AMZN.COM", Canonical: "Amazon"},
	{Prefix: "AMAZON MKTPL", Canonical: "Amazon"},
	{Prefix: "AMZN", Canonical: "Amazon"},
	{Prefix: "AMAZON PRIME", Canonical: "Amazon Prime"},
	{Prefix: "VENMO PAYMENT", Canonical: "Venmo"},
	{Prefix: "VENMO", Canonical: "Venmo"},
	{Prefix: "PAYPAL *"}, // "PAYPAL *STEAMGAMES" → "Steamgames"
	{Prefix: "PAYPAL"},
	// Delivery platforms bill under the RESTAURANT they delivered from ("DD
	// DOORDASH WINGSTOP"), which spawns a fresh "merchant" per takeaway order.
	// The merchant is the platform; the restaurant is an order detail.
	{Prefix: "DD *DOORDASH", Canonical: "DoorDash"},
	{Prefix: "DD DOORDASH", Canonical: "DoorDash"},
	{Prefix: "DOORDASH", Canonical: "DoorDash"},
	{Prefix: "UBER EATS", Canonical: "Uber Eats"},
	{Prefix: "UBER *EATS", Canonical: "Uber Eats"},
	{Prefix: "GRUBHUB", Canonical: "Grubhub"},
	// Microsoft bills its consumer services through one descriptor prefix
	// ("MSFT * XBOX GAME PASS"); the service after it is the real name.
	{Prefix: "MSFT *"},
	{Prefix: "MSFT*"},
	{Prefix: "MSFT "},
	{Prefix: "SQ *"},    // Square: "SQ *BLUE BOTTLE" → "Blue Bottle"
	{Prefix: "TST*"},    // Toast: "TST* JOES PIZZA" → "Joes Pizza"
	{Prefix: "CKE*"},    // Clover: "CKE*THE CORNER CAFE" → "The Corner Cafe"
	{Prefix: "SP*"},     // "SP*" merchant code
	{Prefix: "SP "},     // "SP MERCHANT CO" → "Merchant Co"
	{Prefix: "APLPAY "}, // Apple Pay wrapper: "APLPAY TARGET" → "Target"
	{Prefix: "APLPAY"},
}

// Normalize applies the built-in rule pack to a raw payee and returns a clean
// display name. When no rule matches it strips only trailing reference noise and
// tidies casing. It never returns an empty string for a non-empty trimmed input;
// if cleaning would empty the string it falls back to the trimmed raw payee.
func Normalize(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}

	upper := strings.ToUpper(s)
	for _, r := range rulePack {
		if !strings.HasPrefix(upper, r.Prefix) {
			continue
		}
		if r.Canonical != "" {
			return r.Canonical
		}
		rest := strings.TrimSpace(s[len(r.Prefix):])
		rest = strings.TrimLeft(rest, "*#-:—– ")
		cleaned := tidy(rest)
		if cleaned != "" {
			return cleaned
		}
		// Prefix with no meaningful remainder — fall back to tidying the whole.
		break
	}

	return tidy(s)
}

// tidy strips trailing reference noise and normalises casing/whitespace. If the
// result would be empty it returns the collapsed-but-otherwise-unchanged input.
func tidy(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Descriptors often carry MORE than one trailing reference ("… 425 6816830"),
	// so strip repeatedly rather than once. Bounded, and never down to nothing:
	// a name that is entirely reference noise keeps its last token.
	stripped := s
	for range 4 {
		cut, ok := stripTrailingRef(stripped)
		if !ok {
			break
		}
		next := strings.TrimSpace(cut)
		if next == "" || next == stripped {
			break
		}
		stripped = next
	}
	if stripped == "" {
		stripped = s
	}
	stripped = collapseASCIISpace(stripped)
	if needsTitleCase(stripped) {
		return titleCase(stripped)
	}
	return stripped
}

// needsTitleCase reports whether s is all lowercase or predominantly uppercase
// (same 2:1 measure as payeeclean.isMostlyUpper), so mixed-case bank names keep their spelling.
func needsTitleCase(s string) bool {
	var upper, lower int
	for _, r := range s {
		if unicode.IsUpper(r) {
			upper++
		} else if unicode.IsLower(r) {
			lower++
		}
	}
	return lower > 0 && upper == 0 || upper > 0 && upper >= lower*2
}

// knownAcronyms are business-suffix/acronym words preserved uppercase by
// titleCase (so "JOES BBQ LLC" → "Joes BBQ LLC" rather than "Llc").
var knownAcronyms = map[string]bool{
	"LLC": true, "INC": true, "LLP": true, "LTD": true, "CO": false,
	"USA": true, "ATM": true, "BBQ": true, "DVD": true, "TV": true,
	"US": false, "PC": true, "AMC": true, "IHOP": true, "KFC": true,
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func isKnownAcronymASCII(w string) bool {
	if len(w) < 2 || len(w) > 4 {
		return false
	}
	var buf [4]byte
	for i := 0; i < len(w); i++ {
		c := w[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		buf[i] = c
	}
	return knownAcronyms[string(buf[:len(w)])]
}

// titleCase upper-cases the first letter of each word and lower-cases the rest,
// so "JOES PIZZA" → "Joes Pizza". Words in knownAcronyms are preserved uppercase.
func titleCase(s string) string {
	if isASCII(s) {
		var b strings.Builder
		b.Grow(len(s))
		i := 0
		firstWord := true
		for i < len(s) {
			for i < len(s) && isASCIISpace(s[i]) {
				i++
			}
			if i >= len(s) {
				break
			}
			start := i
			for i < len(s) && !isASCIISpace(s[i]) {
				i++
			}
			w := s[start:i]
			if !firstWord {
				b.WriteByte(' ')
			}
			firstWord = false
			if isKnownAcronymASCII(w) {
				for j := 0; j < len(w); j++ {
					c := w[j]
					if c >= 'a' && c <= 'z' {
						c -= 'a' - 'A'
					}
					b.WriteByte(c)
				}
				continue
			}
			c0 := w[0]
			if c0 >= 'a' && c0 <= 'z' {
				c0 -= 'a' - 'A'
			}
			b.WriteByte(c0)
			for j := 1; j < len(w); j++ {
				c := w[j]
				if c >= 'A' && c <= 'Z' {
					c += 'a' - 'A'
				}
				b.WriteByte(c)
			}
		}
		return b.String()
	}
	words := strings.Fields(s)
	for i, w := range words {
		if knownAcronyms[strings.ToUpper(w)] {
			words[i] = strings.ToUpper(w)
			continue
		}
		lower := strings.ToLower(w)
		r := []rune(lower)
		r[0] = []rune(strings.ToUpper(string(r[0])))[0]
		words[i] = string(r)
	}
	return strings.Join(words, " ")
}

// Resolver maps raw payee strings to clean display names using learned aliases
// first and the rule pack as a fallback. Build one with NewResolver from the
// current alias table; it is read-only and cheap to construct.
type Resolver struct {
	// learned maps a lower-cased raw payee to its learned display name.
	learned map[string]string
}

// NewResolver builds a Resolver from the persisted alias table. Later entries for
// the same raw payee (case-insensitively) win, matching last-write semantics.
func NewResolver(aliases []domain.PayeeAlias) *Resolver {
	m := make(map[string]string, len(aliases))
	for _, a := range aliases {
		raw := strings.TrimSpace(a.RawPayee)
		disp := strings.TrimSpace(a.Display)
		if raw == "" || disp == "" {
			continue
		}
		m[strings.ToLower(raw)] = disp
	}
	return &Resolver{learned: m}
}

// Resolve returns the clean display name for a raw payee: a learned alias if one
// exists (exact, case-insensitive), otherwise the rule-pack normalization,
// otherwise the trimmed raw payee. An all-whitespace input returns "".
func (r *Resolver) Resolve(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if r != nil {
		if disp, ok := r.learned[strings.ToLower(s)]; ok {
			return disp
		}
	}
	return Normalize(s)
}

// HasLearned reports whether a learned alias exists for the raw payee (exact,
// case-insensitive). Callers use this to avoid re-offering "always show X as Y"
// for a payee that is already aliased.
func (r *Resolver) HasLearned(raw string) bool {
	if r == nil {
		return false
	}
	_, ok := r.learned[strings.ToLower(strings.TrimSpace(raw))]
	return ok
}
