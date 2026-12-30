// SPDX-License-Identifier: MIT

package reports

import (
	"context"
	"maps"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// openFiles is the drawer with the tables to download.
const openFiles = "files"

// columnPrefix is that of the names of columns and kinds of line in a file.
const columnPrefix = "web.reports.column."

// download hands a table to the browser. The kernel works out its figures from the same view as
// those of the page.
func download(ctx context.Context, run *design.Command, area reports.API, view reports.View, request reports.FileRequest) {
	request.Headings = map[string]string{}
	for key := range maps.Keys(copyFiles) {
		if code, isColumn := strings.CutPrefix(key, columnPrefix); isColumn {
			request.Headings[code] = i18n.T(ctx, key)
		}
	}
	run.Run(design.RunOpts{Final: true, Done: kit.Msg("web.reports.file.done"), Do: func(ctx context.Context) (kernel.Receipt, error) {
		file, err := area.File(ctx, view, request)
		if err == nil {
			err = design.DownloadFile(ctx, design.PickedFile(file))
		}
		return kernel.Receipt{}, err
	}})
}

// files lists the tables of the time and the filters shown.
func (r *report) files(ctx context.Context, page rx.Getter[reports.Page]) h.Node {
	days := kit.Fn(func(t *rx.Track) string {
		return i18n.T(ctx, "web.reports.file.covers", i18n.Str("when", when(ctx, page(t))))
	})
	tongue := design.Tongue(ctx)
	return h.Fragment(
		h.P(ds.Muted, days.Node(ctx)),
		design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.reports.files"), Plain: true, Rows: func(t *rx.Track) []design.Row {
			tongue(t)
			var rows []design.Row
			for _, kind := range []reports.FileKind{reports.MonthsFile, reports.CategoriesFile, reports.ShopsFile, reports.MembersFile, reports.IncomeFile, reports.PaymentsFile} {
				title := i18n.T(ctx, "web.reports.file."+string(kind))
				rows = append(rows, design.Row{
					ID: string(kind), Title: title, Detail: i18n.T(ctx, "web.reports.file."+string(kind)+".has"),
					Actions: []widgets.Action{{ID: "download", Label: kit.Msg("web.reports.download"), OnClick: func() {
						download(ctx, r.change, r.area, r.asked(rx.Untracked()).view(), reports.FileRequest{Kind: kind})
					}}},
					ActionLabels: []kit.Text{kit.Msg("web.reports.downloadOf", design.Named("name", title))},
				})
			}
			return rows
		}}))
}
