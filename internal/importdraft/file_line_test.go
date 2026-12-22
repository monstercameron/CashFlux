// SPDX-License-Identifier: MIT

package importdraft

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/extract"
)

// What the file said stays with a row that is edited, also by an editor that does not know of it.
func TestARowKeepsTheLineOfItsFile(t *testing.T) {
	m := New([]extract.Row{{Date: "2026-12-03", Description: "SQ *BLUE BOTTLE 123", Amount: "-5.50"}})
	want := m.Rows[0].Line()
	m.Replace(m.Rows[0].ID, extract.Row{Date: "2026-12-04", Description: "Coffee", Amount: "-6"})
	if m.Rows[0].File != want || m.Rows[0].Description != "Coffee" {
		t.Errorf("%+v, want %+v", m.Rows[0], want)
	}
	again := New(m.Rows)
	if again.Rows[0].File != want {
		t.Errorf("a draft that was opened again: %+v", again.Rows[0].File)
	}
}
