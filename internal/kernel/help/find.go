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

func (service) Find(ctx context.Context, line string, entries []Entry) (Found, error) {
	if err := ctx.Err(); err != nil {
		return Found{}, err
	}
	typed := words(line)
	if len(typed) == 0 {
		return Found{}, nil
	}
	read := make([]places, len(entries))
	for i, e := range entries {
		read[i] = places{{words(e.Question), inQuestion}, {words(e.Words), inWords}, {words(e.Answer), inAnswer}}
	}
	wanted, instead := make([]string, len(typed)), map[string]string{}
	for i, word := range typed {
		wanted[i] = meant(word, read)
		if wanted[i] != word {
			instead[word] = spelled(wanted[i], entries)
		}
	}
	type match struct {
		id   string
		rank int
	}
	var matches []match
	seen := make(map[string]bool, len(entries))
	for i, entry := range entries {
		if rank := read[i].rank(wanted); rank > 0 && !seen[entry.ID] {
			seen[entry.ID] = true
			matches = append(matches, match{entry.ID, rank})
		}
	}
	slices.SortStableFunc(matches, func(a, b match) int { return cmp.Compare(b.rank, a.rank) })
	if len(matches) == 0 {
		return Found{}, nil
	}
	out := Found{IDs: make([]string, len(matches))}
	for i, m := range matches {
		out.IDs[i] = m.id
	}
	if len(instead) > 0 {
		out.Instead = putRight(line, instead)
	}
	return out, nil
}

// spelled returns a word the way the entries write it, with its accents and in small letters.
func spelled(word string, entries []Entry) string {
	for _, e := range entries {
		for _, text := range []string{e.Question, e.Words, e.Answer} {
			for _, w := range strings.FieldsFunc(text, outsideWords) {
				if plain(w) == word {
					return strings.ToLower(w)
				}
			}
		}
	}
	return word
}

// putRight returns line with other words in place of those that are in instead.
func putRight(line string, instead map[string]string) string {
	var out strings.Builder
	for line != "" {
		start := strings.IndexFunc(line, insideWords)
		if start < 0 {
			break
		}
		out.WriteString(line[:start])
		line = line[start:]
		end := strings.IndexFunc(line, outsideWords)
		if end < 0 {
			end = len(line)
		}
		if right, ok := instead[plain(line[:end])]; ok {
			out.WriteString(right)
		} else {
			out.WriteString(line[:end])
		}
		line = line[end:]
	}
	out.WriteString(line)
	return strings.TrimSpace(out.String())
}

// places are the words of an entry, from the place that counts most to the one that counts least.
type places [3]struct {
	words  []string
	counts int
}

// rank adds up what each wanted word counts. It is zero when one of them begins no word of the entry.
func (p places) rank(wanted []string) int {
	total := 0
	for _, beginning := range wanted {
		best := 0
		for _, place := range p {
			if slices.ContainsFunc(place.words, func(w string) bool { return strings.HasPrefix(w, beginning) }) {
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

// leastForgiven is how many letters a word needs before a slip in it is forgiven. One letter changes
// a shorter word into too many others.
const leastForgiven = 4

// meant returns the word itself when it begins a word anywhere, and otherwise the word used most among
// those that are one slip away from it, if there is one.
func meant(word string, entries []places) string {
	letters := []rune(word)
	forgiven := len(letters) >= leastForgiven && !slices.ContainsFunc(letters, unicode.IsNumber)
	near, times := word, map[string]int{}
	for _, entry := range entries {
		for _, place := range entry {
			for _, w := range place.words {
				if strings.HasPrefix(w, word) {
					return word
				}
				if forgiven && oneSlip(letters, []rune(w)) {
					if times[w]++; times[w] > times[near] {
						near = w
					}
				}
			}
		}
	}
	return near
}

// oneSlip says whether a and b differ by one letter that is wrong, missing or too many, or by two
// neighbours that changed places.
func oneSlip(a, b []rune) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	if len(b)-len(a) > 1 {
		return false
	}
	start := 0
	for start < len(a) && a[start] == b[start] {
		start++
	}
	switch {
	case len(a) < len(b):
		return slices.Equal(a[start:], b[start+1:])
	case start == len(a):
		return false // they are the same
	case slices.Equal(a[start+1:], b[start+1:]):
		return true
	default:
		return start+1 < len(a) && a[start] == b[start+1] && a[start+1] == b[start] && slices.Equal(a[start+2:], b[start+2:])
	}
}

// words are the runs of letters and digits of a text, in small letters and without accents.
func words(text string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(text, outsideWords) {
		if w = plain(w); w != "" {
			out = append(out, w)
		}
	}
	return out
}

// An accent that is typed as a character of its own belongs to the word it is in.
func insideWords(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.Mn, r)
}

func outsideWords(r rune) bool { return !insideWords(r) }

// plain returns a word in small letters and without accents.
func plain(word string) string {
	var out strings.Builder
	for _, r := range word {
		if unicode.Is(unicode.Mn, r) {
			continue // an accent that is typed as a character of its own
		}
		r = unicode.ToLower(r)
		if letters, ok := withoutAccent[r]; ok {
			out.WriteString(letters)
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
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
