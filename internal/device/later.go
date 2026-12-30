// SPDX-License-Identifier: MIT

package device

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// Later is a device for those who are made before it, such as sync and the routines, and use it afterwards.
// It has everything that they ask a device for. What is missing here is missing in the app without a word,
// because sync asks for the copies that it keeps through interfaces that a device may or may not have.
type Later struct{ Of **Device }

func (l Later) KeepCopy(ctx context.Context, why settings.CopyWhy) (settings.Copy, error) {
	return (*l.Of).KeepCopy(ctx, why)
}

func (l Later) RemoveCopy(ctx context.Context, copyID string) error {
	return (*l.Of).RemoveCopy(ctx, copyID)
}

func (l Later) KeepSample(ctx context.Context, sampleJSON []byte) error {
	return (*l.Of).KeepSample(ctx, sampleJSON)
}

func (l Later) KeepSyncCopies(ctx context.Context, localJSON, serverJSON []byte) error {
	return (*l.Of).KeepSyncCopies(ctx, localJSON, serverJSON)
}

func (l Later) KeepSyncConflictCopies(ctx context.Context, conflictID string, localJSON, serverJSON []byte) error {
	return (*l.Of).KeepSyncConflictCopies(ctx, conflictID, localJSON, serverJSON)
}

func (l Later) KeepDailySyncCopy(ctx context.Context, localJSON []byte) error {
	return (*l.Of).KeepDailySyncCopy(ctx, localJSON)
}

func (l Later) KeepReplacedSyncCopy(ctx context.Context, localJSON []byte, count int) error {
	return (*l.Of).KeepReplacedSyncCopy(ctx, localJSON, count)
}

func (l Later) ExportForSync(expectedBookID string) ([]byte, error) {
	return (*l.Of).ExportForSync(expectedBookID)
}

func (l Later) ApplySyncAt(ctx context.Context, expectedBookID string, checkWaiting func() bool, apply func(base uint64) (uint64, error)) error {
	return (*l.Of).ApplySyncAt(ctx, expectedBookID, checkWaiting, apply)
}

func (l Later) ApplySyncSnapshotAt(ctx context.Context, expectedBookID string, checkWaiting func() bool, snapshotJSON []byte, with map[string]string, apply func(base uint64) (uint64, error)) (int, error) {
	return (*l.Of).ApplySyncSnapshotAt(ctx, expectedBookID, checkWaiting, snapshotJSON, with, apply)
}
