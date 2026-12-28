// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// EntriesOpts is what EntriesInput can do beyond adding and removing lines.
type EntriesOpts[E any] struct {
	// Add names the button for another line: "Add a part".
	Add kit.Text
	// RemoveLabel names each line's remove button, receiving its 1-based place. Unset uses
	// "Remove line".
	RemoveLabel func(context.Context, int) string
	// Status is a line under the entries that follows them: "The rest: $40.00". It is read out.
	Status func(context.Context, []E) string
	// Min and Max bound the number of lines. Max 0 is no bound.
	Min, Max int
	// Move gives each line two buttons that move it up and down, for lines whose order counts.
	Move bool
	// Place says where a new line goes among lines, from 0 for the first. Unset it is the end.
	Place func(lines []E) int
}

// EntriesInput returns a form field for a list of small records, such as the parts of a split
// purchase, each with fields of its own. one returns an empty line. E has to survive JSON, because
// a form keeps every value as text.
func EntriesInput[T, E any](model *validate.TypedForm[T], field widgets.Field, get func(T) []E, set func(*T, []E), one func() E, fields func(*validate.TypedForm[E]) []widgets.FormField[E], more ...EntriesOpts[E]) widgets.FormField[T] {
	var o EntriesOpts[E]
	if len(more) > 0 {
		o = more[0]
	}
	o.Add = firstOf(o.Add, kit.Msg("web.entries.add"))
	typed := validate.RegisterFieldEqual(model, field.Name, rx.NewLens(get, set), sameEntries[E])
	list := &entryList[E]{EntriesOpts: o, one: one, fields: fields, checked: rx.New(false), value: typed.Get, set: typed.Set}
	list.rows = rx.NewKeyedListEqual(list.rowsOf(typed.Peek()), func(r *entry[E]) int { return r.key }, func(a, b *entry[E]) bool { return a == b })
	also := field.Validate
	field.Validate = func(text string, values func(string) string) kit.Text {
		if !list.complete() {
			return kit.Msg("web.entries.wrong")
		}
		if also != nil {
			return also(text, values)
		}
		return kit.Text{}
	}
	field.Render = func(ctx context.Context, b widgets.FieldBinding) h.Node {
		if isReading(ctx) {
			return list.read(ctx)
		}
		return list.draw(ctx, b, Remembered(ctx, "words "+field.Name, func() *entryWords { return &entryWords{} }))
	}
	return widgets.FormField[T]{Field: field, Binding: widgets.BindTypedField(typed.StringAdapter(readEntries[E], writeEntries[E]))}
}

// sameEntries takes an empty list and none at all for the same record.
func sameEntries[E any](a, b []E) bool {
	return len(a) == 0 && len(b) == 0 || reflect.DeepEqual(a, b)
}

func readEntries[E any](text string) ([]E, error) {
	var entries []E
	if text == "" {
		return nil, nil
	}
	err := json.Unmarshal([]byte(text), &entries)
	return entries, err
}

func writeEntries[E any](entries []E) string {
	if len(entries) == 0 {
		return ""
	}
	text, err := json.Marshal(entries)
	if err != nil {
		return ""
	}
	return string(text)
}

// wrongStyle is for what is wrong with a part of a form that has no control of its own to say it.
var wrongStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("margin: 0; font-size: var(--fw-text-sm); color: var(--fw-signal)"))
}}

const iconRemove Icon = "m6 6 12 12M18 6 6 18"

// entry is one line: a small form of its own, so that a number that cannot be read stays in it.
type entry[E any] struct {
	key    int
	form   *validate.TypedForm[E]
	fields []widgets.FormField[E]
}

type entryList[E any] struct {
	EntriesOpts[E]
	one    func() E
	fields func(*validate.TypedForm[E]) []widgets.FormField[E]
	value  rx.Getter[[]E]
	set    func([]E)
	rows   *rx.KeyedList[int, *entry[E]]
	// checked shows what is wrong with the lines, once somebody tried to save.
	checked *rx.Signal[bool]
	keys    int
	added   int
	// moved is the line that a button moves, until the focus is back on that button.
	moved int
	area  h.ElRef
}

func (l *entryList[E]) row(value E) *entry[E] {
	l.keys++
	form := validate.NewTypedFormEqual(context.Background(), value, func(a, b E) bool { return reflect.DeepEqual(a, b) })
	return &entry[E]{key: l.keys, form: form, fields: l.fields(form)}
}

func (l *entryList[E]) rowsOf(values []E) []*entry[E] {
	rows := make([]*entry[E], len(values))
	for i, value := range values {
		rows[i] = l.row(value)
	}
	return rows
}

func (l *entryList[E]) typed() []E {
	var values []E
	for _, row := range l.rows.PeekAll() {
		values = append(values, row.form.Peek())
	}
	return values
}

// complete reports that every line can be saved, and from then on shows what is wrong with it.
func (l *entryList[E]) complete() bool {
	l.checked.Set(true)
	for _, row := range l.rows.PeekAll() {
		if !row.form.Validate() {
			return false
		}
		for _, field := range row.fields {
			if !problemOf(rx.Untracked(), field, row.fields).Zero() {
				return false
			}
		}
	}
	return true
}

var (
	entriesStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-sm); min-width: 0"))
	}}
	entryLineStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: start; gap: var(--fw-space-xs); padding-block-end: var(--fw-space-sm); border-block-end: var(--fw-line-subtle)"),
			// Three buttons beside the fields would leave them no room on a phone.
			css.Media(ds.BelowMD, css.AttrSel(`[data-moves="true"]`, css.Decls("grid-template-columns: minmax(0, 1fr)"))))
	}}
	entryButtonsStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: flex; flex-wrap: wrap; justify-content: flex-end"))
	}}
	entryFormStyle = ds.Lazy{Build: func() css.Sheet {
		return css.Style(css.Decls("display: grid; grid-template-columns: repeat(auto-fit, minmax(min(13rem, 100%), 1fr)); gap: var(--fw-space-sm); min-width: 0"))
	}}
)

// entryWords are the texts in the lines that their records could not take, by line and field: a number that
// cannot be read, or words that fit no choice. The form around them only has the records.
type entryWords struct {
	now func() []map[string]string
	had []map[string]string
}

func (w *entryWords) keep() { w.had = w.now() }

// words returns those texts.
func (l *entryList[E]) words() []map[string]string {
	var out []map[string]string
	for _, row := range l.rows.PeekAll() {
		taken, words := l.row(row.form.Peek()).fields, map[string]string{}
		for i, field := range row.fields {
			if field.Binding.Value == nil {
				continue
			}
			if text := field.Binding.Value.Peek(); text != taken[i].Binding.Value.Peek() {
				words[field.Name] = text
			}
		}
		out = append(out, words)
	}
	return out
}

// write puts such texts back into the lines, unless there are others by now.
func (l *entryList[E]) write(words []map[string]string) {
	rows := l.rows.PeekAll()
	if len(words) != len(rows) {
		return
	}
	for i, row := range rows {
		for _, field := range row.fields {
			if text, ok := words[i][field.Name]; ok {
				field.Binding.Set(text)
			}
		}
	}
}

func (l *entryList[E]) draw(ctx context.Context, b widgets.FieldBinding, words *entryWords) h.Node {
	// The record can change without the lines: a reset, or another field that works them out.
	rx.WatchSync(ctx, func(t *rx.Track) {
		if values := l.value(t); !sameEntries(values, l.typed()) {
			l.rows.SetAll(l.rowsOf(values))
		}
	})
	l.write(words.had)
	words.had, words.now = nil, l.words
	full := func(t *rx.Track) bool { return l.Max > 0 && l.rows.Len(t) >= l.Max }
	items := []h.Item{entriesStyle.Sheet(), h.Ref(&l.area), h.ID(b.ID), h.Role("group"), b.Label.Attr(ctx, "aria-label"),
		h.Span(sectionTitleStyle.Sheet(), h.Aria("hidden", "true"), b.Label.Node(ctx))}
	if !b.Help.Zero() {
		items = append(items, h.P(noteStyle.Sheet(), b.Help.Node(ctx)))
	}
	items = append(items,
		h.For(l.rows, func(ctx context.Context, row rx.Read[*entry[E]], at rx.Read[int]) h.Node {
			return l.line(ctx, b, row.Peek(), at)
		}),
		h.If(func(t *rx.Track) bool { return !full(t) }, func(ctx context.Context) h.Node {
			return h.Div(Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: b.ID + "-add", Disabled: b.Disabled}, Label: l.Add, Variant: kit.Outline, OnClick: l.add}))
		}))
	var live []h.Item
	if l.Status != nil {
		live = append(live, h.P(noteStyle.Sheet(), h.Text(func(t *rx.Track) string { return l.Status(ctx, l.value(t)) })))
	}
	showError := func(t *rx.Track) bool {
		if b.Error(t).Zero() {
			return false
		}
		if !l.checked.Get(t) {
			return true
		}
		for _, row := range l.rows.All(t) {
			for _, field := range row.fields {
				if !problemOf(t, field, row.fields).Zero() {
					return true
				}
			}
		}
		return errorOf(ctx, b).Getter(ctx)(t) != i18n.T(ctx, "web.entries.wrong")
	}
	live = append(live, h.If(showError, func(ctx context.Context) h.Node {
		return h.P(wrongStyle.Sheet(), h.Text(errorOf(ctx, b).Getter(ctx)))
	}))
	return h.Div(append(items, h.Div(append([]h.Item{h.Aria("live", "polite")}, live...)...))...)
}

func (l *entryList[E]) line(ctx context.Context, b widgets.FieldBinding, row *entry[E], at rx.Read[int]) h.Node {
	first := true
	rx.WatchSync(ctx, func(t *rx.Track) {
		if row.form.Value(t); !first {
			typed := l.typed()
			if !b.Error(rx.Untracked()).Zero() {
				b.Set(writeEntries(typed))
			} else {
				l.set(typed)
			}
		}
		first = false
	})
	controls := []h.Item{entryFormStyle.Sheet()}
	for _, field := range row.fields {
		wrong := func(t *rx.Track) kit.Text {
			if !l.checked.Get(t) {
				return kit.Text{}
			}
			return problemOf(t, field, row.fields)
		}
		controls = append(controls, checkedField(ctx, b.ID+"-"+strconv.Itoa(row.key)+"-"+field.Name, plainOf(field), b.Disabled, wrong))
	}
	if row.key == l.added {
		controls = append(controls, startInFirstField(ctx))
	}
	line := []h.Item{entryLineStyle.Sheet(), h.Role("group"), h.BindAttr("aria-label", func(t *rx.Track) string {
		return b.Label.Getter(ctx)(t) + " " + strconv.Itoa(at.Get(t)+1)
	}), h.Div(controls...)}
	removeLabel := kit.Msg("web.entries.remove")
	if l.RemoveLabel != nil {
		language := Tongue(ctx)
		removeLabel = kit.Fn(func(t *rx.Track) string { language(t); return l.RemoveLabel(ctx, at.Get(t)+1) })
	}
	remove := Button(ctx, kit.ButtonOpts{
		Common: kit.Common{Disabled: eitherOf(b.Disabled, func(t *rx.Track) bool { return l.rows.Len(t) <= l.Min })},
		Label:  removeLabel, IconOnly: true, Leading: iconRemove.Draw, Variant: kit.Ghost,
		OnClick: func() { l.remove(ctx, row.key) },
	})
	if !l.Move {
		return h.Div(append(line, remove)...)
	}
	return h.Div(append(line, h.Attr("data-moves", "true"), h.Div(entryButtonsStyle.Sheet(), l.arrows(ctx, b, row.key, at), remove))...)
}

// arrows are the two buttons that move a line. The browser drops the focus when the line changes its
// position, so the button gets it back, or the other one where the line can go no further.
func (l *entryList[E]) arrows(ctx context.Context, b widgets.FieldBinding, key int, at rx.Read[int]) h.Node {
	var up, down h.ElRef
	pressed := &up
	rx.WatchSync(ctx, func(t *rx.Track) {
		place := at.Get(t)
		if l.moved != key {
			return
		}
		l.moved = 0
		button := pressed
		switch {
		case place == 0:
			button = &down
		case place == l.rows.PeekLen()-1:
			button = &up
		}
		rx.AfterCommit(ctx, button.Focus)
	})
	language := Tongue(ctx)
	arrow := func(el *h.ElRef, id, name string, icon Icon, by int, last func(*rx.Track) int) h.Node {
		return Button(ctx, kit.ButtonOpts{
			Common:   kit.Common{ID: b.ID + "-" + strconv.Itoa(key) + "-" + id, Attrs: []h.Item{h.Ref(el)}, Disabled: eitherOf(b.Disabled, func(t *rx.Track) bool { return at.Get(t) == last(t) })},
			Label:    kit.Fn(func(t *rx.Track) string { language(t); return i18n.T(ctx, name, i18n.Int("place", at.Get(t)+1)) }),
			IconOnly: true, Leading: icon.Draw, Variant: kit.Ghost,
			OnClick: func() {
				pressed, l.moved = el, key
				l.rows.MoveKey(key, at.Peek()+by)
				l.set(l.typed())
			},
		})
	}
	return h.Fragment(
		arrow(&up, "up", "web.entries.up", IconUp, -1, func(*rx.Track) int { return 0 }),
		arrow(&down, "down", "web.entries.down", IconDown, 1, func(t *rx.Track) int { return l.rows.Len(t) - 1 }))
}

func (l *entryList[E]) add() {
	row := l.row(l.one())
	l.added = row.key
	at := l.rows.PeekLen()
	if l.Place != nil {
		at = min(max(l.Place(l.typed()), 0), at)
	}
	l.rows.InsertAt(at, row)
	l.set(l.typed())
}

// remove leaves the focus on the button that adds a line, because the one pressed is gone.
func (l *entryList[E]) remove(_ context.Context, key int) {
	l.rows.RemoveKey(key)
	l.set(l.typed())
	if buttons := l.area.FindAll("button"); len(buttons) > 0 {
		buttons[len(buttons)-1].Focus()
	}
}

// read names the lines by what their first field says.
func (l *entryList[E]) read(ctx context.Context) h.Node {
	var parts []h.Item
	for i, row := range l.rowsOf(l.value(rx.Untracked())) {
		if i > 0 {
			parts = append(parts, h.T(", "))
		}
		parts = append(parts, reading(ctx, plainOf(row.fields[0])))
	}
	return h.Fragment(parts...)
}

// problemOf says what a person has to correct in a field, as the form around it would.
func problemOf[T any](t *rx.Track, field widgets.FormField[T], all []widgets.FormField[T]) kit.Text {
	if field.Binding.Value == nil || field.Hidden != nil && field.Hidden(t, nil) {
		return kit.Text{}
	}
	text := field.Binding.Value.Get(t)
	if field.Required && strings.TrimSpace(text) == "" {
		return kit.Msg("wg.err.required")
	}
	if field.Validate == nil {
		return kit.Text{}
	}
	return field.Validate(text, func(name string) string {
		for _, other := range all {
			if other.Name == name && other.Binding.Value != nil {
				return other.Binding.Value.Get(t)
			}
		}
		return ""
	})
}
