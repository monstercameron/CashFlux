// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

func (s service) Press(ctx context.Context, tileID, stepID, pressID string) (kernel.Receipt, error) {
	if !s.k.Allows(kernel.EditRecords) {
		return kernel.Receipt{}, fmt.Errorf("studio: press a button: %w", s.k.Actor().Refusal())
	}
	if blank(pressID) {
		return kernel.Receipt{}, fmt.Errorf("studio: a press without an id: %w", kernel.ErrInvalid)
	}
	button, err := ask(ctx, s, "", func(m *moment) (tiles.Step, error) {
		tile, err := m.saved(tileID)
		if err != nil {
			return tiles.Step{}, err
		}
		at := slices.IndexFunc(tile.Steps, func(step tiles.Step) bool { return step.ID == stepID && step.Kind == tiles.Button })
		if at < 0 {
			return tiles.Step{}, fmt.Errorf("studio: button %q: %w", stepID, kernel.ErrNotFound)
		}
		return tile.Steps[at], nil
	})
	if err != nil {
		return kernel.Receipt{}, err
	}
	switch Pressed(button.Press) {
	case ApplyRules:
		// Filing and booking a second time find nothing left to do.
		return s.deeds.ApplyRules(ctx)
	case BookDue:
		return s.deeds.BookDue(ctx)
	case AddTask:
		return s.deeds.AddTask(ctx, "press:"+pressID, strings.TrimSpace(button.Value))
	}
	return kernel.Receipt{}, refuse("press", ProblemChoose)
}
