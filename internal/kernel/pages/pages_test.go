// SPDX-License-Identifier: MIT

package pages_test

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

func day(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

// household has three pages, of which the first is from before tiles were shared, two tiles of Studio
// and one on Home. It is March 18.
func household(t *testing.T) (*kerneltest.Fixture, pages.API) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "bank", Name: "Bank", Currency: "USD"}, domain.Account{ID: "abroad", Name: "Abroad", Currency: "CHF"})
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "pay", AccountID: "bank", Date: day(time.March, 2), Amount: money.New(300_000, "USD")},
		domain.Transaction{ID: "rent", AccountID: "bank", Date: day(time.March, 3), Amount: money.New(-200_050, "USD")},
		domain.Transaction{ID: "before", AccountID: "bank", Date: day(time.February, 3), Amount: money.New(-7_000, "USD")})
	kerneltest.Seed(t, f, kernel.Molecules,
		domain.Molecule{Name: "shop_kept", Title: "Kept in the shop", Formula: "income - expense"},
		domain.Molecule{Name: "share", Title: "Share", Formula: "expense / income * 100", Shown: "percent"})
	kerneltest.Seed(t, f, kernel.CustomPages,
		domain.CustomPage{ID: "shop", Name: "Shop", Slug: "shop", Order: 0, Widgets: []domain.PageWidget{
			{ID: "note", Type: "text", Title: "Plan", Config: map[string]string{"text": "Sell more"}},
			{ID: "kept", Type: "kpi", Title: "Kept", Binding: domain.WidgetBinding{Expr: "income - expense"}},
			{ID: "alerts", Type: "component", Binding: domain.WidgetBinding{Source: "attention"}},
		}, Layout: []dashlayout.Item{{ID: "alerts", ColSpan: 2, RowSpan: 1}, {ID: "kept", ColSpan: 1, RowSpan: 2}, {ID: "note", ColSpan: 4, RowSpan: 1}}},
		domain.CustomPage{ID: "trip", Name: "Trip", Slug: "trip", Order: 1, Hidden: true, Layout: []dashlayout.Item{{ID: "us:cost", ColSpan: 2, RowSpan: 1}}},
		domain.CustomPage{ID: "car", Name: "Car", Slug: "car", Order: 2})
	for _, tile := range []tiles.Tile{
		{ID: "us:cost", Title: "cost", Kind: tiles.Figure, Width: tiles.Small, Lines: []tiles.Line{{Formula: "expense"}}},
		{ID: "us:list", Title: "Bills", Kind: tiles.Records, Width: tiles.Full, List: tiles.List{Of: tiles.Bills, Rows: 5}},
	} {
		record, err := tile.Record()
		if err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, f, kernel.Placements, record)
	}
	kerneltest.Seed(t, f, kernel.Placements, tiles.Tile{ID: "us:cost", Title: "cost"}.OnHome(tiles.Half))
	return f, pages.New(f.Kernel)
}

func page(t *testing.T, api pages.API, slug string) pages.Page {
	t.Helper()
	p, err := api.Page(t.Context(), slug)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func list(t *testing.T, api pages.API) []pages.Row {
	t.Helper()
	l, err := api.List(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return l.Pages
}

func row(t *testing.T, api pages.API, id string) pages.Row {
	t.Helper()
	rows := list(t, api)
	at := slices.IndexFunc(rows, func(r pages.Row) bool { return r.ID == id })
	if at < 0 {
		t.Fatalf("there is no page %s", id)
	}
	return rows[at]
}

func edit(t *testing.T, api pages.API, id string, change func(*pages.Edit)) error {
	t.Helper()
	r := row(t, api, id)
	e := pages.Edit{Draft: r.Draft, Stamp: r.Stamp}
	change(&e)
	_, err := api.Edit(t.Context(), e)
	return err
}

func problems(err error) []string {
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		return nil
	}
	var out []string
	for _, p := range invalid.Problems {
		out = append(out, p.Field+" "+p.Code)
	}
	return out
}

func must(t *testing.T) func(kernel.Receipt, error) kernel.Receipt {
	return func(receipt kernel.Receipt, err error) kernel.Receipt {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return receipt
	}
}

func standing(p pages.Page) string {
	var out []string
	for _, tile := range p.Tiles {
		out = append(out, tile.Title+":"+string(rune('0'+tile.Width)))
	}
	return strings.Join(out, " ")
}

func TestThePage(t *testing.T) {
	f, api := household(t)
	p := page(t, api, " SHOP ")
	if p.ID != "shop" || p.Name != "Shop" || p.Slug != "shop" || !p.CanEdit || p.Opening.State != pages.NoOpening || !slices.Equal(p.Left, []pages.Left{{Part: "attention"}}) {
		t.Errorf("got %+v", p)
	}
	if got := standing(p); got != "Kept:1 Plan:4" {
		t.Errorf("on it stand %s", got)
	}
	want := []pages.Tile{
		{ID: "us:list", Title: "Bills", Width: pages.Full, Widths: []pages.Width{pages.Half, pages.Full}},
		{ID: "us:cost", Title: "cost", Width: pages.Small, Widths: []pages.Width{pages.Small, pages.Half, pages.Full}, Elsewhere: true},
	}
	if !reflect.DeepEqual(p.Others, want) {
		t.Errorf("the others are %+v", p.Others)
	}
	if p := page(t, api, "trip"); standing(p) != "cost:2" || !p.Tiles[0].Elsewhere || len(p.Others) != 3 {
		t.Errorf("a hidden page is %+v", p)
	}
	for _, slug := range []string{"", "nowhere"} {
		if _, err := api.Page(t.Context(), slug); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("the address %q gives %v", slug, err)
		}
	}
	f.Identity.Become(domain.RoleViewer)
	if page(t, api, "shop").CanEdit {
		t.Error("a member who may only look can edit")
	}
}

func TestTheList(t *testing.T) {
	_, api := household(t)
	rows := list(t, api)
	for i, want := range []pages.Row{
		{Draft: pages.Draft{ID: "shop", Name: "Shop"}, Slug: "shop", Tiles: 2, Below: "trip"},
		{Draft: pages.Draft{ID: "trip", Name: "Trip", Hidden: true}, Slug: "trip", Tiles: 1, Above: "shop", Below: "car"},
		{Draft: pages.Draft{ID: "car", Name: "Car"}, Slug: "car", Above: "trip"},
	} {
		if want.Stamp = rows[i].Stamp; !reflect.DeepEqual(rows[i], want) || want.Stamp == "" {
			t.Errorf("got %+v, want %+v", rows[i], want)
		}
	}
}

func TestAdd(t *testing.T) {
	f, api := household(t)
	draft := pages.Draft{ID: "new", Name: " My  shop! ", Opening: " Kept {{shop_kept}} ", Hidden: true}
	must(t)(api.Add(t.Context(), draft))
	if again := must(t)(api.Add(t.Context(), draft)); again.Changed() {
		t.Error("adding the same page twice changed something")
	}
	got := row(t, api, "new")
	if got.Slug != "my-shop" || got.Name != "My  shop!" || got.Opening != "Kept {{shop_kept}}" || !got.Hidden || got.Above != "car" || got.Tiles != 0 {
		t.Errorf("got %+v", got)
	}
	draft.Name = "Another"
	if _, err := api.Add(t.Context(), draft); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("another page with its id: %v", err)
	}
	// Names that differ can still make the same address.
	must(t)(api.Add(t.Context(), pages.Draft{ID: "new2", Name: "My Shop"}))
	if got := row(t, api, "new2").Slug; got != "my-shop-2" {
		t.Errorf("its address is %s", got)
	}
	if n := len(kerneltest.All(t, f, kernel.CustomPages)); n != 5 {
		t.Errorf("there are %d pages", n)
	}
}

func TestWhatIsRefused(t *testing.T) {
	_, api := household(t)
	for _, c := range []struct {
		name, opening string
		want          []string
	}{
		{" ", "", []string{"name " + pages.ProblemName}},
		{strings.Repeat("é", 61), strings.Repeat("é", 201), []string{"name " + pages.ProblemNameLong, "opening " + pages.ProblemOpeningLong}},
		{"sHOP", "{{income +}} {{nothing_like_it}} {{income + accounts}} {{income > 5}} {{income +}}", []string{
			"name " + pages.ProblemNameTaken, "opening " + pages.ProblemOpening, "opening " + pages.ProblemOpening, "opening " + pages.ProblemOpening, "opening " + pages.ProblemOpening}},
		{strings.Repeat("é", 60), "{{income / 0}} and {{income", nil},
	} {
		_, err := api.Add(t.Context(), pages.Draft{ID: "x", Name: c.name, Opening: c.opening})
		if got := problems(err); !slices.Equal(got, c.want) {
			t.Errorf("%q: got %v (%v), want %v", c.name, got, err, c.want)
		}
	}
}

// TestARenamedPageKeepsItsOldAddresses fails when a new name breaks the links that lead to a page (#610).
func TestARenamedPageKeepsItsOldAddresses(t *testing.T) {
	_, api := household(t)
	for _, name := range []string{"Store", "Corner store", "Shop"} {
		if err := edit(t, api, "shop", func(e *pages.Edit) { e.Name = name }); err != nil {
			t.Fatal(err)
		}
	}
	for _, slug := range []string{"shop", "Store", "corner-store"} {
		if p := page(t, api, slug); p.ID != "shop" || p.Slug != "shop" {
			t.Errorf("%s leads to %s at %s", slug, p.ID, p.Slug)
		}
	}
	// A page that has an address now wins over one that had it.
	if err := edit(t, api, "car", func(e *pages.Edit) { e.Name = "Store" }); err != nil {
		t.Fatal(err)
	}
	if p := page(t, api, "store"); p.ID != "car" {
		t.Errorf("the address leads to %s", p.ID)
	}
	// Two pages had it: the one that gave it up last wins.
	if err := edit(t, api, "car", func(e *pages.Edit) { e.Name = "Van" }); err != nil {
		t.Fatal(err)
	}
	if p := page(t, api, "store"); p.ID != "car" {
		t.Errorf("the address leads to %s", p.ID)
	}
	must(t)(api.Remove(t.Context(), "car"))
	if p := page(t, api, "store"); p.ID != "shop" {
		t.Errorf("without that page the address leads to %s", p.ID)
	}
	if _, err := api.Page(t.Context(), "van"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("the address of a deleted page gives %v", err)
	}
}

func TestEdit(t *testing.T) {
	f, api := household(t)
	opened := row(t, api, "trip")
	must(t)(api.PutTile(t.Context(), "trip", "us:list")) // is no conflict
	must(t)(api.Edit(t.Context(), pages.Edit{Draft: pages.Draft{ID: "trip", Name: "Trip", Opening: "{{income}}"}, Stamp: opened.Stamp}))
	if got := row(t, api, "trip"); got.Slug != "trip" || got.Hidden || got.Tiles != 2 || got.Opening != "{{income}}" {
		t.Errorf("got %+v", got)
	}
	if _, err := api.Edit(t.Context(), pages.Edit{Draft: opened.Draft, Stamp: opened.Stamp}); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("a form from before: %v", err)
	}
	if _, err := api.Edit(t.Context(), pages.Edit{Draft: pages.Draft{ID: "gone", Name: "x"}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a page that is gone: %v", err)
	}
	if err := edit(t, api, "trip", func(e *pages.Edit) { e.Name = "Car" }); !slices.Equal(problems(err), []string{"name " + pages.ProblemNameTaken}) {
		t.Errorf("the name of another page: %v", err)
	}
	// What was there before a rule came stays when something else is changed.
	kerneltest.Seed(t, f, kernel.CustomPages, domain.CustomPage{ID: "old", Name: "Car", Slug: "car-2", Order: 9, Opening: "{{gone}}"})
	if err := edit(t, api, "old", func(e *pages.Edit) { e.Hidden = true }); err != nil {
		t.Errorf("a page with a name twice cannot be hidden: %v", err)
	}
}

func TestAddress(t *testing.T) {
	_, api := household(t)
	for _, c := range []struct{ name, id, want string }{
		{" ", "", ""}, {"Süße Shop", "", "s-e-shop"}, {"shop", "", "shop-2"}, {"Shop", "shop", "shop"}, {"SHOP!", "shop", "shop"}, {"Trip", "shop", "trip-2"},
	} {
		if got, err := api.Address(t.Context(), c.name, c.id); err != nil || got != c.want {
			t.Errorf("%q gives %q, %v, want %q", c.name, got, err, c.want)
		}
	}
}

func TestMove(t *testing.T) {
	_, api := household(t)
	order := func() string {
		var out []string
		for _, r := range list(t, api) {
			out = append(out, r.ID)
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct{ id, neighbour, want string }{{"car", "shop", "car shop trip"}, {"car", "trip", "shop trip car"}, {"car", "car", "shop trip car"}} {
		must(t)(api.Move(t.Context(), c.id, c.neighbour))
		if got := order(); got != c.want {
			t.Errorf("%s in the place of %s: %s, want %s", c.id, c.neighbour, got, c.want)
		}
	}
	for _, pair := range [][2]string{{"gone", "car"}, {"car", "gone"}} {
		if _, err := api.Move(t.Context(), pair[0], pair[1]); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%v: %v", pair, err)
		}
	}
}

// TestTiles arranges a page from an earlier version. Its widgets become tiles, a copy is kept, and
// taking one off does not delete it (#610).
func TestTiles(t *testing.T) {
	f, api := household(t)
	ctx, do := t.Context(), must(t)
	do(api.PlaceTile(ctx, "shop", "pw:shop:note", "pw:shop:kept"))
	do(api.PutTile(ctx, "shop", "us:list"))
	if again := do(api.PutTile(ctx, "shop", "us:list")); again.Changed() {
		t.Error("a tile that is there already changed something")
	}
	do(api.ResizeTile(ctx, "shop", "pw:shop:note", pages.Half))
	if again := do(api.ResizeTile(ctx, "shop", "pw:shop:note", pages.Half)); again.Changed() {
		t.Error("the same width changed something")
	}
	if got := standing(page(t, api, "shop")); got != "Plan:2 Kept:1 Bills:4" {
		t.Errorf("on it stand %s", got)
	}
	do(api.TakeOff(ctx, "shop", "pw:shop:kept"))
	p := page(t, api, "shop")
	if standing(p) != "Plan:2 Bills:4" || !slices.ContainsFunc(p.Others, func(o pages.Tile) bool { return o.ID == "pw:shop:kept" && !o.Elsewhere }) {
		t.Errorf("after taking one off: %+v", p)
	}
	do(api.PutTile(ctx, "car", "pw:shop:kept"))
	if got := standing(page(t, api, "car")); got != "Kept:1" {
		t.Errorf("on the other page stand %s", got)
	}
	do(api.Remove(ctx, "shop"))
	if p := page(t, api, "car"); len(p.Others) != 3 {
		t.Errorf("without the page there are %+v", p.Others)
	}
	if kept := f.Store.Dump()["appkv"]["cashflux:studio:before"]; !strings.Contains(kept, "attention") || !strings.Contains(kept, "Sell more") {
		t.Errorf("the copy of the page is %s", kept)
	}
}

// TestPartsNoTileCanShow fails when a part is not named, comes out of order, or goes without a copy.
func TestPartsNoTileCanShow(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	component := func(id, title, source string) domain.PageWidget {
		return domain.PageWidget{ID: id, Type: "component", Title: title, Binding: domain.WidgetBinding{Source: source}}
	}
	kerneltest.Seed(t, f, kernel.CustomPages, domain.CustomPage{ID: "old", Name: "Old", Slug: "old", Order: 3, Widgets: []domain.PageWidget{
		component("loose", "", "forecast"), component("b", " Look here ", "smart-digest"), component("a", "", "attention"),
		{ID: "gap", Type: "component", Spec: &domain.WidgetSpec{Kind: domain.KindSpacer}},
		{ID: "native", Type: "component", Spec: &domain.WidgetSpec{Kind: domain.KindNative, NativeID: "freshness", Title: "Fresh"}},
		{ID: "card", Type: "kpi", Spec: &domain.WidgetSpec{Kind: domain.KindBuilder, Graph: json.RawMessage("7")}},
	}, Layout: []dashlayout.Item{{ID: "a"}, {ID: "gap"}, {ID: "native"}, {ID: "card"}, {ID: "b"}}})
	want := []pages.Left{{Part: "attention"}, {Title: "Fresh", Part: "freshness"}, {Part: "builder"}, {Title: "Look here", Part: "smart-digest"}, {Part: "forecast"}}
	if got := page(t, api, "old").Left; !slices.Equal(got, want) {
		t.Errorf("left are %+v", got)
	}
	do := must(t)
	do(api.PutTile(ctx, "old", "us:list"))
	if got := page(t, api, "old").Left; !slices.Equal(got, want) {
		t.Errorf("after a tile was added, left are %+v", got)
	}
	receipt := do(api.RemoveLeft(ctx, "old"))
	if p := page(t, api, "old"); len(p.Left) != 0 || standing(p) != "Bills:4" {
		t.Errorf("without them the page is %+v", p)
	}
	if kept := f.Store.Dump()["appkv"]["cashflux:studio:before"]; !strings.Contains(kept, "Look here") {
		t.Errorf("the copy of the page is %s", kept)
	}
	do(f.Kernel.Undo(ctx, receipt))
	if got := page(t, api, "old").Left; !slices.Equal(got, want) {
		t.Errorf("after undoing it, left are %+v", got)
	}
	before := f.Store.Dump()["custompages"]
	do(api.RemoveLeft(ctx, "trip"))
	if !maps.Equal(before, f.Store.Dump()["custompages"]) {
		t.Error("a page without such parts was written")
	}
	if _, err := api.RemoveLeft(ctx, "gone"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a page that is gone: %v", err)
	}
}

// TestADamagedTileStaysOnItsPage fails when a tile that cannot be read closes the page or leaves it
// without a word.
func TestADamagedTileStaysOnItsPage(t *testing.T) {
	f, api := household(t)
	ctx := t.Context()
	kerneltest.Seed(t, f, kernel.Placements, domain.Placement{ID: "us:cost", Surface: tiles.Surface, Spec: domain.WidgetSpec{Title: "cost", Graph: json.RawMessage("5")}})
	do := must(t)
	do(api.PutTile(ctx, "trip", "us:list"))
	want := pages.Tile{ID: "us:cost", Title: "cost", Width: pages.Half, Widths: []pages.Width{pages.Half}, Elsewhere: true, Damaged: true}
	if p := page(t, api, "trip"); len(p.Tiles) != 2 || !reflect.DeepEqual(p.Tiles[0], want) {
		t.Errorf("on the page are %+v", p.Tiles)
	}
	if others := page(t, api, "car").Others; slices.ContainsFunc(others, func(o pages.Tile) bool { return o.Damaged }) {
		t.Errorf("another page offers %+v", others)
	}
	if _, err := api.ResizeTile(ctx, "trip", "us:cost", pages.Full); !slices.Equal(problems(err), []string{"width " + pages.ProblemWidth}) {
		t.Errorf("making it wider: %v", err)
	}
	do(api.PlaceTile(ctx, "trip", "us:cost", "us:list"))
	if got := standing(page(t, api, "trip")); got != "Bills:4 cost:2" {
		t.Errorf("after moving it: %s", got)
	}
	do(api.TakeOff(ctx, "trip", "us:cost"))
	if got := standing(page(t, api, "trip")); got != "Bills:4" {
		t.Errorf("after taking it off: %s", got)
	}
}

func TestTilesThatAreNotThere(t *testing.T) {
	_, api := household(t)
	ctx := t.Context()
	for name, call := range map[string]func() (kernel.Receipt, error){
		"put on no page":     func() (kernel.Receipt, error) { return api.PutTile(ctx, "gone", "us:list") },
		"put no tile":        func() (kernel.Receipt, error) { return api.PutTile(ctx, "car", "us:gone") },
		"take off":           func() (kernel.Receipt, error) { return api.TakeOff(ctx, "car", "us:list") },
		"take off no page":   func() (kernel.Receipt, error) { return api.TakeOff(ctx, "gone", "us:list") },
		"place at nothing":   func() (kernel.Receipt, error) { return api.PlaceTile(ctx, "trip", "us:cost", "us:list") },
		"resize another one": func() (kernel.Receipt, error) { return api.ResizeTile(ctx, "trip", "us:list", pages.Full) },
		"remove":             func() (kernel.Receipt, error) { return api.Remove(ctx, "gone") },
	} {
		if _, err := call(); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, width := range []pages.Width{0, 3} {
		if _, err := api.ResizeTile(ctx, "trip", "us:cost", width); !slices.Equal(problems(err), []string{"width " + pages.ProblemWidth}) {
			t.Errorf("a width of %d: %v", width, err)
		}
	}
	if _, err := api.PutTile(ctx, "car", "us:list"); err != nil {
		t.Fatal(err)
	}
	if _, err := api.ResizeTile(ctx, "car", "us:list", pages.Small); !slices.Equal(problems(err), []string{"width " + pages.ProblemWidth}) {
		t.Errorf("a small list: %v", err)
	}
}

func TestOpening(t *testing.T) {
	_, api := household(t)
	usd := func(minor int64) *pages.Value {
		return &pages.Value{Kind: pages.Amount, Money: money.New(minor, "USD")}
	}
	for _, c := range []struct {
		text string
		want pages.Opening
	}{
		{"Hello", pages.Opening{State: pages.Ready, Words: []pages.Words{{Text: "Hello"}}}},
		{"Kept {{shop_kept}}, {{ share }} in {{month}}.", pages.Opening{State: pages.Ready, Words: []pages.Words{
			{Text: "Kept "}, {Value: usd(99_950)}, {Text: ", "}, {Value: &pages.Value{Kind: pages.Percent, Hundredths: 6668}},
			{Text: " in "}, {Value: &pages.Value{Kind: pages.Month, Day: day(time.March, 1)}}, {Text: "."}}}},
		{"{{share / 2}}", pages.Opening{State: pages.Ready, Words: []pages.Words{{Value: &pages.Value{Kind: pages.Number, Hundredths: 3334}}}}},
		{"{{income / (accounts - accounts)}}", pages.Opening{State: pages.Failed}},
		{"{{income * 99999999999999999999}}", pages.Opening{State: pages.Failed}},
	} {
		if err := edit(t, api, "car", func(e *pages.Edit) { e.Opening = c.text }); err != nil {
			t.Fatalf("%s: %v", c.text, err)
		}
		if got := page(t, api, "car").Opening; !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.text, got, c.want)
		}
	}
}

// TestOpeningThatCannotBeShown is about sentences from before their figures were checked, and about
// figures that changed since. An amount without an exchange rate is named and not left out in silence
// (#609).
func TestOpeningThatCannotBeShown(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "chf", AccountID: "abroad", Date: day(time.March, 5), Amount: money.New(-900, "CHF")})
	for text, want := range map[string]pages.Opening{
		"{{gone}} {{income}}": {State: pages.Gone},
		"{{income +}}":        {State: pages.Failed},
		"{{income > 1}}":      {State: pages.Failed},
		"{{expense}}": {State: pages.Ready, Missing: []string{"CHF"}, Words: []pages.Words{
			{Value: &pages.Value{Kind: pages.Amount, Money: money.New(200_050, "USD")}}}},
	} {
		kerneltest.Seed(t, f, kernel.CustomPages, domain.CustomPage{ID: "car", Name: "Car", Slug: "car", Order: 2, Opening: text})
		if got := page(t, api, "car").Opening; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: got %+v, want %+v", text, got, want)
		}
	}
}

// TestOnlyWhoMayEditChangesPages runs every command as a member who may only look (#610).
func TestOnlyWhoMayEditChangesPages(t *testing.T) {
	f, api := household(t)
	trip := row(t, api, "trip")
	f.Identity.Become(domain.RoleViewer)
	before := f.Store.Dump()
	ctx := t.Context()
	for name, call := range map[string]func() (kernel.Receipt, error){
		"add":    func() (kernel.Receipt, error) { return api.Add(ctx, pages.Draft{ID: "x", Name: "x"}) },
		"edit":   func() (kernel.Receipt, error) { return api.Edit(ctx, pages.Edit{Draft: trip.Draft, Stamp: trip.Stamp}) },
		"move":   func() (kernel.Receipt, error) { return api.Move(ctx, "car", "shop") },
		"remove": func() (kernel.Receipt, error) { return api.Remove(ctx, "car") },
		"put":    func() (kernel.Receipt, error) { return api.PutTile(ctx, "car", "us:list") },
		"take":   func() (kernel.Receipt, error) { return api.TakeOff(ctx, "trip", "us:cost") },
		"place":  func() (kernel.Receipt, error) { return api.PlaceTile(ctx, "trip", "us:cost", "us:cost") },
		"resize": func() (kernel.Receipt, error) { return api.ResizeTile(ctx, "trip", "us:cost", pages.Full) },
		"left":   func() (kernel.Receipt, error) { return api.RemoveLeft(ctx, "shop") },
	} {
		if _, err := call(); !errors.Is(err, kernel.ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Error("something was changed")
	}
}

func TestDamagedRecordsAreAnError(t *testing.T) {
	f, api := household(t)
	f.Unreadable("a page that cannot be read")
	f.Store.Write(t, "custompages", "car", 5)
	ctx := t.Context()
	_, onPage := api.Page(ctx, "shop")
	_, inList := api.List(ctx)
	_, inAddress := api.Address(ctx, "x", "")
	_, inAdd := api.Add(ctx, pages.Draft{ID: "x", Name: "x"})
	for name, err := range map[string]error{"page": onPage, "list": inList, "address": inAddress, "add": inAdd} {
		if err == nil {
			t.Errorf("%s says nothing", name)
		}
	}
}

func TestDamagedFiguresAreAnError(t *testing.T) {
	f, api := household(t)
	f.Unreadable("an account that cannot be read")
	kerneltest.Seed(t, f, kernel.CustomPages, domain.CustomPage{ID: "car", Name: "Car", Slug: "car", Opening: "{{income}}"})
	f.Store.Write(t, "accounts", "bank", 5)
	if _, err := api.Page(t.Context(), "car"); err == nil {
		t.Error("the page says nothing")
	}
	if _, err := api.Add(t.Context(), pages.Draft{ID: "x", Name: "x", Opening: "{{income}}"}); err == nil || problems(err) != nil {
		t.Errorf("adding says %v", err)
	}
	if _, err := api.Page(t.Context(), "shop"); err != nil {
		t.Errorf("a page without figures: %v", err)
	}
}

// TestProblemsHaveWording checks that no code would show up raw on a page.
func TestProblemsHaveWording(t *testing.T) {
	for _, code := range []string{pages.ProblemName, pages.ProblemNameLong, pages.ProblemNameTaken, pages.ProblemOpening, pages.ProblemOpeningLong, pages.ProblemWidth} {
		if kerneltext.Say(code) == code {
			t.Errorf("%s has no wording", code)
		}
	}
}

// Creating or deleting a page said nothing when it failed (#635).
func TestAChangeThatCannotBeSavedSaysSo(t *testing.T) {
	f, api := household(t)
	full := errors.New("disk full")
	f.Store.FailCommits(full)
	if receipt, err := api.Add(t.Context(), pages.Draft{ID: "new", Name: "New"}); !errors.Is(err, full) || receipt.Changed() {
		t.Errorf("adding: got %+v and %v", receipt, err)
	}
	if receipt, err := api.Remove(t.Context(), "trip"); !errors.Is(err, full) || receipt.Changed() {
		t.Errorf("deleting: got %+v and %v", receipt, err)
	}
	if rows := list(t, api); !slices.ContainsFunc(rows, func(r pages.Row) bool { return r.ID == "trip" }) || slices.ContainsFunc(rows, func(r pages.Row) bool { return r.ID == "new" }) {
		t.Errorf("got %+v", rows)
	}
}

func TestPreviewOpening(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()
	usd := func(minor int64) *pages.Value {
		return &pages.Value{Kind: pages.Amount, Money: money.New(minor, "USD")}
	}
	for _, c := range []struct {
		name, text string
		want       pages.Opening
	}{
		{"empty", "", pages.Opening{State: pages.NoOpening}},
		{"spaces only", "   \t  ", pages.Opening{State: pages.NoOpening}},
		{"plain text", "  Monthly overview  ", pages.Opening{State: pages.Ready, Words: []pages.Words{{Text: "Monthly overview"}}}},
		{"live household and built-in figures", "Kept {{shop_kept}} of {{income}}.", pages.Opening{State: pages.Ready, Words: []pages.Words{
			{Text: "Kept "}, {Value: usd(99_950)}, {Text: " of "}, {Value: usd(300_000)}, {Text: "."}}}},
		{"unknown figure", "Balance {{does_not_exist}}", pages.Opening{State: pages.Gone}},
		{"cannot compute", "{{income / (accounts - accounts)}}", pages.Opening{State: pages.Failed}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := api.PreviewOpening(t.Context(), c.text)
			if err != nil {
				t.Fatalf("PreviewOpening(%q): %v", c.text, err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("PreviewOpening(%q): got %+v, want %+v", c.text, got, c.want)
			}
		})
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("PreviewOpening mutated the store")
	}
	t.Run("missing exchange rate", func(t *testing.T) {
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "chf", AccountID: "abroad", Date: day(time.March, 5), Amount: money.New(-900, "CHF")})
		got, err := api.PreviewOpening(t.Context(), "Spent {{expense}}")
		want := pages.Opening{State: pages.Ready, Missing: []string{"CHF"}, Words: []pages.Words{
			{Text: "Spent "}, {Value: usd(200_050)}}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v (%v), want %+v", got, err, want)
		}
	})
	// Matches Page.Opening for the same saved sentence.
	if err := edit(t, api, "car", func(e *pages.Edit) { e.Opening = "Kept {{shop_kept}}." }); err != nil {
		t.Fatal(err)
	}
	preview, err := api.PreviewOpening(t.Context(), "Kept {{shop_kept}}.")
	if err != nil {
		t.Fatal(err)
	}
	if got := page(t, api, "car").Opening; !reflect.DeepEqual(preview, got) {
		t.Fatalf("preview %+v differs from saved page opening %+v", preview, got)
	}
}

func TestAddRejectsReservedHomeID(t *testing.T) {
	f, api := household(t)
	before := f.Store.Dump()
	for _, id := range []string{"home", "HOME", " Home "} {
		_, err := api.Add(t.Context(), pages.Draft{ID: id, Name: "My Page"})
		if !errors.Is(err, kernel.ErrInvalid) {
			t.Fatalf("Add(id=%q): got %v, want ErrInvalid", id, err)
		}
		if got := problems(err); !slices.Equal(got, []string{"id " + pages.ProblemNameTaken}) {
			t.Fatalf("Add(id=%q): got problems %v, want [id %s]", id, got, pages.ProblemNameTaken)
		}
	}
	if !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Fatal("rejected Add with reserved home id mutated the store")
	}
	// A page titled "Home" with a normal ID remains valid.
	must(t)(api.Add(t.Context(), pages.Draft{ID: "page-1", Name: "Home"}))
	got := row(t, api, "page-1")
	if got.ID != "page-1" || got.Name != "Home" || got.Slug != "home" {
		t.Fatalf("got %+v, want ID=page-1 Name=Home Slug=home", got)
	}
}

func TestMoveUndoRedo(t *testing.T) {
	f, api := household(t)
	ctx, do := t.Context(), must(t)
	order := func() string {
		var out []string
		for _, r := range list(t, api) {
			out = append(out, r.ID)
		}
		return strings.Join(out, " ")
	}
	beforeMove := f.Store.Dump()
	rec := do(api.Move(ctx, "car", "trip"))
	if got := order(); got != "shop car trip" {
		t.Fatalf("after Move(car, trip): %q", got)
	}
	if r := row(t, api, "car"); r.Above != "shop" || r.Below != "trip" {
		t.Fatalf("car links after move: %+v", r)
	}
	afterMove := f.Store.Dump()
	undone := do(f.Undo(ctx, rec))
	if got := order(); got != "shop trip car" || !reflect.DeepEqual(f.Store.Dump(), beforeMove) {
		t.Fatalf("after Undo: %q", got)
	}
	do(f.Undo(ctx, undone))
	if got := order(); got != "shop car trip" || !reflect.DeepEqual(f.Store.Dump(), afterMove) {
		t.Fatalf("after Redo: %q", got)
	}
	// Unaffected pages (shop) were not written by Move(car, trip), so editing shop does not conflict with undoing Move.
	if err := edit(t, api, "shop", func(e *pages.Edit) { e.Hidden = true }); err != nil {
		t.Fatal(err)
	}
	moveAgain := do(api.Move(ctx, "trip", "car"))
	if err := edit(t, api, "shop", func(e *pages.Edit) { e.Hidden = false }); err != nil {
		t.Fatal(err)
	}
	do(f.Undo(ctx, moveAgain))
	if got := order(); got != "shop car trip" {
		t.Fatalf("after Undo with concurrent edit on unaffected page: %q", got)
	}
	// Stale/deleted neighbor leaves the store untouched.
	do(api.Remove(ctx, "trip"))
	beforeStale := f.Store.Dump()
	if _, err := api.Move(ctx, "car", "trip"); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("Move to deleted neighbour: got %v, want ErrNotFound", err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), beforeStale) {
		t.Fatal("stale Move mutated the store")
	}
}

func TestPlaceTileUndoRedo(t *testing.T) {
	f, api := household(t)
	ctx, do := t.Context(), must(t)
	do(api.PutTile(ctx, "car", "us:cost"))
	do(api.ResizeTile(ctx, "car", "us:cost", pages.Small))
	do(api.PutTile(ctx, "car", "us:list"))
	do(api.ResizeTile(ctx, "car", "us:list", pages.Half))
	do(api.PutTile(ctx, "car", "pw:shop:note"))
	if got := standing(page(t, api, "car")); got != "cost:1 Bills:2 Plan:4" {
		t.Fatalf("setup tiles: %s", got)
	}
	if same := do(api.PlaceTile(ctx, "car", "us:cost", "us:cost")); same.Changed() {
		t.Fatal("placing a tile at its own position changed something")
	}
	beforePlace := f.Store.Dump()
	placeRec := do(api.PlaceTile(ctx, "car", "pw:shop:note", "us:cost"))
	if got := standing(page(t, api, "car")); got != "Plan:4 cost:1 Bills:2" {
		t.Fatalf("after PlaceTile: %s", got)
	}
	afterPlace := f.Store.Dump()
	placeUndone := do(f.Undo(ctx, placeRec))
	if got := standing(page(t, api, "car")); got != "cost:1 Bills:2 Plan:4" || !reflect.DeepEqual(f.Store.Dump(), beforePlace) {
		t.Fatalf("after PlaceTile Undo: %s", got)
	}
	do(f.Undo(ctx, placeUndone))
	if got := standing(page(t, api, "car")); got != "Plan:4 cost:1 Bills:2" || !reflect.DeepEqual(f.Store.Dump(), afterPlace) {
		t.Fatalf("after PlaceTile Redo: %s", got)
	}
	// Stale/removed neighbor leaves the store untouched.
	do(api.TakeOff(ctx, "car", "us:list"))
	beforeStaleTile := f.Store.Dump()
	if _, err := api.PlaceTile(ctx, "car", "us:cost", "us:list"); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("PlaceTile to removed neighbour: got %v, want ErrNotFound", err)
	}
	if !reflect.DeepEqual(f.Store.Dump(), beforeStaleTile) {
		t.Fatal("stale PlaceTile mutated the store")
	}
}
