// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
)

// sealedNote says in the export why the records themselves are not in it.
const sealedNote = "These records are sealed with your household's passcode, which the server does not have. " +
	"To take them with you, make a backup on one of your devices: Settings, Backup and files."

// deletedNote says it of a household that was deleted.
const deletedNote = "This household was deleted from the server. Its records are gone, and only its id is kept, so that no device sends it again."

// SealedWorkspace says what the server keeps of a household that devices sync sealed. The server can
// tell how much it is and when it came, and nothing about what it says.
type SealedWorkspace = backendrpc.ExportSealedWorkspace

// exportSealed lists the sealed households of a user, those that were deleted too.
func (s *Store) exportSealed(userID string) ([]SealedWorkspace, error) {
	defer s.observeDB("ExportSealed", time.Now())
	rows, err := s.db.Query(`
SELECT h.workspace_id, h.next_seq - 1, h.deleted_at <> '',
  (SELECT COALESCE(SUM(LENGTH(c.blob)), 0) FROM change_log c WHERE c.user_id = h.user_id AND c.workspace_id = h.workspace_id)
  + (SELECT COALESCE(SUM(LENGTH(p.blob)), 0) FROM ws_snapshot p WHERE p.user_id = h.user_id AND p.workspace_id = h.workspace_id),
  COALESCE((SELECT MAX(c.created_at) FROM change_log c WHERE c.user_id = h.user_id AND c.workspace_id = h.workspace_id),
    (SELECT MAX(p.created_at) FROM ws_snapshot p WHERE p.user_id = h.user_id AND p.workspace_id = h.workspace_id), '')
FROM ws_head h
WHERE h.user_id = ?
ORDER BY h.workspace_id`, userID)
	if err != nil {
		return nil, fmt.Errorf("server store: export sealed households: %w", err)
	}
	defer rows.Close()
	var out []SealedWorkspace
	for rows.Next() {
		var last string
		one := SealedWorkspace{Note: sealedNote}
		if err := rows.Scan(&one.WorkspaceID, &one.Changes, &one.Deleted, &one.Bytes, &last); err != nil {
			return nil, fmt.Errorf("server store: scan sealed household: %w", err)
		}
		if one.Deleted {
			one.Note = deletedNote
		}
		if last != "" {
			if one.LastReceived, err = parseTime(last); err != nil {
				return nil, fmt.Errorf("server store: time of a sealed household: %w", err)
			}
		}
		out = append(out, one)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("server store: sealed households: %w", err)
	}
	return out, nil
}
