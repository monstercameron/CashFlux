// SPDX-License-Identifier: MIT

package artifacts

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestPlaces(t *testing.T) {
	file := func(id string) domain.Artifact { return domain.Artifact{ID: id, Kind: "image", Size: 7} }
	full := file("full")
	full.Bytes = []byte("picture")
	var none Places
	if none.Of("a") != Unsure {
		t.Error("nothing noted says something")
	}
	p := ReadPlaces("")
	if !p.Came([]domain.Artifact{file("known")}, []domain.Artifact{file("known"), file("new-one"), full, {ID: "values", Kind: "csv"}}) {
		t.Error("a new file is not noted")
	}
	if p.Came(nil, []domain.Artifact{file("new-one")}) || p.Note("new-one", CameAlone) {
		t.Error("the same again counts as new")
	}
	if !p.Note("known", WasHere) || !p.Note("late", CameAlone) || !p.Note("late", WasHere) {
		t.Error("a note is not taken")
	}
	text := p.Text()
	if strings.Contains(text, "new-one") {
		t.Errorf("%s names a file, which would keep its contents for ever", text)
	}
	again := ReadPlaces(text)
	for id, want := range map[string]Place{"known": WasHere, "new-one": CameAlone, "late": WasHere, "full": Unsure, "values": Unsure} {
		if got := again.Of(id); got != want {
			t.Errorf("%s is noted as %q, want %q", id, got, want)
		}
	}
	for _, broken := range []string{"null", "[1]", "{", `"x"`} {
		if got := ReadPlaces(broken); got == nil || len(got) != 0 {
			t.Errorf("%s reads as %v", broken, got)
		}
	}
}
