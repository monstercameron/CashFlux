// SPDX-License-Identifier: MIT

package artifacts

import (
	"context"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// openLeftovers is what the address has in place of a file while the drawer with leftovers is open.
const openLeftovers = "leftovers"

// leftovers lists stored contents that belong to nothing. They are looked for when somebody opens the
// drawer, because that reads everything on the device.
func (f *files) leftovers(ctx context.Context) h.Node {
	found := design.Read(ctx, f.area.Stray)
	doomed, asking, box := rx.NewEqual([]artifacts.Stray(nil), slices.Equal), rx.New(false), &h.ElRef{}
	wasOpen := false
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := asking.Get(t)
		if wasOpen && !now {
			rx.After(ctx, 0, func() { focusDrawerBody(box) })
		}
		wasOpen = now
	})
	remove := func(files ...artifacts.Stray) func() {
		return func() {
			doomed.Set(files)
			asking.Set(true)
		}
	}
	return h.Fragment(
		h.Span(h.Attr("hidden", ""), h.Ref(box)),
		design.Load(ctx, design.LoadOpts[[]artifacts.Stray]{
			Data: found, Lines: 4,
			Empty: func(all []artifacts.Stray) bool { return len(all) == 0 },
			EmptyView: &widgets.EmptyOpts{
				Compact: true, HeadingLevel: 3, Title: kit.Msg("web.artifacts.leftover.none"), Text: kit.Msg("web.artifacts.leftover.none.text"),
			},
			View: func(ctx context.Context, all rx.Getter[[]artifacts.Stray]) h.Node {
				return h.Div(ds.ColStack,
					h.P(ds.Prose, h.Text(func(t *rx.Track) string { return leftover(ctx, "web.artifacts.leftover.count", all(t)) })),
					h.P(ds.Prose, kit.Msg("web.artifacts.leftover.text").Node(ctx)),
					design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.artifacts.leftover"), Plain: true, Rows: func(t *rx.Track) []design.Row {
						rows := make([]design.Row, len(all(t)))
						for i, file := range all(t) {
							rows[i] = f.leftoverRow(ctx, t, file, remove(file))
						}
						return rows
					}}),
					h.If(func(t *rx.Track) bool { return len(all(t)) > 1 }, func(ctx context.Context) h.Node {
						return h.Div(design.Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.artifacts.leftover.all"), Variant: kit.Outline,
							OnClick: func() { remove(all(rx.Untracked())...)() }}))
					}))
			},
		}),
		design.ConfirmName(ctx, design.ConfirmNameOpts{
			Open: asking, Name: rx.Const(""), Button: kit.Msg("web.artifacts.delete"),
			Title: kit.Fn(func(t *rx.Track) string { return leftover(ctx, "web.artifacts.leftover.ask", doomed.Get(t)) }),
			Text:  kit.Msg("web.artifacts.leftover.ask.text"),
			Do: func() {
				files := doomed.Peek()
				asking.Set(false)
				f.change.Run(design.RunOpts{
					Final: true, Done: kit.Lit(i18n.Plural(ctx, "web.artifacts.did.deleted", float64(len(files)), design.Count("count", len(files)))),
					Do: func(ctx context.Context) (kernel.Receipt, error) {
						return kernel.Receipt{}, f.area.DropStray(ctx, files)
					},
					Then: func(kernel.Receipt) {
						found.Reload()
						f.page.Reload() // there is more room now
					},
					Conflict: found.Reload,
				})
			},
		}),
	)
}

// focusDrawerBody returns focus to the open drawer when a confirmation dialog closes while the
// drawer stays open.
func focusDrawerBody(anchor *h.ElRef) {
	if anchor == nil || !anchor.IsConnected() {
		return
	}
	drawer := anchor.Closest(`[role="dialog"]`)
	if drawer == nil || !drawer.IsConnected() {
		return
	}
	if root := anchor.Closest("body"); root != nil && root.IsConnected() {
		if active := root.Find(":focus"); active != nil && active.IsConnected() && active.Closest(`[role="dialog"]`) == drawer {
			return
		}
	}
	for _, sel := range []string{`button`, `a[href]`, `h2`, `h1`} {
		if target := drawer.Find(sel); target != nil && target.IsConnected() {
			target.Focus()
			return
		}
	}
}

// leftover words how many files there are and how much room they take up.
func leftover(ctx context.Context, key string, files []artifacts.Stray) string {
	bytes := int64(0)
	for _, file := range files {
		bytes += file.Bytes
	}
	return i18n.Plural(ctx, key, float64(len(files)), design.Count("count", len(files)), i18n.Str("size", design.Bytes(ctx, bytes)))
}

func (f *files) leftoverRow(ctx context.Context, t *rx.Track, file artifacts.Stray, remove func()) design.Row {
	page, _ := f.page.Get(t)
	row := design.Row{ID: file.ID, Title: i18n.T(ctx, "web.artifacts.leftover.unknown"), Reading: design.Bytes(ctx, file.Bytes)}
	if file.Kind != "" {
		row.Title = i18n.T(ctx, "web.artifacts.kind."+string(file.Kind))
	}
	row.Detail = i18n.T(ctx, "web.artifacts.leftover.earlier")
	if !file.Stored.IsZero() {
		row.Detail = i18n.T(ctx, "web.artifacts.leftover.stored", i18n.Str("day", design.Day(ctx, file.Stored, page.Today)))
	}
	if file.State == artifacts.Damaged {
		row.Note, row.NoteTone = i18n.T(ctx, "web.artifacts.damaged"), design.Bad
	} else {
		row.Actions = append(row.Actions, widgets.Action{ID: "download", Label: kit.Msg("web.artifacts.download"), OnClick: f.saveLeftover(ctx, file.ID)})
		row.ActionLabels = append(row.ActionLabels, kit.Msg("web.artifacts.download.of", i18n.Str("name", row.Title)))
	}
	row.Actions = append(row.Actions, widgets.Action{ID: "delete", Label: kit.Msg("web.artifacts.delete"), OnClick: remove})
	row.ActionLabels = append(row.ActionLabels, kit.Msg("web.artifacts.delete.of", i18n.Str("name", row.Title)))
	return row
}

func (f *files) saveLeftover(ctx context.Context, fileID string) func() {
	return func() {
		app.Go(ctx, func(ctx context.Context) {
			found, err := f.area.StrayContents(ctx, fileID)
			if err == nil {
				err = design.DownloadFile(ctx, design.PickedFile{Name: found.Name, MIME: found.MIME, Data: found.Data})
			}
			if err != nil {
				runtime := design.Use(ctx)
				runtime.Toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: kit.Lit(runtime.Problem(err)), Duration: -1})
			}
		})
	}
}
