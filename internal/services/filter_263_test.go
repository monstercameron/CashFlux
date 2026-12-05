// SPDX-License-Identifier: MIT

package services

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestFilterByQuery_263(t *testing.T) {
	list := []domain.Recurring{
		{ID: "net", Label: "Research internet", Provider: "Sonic Fiber", Service: true},
		{ID: "pwr", Label: "City Power", Provider: "PG&E", Service: true},
	}

	if got := FilterByQuery(list, ""); len(got) != 2 {
		t.Fatalf("empty query = %d, want 2", len(got))
	}
	if got := FilterByQuery(list, "research"); len(got) != 1 || got[0].ID != "net" {
		t.Fatalf("partial label query = %+v, want [net]", got)
	}
	if got := FilterByQuery(list, "pg&e"); len(got) != 1 || got[0].ID != "pwr" {
		t.Fatalf("provider query = %+v, want [pwr]", got)
	}
	if got := FilterByQuery(list, "unknown-query"); len(got) != 0 {
		t.Fatalf("unmatched query = %+v, want empty", got)
	}
}
