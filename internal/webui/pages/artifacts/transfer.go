// SPDX-License-Identifier: MIT

package artifacts

import (
	"context"
	"errors"
	"net/url"
	"slices"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func upload(file design.PickedFile) artifacts.Upload {
	return artifacts.Upload{Name: file.Name, MIME: file.MIME, Data: file.Data}
}

// addForm takes any number of files. Saying what one is for leads to the list afterwards, where the
// others wait at the top with the same button.
func (f *files) addForm(ctx context.Context, close func()) h.Node {
	return h.Div(ds.ColStack,
		h.P(ds.Prose, kit.Msg("web.artifacts.new.text", i18n.Int("limit", artifacts.MaxBytes/1_000_000)).Node(ctx)),
		design.PickFiles(ctx, f.adding("web.artifacts.new.drop")),
		design.Button(ctx, kit.ButtonOpts{Label: kit.Msg("web.artifacts.new.done"), Variant: kit.Secondary, OnClick: close}))
}

// adding is how files are added, in the drawer and by dropping them anywhere on the page.
func (f *files) adding(label string) design.PickFilesOpts {
	return design.PickFilesOpts{
		Label: kit.Msg(label), Multiple: true, Done: kit.Msg("web.artifacts.did.added"),
		Add: func(ctx context.Context, id string, file design.PickedFile) (kernel.Receipt, error) {
			return f.area.Add(ctx, artifacts.Draft{FileID: id, Upload: upload(file)})
		},
		Line: func(id string) *widgets.Action {
			return &widgets.Action{ID: "for", Label: kit.Msg("web.artifacts.new.for"), Variant: kit.Ghost, OnClick: func() {
				f.rc.Navigate("/artifacts?"+attachKey+"="+url.QueryEscape(id), router.WithScroll(false))
			}}
		},
	}
}

func (f *files) restoreForm(ctx context.Context, close func()) h.Node {
	fileID := f.open.Peek().id
	toasts := design.Use(ctx).Toasts
	return h.Div(ds.ColStack,
		h.P(ds.Prose, kit.Msg("web.artifacts.restore.text").Node(ctx)),
		design.PickFiles(ctx, design.PickFilesOpts{
			Label: kit.Msg("web.artifacts.restore.drop"), Largest: artifacts.MaxAgain, Done: kit.Msg("web.artifacts.did.restored"),
			Add: func(ctx context.Context, _ string, file design.PickedFile) (kernel.Receipt, error) {
				receipt, err := f.area.Restore(ctx, fileID, upload(file))
				if err == nil {
					// When the contents are the same as before, no record changes and nothing else says that
					// the file is back.
					if !receipt.Changed() {
						toasts.Show(widgets.Toast{ID: "outcome", Tone: widgets.ToneSuccess, Text: kit.Msg("web.artifacts.did.restored")})
					}
					f.page.Reload()
					f.open.Reload()
					close()
				}
				return receipt, err
			},
		}))
}

// contents reads a file to show or to download it.
func (f *files) contents(ctx context.Context, fileID string) (design.PickedFile, error) {
	found, err := f.area.Contents(ctx, fileID)
	if err != nil {
		var inv *kernel.InvalidError
		if errors.As(err, &inv) && slices.ContainsFunc(inv.Problems, func(p kernel.Problem) bool { return p.Code == artifacts.ProblemDamaged }) {
			f.checked.Update(func(n int) int { return n + 1 })
		}
	}
	return design.PickedFile{Name: found.Name, MIME: found.MIME, Data: found.Data}, err
}

// download hands files to the browser, one after the other, and stops at the first that fails.
func (f *files) download(ctx context.Context, fileIDs ...string) error {
	for _, id := range fileIDs {
		file, err := f.contents(ctx, id)
		if err == nil {
			err = design.DownloadFile(ctx, file)
		}
		if err != nil {
			return errorText(design.Use(ctx).Problem(err))
		}
	}
	return nil
}

// startDownload is download for a button. What goes wrong is said in a message.
func (f *files) startDownload(ctx context.Context, fileID string) func() {
	return func() {
		app.Go(ctx, func(ctx context.Context) {
			if err := f.download(ctx, fileID); err != nil {
				design.Use(ctx).Toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: kit.Lit(err.Error()), Duration: -1})
			}
		})
	}
}

// errorText is an error that is worded for people already.
type errorText string

func (e errorText) Error() string { return string(e) }
