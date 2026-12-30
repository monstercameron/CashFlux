// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// Receipts keeps and reads the files of transactions, which belong to the area of files. Without
// them, the page names the receipts that are there, and takes no new ones.
type Receipts struct {
	// Keep adds a new file and puts it with a transaction. It is safe to repeat with the same id.
	Keep func(ctx context.Context, fileID, transactionID string, file design.PickedFile) (kernel.Receipt, error)
	// Load reads a file to show it.
	Load func(ctx context.Context, fileID string) (design.PickedFile, error)
}

// receipts are the files of a transaction, pictures in view, and the place to add one. It takes one
// at a time: the section is drawn anew when a file has arrived.
func (p *ledger) receipts(ctx context.Context, d transactions.Details) h.Node {
	rows := make([]design.Row, len(d.Receipts))
	parts := []h.Item{ds.ColStack}
	for i, receipt := range d.Receipts {
		rows[i] = design.Row{ID: receipt.FileID, Title: receipt.Name, Href: "/artifacts?open=" + url.QueryEscape(receipt.FileID)}
		if d.CanEdit {
			rows[i].Actions = []widgets.Action{{ID: "off", Label: kit.Msg("web.transactions.receipt.off"), Variant: kit.Ghost, OnClick: func() {
				p.run(ctx, "web.transactions.did.off", func(ctx context.Context) (kernel.Receipt, error) {
					return p.area.TakeOffReceipt(ctx, d.ID, receipt.FileID)
				})
			}}}
		}
	}
	if len(rows) > 0 {
		parts = append(parts, plainRows(ctx, "sec.receipts", rows))
	}
	for _, receipt := range d.Receipts {
		if p.files.Load != nil && strings.HasPrefix(receipt.MIME, "image/") {
			parts = append(parts, design.FileView(ctx, design.FileViewOpts{ID: receipt.FileID, Name: kit.Lit(receipt.Name), Load: p.files.Load}))
		}
	}
	if p.takesReceipts(d) {
		opts := design.PickFilesOpts{
			Label: kit.Msg("web.transactions.receipt.add"), Accept: "image/*,.pdf", Done: kit.Msg("web.transactions.did.receipt"),
			Add: func(ctx context.Context, id string, file design.PickedFile) (kernel.Receipt, error) {
				return p.files.Keep(ctx, id, d.ID, file)
			},
		}
		if len(d.Receipts) == 0 {
			// Return the screen-only picker directly so print hides the empty Receipts section heading too.
			return design.PickFilesQuiet(ctx, opts)
		}
		parts = append(parts, design.PickFiles(ctx, opts))
	}
	return h.Div(parts...)
}

func (p *ledger) takesReceipts(d transactions.Details) bool { return d.CanEdit && p.files.Keep != nil }
