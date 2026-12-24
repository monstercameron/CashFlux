// SPDX-License-Identifier: MIT

package syncengine

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/store"
)

// A batch that an older app sent is read, and one from a newer app is refused (#530).
func TestWhichBatchVersionsAreRead(t *testing.T) {
	for version, readable := range map[int]bool{0: false, 1: true, BatchFormatVersion: true, BatchFormatVersion + 1: false} {
		batch := ChangeBatch{Version: version, ChangeID: "c", WorkspaceID: "w", DeviceID: "d", Kind: BatchKindRecords,
			Changes: []store.RecordChange{{Table: "accounts", ID: "a", After: []byte(`{"id":"a"}`)}}, CreatedAt: time.Unix(0, 0).UTC()}
		if err := batch.Validate(); (err == nil) != readable {
			t.Errorf("version %d: %v", version, err)
		}
	}
}
