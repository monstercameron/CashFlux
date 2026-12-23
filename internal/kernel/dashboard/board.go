// SPDX-License-Identifier: MIT

package dashboard

import (
	"context"
	"maps"
	"slices"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetvis"
)

// Arrangement is how the dashboard is laid out.
type Arrangement struct {
	// Tiles are in the order they are shown, hidden ones included. ColSpan is Small, Half or Full.
	Tiles  []dashlayout.Item
	Hidden widgetvis.Set
	// Focus is the ready-made set that was chosen last.
	Focus string
	// Settings are saved options by tile. Options and NeedOptions read them.
	Settings map[string]widgetcfg.Config
	// Specs are the contents of the person's own tiles, by tile.
	Specs map[string]domain.WidgetSpec
	// Order is how the old dashboard sorts its tiles.
	Order dashlayout.Mode
}

// Place returns where a tile is in the arrangement, -1 when it is not there.
func (a Arrangement) Place(tileID string) int {
	return slices.IndexFunc(a.Tiles, func(tile dashlayout.Item) bool { return tile.ID == tileID })
}

func (a Arrangement) has(tileID string) bool { return a.Place(tileID) >= 0 }

// Own reports whether a tile was made by the person. Taking it off the dashboard deletes it.
func (a Arrangement) Own(tileID string) bool { return dashlayout.IsCustomID(tileID) }

// How wide a tile is on a large screen, in quarters of the board.
const (
	Small = 1
	Half  = 2
	Full  = 4
)

// The ready-made sets of tiles.
const (
	FocusEverything = "default"
	FocusPayday     = "payday"
	FocusMonthEnd   = "monthend"
	FocusDebt       = "debt"
	FocusGoals      = "goals"
)

// Focuses returns the ready-made sets in the order they are offered.
func Focuses() []string {
	return []string{FocusEverything, FocusPayday, FocusMonthEnd, FocusDebt, FocusGoals}
}

// focusTiles returns the tiles of a ready-made set in order.
func focusTiles(focus string) []string {
	switch focus {
	case FocusEverything:
		return []string{TileChanges, TileBudgets, TileMonth, TileRecent, TileTasks, TileWorth}
	case FocusPayday:
		return []string{TileBills, TileBudgets, TileGoals, TileAccounts, TileForecast}
	case FocusMonthEnd:
		return []string{TileMonth, TileBreakdown, TileBudgets, TileCashFlow, TileWorth}
	case FocusDebt:
		return []string{TileBills, TileAccounts, TileMonth, TileForecast, TileWorth}
	case FocusGoals:
		return []string{TileGoals, TileForecast, TileTasks, TileWorth}
	}
	return nil
}

// offered are all standard tiles, in the order in which those that are not shown are listed.
func offered() []string {
	return append(focusTiles(FocusEverything), TileBills, TileAccounts, TileBreakdown, TileGoals, TileCashFlow, TileForecast)
}

// The settings of a tile.
const (
	settingRows    = "count"
	settingMonths  = "months"
	settingAtRisk  = "atRisk"
	settingCleared = "cleared"
)

// The values that can be chosen; the first one is standard.
var (
	rowChoices     = []int{5, 3, 10}
	monthChoices   = []int{6, 12, 60}
	billDayChoices = []int{7, 3, 14}
)

// breakdownParts is how many categories are shown before the rest is joined.
const breakdownParts = 5

// Options are what a person can choose about a tile. Each tile uses those that suit it.
type Options struct {
	// Rows is how many rows a list has: 3, 5 or 10.
	Rows int
	// Months is how far back net worth goes: 6, 12 or 60.
	Months int
	// AtRisk limits budgets to those that are near their limit or over it.
	AtRisk bool
	// Cleared counts only cleared transactions in account balances.
	Cleared bool
}

func optionsOf(settings widgetcfg.Config) Options {
	return Options{
		Rows: chosen(settings[settingRows], rowChoices), Months: chosen(settings[settingMonths], monthChoices),
		AtRisk: settings[settingAtRisk] == "true", Cleared: settings[settingCleared] == "true",
	}
}

// Options returns what is chosen for a tile, the standard options included.
func (a Arrangement) Options(tileID string) Options { return optionsOf(a.Settings[tileID]) }

// Settings returns the options as Configure takes them.
func (o Options) Settings() widgetcfg.Config {
	return widgetcfg.Config{
		settingRows: strconv.Itoa(o.Rows), settingMonths: strconv.Itoa(o.Months),
		settingAtRisk: strconv.FormatBool(o.AtRisk), settingCleared: strconv.FormatBool(o.Cleared),
	}
}

// NeedOptions says what Page.Needs lists.
type NeedOptions struct {
	Bills, Budgets, Balances, Tasks, Unfinished bool
	// BillDays is how many days ahead bills are listed: 3, 7 or 14.
	BillDays int
}

// NeedOptions returns what Page.Needs lists.
func (a Arrangement) NeedOptions() NeedOptions {
	settings := a.Settings[TileAttention]
	return NeedOptions{
		Bills: settings["bills"] != "false", Budgets: settings["budgets"] != "false", Balances: settings["stale"] != "false",
		Tasks: settings["tasks"] != "false", Unfinished: settings["unfinished"] != "false",
		BillDays: chosen(settings["billsDays"], billDayChoices),
	}
}

// Settings returns the options as Configure takes them for TileAttention.
func (o NeedOptions) Settings() widgetcfg.Config {
	return widgetcfg.Config{
		"bills": strconv.FormatBool(o.Bills), "budgets": strconv.FormatBool(o.Budgets), "stale": strconv.FormatBool(o.Balances),
		"tasks": strconv.FormatBool(o.Tasks), "unfinished": strconv.FormatBool(o.Unfinished), "billsDays": strconv.Itoa(o.BillDays),
	}
}

// chosen returns the choice nearest to a saved number, and the first one without a number.
func chosen(raw string, choices []int) int {
	number, err := strconv.Atoi(raw)
	if err != nil {
		return choices[0]
	}
	distance := func(choice int) int { return max(choice-number, number-choice) }
	return slices.MinFunc(choices, func(a, b int) int { return distance(a) - distance(b) })
}

// keyBoard is where the arrangement is saved.
const keyBoard = "cashflux:board"

// board is the arrangement as it is saved.
type board struct {
	Tiles    []boardTile                 `json:"tiles"`
	Focus    string                      `json:"focus,omitempty"`
	Settings map[string]widgetcfg.Config `json:"settings,omitempty"`
}

type boardTile struct {
	ID     string `json:"id"`
	Width  int    `json:"width"`
	Hidden bool   `json:"hidden,omitempty"`
}

func (b board) place(tileID string) int {
	return slices.IndexFunc(b.Tiles, func(tile boardTile) bool { return tile.ID == tileID })
}

// standardWidth is how wide a standard tile is until somebody changes it.
func standardWidth(tileID string) int {
	if tileID == TileChanges || tileID == TileWorth {
		return Full
	}
	return Half
}

// focused returns the board with the tiles of a ready-made set and everything else hidden.
func (b board) focused(focus string) board {
	out := board{Focus: focus, Settings: b.Settings}
	for _, id := range focusTiles(focus) {
		out.Tiles = append(out.Tiles, boardTile{ID: id, Width: standardWidth(id)})
	}
	for _, tile := range b.Tiles {
		if out.place(tile.ID) < 0 {
			tile.Hidden = true
			out.Tiles = append(out.Tiles, tile)
		}
	}
	return out
}

// complete adds the tiles that are not in the saved arrangement: standard ones hidden, and the
// person's own ones shown, since somebody has just made them.
func (b board) complete(own []domain.Placement) board {
	b.Tiles = slices.Clone(b.Tiles)
	for _, placement := range own {
		if dashlayout.IsCustomID(placement.ID) && b.place(placement.ID) < 0 {
			b.Tiles = append(b.Tiles, boardTile{ID: placement.ID, Width: widthOf(placement.Layout.ColSpan, Small)})
		}
	}
	for _, id := range offered() {
		if b.place(id) < 0 {
			b.Tiles = append(b.Tiles, boardTile{ID: id, Width: standardWidth(id), Hidden: true})
		}
	}
	return b
}

// widthOf returns the width a number of columns stands for, at least the given one.
func widthOf(columns, least int) int {
	switch {
	case columns >= Full:
		return Full
	case columns >= Half:
		return Half
	}
	return least
}

// readBoard returns the arrangement and the person's own tiles. While it was never saved it follows
// the old dashboard.
func readBoard(r kernel.Reader) (board, []domain.Placement, error) {
	all, err := kernel.List(r, kernel.Placements)
	if err != nil {
		return board{}, nil, err
	}
	own := slices.DeleteFunc(all, func(placement domain.Placement) bool { return placement.Surface != surface })
	saved, err := stored[board](r, keyBoard)
	if err != nil {
		return board{}, nil, err
	}
	if len(saved.Tiles) == 0 {
		old, err := oldArrangement(r)
		if err != nil {
			return board{}, nil, err
		}
		arranged, err := oldArranged(r)
		if err != nil {
			return board{}, nil, err
		}
		var kept []domain.Placement
		saved, kept = translate(old, arranged)
		own = append(own, kept...)
	}
	own = slices.DeleteFunc(own, func(placement domain.Placement) bool { return !dashlayout.IsCustomID(placement.ID) })
	return saved.complete(own), own, nil
}

func arrangement(r kernel.Reader) (Arrangement, error) {
	saved, own, err := readBoard(r)
	if err != nil {
		return Arrangement{}, err
	}
	out := Arrangement{
		Focus: saved.Focus, Hidden: widgetvis.Set{}, Settings: saved.Settings, Order: dashlayout.ModeCustom,
		Specs: make(map[string]domain.WidgetSpec, len(own)),
	}
	if out.Focus == "" {
		out.Focus = FocusEverything
	}
	for _, tile := range saved.Tiles {
		out.Tiles = append(out.Tiles, dashlayout.Item{ID: tile.ID, ColSpan: tile.Width, RowSpan: 1})
		if tile.Hidden {
			out.Hidden[tile.ID] = true
		}
	}
	for _, placement := range own {
		out.Specs[placement.ID] = placement.Spec
	}
	return out, nil
}

// shown returns the settings of the tiles that are on the dashboard.
func (a Arrangement) shown() map[string]widgetcfg.Config {
	out := map[string]widgetcfg.Config{}
	for _, tile := range a.Tiles {
		if !a.Hidden.IsHidden(tile.ID) {
			out[tile.ID] = a.Settings[tile.ID]
		}
	}
	return out
}

func (s service) Arrangement(ctx context.Context) (Arrangement, error) {
	return kernel.Query(ctx, s.k, arrangement)
}

// change runs a command that changes the arrangement. The first one also keeps the tiles that were
// taken over from the old dashboard.
func (s service) change(ctx context.Context, name string, needs kernel.Access, plan func(*kernel.Tx, *board) error) (kernel.Receipt, error) {
	return s.changeOwn(ctx, name, needs, func(tx *kernel.Tx, b *board, _ []domain.Placement) error { return plan(tx, b) })
}

// changeOwn is change for a command that also needs the person's own tiles.
func (s service) changeOwn(ctx context.Context, name string, needs kernel.Access, plan func(*kernel.Tx, *board, []domain.Placement) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: name, Needs: needs, Plan: func(tx *kernel.Tx) error {
		current, own, err := readBoard(tx)
		if err != nil {
			return err
		}
		if err := plan(tx, &current, own); err != nil {
			return err
		}
		if _, err := keep(tx, current, own); err != nil {
			return err
		}
		return store(tx, keyBoard, current)
	}})
}

// keep saves the person's own tiles that are not stored yet, and tells whether there were any.
func keep(tx *kernel.Tx, b board, own []domain.Placement) (kept bool, err error) {
	for _, placement := range own {
		if b.place(placement.ID) < 0 {
			continue
		}
		_, stored, err := kernel.Get(tx, kernel.Placements, surface+"/"+placement.ID)
		if err != nil {
			return false, err
		}
		if stored {
			continue
		}
		if err := kernel.Put(tx, kernel.Placements, placement); err != nil {
			return false, err
		}
		kept = true
	}
	return kept, nil
}

// takeOver saves the arrangement when the old dashboard had figures that are tiles of the
// person's own now. Until then their content exists nowhere else.
func takeOver(tx *kernel.Tx) error {
	current, own, err := readBoard(tx)
	if err != nil {
		return err
	}
	if kept, err := keep(tx, current, own); err != nil || !kept {
		return err
	}
	return store(tx, keyBoard, current)
}

func (s service) Move(ctx context.Context, tileID string, place int) (kernel.Receipt, error) {
	return s.change(ctx, "dashboard.move", kernel.EditOwn, func(_ *kernel.Tx, b *board) error {
		from := b.place(tileID)
		if from < 0 || place < 0 || place >= len(b.Tiles) {
			return invalid("tile", ProblemTile)
		}
		tile := b.Tiles[from]
		b.Tiles = slices.Insert(slices.Delete(b.Tiles, from, from+1), place, tile)
		return nil
	})
}

func (s service) Resize(ctx context.Context, tileID string, width, height int) (kernel.Receipt, error) {
	return s.changeOwn(ctx, "dashboard.resize", kernel.EditOwn, func(tx *kernel.Tx, b *board, own []domain.Placement) error {
		place := b.place(tileID)
		if place < 0 || height != 1 {
			return invalid("tile", ProblemTile)
		}
		suit, err := widths(tx, tileID, own)
		if err != nil {
			return err
		}
		if !slices.Contains(suit, width) {
			return invalid("tile", ProblemTile)
		}
		b.Tiles[place].Width = width
		return nil
	})
}

func (s service) SetHidden(ctx context.Context, tileIDs []string, hidden bool) (kernel.Receipt, error) {
	return s.change(ctx, "dashboard.setHidden", kernel.EditOwn, func(_ *kernel.Tx, b *board) error {
		for _, id := range tileIDs {
			place := b.place(id)
			if place < 0 {
				return invalid("tile", ProblemTile)
			}
			b.Tiles[place].Hidden = hidden
		}
		return nil
	})
}

func (s service) Focus(ctx context.Context, focus string) (kernel.Receipt, error) {
	return s.change(ctx, "dashboard.focus", kernel.EditOwn, func(_ *kernel.Tx, b *board) error {
		if focusTiles(focus) == nil {
			return invalid("focus", ProblemFocus)
		}
		*b = b.focused(focus)
		return nil
	})
}

func (s service) Configure(ctx context.Context, tileID string, settings widgetcfg.Config) (kernel.Receipt, error) {
	return s.change(ctx, "dashboard.configure", kernel.EditOwn, func(_ *kernel.Tx, b *board) error {
		if tileID != TileAttention && b.place(tileID) < 0 {
			return invalid("tile", ProblemTile)
		}
		b.Settings = maps.Clone(b.Settings)
		if b.Settings == nil {
			b.Settings = map[string]widgetcfg.Config{}
		}
		if b.Settings[tileID] = maps.Clone(settings); len(settings) == 0 {
			delete(b.Settings, tileID)
		}
		return nil
	})
}

// NewTile is a composed tile to put on the dashboard. Spec is nil for a designed card, whose
// content is kept with the cards.
type NewTile struct {
	ID            string
	Spec          *domain.WidgetSpec
	Width, Height int
}

func (s service) AddTile(ctx context.Context, tile NewTile) (kernel.Receipt, error) {
	return s.change(ctx, "dashboard.addTile", kernel.EditRecords, func(tx *kernel.Tx, b *board) error {
		if err := tile.valid(); err != nil {
			return err
		}
		if err := tile.save(tx); err != nil {
			return err
		}
		added := boardTile{ID: tile.ID, Width: widthOf(tile.Width, Small)}
		if place := b.place(tile.ID); place >= 0 {
			b.Tiles[place] = added
			return nil
		}
		b.Tiles = append(b.Tiles, added)
		return nil
	})
}

func (t NewTile) valid() error {
	if !dashlayout.IsCustomID(t.ID) || t.Width < 1 || t.Height < 1 || t.Spec != nil && (t.Spec.ID != t.ID || t.Spec.Validate() != nil) {
		return invalid("tile", ProblemTile)
	}
	return nil
}

// save stores the content of a composed tile.
func (t NewTile) save(tx *kernel.Tx) error {
	if t.Spec == nil {
		return nil
	}
	return kernel.Put(tx, kernel.Placements, domain.Placement{
		SchemaVersion: domain.WidgetSpecVersion, ID: t.ID, Surface: surface, Spec: *t.Spec,
		Layout: dashlayout.Item{ID: t.ID, ColSpan: t.Width, RowSpan: t.Height},
	})
}

func (s service) RemoveTile(ctx context.Context, tileID string) (kernel.Receipt, error) {
	if !dashlayout.IsCustomID(tileID) {
		return s.SetHidden(ctx, []string{tileID}, true)
	}
	return s.change(ctx, "dashboard.removeTile", kernel.EditRecords, func(tx *kernel.Tx, b *board) error {
		if _, err := kernel.Delete(tx, kernel.Placements, surface+"/"+tileID); err != nil {
			return err
		}
		b.Tiles = slices.DeleteFunc(b.Tiles, func(tile boardTile) bool { return tile.ID == tileID })
		return nil
	})
}
