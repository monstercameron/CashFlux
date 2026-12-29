// SPDX-License-Identifier: MIT

package domain

import (
	"unicode/utf16"
	"unicode/utf8"
)

// fastDecodeTransaction decodes standard Transaction JSON without reflection.
// It returns false on any unknown field, damaged text, non-standard token,
// or syntax error so the caller falls back to encoding/json with identical
// semantics for every edge case, legacy key, and error message.
func fastDecodeTransaction(data []byte, dst *Transaction) bool {
	return fastDecodeTransactionWith(nil, "", data, dst)
}

func fastDecodeTransactionWith(dec *TransactionDecoder, knownID string, data []byte, dst *Transaction) bool {
	p := jsonScanner{b: data, dec: dec, knownID: knownID}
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
		out.MemberIDs = emptyOwners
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
	if len(out.MemberIDs) == 0 && out.MemberID == "" {
		out.MemberIDs = emptyOwners
	} else {
		out.NormalizeOwners()
	}
	*dst = out
	return true
}

func applyTxnField(p *jsonScanner, out *Transaction, key []byte) bool {
	switch string(key) {
	case "id":
		return p.readID(&out.ID)
	case "accountId":
		return p.readInterned(&out.AccountID)
	case "date":
		return p.readTime(&out.Date)
	case "payee":
		return p.readInterned(&out.Payee)
	case "desc":
		return p.readInterned(&out.Desc)
	case "categoryId":
		return p.readInterned(&out.CategoryID)
	case "amount":
		return p.readMoney(&out.Amount)
	case "splits":
		return p.readSplits(&out.Splits)
	case "transferAccountId":
		return p.readInterned(&out.TransferAccountID)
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
		return p.readInterned(&out.MemberID)
	case "sourceDocId":
		return p.readInterned(&out.SourceDocID)
	case "source":
		var s string
		if !p.readInterned(&s) {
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
		return p.readInterned(&out.HoldingID)
	case "goalId":
		return p.readInterned(&out.GoalID)
	case "billAccountId":
		return p.readInterned(&out.BillAccountID)
	case "subscriptionName":
		return p.readInterned(&out.SubscriptionName)
	case "filing":
		var s string
		if !p.readInterned(&s) {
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
	b       []byte
	i       int
	dec     *TransactionDecoder
	knownID string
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

func (d *TransactionDecoder) internBytes(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	if d == nil || len(b) > 64 {
		return string(b)
	}
	var h uint32 = 2166136261
	for _, c := range b {
		h ^= uint32(c)
		h *= 16777619
	}
	slot := &d.intern[h&511]
	if len(*slot) == len(b) && *slot == string(b) {
		return *slot
	}
	s := string(b)
	*slot = s
	return s
}

// strBytes scans an unescaped JSON string as a slice of p.b. Returns escaped=true when a backslash is seen.
func (p *jsonScanner) strBytes() (raw []byte, escaped bool, ok bool) {
	if !p.take('"') {
		return nil, false, false
	}
	start, plain := p.i, true
	for ; p.i < len(p.b); p.i++ {
		switch c := p.b[p.i]; {
		case c == '"':
			p.i++
			text := p.b[start : p.i-1]
			if !plain && !utf8.Valid(text) {
				return nil, false, false
			}
			return text, false, true
		case c == '\\':
			return p.b[start:p.i], true, true
		case c < 0x20:
			return nil, false, false
		case c >= 0x80:
			plain = false
		}
	}
	return nil, false, false
}

// str scans a JSON string. Most have neither escapes nor letters outside ASCII.
func (p *jsonScanner) str() (string, bool) {
	text, escaped, ok := p.strBytes()
	if !ok {
		return "", false
	}
	if escaped {
		return p.escaped(p.i - len(text))
	}
	return string(text), true
}

func (p *jsonScanner) internedStr() (string, bool) {
	text, escaped, ok := p.strBytes()
	if !ok {
		return "", false
	}
	if escaped {
		return p.escaped(p.i - len(text))
	}
	return p.dec.internBytes(text), true
}

func (p *jsonScanner) readID(dst *string) bool {
	if p.takeNull() {
		return true
	}
	text, escaped, ok := p.strBytes()
	if !ok {
		return false
	}
	if escaped {
		s, ok := p.escaped(p.i - len(text))
		if !ok {
			return false
		}
		*dst = s
		return true
	}
	if p.knownID != "" && len(p.knownID) == len(text) && p.knownID == string(text) {
		*dst = p.knownID
		return true
	}
	*dst = string(text)
	return true
}

func (p *jsonScanner) readInterned(dst *string) bool {
	if p.takeNull() {
		return true
	}
	s, ok := p.internedStr()
	if !ok {
		return false
	}
	*dst = s
	return true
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
