// SPDX-License-Identifier: MIT

package tiles

import (
	"cmp"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/widgetdata"
)

// fromPart turns a part of the old dashboard that was put on a custom page into a tile. It is false for
// one that no tile can say, such as the notes of the assistant.
func fromPart(id string, w domain.PageWidget) (Tile, bool) {
	t, known := parts()[w.Binding.Source]
	if !known {
		return Tile{}, false
	}
	t.ID, t.Title, t.Time = id, cmp.Or(w.Title, t.Title), oldTime(w.Config)
	if t.Kind == Records {
		count, _ := strconv.Atoi(w.Config["count"])
		t.List.Rows, t.List.AccountID = rows(count), w.Config[widgetdata.AccountScopeKey]
	}
	return t, true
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
