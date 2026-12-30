// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"
	"github.com/monstercameron/GoWebFrameWerks/web/device"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// maxFile is far more than a table of holdings needs. The kernel has the exact limit, in lines.
const maxFile = 4_000_000

// importing takes over the holdings of an account from a file: first the file, then what it would
// change. Nothing is saved before the person has seen that.
type importing struct {
	page *page
	form rx.Getter[investments.Form]
	step *rx.Signal[int]
	// file is the file with what the person decided about it. asked counts its changes, for the
	// kernel to be asked again.
	file  *rx.Signal[investments.Import]
	asked *rx.Signal[int]
	seen  *design.Data[investments.ImportPreview]
	saved *rx.Signal[bool]
	do    *design.Command
}

func (p *page) importHoldings(ctx context.Context) h.Node {
	open := p.follow(ctx)
	forms := func(t *rx.Track) investments.Form { return *open(t).form }
	form := forms(rx.Untracked())
	first := investments.Import{ID: kernel.NewID(), Day: form.Today}
	if len(form.Accounts) > 0 {
		first.AccountID = form.Accounts[0].ID
	}
	a := &importing{page: p, form: forms, step: rx.New(0), file: rx.NewEqual(first, nil), asked: rx.New(0), saved: rx.New(false), do: design.NewCommand(ctx)}
	a.seen = design.ReadBy(ctx, a.asked.Get, func(ctx context.Context, asked int) (investments.ImportPreview, error) {
		if asked == 0 {
			return investments.ImportPreview{}, nil
		}
		return p.area.PreviewImport(ctx, a.file.Peek())
	})
	design.GuardDirty(ctx, func(t *rx.Track) bool { return a.step.Get(t) > 0 && !a.saved.Get(t) })
	return design.Stepper(ctx, widgets.StepperOpts{
		Label: kit.Msg("web.investments.import"), Value: a.step, NoActions: true, Steps: []widgets.Step{
			{Title: kit.Msg("web.investments.import.file"), Body: a.choose},
			{Title: kit.Msg("web.investments.import.check"), Body: a.check, Valid: func() bool { return a.asked.Peek() > 0 }},
		},
	})
}

// change keeps a decision and asks what the file would do now.
func (a *importing) change(do func(*investments.Import)) {
	file := a.file.Peek()
	file.Columns, file.LeaveOut, file.GoneIDs = maps.Clone(file.Columns), slices.Clone(file.LeaveOut), slices.Clone(file.GoneIDs)
	do(&file)
	a.file.Set(file)
	a.asked.Set(a.asked.Peek() + 1)
}

// source is the first step as filled in on the form.
type source struct {
	Account string
	Day     time.Time
	Table   string
}

func (a *importing) choose(ctx context.Context) h.Node {
	return design.Anew(ctx, a.form, nil, a.chooseFrom)
}

func (a *importing) chooseFrom(ctx context.Context, form investments.Form) h.Node {
	if len(form.Accounts) == 0 {
		return needsAccount(ctx)
	}
	file := a.file.Peek()
	with := func(s source) investments.Import {
		out := file
		if s.Table != file.Table || s.Account != file.AccountID {
			out.Columns, out.LeaveOut, out.GoneIDs = nil, nil, nil // they were about another table
		}
		out.AccountID, out.Day, out.Table = s.Account, s.Day, s.Table
		return out
	}
	var next investments.Import
	return design.Editor(ctx, design.EditorOpts[source]{
		Initial:   source{file.AccountID, file.Day, file.Table},
		SaveLabel: kit.Msg("web.investments.import.next"), Slow: kit.Msg("web.editor.slow.read"),
		// Nothing is saved here. The kernel only reads the file, and refuses one that is no table.
		Save: func(ctx context.Context, s source) (kernel.Receipt, error) {
			next = with(s)
			_, err := a.page.area.PreviewImport(ctx, next)
			return kernel.Receipt{}, err
		},
		Close:  func() { a.change(func(file *investments.Import) { *file = next }); a.step.Set(1) },
		GiveUp: a.page.close,
		Fields: func(m *validate.TypedForm[source]) []widgets.FormField[source] {
			accounts := make([]kit.Option, len(form.Accounts))
			for i, account := range form.Accounts {
				accounts[i] = kit.Option{Value: account.ID, Label: kit.Lit(account.Name)}
			}
			table := widgets.Field{Name: "table", Label: kit.Msg("web.investments.import.table"), Required: true}
			table.Render = func(ctx context.Context, b widgets.FieldBinding) h.Node { return tableField(ctx, b) }
			return []widgets.FormField[source]{
				design.ChosenInput(m, widgets.Field{Name: "account", Label: kit.Msg("web.investments.form.account"), Required: true},
					func(s source) string { return s.Account }, func(s *source, v string) { s.Account = v }, accounts),
				design.DayInput(m, widgets.Field{Name: "day", Label: kit.Msg("web.investments.prices.day"), Required: true},
					func(s source) time.Time { return s.Day }, func(s *source, v time.Time) { s.Day = v }),
				design.TextInput(m, table, func(s source) string { return s.Table }, func(s *source, v string) { s.Table = v }),
			}
		},
	})
}

// tableField takes a file, or the text of a table. Both end up in the same place to be seen.
func tableField(ctx context.Context, b widgets.FieldBinding) h.Node {
	text, wrong := rx.New(b.Value.Peek()), rx.NewEqual(kit.Text{}, nil)
	rx.WatchSync(ctx, func(t *rx.Track) { text.Set(b.Value.Get(t)) })
	refused := func([]kit.FileRejection) { wrong.Set(kit.Msg("web.investments.import.refused")) }
	return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
		func(ctx context.Context) h.Node {
			return widgets.FileDrop(ctx, widgets.FileDropOpts{
				Common: kit.Common{ID: "import-file", Disabled: b.Disabled}, Compact: true, MaxFiles: 1, MaxFileBytes: maxFile, Accept: ".csv,.tsv,.txt,text/csv,text/plain",
				Title: kit.Msg("web.investments.import.drop"), OnReject: refused,
				OnFiles: func(files []device.File) {
					if len(files) == 0 {
						return
					}
					app.Go(ctx, func(ctx context.Context) {
						data, err := files[0].Bytes(ctx)
						if err != nil {
							refused(nil)
							return
						}
						b.Set(string(data))
					})
				},
			})
		},
		func(ctx context.Context) h.Node {
			return kit.TextField(ctx, kit.TextFieldOpts{
				Common: kit.Common{ID: b.ID, Disabled: b.Disabled, Attrs: []h.Item{h.Ref(b.Ref)}}, Label: kit.Msg("web.investments.import.paste"), Value: text, Multiline: true, Rows: 6, NoSpellcheck: true,
				Invalid: func(t *rx.Track) bool { return !b.Error(t).Zero() || !wrong.Get(t).Zero() },
				Error: kit.Fn(func(t *rx.Track) string {
					if why := b.Error(t); !why.Zero() {
						return why.Getter(ctx)(t)
					}
					return wrong.Get(t).Getter(ctx)(t)
				}),
				OnInput: func(text string) { wrong.Set(kit.Text{}); b.Set(text) },
			})
		},
	}})
}

// check shows what the file would change, and asks where it cannot be sure.
func (a *importing) check(ctx context.Context) h.Node {
	return design.Load(ctx, design.LoadOpts[investments.ImportPreview]{Data: a.seen, Lines: 6, View: func(ctx context.Context, seen rx.Getter[investments.ImportPreview]) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node { return a.columns(ctx, seen) },
			func(ctx context.Context) h.Node {
				return note(func(t *rx.Track) string {
					if p := seen(t); !p.Unsure && p.Count == 0 {
						return i18n.T(ctx, "web.investments.import.nothing")
					}
					return ""
				})
			},
			func(ctx context.Context) h.Node {
				return h.If(func(t *rx.Track) bool { return !seen(t).Unsure }, func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{
						Label: kit.Msg("web.investments.import.check"), Plain: true, Groups: func(t *rx.Track) []design.Group { return a.groups(ctx, seen(t)) },
					})
				})
			},
			func(ctx context.Context) h.Node { return a.buttons(ctx, seen) },
		}})
	}})
}

func (a *importing) buttons(ctx context.Context, seen rx.Getter[investments.ImportPreview]) h.Node {
	return sideBySide(ctx, func(ctx context.Context) h.Node {
		return design.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "import-save", Disabled: func(t *rx.Track) bool { p := seen(t); return p.Unsure || p.Count == 0 }}, Busy: a.do.IsBusy,
			Label:   kit.Fn(func(t *rx.Track) string { return design.Plural(ctx, "web.investments.import.save", seen(t).Count) }),
			OnClick: func() { a.save(ctx, seen(rx.Untracked())) },
		})
	}, func(ctx context.Context) h.Node {
		return design.Button(ctx, kit.ButtonOpts{
			Common: kit.Common{ID: "import-back", Disabled: a.do.IsBusy}, Label: kit.Msg("web.investments.import.back"), Variant: kit.Ghost, OnClick: func() { a.step.Set(0) },
		})
	})
}

// save does what the person has seen, and nothing else: the stamp is that of the preview.
func (a *importing) save(ctx context.Context, seen investments.ImportPreview) {
	file := a.file.Peek()
	file.Stamp = seen.Stamp
	a.do.Run(design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return a.page.area.Import(ctx, file) },
		Done: kit.Lit(design.Plural(ctx, "web.investments.import.saved", seen.Count)),
		Then: func(kernel.Receipt) { a.saved.Set(true); a.page.close() },
	})
}

// columns says how the titles were understood. It opens when the kernel has to be told.
func (a *importing) columns(ctx context.Context, seen rx.Getter[investments.ImportPreview]) h.Node {
	open := rx.New(false)
	rx.WatchSync(ctx, func(t *rx.Track) {
		if seen(t).Unsure {
			open.Set(true)
		}
	})
	uses := make([]kit.Option, 0, len(investments.ColumnUses()))
	for _, use := range investments.ColumnUses() {
		uses = append(uses, kit.Option{Value: string(use), Label: kit.Msg("web.investments.column." + string(use))})
	}
	return h.Fragment(
		note(func(t *rx.Track) string {
			if seen(t).Unsure {
				return i18n.T(ctx, "web.investments.import.unsure")
			}
			return ""
		}),
		kit.Disclosure(ctx, kit.DisclosureOpts{
			Common: kit.Common{ID: "columns"}, Quiet: true, State: open, Summary: kit.Msg("web.investments.import.columns"),
			Body: func(ctx context.Context) h.Node {
				return h.Key(func(t *rx.Track) int { return len(seen(t).Columns) }, func(ctx context.Context, count int) h.Node {
					items := make([]func(context.Context) h.Node, count)
					for i := range items {
						items[i] = func(ctx context.Context) h.Node {
							return a.column(ctx, uses, func(t *rx.Track) investments.Column { return seen(t).Columns[min(i, len(seen(t).Columns)-1)] })
						}
					}
					return widgets.Stack(ctx, widgets.StackOpts{Items: items, Gap: widgets.GapSM})
				})
			},
		}),
	)
}

// column says what one column is, with the first thing in it to go by.
func (a *importing) column(ctx context.Context, uses []kit.Option, now rx.Getter[investments.Column]) h.Node {
	index, chosen := now(rx.Untracked()).Index, rx.New("")
	rx.WatchSync(ctx, func(t *rx.Track) { chosen.Set(string(now(t).Use)) })
	return kit.Select(ctx, kit.SelectOpts{
		Common: kit.Common{ID: "column-" + strconv.Itoa(index), Description: kit.Fn(func(t *rx.Track) string {
			column, key := now(t), "web.investments.import.sample"
			if column.Unsure {
				key = "web.investments.import.which"
			}
			return i18n.T(ctx, key, i18n.Str("sample", column.Sample))
		})},
		Label: kit.Fn(func(t *rx.Track) string { return cmp.Or(now(t).Title, strconv.Itoa(index+1)) }), Value: chosen, Options: uses,
		OnChange: func(use string) {
			a.change(func(file *investments.Import) {
				if file.Columns == nil {
					file.Columns = map[int]investments.ColumnUse{}
				}
				file.Columns[index] = investments.ColumnUse(use)
			})
		},
	})
}
