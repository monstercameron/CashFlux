// SPDX-License-Identifier: MIT

package domain

import (
	"math"
	"time"

	"github.com/monstercameron/CashFlux/internal/money"
)

func (p *jsonScanner) readBool(dst *bool) bool {
	if p.takeNull() {
		return true
	}
	if p.i+4 <= len(p.b) && p.b[p.i] == 't' && p.b[p.i+1] == 'r' && p.b[p.i+2] == 'u' && p.b[p.i+3] == 'e' {
		p.i += 4
		*dst = true
		return true
	}
	if p.i+5 <= len(p.b) && p.b[p.i] == 'f' && p.b[p.i+1] == 'a' && p.b[p.i+2] == 'l' && p.b[p.i+3] == 's' && p.b[p.i+4] == 'e' {
		p.i += 5
		*dst = false
		return true
	}
	return false
}

func (p *jsonScanner) readInt64(dst *int64) bool {
	if p.takeNull() {
		return true
	}
	neg := false
	if p.i < len(p.b) && p.b[p.i] == '-' {
		neg = true
		p.i++
	}
	digits := p.i
	var acc uint64
	limit := uint64(math.MaxInt64)
	if neg {
		limit = uint64(math.MaxInt64) + 1
	}
	for p.i < len(p.b) {
		c := p.b[p.i]
		if c < '0' || c > '9' {
			break
		}
		d := uint64(c - '0')
		if acc > (limit-d)/10 {
			return false
		}
		acc = acc*10 + d
		p.i++
	}
	if p.i == digits {
		return false
	}
	// Leading zero before another digit, fraction, or exponent falls back.
	if p.b[digits] == '0' && p.i-digits > 1 {
		return false
	}
	if p.i < len(p.b) && (p.b[p.i] == '.' || p.b[p.i] == 'e' || p.b[p.i] == 'E') {
		return false
	}
	if neg {
		*dst = -int64(acc)
	} else {
		*dst = int64(acc)
	}
	return true
}

func (p *jsonScanner) readTime(dst *time.Time) bool {
	if p.takeNull() {
		return true
	}
	text, escaped, ok := p.strBytes()
	if !ok || escaped {
		return false
	}
	t, ok := parseRFC3339UTC(text)
	if !ok {
		return false
	}
	*dst = t
	return true
}

// parseRFC3339UTC parses "YYYY-MM-DDTHH:MM:SSZ" (with optional fractional seconds) directly.
func parseRFC3339UTC(s []byte) (time.Time, bool) {
	if len(s) < 20 || s[4] != '-' || s[7] != '-' || s[10] != 'T' || s[13] != ':' || s[16] != ':' || s[len(s)-1] != 'Z' {
		return time.Time{}, false
	}
	y1, ok1 := two(s, 0)
	y2, ok2 := two(s, 2)
	mo, ok3 := two(s, 5)
	d, ok4 := two(s, 8)
	h, ok5 := two(s, 11)
	mi, ok6 := two(s, 14)
	sec, ok7 := two(s, 17)
	if !(ok1 && ok2 && ok3 && ok4 && ok5 && ok6 && ok7) || mo < 1 || mo > 12 || d < 1 || h > 23 || mi > 59 || sec > 59 {
		return time.Time{}, false
	}
	year := y1*100 + y2
	if d > daysInMonth(year, time.Month(mo)) {
		return time.Time{}, false
	}
	nsec := 0
	if len(s) > 20 {
		if s[19] != '.' || len(s) == 21 || len(s) > 30 {
			return time.Time{}, false
		}
		scale := 100_000_000
		for _, c := range s[20 : len(s)-1] {
			if c < '0' || c > '9' {
				return time.Time{}, false
			}
			nsec += int(c-'0') * scale
			scale /= 10
		}
	}
	days := civilDays(year, mo, d)
	return time.Unix(days*86400+int64(h*3600+mi*60+sec), int64(nsec)).UTC(), true
}

// civilDays returns days since 1970-01-01 using Howard Hinnant's civil-from-days inverse.
func civilDays(year, month, day int) int64 {
	y := int64(year)
	if month <= 2 {
		y--
	}
	era := y / 400
	if y < 0 {
		era = (y - 399) / 400
	}
	yoe := y - era*400
	m := int64(month)
	if m > 2 {
		m -= 3
	} else {
		m += 9
	}
	doy := (153*m+2)/5 + int64(day) - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146097 + doe - 719468
}

func two(s []byte, off int) (int, bool) {
	a, b := s[off], s[off+1]
	if a < '0' || a > '9' || b < '0' || b > '9' {
		return 0, false
	}
	return int(a-'0')*10 + int(b-'0'), true
}

func (p *jsonScanner) readMoney(dst *money.Money) bool {
	if p.takeNull() {
		return true
	}
	if !p.take('{') {
		return false
	}
	p.ws()
	if p.take('}') {
		return true
	}
	for {
		p.ws()
		key, ok := p.key()
		if !ok {
			return false
		}
		p.ws()
		if !p.take(':') {
			return false
		}
		p.ws()
		switch string(key) {
		case "Amount":
			if !p.readInt64(&dst.Amount) {
				return false
			}
		case "Currency":
			if !p.readInterned(&dst.Currency) {
				return false
			}
		default:
			return false
		}
		p.ws()
		if p.take(',') {
			continue
		}
		return p.take('}')
	}
}

func (p *jsonScanner) readStrings(dst *[]string) bool {
	if p.takeNull() {
		*dst = nil
		return true
	}
	if !p.take('[') {
		return false
	}
	p.ws()
	if p.take(']') {
		*dst = []string{}
		return true
	}
	var out []string
	for {
		p.ws()
		s, ok := p.internedStr()
		if !ok {
			return false
		}
		out = append(out, s)
		p.ws()
		if p.take(',') {
			continue
		}
		if !p.take(']') {
			return false
		}
		*dst = out
		return true
	}
}

func (p *jsonScanner) readSplits(dst *[]CategorySplit) bool {
	if p.takeNull() {
		*dst = nil
		return true
	}
	if !p.take('[') {
		return false
	}
	p.ws()
	if p.take(']') {
		*dst = []CategorySplit{}
		return true
	}
	var out []CategorySplit
	for {
		p.ws()
		if !p.take('{') {
			return false
		}
		var sp CategorySplit
		p.ws()
		if !p.take('}') {
			for {
				p.ws()
				key, ok := p.key()
				if !ok {
					return false
				}
				p.ws()
				if !p.take(':') {
					return false
				}
				p.ws()
				switch string(key) {
				case "categoryId":
					if !p.readInterned(&sp.CategoryID) {
						return false
					}
				case "amount":
					if !p.readMoney(&sp.Amount) {
						return false
					}
				case "memberId":
					if !p.readInterned(&sp.MemberID) {
						return false
					}
				default:
					return false
				}
				p.ws()
				if p.take(',') {
					continue
				}
				if !p.take('}') {
					return false
				}
				break
			}
		}
		out = append(out, sp)
		p.ws()
		if p.take(',') {
			continue
		}
		if !p.take(']') {
			return false
		}
		*dst = out
		return true
	}
}
