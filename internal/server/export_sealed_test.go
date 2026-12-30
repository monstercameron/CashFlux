// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The export names every household that the present app synced, with how much the server keeps of it, and
// says how to take the records along. It has none of somebody else's.
func TestAccountExportNamesSealedHouseholds(t *testing.T) {
	tn := setupTenants(t)
	ctx := t.Context()
	at := time.Date(2026, 3, 18, 12, 0, 0, 0, time.UTC)
	put := func(user, household string, blobs ...string) {
		t.Helper()
		for i, blob := range blobs {
			change := storedChange{ChangeID: household + string(rune('a'+i)), DeviceID: "d1", Blob: []byte(blob)}
			if _, _, _, _, err := tn.store.appendBlobChanges(ctx, user, household, []storedChange{change}, nil, "", nil, "", at.Add(time.Duration(i)*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
	}
	put(tn.userA, "home", "sealed-1", "sealed-22")
	put(tn.userA, "old", "x")
	put(tn.userB, "theirs", "B-private")
	if ok, err := tn.store.putBlobSnapshot(ctx, tn.userA, "home", 2, []byte("sealed-copy"), 0, at.Add(5*time.Hour)); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := tn.store.deleteBlobWorkspace(ctx, tn.userA, "old", at.Add(time.Hour)); err != nil || !ok {
		t.Fatal(ok, err)
	}

	export, ok, err := tn.store.ExportAccount(tn.userA, tn.now)
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	if len(export.Sealed) != 2 {
		t.Fatalf("the export names %d sealed households, want 2: %+v", len(export.Sealed), export.Sealed)
	}
	home, old := export.Sealed[0], export.Sealed[1]
	if home.WorkspaceID != "home" || home.Changes != 2 || home.Bytes != int64(len("sealed-1sealed-22sealed-copy")) || home.Deleted || !home.LastReceived.Equal(at.Add(time.Hour)) {
		t.Errorf("home: %+v", home)
	}
	if old.WorkspaceID != "old" || !old.Deleted || old.Bytes != 0 || !strings.Contains(old.Note, "deleted") {
		t.Errorf("a deleted household: %+v", old)
	}
	for name, answer := range map[string]any{"HTTP": export, "Wire": exportToRPCResponse(export)} {
		text, err := json.Marshal(answer)
		if err != nil {
			t.Fatal(err)
		}
		if said := string(text); !strings.Contains(said, `"workspaceId":"home","changes":2`) || !strings.Contains(said, "Settings, Backup") || strings.Contains(said, "theirs") {
			t.Errorf("the export over %s: %s", name, said)
		}
	}
}
