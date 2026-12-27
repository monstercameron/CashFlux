// SPDX-License-Identifier: MIT

package domain

import (
	"strconv"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/money"
)

// fastDecodeTransaction decodes standard Transaction JSON without reflection.
// It returns false on any unknown field, damaged text, non-standard token,
// or syntax error so the caller falls back to encoding/json with identical
// semantics for every edge case, legacy key, and error message.
func fastDecodeTransaction(data []byte, dst *Transaction) bool {
	p := jsonScanner{b: data}
	p.ws()
	if !p.take('{') {
		return false
	}
	var out Transaction
	p.ws()
	if p.take('}') {
		p.ws()
		if p.i != len(p.b) {
			return false
		}
		out.NormalizeOwners()
		*dst = out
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
		if !applyTxnField(&p, &out, key) {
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
	p.ws()
	if p.i != len(p.b) {
		return false
	}
	out.NormalizeOwners()
	*dst = out
	return true
}

func applyTxnField(p *jsonScanner, out *Transaction, key []byte) bool {
	switch string(key) {
	case "id":
		return p.readStr(&out.ID)
	case "accountId":
		return p.readStr(&out.AccountID)
	case "date":
		return p.readTime(&out.Date)
	case "payee":
		return p.readStr(&out.Payee)
	case "desc":
		return p.readStr(&out.Desc)
	case "categoryId":
		return p.readStr(&out.CategoryID)
	case "amount":
		return p.readMoney(&out.Amount)
	case "splits":
		return p.readSplits(&out.Splits)
	case "transferAccountId":
		return p.readStr(&out.TransferAccountID)
	case "transferGroupId":
		return p.readStr(&out.TransferGroupID)
	case "cleared":
		return p.readBool(&out.Cleared)
	case "clearedAt":
		return p.readTime(&out.ClearedAt)
	case "tags":
		return p.readStrings(&out.Tags)
	case "memberIds":
		return p.readStrings(&out.MemberIDs)
	case "memberId":
		return p.readStr(&out.MemberID)
	case "sourceDocId":
		return p.readStr(&out.SourceDocID)
	case "source":
		var s string
		if !p.readStr(&s) {
			return false
		}
		out.Source = TxnSource(s)
		return true
	case "reviewed":
		return p.readBool(&out.Reviewed)
	case "excludeFromReports":
		return p.readBool(&out.ExcludeFromReports)
	case "balanceCheckpointAt":
		return p.readTime(&out.BalanceCheckpointAt)
	case "note":
		return p.readStr(&out.Note)
	case "holdingId":
		return p.readStr(&out.HoldingID)
	case "goalId":
		return p.readStr(&out.GoalID)
	case "billAccountId":
		return p.readStr(&out.BillAccountID)
	case "subscriptionName":
		return p.readStr(&out.SubscriptionName)
	case "filing":
		var s string
		if !p.readStr(&s) {
			return false
		}
		out.Filing = Filing(s)
		return true
	case "moneyBack":
		return p.readBool(&out.MoneyBack)
	default:
		return false
	}
}

type jsonScanner struct {
	b []byte
	i int
}

func (p *jsonScanner) ws() {
	for p.i < len(p.b) {
		switch p.b[p.i] {
		case ' ', '\t', '\r', '\n':
			p.i++
		default:
			return
		}
	}
}

func (p *jsonScanner) take(c byte) bool {
	if p.i < len(p.b) && p.b[p.i] == c {
		p.i++
		return true
	}
	return false
}

func (p *jsonScanner) takeNull() bool {
	if p.i+4 <= len(p.b) && p.b[p.i] == 'n' && p.b[p.i+1] == 'u' && p.b[p.i+2] == 'l' && p.b[p.i+3] == 'l' {
		p.i += 4
		return true
	}
	return false
}

// key scans the name of a field, which has no escapes. It is only good until the next one is scanned.
func (p *jsonScanner) key() ([]byte, bool) {
	if !p.take('"') {
		return nil, false
	}
	start := p.i
	for ; p.i < len(p.b); p.i++ {
		switch c := p.b[p.i]; {
		case c == '"':
			p.i++
			return p.b[start : p.i-1], true
		case c == '\\' || c < 0x20 || c >= 0x80:
			return nil, false
		}
	}
	return nil, false
}

// str scans a JSON string. Most have neither escapes nor letters outside ASCII.
func (p *jsonScanner) str() (string, bool) {
	if !p.take('"') {
		return "", false
	}
	start, plain := p.i, true
	for ; p.i < len(p.b); p.i++ {
		switch c := p.b[p.i]; {
		case c == '"':
			p.i++
			text := p.b[start : p.i-1]
			if !plain && !utf8.Valid(text) {
				return "", false
			}
			return string(text), true
		case c == '\\':
			return p.escaped(start)
		case c < 0x20:
			return "", false
		case c >= 0x80:
			plain = false
		}
	}
	return "", false
}

// escaped goes on with a string at its first escape. Go writes an ampersand as one, so they are common.
func (p *jsonScanner) escaped(start int) (string, bool) {
	out := append(make([]byte, 0, 64), p.b[start:p.i]...)
	for p.i < len(p.b) {
		c := p.b[p.i]
		p.i++
		switch {
		case c == '"':
			return string(out), utf8.Valid(out)
		case c < 0x20:
			return "", false
		case c != '\\':
			out = append(out, c)
			continue
		}
		if p.i == len(p.b) {
			return "", false
		}
		c = p.b[p.i]
		p.i++
		switch c {
		case '"', '\\', '/':
			out = append(out, c)
		case 'b':
			out = append(out, '\b')
		case 'f':
			out = append(out, '\f')
		case 'n':
			out = append(out, '\n')
		case 'r':
			out = append(out, '\r')
		case 't':
			out = append(out, '\t')
		case 'u':
			letter, ok := p.unicode()
			if !ok {
				return "", false
			}
			out = utf8.AppendRune(out, letter)
		default:
			return "", false
		}
	}
	return "", false
}

// unicode reads the digits after a \u, and the second half of a letter that is written as two.
func (p *jsonScanner) unicode() (rune, bool) {
	first, ok := p.hex()
	if !ok || !utf16.IsSurrogate(first) {
		return first, ok
	}
	if !p.take('\\') || !p.take('u') {
		return 0, false
	}
	second, ok := p.hex()
	letter := utf16.DecodeRune(first, second)
	return letter, ok && letter != utf8.RuneError
}

func (p *jsonScanner) hex() (rune, bool) {
	if p.i+4 > len(p.b) {
		return 0, false
	}
	var out rune
	for _, c := range p.b[p.i : p.i+4] {
		switch {
		case c >= '0' && c <= '9':
			out = out<<4 | rune(c-'0')
		case c >= 'a' && c <= 'f':
			out = out<<4 | rune(c-'a'+10)
		case c >= 'A' && c <= 'F':
			out = out<<4 | rune(c-'A'+10)
		default:
			return 0, false
		}
	}
	p.i += 4
	return out, true
}

func (p *jsonScanner) readStr(dst *string) bool {
	if p.takeNull() {
		return true
	}
	s, ok := p.str()
	if !ok {
		return false
	}
	*dst = s
	return true
}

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
	start := p.i
	if p.i < len(p.b) && p.b[p.i] == '-' {
		p.i++
	}
	digits := p.i
	for p.i < len(p.b) && p.b[p.i] >= '0' && p.b[p.i] <= '9' {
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
	v, err := strconv.ParseInt(string(p.b[start:p.i]), 10, 64)
	if err != nil {
		return false
	}
	*dst = v
	return true
}

func (p *jsonScanner) readTime(dst *time.Time) bool {
	if p.takeNull() {
		return true
	}
	s, ok := p.str()
	if !ok {
		return false
	}
	t, ok := parseRFC3339UTC(s)
	if !ok {
		return false
	}
	*dst = t
	return true
}

// parseRFC3339UTC parses exact "YYYY-MM-DDTHH:MM:SSZ" timestamps directly.
func parseRFC3339UTC(s string) (time.Time, bool) {
	if len(s) != 20 || s[4] != '-' || s[7] != '-' || s[10] != 'T' || s[13] != ':' || s[16] != ':' || s[19] != 'Z' {
		return time.Time{}, false
	}
	y, ok := two(s, 0)
	if !ok {
		return time.Time{}, false
	}
	y2, ok := two(s, 2)
	if !ok {
		return time.Time{}, false
	}
	mo, ok := two(s, 5)
	if !ok || mo < 1 || mo > 12 {
		return time.Time{}, false
	}
	d, ok := two(s, 8)
	if !ok || d < 1 || d > 31 {
		return time.Time{}, false
	}
	h, ok := two(s, 11)
	if !ok || h > 23 {
		return time.Time{}, false
	}
	mi, ok := two(s, 14)
	if !ok || mi > 59 {
		return time.Time{}, false
	}
	sec, ok := two(s, 17)
	if !ok || sec > 59 {
		return time.Time{}, false
	}
	year := y*100 + y2
	t := time.Date(year, time.Month(mo), d, h, mi, sec, 0, time.UTC)
	if t.Year() != year || int(t.Month()) != mo || t.Day() != d {
		return time.Time{}, false
	}
	return t, true
}

func two(s string, off int) (int, bool) {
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
			if !p.readStr(&dst.Currency) {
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
		s, ok := p.str()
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
					if !p.readStr(&sp.CategoryID) {
						return false
					}
				case "amount":
					if !p.readMoney(&sp.Amount) {
						return false
					}
				case "memberId":
					if !p.readStr(&sp.MemberID) {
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
