// SPDX-License-Identifier: MIT

package studio

import (
	"regexp"
	"strings"

	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// link is [words](address). Only addresses of web pages, of mail and of pages of CashFlux are links;
// anything else stays text, also one that begins with two strokes, which leads to another site.
var link = regexp.MustCompile(`\[([^\[\]]+)\]\(((?:(?:https?://|mailto:)[^\s()]*|/(?:[^\s()/\\][^\s()]*)?))\)`)

// mark stands around strong and around stressed words.
var mark = regexp.MustCompile(`\*\*|\*`)

// words works out the formulas in a text. In a note it also reads links and marks.
func (m *moment) words(text string, book figures.Book, note bool) (out []Words, missing []string, err error) {
	for _, piece := range tiles.Pieces(text) {
		if !piece.Formula {
			out = append(out, typed(piece.Text, note)...)
			continue
		}
		var value *Value
		v, err := work(piece.Text, book)
		if err == nil {
			shown := m.shownAs(piece.Text)
			if shown != Percent && shown != Amount {
				shown = Number // The word for the unit stands in the text.
			}
			value, err = m.value(v, shown)
		}
		problem, _, _ := problemOf(err)
		switch {
		case problem != nil:
			out = append(out, Words{Text: piece.Text, Problem: problem})
		case err != nil:
			return nil, nil, err
		default:
			out, missing = append(out, Words{Value: value}), union(missing, v.Missing)
		}
	}
	if note {
		out = marked(out)
	}
	return out, missing, nil
}

// typedOnly reports whether a piece is nothing but what was typed.
func (w Words) typedOnly() bool { return w.Value == nil && w.Problem == nil && w.Link == "" }

// marked takes the marks out of a text and says what they mark. One without a partner stays a star,
// and so does one with a space at its inner side, as in "2 * 3 * 4".
func marked(all []Words) []Words {
	var pieces []Words
	marks := map[int]string{} // the marks among the pieces, by their place
	for _, w := range all {
		if !w.typedOnly() {
			pieces = append(pieces, w)
			continue
		}
		done := 0
		for _, at := range mark.FindAllStringIndex(w.Text, -1) {
			if at[0] > done {
				pieces = append(pieces, Words{Text: w.Text[done:at[0]]})
			}
			marks[len(pieces)] = w.Text[at[0]:at[1]]
			pieces, done = append(pieces, Words{Text: w.Text[at[0]:at[1]]}), at[1]
		}
		if done < len(w.Text) {
			pieces = append(pieces, Words{Text: w.Text[done:]})
		}
	}
	partner := func(i int) int {
		if i+1 == len(pieces) || pieces[i+1].typedOnly() && strings.TrimLeft(pieces[i+1].Text, " \n") != pieces[i+1].Text {
			return 0
		}
		for j := i + 2; j < len(pieces); j++ {
			if before := pieces[j-1]; marks[j] == marks[i] && (!before.typedOnly() || strings.TrimRight(before.Text, " \n") == before.Text) {
				return j
			}
		}
		return 0
	}
	var out []Words
	ends := map[string]int{} // where the strong and the stressed words end, 0 outside them
	for i, w := range pieces {
		if kind := marks[i]; kind != "" {
			if i > 0 && ends[kind] == i {
				ends[kind] = 0
				continue
			}
			if ends[kind] == 0 {
				if ends[kind] = partner(i); ends[kind] > 0 {
					continue
				}
			}
		}
		w.Strong, w.Stressed = ends["**"] > 0, ends["*"] > 0
		if n := len(out) - 1; n >= 0 && w.typedOnly() && out[n].typedOnly() && out[n].Strong == w.Strong && out[n].Stressed == w.Stressed {
			out[n].Text += w.Text
			continue
		}
		out = append(out, w)
	}
	return out
}

// typed splits what was typed into words and links.
func typed(text string, links bool) []Words {
	if !links {
		return []Words{{Text: text}}
	}
	var out []Words
	done := 0
	for _, at := range link.FindAllStringSubmatchIndex(text, -1) {
		if at[0] > done {
			out = append(out, Words{Text: text[done:at[0]]})
		}
		out = append(out, Words{Text: text[at[2]:at[3]], Link: text[at[4]:at[5]]})
		done = at[1]
	}
	if done < len(text) {
		out = append(out, Words{Text: text[done:]})
	}
	return out
}

// blocks reads a note.
func (m *moment) blocks(text string, book figures.Book) (out []Block, missing []string, err error) {
	var open []string
	kind := Paragraph
	add := func(kind BlockKind, text string) {
		if err != nil || strings.TrimSpace(text) == "" {
			return
		}
		words, lacks, failed := m.words(text, book, true)
		out, missing, err = append(out, Block{Kind: kind, Words: words}), union(missing, lacks), failed
	}
	flush := func() {
		add(kind, strings.Join(open, "\n"))
		open = nil
	}
	// Lines that follow each other make one paragraph or one quotation.
	join := func(as BlockKind, line string) {
		if as != kind {
			flush()
		}
		kind, open = as, append(open, line)
	}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		heading := strings.TrimLeft(line, "#")
		entry, isEntry := strings.CutPrefix(line, "- ")
		if !isEntry {
			entry, isEntry = strings.CutPrefix(line, "* ")
		}
		quoted, isQuote := strings.CutPrefix(line+" ", "> ")
		switch {
		case line == "":
			flush()
		case heading != line && strings.HasPrefix(heading, " "):
			flush()
			add(Heading, strings.TrimSpace(heading))
		case isEntry:
			flush()
			add(Entry, strings.TrimSpace(entry))
		case isQuote:
			join(Quote, strings.TrimSpace(quoted))
		default:
			join(Paragraph, line)
		}
	}
	flush()
	return out, missing, err
}
