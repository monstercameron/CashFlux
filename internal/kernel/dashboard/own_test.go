// SPDX-License-Identifier: MIT

package dashboard_test

import (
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
	"github.com/monstercameron/CashFlux/internal/tiles"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

func own(t *testing.T, api dashboard.API, member string) dashboard.Page {
	t.Helper()
	page, err := api.Page(t.Context(), dashboard.View{MemberID: member})
	if err != nil {
		t.Fatal(err)
	}
	return page
}

func TestTheHouseholdsOwnTiles(t *testing.T) {
	f, api := fresh(t)
	ctx, ok := t.Context(), done(t)
	if page := own(t, api, ""); len(page.Own) != 0 || page.OwnFailed != nil {
		t.Errorf("nobody made a tile: %+v, %v", page.Own, page.OwnFailed)
	}

	figure := domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: "us:worth", Kind: domain.KindKPI, Title: "What we have", Scalar: &domain.ScalarBind{Expr: "net_worth"}}
	unknown := domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: "us:odd", Kind: domain.KindNative, Title: "Odd", NativeID: "something"}
	list := tiles.Tile{ID: "us:list", Title: "Cafés", Width: dashboard.Full, Kind: tiles.Records}
	stored, err := list.Record()
	if err != nil {
		t.Fatal(err)
	}
	// It was a figure and small when it was placed, and became a list in Studio.
	kerneltest.Seed(t, f, kernel.Placements, stored, list.OnHome(dashboard.Small))
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"})
	ok(api.AddTile(ctx, dashboard.NewTile{ID: "us:worth", Spec: &figure, Width: 1, Height: 1}))
	ok(api.AddTile(ctx, dashboard.NewTile{ID: "us:odd", Spec: &unknown, Width: 1, Height: 1}))
	ok(api.PinView(ctx, "us:pin", "view-1", "Eating out"))
	ok(api.SetHidden(ctx, []string{"us:pin"}, true))

	every, wide := []int{dashboard.Small, dashboard.Half, dashboard.Full}, []int{dashboard.Half, dashboard.Full}
	want := map[string]dashboard.OwnTile{
		"us:worth": {Title: "What we have", Widths: every, Width: dashboard.Small},
		"us:list":  {Title: "Cafés", Widths: wide, Width: dashboard.Half},
		"us:pin":   {Title: "Eating out", Widths: every, Width: dashboard.Half, Pinned: &dashboard.PinnedView{ViewID: "view-1"}},
		"us:odd":   {Title: "Odd", Width: dashboard.Small, Broken: true},
	}
	for _, member := range []string{"", "ana"} {
		page := own(t, api, member)
		if !reflect.DeepEqual(page.Own, want) || page.OwnFailed != nil {
			t.Errorf("for %q: %+v, %v", member, page.Own, page.OwnFailed)
		}
	}
	for id, refused := range map[string][]int{"us:list": {dashboard.Small, 3}, "us:odd": {dashboard.Small}, "us:worth": {3}, "us:pin": {0}} {
		for _, width := range refused {
			if _, err := api.Resize(ctx, id, width, 1); !errors.Is(err, kernel.ErrInvalid) {
				t.Errorf("%s in width %d: %v", id, width, err)
			}
		}
	}
	ok(api.Resize(ctx, "us:list", dashboard.Full, 1))
	ok(api.Resize(ctx, "us:worth", dashboard.Half, 1))
	if got := own(t, api, "").Own; got["us:list"].Width != dashboard.Full || got["us:worth"].Width != dashboard.Half {
		t.Errorf("after new widths: %+v", got)
	}
	if a := arrangement(t, api); a.Place("us:odd") < 0 || !a.Hidden.IsHidden("us:pin") || a.Tiles[a.Place("us:pin")].ColSpan != dashboard.Half {
		t.Errorf("the arrangement: %+v", a)
	}

	ok(api.SetHidden(ctx, []string{"us:pin"}, false))
	ok(api.RemoveTile(ctx, "us:pin"))
	if _, there := own(t, api, "").Own["us:pin"]; there {
		t.Error("a pinned view that was deleted is still offered")
	}
}

// A view that the old dashboard pinned is stored as the old screen wrote it.
func TestAViewPinnedOnTheOldDashboard(t *testing.T) {
	f, api := fresh(t)
	var spec domain.WidgetSpec
	raw := `{"schemaVersion":1,"id":"us:old","kind":"native","title":"Trips","nativeId":"savedview","settings":{"viewId":"v7"}}`
	if err := json.Unmarshal([]byte(raw), &spec); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Placements, domain.Placement{SchemaVersion: domain.WidgetSpecVersion, ID: "us:old", Surface: "dashboard", Spec: spec,
		Layout: dashlayout.Item{ID: "us:old", ColSpan: 2, RowSpan: 1}})
	got := own(t, api, "").Own
	if tile := got["us:old"]; len(got) != 1 || tile.Title != "Trips" || tile.Pinned == nil || tile.Pinned.ViewID != "v7" {
		t.Errorf("%+v", got)
	}
}

// A figure of the old dashboard with a formula of its own is a tile before anything has stored it. It
// was called broken until then, and could not be made small again.
func TestAnOldFigureThatIsNotStoredYet(t *testing.T) {
	for name, first := range map[string]func(*testing.T, *kerneltest.Fixture, dashboard.API){
		"a visit": func(t *testing.T, _ *kerneltest.Fixture, api dashboard.API) { done(t)(api.Visit(t.Context())) },
		"a visit of a member who may only look": func(t *testing.T, f *kerneltest.Fixture, api dashboard.API) {
			f.Identity.Become(domain.RoleViewer)
			done(t)(api.Visit(t.Context()))
		},
		"a change": func(t *testing.T, _ *kerneltest.Fixture, api dashboard.API) {
			done(t)(api.Resize(t.Context(), "us:kpi-assets", dashboard.Small, 1))
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := fresh(t)
			old := dashboard.NewOld(f.Kernel)
			done(t)(old.Configure(t.Context(), "kpi-assets", widgetcfg.Config{"formula": "assets - 500"}))
			tile := dashboard.OwnTile{Title: "assets - 500", Widths: []int{dashboard.Small, dashboard.Half, dashboard.Full}, Width: dashboard.Small, Unsaved: true}
			for _, unsaved := range []bool{true, false} {
				tile.Unsaved = unsaved
				page := own(t, api, "")
				if want := map[string]dashboard.OwnTile{"us:kpi-assets": tile}; !reflect.DeepEqual(page.Own, want) || page.OwnFailed != nil {
					t.Fatalf("got %+v, %v, want %+v", page.Own, page.OwnFailed, want)
				}
				if stored := len(kerneltest.All(t, f, kernel.Placements)); stored != map[bool]int{true: 0, false: 1}[unsaved] {
					t.Fatalf("%d tiles are stored", stored)
				}
				if unsaved {
					first(t, f, api)
				}
			}
		})
	}
}

// Home has to open when a tile from Studio cannot be read.
// One damaged tile took all tiles of Studio off Home (#783).
func TestADamagedTileTakesNothingElseAway(t *testing.T) {
	f, api := fresh(t)
	ctx, ok := t.Context(), done(t)
	placed := func(id, surface, title, graph string, width int) domain.Placement {
		return domain.Placement{SchemaVersion: domain.WidgetSpecVersion, ID: id, Surface: surface, Layout: dashlayout.Item{ID: id, ColSpan: width, RowSpan: 1},
			Spec: domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: id, Kind: domain.KindBuilder, Title: title, Graph: json.RawMessage(graph)}}
	}
	sound := tiles.Tile{ID: "us:sound", Title: "Cafés", Width: dashboard.Half, Kind: tiles.Records}
	record, err := sound.Record()
	if err != nil {
		t.Fatal(err)
	}
	damaged := placed("us:bad", tiles.Surface, "What we owe", `"no tile"`, dashboard.Full)
	kerneltest.Seed(t, f, kernel.Placements, record, sound.OnHome(dashboard.Half),
		damaged, placed("us:bad", "dashboard", "An older form", `{}`, dashboard.Full),
		placed("us:nameless", tiles.Surface, " ", `"no tile"`, dashboard.Small), placed("us:nameless", "dashboard", "", `{}`, dashboard.Small),
		placed("us:old", "dashboard", "Of an earlier version", `"no card"`, dashboard.Half))
	ok(api.PinView(ctx, "us:pin", "view-1", "Eating out"))

	want := map[string]dashboard.OwnTile{
		"us:sound":    {Title: "Cafés", Widths: []int{dashboard.Half, dashboard.Full}, Width: dashboard.Half},
		"us:bad":      {Title: "What we owe", Width: dashboard.Full, Broken: true},
		"us:nameless": {Title: "—", Width: dashboard.Small, Broken: true},
		"us:old":      {Title: "Of an earlier version", Width: dashboard.Half, Broken: true},
		"us:pin":      {Title: "Eating out", Widths: []int{dashboard.Small, dashboard.Half, dashboard.Full}, Width: dashboard.Half, Pinned: &dashboard.PinnedView{ViewID: "view-1"}},
	}
	page := own(t, api, "")
	if !reflect.DeepEqual(page.Own, want) || page.OwnFailed != nil {
		t.Errorf("%+v, %v\nwant %+v", page.Own, page.OwnFailed, want)
	}
	places := arrangement(t, api)
	for id := range want {
		if places.Place(id) < 0 {
			t.Errorf("%s has lost its place", id)
		}
	}
	if _, err := api.Resize(ctx, "us:bad", dashboard.Half, 1); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("a damaged tile got another width: %v", err)
	}

	ok(api.RemoveTile(ctx, "us:bad"))
	delete(want, "us:bad")
	if page := own(t, api, ""); !reflect.DeepEqual(page.Own, want) || arrangement(t, api).Place("us:bad") >= 0 {
		t.Errorf("after it was taken off: %+v", page.Own)
	}
	left := slices.DeleteFunc(kerneltest.All(t, f, kernel.Placements), func(p domain.Placement) bool { return p.ID != "us:bad" })
	if len(left) != 1 || !reflect.DeepEqual(left[0], damaged) {
		t.Errorf("what Studio stored of it changed: %+v", left)
	}
}

func TestPinningAView(t *testing.T) {
	f, api := fresh(t)
	ctx, ok := t.Context(), done(t)
	views := func(want ...string) {
		t.Helper()
		if got, err := api.PinnedViews(ctx); err != nil || !slices.Equal(got, want) {
			t.Errorf("pinned are %q, want %q, %v", got, want, err)
		}
	}
	places := func(want int) {
		t.Helper()
		if n := len(kerneltest.All(t, f, kernel.Placements)); n != want {
			t.Errorf("%d tiles are stored, want %d", n, want)
		}
	}
	views()
	ok(api.PinView(ctx, "us:one", "trips", "Trips"))
	ok(api.PinView(ctx, "us:two", "shoes", "Shoes"))
	views("trips", "shoes")

	// Two open windows pin the same view: there is one tile, and it stays as somebody left it.
	ok(api.Resize(ctx, "us:one", dashboard.Small, 1))
	ok(api.PinView(ctx, "us:again", "trips", "Trips"))
	views("trips", "shoes")
	places(2)
	if a := arrangement(t, api); a.Place("us:again") >= 0 || a.Tiles[a.Place("us:one")].ColSpan != dashboard.Small {
		t.Errorf("pinned twice: %+v", a.Tiles)
	}

	ok(api.SetHidden(ctx, []string{"us:one"}, true))
	views("shoes")
	ok(api.PinView(ctx, "us:again", "trips", "Trips"))
	views("trips", "shoes")
	places(2)

	receipt, err := api.UnpinView(ctx, "trips")
	ok(receipt, err)
	views("shoes")
	places(1)
	if _, err := f.Kernel.Undo(ctx, receipt); err != nil {
		t.Fatal(err)
	}
	views("trips", "shoes")
	ok(api.UnpinView(ctx, "nothing"))
	views("trips", "shoes")

	for name, pin := range map[string][3]string{
		"no view": {"us:x", "", "X"}, "a standard tile": {"worth", "x", "X"}, "a tile that is there": {"us:two", "x", "X"},
	} {
		if _, err := api.PinView(ctx, pin[0], pin[1], pin[2]); !errors.Is(err, kernel.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.PinView(ctx, "us:x", "x", "X"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a member who may only look pinned a view: %v", err)
	}
	if _, err := api.UnpinView(ctx, "trips"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a member who may only look took a view off: %v", err)
	}
}

// The old dashboard could have the same view twice. Both go together.
func TestAViewThatWasPinnedTwice(t *testing.T) {
	f, api := fresh(t)
	for _, id := range []string{"us:a", "us:b"} {
		spec := domain.WidgetSpec{SchemaVersion: domain.WidgetSpecVersion, ID: id, Kind: domain.KindNative, Title: "Trips", NativeID: "savedview", Settings: map[string]string{"viewId": "trips"}}
		kerneltest.Seed(t, f, kernel.Placements, domain.Placement{SchemaVersion: domain.WidgetSpecVersion, ID: id, Surface: "dashboard", Spec: spec,
			Layout: dashlayout.Item{ID: id, ColSpan: 2, RowSpan: 1}})
	}
	if got, err := api.PinnedViews(t.Context()); err != nil || !slices.Equal(got, []string{"trips"}) {
		t.Errorf("%q, %v", got, err)
	}
	done(t)(api.SetHidden(t.Context(), []string{"us:a"}, true))
	done(t)(api.PinView(t.Context(), "us:c", "trips", "Trips"))
	if a := arrangement(t, api); !a.Hidden.IsHidden("us:a") || a.Place("us:c") >= 0 {
		t.Errorf("one of the two shows already: %+v", a)
	}
	done(t)(api.UnpinView(t.Context(), "trips"))
	if n := len(kerneltest.All(t, f, kernel.Placements)); n != 0 {
		t.Errorf("%d of the two are left", n)
	}
}
