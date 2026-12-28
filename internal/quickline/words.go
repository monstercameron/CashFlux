// SPDX-License-Identifier: MIT

package quickline

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/duedate"
	"github.com/monstercameron/CashFlux/internal/money"
)

// number is a word that can be an amount.
type number struct {
	at   int
	text string // without its sign and its mark
	mark string // the currency that is written on it
	way  Direction
	sum  bool
	day  bool // it can be read as a day and a month, such as 4.3.
}

// clear says that this is an amount, whatever other numbers there are.
func (n number) clear() bool { return n.mark != "" || n.way != Unsaid || n.sum }

var (
	digits     = regexp.MustCompile(`^[0-9.,]*[0-9][0-9.,]*$`)
	hundredths = regexp.MustCompile(`^[0-9,]*\.[0-9]{2}$`)
	whole      = regexp.MustCompile(`^[0-9]+$`)
	slashed    = regexp.MustCompile(`^[0-9]{1,4}[/-][0-9]{1,2}([/-]([0-9]{2}|[0-9]{4}))?$`)
	dotted     = regexp.MustCompile(`^([0-9]{1,2})\.([0-9]{1,2})(\.([0-9]{2}|[0-9]{4})?)?$`)
)

// after are the signs that can stand behind a number in a sentence.
const after = ",;:!?"

// joinSums makes one word of a sum that is written with spaces, such as "12 + 8.50", and of a sign that
// stands before a number, as in "+ 20" at the start and "-€ 20" anywhere.
func (l *line) joinSums() {
	for i := 0; i+1 < len(l.words); i++ {
		word := l.words[i]
		mark := strings.TrimLeft(word, "+-")
		if len(word) != len(mark)+1 || mark == "" && i > 0 || mark != "" && !l.isMoney(mark) {
			continue
		}
		if n, is := l.numberAt(i+1, l.words[i+1]); is && n.way == Unsaid && (n.mark == "" || mark == "") {
			l.words = slices.Replace(l.words, i, i+2, word+l.words[i+1])
		}
	}
	for i := 1; i+1 < len(l.words); i++ {
		op := l.words[i]
		if op != "+" && op != "-" {
			continue
		}
		_, first := l.numberAt(i-1, l.words[i-1])
		second, last := l.numberAt(i+1, l.words[i+1])
		if !first || !last || second.way != Unsaid {
			continue
		}
		if op == "-" {
			op = " - "
		}
		l.words = slices.Replace(l.words, i-1, i+2, l.words[i-1]+op+l.words[i+1])
		i--
	}
}

// find looks for the numbers, and for the names of currencies beside them.
func (l *line) find() {
	l.marks, l.marked = map[int]string{}, map[int]bool{}
	for i, word := range l.words {
		if n, is := l.numberAt(i, word); is {
			l.numbers = append(l.numbers, n)
		}
	}
	for i := 0; i < len(l.words); i++ {
		mark := l.markAt(i)
		if mark == "" {
			continue
		}
		l.marks[i] = mark
		for range strings.Fields(mark) {
			l.marked[i] = true
			i++
		}
		i--
	}
}

// numberAt reads a word as a number, also one that an amount field refuses, such as "12,50".
func (l *line) numberAt(i int, word string) (number, bool) {
	text := strings.TrimRight(word, after)
	n := number{at: i, day: dayLike(text)}
	switch {
	case strings.HasPrefix(text, "+"):
		n.way, text = In, text[1:]
	case strings.HasPrefix(text, "-"):
		n.way, text = Out, text[1:]
	}
	terms := strings.Split(strings.ReplaceAll(text, " - ", "+"), "+")
	n.sum = len(terms) > 1
	for _, term := range terms {
		plain, mark := currency.SplitMark(term)
		if rest, negative := strings.CutPrefix(plain, "-"); negative && !n.sum && n.way == Unsaid { // "$-5"
			n.way, plain = Out, rest
		}
		plain = l.pointed(plain)
		if !digits.MatchString(plain) || mark != "" && !l.isMoney(mark) {
			return number{}, false
		}
		if mark != "" && !slices.Contains(strings.Fields(n.mark), mark) {
			n.mark = strings.TrimSpace(n.mark + " " + mark)
		}
		n.text = plain
	}
	if n.sum {
		n.text = l.pointed(text)
	}
	return n, true
}

// pointed writes a number with a point before its decimals when the person types a comma there.
func (l *line) pointed(number string) string {
	if !l.home.DecimalComma {
		return number
	}
	if pointed, err := money.PointDecimals(number, 2); err == nil {
		return pointed
	}
	return number
}

// isMoney reports whether what is written on a number is a currency, and not a unit such as kg.
func (l *line) isMoney(mark string) bool {
	return currency.IsSign(mark) || l.names(mark) && (!currency.IsWordCode(mark) || mark == strings.ToUpper(mark))
}

// names reports whether a word can name a currency: a known one, or the code of an account from old data.
func (l *line) names(word string) bool {
	return len(currency.Meant(word)) > 0 || slices.Contains(l.home.Codes, strings.ToUpper(word))
}

// in are the words that a currency at the end can follow, and joins those between an amount and a shop.
var (
	in    = set("in en")
	joins = set("at for from on to in a de en por para")
	on    = set("on am el le il vom")
)

func set(words string) map[string]bool {
	out := map[string]bool{}
	for _, word := range strings.Fields(words) {
		out[word] = true
	}
	return out
}

// markAt returns what names a currency at a word that is no number. Anywhere in the line that is a sign or a
// code; one that is a word as well only in capitals and beside a number. A word such as "euros" counts beside a number, after "in" and at the end.
func (l *line) markAt(i int) string {
	bare := func(i int) string { return strings.Trim(l.words[i], ".()"+after) }
	word, last := bare(i), i == len(l.words)-1
	if l.isNumber(i) || word == "" {
		return ""
	}
	if currency.IsSign(word) {
		return word
	}
	behind, before := l.isNumber(i-1), l.isNumber(i+1)
	if behind && l.shopAt(i) {
		return ""
	}
	if behind && !last && len(currency.Meant(word+" "+bare(i+1))) > 0 {
		return word + " " + bare(i+1) // "20 US dollars"
	}
	many := !currency.IsWord(word)
	switch code := strings.ToUpper(word); {
	case !l.names(word):
		return ""
	case currency.Valid(code) || slices.Contains(l.home.Codes, code):
		if currency.IsWordCode(word) && (word != strings.ToUpper(word) || !behind && !before) {
			return ""
		}
		return word
	case behind && (many || last || joins[strings.ToLower(l.words[i+1])] || l.words[i-1] == "1" || !currency.Fits(word, l.home.Usual)),
		many && before && l.leads(i), many && last && i > 0, i > 0 && in[strings.ToLower(l.words[i-1])] && many:
		return word
	}
	return ""
}

// leads reports whether a mark before a number names its currency: "kr 20" and "paid euro 20" do. In
// "Cafe Euro 20" it is the end of a name, and in "won 20" a verb.
func (l *line) leads(i int) bool {
	switch strings.ToLower(l.words[i]) {
	case "won":
		return false
	case "euro", "yen", "yuan", "baht":
		return i == 0 || leadWords[strings.ToLower(l.words[i-1])]
	}
	return true
}

func (l *line) isNumber(i int) bool {
	return slices.ContainsFunc(l.numbers, func(n number) bool { return n.at == i })
}

// shopAt reports whether the name of a known payee begins at a word.
func (l *line) shopAt(i int) bool {
	for end := len(l.words); end > i && l.home.Shop != nil; end-- {
		if l.home.Shop(strings.Join(l.words[i:end], " ")) {
			return true
		}
	}
	return false
}

// beside reports whether the mark at a word stands next to a number.
func (l *line) beside(i int, n number) bool {
	for l.marked[i] && !l.isNumber(i-1) && l.marks[i] == "" {
		i-- // the second word of "US dollars"
	}
	return i == n.at+1 || i == n.at-1
}

func (l *line) besideMark(n number) bool { return l.marked[n.at+1] || l.marked[n.at-1] }

// dayLike reports whether a number can be read as a day and a month, such as 4.3. and 24.12.2026.
func dayLike(word string) bool {
	parts := dotted.FindStringSubmatch(word)
	if parts == nil {
		return false
	}
	a, _ := strconv.Atoi(parts[1])
	b, _ := strconv.Atoi(parts[2])
	return a >= 1 && b >= 1 && (a <= 31 && b <= 12 || a <= 12 && b <= 31)
}

// afterOn reports whether the word before a number says that a day follows: "on 4.3".
func (l *line) afterOn(n number) bool { return n.at > 0 && on[strings.ToLower(l.words[n.at-1])] }

// betweenDays returns the place of a number before a month that has a number behind it as well, as in
// "20 March 4", or -1. Either can be the day of that month.
func betweenDays(words []string, how duedate.How) int {
	day := func(i int) bool {
		n, err := strconv.Atoi(strings.TrimRight(words[i], "."+after))
		return err == nil && n >= 1 && n <= 31
	}
	for i := 1; i+1 < len(words); i++ {
		if how.IsMonth(words[i]) && day(i-1) && day(i+1) {
			return i - 1
		}
	}
	return -1
}

// oneNumber reports whether two numbers beside each other can be one with a space between its thousands.
func (l *line) oneNumber(a, b number) bool {
	if a.at > b.at {
		a, b = b, a
	}
	head, _, _ := strings.Cut(b.text, ".")
	return a.at+1 == b.at && len(a.text) <= 3 && whole.MatchString(a.text) && len(head) == 3
}

// apart reports whether a comma stands between two numbers, as between two payments.
func (l *line) apart(a, b number) bool {
	return slices.ContainsFunc(l.words[min(a.at, b.at):max(a.at, b.at)], func(word string) bool { return strings.HasSuffix(word, ",") || strings.HasSuffix(word, ";") })
}

// moves recognises "Transfer 100 from Checking to Savings", which is no payment.
func (l *line) moves() bool {
	if len(l.words) == 0 {
		return false
	}
	first := strings.ToLower(l.words[0])
	return moveWords[first] || l.home.Days.Spanish && spanishMoveWords[first]
}

var (
	moveWords        = set("transfer transferred move moved")
	spanishMoveWords = set("transferir transferí transferencia traspasar traspasé traspaso mover moví")
)

// incomePhrases are the only words at the start of a line that say that money came in.
var (
	incomePhrases        = []string{"got paid", "got a refund", "received a refund", "received", "refund", "paid me", "earned", "income", "deposit"}
	spanishIncomePhrases = []string{"recibí", "recibi", "cobré", "me pagaron", "reembolso", "devolución", "devolucion", "ingreso", "depósito", "deposito"}
)

func income(line string, spanish bool) bool {
	low, phrases := strings.ToLower(strings.TrimSpace(line)), incomePhrases
	if spanish {
		phrases = slices.Concat(phrases, spanishIncomePhrases)
	}
	return slices.ContainsFunc(phrases, func(phrase string) bool {
		rest, found := strings.CutPrefix(low, phrase)
		next, _ := utf8.DecodeRuneInString(rest)
		return found && (rest == "" || !unicode.IsLetter(next) && !unicode.IsDigit(next) && next != '_')
	})
}

// leadWords are the verbs and prepositions around a payee that are never part of its name.
var (
	leadWords        = set("spent paid bought at on for from to in a an the got")
	spanishLeadWords = set("gasté gaste pagué pague compré compre en por para de")
)

// clean takes such words off the ends: "spent at whole foods" becomes "whole foods".
func clean(s string, spanish bool) string {
	words := strings.Fields(s)
	leads := func(word string) bool {
		word = strings.ToLower(word)
		return leadWords[word] || spanish && spanishLeadWords[word]
	}
	for len(words) > 0 && leads(words[0]) {
		words = words[1:]
	}
	for len(words) > 0 && leads(words[len(words)-1]) {
		words = words[:len(words)-1]
	}
	return strings.Join(words, " ")
}

// title writes a payee with a capital at every word.
func title(s string) string {
	words := strings.Fields(strings.ToLower(s))
	for i, word := range words {
		first, size := utf8.DecodeRuneInString(word)
		words[i] = string(unicode.ToTitle(first)) + word[size:]
	}
	return strings.Join(words, " ")
}
