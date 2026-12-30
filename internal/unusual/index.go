// SPDX-License-Identifier: MIT

package unusual

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
)

type dupKey struct {
	account  string
	day      int64
	amount   int64
	currency string
	payee    string
}

type normMerchant struct {
	base   string
	dedupe string
}

type seasonKey struct {
	merchant string
	month    time.Month
}

// seasonMin stores the two smallest distinct years seen for a (merchant, month) pair.
// A set of years contains at least two distinct years strictly before y iff its
// second-smallest distinct year is strictly before y.
type seasonMin struct {
	n      uint8
	y0, y1 int
}

func (s *seasonMin) add(y int) {
	switch s.n {
	case 0:
		s.n, s.y0 = 1, y
	case 1:
		if y == s.y0 {
			return
		}
		s.n = 2
		if y < s.y0 {
			s.y0, s.y1 = y, s.y0
		} else {
			s.y1 = y
		}
	default:
		if y == s.y0 || y == s.y1 || y > s.y1 {
			return
		}
		if y < s.y0 {
			s.y1, s.y0 = s.y0, y
		} else {
			s.y1 = y
		}
	}
}

func (s seasonMin) hasTwoBefore(y int) bool {
	return s.n == 2 && s.y1 < y
}

func rawMerchant(t *domain.Transaction) string {
	p := t.Payee
	if p != "" {
		if p[0] > ' ' && p[0] < 0x80 { // a letter: other blanks than a space start with a byte above 0x7f
			return p
		}
		if strings.TrimSpace(p) != "" {
			return p
		}
	}
	return t.Desc
}

func normalizeMerchant(raw string, cache map[string]normMerchant) normMerchant {
	if m, ok := cache[raw]; ok {
		return m
	}
	trimmed := strings.TrimSpace(raw)
	base := strings.ToLower(trimmed)
	dedupe := base
	if !isSingleSpaceASCII(trimmed) {
		dedupe = strings.ToLower(strings.Join(strings.Fields(raw), " "))
	}
	m := normMerchant{base: base, dedupe: dedupe}
	cache[raw] = m
	return m
}

func isSingleSpaceASCII(s string) bool {
	prevSpace := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			return false
		}
		if c == ' ' {
			if prevSpace {
				return false
			}
			prevSpace = true
		} else if c <= ' ' {
			return false
		} else {
			prevSpace = false
		}
	}
	return true
}

func upperCurrency(s string) string {
	if len(s) == 3 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z' && s[2] >= 'A' && s[2] <= 'Z' {
		return s
	}
	return strings.ToUpper(s)
}
