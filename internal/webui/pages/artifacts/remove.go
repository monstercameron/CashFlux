// SPDX-License-Identifier: MIT

package artifacts

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// remove deletes a file that nothing uses at once, because Undo brings it back. For any other file it
// opens the drawer that names the places first.
func (f *files) remove(ctx context.Context, fileID string, unused bool) func() {
	if !unused {
		return f.goTo(removeKey, fileID)
	}
	return func() { f.change.Run(f.removal(ctx, []string{fileID})) }
}

// removal deletes files that nothing uses.
func (f *files) removal(ctx context.Context, ids []string) design.RunOpts {
	return design.RunOpts{
		Do:   func(ctx context.Context) (kernel.Receipt, error) { return f.area.Remove(ctx, ids) },
		Done: deleted(ctx, len(ids)),
		Then: func(kernel.Receipt) {
			if f.drawerKey(rx.Untracked()) != "" {
				f.leave()
			}
		},
	}
}

func deleted(ctx context.Context, count int) kit.Text {
	return kit.Lit(i18n.Plural(ctx, "web.artifacts.did.deleted", float64(count), design.Count("count", count)))
}

// removeForm names every place that uses a file, and deletes it together with them. When a page, a tile
// or an import needs the file, or something the member may not see, it says so instead.
func (f *files) removeForm(ctx context.Context, close func()) h.Node {
	now := func(t *rx.Track) artifacts.File { at, _ := f.open.Get(t); return at.file }
	may := func(t *rx.Track) bool { return now(t).CanRemove || now(t).CanRemoveUsed }
	return h.Div(ds.ColStack,
		h.P(ds.Prose, h.Text(func(t *rx.Track) string { return beforeRemoval(ctx, now(t)) })),
		h.If(func(t *rx.Track) bool { return len(now(t).Uses) > 0 }, func(ctx context.Context) h.Node {
			return design.Rows(ctx, design.RowsOpts{Plain: true, Label: kit.Msg("web.artifacts.uses"), Rows: func(t *rx.Track) []design.Row {
				return f.useRows(ctx, now(t), false)
			}})
		}),
		h.Div(ds.RowWrap,
			h.If(may, func(ctx context.Context) h.Node {
				return design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "remove"}, Label: kit.Msg("web.artifacts.remove.do"), OnClick: func() {
					f.change.Run(f.removalOf(ctx, now(rx.Untracked())))
				}})
			}),
			design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "keep"}, Label: kit.Msg("web.artifacts.remove.keep"), Variant: kit.Outline, OnClick: close})))
}

func beforeRemoval(ctx context.Context, file artifacts.File) string {
	switch {
	case file.CanRemoveUsed:
		return i18n.Plural(ctx, "web.artifacts.remove.used", float64(len(file.Uses)), design.Count("count", len(file.Uses)))
	case file.CanRemove:
		return i18n.T(ctx, "web.artifacts.remove.unused")
	case file.HiddenUses > 0:
		return i18n.T(ctx, "web.artifacts.uses.hidden")
	}
	return i18n.T(ctx, "web.artifacts.remove.needed")
}

// removalOf deletes a file with the uses that the person has just read. When there is another one by now,
// the list shows it and the person decides again.
func (f *files) removalOf(ctx context.Context, file artifacts.File) design.RunOpts {
	o := f.removal(ctx, []string{file.ID})
	if file.CanRemoveUsed {
		known := make([]artifacts.Target, len(file.Uses))
		for i, use := range file.Uses {
			known[i] = use.Target
		}
		o.Do = func(ctx context.Context) (kernel.Receipt, error) { return f.area.RemoveUsed(ctx, file.ID, known) }
		o.Conflict = f.open.Reload
	}
	return o
}
