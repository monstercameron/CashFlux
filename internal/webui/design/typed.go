// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"slices"
	"strings"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// typedForm is what a person did in an Editor, for when Anew draws it again with a newer record: a field
// that somebody changed keeps what they entered, and every other one has what the books say now.
type typedForm struct {
	mu sync.Mutex
	// area, fields and names are the form as it is drawn.
	area   *h.ElRef
	fields []plainField
	names  func(options []kit.Option, values []string) string
	// began is what a field had before somebody changed it, and since the newest record for the others.
	began map[string]string
	typed map[string]entered
	// moved are the changed fields for which the record has another value by now than they began with.
	moved []string
	// refusal is why the last save was refused, until somebody changes something. told says that the caret
	// was led there.
	refusal error
	told    bool
	// caret is the field somebody was in.
	caret struct {
		field string
		at    h.TextSelection
		known bool
	}
}

// entered is the text of a changed field, and what that was called.
type entered struct{ text, words string }

// typedIn returns what was done before in the form for a kind of record.
func typedIn(ctx context.Context, record string) *typedForm {
	return remember(ctx, keptIn(ctx), "form "+record, func() *typedForm { return &typedForm{} })
}

// controlNamed is the selector for the control of a field.
func controlNamed(name string) string {
	id := `[id$="-` + name + `"]`
	return "input" + id + ", select" + id + ", textarea" + id + ", " + id + " input"
}

// keep notes what differs from what the fields began with, and where the caret is.
func (f *typedForm) keep() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.typed, f.caret.field = map[string]entered{}, ""
	for _, field := range f.fields {
		if field.Binding.Value == nil {
			continue
		}
		if text := field.Binding.Value.Peek(); text != f.began[field.Name] {
			f.typed[field.Name] = entered{text, f.names(field.Options, valuesOf(field, text))}
		}
		if at := f.area.Find(controlNamed(field.Name)); at.IsConnected() && hasFocus(at) {
			f.caret.field = field.Name
			f.caret.at, f.caret.known = at.Selection()
		}
	}
}

// fill puts what was entered into the fields of a form that was just made from the newest record.
func (f *typedForm) fill(ctx context.Context, area *h.ElRef, fields []plainField) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.area, f.fields, f.moved = area, fields, nil
	f.names = func(options []kit.Option, values []string) string { return labelsOf(ctx, options, values) }
	before := f.began
	f.began = map[string]string{}
	for _, field := range fields {
		if field.Binding.Value == nil {
			continue
		}
		start := field.Binding.Value.Peek()
		f.began[field.Name] = start
		if mine, ok := f.typed[field.Name]; ok && mine.text != start && before[field.Name] != start {
			f.began[field.Name] = before[field.Name]
			f.moved = append(f.moved, field.Name)
		}
	}
	// Twice, because an amount is read in the currency of the record, which may be a later field.
	for range 2 {
		for _, field := range fields {
			if mine, ok := f.typed[field.Name]; ok && field.Binding.Value != nil {
				field.Binding.Set(mine.text)
			}
		}
	}
}

// refused notes why a save was refused, or with nil that somebody has changed something since.
func (f *typedForm) refused(why error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refusal, f.told = why, false
}

// refusedFor returns why the last save was refused, and whether the caret still has to be led there.
func (f *typedForm) refusedFor() (why error, tell bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refusal, !f.told
}

// led notes that the caret is where the refusal is.
func (f *typedForm) led() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.told = true
}

// carries reports that the form began with something that a person had entered before.
func (f *typedForm) carries() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.typed) > 0
}

// movedOn returns the changed fields for which the books have another value by now.
func (f *typedForm) movedOn() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.moved)
}

// settled notes that somebody chose their own version of the fields that moved on.
func (f *typedForm) settled(newest map[string]string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, name := range f.moved {
		f.began[name] = newest[name]
	}
	f.moved = nil
}

// before returns what the fields had when somebody began to change them. newest are the values of the record.
func (f *typedForm) before(newest map[string]string) map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, name := range f.moved {
		newest[name] = f.began[name]
	}
	return newest
}

// refocus puts the caret back where it was.
func (f *typedForm) refocus() {
	f.mu.Lock()
	area, caret := f.area, f.caret
	f.caret.field = ""
	f.mu.Unlock()
	if caret.field == "" {
		return
	}
	at := area.Find(controlNamed(caret.field))
	if !at.IsConnected() {
		return
	}
	at.Focus()
	if caret.known {
		at.SetSelection(caret.at)
	}
}

// lost returns the choices that somebody made and that are no longer there, each with the name of its field.
func (f *typedForm) lost(ctx context.Context) []lostChoice {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []lostChoice
	for _, field := range f.fields {
		mine, ok := f.typed[field.Name]
		if !ok || len(field.Options) == 0 {
			continue
		}
		for _, value := range valuesOf(field, mine.text) {
			if value != "" && !hasOption(field.Options, value) {
				out = append(out, lostChoice{field: field.Label.Resolve(ctx), choice: mine.words})
				break
			}
		}
	}
	return out
}

type lostChoice struct{ field, choice string }

// valuesOf are the options that the text of a field stands for.
func valuesOf(field plainField, text string) []string {
	if field.Render != nil && strings.HasPrefix(text, "[") {
		return readList(text)
	}
	return []string{text}
}

// meanwhile says at the top of a form what changed in the books while somebody filled it in. It does not
// change what they entered. record are the fields as the newest record has them.
func (f *typedForm) meanwhile(ctx context.Context, record func() []plainField) h.Node {
	lost, moved := f.lost(ctx), f.movedOn()
	var out []h.Item
	if len(moved) > 0 {
		var facts []widgets.Description
		for _, field := range record() {
			if slices.Contains(moved, field.Name) {
				facts = append(facts, widgets.Description{Term: field.Label, Content: func(ctx context.Context) h.Node { return reading(ctx, field) }})
			}
		}
		out = append(out, Notice(ctx, widgets.AlertOpts{Common: kit.Common{ID: "meanwhile"}, Tone: widgets.ToneInfo, Live: true, Title: kit.Msg("web.editor.meanwhile"), Text: kit.Msg("web.editor.meanwhile.stays")}),
			widgets.Descriptions(ctx, widgets.DescriptionsOpts{Items: facts, Inline: true}))
	}
	for _, one := range lost {
		out = append(out, Notice(ctx, widgets.AlertOpts{Tone: widgets.ToneWarning, Live: true, Text: kit.Msg("web.editor.lost", i18n.Str("choice", one.choice), i18n.Str("field", one.field))}))
	}
	if len(out) == 0 {
		return h.Fragment()
	}
	return h.Div(out...)
}

// textsOf are the values of fields by their names.
func textsOf(fields []plainField) map[string]string {
	out := make(map[string]string, len(fields))
	for _, field := range fields {
		if field.Binding.Value != nil {
			out[field.Name] = field.Binding.Value.Peek()
		}
	}
	return out
}

// foldIn keeps a heading open that somebody opened.
func foldIn(ctx context.Context, name string, open *rx.Signal[bool]) {
	was := Remembered(ctx, name, func() *rx.Signal[bool] { return rx.New(false) })
	if was.Peek() {
		open.Set(true)
	}
	rx.WatchSync(ctx, func(t *rx.Track) { was.Set(open.Get(t)) })
}
