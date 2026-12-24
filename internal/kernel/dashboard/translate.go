// SPDX-License-Identifier: MIT

package dashboard

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetregistry"
)

// successor returns the tile that shows what a tile of the old dashboard showed. It is empty for
// what the page now says outside its tiles, or does not say yet.
func successor(oldID string) string {
	switch oldID {
	case "kpi-networth", "kpi-assets", "kpi-liabilities", TileTrend:
		return TileWorth
	case "kpi-income", "kpi-spending", "savings", TileRecap, TileHighlight:
		return TileMonth
	case TileGoalStates:
		return TileGoals
	}
	if slices.Contains(offered(), oldID) {
		return oldID
	}
	return ""
}

// oldArranged reports whether somebody has arranged the old dashboard.
func oldArranged(r kernel.Reader) (bool, error) {
	for _, key := range []string{keyTiles, keyHidden} {
		if raw, _, err := kernel.Value(r, kernel.Values, key); err != nil || raw != "" {
			return err == nil, err
		}
	}
	return false, nil
}

// translate takes over the arrangement of the old dashboard: the order that was on screen, the
// person's own tiles, and the options that still exist. When several tiles became one, the first
// that was shown keeps its place. A figure whose formula somebody changed lives on as an own tile,
// which is returned so that it can be saved.
func translate(old Arrangement, arranged bool) (board, []domain.Placement) {
	out := board{Focus: FocusEverything, Settings: translateSettings(old.Settings)}
	var formulas []domain.Placement
	asItCame := !arranged || untouched(old)
	if asItCame {
		if focusTiles(old.Focus) != nil {
			out.Focus = old.Focus
		}
		out = out.focused(out.Focus)
	} else {
		// What changed since the last visit always stood above the tiles.
		out.Tiles = []boardTile{{ID: TileChanges, Width: Full}}
	}
	for _, hidden := range []bool{false, true} {
		for _, tile := range old.Tiles {
			if old.Hidden.IsHidden(tile.ID) != hidden {
				continue
			}
			next := boardTile{ID: successor(tile.ID), Width: widthOf(tile.ColSpan, Half), Hidden: hidden}
			if spec, changed := changedFormula(old, tile.ID); changed {
				formulas = append(formulas, domain.Placement{
					SchemaVersion: domain.WidgetSpecVersion, ID: spec.ID, Surface: surface, Spec: spec,
					Layout: dashlayout.Item{ID: spec.ID, ColSpan: tile.ColSpan, RowSpan: 1},
				})
				next.ID, next.Width = spec.ID, widthOf(tile.ColSpan, Small)
			} else if dashlayout.IsCustomID(tile.ID) {
				next.ID, next.Width = tile.ID, widthOf(tile.ColSpan, Small)
			} else if asItCame {
				continue
			}
			if next.ID != "" && out.place(next.ID) < 0 {
				out.Tiles = append(out.Tiles, next)
			}
		}
	}
	return out, formulas
}

// untouched reports whether the old dashboard shows a ready-made set just as it came.
func untouched(old Arrangement) bool {
	tiles, known := dashlayout.PresetItems(old.Focus)
	if !known {
		tiles = dashlayout.DefaultLayoutItems()
	}
	return len(old.Hidden) == 0 && slices.EqualFunc(tiles, old.Tiles, func(a, b dashlayout.Item) bool {
		return a.ID == b.ID && a.ColSpan == b.ColSpan
	})
}

// changedFormula returns an own tile for a figure whose formula is not the standard one.
func changedFormula(old Arrangement, tileID string) (domain.WidgetSpec, bool) {
	standard, ok := widgetregistry.DefaultSpec(tileID)
	if !ok || standard.Kind != domain.KindKPI || standard.Scalar == nil {
		return domain.WidgetSpec{}, false
	}
	bind, title := *standard.Scalar, ""
	if saved, ok := old.Specs[tileID]; ok && saved.Scalar != nil {
		bind, title = *saved.Scalar, saved.Title
	}
	settings := old.Settings[tileID]
	if schema, ok := widgetcfg.SchemaFor(tileID); ok {
		formula, _ := schema.FieldByKey("formula")
		if own := strings.TrimSpace(settings["formula"]); own != "" && own != formula.Default {
			bind.Expr = own
		}
	}
	if strings.TrimSpace(bind.Expr) == standard.Scalar.Expr {
		return domain.WidgetSpec{}, false
	}
	if format := settings["format"]; format != "" {
		bind.Format = format
	}
	if title == "" {
		title = bind.Expr
	}
	bind.Sub = ""
	return domain.WidgetSpec{
		SchemaVersion: domain.WidgetSpecVersion, ID: "us:" + tileID, Kind: domain.KindKPI, Title: title, Scalar: &bind,
	}, true
}

// translateSettings keeps the options that still exist, under the tile that has them now.
func translateSettings(old map[string]widgetcfg.Config) map[string]widgetcfg.Config {
	out := map[string]widgetcfg.Config{}
	for id, settings := range old {
		kept := widgetcfg.Config{}
		for _, key := range []string{settingRows, settingMonths, settingAtRisk, settingCleared, "bills", "budgets", "stale", "tasks", "billsDays"} {
			if value, ok := settings[key]; ok {
				kept[key] = value
			}
		}
		if id != TileAttention && !dashlayout.IsCustomID(id) {
			id = successor(id)
		}
		if id != "" && len(kept) > 0 {
			out[id] = kept
		}
	}
	return out
}
