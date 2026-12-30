// SPDX-License-Identifier: MIT

package reconcile_test

import (
	"encoding/json"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// FuzzForms reads any text as the saved value with the forms of an account. What is typed next has to come back as it
// was typed, the form before it stays for an Undo, and the time of a new form is one that can be saved and that no
// form has yet.
func FuzzForms(f *testing.F) {
	for _, raw := range []string{
		"", "[", "[]", "null", "{}", `{"day":"2026-03-04"}`, `[{"draft":"a"}]`, `[{"since":"2026-03-04T00:00:00Z","draft":"b"},{"draft":"a"}]`,
		`[{"since":"2026-03-04T00:00:00Z","draft":"b"},{"since":"2026-03-04T01:00:00+01:00","draft":"c"}]`,
		`[{"since":"9999-12-31T23:59:59.999999999Z","draft":"b"}]`, `[{"since":"0000-01-01T00:00:00+01:00","draft":"b"}]`, "[1]", "\x00", "\xff",
	} {
		f.Add(raw, int64(0), "{}")
		f.Add(raw, time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC).Unix(), `{"day":"2026-03-05"}`)
	}
	f.Fuzz(func(t *testing.T, raw string, at int64, typed string) {
		since := time.Time{}
		if at != 0 {
			since = time.Unix(at%253402300799, 0).UTC()
		}
		if !utf8.ValidString(raw+typed) || !json.Valid([]byte(typed)) || typed[0] == '[' {
			return // the storage has no other text, and the kernel only writes the object that it made
		}
		was := reconcile.Draft(raw, since)
		now := time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)
		next := reconcile.NextForm(raw, since, now)
		if _, err := json.Marshal(next); err != nil {
			t.Fatalf("the next form begins at a time that nobody can save: %v", err)
		}
		if !next.After(since) && since.Year() < 9999 || reconcile.Draft(raw, next) != "" {
			t.Fatalf("the next form begins at %v, where there is one", next)
		}
		both, err := reconcile.WithDraft(raw, next, typed)
		if err != nil {
			t.Fatal(err)
		}
		if got := reconcile.Draft(both, next); got != typed {
			t.Errorf("typed %q and read %q", typed, got)
		}
		if got := reconcile.Draft(both, since); got != was {
			t.Errorf("the form before it was %q and is %q", was, got)
		}
	})
}
