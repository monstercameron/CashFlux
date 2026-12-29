// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
)

var (
	// ErrNotYetSealed means that the server still has the household with the passcode of before: there is
	// more in its log than this device has read, or something waits here. Sync, then try again.
	ErrNotYetSealed = errors.New("syncengine: the server's copy could not be sealed anew yet")
	// ErrCannotReseal means that the server is of a version that cannot do it.
	ErrCannotReseal = errors.New("syncengine: this server cannot take a household with another passcode")
)

// Resealer is a Transport to a server that takes a household sealed with another passcode.
type Resealer interface {
	ResealWorkspace(ctx context.Context, req backendrpc.ResealWorkspaceRequest) (backendrpc.ResealWorkspaceResponse, error)
}

// The most that is sealed anew of the log. Older changes are in the copy, and a device that has not read them
// for so long starts from that.
const (
	maxResealChanges = 1000
	maxResealBytes   = 6 << 20
)

// Reseal hands the server everything that it has of the household, sealed with next. label seals the name.
// Afterwards the engine still has its cipher of before, and nothing is written down: the caller gives it the
// new one, also when no answer came and the log turns out to need it. Its next sync then reads the mark.
// formal/sync/Reseal.tla has the sequence.
func (e *Engine) Reseal(ctx context.Context, next Cipher, label []byte) error {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	server, ok := e.transport.(Resealer)
	if !ok {
		return ErrCannotReseal
	}
	cursor, err := e.readToTheEndLocked()
	if err != nil {
		return err
	}
	req := backendrpc.ResealWorkspaceRequest{Workspace: e.cfg.Scope.WorkspaceID, Head: cursor.AppliedSeq, HeadHash: cursor.AppliedHash, Label: label}
	if req.Changes, err = e.resealChangesLocked(ctx, cursor, next); err != nil {
		return err
	}
	household, err := e.local.ExportRedactedJSON()
	if err != nil {
		return fmt.Errorf("export the household: %w", err)
	}
	if household, err = e.householdForOthers(household); err != nil {
		return err
	}
	if req.Snapshot, err = next.Encrypt(ctx, household); err != nil {
		return fmt.Errorf("seal the household: %w", err)
	}
	if req.Mark, err = e.markLocked(ctx, next); err != nil {
		return err
	}
	resp, err := server.ResealWorkspace(ctx, req)
	switch {
	case isUnimplemented(err):
		return ErrCannotReseal
	case err != nil:
		return fmt.Errorf("seal the server's copy: %w", err)
	case resp.Stale:
		return ErrNotYetSealed
	}
	return nil
}

// NextOpens tells whether the next change that this device has not read opens with next, and not with the
// engine's cipher: the server then has the seal that this device made, though no answer came.
func (e *Engine) NextOpens(ctx context.Context, next Cipher) (bool, error) {
	e.opMu.Lock()
	defer e.opMu.Unlock()
	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return false, err
	}
	page, err := e.transport.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: e.cfg.Scope.WorkspaceID, Since: cursor.AppliedSeq, Limit: 1})
	if err != nil {
		return false, fmt.Errorf("list v2 changes: %w", err)
	}
	if len(page.Changes) == 0 {
		return false, nil
	}
	_, err = next.Decrypt(ctx, page.Changes[0].Blob)
	if errors.Is(err, ErrWrongPasscode) {
		return false, nil
	}
	return err == nil, err
}

// readToTheEndLocked returns the cursor of a device that has read everything and has nothing to send.
func (e *Engine) readToTheEndLocked() (WorkspaceCursor, error) {
	cursor, err := e.state.LoadCursor(e.cfg.Scope)
	if err != nil {
		return cursor, err
	}
	outbox, err := e.state.LoadOutbox()
	if err != nil {
		return cursor, err
	}
	conflict, err := e.state.LoadConflict(e.cfg.Scope)
	if err != nil {
		return cursor, err
	}
	open := conflict != nil && conflict.Checkpoint.State == conflictcheckpoint.StateKept
	if open || e.isSample() || len(OutboxForScope(outbox, e.cfg.Scope)) > 0 || cursor.AppliedSeq <= 0 || cursor.AppliedHash == "" || len(cursor.Ahead) > 0 {
		return cursor, ErrNotYetSealed
	}
	return cursor, nil
}

// resealChangesLocked returns the last changes of the log sealed with next. One that opens with neither
// passcode was sealed with an even earlier one. Nobody can read it any more, and it goes with all before it.
func (e *Engine) resealChangesLocked(ctx context.Context, cursor WorkspaceCursor, next Cipher) ([]backendrpc.BlobChange, error) {
	var out []backendrpc.BlobChange
	for pos := max(0, cursor.AppliedSeq-maxResealChanges); pos < cursor.AppliedSeq; {
		page, err := e.transport.ListChanges(ctx, backendrpc.ListChangesRequest{Workspace: e.cfg.Scope.WorkspaceID, Since: pos, Limit: e.cfg.PageLimit})
		if err != nil {
			return nil, fmt.Errorf("list v2 changes: %w", err)
		}
		if page.Head != cursor.AppliedSeq || page.HeadHash != cursor.AppliedHash {
			return nil, ErrNotYetSealed
		}
		if len(page.Changes) == 0 {
			break // tidied away up to the end
		}
		for _, change := range page.Changes {
			if change.Seq != pos+1 {
				out = nil
			}
			pos = change.Seq
			plain, err := e.cipher.Decrypt(ctx, change.Blob)
			if errors.Is(err, ErrWrongPasscode) {
				plain, err = next.Decrypt(ctx, change.Blob)
			}
			if errors.Is(err, ErrWrongPasscode) {
				out = nil
				continue
			}
			if err != nil {
				return nil, fmt.Errorf("open change %d: %w", change.Seq, err)
			}
			blob, err := next.Encrypt(ctx, plain)
			if err != nil {
				return nil, fmt.Errorf("seal change %d: %w", change.Seq, err)
			}
			out = append(out, backendrpc.BlobChange{Seq: change.Seq, Blob: blob})
		}
	}
	return newestWithin(out, maxResealBytes), nil
}

// newestWithin returns the last changes that have at most size bytes together.
func newestWithin(changes []backendrpc.BlobChange, size int) []backendrpc.BlobChange {
	for i, change := range slices.Backward(changes) {
		if size -= len(change.Blob); size < 0 {
			return changes[i+1:]
		}
	}
	return changes
}

func (e *Engine) markLocked(ctx context.Context, next Cipher) (backendrpc.BlobChange, error) {
	// The version is one that no app without marks reads: it then asks for an update instead of failing.
	mark := ChangeBatch{Version: BatchFormatVersion + 1, ChangeID: e.nextID(), WorkspaceID: e.cfg.Scope.WorkspaceID, DeviceID: e.cfg.DeviceID, Kind: BatchKindMark, CreatedAt: e.cfg.Now()}
	plain, err := mark.Encode()
	if err != nil {
		return backendrpc.BlobChange{}, err
	}
	blob, err := next.Encrypt(ctx, plain)
	if err != nil {
		return backendrpc.BlobChange{}, fmt.Errorf("seal the mark: %w", err)
	}
	return backendrpc.BlobChange{ChangeID: mark.ChangeID, DeviceID: mark.DeviceID, Blob: blob}, nil
}

// isUnimplemented tells whether the server does not know the call at all.
func isUnimplemented(err error) bool {
	var said *rpcprotocol.Error
	return errors.As(err, &said) && (said.Code == "Unimplemented" || said.Code == "NotFound")
}
