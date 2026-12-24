// SPDX-License-Identifier: MIT

package importtrail

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestFollow(t *testing.T) {
	day := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	failed := errors.New("failed")
	gone := map[string]Gone{
		"merged": {At: day, Into: "kept"}, "twice": {At: day, Into: "merged"}, "deleted": {At: day},
		"into deleted": {At: day.AddDate(0, 0, -1), Into: "deleted"}, "circle": {At: day, Into: "circle"},
	}
	exists := func(id string) bool { return id == "kept" }
	kept := func(id string) (Gone, bool, error) {
		if id == "broken" {
			return Gone{}, false, failed
		}
		g, ok := gone[id]
		return g, ok, nil
	}
	for id, want := range map[string]struct {
		now string
		at  time.Time
	}{
		"kept": {"kept", time.Time{}}, "merged": {"kept", time.Time{}}, "twice": {"kept", time.Time{}},
		"deleted": {"", day}, "into deleted": {"", day}, "unknown": {"", time.Time{}}, "circle": {"", day},
	} {
		now, at, ok, err := Follow(id, exists, kept)
		if err != nil || now != want.now || !at.Equal(want.at) || ok != (want.now != "") {
			t.Errorf("%s: got %q, %v, %v, %v", id, now, at, ok, err)
		}
	}
	if _, _, _, err := Follow("broken", exists, kept); !errors.Is(err, failed) {
		t.Errorf("got %v", err)
	}
}

func TestText(t *testing.T) {
	want := Gone{At: time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC), Into: "x"}
	text, err := want.Text()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Read(text); err != nil || got != want {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := Read("{"); err == nil {
		t.Error("a damaged value was read")
	}
}

func TestPrint(t *testing.T) {
	base := domain.Transaction{
		ID: "tx-1", AccountID: "acct-1", Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC),
		Desc: "Coffee", Payee: "Cafe", CategoryID: "food", Amount: money.New(-550, "USD"),
	}
	want := Print(base)
	if want == "" {
		t.Fatal("expected non-empty print")
	}
	same := base
	same.ID = "tx-other"
	same.SourceDocID = "doc-other"
	same.Date = time.Date(2026, 6, 15, 14, 30, 0, 0, time.UTC)
	if Print(same) != want {
		t.Fatal("print changed for non-user fields or time-of-day")
	}
	edited := base
	edited.Desc = "Coffee with friend"
	if Print(edited) == want {
		t.Fatal("print did not change when description changed")
	}
	recat := base
	recat.CategoryID = "dining"
	if Print(recat) == want {
		t.Fatal("print did not change when category changed")
	}
}
