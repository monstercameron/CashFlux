// SPDX-License-Identifier: MIT

package saved_test

import (
	"encoding/json"
	"errors"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// testdata/copy-v2.json is a recovery copy that the app wrote while the format was version 2. Its number is
// 3, which is that of a plain household now.
func TestWhatVersion2KeptStillOpens(t *testing.T) {
	raw, err := os.ReadFile("testdata/copy-v2.json")
	if err != nil {
		t.Fatal(err)
	}
	var kept saved.RecoveryCopy
	if err := json.Unmarshal(raw, &kept); err != nil {
		t.Fatal(err)
	}
	if kept.SchemaVersion != 3 || !strings.HasPrefix(kept.Checkpoint, `{"schemaVersion":3,"cashfluxRecordCheckpoint":1`) {
		t.Fatalf("this is not what version 2 wrote: %d, %.60s", kept.SchemaVersion, kept.Checkpoint)
	}
	for what, text := range map[string]string{"the copy": string(raw), "the saved form": kept.Checkpoint} {
		if _, err := store.Import([]byte(text)); !errors.Is(err, store.ErrRecoveryCopy) {
			t.Errorf("%s as a household: %v", what, err)
		}
	}
	old := saved.Snapshot{Workspace: place, Errors: map[string]error{}, Values: maps.Clone(kept.Records)}
	old.Values[saved.DatasetKey], old.Values[saved.HeadKey] = kept.Checkpoint, kept.Head
	old.Values[saved.GenerationKey], old.Values[saved.BackupKey] = kept.Generation, kept.Backup
	portable, _, repair, err := old.Recover()
	if err != nil || repair || events(t, portable) != everything {
		t.Errorf("a device with it: %v, repair %v, %v", portable, repair, err)
	}
	s := sampled(t).snapshot()
	s.Values["copies:1"] = string(raw)
	if found := s.Choose("copies:", "", false); found.Source != "copies:1" || events(t, found.Portable) != everything {
		t.Errorf("chosen among the copies: %+v", found)
	}
}
