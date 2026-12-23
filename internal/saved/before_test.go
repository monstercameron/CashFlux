// SPDX-License-Identifier: MIT

package saved_test

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

func TestVersion(t *testing.T) {
	export, err := store.Export(store.EmptyDataset())
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		raw  string
		want int
	}{
		"nothing":                  {"", 0},
		"an export":                {string(export), store.SchemaVersion},
		"a checkpoint":             {saved.Checkpoint(export, "g"), store.SchemaVersion},
		"a checkpoint from before": {`{"schemaVersion":2,"cashfluxRecordCheckpoint":1,"dataset":{"schemaVersion":1}}`, 1},
		// The version before refuses it by the outer number, whatever is inside.
		"an old one in a new checkpoint": {`{"schemaVersion":4,"cashfluxRecordCheckpoint":1,"dataset":{"schemaVersion":2}}`, 3},
		"in another order":               {`{"dataset":{},"cashfluxRecordCheckpoint":1,"schemaVersion":3}`, 2},
		"the first version":              {`{"accounts":[]}`, 1},
		"zero":                           {`{"schemaVersion":0}`, 1},
		"a checkpoint without a number":  {`{"cashfluxRecordCheckpoint":1}`, 0},
		"damaged":                        {`{"accounts":[`, 0},
		"a damaged number":               {`{"schemaVersion":"two"}`, 0},
		"no object":                      {`[1]`, 0},
		"closed with a passcode":         {cryptobox.EnvelopeMarker + "{}", 0},
	} {
		if got := saved.Version(c.raw); got != c.want {
			t.Errorf("%s: version %d, want %d", name, got, c.want)
		}
	}
}

func TestBefore(t *testing.T) {
	want := saved.Before{Version: 2, Workspace: "boat", At: time.Date(2026, 5, 4, 0, 0, 0, 0, time.UTC), Values: map[string]string{saved.DatasetKey: "{}"}}
	var got saved.Before
	if err := json.Unmarshal([]byte(want.Encode()), &got); err != nil || got.Version != 2 || got.Workspace != "boat" || !got.At.Equal(want.At) || got.Values[saved.DatasetKey] != "{}" {
		t.Errorf("read back %+v, %v", got, err)
	}
	if name := saved.BeforeName(2, "boat"); name != saved.BeforePrefix+strconv.Itoa(2)+":boat" {
		t.Errorf("it lies under %q", name)
	}
}
