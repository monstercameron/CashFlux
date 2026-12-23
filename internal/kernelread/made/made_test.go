// SPDX-License-Identifier: MIT

package made_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/cardgraph"
	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

const beforeKey = "cashflux:studio:before"

// old is a tile of the designer as the dashboard keeps it.
func old(id, title, formula string, columns int) domain.Placement {
	return domain.Placement{
		SchemaVersion: domain.WidgetSpecVersion, ID: id, Surface: "dashboard",
		Spec:   domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: id, Kind: domain.KindKPI, Title: title, Scalar: &domain.ScalarBind{Expr: formula}},
		Layout: dashlayout.Item{ID: id, ColSpan: columns, RowSpan: 1},
	}
}

// earlier is a household that has only used earlier versions: a tile and a card on Home, one of them
// hidden, a card nobody shows, and a page with a widget, one that no tile can say and a tile of Home.
func earlier(t *testing.T) *kerneltest.Fixture {
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = append(c.Reactions, kernel.Hook{Name: "keep", Tables: []string{kernel.Placements.Table()}, Run: made.KeepTaken})
	})
	kerneltest.Seed(t, f, kernel.Placements, old("us:a", "Net worth", "net_worth", 1), old("us:b", "Hidden", "assets", 2), old("goals", "Not mine", "goals", 1))
	kerneltest.Seed(t, f, kernel.Molecules, domain.Molecule{Name: "net_worth", Formula: "assets"})
	card, err := json.Marshal(map[string]cardgraph.Graph{"Card": {Root: "k", Nodes: []cardgraph.Node{
		{ID: "n", Kind: "source.scalar", Props: map[string]string{"name": "income"}}, {ID: "k", Kind: "viz.kpi"}}, Edges: []cardgraph.Edge{{From: cardgraph.PortRef{Node: "n", Port: "out"}, To: cardgraph.PortRef{Node: "k", Port: "value"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	f.Store.Write(t, "appkv", "cashflux:wb-cards", string(card))
	f.Store.Write(t, "appkv", "cashflux:layout", `[{"id":"us:b","c":2},{"id":"us:a","c":1}]`)
	f.Store.Write(t, "appkv", "cashflux:hidden-widgets", `{"us:b":true}`)
	kerneltest.Seed(t, f, kernel.CustomPages, domain.CustomPage{ID: "p", Name: "Shop", Slug: "shop", Widgets: []domain.PageWidget{
		{ID: "w", Type: "text", Config: map[string]string{"text": "Sell more"}}, {ID: "x", Type: "component", Binding: domain.WidgetBinding{Source: "attention"}},
	}, Layout: []dashlayout.Item{{ID: "x", ColSpan: 4}, {ID: "us:a", ColSpan: 2}, {ID: "gone", ColSpan: 1}}})
	return f
}

func read(t *testing.T, f *kerneltest.Fixture) *made.Household {
	t.Helper()
	h, err := kernel.Query(t.Context(), f.Kernel, made.Read)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func do(t *testing.T, f *kerneltest.Fixture, plan func(*kernel.Tx, *made.Household) error) kernel.Receipt {
	t.Helper()
	receipt, err := try(t, f, plan)
	if err != nil {
		t.Fatal(err)
	}
	return receipt
}

func try(t *testing.T, f *kerneltest.Fixture, plan func(*kernel.Tx, *made.Household) error) (kernel.Receipt, error) {
	return f.Do(t.Context(), kernel.Command{Name: "test", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		h, err := made.Read(tx)
		if err != nil {
			return err
		}
		return plan(tx, h)
	}})
}

func ids(stands []made.Stand) string {
	var out []string
	for _, s := range stands {
		out = append(out, s.TileID+"/"+string(rune('0'+s.Width)))
	}
	return strings.Join(out, " ")
}

func TestWhatEarlierVersionsMade(t *testing.T) {
	f := earlier(t)
	before := f.Store.Dump()
	h := read(t, f)
	var titles []string
	for _, tile := range h.Tiles {
		titles = append(titles, tile.ID+" "+tile.Title)
	}
	if want := []string{"wb:Card Card", "us:b Hidden", "us:a Net worth", "pw:p:w Sell more"}; !slices.Equal(titles, want) {
		t.Errorf("the tiles are %v", titles)
	}
	if tile, _ := h.Tile("us:a"); tile.Lines[0].Formula != "net_worth_yours" {
		t.Errorf("its formula does not follow the household's own version: %+v", tile.Lines)
	}
	if got := ids(h.Home); got != "us:a/1" {
		t.Errorf("on Home stand %s", got)
	}
	page, _ := h.Page("p")
	if got := ids(page.Tiles); got != "us:a/2 pw:p:w/2" {
		t.Errorf("on the page stand %s", got)
	}
	if got := h.Boards("us:a"); !slices.Equal(got, []string{made.HomeID, "p"}) {
		t.Errorf("it stands on %v", got)
	}
	if after := f.Store.Dump(); len(after["placements"]) != len(before["placements"]) || after["appkv"][beforeKey] != "" {
		t.Error("reading changed something")
	}
}

// TestTheNewHome reads the arrangement that the new Home saves.
func TestTheNewHome(t *testing.T) {
	f := earlier(t)
	f.Store.Write(t, "appkv", "cashflux:board", `{"set":"own","tiles":[{"id":"us:b","width":4},{"id":"goals","width":2},{"id":"us:a","width":2,"hidden":true}]}`)
	if got := ids(read(t, f).Home); got != "us:b/4" {
		t.Errorf("on Home stand %s", got)
	}
	do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.PlaceOn(tx, "wb:Card", []string{made.HomeID}) })
	do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.PlaceOn(tx, "us:a", []string{made.HomeID, "p"}) })
	if got := ids(read(t, f).Home); got != "us:b/4 wb:Card/2 us:a/1" {
		t.Errorf("on Home stand %s", got)
	}
	do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.PlaceOn(tx, "us:b", nil) })
	h := read(t, f)
	if got := ids(h.Home); got != "wb:Card/2 us:a/1" {
		t.Errorf("on Home stand %s", got)
	}
	if _, ok := h.Tile("us:b"); !ok {
		t.Error("taking a tile off deleted it")
	}
	if raw := f.Store.Dump()["appkv"]["cashflux:board"]; !strings.Contains(raw, `own`) || !strings.Contains(raw, "goals") {
		t.Errorf("the rest of the board is lost: %s", raw)
	}
}

// TestAnEditedTileCountsEverywhere changes a tile of an earlier version. The old one stays stored.
func TestAnEditedTileCountsEverywhere(t *testing.T) {
	f := earlier(t)
	do(t, f, func(tx *kernel.Tx, h *made.Household) error {
		tile, _ := h.Tile("us:a")
		tile.Title, tile.Lines[0].Formula = "Mine", "assets"
		return h.Save(tx, tile)
	})
	h := read(t, f)
	if tile, _ := h.Tile("us:a"); tile.Title != "Mine" || tile.Lines[0].Formula != "assets" || ids(h.Home) != "us:a/1" {
		t.Errorf("got %+v on %s", tile, ids(h.Home))
	}
	if placement, ok, err := kernel.Get(reader{t, f}.placements("dashboard/us:a")); err != nil || !ok || placement.Spec.Scalar == nil {
		t.Errorf("what was stored before is %+v, %v", placement, err)
	}
	// A new tile on Home is called there what it is called now.
	do(t, f, func(tx *kernel.Tx, h *made.Household) error {
		tile := tiles.Tile{ID: "us:new", Title: "First", Kind: tiles.Note, Width: tiles.Half, Text: "x"}
		if err := h.Save(tx, tile); err != nil {
			return err
		}
		if err := h.PlaceOn(tx, tile.ID, []string{made.HomeID}); err != nil {
			return err
		}
		tile.Title = "Second"
		return h.Save(tx, tile)
	})
	if placement, _, err := kernel.Get(reader{t, f}.placements("dashboard/us:new")); err != nil || placement.Spec.Title != "Second" {
		t.Errorf("on Home it is called %q, %v", placement.Spec.Title, err)
	}
}

func TestAPageInItsNewForm(t *testing.T) {
	f := earlier(t)
	do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.PlaceOn(tx, "us:b", []string{"p"}) })
	h := read(t, f)
	page, _ := h.Page("p")
	if got := ids(page.Tiles); got != "us:a/2 pw:p:w/2 us:b/2" {
		t.Errorf("on the page stand %s", got)
	}
	if len(page.Widgets) != 1 || page.Widgets[0].ID != "x" || page.Layout[len(page.Layout)-1].ID != "x" || page.Layout[len(page.Layout)-1].ColSpan != 4 {
		t.Errorf("what no tile can say is %+v in %+v", page.Widgets, page.Layout)
	}
	first := f.Store.Dump()["appkv"][beforeKey]
	if !strings.Contains(first, "Sell more") {
		t.Errorf("the copy is %s", first)
	}
	do(t, f, func(tx *kernel.Tx, h *made.Household) error { return made.KeepBefore(tx, "page/p", "later") })
	if again := f.Store.Dump()["appkv"][beforeKey]; again != first {
		t.Errorf("the first copy was written over: %s", again)
	}
	f.Store.Write(t, "appkv", beforeKey, "[")
	if _, err := try(t, f, func(tx *kernel.Tx, h *made.Household) error { return made.KeepBefore(tx, "page/q", 1) }); err == nil {
		t.Error("copies that cannot be read were written over")
	}
	for _, plan := range []func(*kernel.Tx, *made.Household) error{
		func(tx *kernel.Tx, h *made.Household) error { return h.PlaceOn(tx, "us:b", []string{"gone"}) },
		func(tx *kernel.Tx, h *made.Household) error { return h.TakeOff(tx, "us:b", "gone") },
		func(tx *kernel.Tx, h *made.Household) error { return h.RemovePage(tx, "gone") },
	} {
		if _, err := try(t, f, plan); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("a page that is gone: %v", err)
		}
	}
}

// unsure is a list with an order that lists no longer have.
func unsure() *domain.WidgetSpec {
	return &domain.WidgetSpec{Kind: domain.KindList, Pipeline: &domain.Pipeline{Source: domain.Source{Kind: domain.SourceCollection, Collection: "budgets"},
		Transform: []domain.Transform{{Kind: domain.TransformSort, Arg: "percent"}, {Kind: domain.TransformLimit, N: 8}}}}
}

// TestWhatIsNotCertainStays arranges a page with a widget that cannot be taken over for certain. It
// fails when the widget becomes a tile before somebody looked at it, or when nobody is told.
func TestWhatIsNotCertainStays(t *testing.T) {
	f := earlier(t)
	kerneltest.Seed(t, f, kernel.CustomPages, domain.CustomPage{ID: "q", Name: "Plans", Slug: "plans", Widgets: []domain.PageWidget{
		{ID: "a", Type: "text", Title: "A", Config: map[string]string{"text": "Sure"}}, {ID: "b", Type: "list", Title: "B", Spec: unsure()}}})
	stored := func() domain.CustomPage {
		page, _ := read(t, f).Page("q")
		return page.CustomPage
	}
	told := func(r kernel.Receipt) (out []string) {
		for _, n := range r.Notices {
			out = append(out, n.Code+" "+n.Args[0].(string))
		}
		return out
	}
	receipt := do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.PlaceOn(tx, "us:b", []string{"q"}) })
	if got := told(receipt); !slices.Equal(got, []string{made.NoticePage + " Plans"}) {
		t.Errorf("it says %q", got)
	}
	page, _ := read(t, f).Page("q")
	if len(page.Widgets) != 1 || page.Widgets[0].ID != "b" || page.Widgets[0].Spec == nil || ids(page.Tiles) != "pw:q:a/2 pw:q:b/2 us:b/2" {
		t.Errorf("on it stand %s, and stored are %+v", ids(page.Tiles), page.Widgets)
	}
	if tile, _ := read(t, f).Tile("pw:q:b"); len(tile.Doubts) != 1 || tile.Doubts[0].Was != "percent" || tile.List.Rows != 8 {
		t.Errorf("got %+v", tile)
	}
	// Arranging it again changes nothing about that, and says nothing.
	receipt = do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.TakeOff(tx, "us:b", "q") })
	if got := told(receipt); len(got) != 0 || len(stored().Widgets) != 1 {
		t.Errorf("it says %q", got)
	}
	// Somebody looks at it and saves it.
	do(t, f, func(tx *kernel.Tx, h *made.Household) error {
		tile, _ := h.Tile("pw:q:b")
		tile.Doubts = nil
		if err := h.Save(tx, tile); err != nil {
			return err
		}
		page, _ := h.Page("q")
		return h.SavePage(tx, page)
	})
	if page, _ := read(t, f).Page("q"); len(page.Widgets) != 0 || ids(page.Tiles) != "pw:q:a/2 pw:q:b/2" {
		t.Errorf("on it stand %s, and stored are %+v", ids(page.Tiles), page.Widgets)
	}
}

// TestDoubtsOutliveTheirPlace takes tiles off that nobody has looked at yet. What was stored is copied.
func TestDoubtsOutliveTheirPlace(t *testing.T) {
	f := earlier(t)
	home := old("us:c", "Odd", "", 2)
	home.Spec = *unsure()
	kerneltest.Seed(t, f, kernel.Placements, home)
	kerneltest.Seed(t, f, kernel.CustomPages, domain.CustomPage{ID: "q", Name: "Plans", Slug: "plans", Widgets: []domain.PageWidget{{ID: "b", Type: "list", Title: "B", Spec: unsure()}}})
	receipt := do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.TakeOff(tx, "us:c", made.HomeID) })
	if len(receipt.Notices) != 1 || receipt.Notices[0].Code != made.NoticeTile {
		t.Errorf("it says %+v", receipt.Notices)
	}
	do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.RemovePage(tx, "q") })
	h := read(t, f)
	for _, id := range []string{"us:c", "pw:q:b"} {
		if tile, ok := h.Tile(id); !ok || len(tile.Doubts) != 1 || len(h.Boards(id)) != 0 {
			t.Errorf("%s is %+v", id, tile)
		}
	}
	if kept := f.Store.Dump()["appkv"][beforeKey]; !strings.Contains(kept, "tile/us:c") || !strings.Contains(kept, "page/q") {
		t.Errorf("the copies are %s", kept)
	}
}

// TestOthersAreRemovedWithACopy fails when widgets that no tile can say lose their order, or go without
// a copy of the page.
func TestOthersAreRemovedWithACopy(t *testing.T) {
	f := earlier(t)
	other := func(id, part string) domain.PageWidget {
		return domain.PageWidget{ID: id, Type: "component", Binding: domain.WidgetBinding{Source: part}}
	}
	kerneltest.Seed(t, f, kernel.CustomPages, domain.CustomPage{ID: "q", Name: "Plans", Slug: "plans",
		Widgets: []domain.PageWidget{other("last", "forecast"), other("second", "highlight"), other("first", "freshness")},
		Layout:  []dashlayout.Item{{ID: "first"}, {ID: "second"}}})
	others := func() (out []string) {
		page, _ := read(t, f).Page("q")
		for _, w := range page.Others() {
			out = append(out, w.ID)
		}
		return out
	}
	if got := others(); !slices.Equal(got, []string{"first", "second", "last"}) {
		t.Errorf("in their order they are %q", got)
	}
	remove := func(id string) func(*kernel.Tx, *made.Household) error {
		return func(tx *kernel.Tx, h *made.Household) error { return h.RemoveOthers(tx, id) }
	}
	for range 2 {
		do(t, f, remove("q"))
		if got := others(); len(got) != 0 {
			t.Errorf("there are still %q", got)
		}
	}
	if kept := f.Store.Dump()["appkv"][beforeKey]; !strings.Contains(kept, "page/q") || !strings.Contains(kept, "highlight") {
		t.Errorf("the copies are %s", kept)
	}
	if _, err := try(t, f, remove("gone")); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a page that is gone: %v", err)
	}
}

// TestADeletedPageKeepsItsTiles fails when the tiles of an earlier version go with their page.
func TestADeletedPageKeepsItsTiles(t *testing.T) {
	f := earlier(t)
	do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.RemovePage(tx, "p") })
	h := read(t, f)
	if _, ok := h.Tile("pw:p:w"); !ok || len(h.Pages) != 0 {
		t.Errorf("left are %+v and the pages %+v", h.Tiles, h.Pages)
	}
}

// TestTakenOffHomeByOthers fails when a tile of an earlier version is lost as the dashboard takes it
// off, or comes back after somebody deleted it.
func TestTakenOffHomeByOthers(t *testing.T) {
	f := earlier(t)
	do(t, f, func(tx *kernel.Tx, _ *made.Household) error {
		for _, id := range []string{"dashboard/us:a", "dashboard/goals"} {
			if _, err := kernel.Delete(tx, kernel.Placements, id); err != nil {
				return err
			}
		}
		return nil
	})
	h := read(t, f)
	if tile, ok := h.Tile("us:a"); !ok || tile.Lines[0].Formula != "net_worth_yours" || len(h.Home) != 0 {
		t.Errorf("got %+v, on Home %v", tile, h.Home)
	}
	if _, ok := h.Tile("goals"); ok {
		t.Error("a tile of CashFlux became one of the household's own")
	}
	// Once more, now that it is stored.
	do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.PlaceOn(tx, "us:a", []string{made.HomeID}) })
	do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.TakeOff(tx, "us:a", made.HomeID) })
	if _, ok := read(t, f).Tile("us:a"); !ok {
		t.Error("the tile is gone")
	}
}

func TestADeletedTileIsGoneEverywhere(t *testing.T) {
	f := earlier(t)
	for _, id := range []string{"us:a", "wb:Card", "pw:p:w"} {
		do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.PlaceOn(tx, id, []string{made.HomeID, "p"}) })
		_, err := f.Do(made.Removing(t.Context()), kernel.Command{Name: "test", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			h, err := made.Read(tx)
			if err != nil {
				return err
			}
			return h.Remove(tx, id)
		}})
		if err != nil {
			t.Fatal(err)
		}
		h := read(t, f)
		if _, ok := h.Tile(id); ok || len(h.Boards(id)) != 0 {
			t.Errorf("%s is still there", id)
		}
	}
	if h := read(t, f); len(h.Tiles) != 1 {
		t.Errorf("left are %+v", h.Tiles)
	}
}

func TestStampOf(t *testing.T) {
	a, errA := made.StampOf([]string{"a"})
	b, errB := made.StampOf([]string{"b"})
	if again, err := made.StampOf([]string{"a"}); errors.Join(errA, errB, err) != nil || a == b || a != again || a == "" {
		t.Errorf("the stamps are %q, %q and %q", a, b, again)
	}
	if _, err := made.StampOf(func() {}); err == nil {
		t.Error("what cannot be written has a stamp")
	}
}

// TestADamagedTileTakesNothingElseAway has a tile on Home and on a page whose record cannot be read, and
// one without a title that stands nowhere. It fails when others go with them, when nobody hears of them,
// when an older form steps in, when they lose their place, or when their records change.
func TestADamagedTileTakesNothingElseAway(t *testing.T) {
	f := earlier(t)
	damaged := func(id, title string) domain.Placement {
		return domain.Placement{ID: id, Surface: tiles.Surface, Spec: domain.WidgetSpec{Title: title, Graph: json.RawMessage(`{"lines":5}`)}}
	}
	// us:a is on Home and on the page in the form of an earlier version too.
	kerneltest.Seed(t, f, kernel.Placements, damaged("us:a", "Mine"), damaged("us:z", " "))
	h := read(t, f)
	if want := []made.Unread{{ID: "us:a", Title: "Mine"}, {ID: "us:z", Title: "—"}}; !slices.Equal(h.Unread, want) {
		t.Errorf("not readable are %+v", h.Unread)
	}
	if _, ok := h.Tile("us:a"); ok {
		t.Error("an older form stepped in")
	}
	if _, ok := h.Tile("wb:Card"); !ok || !slices.Equal(h.Boards("us:a"), []string{made.HomeID, "p"}) || len(h.Boards("us:z")) != 0 {
		t.Errorf("there are %+v, and it is on %v", h.Tiles, h.Boards("us:a"))
	}
	record := f.Store.Dump()["placements"]["studio/us:a"]
	before, _ := h.Page("p")
	do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.PlaceOn(tx, "us:b", []string{"p"}) })
	after, _ := read(t, f).Page("p")
	if ids(after.Tiles) != ids(before.Tiles)+" us:b/2" || !strings.Contains(ids(after.Tiles), "us:a/2") {
		t.Errorf("the page had %s and has %s", ids(before.Tiles), ids(after.Tiles))
	}
	do(t, f, func(tx *kernel.Tx, h *made.Household) error { return h.TakeOff(tx, "us:a", made.HomeID) })
	if h := read(t, f); len(h.Home) != 0 || len(h.Unread) != 2 || f.Store.Dump()["placements"]["studio/us:a"] != record {
		t.Errorf("on Home are %s, not readable %+v", ids(h.Home), h.Unread)
	}
	do(t, f, func(tx *kernel.Tx, h *made.Household) error {
		if err := h.Remove(tx, "us:a"); err != nil || len(h.Unread) != 1 {
			t.Errorf("after deleting it there are %+v, %v", h.Unread, err)
		}
		return nil
	})
	if h := read(t, f); len(h.Unread) != 1 || len(h.Boards("us:a")) != 0 {
		t.Errorf("not readable are %+v", h.Unread)
	}
}

func TestDamagedRecordsAreAnError(t *testing.T) {
	for _, table := range []string{"placements", "custompages", "categories", "artifacts", "molecules"} {
		f := earlier(t)
		f.Unreadable("a record that cannot be read")
		f.Store.Write(t, table, "damaged", 5)
		if _, err := kernel.Query(t.Context(), f.Kernel, made.Read); err == nil {
			t.Errorf("a damaged record in %s says nothing", table)
		}
	}
	for _, key := range []string{"cashflux:hidden-widgets", beforeKey, "cashflux:layout", "cashflux:board"} {
		f := earlier(t)
		f.Unreadable("a remembered value that is no text")
		f.Store.Write(t, "appkv", key, 5)
		for _, plan := range []func(*kernel.Tx, *made.Household) error{
			func(tx *kernel.Tx, h *made.Household) error { return h.PlaceOn(tx, "wb:Card", []string{made.HomeID}) },
			func(tx *kernel.Tx, h *made.Household) error { return h.PlaceOn(tx, "us:b", []string{"p"}) },
			func(tx *kernel.Tx, h *made.Household) error { return h.Remove(tx, "us:a") },
		} {
			if _, err := try(t, f, plan); err != nil && f.Store.Dump()["appkv"][key] != "5" {
				t.Errorf("%s: %v, and it was written over", key, err)
			}
		}
	}
	// A damaged arrangement counts as none.
	f := earlier(t)
	f.Store.Write(t, "appkv", "cashflux:layout", "[")
	if got := ids(read(t, f).Home); got != "us:a/1" {
		t.Errorf("on Home stand %s", got)
	}
}

type reader struct {
	t *testing.T
	f *kerneltest.Fixture
}

// placements returns what kernel.Get needs for one placement.
func (r reader) placements(id string) (kernel.Reader, kernel.Collection[domain.Placement], string) {
	r.t.Helper()
	var view kernel.Reader
	if _, err := kernel.Query(r.t.Context(), r.f.Kernel, func(v kernel.Reader) (int, error) { view = v; return 0, nil }); err != nil {
		r.t.Fatal(err)
	}
	return view, kernel.Placements, id
}
