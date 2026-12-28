// SPDX-License-Identifier: MIT

package currency

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/money"
)

// writtenMinus undoes what the app does to a minus sign, so that a copied amount can be typed in again:
// a real minus sign, and the joiner that keeps it on the line of its number.
var writtenMinus = strings.NewReplacer("\u2212", "-", "\u2060", "")

// shared are the signs that belong to every currency whose name ends in one of these words.
var shared = map[string][]string{
	"$": {"dollar", "peso"}, "£": {"pound"}, "kr": {"krone", "krona", "króna"}, "kr.": {"krone", "krona", "króna"}, "rs": {"rupee"}, "rs.": {"rupee"},
}

// signs are other ways to write a currency, besides its symbol, its code and its code without the last
// letter before a dollar sign, such as US$.
var signs = map[string][]string{
	"¥": {"JPY", "CNY"}, "￥": {"JPY", "CNY"}, "円": {"JPY"}, "元": {"CNY"}, "jp¥": {"JPY"}, "₽": {"RUB"}, "₡": {"CRC", "SVC"}, "₲": {"PYG"},
	"₵": {"GHS"}, "₸": {"KZT"}, "₼": {"AZN"}, "₾": {"GEL"}, "₭": {"LAK"}, "₮": {"MNT"}, "₨": {"INR", "PKR", "LKR", "NPR", "MUR", "SCR"},
	"₩": {"KRW", "KPW"}, "zł": {"PLN"}, "kč": {"CZK"}, "ft": {"HUF"}, "lei": {"RON", "MDL"}, "fr.": {"CHF"}, "sfr": {"CHF"}, "sfr.": {"CHF"}, "c$": {"CAD"}, "rmb": {"CNY"}, "nis": {"ILS"},
}

// nouns are the words for money, with the word that ends the names of the currencies they mean. Words
// with another common meaning are left out, such as real, sol and mark. English and Spanish.
var nouns = map[string]string{
	"dollar": "dollar", "dollars": "dollar", "buck": "dollar", "bucks": "dollar", "dólar": "dollar", "dolar": "dollar", "dólares": "dollar", "dolares": "dollar",
	"euro": "euro", "euros": "euro", "pound": "pound", "pounds": "pound", "quid": "pound", "libra": "pound", "libras": "pound",
	"yen": "yen", "yens": "yen", "yenes": "yen", "yuan": "yuan", "yuanes": "yuan", "franc": "franc", "francs": "franc", "franco": "franc", "francos": "franc",
	"peso": "peso", "pesos": "peso", "rupee": "rupee", "rupees": "rupee", "rupias": "rupee", "rupiah": "rupiah", "won": "won",
	"krona": "krona", "kronor": "krona", "krone": "krone", "kroner": "krone", "koruna": "koruna", "zloty": "złoty", "zlotys": "złoty", "złoty": "złoty",
	"forint": "forint", "forints": "forint", "lira": "lira", "liras": "lira", "baht": "baht", "shekel": "shekel", "shekels": "shekel",
	"ruble": "ruble", "rubles": "ruble", "ringgit": "ringgit", "dirham": "dirham", "dirhams": "dirham", "riyal": "riyal", "riyals": "riyal",
	"dinar": "dinar", "dinars": "dinar", "shilling": "shilling", "shillings": "shilling", "hryvnia": "hryvnia", "reais": "real",
}

// meanings are the currencies of every sign, code and word, in small letters.
var meanings = learn()

func learn() map[string][]string {
	out := map[string][]string{}
	add := func(mark, code string) {
		if mark = strings.ToLower(mark); mark != "" && !slices.Contains(out[mark], code) {
			out[mark] = append(out[mark], code)
		}
	}
	for _, code := range Codes() {
		c := registry[code]
		name := strings.ToLower(c.Name)
		last := name[strings.LastIndexByte(name, ' ')+1:]
		add(code, code)
		add(c.Symbol, code)
		if strings.HasSuffix(c.Symbol, "$") || last == "dollar" {
			add(code[:2]+"$", code)
			add("$", code)
		}
		add(name, code)
		for sign, words := range shared {
			if slices.Contains(words, last) {
				add(sign, code)
			}
		}
		for word, noun := range nouns {
			if noun == last {
				add(word, code)
				if first, _, two := strings.Cut(name, " "); two { // "US dollars"
					add(first+" "+word, code)
				}
			}
		}
	}
	for sign, codes := range signs {
		out[sign] = codes
	}
	return out
}

// Meant returns the codes of the currencies that a sign, a code or a word can mean, sorted: "£" can be
// British and Egyptian pounds. It is empty for what names no currency.
func Meant(mark string) []string {
	return slices.Clone(meanings[strings.ToLower(strings.TrimSpace(mark))])
}

// Fits reports whether a sign, a code or a word can mean this currency. People type "$" for Canadian
// dollars too, although the app writes them "CA$".
func Fits(mark, code string) bool {
	mark = strings.TrimSpace(mark)
	return strings.EqualFold(mark, code) || strings.EqualFold(mark, Symbol(code)) || slices.Contains(meanings[strings.ToLower(mark)], normalize(code))
}

// IsWord reports whether a mark is a word for money that names things as well, such as the dollar in
// Dollar Tree. Several of them, as in "dollars", are money.
func IsWord(mark string) bool {
	return slices.Contains([]string{"dollar", "buck", "dólar", "dolar", "pound", "libra", "franc", "franco", "peso", "rupee", "shilling", "shekel", "ruble", "lira"}, strings.ToLower(mark))
}

// SplitMark takes the sign, code or word of a currency off a written amount: "-€1,234.50" becomes
// "-1,234.50" and "€". What is not a digit, a separator or a sign of the number counts as the mark, so
// the caller has to look at whether it means anything.
func SplitMark(text string) (number, mark string) {
	text = strings.TrimSpace(writtenMinus.Replace(text))
	sign := ""
	if text != "" && (text[0] == '-' || text[0] == '+') {
		sign, text = text[:1], strings.TrimSpace(text[1:])
	}
	inNumber := func(r rune) bool { return r >= '0' && r <= '9' || r == '.' || r == ',' || r == '-' || r == '+' }
	start := strings.IndexFunc(text, inNumber)
	if start > 0 {
		// The dot of "Fr.5" belongs to the francs, and that of "$.5" to the number.
		if _, dotted := meanings[strings.ToLower(text[:start+1])]; dotted && text[start] == '.' && start+1 < len(text) {
			start++
		}
		mark, text = strings.TrimSpace(text[:start]), strings.TrimSpace(text[start:])
	} else if end := strings.LastIndexFunc(text, func(r rune) bool { return r >= '0' && r <= '9' || r == '.' || r == ',' }); start == 0 && end+1 < len(text) {
		if rest := strings.TrimSpace(text[end+1:]); rest != "-" && !strings.ContainsFunc(rest, inNumber) {
			mark, text = rest, strings.TrimSpace(text[:end+1])
		}
	}
	return sign + text, mark
}

// ReadTyped reads an amount that a person typed or pasted into minor units of a currency: "1,234.5",
// "$1234.50", "20 EUR", "−12" or a sum such as "12+8.50" or "20 - 3.50". What could mean two amounts,
// and the sign of another currency, is refused with a reason of money.ReadTyped, never guessed at. A
// minus sign without spaces is no sum, because a pasted date has those too.
func (u Units) ReadTyped(text, code string) (int64, error) {
	text = strings.ReplaceAll(writtenMinus.Replace(text), " - ", "+-")
	var total int64
	for _, term := range strings.Split(strings.TrimPrefix(strings.TrimSpace(text), "+"), "+") {
		number, mark := SplitMark(term)
		if mark != "" && !Fits(mark, code) {
			return 0, fmt.Errorf("%w: %q is not in %s", money.ErrInvalidAmount, mark, code)
		}
		amount, err := money.ReadTyped(number, u.Decimals(code))
		if err != nil {
			return 0, err
		}
		if amount > 0 && total > math.MaxInt64-amount || amount < 0 && total < math.MinInt64-amount {
			return 0, fmt.Errorf("%w: %w", money.ErrInvalidAmount, money.ErrOverflow)
		}
		total += amount
	}
	return total, nil
}

// IsSign reports whether a mark is a sign that is used for money only, such as "€", also one that this
// package does not know.
func IsSign(mark string) bool {
	return mark != "" && !strings.ContainsFunc(mark, func(r rune) bool { return !unicode.Is(unicode.Sc, r) && !unicode.IsUpper(r) }) &&
		strings.ContainsFunc(mark, func(r rune) bool { return unicode.Is(unicode.Sc, r) })
}

// wordCodes are codes of currencies that are words or short names as well, in small letters.
var wordCodes = []string{"all", "ang", "bam", "bob", "cop", "cup", "dop", "gel", "lak", "mad", "mop", "mur", "pen", "ron", "sos", "top", "try"}

// IsWordCode reports whether a code is a word as well, as in "20 try thai" and "TOP 5".
func IsWordCode(code string) bool { return slices.Contains(wordCodes, strings.ToLower(code)) }

// beside finds a sign or a code next to a number.
var beside = regexp.MustCompile(`([A-Z]{0,3}\p{Sc}|\b[A-Z]{3})[ \x{00a0}]?[-\x{2212}]?[0-9]|[0-9][ \x{00a0}]?(\p{Sc}|[A-Z]{3}\b)`)

// Marks returns the signs and codes that stand beside the numbers of a text that nobody typed for this app,
// such as a statement or a receipt, each once and in their order. Words are left out.
func Marks(text string) []string {
	var out []string
	for _, found := range beside.FindAllStringSubmatch(text, -1) {
		mark := found[1] + found[2]
		if !IsSign(mark) && (!Valid(mark) || IsWordCode(mark)) || slices.Contains(out, mark) {
			continue
		}
		out = append(out, mark)
	}
	return out
}

// Named returns the currency that a sign or a code stands for when nothing else is known: "£" for British
// pounds. It is empty for a sign that this package does not know.
func Named(mark string) string {
	meant := Meant(mark)
	for _, code := range meant {
		if strings.EqualFold(Symbol(code), mark) {
			return code
		}
	}
	if len(meant) == 0 {
		return ""
	}
	return meant[0]
}

// Of returns the currency of the amounts in such a text: usual when no amount names one or when one of them can be
// in it, as "$" can be for Canadian dollars, and otherwise the first one that is named.
func Of(text, usual string) string {
	marks := Marks(text)
	if len(marks) == 0 || slices.ContainsFunc(marks, func(mark string) bool { return Fits(mark, usual) }) {
		return usual
	}
	for _, mark := range marks {
		if code := Named(mark); code != "" {
			return code
		}
	}
	return usual
}
