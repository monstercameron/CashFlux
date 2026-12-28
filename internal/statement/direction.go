// SPDX-License-Identifier: MIT

package statement

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/amountmath"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The direction of every line comes from what the file says about it: from two columns, a column with
// words, a sign or a mark on the amount, or the section of a printed statement. Where the file has
// balances as well, they decide between the ways to read it, and give a line that says nothing else its
// direction. A person is asked only about what the file leaves open: what a word means, or, when it says
// nothing at all, how its amounts are meant.

// Meaning is what a word in the column of directions stands for.
type Meaning string

// The meanings. Either is for a word that stands beside money that came and money that went.
const (
	MeansIn     Meaning = "in"
	MeansOut    Meaning = "out"
	MeansEither Meaning = "either"
)

// Word is a word that says the direction of lines.
type Word struct {
	// Text is the word as the file has it.
	Text string
	// Means is empty while neither the app nor a person knows it.
	Means Meaning
}

// WordKey is the name under which the meaning of a word is kept in Reading.Words.
func WordKey(word string) string {
	return strings.Join(strings.Fields(amountmath.Unaccented(word)), " ")
}

// mostWords is how many words nobody knows a column called "Type" can have and still be one of
// directions. With more it tells the kinds of payments.
const mostWords = 8

// ways is how the lines of a file get their direction.
type ways struct {
	// sign is 1 when a sign counts as it is written and -1 when it counts the other way round.
	sign int64
	// byWord: the word beside the amount says the direction, and a sign turns it.
	byWord bool
	// marked: a mark such as CR beside some amounts says their direction, and unmarked is that of the others.
	marked   bool
	unmarked int64
	// steps has the direction of lines by the balances beside them, by their number. byStep says that it
	// counts for all lines, and not only for those that say nothing else.
	steps  map[int]int64
	byStep bool
	// outMinus and inMinus say that a column of money out or in writes every amount with a minus.
	outMinus, inMinus bool
	// noFee says that the amounts hold their fees already.
	noFee bool
	// said reports that the file itself says all of this, so that nobody can turn it around.
	said bool
}

// entry is what a line has for its direction.
type entry struct {
	number   int
	day      time.Time // zero when it cannot be read
	cells    []string
	size     int64 // with its sign
	readable bool
	word     string
	way      int64 // what the word means: 1 is in, -1 is out, and 0 is unknown
	balance  int64
	balanced bool
}

// direction returns 1 for a word that means money in, -1 for money out, and 0 for one that does not say.
// What a person said about it comes first. A payment is money in on a card's statement and money out on any
// other.
func (r Reading) direction(word string) int64 {
	switch r.Words[WordKey(word)] {
	case MeansIn:
		return 1
	case MeansOut:
		return -1
	case MeansEither:
		return 0
	}
	if strings.EqualFold(word, "payment") {
		if r.Card {
			return 1
		}
		return -1
	}
	switch way, ok := amountmath.DirectionOf(word); {
	case !ok:
		return 0
	case way == amountmath.In:
		return 1
	}
	return -1
}

// entries are the lines that move money. One that the bank calls off moves none.
func (r reader) entries() []entry {
	var out []entry
	for _, line := range r.Lines {
		if e := r.entry(line); e.readable && calledOff(at(line.Cells, r.Layout.State)) == "" {
			out = append(out, e)
		}
	}
	return out
}

func (r reader) entry(line SourceLine) entry {
	e := entry{number: line.Number, cells: line.Cells}
	e.day, _ = readDay(at(line.Cells, r.Layout.Day), r.Order, r.day)
	own := r
	own.decimals = r.decimalsOf(line, r.Layout, r.decimals)
	if r.Layout.Amount >= 0 {
		e.size, e.readable = own.value(at(line.Cells, r.Layout.Amount))
	} else {
		_, okOut := own.value(at(line.Cells, r.Layout.Out))
		_, okIn := own.value(at(line.Cells, r.Layout.In))
		e.readable = okOut || okIn
	}
	e.word, e.way = r.wordOf(line)
	e.balance, e.balanced = r.value(at(line.Cells, r.Layout.Balance))
	return e
}

// wordOf is what stands beside a line about its direction: a word in a column, or the section it is in.
func (r reader) wordOf(line SourceLine) (string, int64) {
	if r.Layout.Direction >= 0 {
		word := at(line.Cells, r.Layout.Direction)
		return word, r.direction(word)
	}
	return "", sectionWay(line.Section, r.Card)
}

// markOf is the direction that a mark on an amount gives it, or 0. minus says that it has one of those.
func markOf(amount string) (way int64, minus bool) {
	upper := strings.ToUpper(amount)
	switch {
	case strings.HasSuffix(upper, "CR"), strings.ContainsRune(upper, '+'):
		return 1, false
	case strings.HasSuffix(upper, "DR"):
		return -1, false
	}
	return 0, strings.ContainsAny(upper, "-(\u2212")
}

// marks reads amounts of which some have a mark for one direction and the others have none, such as
// 100.00 CR among purchases: those without go the other way. ok is false when one has a minus, or when all
// or none of them have a mark.
func (r reader) marks(entries []entry) (unmarked int64, ok bool) {
	in, out, plain := false, false, false
	for _, e := range entries {
		way, minus := markOf(at(e.cells, r.Layout.Amount))
		if minus {
			return 0, false
		}
		in, out, plain = in || way > 0, out || way < 0, plain || way == 0 && e.size != 0
	}
	if !plain || !in && !out {
		return 0, false
	}
	switch {
	case !out:
		return -1, true
	case !in:
		return 1, true
	}
	return 0, true
}

// mark gives an entry the direction of the mark on its amount.
func (r reader) mark(e entry, w ways) entry {
	if w.marked {
		if e.way, _ = markOf(at(e.cells, r.Layout.Amount)); e.way == 0 {
			e.way = w.unmarked
		}
		e.size = max(e.size, -e.size)
	}
	return e
}

// settle finds out how the lines get their direction, and what the file leaves open about it.
func (r reader) settle() (ways, Doubt, []Word) {
	entries := r.entries()
	if r.Layout.Amount < 0 {
		return r.twoColumns(entries), Doubt{}, nil
	}
	known, plus, minus, example := 0, 0, 0, ""
	for _, e := range entries {
		if e.size != 0 && e.way != 0 {
			known++
		}
		if amount := at(e.cells, r.Layout.Amount); e.size != 0 && !signed(amount) && example == "" {
			example = amount
		}
		if e.size > 0 {
			plus++
		} else if e.size < 0 {
			minus++
		}
	}
	if known > 0 {
		return r.byWords(entries, r.likeliest(entries, plus, minus), r.words(entries, 0))
	}
	if unmarked, ok := r.marks(entries); ok {
		w := ways{sign: 1, byWord: true, marked: true, unmarked: unmarked, said: true}
		for i := range entries {
			entries[i] = r.mark(entries[i], w)
		}
		return r.byWords(entries, w, nil)
	}
	asWritten, turned := ways{sign: 1}, ways{sign: -1}
	letters := slices.ContainsFunc(entries, func(e entry) bool { return lettered(at(e.cells, r.Layout.Amount)) })
	if r.Turned && !letters {
		asWritten, turned = turned, asWritten
	}
	unsigned := example != "" && !slices.ContainsFunc(entries, func(e entry) bool { return signed(at(e.cells, r.Layout.Amount)) })
	w, proven := r.best(entries, []ways{asWritten, turned})
	var byStep *ways
	if unsigned {
		byStep = r.byStep(entries, asWritten.sign)
	}
	// Where one way fits all balances beside the lines, it is still a guess for the first line that was booked.
	if proven && byStep == nil {
		w.said = true
		return w, Doubt{}, nil
	}
	w.said = letters
	if !unsigned {
		return w, Doubt{}, nil
	}
	if words := r.words(entries, mostWords); len(words) > 0 {
		return r.byWords(entries, ways{sign: 1, byWord: true, said: true, noFee: w.noFee}, words)
	}
	if byStep != nil {
		return *byStep, Doubt{}, nil
	}
	return w, Doubt{Example: example}, nil
}

// told adds the directions of single lines, by their number, where the file does not say them.
func (w ways) told(lines map[int]Meaning) ways {
	if len(lines) == 0 || !w.byStep && !w.byWord {
		return w
	}
	steps := map[int]int64{}
	for number, means := range lines {
		switch means {
		case MeansIn:
			steps[number] = 1
		case MeansOut:
			steps[number] = -1
		}
		if w.byStep {
			steps[number] *= w.sign
		}
	}
	maps.Copy(steps, w.steps)
	w.steps = steps
	return w
}

// byStep gives lines without any sign their direction by the balances beside them. Those of which the balances
// say nothing get it from their text, if that says it. It is nil when the balances do not say enough.
func (r reader) byStep(entries []entry, sign int64) *ways {
	w := ways{sign: sign, byStep: true, said: !r.Debt}
	if w.steps = r.steps(entries, false); w.steps == nil && r.Layout.Fee >= 0 {
		w.noFee = true
		w.steps = r.steps(entries, true)
	}
	if w.steps == nil {
		return nil
	}
	for _, e := range entries {
		if way := textWay(at(e.cells, r.Layout.Text)); way != 0 && w.steps[e.number] == 0 {
			w.steps[e.number] = way * sign
		}
	}
	return &w
}

// twoColumns settles a file with columns for money out and money in. Where such a column writes everything
// with a minus, the minus says nothing.
func (r reader) twoColumns(entries []entry) ways {
	out, in := r.allMinus(entries, r.Layout.Out), r.allMinus(entries, r.Layout.In)
	options := []ways{{sign: 1, outMinus: out, inMinus: in}}
	for _, other := range [][2]bool{{out, !in}, {!out, in}, {!out, !in}} {
		options = append(options, ways{sign: 1, outMinus: other[0], inMinus: other[1]})
	}
	w, proven := r.best(entries, options)
	if w.said = proven || w.outMinus || w.inMinus; !w.said && r.Turned {
		w.sign = -1 // A person said that the bank means its columns the other way round.
	}
	return w
}

// lettered reports whether an amount has the letters of a bank for its direction.
func lettered(amount string) bool {
	upper := strings.ToUpper(amount)
	return strings.HasSuffix(upper, "DR") || strings.HasSuffix(upper, "CR")
}

// allMinus reports whether a column writes every amount with a minus. Then the minus says nothing: the
// column does.
func (r reader) allMinus(entries []entry, column int) bool {
	below := false
	for _, e := range entries {
		switch v, ok := r.value(at(e.cells, column)); {
		case ok && v > 0:
			return false
		case ok && v < 0:
			below = true
		}
	}
	return below
}

// byWords finishes a file whose words are known in part. words are those of its column.
func (r reader) byWords(entries []entry, w ways, words []Word) (ways, Doubt, []Word) {
	options := []ways{w}
	if !w.marked {
		for _, sign := range []int64{1, -1} {
			options = append(options, ways{sign: sign, said: true}, ways{sign: sign, byWord: true, said: true})
		}
	}
	if w, _ = r.best(entries, options); !w.byWord {
		return w, Doubt{}, nil
	}
	w.steps = r.steps(entries, w.noFee)
	// The balances say what a word means when all lines with it go one way.
	for i := range words {
		if words[i].Means != "" {
			continue
		}
		way, mixed := int64(0), false
		for _, e := range entries {
			if WordKey(e.word) == WordKey(words[i].Text) {
				step := w.steps[e.number]
				mixed = mixed || step == 0 || way != 0 && step != way
				way = step
			}
		}
		switch {
		case way != 0 && !mixed && way > 0:
			words[i].Means = MeansIn
		case way != 0 && !mixed:
			words[i].Means = MeansOut
		}
	}
	return w, Doubt{}, words
}

// likeliest compares the words with the signs. Either the signs say the same as the words, or the opposite,
// or the words say the direction and a sign that an entry was taken back. The way that leaves the fewest
// entries taken back is right.
func (r reader) likeliest(entries []entry, plus, minus int) ways {
	against, with := 0, 0
	for _, e := range entries {
		switch {
		case e.way == 0 || e.size == 0:
		case e.size > 0 == (e.way > 0):
			with++
		default:
			against++
		}
	}
	asWritten, turned := ways{sign: 1, said: true}, ways{sign: -1, said: true}
	word, wordMinus := ways{sign: 1, byWord: true, said: true}, ways{sign: -1, byWord: true, said: true}
	switch {
	case minus == 0:
		return word
	case against <= min(with, plus, minus):
		return asWritten
	case plus == 0:
		return wordMinus
	case with <= min(minus, plus):
		return turned
	case minus <= plus:
		return word
	}
	return wordMinus
}

// words lists the words of the column of directions. With a limit it is empty for a column that tells the
// kinds of payments, which has more words that nobody knows.
func (r reader) words(entries []entry, limit int) []Word {
	if r.Layout.Direction < 0 {
		return nil
	}
	var out []Word
	unknown := 0
	seen := map[string]bool{}
	for _, e := range entries {
		key := WordKey(e.word)
		if e.word == "" || e.size == 0 || seen[key] {
			continue
		}
		seen[key] = true
		word := Word{Text: e.word, Means: r.Words[key]}
		switch {
		case word.Means != "":
		case e.way > 0:
			word.Means = MeansIn
		case e.way < 0:
			word.Means = MeansOut
		default:
			unknown++
		}
		out = append(out, word)
	}
	if limit > 0 && unknown > limit && (r.Layout.Direction >= len(r.Header) || isKind(normalizeHeader(r.Header[r.Layout.Direction]))) {
		return nil
	}
	return out
}

// effect is what an entry does to the account, and false when its direction is not known.
func (r reader) effect(e entry, w ways) (int64, bool) {
	var amount int64
	step := w.steps[e.number]
	switch {
	case r.Layout.Amount < 0:
		var ok bool
		if amount, ok = r.outAndIn(at(e.cells, r.Layout.Out), at(e.cells, r.Layout.In), w); !ok {
			return 0, false
		}
		amount *= w.sign
	case w.byStep || w.byWord && e.way == 0:
		if step == 0 && e.size != 0 {
			return 0, false
		}
		if amount = max(e.size, -e.size) * step; w.byStep {
			amount *= w.sign
		}
	case w.byWord:
		amount = e.size * e.way * w.sign
	default:
		amount = e.size * w.sign
	}
	fee, ok := r.fee(e.cells)
	if !ok {
		return 0, false
	}
	if w.noFee {
		fee = 0
	}
	amount, err := money.Sub(amount, fee)
	return amount, err == nil
}

// like reports whether two ways differ at most in what they do with fees.
func (w ways) like(o ways) bool {
	return w.sign == o.sign && w.byWord == o.byWord && w.outMinus == o.outMinus && w.inMinus == o.inMinus
}

// best returns the way that the balances in the file prove: all that fit them send the same money the same way.
// Without a proof it is the first one, with the fees as they fit.
func (r reader) best(entries []entry, options []ways) (w ways, proven bool) {
	if r.Layout.Fee >= 0 {
		for _, option := range slices.Clone(options) {
			option.noFee = true
			options = append(options, option)
		}
	}
	views, likely := r.views(entries)
	fits := r.fitting(entries, options, views)
	if len(fits) == 0 {
		return options[0], false
	}
	if proven = r.agree(entries, fits); !proven && likely != 0 && !r.Answered && r.Layout.Amount >= 0 && !options[0].said {
		// Neither columns nor words say anything, so the balances of a debt are taken for what is owed.
		// A person can still say that the card was paid too much all the time.
		if fits := r.fitting(entries, options, []int64{likely}); len(fits) > 0 && r.agree(entries, fits) {
			return fits[0], false
		}
	}
	if at := slices.IndexFunc(fits, options[0].like); at >= 0 {
		return fits[at], proven
	}
	if proven {
		return fits[0], true
	}
	return options[0], false
}

// agree reports whether all these ways send the same money the same way.
func (r reader) agree(entries []entry, all []ways) bool {
	first := r.effects(entries, all[0])
	return !slices.ContainsFunc(all[1:], func(w ways) bool { return !slices.EqualFunc(first, r.effects(entries, w), sameWay) })
}

func sameWay(a, b int64) bool { return (a > 0) == (b > 0) && (a < 0) == (b < 0) }

func (r reader) effects(entries []entry, w ways) []int64 {
	out := make([]int64, 0, len(entries))
	for _, e := range entries {
		amount, ok := r.effect(e, w)
		if !ok {
			return nil
		}
		out = append(out, amount)
	}
	return out
}
