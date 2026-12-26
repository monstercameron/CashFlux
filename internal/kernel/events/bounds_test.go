// SPDX-License-Identifier: MIT

package events_test

import (
	"errors"
	"math"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestEventsRefusePlannedAmountsAboveMax(t *testing.T) {
	_, api := household(t)
	over := money.MaxMinor + 1
	quad := int64(5_000_000_000_000_000_000)

	for name, amt := range map[string]int64{
		"over max":    over,
		"quadrillion": quad,
		"MaxInt64":    math.MaxInt64,
	} {
		d := trip()
		d.ID = "bad-" + name
		p := money.New(amt, "USD")
		d.Planned = &p
		_, err := api.Add(t.Context(), d)
		var invalid *kernel.InvalidError
		if !errors.As(err, &invalid) || len(invalid.Problems) == 0 ||
			invalid.Problems[0].Field != "planned" || invalid.Problems[0].Code != events.ProblemPlanned {
			t.Errorf("Add %s: got %v, want planned=%s", name, err, events.ProblemPlanned)
		}
	}

	// Boundary: MaxMinor is accepted, then Edit refuses > MaxMinor.
	d := trip()
	atMax := money.New(money.MaxMinor, "USD")
	d.Planned = &atMax
	if _, err := api.Add(t.Context(), d); err != nil {
		t.Fatalf("Add at MaxMinor: %v", err)
	}
	p := page(t, api)
	edit := events.Edit{Draft: p.Events[0].Draft, Stamp: p.Events[0].Stamp}
	tooBig := money.New(over, "USD")
	edit.Planned = &tooBig
	_, err := api.Edit(t.Context(), edit)
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) == 0 ||
		invalid.Problems[0].Field != "planned" || invalid.Problems[0].Code != events.ProblemPlanned {
		t.Fatalf("Edit > MaxMinor: got %v, want planned=%s", err, events.ProblemPlanned)
	}
}
