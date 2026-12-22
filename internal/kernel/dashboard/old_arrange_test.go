// SPDX-License-Identifier: MIT

package dashboard_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

func empty(t *testing.T) (*kerneltest.Fixture, dashboard.OldAPI) {
	f := kerneltest.New(t)
	return f, dashboard.NewOld(f.Kernel)
}

func arrangement(t *testing.T, api dashboard.API) dashboard.Arrangement {
	t.Helper()
	a, err := api.Arrangement(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func ids(tiles []dashlayout.Item) []string {
	out := make([]string, len(tiles))
	for i, tile := range tiles {
		out[i] = tile.ID
	}
	return out
}

func composed() dashboard.NewTile {
	return dashboard.NewTile{ID: "custom:1", Width: 2, Height: 1, Spec: &domain.WidgetSpec{
		SchemaVersion: domain.WidgetSpecVersion, ID: "custom:1", Title: "Cash", Kind: domain.KindKPI,
		Scalar: &domain.ScalarBind{Expr: "assets"},
	}}
}

// commands are all commands that change the arrangement or a preference.
func commands() map[string]func(context.Context, dashboard.OldAPI) (kernel.Receipt, error) {
	type api = dashboard.OldAPI
	return map[string]func(context.Context, dashboard.OldAPI) (kernel.Receipt, error){
		"move": func(ctx context.Context, a api) (kernel.Receipt, error) {
			return a.Move(ctx, "bills", 0)
		},
		"order": func(ctx context.Context, a api) (kernel.Receipt, error) {
			return a.SetOrder(ctx, dashlayout.ModeAutoImportance)
		},
		"focus": func(ctx context.Context, a api) (kernel.Receipt, error) {
			return a.Focus(ctx, dashlayout.PresetKeys[0])
		},
		"reset":  func(ctx context.Context, a api) (kernel.Receipt, error) { return a.Reset(ctx) },
		"resize": func(ctx context.Context, a api) (kernel.Receipt, error) { return a.Resize(ctx, "bills", 3, 2) },
		"hide": func(ctx context.Context, a api) (kernel.Receipt, error) {
			return a.SetHidden(ctx, []string{"bills", "goals"}, true)
		},
		"importance": func(ctx context.Context, a api) (kernel.Receipt, error) {
			return a.SetImportance(ctx, "bills", dashboard.High)
		},
		"configure": func(ctx context.Context, a api) (kernel.Receipt, error) {
			return a.Configure(ctx, "trend", widgetcfg.Config{"months": "12"})
		},
		"dismiss setup": func(ctx context.Context, a api) (kernel.Receipt, error) { return a.DismissSetup(ctx) },
		"visit":         func(ctx context.Context, a api) (kernel.Receipt, error) { return a.Visit(ctx) },
		"caught up":     func(ctx context.Context, a api) (kernel.Receipt, error) { return a.CaughtUp(ctx) },
		"add tile":      func(ctx context.Context, a api) (kernel.Receipt, error) { return a.AddTile(ctx, composed()) },
		"remind": func(ctx context.Context, a api) (kernel.Receipt, error) {
			done, err := a.RemindToConfirm(ctx, dashboard.Reminder{ID: "task", Title: "Confirm balances"})
			return done.Receipt, err
		},
	}
}

func TestEveryCommandIsRepeatableAtomicAndUndoable(t *testing.T) {
	for name, run := range commands() {
		t.Run(name, func(t *testing.T) {
			f, api := empty(t)
			before := f.Store.Dump()
			f.Store.FailCommits(errors.New("disk full"))
			if _, err := run(t.Context(), api); err == nil {
				t.Fatal("the failure was hidden")
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Fatal("a failed command changed the dataset")
			}
			f.Store.FailCommits(nil)
			receipt, err := run(t.Context(), api)
			if err != nil || !receipt.Changed() {
				t.Fatalf("changed %v, %v", receipt.Changed(), err)
			}
			after := f.Store.Dump()
			if again, err := run(t.Context(), api); err != nil || again.Changed() || !reflect.DeepEqual(after, f.Store.Dump()) {
				t.Fatalf("a repeated submit changed the dataset: %v", err)
			}
			if _, err := f.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Fatal("undo left something behind")
			}
		})
	}
}

func TestViewersArrangeButDoNotEditRecords(t *testing.T) {
	refused := map[string]bool{"add tile": true, "remind": true}
	for name, run := range commands() {
		t.Run(name, func(t *testing.T) {
			f, api := empty(t)
			f.Identity.Become(domain.RoleViewer)
			_, err := run(t.Context(), api)
			if refused[name] != errors.Is(err, kernel.ErrForbidden) {
				t.Errorf("got %v", err)
			}
		})
	}
}

func TestBadInput(t *testing.T) {
	unnamed := composed()
	unnamed.ID, unnamed.Spec.ID = "bills", "bills"
	mixed := composed()
	mixed.ID = "custom:2"
	type run func(context.Context, dashboard.OldAPI) error
	drop := func(_ kernel.Receipt, err error) error { return err }
	tests := map[string]struct {
		run  run
		want string
	}{
		"move":      {func(ctx context.Context, a dashboard.OldAPI) error { return drop(a.Move(ctx, "bills", 99)) }, dashboard.ProblemTile},
		"mixed ids": {func(ctx context.Context, a dashboard.OldAPI) error { return drop(a.AddTile(ctx, mixed)) }, dashboard.ProblemTile},
		"order":     {func(ctx context.Context, a dashboard.OldAPI) error { return drop(a.SetOrder(ctx, "random")) }, dashboard.ProblemOrder},
		"focus":     {func(ctx context.Context, a dashboard.OldAPI) error { return drop(a.Focus(ctx, "nothing")) }, dashboard.ProblemFocus},
		"hide": {func(ctx context.Context, a dashboard.OldAPI) error {
			return drop(a.SetHidden(ctx, []string{"gone"}, false))
		}, dashboard.ProblemTile},
		"size":       {func(ctx context.Context, a dashboard.OldAPI) error { return drop(a.Resize(ctx, "bills", 0, 1)) }, dashboard.ProblemTile},
		"importance": {func(ctx context.Context, a dashboard.OldAPI) error { return drop(a.SetImportance(ctx, "bills", 101)) }, dashboard.ProblemTile},
		"configure":  {func(ctx context.Context, a dashboard.OldAPI) error { return drop(a.Configure(ctx, "", nil)) }, dashboard.ProblemTile},
		"add":        {func(ctx context.Context, a dashboard.OldAPI) error { return drop(a.AddTile(ctx, unnamed)) }, dashboard.ProblemTile},
		"remind": {func(ctx context.Context, a dashboard.OldAPI) error {
			_, err := a.RemindToConfirm(ctx, dashboard.Reminder{ID: "x"})
			return err
		}, dashboard.ProblemReminder},
		"period": {func(ctx context.Context, a dashboard.OldAPI) error {
			_, err := a.OldPage(ctx, dashboard.OldView{})
			return err
		}, dashboard.ProblemPeriod},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			f, api := empty(t)
			var refused *kernel.InvalidError
			if err := test.run(t.Context(), api); !errors.As(err, &refused) || refused.Problems[0].Code != test.want {
				t.Fatalf("got %v, want %s", err, test.want)
			}
			if len(f.Store.Dump()) != 0 {
				t.Error("rejected input was saved")
			}
		})
	}
}

func TestStandardArrangement(t *testing.T) {
	_, api := empty(t)
	a := arrangement(t, api)
	if !reflect.DeepEqual(a.Tiles, dashlayout.DefaultLayoutItems()) || a.Order != dashlayout.ModeCustom || a.Focus != dashboard.FocusEverything {
		t.Errorf("got %+v", a)
	}
}

func TestDamagedPreferencesFallBack(t *testing.T) {
	f, api := empty(t)
	for _, key := range []string{"cashflux:layout", "cashflux:layout-mode", "cashflux:hidden-widgets", "cashflux:widget-config", "cashflux:dash-preset"} {
		set(t, f, key, "{broken")
	}
	a := arrangement(t, api)
	if !reflect.DeepEqual(a.Tiles, dashlayout.DefaultLayoutItems()) || len(a.Hidden)+len(a.Settings) != 0 || a.Focus != dashboard.FocusEverything {
		t.Errorf("got %+v", a)
	}
}

func set(t *testing.T, f *kerneltest.Fixture, key, value string) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.set", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, key, value)
	}}); err != nil {
		t.Fatal(err)
	}
}

func TestSwitchingToTheOwnOrderKeepsWhatIsOnScreen(t *testing.T) {
	_, api := empty(t)
	must(t)(api.SetImportance(t.Context(), "bills", dashboard.Highest))
	must(t)(api.SetOrder(t.Context(), dashlayout.ModeAutoImportance))
	shown := ids(arrangement(t, api).Tiles)
	if slices.Index(shown, "bills") > 1 {
		t.Fatalf("the most important tiles are not first: %v", shown)
	}
	must(t)(api.SetOrder(t.Context(), dashlayout.ModeCustom))
	if got := ids(arrangement(t, api).Tiles); !slices.Equal(got, shown) {
		t.Errorf("tiles moved from %v to %v", shown, got)
	}
}

func must(t *testing.T) func(kernel.Receipt, error) {
	return func(_ kernel.Receipt, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
}

func TestImportance(t *testing.T) {
	_, api := empty(t)
	a := arrangement(t, api)
	for tile, want := range map[string]dashboard.Importance{
		"attention": dashboard.Highest, "health": dashboard.High, "todo": dashboard.Normal, "freshness": dashboard.Low, "gone": dashboard.Normal,
	} {
		if got := a.Importance(tile); got != want {
			t.Errorf("%s: %d, want %d", tile, got, want)
		}
	}
}

func TestFocusKeepsExactlyItsTiles(t *testing.T) {
	_, api := empty(t)
	for _, focus := range dashlayout.PresetKeys {
		must(t)(api.Focus(t.Context(), focus))
		want, _ := dashlayout.PresetItems(focus)
		if a := arrangement(t, api); a.Focus != focus || !slices.Equal(ids(a.Tiles), ids(want)) {
			t.Errorf("%s: got %s with %v", focus, a.Focus, ids(a.Tiles))
		}
	}
	must(t)(api.Focus(t.Context(), dashboard.FocusEverything))
	if a := arrangement(t, api); !slices.Equal(ids(a.Tiles), ids(dashlayout.DefaultLayoutItems())) {
		t.Errorf("got %v", ids(a.Tiles))
	}
}

func TestShowingATileThatIsNotInTheArrangementAddsIt(t *testing.T) {
	_, api := empty(t)
	must(t)(api.Focus(t.Context(), dashlayout.PresetKeys[1]))
	have := ids(arrangement(t, api).Tiles)
	var absent string
	for _, tile := range dashlayout.DefaultItems() {
		if !slices.Contains(have, tile.ID) {
			absent = tile.ID
		}
	}
	must(t)(api.SetHidden(t.Context(), []string{absent}, false))
	if got := ids(arrangement(t, api).Tiles); !slices.Equal(got, append(have, absent)) {
		t.Errorf("got %v", got)
	}
}

func TestConfigureReplacesAndRestores(t *testing.T) {
	_, api := empty(t)
	must(t)(api.Configure(t.Context(), "trend", widgetcfg.Config{"months": "12"}))
	must(t)(api.Configure(t.Context(), "recent", widgetcfg.Config{"count": "3"}))
	must(t)(api.Configure(t.Context(), "trend", nil))
	if got := arrangement(t, api).Settings; !reflect.DeepEqual(got, map[string]widgetcfg.Config{"recent": {"count": "3"}}) {
		t.Errorf("got %v", got)
	}
}

func TestComposedTiles(t *testing.T) {
	f, api := empty(t)
	before := ids(arrangement(t, api).Tiles)
	must(t)(api.AddTile(t.Context(), composed()))
	a := arrangement(t, api)
	if last := a.Tiles[len(a.Tiles)-1]; last.ID != "custom:1" || last.ColSpan != 2 || a.Specs["custom:1"].Title != "Cash" {
		t.Fatalf("got %+v", a)
	}
	must(t)(api.RemoveTile(t.Context(), "custom:1"))
	if got := ids(arrangement(t, api).Tiles); !slices.Equal(got, before) || len(kerneltest.All(t, f, kernel.Placements)) != 0 {
		t.Errorf("something of the tile is left: %v", got)
	}
	must(t)(api.RemoveTile(t.Context(), "bills"))
	if a := arrangement(t, api); !a.Hidden.IsHidden("bills") || !slices.Contains(ids(a.Tiles), "bills") {
		t.Error("removing a standard tile must hide it")
	}
}

func TestAddingATileAgainChangesItInItsPlace(t *testing.T) {
	_, api := empty(t)
	card := dashboard.NewTile{ID: "card:1", Width: 1, Height: 1}
	must(t)(api.AddTile(t.Context(), card))
	must(t)(api.Move(t.Context(), "card:1", 3))
	must(t)(api.SetHidden(t.Context(), []string{"card:1"}, true))
	order := ids(arrangement(t, api).Tiles)
	card.Width = 3
	must(t)(api.AddTile(t.Context(), card))
	a := arrangement(t, api)
	place := slices.Index(order, "card:1")
	if !slices.Equal(ids(a.Tiles), order) || a.Tiles[place].ColSpan != 3 || a.Hidden.IsHidden("card:1") || len(a.Specs) != 0 {
		t.Errorf("got %+v", a)
	}
}

func TestMoveKeepsHiddenTiles(t *testing.T) {
	_, api := empty(t)
	must(t)(api.AddTile(t.Context(), composed()))
	must(t)(api.SetHidden(t.Context(), []string{"custom:1", "goals"}, true))
	before := ids(arrangement(t, api).Tiles)
	must(t)(api.Move(t.Context(), before[0], 4))
	want := append(append(slices.Clone(before[1:5]), before[0]), before[5:]...)
	if got := ids(arrangement(t, api).Tiles); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Whatever tiles are saved come back in the same order and size, unknown composed ones included.
func FuzzArrangeRoundTrip(f *testing.F) {
	f.Add([]byte{3, 1, 2, 9, 200})
	f.Add([]byte{0})
	f.Fuzz(func(t *testing.T, seed []byte) {
		standard := dashlayout.DefaultItems()
		var tiles []dashlayout.Item
		seen := map[string]bool{}
		for i, b := range seed {
			tile := dashlayout.Item{ID: "custom:" + string(rune('a'+i%26)), ColSpan: 1 + int(b)%4, RowSpan: 1 + i%4}
			if b%3 != 0 {
				tile.ID = standard[int(b)%len(standard)].ID
			}
			if !seen[tile.ID] {
				seen[tile.ID] = true
				tiles = append(tiles, tile)
			}
		}
		if len(tiles) == 0 {
			return
		}
		fixture, api := empty(t)
		raw, err := json.Marshal(tiles)
		if err != nil {
			t.Fatal(err)
		}
		set(t, fixture, "cashflux:layout", string(raw))
		must(t)(api.Resize(t.Context(), tiles[0].ID, 4, 4))
		tiles[0].ColSpan, tiles[0].RowSpan = 4, 4
		kept := slices.DeleteFunc(arrangement(t, api).Tiles, func(tile dashlayout.Item) bool { return !seen[tile.ID] })
		if !reflect.DeepEqual(kept, tiles) {
			t.Errorf("saved %v, got %v", tiles, kept)
		}
	})
}
