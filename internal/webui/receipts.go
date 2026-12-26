// SPDX-License-Identifier: MIT

package webui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	kerneltransactions "github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/pages/documents"
	"github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
)

// transactionsPage gives Transactions the household's files (for receipts), Home (for saved views),
// and the in-place statement import drawer (for Import statement / Import a file without navigating
// to /documents).
func transactionsPage(host *apphost.Host) func(kerneltransactions.API) router.PageFunc {
	docs := host.Documents
	if docs == nil && host.Transactions == nil && documentsExample != nil {
		docs = documentsExample()
	}
	var importer transactions.Importer
	if docs != nil {
		importer = func(ctx context.Context, smart bool, accountID string, onImported, close func()) h.Node {
			return documents.ImportDrawer(ctx, docs, documents.ImportDrawerOpts{
				Smart: smart, AccountID: accountID, OnImported: onImported, Close: close,
			})
		}
	}
	return func(area kerneltransactions.API) router.PageFunc {
		return transactions.WithImporter(area, receipts(host.Artifacts), host.Dashboard, importer)
	}
}

// receipts keeps a receipt with the files and puts it with its transaction, in one command. Doing it
// again changes nothing, so it can be tried again after a failure.
func receipts(files artifacts.API) transactions.Receipts {
	if files == nil {
		return transactions.Receipts{}
	}
	return transactions.Receipts{
		Keep: func(ctx context.Context, fileID, transactionID string, file design.PickedFile) (kernel.Receipt, error) {
			return files.Add(ctx, artifacts.Draft{
				FileID: fileID, Upload: artifacts.Upload{Name: file.Name, MIME: file.MIME, Data: file.Data},
				For: artifacts.Target{Kind: artifacts.ForTransaction, RecordID: transactionID},
			})
		},
		Load: func(ctx context.Context, fileID string) (design.PickedFile, error) {
			found, err := files.Contents(ctx, fileID)
			return design.PickedFile{Name: found.Name, MIME: found.MIME, Data: found.Data}, err
		},
	}
}
