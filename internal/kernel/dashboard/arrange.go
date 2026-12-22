// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetvis"
)

// Where the dashboard remembers things.
const (
	keyTiles          = "cashflux:layout"
	keyOrder          = "cashflux:layout-mode"
	keyFocus          = "cashflux:dash-preset"
	keyHidden         = "cashflux:hidden-widgets"
	keySettings       = "cashflux:widget-config"
	keyDismissals     = "cashflux:freshness-dismissals"
	keyVisitBaseline  = "cashflux:visit:baseline"
	keyVisitLast      = "cashflux:visit:lastOpen"
	keyPaidBills      = "cashflux:occurrences:paid"
	keySetupDismissed = "cashflux:onboard-dismissed"
)

// surface is the name placements of the dashboard are stored under.
const surface = "dashboard"

// stored reads a remembered value. One that cannot be read counts as never set, so a damaged
// preference cannot take the dashboard away.
func stored[T any](r kernel.Reader, key string) (T, error) {
	var value T
	raw, ok, err := kernel.Value(r, kernel.Values, key)
	if err != nil || !ok || json.Unmarshal([]byte(raw), &value) != nil {
		var none T
		return none, err
	}
	return value, nil
}

func store(tx *kernel.Tx, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("dashboard: encode %s: %w", key, err)
	}
	return kernel.SetValue(tx, kernel.Values, key, string(raw))
}

func paidBills(r kernel.Reader) (map[string]bool, error) {
	marks, err := stored[map[string]int64](r, keyPaidBills)
	paid := make(map[string]bool, len(marks))
	for occurrence := range marks {
		paid[occurrence] = true
	}
	return paid, err
}

func occurrence(billID string, due time.Time) string { return billID + "|" + due.Format("2006-01-02") }

func (s service) Arrangement(ctx context.Context) (Arrangement, error) {
	return kernel.Query(ctx, s.k, arrangement)
}

func arrangement(r kernel.Reader) (Arrangement, error) {
	out := Arrangement{Specs: map[string]domain.WidgetSpec{}}
	order, _, err := kernel.Value(r, kernel.Values, keyOrder)
	if err != nil {
		return Arrangement{}, err
	}
	if out.Order = dashlayout.Mode(order); !out.Order.Valid() {
		out.Order = dashlayout.ModeCustom
	}
	if out.Focus, _, err = kernel.Value(r, kernel.Values, keyFocus); err != nil {
		return Arrangement{}, err
	}
	if _, known := dashlayout.PresetItems(out.Focus); !known {
		out.Focus = FocusEverything
	}
	if out.Hidden, err = stored[widgetvis.Set](r, keyHidden); err != nil {
		return Arrangement{}, err
	}
	out.Hidden = out.Hidden.Normalize()
	if out.Settings, err = stored[map[string]widgetcfg.Config](r, keySettings); err != nil {
		return Arrangement{}, err
	}
	placements, err := kernel.List(r, kernel.Placements)
	if err != nil {
		return Arrangement{}, err
	}
	for _, placement := range placements {
		if placement.Surface == surface {
			out.Specs[placement.ID] = placement.Spec
		}
	}
	tiles, err := savedTiles(r, out.Focus)
	out.Tiles = dashlayout.Arrange(tiles, out.Order)
	return out, err
}

// savedTiles returns the tiles as they were saved. The standard set gains tiles that are new in
// the app; a ready-made set stays exactly as chosen.
func savedTiles(r kernel.Reader, focus string) ([]dashlayout.Item, error) {
	tiles, err := stored[[]dashlayout.Item](r, keyTiles)
	if err != nil {
		return nil, err
	}
	if len(tiles) == 0 || tiles[0].ID == "" {
		return dashlayout.DefaultLayoutItems(), nil
	}
	if focus != FocusEverything {
		return tiles, nil
	}
	return dashlayout.Reconcile(tiles), nil
}

// shownTiles returns the settings of every tile that is on the dashboard and not hidden.
func shownTiles(r kernel.Reader) (map[string]widgetcfg.Config, error) {
	a, err := arrangement(r)
	if err != nil {
		return nil, err
	}
	shown := make(map[string]widgetcfg.Config, len(a.Tiles))
	for _, tile := range a.Tiles {
		if !a.Hidden.IsHidden(tile.ID) {
			shown[tile.ID] = a.Settings[tile.ID]
		}
	}
	return shown, nil
}

// arrange runs a command that changes the person's arrangement.
func (s service) arrange(ctx context.Context, name string, plan func(*kernel.Tx, Arrangement) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		current, err := arrangement(tx)
		if err != nil {
			return err
		}
		return plan(tx, current)
	}})
}

func invalid(field, code string) error {
	var problems kernel.Problems
	problems.Add(field, code)
	return problems.Err()
}

func (s service) Move(ctx context.Context, tileID string, place int) (kernel.Receipt, error) {
	return s.arrange(ctx, "dashboard.move", func(tx *kernel.Tx, current Arrangement) error {
		if !current.has(tileID) || place < 0 || place >= len(current.Tiles) {
			return invalid("tile", ProblemTile)
		}
		return saveTiles(tx, dashlayout.Move(current.Tiles, tileID, place), dashlayout.ModeCustom)
	})
}

func saveTiles(tx *kernel.Tx, tiles []dashlayout.Item, order dashlayout.Mode) error {
	if err := store(tx, keyTiles, tiles); err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, keyOrder, string(order))
}

func (s service) SetOrder(ctx context.Context, order dashlayout.Mode) (kernel.Receipt, error) {
	return s.arrange(ctx, "dashboard.setOrder", func(tx *kernel.Tx, current Arrangement) error {
		if !order.Valid() {
			return invalid("order", ProblemOrder)
		}
		return saveTiles(tx, current.Tiles, order)
	})
}

func (s service) Focus(ctx context.Context, focus string) (kernel.Receipt, error) {
	return s.arrange(ctx, "dashboard.focus", func(tx *kernel.Tx, _ Arrangement) error {
		tiles, known := dashlayout.PresetItems(focus)
		if focus == FocusEverything {
			tiles, known = dashlayout.DefaultLayoutItems(), true
		}
		if !known {
			return invalid("focus", ProblemFocus)
		}
		if err := kernel.SetValue(tx, kernel.Values, keyFocus, focus); err != nil {
			return err
		}
		return saveTiles(tx, tiles, dashlayout.ModeCustom)
	})
}

func (s service) Reset(ctx context.Context) (kernel.Receipt, error) {
	return s.arrange(ctx, "dashboard.reset", func(tx *kernel.Tx, current Arrangement) error {
		if err := kernel.SetValue(tx, kernel.Values, keyFocus, FocusEverything); err != nil {
			return err
		}
		return saveTiles(tx, dashlayout.DefaultLayoutItems(), current.Order)
	})
}

func (s service) Resize(ctx context.Context, tileID string, width, height int) (kernel.Receipt, error) {
	return s.arrange(ctx, "dashboard.resize", func(tx *kernel.Tx, current Arrangement) error {
		if !current.has(tileID) || width < 1 || height < 1 {
			return invalid("tile", ProblemTile)
		}
		return store(tx, keyTiles, dashlayout.ResizeItem(current.Tiles, tileID, width, height))
	})
}

func (s service) SetHidden(ctx context.Context, tileIDs []string, hidden bool) (kernel.Receipt, error) {
	return s.arrange(ctx, "dashboard.setHidden", func(tx *kernel.Tx, current Arrangement) error {
		set, added := current.Hidden, false
		for _, id := range tileIDs {
			if !current.has(id) {
				// Showing a tile that is not in the arrangement adds it at the end.
				tile, ok := standardTile(id)
				if !ok {
					return invalid("tile", ProblemTile)
				}
				if !hidden {
					current.Tiles, added = append(current.Tiles, tile), true
				}
			}
			set = set.With(id, hidden)
		}
		if err := store(tx, keyHidden, set); err != nil || !added {
			return err
		}
		return store(tx, keyTiles, current.Tiles)
	})
}

func standardTile(id string) (dashlayout.Item, bool) {
	for _, tile := range dashlayout.DefaultItems() {
		if tile.ID == id {
			return tile, true
		}
	}
	return dashlayout.Item{}, false
}

func (a Arrangement) has(tileID string) bool { return a.Place(tileID) >= 0 }

func (s service) SetImportance(ctx context.Context, tileID string, importance Importance) (kernel.Receipt, error) {
	return s.arrange(ctx, "dashboard.setImportance", func(tx *kernel.Tx, current Arrangement) error {
		if !current.has(tileID) || importance < Low || importance > Highest {
			return invalid("tile", ProblemTile)
		}
		return store(tx, keyTiles, dashlayout.SetImportance(current.Tiles, tileID, int(importance)))
	})
}

func (s service) Configure(ctx context.Context, tileID string, settings widgetcfg.Config) (kernel.Receipt, error) {
	return s.arrange(ctx, "dashboard.configure", func(tx *kernel.Tx, current Arrangement) error {
		if tileID == "" {
			return invalid("tile", ProblemTile)
		}
		all := make(map[string]widgetcfg.Config, len(current.Settings)+1)
		for id, saved := range current.Settings {
			all[id] = saved
		}
		delete(all, tileID)
		if len(settings) > 0 {
			all[tileID] = settings
		}
		return store(tx, keySettings, all)
	})
}

func (s service) AddTile(ctx context.Context, tile NewTile) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "dashboard.addTile", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if !dashlayout.IsCustomID(tile.ID) || tile.Width < 1 || tile.Height < 1 {
			return invalid("tile", ProblemTile)
		}
		current, err := arrangement(tx)
		if err != nil {
			return err
		}
		item := dashlayout.Item{ID: tile.ID, ColSpan: tile.Width, RowSpan: tile.Height}
		if spec := tile.Spec; spec != nil {
			if spec.ID != tile.ID || spec.Validate() != nil {
				return invalid("tile", ProblemTile)
			}
			if err := kernel.Put(tx, kernel.Placements, domain.Placement{
				SchemaVersion: domain.WidgetSpecVersion, ID: tile.ID, Surface: surface, Spec: *spec, Layout: item,
			}); err != nil {
				return err
			}
		}
		if err := store(tx, keyHidden, current.Hidden.With(tile.ID, false)); err != nil {
			return err
		}
		if current.has(tile.ID) {
			return store(tx, keyTiles, dashlayout.ResizeItem(current.Tiles, tile.ID, tile.Width, tile.Height))
		}
		return store(tx, keyTiles, append(current.Tiles, item))
	}})
}

func (s service) RemoveTile(ctx context.Context, tileID string) (kernel.Receipt, error) {
	if !dashlayout.IsCustomID(tileID) {
		return s.SetHidden(ctx, []string{tileID}, true)
	}
	return s.k.Do(ctx, kernel.Command{Name: "dashboard.removeTile", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		current, err := arrangement(tx)
		if err != nil {
			return err
		}
		if _, err := kernel.Delete(tx, kernel.Placements, surface+"/"+tileID); err != nil {
			return err
		}
		if err := store(tx, keyHidden, current.Hidden.With(tileID, false)); err != nil {
			return err
		}
		return store(tx, keyTiles, slices.DeleteFunc(current.Tiles, func(tile dashlayout.Item) bool { return tile.ID == tileID }))
	}})
}
