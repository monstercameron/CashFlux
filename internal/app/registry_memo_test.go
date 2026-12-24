// SPDX-License-Identifier: MIT

package app

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/workspace"
)

func TestRegistryMemoMatchesPlainDecode(t *testing.T) {
	cases := []struct {
		name string
		raw  string
	}{
		{"absent", ""},
		{"single", `{"workspaces":[{"id":"default","name":"Default"}],"activeId":"default"}`},
		{"two with startup", `{"workspaces":[{"id":"a","name":"A","color":"#fff"},{"id":"b","name":"B"}],"activeId":"b","startupId":"a"}`},
		{"no active", `{"workspaces":[{"id":"a","name":"A"}]}`},
		{"malformed", `{"workspaces":[{"id":"a"`},
		{"partly valid", `{"activeId":"x","workspaces":7}`},
	}
	var memo registryMemo
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var want workspace.Registry
			if tc.raw != "" {
				_ = json.Unmarshal([]byte(tc.raw), &want)
			}
			for i := 0; i < 2; i++ { // first call decodes, second is served from the memo
				if got := memo.load(tc.raw); !reflect.DeepEqual(got, want) {
					t.Fatalf("load #%d = %+v, want %+v", i+1, got, want)
				}
				if got := memo.decoded(tc.raw); !reflect.DeepEqual(got, want) {
					t.Fatalf("decoded #%d = %+v, want %+v", i+1, got, want)
				}
			}
		})
	}
}

func TestRegistryMemoFollowsWrites(t *testing.T) {
	var memo registryMemo
	first := `{"workspaces":[{"id":"a","name":"A"},{"id":"b","name":"B"}],"activeId":"a"}`
	second := `{"workspaces":[{"id":"a","name":"A"},{"id":"b","name":"B"}],"activeId":"b"}`
	if got := memo.decoded(first).ActiveID; got != "a" {
		t.Fatalf("active = %q, want a", got)
	}
	if got := memo.decoded(second).ActiveID; got != "b" {
		t.Fatalf("after a write active = %q, want b", got)
	}
	if got := memo.decoded(first).ActiveID; got != "a" {
		t.Fatalf("after switching back active = %q, want a", got)
	}
}

func TestRegistryMemoLoadIsSafeToModify(t *testing.T) {
	var memo registryMemo
	raw := `{"workspaces":[{"id":"a","name":"A"}],"activeId":"a"}`
	r := memo.load(raw)
	r.Workspaces[0].Name = "Changed"
	r.Workspaces = append(r.Workspaces, workspace.Workspace{ID: "z"})
	r.ActiveID = "z"
	again := memo.load(raw)
	if again.ActiveID != "a" || len(again.Workspaces) != 1 || again.Workspaces[0].Name != "A" {
		t.Fatalf("editing a loaded registry leaked into the memo: %+v", again)
	}
}
