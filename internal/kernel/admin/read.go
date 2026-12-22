// SPDX-License-Identifier: MIT

package admin

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// fields is one object of an answer. A field that is missing or that is not what it should be reads
// as nothing, never as 0: the rest of the answer still counts.
type fields map[string]json.RawMessage

func fieldsOf(body []byte) (fields, bool) {
	var out fields
	err := json.Unmarshal(body, &out)
	return out, err == nil && out != nil
}

func listOf(body []byte) ([]fields, bool) {
	var out []fields
	err := json.Unmarshal(body, &out)
	return out, err == nil && out != nil
}

// count is a whole number that is not negative.
func (f fields) count(name string) *int64 {
	n, err := strconv.ParseInt(string(f[name]), 10, 64)
	if err != nil || n < 0 {
		return nil
	}
	return &n
}

// small is a count that fits an int on every machine.
func (f fields) small(name string) *int {
	n := f.count(name)
	if n == nil || *n != int64(int(*n)) {
		return nil
	}
	out := int(*n)
	return &out
}

func (f fields) text(name string) string {
	var out string
	if json.Unmarshal(f[name], &out) != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// line is a text that somebody else chose, on one line and without characters that nobody sees or
// that turn the text around them.
func (f fields) line(name string) string {
	const joiner = '\u200d' // holds the parts of one picture together
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r != joiner && unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co, unicode.Cs), r == unicode.ReplacementChar:
			return -1
		}
		return r
	}, f.text(name))), " ")
}

func (f fields) yes(name string) bool { return string(f[name]) == "true" }

func (f fields) moment(name string) (time.Time, bool) {
	at, err := time.Parse(time.RFC3339, f.text(name))
	return at, err == nil && !at.IsZero()
}

func cut(text string, characters int) string {
	if runes := []rune(text); len(runes) > characters {
		return strings.TrimSpace(string(runes[:characters]))
	}
	return text
}
