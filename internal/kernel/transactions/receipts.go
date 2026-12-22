// SPDX-License-Identifier: MIT

package transactions

import (
	"cmp"
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
)

func (s service) AttachReceipt(ctx context.Context, transactionID string, receipt Receipt) (kernel.Receipt, error) {
	return s.receipts(ctx, "attachReceipt", transactionID, func(tx *kernel.Tx, kept []domain.AttachmentRef) ([]domain.AttachmentRef, error) {
		file, err := kernel.Require(tx, kernel.Artifacts, receipt.FileID)
		if err != nil || slices.ContainsFunc(kept, func(a domain.AttachmentRef) bool { return a.ArtifactID == file.ID }) {
			return kept, err
		}
		return append(kept, domain.AttachmentRef{ArtifactID: file.ID, Name: cmp.Or(receipt.Name, file.Name), Kind: file.Kind, MIME: cmp.Or(receipt.MIME, file.MIME)}), nil
	})
}

func (s service) TakeOffReceipt(ctx context.Context, transactionID, fileID string) (kernel.Receipt, error) {
	return s.receipts(ctx, "takeOffReceipt", transactionID, func(_ *kernel.Tx, kept []domain.AttachmentRef) ([]domain.AttachmentRef, error) {
		return slices.DeleteFunc(kept, func(a domain.AttachmentRef) bool { return a.ArtifactID == fileID }), nil
	})
}

func (s service) receipts(ctx context.Context, name, transactionID string, change func(*kernel.Tx, []domain.AttachmentRef) ([]domain.AttachmentRef, error)) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "transactions." + name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		t, err := kernel.Require(tx, kernel.Transactions, transactionID)
		if err != nil {
			return err
		}
		if t.Attachments, err = change(tx, slices.Clone(t.Attachments)); err != nil {
			return err
		}
		if len(t.Attachments) == 0 {
			t.Attachments = nil
		}
		return kernel.Put(tx, kernel.Transactions, t)
	}})
}
