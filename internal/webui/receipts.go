// SPDX-License-Identifier: MIT

package webui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	kerneltransactions "github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
)

// transactionsPage gives Transactions the household's files, for the receipts of a payment, and Home,
// for its saved views. Without one of them the page does not offer what needs it.
func transactionsPage(host *apphost.Host) func(kerneltransactions.API) router.PageFunc {
	return func(area kerneltransactions.API) router.PageFunc {
		return transactions.New(area, receipts(host.Artifacts), host.Dashboard)
	}
}

// receipts keeps a receipt with the files and then puts it with its transaction. Both do nothing the
// second time, so trying again after a failure goes on where it stopped. The receipt that comes back
// is that of the second step: Undo takes the file off the transaction, and it stays in Files.
func receipts(files artifacts.API) transactions.Receipts {
	if files == nil {
		return transactions.Receipts{}
	}
	return transactions.Receipts{
		Keep: func(ctx context.Context, fileID, transactionID string, file design.PickedFile) (kernel.Receipt, error) {
			draft := artifacts.Draft{FileID: fileID, Upload: artifacts.Upload{Name: file.Name, MIME: file.MIME, Data: file.Data}}
			if receipt, err := files.Add(ctx, draft); err != nil {
				return receipt, err
			}
			return files.Attach(ctx, fileID, artifacts.Target{Kind: artifacts.ForTransaction, RecordID: transactionID})
		},
		Load: func(ctx context.Context, fileID string) (design.PickedFile, error) {
			found, err := files.Contents(ctx, fileID)
			return design.PickedFile{Name: found.Name, MIME: found.MIME, Data: found.Data}, err
		},
	}
}
