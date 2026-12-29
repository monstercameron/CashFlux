// SPDX-License-Identifier: MIT

package design

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/device"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// maxPicked is the size of the largest file PickFiles reads when nobody says another. Its contents
// have to fit into memory more than once.
const maxPicked = 20_000_000

// PickFilesOpts parameterises PickFiles.
type PickFilesOpts struct {
	Label  kit.Text // the heading of the place to drop files on
	Accept string   // for example "image/*,.pdf"; empty takes every file
	// Multiple takes several files at once.
	Multiple bool
	// Largest is the size of the largest file in bytes. Zero means 20 MB.
	Largest int64
	// Add keeps one file. The id is a new one from kernel.NewID, and "Try again" passes it again.
	Add func(ctx context.Context, id string, file PickedFile) (kernel.Receipt, error)
	// Done is the message with Undo for each file. Leave it out when the line of the file is enough.
	Done kit.Text
	// Line is what can be done with a file once it is there, such as "Attach". Nil, or a nil action,
	// shows no button.
	Line func(id string) *widgets.Action
}

// pickedState says how far a file is.
type pickedState int

const (
	pickedWaiting pickedState = iota
	pickedAdded
	pickedFailed
)

// picked is a chosen file. It is read when its turn comes, so that memory holds one at a time.
type picked struct {
	id      string
	file    device.File
	state   pickedState
	problem string
	// final says that trying again is of no use.
	final bool
}

// filePicker is what PickFiles keeps while it is on the page.
type filePicker struct {
	PickFilesOpts
	ctx   context.Context
	run   *Command
	files *rx.Signal[[]picked]
	// brief leaves out the files that are added, and lets people take away those that were refused.
	brief bool
}

func newFilePicker(ctx context.Context, o PickFilesOpts) *filePicker {
	return &filePicker{PickFilesOpts: o, ctx: ctx, run: NewCommand(ctx), files: rx.NewEqual([]picked(nil), func(_, _ []picked) bool { return false })}
}

// PickFiles takes files by dropping, choosing or taking a photo, and adds them one after the other.
// Each has a line that says how it went. One that fails stays there with the reason and "Try
// again", and the others go on.
func PickFiles(ctx context.Context, o PickFilesOpts) h.Node {
	p := newFilePicker(ctx, o)
	touch := observers.MatchMedia(ctx, ds.Coarse)
	photos := o.Accept == "" || strings.Contains(o.Accept, "image")
	return h.Div(ds.ColStack, onScreen(),
		p.zone(ctx),
		h.If(func(t *rx.Track) bool { return photos && touch(t) }, p.camera),
		h.If(func(t *rx.Track) bool { return len(p.files.Get(t)) > 0 }, func(ctx context.Context) h.Node {
			return Rows(ctx, RowsOpts{Plain: true, Label: o.Label, Rows: p.rows})
		}))
}

// dropFocus draws the ring of the focus inside the place to drop files on. It is as wide as what it stands
// in, and the edge of a drawer cuts off a ring around it.
var dropFocus = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("--fw-focus-offset: calc(-1 * var(--fw-space-2xs))"))
}}

func (p *filePicker) zone(ctx context.Context) h.Node {
	reset, prompt := rx.New(uint64(0)), kit.Msg("web.file.drop")
	if p.Multiple {
		prompt = kit.Text{} // that of the library speaks of several files
	}
	return widgets.FileDrop(ctx, widgets.FileDropOpts{
		Common: kit.Common{Attrs: []h.Item{dropFocus.Sheet()}}, Prompt: prompt,
		Title: p.Label, Accept: p.Accept, Multiple: p.Multiple, Compact: true, Reset: reset, OnFiles: p.take(ctx, reset),
	})
}

func (p *filePicker) camera(ctx context.Context) h.Node {
	reset := rx.New(uint64(0))
	return kit.FileField(ctx, kit.FileFieldOpts{
		Common: kit.Common{AriaLabel: kit.Msg("web.file.photo")}, Prompt: kit.Msg("web.file.photo"),
		Accept: "image/*", Capture: "environment", Reset: reset, OnFiles: p.take(ctx, reset),
	})
}

// take adds files and empties the field again, so that the same file can be chosen once more.
func (p *filePicker) take(ctx context.Context, reset *rx.Signal[uint64]) func([]device.File) {
	return func(files []device.File) {
		if len(files) == 0 {
			return
		}
		p.add(files)
		rx.AfterCommit(ctx, func() { reset.Update(func(n uint64) uint64 { return n + 1 }) })
	}
}

// add adds files one after the other. All lines are there before the first file is read, so that none
// misses how a file went.
func (p *filePicker) add(files []device.File) {
	lines := make([]picked, len(files))
	for i, file := range files {
		lines[i] = picked{id: kernel.NewID(), file: file}
		if !accepts(p.Accept, file) {
			lines[i].state, lines[i].problem, lines[i].final = pickedFailed, i18n.T(p.ctx, "web.file.kind"), true
		}
	}
	p.files.Update(func(all []picked) []picked { return append(slices.Clone(all), lines...) })
	for _, line := range lines {
		if !line.final {
			p.queue(line)
		}
	}
}

func (p *filePicker) queue(line picked) {
	p.run.Queue(RunOpts{Done: p.Done, Do: func(ctx context.Context) (kernel.Receipt, error) {
		receipt, problem := p.keep(ctx, line)
		if problem != "" {
			p.mark(line.id, pickedFailed, problem) // its line says so, and the next file goes on
			return kernel.Receipt{}, nil
		}
		p.mark(line.id, pickedAdded, "")
		return receipt, nil
	}})
}

// keep reads a file and hands it over, and returns why that did not work. One that is too large is
// not read at all.
func (p *filePicker) keep(ctx context.Context, line picked) (kernel.Receipt, string) {
	if largest := cmp.Or(p.Largest, maxPicked); line.file.Size > largest {
		return kernel.Receipt{}, i18n.T(p.ctx, "web.file.large", i18n.Str("limit", Bytes(p.ctx, largest)))
	}
	data, err := line.file.Bytes(ctx)
	if err != nil {
		return kernel.Receipt{}, p.run.runtime.Problem(err)
	}
	receipt, err := p.Add(ctx, line.id, PickedFile{Name: line.file.Name, MIME: line.file.Type, Data: data})
	if err != nil {
		return kernel.Receipt{}, p.run.runtime.Problem(err)
	}
	return receipt, ""
}

func (p *filePicker) mark(id string, state pickedState, problem string) {
	p.files.Update(func(all []picked) []picked {
		all = slices.Clone(all)
		if p.brief && state == pickedAdded {
			return slices.DeleteFunc(all, func(file picked) bool { return file.id == id })
		}
		for i := range all {
			if all[i].id == id {
				all[i].state, all[i].problem = state, problem
			}
		}
		return all
	})
}

func (p *filePicker) rows(t *rx.Track) []Row {
	files := p.files.Get(t)
	rows := make([]Row, len(files))
	for i, file := range files {
		row := Row{ID: file.id, Title: file.file.Name, Note: i18n.T(p.ctx, "web.file.waiting")}
		switch file.state {
		case pickedAdded:
			row.Note = i18n.T(p.ctx, "web.file.added")
			if p.Line != nil {
				if action := p.Line(file.id); action != nil {
					row.Actions = []widgets.Action{*action}
				}
			}
		case pickedFailed:
			row.Note, row.NoteTone = file.problem, Bad
			if !file.final {
				row.Actions = append(row.Actions, widgets.Action{ID: "again", Label: kit.Msg("web.load.retry"), Variant: kit.Ghost, OnClick: func() {
					p.mark(file.id, pickedWaiting, "")
					p.queue(file)
				}})
			}
			if p.brief {
				row.Actions = append(row.Actions, p.dismiss(file.id))
			}
		}
		rows[i] = row
	}
	return rows
}
