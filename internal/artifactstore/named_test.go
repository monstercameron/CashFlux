// SPDX-License-Identifier: MIT

package artifactstore

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/store"
)

func asText(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestNamedIn(t *testing.T) {
	household, err := store.Export(store.Dataset{Artifacts: []domain.Artifact{{ID: "9f3a11"}}})
	if err != nil {
		t.Fatal(err)
	}
	// The file is removed there, and undoing that names it again.
	removed, err := store.Export(store.Dataset{AuditEntries: []auditlog.Entry{{ID: "e1", Command: "artifacts.remove", Changes: auditlog.Changes{{Table: "artifacts", ID: "9f3a11"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	// A workspace that is closed is a text in a text, and a copy of it a text in that.
	closed := asText(t, map[string]string{"cashflux:dataset": string(household)})
	ids := []string{"9f3a11", "77bb00", `odd"id`, "abc"}
	odd := map[string]bool{`odd"id`: true, "abc": true}
	named := maps.Clone(odd)
	named["9f3a11"] = true
	for name, test := range map[string]struct {
		values map[string]string
		want   map[string]bool
	}{
		"nothing is kept":      {nil, odd},
		"another household":    {map[string]string{"cashflux:dataset": string(household)}, named},
		"a saved removal":      {map[string]string{"cashflux:dataset": string(removed)}, named},
		"a closed workspace":   {map[string]string{"cashflux:ws-data:b": closed}, named},
		"a copy of a copy":     {map[string]string{"cashflux:unheard-of": asText(t, map[string]string{"copy": closed})}, named},
		"a change to send":     {map[string]string{"cashflux:v2:outbox": asText(t, []store.RecordChange{{Table: "artifacts", ID: "9f3a11"}})}, named},
		"only in the name":     {map[string]string{"cashflux:thumb:9f3a11": "x"}, named},
		"an ID with an ending": {map[string]string{"cashflux:dataset": `{"id":"file-9f3a11.pdf"}`}, named},
	} {
		if got, err := NamedIn(test.values, nil, ids); err != nil || !maps.Equal(got, test.want) {
			t.Errorf("%s: got %v, %v, want %v", name, got, err, test.want)
		}
	}
}

// What cannot be read may name a file, so nobody can tell.
func TestNamedInFailsWhenItCannotTell(t *testing.T) {
	broken := errors.New("broken")
	if _, err := NamedIn(map[string]string{"a": "b"}, map[string]error{"cashflux:checkpoint-data:1": broken}, []string{"9f3a11"}); !errors.Is(err, broken) {
		t.Errorf("an unreadable value: got %v", err)
	}
	locked := string(cryptobox.Marshal(cryptobox.Envelope{}))
	record := `{"format":"cashflux-atrest-v1","data":"x"}`
	for name, value := range map[string]string{
		"a household closed with a passcode": locked, "one in a copy": asText(t, map[string]string{"dataset": locked}),
		"one in a copy of a copy": asText(t, asText(t, map[string]string{"dataset": locked})),
		"a record kept unread":    asText(t, map[string]string{"protectedRecords": record}), "a record": record,
	} {
		if _, err := NamedIn(map[string]string{"cashflux:any": value}, nil, []string{"9f3a11"}); !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
