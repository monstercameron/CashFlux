// SPDX-License-Identifier: MIT

package pdftext

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// matrix places what is drawn: a b c d e f, as in the PDF standard (ISO 32000-1, 8.3.3). Its numbers are
// lengths on a page and never money.
type matrix [6]float64

var unmoved = matrix{1, 0, 0, 1, 0, 0}

// then returns what first m and then n do.
func (m matrix) then(n matrix) matrix {
	return matrix{
		m[0]*n[0] + m[1]*n[2], m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2], m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4], m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

// operand is a value before an operator: a text, a number, or the beginning of a list.
type operand struct {
	kind   byte // 't', 'n' or '['
	text   string
	number float64
}

// page follows the drawing commands of one stream and writes down the text in lines. A page says where
// each piece of text stands and not where a line or a word ends, so that follows from the places.
type page struct {
	out   strings.Builder
	last  string // the piece of text written last
	args  []operand
	ctm   matrix
	saved []matrix

	text, line    matrix // where the next piece and the line it is on begin
	size, leading float64

	// From where to where the last piece goes, on which height, and how large its letters are.
	from, to, height, em float64
	moved, down          bool // the next piece has a place of its own, or is on the next line
}

// maxOperands is far more than any operator has. A damaged stream can hold millions of values.
const maxOperands = 50_000

// readPage returns the text of a content stream, a line of it for each line of the page. It goes on step
// by step, and what is never closed is looked for once.
func readPage(s string) string {
	p := page{ctm: unmoved, text: unmoved, line: unmoved}
	noHex, image := false, false
	for i := 0; i < len(s); {
		switch c := s[i]; {
		case c == '(':
			end, ok := scanLiteralString(s, i)
			if !ok {
				return p.done() // The rest is inside the string.
			}
			p.push(operand{kind: 't', text: decodeLiteralString(s[i+1 : end-1])})
			i = end
		case c == '<' && i+1 < len(s) && s[i+1] != '<' && !noHex:
			n := strings.IndexByte(s[i:], '>')
			if noHex = n < 0; noHex {
				i++
				continue
			}
			p.push(operand{kind: 't', text: decodeHexString(s[i+1 : i+n])})
			i += n + 1
		case c == '<' && i+1 < len(s) && s[i+1] == '<':
			i += 2
		case c == '[':
			p.push(operand{kind: '['})
			i++
		case c == '%':
			n := strings.IndexAny(s[i:], "\r\n")
			if n < 0 {
				return p.done()
			}
			i += n
		case c == '/':
			i = wordEnd(s, i+1)
		case isDelimiter(c):
			i++
		default:
			end := wordEnd(s, i)
			word := s[i:end]
			i = end
			if n, ok := number(word); ok {
				p.push(operand{kind: 'n', number: n})
				continue
			}
			switch {
			case word == "BI":
				image = true
			case word == "ID" && image:
				image, i = false, afterImage(s, i)
			}
			p.do(word)
			p.args = p.args[:0]
		}
	}
	return p.done()
}

func (p *page) done() string { return strings.TrimSpace(p.out.String()) }

func (p *page) push(o operand) {
	if len(p.args) == maxOperands {
		p.args = p.args[:0]
	}
	p.args = append(p.args, o)
}

// wordEnd returns where the keyword, number or name ends that goes on at i.
func wordEnd(s string, i int) int {
	for i < len(s) && !isDelimiter(s[i]) {
		i++
	}
	return i
}

func number(word string) (float64, bool) {
	if c := word[0]; c != '-' && c != '+' && c != '.' && (c < '0' || c > '9') {
		return 0, false
	}
	n, err := strconv.ParseFloat(word, 64)
	return n, err == nil && !math.IsInf(n, 0) && !math.IsNaN(n)
}

// afterImage returns where a picture ends that stands in the middle of the commands. Its bytes can look
// like anything.
func afterImage(s string, i int) int {
	for {
		n := strings.Index(s[i:], "EI")
		if n < 0 {
			return len(s)
		}
		i += n + 2
		if isSpace(s[i-3]) && (i == len(s) || isSpace(s[i])) {
			return i
		}
	}
}

// numbers returns the last n operands if they are numbers.
func (p *page) numbers(n int) ([]float64, bool) {
	if len(p.args) < n {
		return nil, false
	}
	out := make([]float64, n)
	for i, a := range p.args[len(p.args)-n:] {
		if a.kind != 'n' {
			return nil, false
		}
		out[i] = a.number
	}
	return out, true
}

// do carries out an operator (ISO 32000-1, 8.4.4 and 9.3 to 9.4). Those that do not matter for the text
// and its place do nothing.
func (p *page) do(operator string) {
	switch operator {
	case "q":
		if len(p.saved) < maxOperands {
			p.saved = append(p.saved, p.ctm)
		}
	case "Q":
		if n := len(p.saved); n > 0 {
			p.ctm, p.saved = p.saved[n-1], p.saved[:n-1]
		}
	case "cm":
		if n, ok := p.numbers(6); ok {
			p.ctm = matrix(n).then(p.ctm)
			p.moved = true
		}
	case "BT":
		p.text, p.line, p.moved = unmoved, unmoved, true
	case "Tf":
		if n, ok := p.numbers(1); ok {
			p.size = n[0]
		}
	case "TL":
		if n, ok := p.numbers(1); ok {
			p.leading = n[0]
		}
	case "Td", "TD":
		if n, ok := p.numbers(2); ok {
			if operator == "TD" {
				p.leading = -n[1]
			}
			p.move(n[0], n[1])
		}
	case "Tm":
		if n, ok := p.numbers(6); ok {
			p.text, p.line, p.moved = matrix(n), matrix(n), true
		}
	case "T*":
		p.nextLine()
	case "'", `"`:
		p.nextLine()
		p.showLast()
	case "Tj":
		p.showLast()
	case "TJ":
		p.showList()
	}
}

func (p *page) move(x, y float64) {
	p.line = matrix{1, 0, 0, 1, x, y}.then(p.line)
	p.text, p.moved = p.line, true
}

func (p *page) nextLine() {
	p.move(0, -p.leading)
	p.down = true
}

func (p *page) showLast() {
	if n := len(p.args); n > 0 && p.args[n-1].kind == 't' {
		p.show(p.args[n-1].text)
	}
}

// showList shows the texts of the last list. The numbers between them, in thousandths of the size of the
// letters, move the next text.
func (p *page) showList() {
	from := len(p.args) - 1
	for from >= 0 && p.args[from].kind != '[' {
		from--
	}
	for _, a := range p.args[from+1:] {
		if a.kind == 't' {
			p.show(a.text)
			continue
		}
		p.text = matrix{1, 0, 0, 1, -a.number / 1000 * p.letter(), 0}.then(p.text)
		p.moved = p.moved || a.number < -100
	}
}

// letter is the size of the letters. A stream that never sets it is still read.
func (p *page) letter() float64 {
	if p.size == 0 {
		return 1
	}
	return p.size
}

// show writes a piece of text down, after what separates it from the piece before.
func (p *page) show(text string) {
	if text == "" {
		return
	}
	at := p.text.then(p.ctm)
	em := math.Abs(p.letter()) * math.Hypot(at[0], at[1])
	x, y := at[4], at[5]
	if em == 0 {
		em = 1
	}
	p.text = matrix{1, 0, 0, 1, width(text) * p.letter(), 0}.then(p.text)
	to := p.text.then(p.ctm)[4]
	switch {
	case p.out.Len() == 0:
	case p.down || math.Abs(y-p.height) > 0.3*max(em, p.em):
		p.out.WriteByte('\n')
	case !p.moved:
	case text == p.last && math.Abs(x-p.from) < 0.2*em:
		p.moved = false
		return // Some programs draw a text twice to make it bold.
	case x < p.from-0.5*em:
		p.out.WriteByte('\n') // It goes back to the left.
	default:
		p.between(text, (x-p.to)/em)
	}
	p.out.WriteString(text)
	p.last, p.from, p.to, p.height, p.em, p.moved, p.down = text, x, to, y, em, false, false
}

func (p *page) space() {
	if s := p.out.String(); s != "" && s[len(s)-1] != ' ' && s[len(s)-1] != '\n' {
		p.out.WriteByte(' ')
	}
}

// unclear stands between two pieces that may be one number or two. No amount is read across it, so a
// person looks at the line.
const unclear = "\uFFFD"

// between writes what is between the last piece and one that has a place of its own on the same line. The
// gap is in letters. It is an estimate, as the widths of the letters are in the font.
func (p *page) between(next string, gap float64) {
	before, _ := utf8.DecodeLastRuneInString(p.last)
	after, _ := utf8.DecodeRuneInString(next)
	near, one := math.Abs(gap) < 0.25, math.Abs(gap) < 0.15
	switch {
	case isLetter(before) && isLetter(after) && one, after == ')':
	case before == '/' && isDigit(after) && near:
	case isSign(p.last) && (isDigit(after) || strings.ContainsRune("$.", after)):
		if !near { // A minus of the amount, or a dash before it.
			p.out.WriteString(unclear)
		}
	case near && (isDigit(before) || strings.ContainsRune(".,", before)) && (isDigit(after) || strings.ContainsRune(".,", after)):
		p.out.WriteString(unclear)
	default:
		p.space()
	}
}

func isSpace(c byte) bool { return strings.IndexByte(" \t\r\n", c) >= 0 }

func isDigit(r rune) bool { return r >= '0' && r <= '9' }

func isLetter(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }

// isSign reports whether a piece ends with a minus or a bracket that belongs to an amount after it.
func isSign(piece string) bool {
	fields := strings.Fields(piece)
	if len(fields) == 0 {
		return false
	}
	last := strings.TrimRight(fields[len(fields)-1], "$")
	return last == "-" || last == "(" || last == "+"
}

// width estimates how wide a text is in the usual fonts, in units of the size of its letters.
func width(text string) float64 {
	w := 0.0
	for i := range len(text) {
		switch c := text[i]; {
		case isDigit(rune(c)), c == '$':
			w += 0.556
		case strings.IndexByte(" .,:;/|!'il()-", c) >= 0:
			w += 0.3
		case c >= 'A' && c <= 'Z':
			w += 0.67
		default:
			w += 0.5
		}
	}
	return w
}
