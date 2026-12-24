// SPDX-License-Identifier: MIT

package activity

import (
	"strings"
	"time"
	"unicode"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// finder picks the entries that match a view.
type finder struct {
	h    *household
	view View
	// records are the ids of the record of the view, and of its subcategories, and name is its name.
	records map[string]bool
	name    string
	words   string
	since   time.Time
}

func (h *household) finder(view View) (*finder, error) {
	f := &finder{h: h, view: view, words: plain(view.Search)}
	if view.Days > 0 {
		f.since = h.today.AddDate(0, 0, 1-view.Days)
	}
	if view.Record.ID == "" {
		return f, nil
	}
	f.records = map[string]bool{view.Record.ID: true}
	for table, kind := range kinds {
		if kind == view.Record.Kind && f.name == "" {
			f.name = h.nameOf(table, view.Record.ID)
		}
	}
	if view.Record.Kind != Category {
		return f, nil
	}
	categories, err := kernel.List(h.r, kernel.Categories)
	if err != nil {
		return nil, err
	}
	children := make(map[string][]string, len(categories))
	for _, category := range categories {
		if category.ParentID != "" {
			children[category.ParentID] = append(children[category.ParentID], category.ID)
		}
	}
	queue := []string{view.Record.ID}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, child := range children[id] {
			if !f.records[child] {
				f.records[child] = true
				queue = append(queue, child)
			}
		}
	}
	return f, nil
}

// concerns reports whether an entry belongs to the member and the record of the view.
func (f *finder) concerns(e entry) bool {
	if f.view.MemberID != "" && f.h.by(e).ID != f.view.MemberID {
		return false
	}
	if f.records == nil {
		return true
	}
	if len(e.Changes) == 0 {
		return f.records[e.EntityID] && f.h.kind(e) == f.view.Record.Kind
	}
	for _, s := range f.h.subjects(e) {
		if f.records[s.id] && s.kind == f.view.Record.Kind {
			return true
		}
	}
	return false
}

// matches reports whether an entry that concerns the view matches the rest of it, whenever it was made.
func (f *finder) matches(e entry) bool { return f.inSource(e) && f.inGroup(e) && f.hasWords(e) }

// inTime reports whether the view has a day.
func (f *finder) inTime(day time.Time) bool {
	return !day.Before(f.since) && (f.view.Day.IsZero() || day.Equal(f.view.Day))
}

func (f *finder) inSource(e entry) bool {
	from := source(e)
	switch f.view.Source {
	case AnySource:
		return true
	case Hand:
		return from == ByHand
	case Rules:
		return from == ByRule || from == ByWorkflow
	}
	return Source(f.view.Source) == from
}

func (f *finder) inGroup(e entry) bool {
	if f.view.Group == Everything {
		return true
	}
	for _, change := range e.Changes {
		if groupOf(kindOf(change.Table, change.ID)) == f.view.Group {
			return true
		}
	}
	return len(e.Changes) == 0 && groupOf(f.h.kind(f.h.origin(e))) == f.view.Group
}

func (f *finder) hasWords(e entry) bool {
	if f.words == "" {
		return true
	}
	for _, s := range f.h.subjects(e) {
		name := s.change.Name
		if s.linked {
			name = f.h.nameOf(s.table, s.id)
		}
		if strings.Contains(plain(name), f.words) {
			return true
		}
	}
	return strings.Contains(plain(f.h.title(f.h.origin(e))), f.words)
}

// letters are the plain forms of Latin letters with accents, by their lower case.
var letters = func() map[rune]string {
	out := map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe", 'þ': "th"}
	for plain, accented := range map[string]string{
		"a": "àáâãäåāăą", "c": "çćĉċč", "d": "ďđð", "e": "èéêëēĕėęě", "g": "ĝğġģ", "h": "ĥħ", "i": "ìíîïĩīĭįı", "j": "ĵ", "k": "ķ",
		"l": "ĺļľŀł", "n": "ñńņňŋ", "o": "òóôõöøōŏőơ", "r": "ŕŗř", "s": "śŝşšș", "t": "ţťŧț", "u": "ùúûüũūŭůűųư", "w": "ŵ", "y": "ýÿŷ", "z": "źżž",
	} {
		for _, letter := range accented {
			out[letter] = plain
		}
	}
	return out
}()

// plain returns a text without capitals and accents, for searching.
func plain(text string) string {
	var out strings.Builder
	for _, letter := range strings.ToLower(strings.TrimSpace(text)) {
		if unicode.Is(unicode.Mn, letter) { // an accent of its own, after its letter
			continue
		}
		if base, ok := letters[letter]; ok {
			out.WriteString(base)
			continue
		}
		out.WriteRune(letter)
	}
	return out.String()
}
