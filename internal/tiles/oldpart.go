// SPDX-License-Identifier: MIT

package tiles

import (
	"cmp"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
	"github.com/monstercameron/CashFlux/internal/widgetdata"
)

// fromPart turns a part of the old dashboard that was put on a custom page into a tile. It is false for
// one that no tile can say, such as the notes of the assistant.
func fromPart(id string, w domain.PageWidget, names Names) (Tile, bool) {
	t, known := parts()[w.Binding.Source]
	if !known {
		return Tile{}, false
	}
	t.ID, t.Title, t.Time = id, cmp.Or(w.Title, t.Title), oldTime(w.Config)
	t.List.AccountID = w.Config[widgetdata.AccountScopeKey]
	switch {
	case t.Kind == Records && slices.Contains([]string{Transactions, Bills}, t.List.Of):
	case t.Kind == Records && slices.Contains([]string{Goals, Tasks}, t.List.Of):
		// Those were never about an account.
		t.List.AccountID = ""
	default:
		t.oneAccount(names)
	}
	t.partSettings(w)
	return t, true
}

// lookOnly are the settings of parts that changed how something looked and not what it said.
var lookOnly = []string{"display", "showBar", "showXAxis", "target", "showDate", "topN"}

// partSettings takes over the settings of a part. There is a doubt about each that was changed and that
// tiles do not have.
func (t *Tile) partSettings(w domain.PageWidget) {
	schema, _ := widgetcfg.SchemaFor(w.Binding.Source)
	for _, field := range schema.Fields {
		value := field.Str(w.Config)
		switch field.Key {
		case "count":
			t.List.Rows = field.Int(w.Config)
		case "months":
			t.Chart.Months = field.Int(w.Config)
		case "format":
			t.Lines[0].Shown = shownAs(value)
		case "formula":
			if value != field.Default {
				t.Lines[0].Formula = value
			}
		case "atRisk":
			if step, _ := oldFilter("atrisk"); value == "true" {
				t.Steps = append(t.Steps, step)
			}
		case "sort":
			switch value {
			case "az":
				t.List.Order = "name"
			case "priority":
				t.doubt(DoubtOrder, value)
			}
		default:
			if value != field.Default && !slices.Contains(lookOnly, field.Key) {
				t.doubt(DoubtSetting, field.Label)
			}
		}
	}
	if t.Kind != Records {
		return
	}
	if t.List.Rows = rows(t.List.Rows); len(t.Steps) > 0 {
		t.inSteps()
	}
}

// parts returns the parts of the old dashboard by their ids, each with the title it had.
func parts() map[string]Tile {
	list := func(title, of string) Tile { return Tile{Title: title, Kind: Records, List: List{Of: of}} }
	chart := func(title, over string) Tile {
		return Tile{Title: title, Kind: Charted, Chart: Chart{Over: over, Months: 6}}
	}
	figure := func(title, name, shown string) Tile {
		return Tile{Title: title, Kind: Figure, Lines: []Line{{Formula: name, Shown: shown}}}
	}
	return map[string]Tile{
		"budgets": list("Budgets", Budgets), "goals": list("Goals", Goals), "goal-states": list("Goals", Goals),
		"todo": list("To-do", Tasks), "accounts": list("Accounts", Accounts), "bills": list("Upcoming bills", Bills),
		"recent": list("Recent transactions", Transactions), "breakdown": chart("Spending by category", OverShares),
		"trend": chart("Net worth over time", OverWorth), "cashflow": chart("Cash flow", OverFlow),
		"savings":         figure("Savings rate", "savings_rate", AsPercent),
		"health":          figure("Health score", "health_score", AsNumber),
		"kpi-networth":    figure("Net worth", "net_worth", AsNumber),
		"kpi-assets":      figure("Assets", "assets", AsNumber),
		"kpi-liabilities": figure("Liabilities", "liabilities", AsNumber),
		"kpi-income":      figure("Income", "income", AsNumber),
		"kpi-spending":    figure("Spending", "expense", AsNumber),
		"kpi-safetospend": figure("Safe to spend", "safe_to_spend", AsNumber),
		"spotlight": {Title: "This month", Kind: Figure, Lines: []Line{
			{Formula: "income", Shown: AsNumber}, {Formula: "expense", Shown: AsNumber},
		}},
	}
}
