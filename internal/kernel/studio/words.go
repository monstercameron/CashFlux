// SPDX-License-Identifier: MIT

package studio

import (
	"regexp"
	"strings"

	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// link is [words](address). Only addresses of web pages, of mail and of pages of CashFlux are links;
// anything else stays text.
var link = regexp.MustCompile(`\[([^\[\]]+)\]\(((?:https?://|mailto:|/)[^\s()]*)\)`)

// words works out the formulas in a text.
func (m *moment) words(text string, book figures.Book, links bool) (out []Words, missing []string, err error) {
	for _, piece := range tiles.Pieces(text) {
		if !piece.Formula {
			out = append(out, typed(piece.Text, links)...)
			continue
		}
		var value *Value
		v, err := work(piece.Text, book)
		if err == nil {
			value, err = m.value(v, m.shownAs(piece.Text))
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
	return out, missing, nil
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
	var paragraph []string
	add := func(kind BlockKind, text string) {
		if err != nil || strings.TrimSpace(text) == "" {
			return
		}
		words, lacks, failed := m.words(text, book, true)
		out, missing, err = append(out, Block{Kind: kind, Words: words}), union(missing, lacks), failed
	}
	flush := func() {
		add(Paragraph, strings.Join(paragraph, "\n"))
		paragraph = nil
	}
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		heading := strings.TrimLeft(line, "#")
		entry, isEntry := strings.CutPrefix(line, "- ")
		if !isEntry {
			entry, isEntry = strings.CutPrefix(line, "* ")
		}
		switch {
		case line == "":
			flush()
		case heading != line && strings.HasPrefix(heading, " "):
			flush()
			add(Heading, strings.TrimSpace(heading))
		case isEntry:
			flush()
			add(Entry, strings.TrimSpace(entry))
		default:
			paragraph = append(paragraph, line)
		}
	}
	flush()
	return out, missing, err
}
