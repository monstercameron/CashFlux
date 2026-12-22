// SPDX-License-Identifier: MIT

package help

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode"
)

// What a word of the line counts, by where it was found.
const (
	inAnswer = 1 + iota
	inWords
	inQuestion
)

func (service) Find(ctx context.Context, line string, entries []Entry) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	wanted := words(line)
	if len(wanted) == 0 {
		return nil, nil
	}
	type match struct {
		id   string
		rank int
	}
	var matches []match
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		if rank := entry.rank(wanted); rank > 0 && !seen[entry.ID] {
			seen[entry.ID] = true
			matches = append(matches, match{entry.ID, rank})
		}
	}
	slices.SortStableFunc(matches, func(a, b match) int { return cmp.Compare(b.rank, a.rank) })
	ids := make([]string, len(matches))
	for i, m := range matches {
		ids[i] = m.id
	}
	return ids, nil
}

// rank adds up what each wanted word counts. It is zero when one of them is nowhere in the entry.
func (e Entry) rank(wanted []string) int {
	places := []struct {
		words  []string
		counts int
	}{{words(e.Question), inQuestion}, {words(e.Words), inWords}, {words(e.Answer), inAnswer}}
	total := 0
	for _, word := range wanted {
		best := 0
		for _, place := range places {
			if slices.ContainsFunc(place.words, func(w string) bool { return strings.HasPrefix(w, word) }) {
				best = place.counts
				break
			}
		}
		if best == 0 {
			return 0
		}
		total += best
	}
	return total
}

// words are the runs of letters and digits of a text, in small letters and without accents.
func words(text string) []string {
	var plain strings.Builder
	for _, r := range text {
		if unicode.Is(unicode.Mn, r) {
			continue // an accent that is typed as a character of its own
		}
		r = unicode.ToLower(r)
		if letters, ok := withoutAccent[r]; ok {
			plain.WriteString(letters)
			continue
		}
		plain.WriteRune(r)
	}
	return strings.FieldsFunc(plain.String(), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// withoutAccent are the small letters of the languages written in Latin letters, and what is left of
// them. An accent that is a character of its own is dropped by words, whatever letter it is on.
var withoutAccent = func() map[rune]string {
	out := map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'þ': "th", 'ĳ': "ij"}
	for plain, accented := range map[string]string{
		"a": "àáâãäåāăąǎ", "c": "çćĉċč", "d": "ďđð", "e": "èéêëēĕėęěẽ", "g": "ĝğġģ", "h": "ĥħ",
		"i": "ìíîïĩīĭįıǐ", "j": "ĵ", "k": "ķ", "l": "ĺļľŀł", "n": "ñńņňŋ", "o": "òóôõöøōŏőǒ",
		"r": "ŕŗř", "s": "śŝşšș", "t": "ţťŧț", "u": "ùúûüũūŭůűųǔ", "w": "ŵẁẃẅ", "y": "ýÿŷỳ", "z": "źżž",
	} {
		for _, r := range accented {
			out[r] = plain
		}
	}
	return out
}()
