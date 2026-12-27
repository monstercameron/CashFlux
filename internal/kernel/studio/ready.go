// SPDX-License-Identifier: MIT

package studio

import (
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
)

// oneCategory is the ready chart that somebody chooses a category for.
const oneCategory = "category"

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
		chart(oneCategory, Spending),
		{ID: "largest", Kind: Records, Time: ThisMonth, Width: Half, List: List{Of: Transactions, Only: Spent, Order: Largest, Rows: 5}},
		figure("debt", "debt_to_asset_pct", Percent),
	}
}

// readyTile returns the ready tile with an id, with ok false for none. The chart of one category starts
// with the one most was spent in, so that it shows something of its own before somebody chooses.
func (m *moment) readyTile(id string) (tile Draft, ok bool, err error) {
	for _, tile := range readyTiles() {
		if tile.ID != id {
			continue
		}
		if id == oneCategory {
			months := m.months(tile.Chart.Months)
			rows, _, err := m.spending(List{}, lookback.Period{From: months[0].From, To: m.today})
			if err != nil {
				return Draft{}, false, err
			}
			if i := slices.IndexFunc(rows, func(row lookback.Row) bool { return m.hasCategory(row.Key) }); i >= 0 {
				tile.Chart.CategoryID = rows[i].Key
			}
		}
		return tile, true, nil
	}
	return Draft{}, false, nil
}

func (s service) Ready(ctx context.Context) ([]Ready, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) ([]Ready, error) {
		now := s.k.Now()
		// The page that offers these tiles has just been worked out from the same records.
		opened, m, err := cachedPageWithShown(r, now)
		if err == nil && opened.ready != nil {
			return opened.ready, nil
		}
		// Whatever is in the way of the page says nothing about these tiles, and the other way round.
		if m == nil {
			if m, err = read(r, now, ""); err != nil {
				return nil, err
			}
		}
		return m.ready()
	})
}

// ready works out every ready tile.
func (m *moment) ready() ([]Ready, error) {
	var out []Ready
	for _, tile := range readyTiles() {
		draft, _, err := m.readyTile(tile.ID)
		if err != nil {
			return nil, err
		}
		shown, err := m.show(draft, View{})
		if err != nil {
			return nil, err
		}
		ready := Ready{ID: draft.ID, Kind: draft.Kind, Shown: shown}
		if line := shown.first(); line != nil {
			ready.Value, ready.Missing = &line.Value, line.Missing
		}
		out = append(out, ready)
	}
	return out, nil
}
