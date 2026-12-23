// SPDX-License-Identifier: MIT

package made_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/tiles"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// madeUp is a widget as the forms of earlier versions could save it, with what a tile has to say for it.
type madeUp struct {
	widget domain.PageWidget
	// says is the content of the tile, "" for a widget that no tile can say.
	says string
	// doubt is what the tile has to be unsure about, or nil.
	doubt *tiles.Doubt
	// small is true when the tile can be a quarter wide.
	small bool
}

// content says what a tile shows, whatever it is called and however wide it is.
func content(t tiles.Tile) string {
	out := fmt.Sprintf("%s %s", t.Kind, t.Time)
	for _, line := range t.Lines {
		out += fmt.Sprintf(" %s as %s", line.Formula, line.Shown)
	}
	switch t.Kind {
	case tiles.Records:
		out += fmt.Sprintf(" %s, %d, account %q, tag %q, order %q", t.List.Of, t.List.Rows, t.List.AccountID, t.List.Tag, t.List.Order)
	case tiles.Charted:
		out += fmt.Sprintf(" %s, %d", t.Chart.Over, t.Chart.Months)
	case tiles.Note:
		out += " " + t.Text
	case tiles.Picture, tiles.Table:
		out += " " + t.File.ID
	}
	return out
}

func pick[T any](r *rand.Rand, from ...T) T { return from[r.IntN(len(from))] }

// times are the times a widget could be set to, by what was stored.
var times = map[string]tiles.Time{"": tiles.OnPage, "this-month": tiles.ThisMonth, "last-month": tiles.LastMonth, "this-year": tiles.ThisYear}

// listing is what a list says. One of transactions without a time of its own shows those of any day.
func listing(time tiles.Time, of string, rows int, account, tag, order string) string {
	if of == tiles.Transactions && time == tiles.OnPage {
		time = tiles.AnyTime
	}
	return content(tiles.Tile{Kind: tiles.Records, Time: time, List: tiles.List{Of: of, Rows: rows, AccountID: account, Tag: tag, Order: order}})
}

// makeUp returns any widget.
func makeUp(r *rand.Rand, id string) madeUp {
	period := pick(r, slices.Sorted(maps.Keys(times))...)
	time, formula, account := times[period], pick(r, "income", "income - expense", "net_worth / 2", "savings_rate"), pick(r, "", "", "bank")
	format := pick(r, "currency", "percent", "number")
	shown := map[string]string{"percent": tiles.AsPercent}[format]
	if shown == "" {
		shown = tiles.AsNumber
	}
	out := madeUp{widget: domain.PageWidget{ID: id, Title: "Widget " + id, Config: widgetcfg.Config{}}}
	w := &out.widget
	set := func(key, value string) {
		if value != "" {
			w.Config[key] = value
		}
	}
	set("_period", period)
	figure := func(formula, shown string) {
		out.small, out.says = true, content(tiles.Tile{Kind: tiles.Figure, Time: time, Lines: []tiles.Line{{Formula: formula, Shown: shown}}})
	}
	chart := func(over string, months int) {
		out.says = content(tiles.Tile{Kind: tiles.Charted, Time: time, Chart: tiles.Chart{Over: over, Months: months}})
	}
	// all notes that a widget was about one account and that its tile cannot be.
	all := func() {
		if set("_account", account); account != "" {
			out.doubt = &tiles.Doubt{About: tiles.DoubtAccount, Was: "Bank"}
		}
	}
	switch r.IntN(12) {
	case 0:
		text := pick(r, "Sell more", "# Plan\n\n- pack", "{{income}} came in", "<b>x</b>")
		w.Type, out.says = "text", content(tiles.Tile{Kind: tiles.Note, Time: time, Text: text})
		set("text", text)
	case 1:
		w.Type, w.Binding.Expr = "kpi", formula
		set("format", format)
		figure(formula, shown)
	case 2:
		tag := pick(r, "", "trip")
		if w.Type, w.Binding.Source = "list", "transactions"; tag != "" {
			w.Binding.Filter = "tag:" + tag
		}
		set("_account", account)
		out.says = listing(time, tiles.Transactions, 5, account, tag, "")
	case 3:
		w.Type, w.Binding.Source = "list", pick(r, tiles.Budgets, tiles.Goals, tiles.Tasks)
		out.says = listing(time, w.Binding.Source, 5, "", "", "")
	case 4:
		w.Type, w.Binding.Source = "list", tiles.Accounts
		out.says = listing(time, tiles.Accounts, 5, "", "", "")
		all()
	case 5:
		w.Type = "chart"
		chart(tiles.OverWorth, 6)
	case 6:
		w.Type, w.Binding.ArtifactID = pick(r, "image", "table"), "file"
		kind := map[string]tiles.Kind{"image": tiles.Picture, "table": tiles.Table}[w.Type]
		out.says = content(tiles.Tile{Kind: kind, Time: time, File: tiles.File{ID: "file"}})
	case 7:
		w.Type, w.Binding.Source = "component", pick(r, "attention", "smart-digest", "forecast", "highlight")
	case 8:
		w.Type, w.Binding.Source = "component", pick(r, "kpi-networth", "kpi-income")
		set("formula", formula)
		set("format", format)
		figure(formula, shown)
		all()
	case 9:
		months := 3 + r.IntN(60)
		w.Type, w.Binding.Source = "component", "trend"
		set("months", strconv.Itoa(months))
		chart(tiles.OverWorth, months)
		all()
	case 10:
		count := 3 + r.IntN(18)
		w.Type, w.Binding.Source = "component", "recent"
		set("count", strconv.Itoa(count))
		set("_account", account)
		out.says = listing(time, tiles.Transactions, count, account, "", "")
	default:
		designed(r, &out)
	}
	if len(w.Config) == 0 {
		w.Config = nil
	}
	return out
}

// designed makes a widget the designer made. It had no time or account of its own on a page.
func designed(r *rand.Rand, out *madeUp) {
	w, rows := &out.widget, 1+r.IntN(100)
	w.Type, w.Config = "list", nil
	order := pick(r, []struct {
		source, of, arg, now string
		same                 bool
	}{
		{"transactions", tiles.Transactions, "", "", true}, {"transactions", tiles.Transactions, "-date", "", true},
		{"transactions-full", tiles.Transactions, "date", "oldest", true}, {"transactions", tiles.Transactions, "-amount", "largest", false},
		{"budgets", tiles.Budgets, "-percent", "", true}, {"budgets", tiles.Budgets, "percent", "", false}, {"budgets", tiles.Budgets, "name", "name", true},
		{"accounts", tiles.Accounts, "-balance", "largest", true}, {"accounts", tiles.Accounts, "balance", "largest", false},
		{"bills", tiles.Bills, "due", "", true}, {"spending-breakdown", tiles.Categories, "-amount", "largest", true}, {"bills", tiles.Bills, "-name", "name", false},
	}...)
	pipeline := &domain.Pipeline{Source: domain.Source{Kind: domain.SourceCollection, Collection: order.source}}
	if order.arg != "" {
		pipeline.Transform = append(pipeline.Transform, domain.Transform{Kind: domain.TransformSort, Arg: order.arg})
	}
	pipeline.Transform = append(pipeline.Transform, domain.Transform{Kind: domain.TransformLimit, N: rows})
	w.Spec = &domain.WidgetSpec{Kind: domain.KindList, Pipeline: pipeline}
	if out.says = listing(tiles.OnPage, order.of, rows, "", "", order.now); !order.same {
		out.doubt = &tiles.Doubt{About: tiles.DoubtOrder, Was: order.arg}
	}
}

// standing is a widget with the width it has as a tile, or its place among those no tile can say.
type standing struct {
	madeUp
	width int
}

// arranged puts widgets on a page: some with a place, in any order, and the others behind them.
func arranged(r *rand.Rand) (page domain.CustomPage, shown []standing, left []string) {
	page = domain.CustomPage{ID: "old", Name: "Old", Slug: "old"}
	all := make([]madeUp, r.IntN(9))
	for i := range all {
		all[i] = makeUp(r, "w"+strconv.Itoa(i))
		page.Widgets = append(page.Widgets, all[i].widget)
	}
	stand := func(m madeUp, columns int) {
		if m.says == "" {
			left = append(left, m.widget.ID)
			return
		}
		width := tiles.Half
		switch {
		case columns >= 4:
			width = tiles.Full
		case columns < 2 && m.small:
			width = tiles.Small
		}
		shown = append(shown, standing{m, width})
	}
	placed := map[int]bool{}
	for _, i := range r.Perm(len(all)) {
		if r.IntN(4) == 0 {
			continue
		}
		placed[i] = true
		columns := 1 + r.IntN(4)
		page.Layout = append(page.Layout, dashlayout.Item{ID: all[i].widget.ID, ColSpan: columns, RowSpan: 1 + r.IntN(2)})
		stand(all[i], columns)
	}
	if r.IntN(3) == 0 {
		page.Layout = append(page.Layout, dashlayout.Item{ID: "gone", ColSpan: 2, RowSpan: 1})
	}
	for i := range all {
		if !placed[i] {
			stand(all[i], 1)
		}
	}
	return page, shown, left
}

// FuzzPagesOfEarlierVersions opens any page that an earlier version could have saved. Every widget
// stands where it did, as wide as it did, and shows what it showed, or says what is not certain. What no
// tile can say is named. Reading changes nothing, and all of it still holds after the page was arranged.
func FuzzPagesOfEarlierVersions(f *testing.F) {
	for seed := range uint64(200) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) {
		r := rand.New(rand.NewPCG(seed, 498))
		page, shown, left := arranged(r)
		fixture := kerneltest.New(t)
		kerneltest.Seed(t, fixture, kernel.Accounts, domain.Account{ID: "bank", Name: "Bank", Class: domain.ClassAsset, Currency: "USD"})
		kerneltest.Seed(t, fixture, kernel.CustomPages, page)
		stored := fixture.Store.Dump()
		check := func(when string) {
			t.Helper()
			h := read(t, fixture)
			now, ok := h.Page("old")
			if !ok || len(now.Tiles) != len(shown) {
				t.Fatalf("%s: %d tiles stand on the page, want %d", when, len(now.Tiles), len(shown))
			}
			for i, want := range shown {
				tile, _ := h.Tile(now.Tiles[i].TileID)
				if id := "pw:old:" + want.widget.ID; tile.ID != id || tile.Title != want.widget.Title || now.Tiles[i].Width != want.width {
					t.Errorf("%s: at %d stands %s %q, %d wide, want %s, %d wide", when, i, tile.ID, tile.Title, now.Tiles[i].Width, id, want.width)
				}
				if got := content(tile); got != want.says {
					t.Errorf("%s: %+v shows\n%s, want\n%s", when, want.widget, got, want.says)
				}
				var doubts []tiles.Doubt
				if want.doubt != nil {
					doubts = append(doubts, *want.doubt)
				}
				if !slices.Equal(tile.Doubts, doubts) {
					t.Errorf("%s: %+v has the doubts %v, want %v", when, want.widget, tile.Doubts, doubts)
				}
			}
			var others []string
			for _, w := range now.Others() {
				others = append(others, w.ID)
			}
			if !slices.Equal(others, left) {
				t.Errorf("%s: %q cannot be shown, want %q", when, others, left)
			}
		}
		check("as it was saved")
		if !reflect.DeepEqual(fixture.Store.Dump(), stored) {
			t.Error("reading changed something")
		}
		if len(shown) == 0 {
			return
		}
		r.Shuffle(len(shown), func(i, j int) { shown[i], shown[j] = shown[j], shown[i] })
		do(t, fixture, func(tx *kernel.Tx, h *made.Household) error {
			now, _ := h.Page("old")
			now.Tiles = nil
			for _, one := range shown {
				now.Tiles = append(now.Tiles, made.Stand{TileID: "pw:old:" + one.widget.ID, Width: one.width})
			}
			return h.SavePage(tx, now)
		})
		check("after it was arranged")
		raw, err := kernel.Query(t.Context(), fixture.Kernel, func(r kernel.Reader) (string, error) {
			value, _, err := kernel.Value(r, kernel.Values, beforeKey)
			return value, err
		})
		var copies map[string]domain.CustomPage
		if err := errors.Join(err, json.Unmarshal([]byte(raw), &copies)); err != nil {
			t.Fatal(err)
		}
		if kept := copies["page/old"]; !reflect.DeepEqual(kept.Widgets, page.Widgets) || !reflect.DeepEqual(kept.Layout, page.Layout) {
			t.Errorf("the copy of the page is %+v, want %+v", kept, page)
		}
	})
}
