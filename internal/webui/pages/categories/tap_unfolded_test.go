// SPDX-License-Identifier: MIT

package categories

import (
	"slices"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
)

func TestUnfoldedTracksOnlyInParam(t *testing.T) {
	if got := unfoldedParam(""); got != "" {
		t.Fatalf("empty = %q", got)
	}
	if got := unfoldedParam("open=cat-housing&edit=cat-food"); got != "" {
		t.Fatalf("unrelated params leaked: %q", got)
	}
	if got := unfoldedParam("in=a&open=cat-housing&in=b"); got != unfoldedParam("in=a&in=b") {
		t.Fatalf("open param changed key: %q", got)
	}
	p := &page{unfoldAt: rx.New(unfoldedParam("in=cat-housing&in=cat-food&open=cat-rent"))}
	got := p.unfolded(rx.Untracked())
	want := []string{"cat-housing", "cat-food"}
	if !slices.Equal(got, want) {
		t.Fatalf("unfolded = %v, want %v", got, want)
	}
	p.unfoldAt.Set(unfoldedParam("open=cat-rent"))
	if got := p.unfolded(rx.Untracked()); got != nil {
		t.Fatalf("expected nil after clearing in, got %v", got)
	}
}
