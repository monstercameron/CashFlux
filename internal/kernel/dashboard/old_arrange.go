// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetvis"
)

func (s oldService) Arrangement(ctx context.Context) (Arrangement, error) {
	return kernel.Query(ctx, s.k, oldArrangement)
}

func oldArrangement(r kernel.Reader) (Arrangement, error) {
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

// oldShownTiles returns the settings of every tile that is on the dashboard and not hidden.
func oldShownTiles(r kernel.Reader) (map[string]widgetcfg.Config, error) {
	a, err := oldArrangement(r)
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
func (s oldService) arrange(ctx context.Context, name string, plan func(*kernel.Tx, Arrangement) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		current, err := oldArrangement(tx)
		if err != nil {
			return err
		}
		return plan(tx, current)
	}})
}

func (s oldService) Move(ctx context.Context, tileID string, place int) (kernel.Receipt, error) {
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

func (s oldService) SetOrder(ctx context.Context, order dashlayout.Mode) (kernel.Receipt, error) {
	return s.arrange(ctx, "dashboard.setOrder", func(tx *kernel.Tx, current Arrangement) error {
		if !order.Valid() {
			return invalid("order", ProblemOrder)
		}
		return saveTiles(tx, current.Tiles, order)
	})
}

func (s oldService) Focus(ctx context.Context, focus string) (kernel.Receipt, error) {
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

func (s oldService) Reset(ctx context.Context) (kernel.Receipt, error) {
	return s.arrange(ctx, "dashboard.reset", func(tx *kernel.Tx, current Arrangement) error {
		if err := kernel.SetValue(tx, kernel.Values, keyFocus, FocusEverything); err != nil {
			return err
		}
		return saveTiles(tx, dashlayout.DefaultLayoutItems(), current.Order)
	})
}

func (s oldService) Resize(ctx context.Context, tileID string, width, height int) (kernel.Receipt, error) {
	return s.arrange(ctx, "dashboard.resize", func(tx *kernel.Tx, current Arrangement) error {
		if !current.has(tileID) || width < 1 || height < 1 {
			return invalid("tile", ProblemTile)
		}
		return store(tx, keyTiles, dashlayout.ResizeItem(current.Tiles, tileID, width, height))
	})
}

func (s oldService) SetHidden(ctx context.Context, tileIDs []string, hidden bool) (kernel.Receipt, error) {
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

func (s oldService) SetImportance(ctx context.Context, tileID string, importance Importance) (kernel.Receipt, error) {
	return s.arrange(ctx, "dashboard.setImportance", func(tx *kernel.Tx, current Arrangement) error {
		if !current.has(tileID) || importance < Low || importance > Highest {
			return invalid("tile", ProblemTile)
		}
		return store(tx, keyTiles, dashlayout.SetImportance(current.Tiles, tileID, int(importance)))
	})
}

func (s oldService) Configure(ctx context.Context, tileID string, settings widgetcfg.Config) (kernel.Receipt, error) {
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

func (s oldService) AddTile(ctx context.Context, tile NewTile) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "dashboard.addTile", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if !dashlayout.IsCustomID(tile.ID) || tile.Width < 1 || tile.Height < 1 {
			return invalid("tile", ProblemTile)
		}
		current, err := oldArrangement(tx)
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

func (s oldService) RemoveTile(ctx context.Context, tileID string) (kernel.Receipt, error) {
	if !dashlayout.IsCustomID(tileID) {
		return s.SetHidden(ctx, []string{tileID}, true)
	}
	return s.k.Do(ctx, kernel.Command{Name: "dashboard.removeTile", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		current, err := oldArrangement(tx)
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

func (s oldService) RemindToConfirm(ctx context.Context, reminder Reminder) (Reminded, error) {
	var taskID string
	receipt, err := s.k.Do(ctx, kernel.Command{Name: "dashboard.remindToConfirm", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		title := strings.TrimSpace(reminder.Title)
		if reminder.ID == "" || title == "" {
			return invalid("reminder", ProblemReminder)
		}
		tasks, err := kernel.List(tx, kernel.Tasks)
		if err != nil {
			return err
		}
		for _, task := range tasks {
			if task.ID == reminder.ID || task.Source == domain.SourceNudge && task.Status == domain.StatusOpen && task.Title == title {
				taskID = task.ID
				return nil
			}
		}
		taskID = reminder.ID
		return kernel.Put(tx, kernel.Tasks, domain.Task{
			ID: reminder.ID, Title: title, Status: domain.StatusOpen,
			Priority: domain.PriorityMedium, Source: domain.SourceNudge,
		})
	}})
	if err != nil {
		return Reminded{}, err
	}
	return Reminded{Receipt: receipt, TaskID: taskID}, nil
}
