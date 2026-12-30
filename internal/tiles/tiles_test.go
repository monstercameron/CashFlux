// SPDX-License-Identifier: MIT

package tiles

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/cardgraph"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

var names = Names{
	Categories: []domain.Category{{ID: "c1", Name: "Dining out"}, {ID: "Dining out", Name: "Odd"}, {ID: "c2", Name: "Fuel"}, {ID: "c3", Name: "Pay", Kind: domain.KindIncome}},
	Artifacts:  []domain.Artifact{{ID: "photo", Name: "The garden"}},
	Accounts:   []domain.Account{{ID: "a", Name: "Joint"}},
}

func TestTheRecordKeepsEverything(t *testing.T) {
	for _, tile := range []Tile{
		{ID: "us:1", Title: "Left", Kind: Figure, Time: LastMonth, Width: Half, Lines: []Line{{Formula: "income", Shown: AsNumber, Below: "of {{expense}}", Target: "expense", Compare: true}}},
		{ID: "us:2", Title: "Shops", Kind: Stepped, Time: OnPage, Width: Full, Steps: []Step{
			{ID: "a", Kind: Take, Of: Transactions}, {ID: "b", Name: "x", Kind: Former, From: []string{"a"}, Old: &Old{Kind: "data.rule", Props: map[string]string{"any": "gym"}, Inputs: map[string]string{"in": "a"}}}}},
		{ID: "us:3", Title: "Trip", Kind: Charted, Time: ThisYear, Width: Half, Chart: Chart{Over: OverSpending, Tag: "trip", Months: 12}, List: List{Of: Bills, Rows: 3}, Text: "x", File: File{ID: "f"}},
	} {
		record, err := tile.Record()
		if err != nil {
			t.Fatal(err)
		}
		if err := record.Spec.Validate(); err != nil {
			t.Errorf("the store refuses it: %v", err)
		}
		if back, err := FromRecord(record); err != nil || !reflect.DeepEqual(back, tile) {
			t.Errorf("got %+v, %v, want %+v", back, err, tile)
		}
		home := tile.OnHome(Full)
		if err := home.Spec.Validate(); err != nil || !Kept(home) || home.Layout.ColSpan != Full {
			t.Errorf("on Home it is %+v, %v", home, err)
		}
	}
	if _, err := FromRecord(domain.Placement{ID: "x", Spec: domain.WidgetSpec{Graph: json.RawMessage("[")}}); err == nil {
		t.Error("a damaged tile was read")
	}
}

func TestFormulas(t *testing.T) {
	text := "for {{ days_left }} days, {{income}} and {{ open"
	if got, want := Pieces(text), []Piece{{"for ", false}, {"days_left", true}, {" days, ", false}, {"income", true}, {" and {{ open", false}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v", got)
	}
	tile := Tile{
		Lines: []Line{{Formula: "a", Target: "b", Below: "of {{c}}"}, {Formula: "d", Below: "plain"}},
		Chart: Chart{Formula: "e"}, Text: "{{f}} and {{g}}", Steps: []Step{{Formula: "h", Line: Line{Below: "{{i}}", Target: "j"}, Chart: Chart{Formula: "k"}}, {Kind: Keep}},
	}
	if got := tile.Formulas(); !slices.Equal(got, []string{"a", "b", "c", "d", "e", "f", "g", "h", "j", "i", "k"}) {
		t.Errorf("the formulas are %v", got)
	}
	up := tile.EachFormula(strings.ToUpper)
	if up.Lines[0].Below != "of {{C}}" || up.Text != "{{F}} and {{G}}" || up.Steps[0].Formula != "H" || tile.Lines[0].Formula != "a" || tile.Steps[0].Formula != "h" {
		t.Errorf("got %+v from %+v", up, tile)
	}
}

// Every other text stays as it was typed, also the spaces between the braces.
func TestRenameIn(t *testing.T) {
	var record any
	if err := json.Unmarshal([]byte(`{"name":"old","expr":"old + 1","n":3,"texts":["{{ old }} old","{{old"],"deep":{"Target":"old","notes":"{{old/2}}"}}`), &record); err != nil {
		t.Fatal(err)
	}
	RenameIn(record, func(name string) string { return strings.Replace(name, "old", "new", 1) })
	got, err := json.Marshal(record)
	if want := `{"deep":{"Target":"new","notes":"{{new/2}}"},"expr":"new + 1","n":3,"name":"old","texts":["{{ new }} old","{{old"]}`; err != nil || string(got) != want {
		t.Errorf("got %s, %v", got, err)
	}
}

func spec(kind domain.WidgetKind, change func(*domain.WidgetSpec)) domain.WidgetSpec {
	s := domain.WidgetSpec{ID: "us:x", Kind: kind, Title: "T"}
	change(&s)
	return s
}

func series(metric, filter, expr string, months int) func(*domain.WidgetSpec) {
	return func(s *domain.WidgetSpec) {
		s.Pipeline = &domain.Pipeline{Source: domain.Source{Kind: domain.SourceSeries, Series: domain.SeriesSpec{Metric: metric, Filter: filter, Expr: expr, Months: months}}}
	}
}

func costs(filter string) func(*domain.WidgetSpec) {
	return func(s *domain.WidgetSpec) {
		series("flow", filter, "", 0)(s)
		s.Pipeline.Source.Series.Abs = true
	}
}

func records(of string, transforms ...domain.Transform) func(*domain.WidgetSpec) {
	return func(s *domain.WidgetSpec) {
		s.Pipeline = &domain.Pipeline{Source: domain.Source{Kind: domain.SourceCollection, Collection: of}, Transform: transforms}
	}
}

func blocks(all ...domain.Block) func(*domain.WidgetSpec) {
	return func(s *domain.WidgetSpec) {
		s.Content = domain.ContentLayout{Mode: domain.LayoutCustom, Blocks: all}
	}
}

func TestTilesOfTheDesigner(t *testing.T) {
	text := func(s string) domain.Block { return domain.Block{Kind: domain.BlockText, Text: s} }
	figure := func(s string) domain.Block { return domain.Block{Kind: domain.BlockFigure, Bind: s} }
	for name, c := range map[string]struct {
		spec    domain.WidgetSpec
		columns int
		want    Tile
	}{
		"a figure": {spec(domain.KindKPI, func(s *domain.WidgetSpec) {
			s.Scalar = &domain.ScalarBind{Expr: "savings_rate", Format: "percent", Sub: "{{accounts | plural:account}} of {{ income }}"}
			s.Settings = widgetcfg.Config{"_period": "last-month"}
		}), 1, Tile{Kind: Figure, Time: LastMonth, Width: Small, Lines: []Line{{Formula: "savings_rate", Shown: AsPercent, Below: "{{accounts}} of {{income}}"}}}},
		"a list": {spec(domain.KindList, func(s *domain.WidgetSpec) {
			records("spending-breakdown", domain.Transform{Kind: domain.TransformSort, Arg: "-amount"}, domain.Transform{Kind: domain.TransformLimit, N: 20})(s)
			s.Settings = widgetcfg.Config{"_account": "acc", "_period": "this-year"}
		}), 1, Tile{Kind: Records, Time: ThisYear, Width: Half, List: List{Of: Categories, AccountID: "acc", Order: "largest", Rows: 20}}},
		"oldest first":  {spec(domain.KindTable, records("transactions-full", domain.Transform{Kind: domain.TransformSort, Arg: "date"}, domain.Transform{Kind: domain.TransformLimit, N: 2})), 4, Tile{Kind: Records, Time: AnyTime, Width: Full, List: List{Of: Transactions, Order: "oldest", Rows: 2}}},
		"by name":       {spec(domain.KindList, records("accounts", domain.Transform{Kind: domain.TransformSort, Arg: "name"}, domain.Transform{Kind: domain.TransformLimit})), 3, Tile{Kind: Records, Width: Half, List: List{Of: Accounts, Order: "name", Rows: 5}}},
		"no such order": {spec(domain.KindList, records("strange", domain.Transform{Kind: domain.TransformSort, Arg: "desc"})), 2, Tile{Kind: Records, Time: AnyTime, Width: Half, List: List{Of: Transactions, Rows: 5}, Doubts: []Doubt{{DoubtRecords, "strange"}, {DoubtOrder, "desc"}}}},
		"with a condition": {spec(domain.KindList, records("transactions", domain.Transform{Kind: domain.TransformFilter, Arg: "type != expense"})), 2, Tile{Kind: Stepped, Time: AnyTime, Width: Half, Steps: []Step{
			{ID: "s0", Kind: Take, Of: Transactions}, {ID: "k", Kind: Keep, Column: "kind", Test: "isNot", Value: "spending"}, {ID: "s", Kind: Show, As: Records, List: List{Rows: 5}}}}},
		"at risk": {spec(domain.KindList, records("budgets", domain.Transform{Kind: domain.TransformFilter, Arg: "atrisk"}, domain.Transform{Kind: domain.TransformFilter, Arg: "nonsense"})), 2, Tile{Kind: Stepped, Width: Half, Steps: []Step{
			{ID: "s0", Kind: Take, Of: Budgets}, {ID: "k", Kind: Keep, Column: "used", Test: "more", Value: "79"}, {ID: "s", Kind: Show, As: Records, List: List{Rows: 5}}}, Doubts: []Doubt{{DoubtCondition, "nonsense"}}}},
		"net worth":         {spec(domain.KindChart, series("", "", "", 0)), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverWorth, Months: 6}}},
		"in and out":        {spec(domain.KindChart, series("cashflow", "", "", 9)), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverFlow, Months: 9}}},
		"a formula":         {spec(domain.KindChart, series("formula", "", "income - expense", 13)), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverFigure, Formula: "income - expense", Months: 13}}},
		"in and out, short": {spec(domain.KindChart, series("cashflow", "", "", 0)), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverFlow, Months: 4}}},
		"no such chart":     {spec(domain.KindChart, series("weather", "", "", 6)), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverWorth, Months: 6}, Doubts: []Doubt{{DoubtChart, "weather"}}}},
		"no such selection": {spec(domain.KindChart, series("flow", "shop: x", "", 6)), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverLeft, Months: 6}, Doubts: []Doubt{{DoubtCondition, "shop: x"}}}},
		"a field alone":     {spec(domain.KindChart, series("flow", "cf:trip", "", 6)), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverLeft, FieldKey: "trip", Months: 6}, Doubts: []Doubt{{DoubtCondition, "cf:trip"}}}},
		"a tag":             {spec(domain.KindChart, series("flow", " tag: trip", "", 6)), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverLeft, Tag: "trip", Months: 6}}},
		"costs of a tag":    {spec(domain.KindChart, costs("tag:trip")), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverSpending, Tag: "trip", Months: 12}}},
		"an income":         {spec(domain.KindChart, series("flow", "cat:Pay", "", 0)), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverIncome, CategoryID: "c3", Months: 12}}},
		"a category":        {spec(domain.KindChart, series("flow", "cat:fuel", "", 6)), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverSpending, CategoryID: "c2", Months: 6}}},
		"by id first":       {spec(domain.KindChart, series("flow", "cat:Dining out", "", 6)), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverSpending, CategoryID: "Dining out", Months: 6}}},
		"a category gone":   {spec(domain.KindChart, series("flow", "cat:gone", "", 6)), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverSpending, CategoryID: "gone", Months: 6}}},
		"a field":           {spec(domain.KindChart, series("flow", "cf:trip = Rome", "", 6)), 2, Tile{Kind: Charted, Width: Half, Chart: Chart{Over: OverLeft, FieldKey: "trip", FieldValue: "Rome", Months: 6}}},
		"figures and text":  {spec(domain.KindKPI, blocks(figure("income|currency"), text("came in {{ days_left | number }}"), figure("savings_rate | percent"), figure(""), domain.Block{Kind: domain.BlockDivider})), 1, Tile{Kind: Figure, Width: Half, Lines: []Line{{Formula: "income", Shown: AsNumber, Below: "came in {{days_left}}"}, {Formula: "savings_rate", Shown: AsPercent}}}},
		"a text first":      {spec(domain.KindText, blocks(text("Hello"), figure("income"))), 1, Tile{Kind: Note, Width: Half, Text: "Hello\n\n{{income}}"}},
		"a text":            {spec(domain.KindText, func(s *domain.WidgetSpec) { s.Settings = widgetcfg.Config{"text": "Hi"} }), 1, Tile{Kind: Note, Width: Half, Text: "Hi"}},
		"a picture":         {spec(domain.KindImage, func(s *domain.WidgetSpec) { s.Settings = widgetcfg.Config{"artifactId": "f"} }), 1, Tile{Kind: Picture, Width: Half, File: File{ID: "f"}}},
	} {
		got, ok := FromSpec("us:x", "", c.spec, c.columns, names)
		c.want.ID, c.want.Title = "us:x", "T"
		if c.want.Time == "" {
			c.want.Time = OnPage
		}
		if !ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v\nwant %+v", name, got, c.want)
		}
	}
	for _, nothing := range []domain.WidgetSpec{{Kind: domain.KindSpacer}, {Kind: domain.KindNative, NativeID: "x"}, {Kind: domain.KindBuilder, Graph: json.RawMessage("[")}} {
		if tile, ok := FromSpec("us:x", "", nothing, 1, names); ok {
			t.Errorf("%s became %+v", nothing.Kind, tile)
		}
	}
	untitled, _ := FromSpec("us:x", "", domain.WidgetSpec{Kind: domain.KindKPI, Scalar: &domain.ScalarBind{Expr: "income"}}, 1, names)
	if untitled.Title != "income" {
		t.Errorf("without a title it is called %q", untitled.Title)
	}
}

// TestOldOrders checks every order that the designer offered, and whether lists still have it.
func TestOldOrders(t *testing.T) {
	for _, c := range []struct {
		of, arg string
		debts   bool
		want    string
		same    bool
	}{
		{Transactions, "", false, "", true}, {Transactions, "-date", false, "", true}, {Transactions, "date", false, "oldest", true},
		{Transactions, "-amount", false, "largest", false}, {Transactions, "-desc", false, "", false}, {Transactions, "account", false, "", false},
		{Accounts, "-balance", false, "largest", true}, {Accounts, "-balance", true, "largest", false}, {Accounts, "balance", false, "largest", false},
		{Accounts, "name", true, "name", true}, {Accounts, "-name", false, "name", false},
		{Budgets, "-percent", false, "", true}, {Budgets, "percent", false, "", false}, {Categories, "-percent", false, "", true}, {Categories, "-amount", true, "largest", true},
		{Bills, "due", false, "", true}, {Bills, "-due", false, "", false}, {Bills, "date", false, "", false},
	} {
		if got, same := oldOrder(c.of, c.arg, c.debts); got != c.want || same != c.same {
			t.Errorf("%s by %q became %q, the same: %v", c.of, c.arg, got, same)
		}
	}
}

func TestWidgetsOfPages(t *testing.T) {
	long := strings.Repeat("é", 70)
	for _, c := range []struct {
		widget domain.PageWidget
		want   Tile
	}{
		{domain.PageWidget{Type: "kpi", Title: "Kept", Binding: domain.WidgetBinding{Expr: "income - expense"}, Config: widgetcfg.Config{"format": "currency", "_period": "this-month"}},
			Tile{Title: "Kept", Kind: Figure, Time: ThisMonth, Width: Small, Lines: []Line{{Formula: "income - expense", Shown: AsNumber}}}},
		{domain.PageWidget{Type: "kpi", Binding: domain.WidgetBinding{Expr: "income"}}, Tile{Title: "income", Kind: Figure, Width: Small, Lines: []Line{{Formula: "income", Shown: AsNumber}}}},
		{domain.PageWidget{Type: "list", Title: "Shop", Binding: domain.WidgetBinding{Source: "transactions", Filter: "tag: shop"}, Config: widgetcfg.Config{"_account": "a"}},
			Tile{Title: "Shop", Kind: Records, Time: AnyTime, Width: Half, List: List{Of: Transactions, AccountID: "a", Tag: "shop", Rows: 5}}},
		{domain.PageWidget{Type: "chart", Title: "Worth"}, Tile{Title: "Worth", Kind: Charted, Width: Half, Chart: Chart{Over: OverWorth, Months: 6}}},
		{domain.PageWidget{Type: "text", Config: widgetcfg.Config{"text": "\n# Plan\n- pack"}}, Tile{Title: "Plan", Kind: Note, Width: Half, Text: "\n# Plan\n- pack"}},
		{domain.PageWidget{Type: "text", Config: widgetcfg.Config{"text": long}}, Tile{Title: long[:120], Kind: Note, Width: Half, Text: long}},
		{domain.PageWidget{Type: "image", Binding: domain.WidgetBinding{ArtifactID: "photo"}}, Tile{Title: "The garden", Kind: Picture, Width: Half, File: File{ID: "photo", Describe: "The garden"}}},
		{domain.PageWidget{Type: "table", Title: "Prices", Binding: domain.WidgetBinding{ArtifactID: "csv"}}, Tile{Title: "Prices", Kind: Table, Width: Half, File: File{ID: "csv"}}},
		{domain.PageWidget{Type: "component", Binding: domain.WidgetBinding{Source: "recent"}, Config: widgetcfg.Config{"count": "10", "_account": "a"}},
			Tile{Title: "Recent transactions", Kind: Records, Time: AnyTime, Width: Half, List: List{Of: Transactions, AccountID: "a", Rows: 10}}},
		{domain.PageWidget{Type: "component", Title: "Mine", Binding: domain.WidgetBinding{Source: "trend"}}, Tile{Title: "Mine", Kind: Charted, Width: Half, Chart: Chart{Over: OverWorth, Months: 6}}},
		{domain.PageWidget{Type: "component", Binding: domain.WidgetBinding{Source: "savings"}}, Tile{Title: "Savings rate", Kind: Figure, Width: Small, Lines: []Line{{Formula: "savings_rate", Shown: AsPercent}}}},
		{domain.PageWidget{Type: "kpi", Title: "New", Spec: &domain.WidgetSpec{Kind: domain.KindKPI, Scalar: &domain.ScalarBind{Expr: "assets"}}}, Tile{Title: "New", Kind: Figure, Width: Small, Lines: []Line{{Formula: "assets", Shown: AsNumber}}}},
	} {
		c.want.ID = "pw:1"
		if c.want.Time == "" {
			c.want.Time = OnPage
		}
		if got, ok := FromWidget("pw:1", c.widget, 1, names); !ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v\nwant %+v", c.widget.Type, got, c.want)
		}
	}
	for _, unknown := range []domain.PageWidget{{Type: "clock"}, {Type: "component", Binding: domain.WidgetBinding{Source: "smart-digest"}}} {
		if _, ok := FromWidget("pw:1", unknown, 1, names); ok {
			t.Errorf("%+v, which nobody can show, became a tile", unknown)
		}
	}
}

// TestSettingsOfOldParts holds that a part of the old dashboard keeps the settings it had on a page, or
// that there is a doubt about each that no tile has. Without it a net worth with a formula of the
// household's own showed the standard one, and nothing said so.
func TestSettingsOfOldParts(t *testing.T) {
	figure := func(formula, shown string) Tile {
		return Tile{Kind: Figure, Width: Small, Lines: []Line{{Formula: formula, Shown: shown}}}
	}
	list := func(of string, rows int) Tile {
		return Tile{Kind: Records, Width: Half, List: List{Of: of, Rows: rows}}
	}
	recent := list(Transactions, 6)
	recent.Time = AnyTime
	chart := func(over string, months int) Tile {
		return Tile{Kind: Charted, Width: Half, Chart: Chart{Over: over, Months: months}}
	}
	ordered := list(Tasks, 3)
	ordered.List.Order = "name"
	ofOne := list(Bills, 5)
	ofOne.List.AccountID = "a"
	doubted := func(t Tile, doubts ...Doubt) Tile {
		t.Doubts = doubts
		return t
	}
	for name, c := range map[string]struct {
		part   string
		config widgetcfg.Config
		want   Tile
	}{
		"own formula":       {"kpi-networth", widgetcfg.Config{"formula": "assets - 1000", "format": "number"}, figure("assets - 1000", AsNumber)},
		"own share":         {"kpi-income", widgetcfg.Config{"formula": "savings_rate", "format": "percent"}, figure("savings_rate", AsPercent)},
		"own savings rate":  {"savings", widgetcfg.Config{"formula": "income / 2", "target": "40", "showBar": "false"}, figure("income / 2", AsPercent)},
		"standard savings":  {"savings", nil, figure("savings_rate", AsPercent)},
		"standard rows":     {"recent", nil, recent},
		"standard accounts": {"accounts", nil, list(Accounts, 6)},
		"standard to-dos":   {"todo", nil, list(Tasks, 3)},
		"more rows than is": {"budgets", widgetcfg.Config{"count": "500"}, list(Budgets, 20)},
		"months":            {"trend", widgetcfg.Config{"months": "24", "showXAxis": "false"}, chart(OverWorth, 24)},
		"by name":           {"todo", widgetcfg.Config{"sort": "az"}, ordered},
		"by priority":       {"todo", widgetcfg.Config{"sort": "priority"}, doubted(list(Tasks, 3), Doubt{DoubtOrder, "priority"})},
		"with done ones":    {"todo", widgetcfg.Config{"showCompleted": "true"}, doubted(list(Tasks, 3), Doubt{DoubtSetting, "Show completed"})},
		"only cleared":      {"accounts", widgetcfg.Config{"cleared": "true", "display": "cap"}, doubted(list(Accounts, 6), Doubt{DoubtSetting, "Show cleared balance only"})},
		"at risk": {"budgets", widgetcfg.Config{"atRisk": "true", "count": "4"}, Tile{Kind: Stepped, Width: Half, Steps: []Step{
			{ID: "s0", Kind: Take, Of: Budgets}, {ID: "k", Kind: Keep, Column: "used", Test: "more", Value: "79"}, {ID: "s", Kind: Show, As: Records, List: List{Rows: 4}}}}},
		"figure of an account":   {"kpi-networth", widgetcfg.Config{"_account": "a"}, doubted(figure("net_worth", AsNumber), Doubt{DoubtAccount, "Joint"})},
		"chart of an account":    {"cashflow", widgetcfg.Config{"_account": "a"}, doubted(chart(OverFlow, 6), Doubt{DoubtAccount, "Joint"})},
		"accounts of an account": {"accounts", widgetcfg.Config{"_account": "a"}, doubted(list(Accounts, 6), Doubt{DoubtAccount, "Joint"})},
		"bills of an account":    {"bills", widgetcfg.Config{"_account": "a"}, ofOne},
		"an account that went":   {"kpi-networth", widgetcfg.Config{"_account": "gone"}, figure("net_worth", AsNumber)},
		"never of an account":    {"goals", widgetcfg.Config{"_account": "a"}, list(Goals, 5)},
	} {
		c.want.ID, c.want.Title = "pw:1", "T"
		if c.want.Time == "" {
			c.want.Time = OnPage
		}
		widget := domain.PageWidget{Type: "component", Title: "T", Binding: domain.WidgetBinding{Source: c.part}, Config: c.config}
		if got, ok := FromWidget("pw:1", widget, 1, names); !ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v\nwant %+v", name, got, c.want)
		}
	}
	plain := domain.PageWidget{Type: "list", Title: "T", Binding: domain.WidgetBinding{Source: "accounts"}, Config: widgetcfg.Config{"_account": "a"}}
	if got, _ := FromWidget("pw:1", plain, 1, names); len(got.Doubts) != 1 || got.Doubts[0] != (Doubt{DoubtAccount, "Joint"}) || got.List.AccountID != "" {
		t.Errorf("a list of one account: got %+v", got)
	}
}

func node(id, kind string, props ...string) cardgraph.Node {
	n := cardgraph.Node{ID: cardgraph.NodeID(id), Kind: kind, Props: map[string]string{}}
	for i := 0; i < len(props); i += 2 {
		n.Props[props[i]] = props[i+1]
	}
	return n
}

func wire(from, to string) cardgraph.Edge {
	return cardgraph.Edge{From: cardgraph.PortRef{Node: cardgraph.NodeID(from), Port: "out"}, To: cardgraph.ParsePortRef(to)}
}

// TestCardsOfTheBuilder checks a card with every kind of node.
func TestCardsOfTheBuilder(t *testing.T) {
	rent := node("n2", "literal.number", "value", "1200")
	rent.Var = "step_n1"
	graph := cardgraph.Graph{Root: "all", Cols: 4, Nodes: []cardgraph.Node{
		node("all", "viz.stack", "title", "Both"), node("n1", "source.scalar", "name", " income "), rent,
		node("n3", "formula", "expr", "max(a, b) - a + b1"), node("n4", "logic.compare", "op", "<="), node("n5", "logic.branch.number"),
		node("yes", "literal.bool", "value", "True"), node("no", "literal.bool", "value", "x"), node("t", "literal.text", "value", "Hi"),
		node("rows", "source.dataset", "which", "transactions"), node("nw", "source.dataset", "which", "net_worth_series"),
		node("k1", "data.filter", "col", "type", "op", "==", "value", "expense"), node("k2", "data.filter", "col", "amount", "op", ">=", "value", "5"),
		node("g", "data.groupby", "group", "payee", "value", "amount", "fn", "sum"), node("s", "data.aggregate", "col", "amount", "fn", "avg"),
		node("kpi", "viz.kpi", "title", "Rest", "format", "percent"), node("c", "viz.chart"), node("l", "viz.list", "limit", "3"), node("p", "viz.progress"), node("tone", "style.tone"),
		node("b1", "ui.toggle", "label", "Mark all updated", "action", "postRecurring"), node("b2", "ui.button", "label", "Tidy up", "action", "applyRules"),
		node("b3", "ui.button", "label", "Call the bank", "action", "createTask"), node("b4", "ui.button", "label", "Run", "action", "notify"),
	}, Edges: []cardgraph.Edge{
		wire("n1", "n3:a"), wire("n2", "n3:b"), wire("n1", "n4:a"), wire("n4", "n5:cond"), wire("n3", "n5:whenTrue"),
		wire("rows", "k1:in"), wire("k1", "k2:in"), wire("k2", "g:in"), wire("k2", "s:in"), wire("n5", "kpi:value"), wire("t", "kpi:sub"), wire("g", "c:series"), wire("k2", "l:in"),
		wire("n3", "p:value"), wire("n2", "p:max"), wire("p", "tone:in"), wire("kpi", "all:block1"), wire("tone", "all:block3"),
	}}
	got := FromCard("wb:Mine", "Mine", graph)
	if got.Kind != Stepped || got.Width != Full || got.Title != "Mine" || got.Steps[len(got.Steps)-1].ID != "all" {
		t.Fatalf("got %+v", got)
	}
	if got.Time != OnPage {
		t.Errorf("a card that shows a figure of the month is about %q", got.Time)
	}
	if rows := FromCard("wb:Rows", "Rows", cardgraph.Graph{Nodes: []cardgraph.Node{node("a", "source.dataset", "which", "transactions"), node("b", "viz.list")}, Edges: []cardgraph.Edge{wire("a", "b:in")}}); rows.Time != AnyTime {
		t.Errorf("a card that lists transactions is about %q", rows.Time)
	}
	steps, place := map[string]Step{}, map[string]int{}
	for i, step := range got.Steps {
		steps[step.ID], place[step.ID] = step, i
	}
	for id, want := range map[string]Step{
		"n1":   {Name: "step_n1_", Kind: Take, Formula: "income"},
		"n2":   {Name: "step_n1", Kind: Work, Formula: "1200"},
		"n3":   {Name: "step_n3", Kind: Work, Formula: "max(step_n1_, step_n1) - step_n1_ + b1"},
		"n4":   {Name: "step_n4", Kind: Work, Formula: "step_n1_ <= nothing"},
		"n5":   {Name: "step_n5", Kind: Choose, Formula: "step_n4", From: []string{"n3", "-"}},
		"yes":  {Name: "step_yes", Kind: Work, Formula: "1 == 1"},
		"no":   {Name: "step_no", Kind: Work, Formula: "1 == 0"},
		"t":    {Name: "step_t", Kind: Former, Old: &Old{Kind: "literal.text", Props: map[string]string{"value": "Hi"}}},
		"rows": {Name: "step_rows", Kind: Take, Of: Transactions},
		"nw":   {Name: "step_nw", Kind: Take, Chart: Chart{Over: OverWorth, Months: 6}},
		"k1":   {Name: "step_k1", Kind: Keep, From: []string{"rows"}, Column: "kind", Test: "is", Value: "spending"},
		"k2":   {Name: "step_k2", Kind: Former, From: []string{"k1"}, Old: &Old{Kind: "data.filter", Props: map[string]string{"col": "amount", "op": ">=", "value": "5"}, Inputs: map[string]string{"in": "k1"}}},
		"g":    {Name: "step_g", Kind: AddUp, From: []string{"k2"}, Column: "amount", Sum: "added", By: "name"},
		"s":    {Name: "step_s", Kind: AddUp, From: []string{"k2"}, Column: "amount", Sum: "average"},
		"kpi":  {Name: "step_kpi", Kind: Show, As: Figure, From: []string{"n5"}, Value: "Rest", Line: Line{Shown: AsPercent, Below: "Hi"}},
		"c":    {Name: "step_c", Kind: Show, As: Charted, From: []string{"g"}},
		"l":    {Name: "step_l", Kind: Show, As: Records, From: []string{"k2"}, List: List{Rows: 3}},
		"p":    {Name: "step_p", Kind: Show, As: Figure, From: []string{"n3"}, Line: Line{Target: "step_n1"}},
		"tone": {Name: "step_tone", Kind: Former, From: []string{"p"}, Old: &Old{Kind: "style.tone", Props: map[string]string{}, Inputs: map[string]string{"in": "p"}}},
		"all":  {Name: "step_all", Kind: Join, From: []string{"kpi", "tone"}},
		"b1":   {Name: "step_b1", Kind: Button, Press: "bookDue"},
		"b2":   {Name: "step_b2", Kind: Button, Press: "applyRules", Value: "Tidy up"},
		"b3":   {Name: "step_b3", Kind: Button, Press: "addTask", Value: "Call the bank"},
		"b4":   {Name: "step_b4", Kind: Former, Old: &Old{Kind: "ui.button", Props: map[string]string{"label": "Run", "action": "notify"}}},
	} {
		want.ID = id
		if !reflect.DeepEqual(steps[id], want) {
			t.Errorf("%s: got %+v\nwant %+v", id, steps[id], want)
		}
		for _, from := range want.From {
			if from != nowhere && place[from] > place[id] {
				t.Errorf("%s stands before %s, which it takes from", id, from)
			}
		}
	}
	for fn, want := range map[string]string{"count": "rows", "min": "smallest", "max": "greatest"} {
		if got := oldSum(fn); got != want {
			t.Errorf("%s became %s", fn, got)
		}
	}
	circle := FromCard("wb:Odd", "Odd", cardgraph.Graph{Nodes: []cardgraph.Node{node("a", "formula", "expr", "b"), node("b", "formula", "expr", "a")}, Edges: []cardgraph.Edge{wire("a", "b:a"), wire("b", "a:b")}})
	if len(circle.Steps) != 2 {
		t.Errorf("a card that goes in a circle became %+v", circle.Steps)
	}
	raw, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(got.Steps)
	if err != nil {
		t.Fatal(err)
	}
	tile, ok := FromSpec("us:g", "Mine", domain.WidgetSpec{Kind: domain.KindBuilder, Graph: raw}, 4, names)
	if steps, err := json.Marshal(tile.Steps); err != nil || !ok || string(steps) != string(want) {
		t.Errorf("the same card in a tile became %+v", tile)
	}
}
