// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// restBeforeReading is how long typing pauses before the line is read, so that a screen reader
// hears one sentence and not one for every letter.
const restBeforeReading = 200 * time.Millisecond

// QuickAddOpts parameterises QuickAdd.
type QuickAddOpts struct {
	// Label names the field; Placeholder shows what can be typed.
	Label, Placeholder kit.Text
	// Reads says what will be added: "Adds “Call the insurer”, due Friday." It returns nothing when
	// it understood nothing beyond the words. Nil leaves it out.
	Reads func(ctx context.Context, line string) (string, error)
	// Add saves the line, or with asTyped just its words. The id is the same until it succeeds, so
	// that trying again cannot add it twice.
	Add   func(ctx context.Context, id, line string, asTyped bool) (kernel.Receipt, error)
	Added kit.Text
	// Details opens the full form with what was typed. Nil leaves it out.
	Details func(line string)
	// Empty, when set, is shown when submitting an empty line.
	Empty kit.Text
	// Beside is for a field in a drawer that has a main button already.
	Beside bool
}

var quickAddStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--fw-space-xs)"))
}}

// The button stays beside the field when a message appears under it.
var quickAddLineStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: start; gap: var(--fw-space-sm)"))
}}

type quickAdd struct {
	QuickAddOpts
	ctx     context.Context
	runtime *Runtime
	command *Command
	id      string
	line    *rx.Signal[string]
	busy    *rx.Signal[bool]
	wrong   *rx.Signal[string]
	field   *h.ElRef
}

// QuickAdd adds a record from one line of text and says what it understood before it adds. Enter
// adds and leaves the caret there, so that several can follow. The key n leads to the field.
func QuickAdd(ctx context.Context, o QuickAddOpts) h.Node {
	q := &quickAdd{
		QuickAddOpts: o, ctx: ctx, runtime: Use(ctx), command: NewCommand(ctx), id: kernel.NewID(),
		line: rx.New(""), busy: rx.New(false), wrong: rx.New(""), field: &h.ElRef{},
	}
	look := kit.Primary
	if o.Beside {
		look = kit.Secondary
	}
	return h.Form(quickAddStyle.Sheet(), h.Attr("novalidate", ""),
		h.OnSubmit(func(h.Event) { q.add(false) }, h.Prevent()),
		SingleKeyShortcut(ctx, "n", func(h.Event) { q.field.Focus() }, h.SkipEditable()),
		h.Div(quickAddLineStyle.Sheet(),
			kit.TextField(ctx, kit.TextFieldOpts{
				Common: kit.Common{AriaLabel: o.Label, Attrs: []h.Item{h.Ref(q.field)}}, Placeholder: o.Placeholder,
				Value: q.line, Autocomplete: "off", OnInput: func(string) { q.wrong.Set("") },
				Invalid: func(t *rx.Track) bool { return q.wrong.Get(t) != "" }, Error: kit.Fn(q.wrong.Get),
			}),
			Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.add"), Type: kit.TypeSubmit, Busy: q.busy.Get, Variant: look}),
		),
		h.If(func(t *rx.Track) bool { return q.text(t) != "" && (o.Reads != nil || o.Details != nil) }, q.reading),
	)
}

func (q *quickAdd) text(t *rx.Track) string { return strings.TrimSpace(q.line.Get(t)) }

// reading says what the line means, and offers to add just its words or to open the full form.
func (q *quickAdd) reading(ctx context.Context) h.Node {
	meaning := rx.New("")
	if q.Reads != nil {
		rested := rx.New(q.text(rx.Untracked()))
		rest := rx.Debounce(ctx, restBeforeReading, func() { rested.Set(q.text(rx.Untracked())) })
		rx.WatchSync(ctx, func(t *rx.Track) { q.text(t); rest() })
		read := rx.NewResourceSource(ctx, rested.Get, q.Reads, rx.WithKeepPrevious[string]())
		Loading(ctx, read.IsLoading)
		rx.WatchSync(ctx, func(t *rx.Track) {
			// A line that cannot be read is still a line that can be added.
			if text, ok := read.Data(t); ok {
				meaning.Set(text)
			}
		})
	}
	return h.Div(filterRowStyle.Sheet(),
		h.Span(noteStyle.Sheet(), h.Aria("live", "polite"), h.Text(meaning.Get)),
		h.If(func(t *rx.Track) bool { return meaning.Get(t) != "" }, func(ctx context.Context) h.Node {
			return quiet(ctx, "web.add.plain", func() { q.add(true) })
		}),
		h.If(rx.Const(q.Details != nil), func(ctx context.Context) h.Node {
			return quiet(ctx, "web.add.details", func() { q.Details(q.text(rx.Untracked())) })
		}))
}

func quiet(ctx context.Context, label string, press func()) h.Node {
	return Button(ctx, kit.ButtonOpts{Common: kit.Common{Size: kit.SizeSm}, Label: kit.Msg(label), Variant: kit.Ghost, OnClick: press})
}

// add saves the line. What is typed while it saves stays in the field as the start of the next.
func (q *quickAdd) add(asTyped bool) {
	typed, text := q.line.Peek(), q.text(rx.Untracked())
	if text == "" {
		if !q.Empty.Zero() {
			q.wrong.Set(q.Empty.Resolve(q.ctx))
		}
		q.field.Focus()
		return
	}
	if q.busy.Peek() {
		q.field.Focus()
		return
	}
	q.busy.Set(true)
	q.wrong.Set("")
	app.Go(q.runtime.app, func(ctx context.Context) {
		err := q.command.Submit(ctx, RunOpts{
			Do:   func(ctx context.Context) (kernel.Receipt, error) { return q.Add(ctx, q.id, text, asTyped) },
			Done: q.Added,
			Then: func(kernel.Receipt) {
				q.id = kernel.NewID()
				q.line.Set(strings.TrimPrefix(q.line.Peek(), typed))
			},
		})
		q.busy.Set(false)
		if err != nil {
			q.wrong.Set(err.Error())
		}
		q.field.Focus()
	})
}
