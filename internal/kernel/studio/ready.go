// SPDX-License-Identifier: MIT

package studio

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/i18n"
)

// readyTiles are the tiles that can be added as they are, in their order. The words below a figure
// become the household's own, which can change them.
func readyTiles() []Draft {
	figure := func(id, formula string, shown ValueKind) Draft {
		return Draft{ID: id, Kind: Figure, Time: OnPage, Width: Small, Lines: []Line{{Formula: formula, Shown: shown, Below: i18n.Source("studio.below." + id)}}}
	}
	chart := func(id string, over ChartKind) Draft {
		return Draft{ID: id, Kind: Chart, Time: OnPage, Width: Half, Chart: ChartOf{Over: over, Months: 6}}
	}
	return []Draft{
		figure("daily", "safe_to_spend / days_left", Number),
		figure("kept", "savings_rate", Percent),
		chart("flow", Flow),
		figure("share", "expense / income * 100", Percent),
		chart("months", Spending),
		chart("category", Spending),
		{ID: "largest", Kind: Records, Time: ThisMonth, Width: Half, List: List{Of: Transactions, Order: Largest, Rows: 5}},
		figure("debt", "debt_to_asset_pct", Percent),
	}
}

func (s service) Ready(ctx context.Context) ([]Ready, error) {
	return ask(ctx, s, "", func(m *moment) ([]Ready, error) {
		var out []Ready
		for _, draft := range readyTiles() {
			shown, err := m.show(draft, View{})
			if err != nil {
				return nil, err
			}
			ready := Ready{ID: draft.ID, Kind: draft.Kind}
			if line := shown.first(); line != nil {
				ready.Value, ready.Missing = &line.Value, line.Missing
			}
			out = append(out, ready)
		}
		return out, nil
	})
}
