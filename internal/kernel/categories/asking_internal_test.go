// SPDX-License-Identifier: MIT

package categories

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

func TestProposalsIgnoreUnknownWords(t *testing.T) {
	targets := []target{
		{id: "a", name: "Food", oldIcon: "other", stamp: kernel.Stamp("s1")},
		{id: "b", name: "Mystery", oldIcon: "other", stamp: kernel.Stamp("s2")},
	}
	got := proposalsFrom(targets, map[int]string{
		0: "Groceries",
		1: "NotInList",
	})
	if len(got) != 1 || got[0].ID != "a" || got[0].NewIcon != "groceries" || got[0].OldIcon != "other" {
		t.Fatalf("got %+v, want single valid proposal for a", got)
	}
}
