// SPDX-License-Identifier: MIT

package settings

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/applock"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

// LeastPassphrase is how many characters a passphrase has at least, without spaces around it. leastPieces is
// how many pieces it has at least, where a word that everybody tries and a row such as 1234 or qwerty count
// as one, and leastDifferent how many different characters.
const (
	LeastPassphrase = 12
	leastPieces     = 6
	leastDifferent  = 5
)

// PassphraseProblem says what is wrong with a passphrase for something that leaves this device, such as a
// backup or the household on a server: ProblemPassphrase when it is too short, ProblemPassphraseEasy when
// somebody would soon guess it, or nothing. Whoever only locks the device may use a shorter passcode.
func PassphraseProblem(text string) string {
	text = strings.ToLower(strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, text)))
	visibleRunes := 0
	for _, r := range text {
		if !unicode.IsSpace(r) {
			visibleRunes++
		}
	}
	switch {
	case visibleRunes == 0 || utf8.RuneCountInString(text) < LeastPassphrase:
		return ProblemPassphrase
	case different(text) < leastDifferent, repeats(text), pieces(text) < leastPieces:
		return ProblemPassphraseEasy
	}
	return ""
}

// PasscodeProblem reports what is wrong with a passcode: ProblemWeak when it is too short,
// trivial, or contains no visible characters, and PassphraseProblem when forSync is true.
func PasscodeProblem(code string, forSync bool) (string, []any) {
	if applock.PasscodeStrength(code) == applock.StrengthTooShort || applock.IsTrivial(code) || !kernel.Seen(code) {
		return ProblemWeak, nil
	}
	if forSync {
		if problem := PassphraseProblem(code); problem != "" {
			return problem, []any{LeastPassphrase}
		}
	}
	return "", nil
}

func different(text string) int {
	seen := map[rune]bool{}
	for _, r := range text {
		if !unicode.IsSpace(r) {
			seen[r] = true
		}
	}
	return len(seen)
}

// repeats says whether text is one piece again and again, also when the last one is cut short.
func repeats(text string) bool {
	runes := []rune(text)
	for size := 1; size <= len(runes)/2; size++ {
		if slices.Equal(runes[size:], runes[:len(runes)-size]) {
			return true
		}
	}
	return false
}

// The rows that a hand types without a thought, and the words that everybody tries first.
var (
	rows = []string{"01234567890123456789", "abcdefghijklmnopqrstuvwxyzabc", "qwertyuiopasdfghjklzxcvbnm", "qwertzuiopasdfghjklyxcvbnm", "azertyuiopqsdfghjklmwxcvbn"}

	commonWords = []string{"cashflux", "password", "passwort", "passcode", "passphrase", "contraseña", "contrasena", "letmein", "welcome", "bienvenido", "iloveyou", "teamo", "admin", "secret", "secreto"}
)

// pieces counts what somebody has to know of text: a common word, a row in either direction and one character
// repeated count as one, and so does every other character.
func pieces(text string) int {
	n := 0
	for rest := []rune(text); len(rest) > 0; n++ {
		rest = rest[max(1, common(rest), row(rest), repeated(rest)):]
	}
	return n
}

func common(text []rune) int {
	for _, word := range commonWords {
		if strings.HasPrefix(string(text), word) {
			return utf8.RuneCountInString(word)
		}
	}
	return 0
}

// row is how many characters at the start of text follow each other in a row. Two may be chance.
func row(text []rune) int {
	longest := 0
	for size := 3; size <= len(text); size++ {
		forth := string(text[:size])
		back := slices.Clone(text[:size])
		slices.Reverse(back)
		if !slices.ContainsFunc(rows, func(row string) bool { return strings.Contains(row, forth) || strings.Contains(row, string(back)) }) {
			break
		}
		longest = size
	}
	return longest
}

func repeated(text []rune) int {
	n := 1
	for n < len(text) && text[n] == text[0] {
		n++
	}
	return n
}
