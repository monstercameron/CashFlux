// SPDX-License-Identifier: MIT

package studio

import (
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
)

var examplePlaces = []studio.Place{{ID: studio.HomeID}, {ID: "side", Name: "Side hustle"}, {ID: "trip", Name: "Portugal and the Azores with the grandparents, summer 2027"}, {ID: "garden", Name: "Garden"}}

var exampleReady = []studio.Ready{
	{ID: "daily", Kind: studio.Figure, Value: dollars(4578)}, {ID: "kept", Kind: studio.Figure, Value: percent(2610)},
	{ID: "flow", Kind: studio.Chart}, {ID: "share", Kind: studio.Figure, Value: percent(7390)}, {ID: "months", Kind: studio.Chart},
	{ID: "category", Kind: studio.Chart}, {ID: "largest", Kind: studio.Records}, {ID: "debt", Kind: studio.Figure, Value: percent(1422)},
}

func percent(hundredths int64) *studio.Value {
	return &studio.Value{Kind: studio.Percent, Hundredths: hundredths}
}
func number(hundredths int64) *studio.Value {
	return &studio.Value{Kind: studio.Number, Hundredths: hundredths}
}

func exampleFigures() []exampleFigure {
	figure := func(subject studio.Subject, name, title, about string, value *studio.Value) exampleFigure {
		return exampleFigure{subject: subject, FigureRow: studio.FigureRow{Name: name, Title: studio.Label{Text: title}, About: studio.Label{Text: about}, Value: value}}
	}
	own := func(name, title, formula string, value *studio.Value) exampleFigure {
		out := figure(studio.Yours, name, title, "", value)
		out.Own, out.formula = true, formula
		return out
	}
	trip := own("trip_money", "Money for the trip", "event_trip_total", dollars(184050))
	trip.Missing = []string{"CHF"}
	broken := own("per_order", "Kept of each order, without shipping and the fees of the shop", "side_kept / orders_shipped", nil)
	broken.Problem = &kernel.Problem{Code: studio.ProblemUnknown, Args: []any{"orders_shipped"}}
	daily := own("eating_out_daily", "Eating out, each day", "budget_dining_left / days_left", dollars(458))
	daily.Uses = 1
	return []exampleFigure{
		broken, daily, trip,
		figure(studio.Money, "income", "Came in", "What came in this month, without transfers.", dollars(624000)),
		figure(studio.Money, "spending", "Spent", "What was spent this month, less refunds.", dollars(461238)),
		figure(studio.Money, "savings_rate", "Kept of what came in", "", percent(2610)),
		figure(studio.Money, "safe_to_spend", "You can spend", "What is left after bills and goals of this month.", dollars(41200)),
		figure(studio.Money, "net_worth", "Net worth", "What you own without what you owe.", dollars(128431055)),
		figure(studio.Money, "days_left", "Days left in the month", "Today counts.", number(900)),
		figure(studio.OfAccounts, "account_checking", "Balance of Everyday checking", "", dollars(318022)),
		figure(studio.OfBudgets, "budget_dining_left", "Left in Dining out", "", dollars(4120)),
		figure(studio.OfBudgets, "budget_groceries_left", "Left in Groceries", "", dollars(-3810)),
		figure(studio.OfGoals, "goal_house_saved", "Saved for A house of our own", "", dollars(4820000)),
		figure(studio.OfGoals, "goal_house_target", "Target of A house of our own", "", dollars(12000000)),
		figure(studio.OfDebts, "debt_total", "What you owe", "", dollars(21290411)),
		figure(studio.OfEvents, "event_trip_total", "Cost of Portugal", "", dollars(184050)),
	}
}

func exampleTiles() []studio.Edit {
	line := func(formula, below string) []studio.Line {
		return []studio.Line{{Formula: formula, Below: below, Shown: studio.Number}}
	}
	home, side, trip := []string{studio.HomeID}, []string{"side"}, []string{"trip"}
	house := line("goal_house_saved", "")
	house[0].Target, house[0].Compare = "goal_house_target", true
	drafts := []studio.Draft{
		{ID: "eating-out", Title: "Eating out left", Kind: studio.Figure, Width: studio.Small, Places: home, Lines: line("budget_dining_left", "for {{days_left}} more days")},
		{ID: "house", Title: "A house of our own", Kind: studio.Figure, Places: home, Lines: house},
		{ID: "month", Title: "This month", Kind: studio.Figure, Places: []string{studio.HomeID, "side"}, Lines: []studio.Line{{Formula: "income"}, {Formula: "spending"}, {Formula: "savings_rate"}}},
		{ID: "where", Title: "Where it went", Kind: studio.Chart, Places: home, Chart: studio.ChartOf{Over: studio.Shares}},
		{ID: "worth", Title: "Net worth over two years", Kind: studio.Chart, Width: studio.Full, Chart: studio.ChartOf{Over: studio.NetWorth, Months: 24}},
		{ID: "months", Title: "Spending by month", Kind: studio.Chart, Width: studio.Full, Places: side, Chart: studio.ChartOf{Over: studio.Spending, Months: 6}},
		{ID: "trip-money", Title: "Trip money", Kind: studio.Figure, Width: studio.Small, Places: trip, Lines: line("trip_money", "spent so far")},
		{ID: "gone", Title: "Payments with the old travel card", Kind: studio.Records, Places: trip, List: studio.List{Of: studio.Transactions, AccountID: "gone", Rows: 5}},
		{ID: "broken", Title: "Kept of each order", Kind: studio.Figure, Width: studio.Small, Places: side, Lines: line("per_order", "")},
		{ID: "large", Title: "Largest payments this month, without rent and transfers", Kind: studio.Records, List: studio.List{Of: studio.Transactions, Only: studio.Spent, Order: studio.Largest, Rows: 5}},
		{ID: "orders", Title: "Orders of the shop", Kind: studio.Table, Places: side, File: studio.File{ID: "orders-file"}},
		{ID: "note", Title: "Packing list", Kind: studio.Note, Text: "We have {{trip_money}} so far.\n\n# Still to buy\n\n- Sun cream\n- A plug for [Portugal](https://www.visitportugal.com)"},
		{ID: "nothing", Title: "Payments in cash", Kind: studio.Records, Places: trip, List: studio.List{Of: studio.Transactions, Tag: "cash", Rows: 3}},
	}
	out := make([]studio.Edit, len(drafts))
	for i, draft := range drafts {
		if draft.Width == 0 {
			draft.Width = studio.Half
		}
		draft.Time = studio.OnPage
		out[i] = studio.Edit{Draft: draft, Stamp: "1"}
	}
	return out
}

func exampleForm() studio.Form {
	choices := func(names ...string) []studio.Choice {
		out := make([]studio.Choice, len(names))
		for i, name := range names {
			out[i] = studio.Choice{ID: strings.ToLower(strings.ReplaceAll(name, " ", "-")), Name: name}
		}
		return out
	}
	return studio.Form{
		CanEdit: true, Places: examplePlaces, Tags: []string{"cash", "shop", "trip"},
		Accounts:   choices("Everyday checking", "Joint savings", "Travel card in Swiss francs"),
		Categories: choices("Groceries", "Dining out", "Home and garden", "Travel"),
		Members:    choices("Ana", "Ben"),
		Files:      []studio.File{{ID: "orders-file", Name: "Orders 2026.csv"}, {ID: "plan-file", Name: "Plan of the garden.png", Picture: true}},
	}
}

// show is what a tile shows. Lists, charts and tables are always the same ones.
func (e *example) show(d studio.Draft) studio.Shown {
	out := studio.Shown{ID: d.ID, Title: d.Title, Kind: d.Kind, Width: d.Width, Today: exampleToday}
	switch d.Kind {
	case studio.Figure:
		e.showLines(&out, d)
	case studio.Records:
		showRecords(&out, d.List)
	case studio.Chart:
		showChart(&out, d.Chart)
	case studio.Steps:
		e.showSteps(&out, d)
	case studio.Note:
		out.Waiting = d.Text == ""
		for _, part := range strings.Split(strings.ReplaceAll(d.Text, "\n- ", "\n\n- "), "\n\n") {
			block := studio.Block{Kind: studio.Paragraph}
			if text, ok := strings.CutPrefix(part, "# "); ok {
				block.Kind, part = studio.Heading, text
			} else if text, ok := strings.CutPrefix(part, "- "); ok {
				block.Kind, part = studio.Entry, text
			}
			block.Words = e.words(part)
			out.Text = append(out.Text, block)
		}
	case studio.Table, studio.Picture:
		out.Waiting = d.File.ID == ""
		out.Link.FileID = d.File.ID
		out.File = studio.FileShown{ID: d.File.ID, Name: "Orders 2026.csv", Describe: d.File.Describe, Columns: []string{"Month", "Orders", "Revenue"}, Numbers: []bool{false, true, true}, Count: 24,
			Cells: [][]string{{"October", "38", "1,204.50"}, {"November", "49", "1,618.00"}, {"December", "61", "2,140.25"}}}
	}
	return out
}

func (e *example) showLines(out *studio.Shown, d studio.Draft) {
	for _, line := range d.Lines {
		now := e.check(line.Formula)
		switch {
		case line.Formula == "":
			out.Waiting = true
			return
		case now.Problem != nil:
			out.Trouble = &studio.Trouble{Kind: studio.BadFormula, ID: d.ID, Title: d.Title, Problem: now.Problem}
			if now.Problem.Code == studio.ProblemUnknown {
				out.Trouble.Kind = studio.GoneFigure
			}
			return
		}
		out.Missing = append(out.Missing, now.Missing...)
		shown := studio.LineShown{Label: now.Parts[0].Title, Value: *now.Value, Missing: now.Missing, Below: e.words(line.Below)}
		if target := e.check(line.Target); target.Value != nil {
			shown.Target, shown.Used = target.Value, 40
		}
		if line.Compare {
			shown.Before = dollars(4650000)
		}
		out.Lines = append(out.Lines, shown)
	}
	out.Link.Reports = true
}

func showRecords(out *studio.Shown, list studio.List) {
	out.Link = studio.Link{Of: list.Of, AccountID: list.AccountID, CategoryID: list.CategoryID, Tag: list.Tag}
	out.About = list.Tag
	switch {
	case list.AccountID == "gone":
		out.Trouble = &studio.Trouble{Kind: studio.GoneRecord, ID: out.ID, Title: out.Title}
	case list.Tag == "cash":
		out.Empty = true
	default:
		row := func(id, title, about string, day int, cents int64, code string) studio.Row {
			amount := money.New(cents, code)
			return studio.Row{ID: id, Title: title, About: about, Day: exampleToday.AddDate(0, 0, -day), Amount: &amount}
		}
		rows := []studio.Row{
			row("r1", "Hotel Miradouro da Senhora do Monte", "Travel", 2, -128450, "EUR"), row("r2", "Dentist", "Health", 5, -64000, "USD"),
			row("r3", "Swiss rail pass", "Travel", 9, -38000, "CHF"), row("r4", "Greenfield Market", "Groceries", 0, -21240, "USD"), row("r5", "Garden shed", "Home and garden", 12, -18999, "USD"),
		}
		out.Rows, out.More = rows[:min(list.Rows, len(rows))], 14
	}
}

func showChart(out *studio.Shown, chart studio.ChartOf) {
	out.Link.Reports = true
	if chart.Over == studio.Shares {
		out.Says = studio.Message{Kind: studio.Leads, Name: "Rent", Value: *percent(4120)}
		for _, slice := range []struct {
			name       string
			cents      int64
			hundredths int
		}{{"Rent", 190000, 4120}, {"Groceries", 82410, 1787}, {"Travel", 64000, 1388}, {"Dining out", 35880, 778}, {"Health", 32000, 694}} {
			out.Slices = append(out.Slices, studio.Slice{ID: slice.name, Name: slice.name, Value: *dollars(slice.cents), Hundredths: slice.hundredths})
		}
		out.Slices = append(out.Slices, studio.Slice{ID: "rest", Rest: true, Value: *dollars(56948), Hundredths: 1233})
		return
	}
	base, step := int64(412000), int64(9150)
	if chart.Over == studio.NetWorth {
		out.Link = studio.Link{Worth: true}
		base, step = 128431055, -912500
	}
	for i := range chart.Months {
		back := chart.Months - 1 - i
		point := studio.Point{Day: time.Date(2026, 13-time.Month(back), 0, 0, 0, 0, 0, time.UTC), Value: dollars(base + step*int64(back) + int64(back%3)*31000)}
		switch {
		case back == 0:
			point.Day = exampleToday
		case back == 3 && chart.Over == studio.Spending:
			point.Value = nil // a month that could not be worked out
		}
		if chart.Over == studio.Flow {
			point.Second = dollars(base - 80000 + int64(back%4)*22000)
		}
		out.Points = append(out.Points, point)
	}
	first, last := out.Points[0], out.Points[len(out.Points)-1]
	out.Says = studio.Message{Kind: studio.Highest, Day: first.Day, Value: *first.Value}
	if chart.Over == studio.NetWorth {
		change := *dollars(last.Value.Money.Amount - first.Value.Money.Amount)
		out.Says = studio.Message{Kind: studio.Rose, Since: first.Day, Day: last.Day, From: *first.Value, Value: *last.Value, Change: change}
	}
}

// words fills in the figures of a text.
func (e *example) words(text string) []studio.Words {
	var out []studio.Words
	for text != "" {
		before, rest, found := strings.Cut(text, "{{")
		if label, link, ok := strings.Cut(before, "]("); ok {
			before, label, _ = strings.Cut(label, "[")
			address, _, _ := strings.Cut(link, ")")
			out = append(out, studio.Words{Text: before}, studio.Words{Text: label, Link: address})
			before = ""
		}
		if before != "" {
			out = append(out, studio.Words{Text: before})
		}
		if !found {
			break
		}
		formula, after, _ := strings.Cut(rest, "}}")
		now := e.check(formula)
		out = append(out, studio.Words{Text: formula, Value: now.Value, Problem: now.Problem})
		text = after
	}
	return out
}

// check works out one figure, or two with a sign between them.
func (e *example) check(formula string) studio.Checked {
	var out studio.Checked
	parts := strings.Fields(formula)
	for i, part := range parts {
		if i%2 == 1 {
			continue
		}
		if at := e.figure(part); at >= 0 {
			figure := e.figures[at]
			out.Parts = append(out.Parts, studio.FigurePart{Name: figure.Name, Title: figure.Title, Value: figure.Value, Missing: figure.Missing})
			out.Missing = append(out.Missing, figure.Missing...)
			if figure.Problem != nil {
				return studio.Checked{Problem: figure.Problem}
			}
			continue
		}
		whole, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			return studio.Checked{Problem: &kernel.Problem{Code: studio.ProblemUnknown, Args: []any{part}}}
		}
		out.Parts = append(out.Parts, studio.FigurePart{Name: part, Title: studio.Label{Text: part}, Value: number(whole * 100)})
	}
	switch len(parts) {
	case 0:
	case 1:
		out.Value = out.Parts[0].Value
	case 3:
		out.Value, out.Problem = combine(*out.Parts[0].Value, parts[1], *out.Parts[1].Value)
	default:
		out.Problem = &kernel.Problem{Code: studio.ProblemFormula}
	}
	return out
}

func combine(a studio.Value, sign string, b studio.Value) (*studio.Value, *kernel.Problem) {
	size := func(v studio.Value) int64 { return v.Money.Amount + v.Hundredths }
	x, y := size(a), size(b)
	var result int64
	switch same := a.Kind == b.Kind; {
	case sign == "/" && y == 0:
		return nil, &kernel.Problem{Code: studio.ProblemZero}
	case sign == "/" && same:
		return number(x * 100 / y), nil
	case sign == "/":
		result = x * 100 / y
	case sign == "*" && !same:
		result = x * y / 100
	case !same:
		return nil, &kernel.Problem{Code: studio.ProblemMixed}
	case sign == "+":
		result = x + y
	case sign == "-":
		result = x - y
	default:
		return nil, &kernel.Problem{Code: studio.ProblemFormula}
	}
	a.Money.Amount, a.Hundredths = result, 0
	if a.Kind != studio.Amount {
		a.Money.Amount, a.Hundredths = 0, result
	}
	return &a, nil
}
