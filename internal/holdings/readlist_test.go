// SPDX-License-Identifier: MIT

package holdings

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

func write(row Row) string {
	cost, price := "?", "?"
	if row.Cost != nil {
		cost = fmt.Sprint(*row.Cost)
	}
	if row.Price != nil {
		price = row.Price.String()
	}
	return fmt.Sprintf("%s|%s|%s|%s|%s", row.Ticker, row.Name, row.Shares, cost, price)
}

func TestReadList(t *testing.T) {
	for name, c := range map[string]struct {
		text    string
		columns map[int]Column
		leave   []int
		rows    []string
		left    string
		doubt   []int
	}{
		// The two examples of #623: the change of the day was the price, and one share's cost the cost.
		"change and average": {
			text: "Symbol,Description,Quantity,Last Price,Last Price Change,Cost Basis Total,Average Cost Basis\nVTI,Total Market,19.6,$293.50,+$1.25,\"$4,420.00\",$225.51\n",
			rows: []string{"VTI|Total Market|19.6|442000|293.5"}},
		"only the average": {text: "Symbol,Quantity,Average Cost Basis\nVTI,19.6,$225.51\n", rows: []string{"VTI||19.6|442000|?"}},
		"added up":         {text: "Symbol,Shares,Cost Basis,Price\nA,10,100,5\nB,1,1,1\na,5,60,5\n", rows: []string{"A||15|16000|5", "B||1|100|1"}},
		"one cost missing": {text: "Symbol,Shares,Cost Basis\nA,10,100\nA,5,n/a\n", rows: []string{"A||15|?|?"}},
		"cost missing":     {text: "Symbol,Shares,Cost Basis,Price\nA,10,n/a,100\n", rows: []string{"A||10|?|100"}},
		// An option may be quoted for one share, and its ticker may be that of the shares.
		"an option": {text: "Symbol,Name,Shares,Cost Basis,Price,Type\nA,Alpha,10,100,5,Equity\nA,Alpha calls,2,440,2.2,Equity Option\n",
			rows: []string{"A|Alpha|10|10000|5", "A|Alpha calls|2|44000|?"}},
		"an option each":     {text: "Symbol,Shares,Average Cost,Type\nA,2,2.2,Options\n", rows: []string{"A||2|?|?"}},
		"decimal commas":     {text: "Symbol;Shares;Price\nA;19,6;293,50\n", rows: []string{"A||19.6|?|293.5"}},
		"control characters": {text: "Symbol,Name,Shares\nA\x00,\"Alpha\nInc\",1\nA,Alpha Inc,2\n", rows: []string{"A|Alpha Inc|3|?|?"}},
		"title above":        {text: "Positions for my account\n\nSymbol,Shares\nA,1\nAccount Total,5\n", rows: []string{"A||1|?|?"}, left: "5 total "},
		"left out": {text: "Symbol,Name,Shares,Price,Currency\nA,,,1,USD\n,,3,1,USD\nB,,x,1,USD\nC,,-4,1,USD\nD,,4,1,CAD\nE,,4,-1,USD\nF,,4,1,\n",
			rows: []string{"F||4|?|1"}, left: "2 noShares ,3 noName ,4 number x,5 number -4,6 currency CAD,7 number -1"},
		"by choice":         {text: "Symbol,Shares\nA,1\nB,2\n", leave: []int{3}, rows: []string{"A||1|?|?"}, left: "3 choice "},
		"two prices":        {text: "Symbol,Shares,Price\nA,1,5\nA,1,6\n", left: "2 twice "},
		"two columns":       {text: "Symbol,Shares,Price,Last Price\nA,1,5,6\n", doubt: []int{2, 3}},
		"one of the two":    {text: "Symbol,Shares,Price,Last Price\nA,1,5,6\n", columns: map[int]Column{2: Unused}, rows: []string{"A||1|?|6"}},
		"which cost":        {text: "Symbol,Shares,Cost\nA,2,5\n", doubt: []int{2}},
		"it is of one":      {text: "Symbol,Shares,Cost\nA,2,5\n", columns: map[int]Column{2: EachColumn}, rows: []string{"A||2|1000|?"}},
		"unknown names":     {text: "Papier,Anzahl\nA,2\n", doubt: []int{0, 1}},
		"named by a person": {text: "Papier,Anzahl\nA,2\n", columns: map[int]Column{0: TickerColumn, 1: SharesColumn}, rows: []string{"A||2|?|?"}, left: "1 number Anzahl"},
		// A comma that could stand for decimals or for thousands is not guessed.
		"a thousand": {text: "Symbol,Shares\nA,\"1,234\"\nB,5\n", rows: []string{"B||5|?|?"}, left: "2 number 1,234"},
	} {
		list, err := ReadList(c.text, "USD", nil, c.columns, c.leave)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var rows, left []string
		for _, row := range list.Rows {
			rows = append(rows, write(row))
		}
		for _, l := range list.LeftOut {
			left = append(left, fmt.Sprintf("%d %s %s", l.Line, l.Reason, l.Text))
		}
		if !slices.Equal(rows, c.rows) || strings.Join(left, ",") != c.left || list.Unsure != (c.doubt != nil) || !slices.Equal(list.Doubt, c.doubt) {
			t.Errorf("%s: %q, left out %q, unsure %v about %v", name, rows, left, list.Unsure, list.Doubt)
		}
	}
	if list, _ := ReadList("Symbol,Shares,Note\nA,1,\nB,2,late\n", "USD", nil, nil, nil); !slices.Equal(list.Samples, []string{"A", "1", "late"}) || list.Titles[2] != "Note" || list.Columns[2] != Unused {
		t.Errorf("columns: %+v", list)
	}
	if list, _ := ReadList("Symbol,Shares\nA,1\nA,2\n", "USD", nil, nil, nil); !slices.Equal(list.Rows[0].Lines, []int{2, 3}) {
		t.Errorf("lines: %+v", list.Rows)
	}
	for name, text := range map[string]string{
		"nothing": "",
		"cost":    "Symbol,Shares,Cost Basis\nA,1,92233720368\nB,99999999999999999,1",
		"sum":     "Symbol,Shares\nA,92233720368\nA,92233720368\n",
		"each":    "Symbol,Shares,Average Cost\nA,92233720368,92233720368\n",
	} {
		if list, err := ReadList(text, "USD", nil, nil, nil); err == nil && len(list.LeftOut) == 0 {
			t.Errorf("%s: read %+v", name, list)
		}
	}
}

func planned(t *testing.T, held []domain.Holding, text string) ([]Step, []domain.Holding, []LeftOut) {
	t.Helper()
	list, err := ReadList(text, "USD", nil, nil, nil)
	if err != nil || list.Unsure {
		t.Fatal(list.Doubt, err)
	}
	steps, missing, left, err := Plan(held, list, "USD", day(2026, 12, 22))
	if err != nil {
		t.Fatal(err)
	}
	return steps, missing, left
}

func TestPlan(t *testing.T) {
	held := []domain.Holding{
		{ID: "a", Ticker: "A", Name: "Alpha", Shares: 10, CostBasisMinor: 1000, CurrentPriceMinorPerShare: 500, Sector: "Energy", PriceAsOf: day(2026, 1, 3)},
		{ID: "b", Name: "Beta Fund", Shares: 3, CostBasisMinor: 300},
		{ID: "gone", Ticker: "G", Name: "Gone", Shares: 1},
		{ID: "x1", Ticker: "X", Shares: 1}, {ID: "x2", Ticker: "X", Shares: 2},
	}
	text := "Symbol,Name,Shares,Cost Basis,Price\nA,Alpha,12,1200,6.5\nBB,Beta Fund,3,,2\nN,,1,,\nX,,4,,\n"
	steps, missing, left := planned(t, held, text)
	if len(steps) != 3 || len(missing) != 1 || missing[0].ID != "gone" || len(left) != 1 || left[0].Reason != Twice {
		t.Fatalf("%+v, missing %+v, left out %+v", steps, missing, left)
	}
	a, b, n := steps[0].After, steps[1].After, steps[2].After
	if a.ID != "a" || a.Shares != 12 || a.CostBasisMinor != 120000 || a.Price.String() != "6.5" || !a.PriceAsOf.Equal(day(2026, 12, 22)) || a.Sector != "Energy" {
		t.Errorf("changed: %+v", a)
	}
	if b.ID != "b" || b.Ticker != "BB" || b.CostBasisMinor != 300 || !b.CostKnown {
		t.Errorf("found by its name: %+v", b)
	}
	if steps[2].Before != nil || n.Name != "N" || n.CostKnown || n.Price != nil {
		t.Errorf("new: %+v", n)
	}
	// The second time it changes nothing.
	n.ID = "n"
	again, _, _ := planned(t, []domain.Holding{a, b, n}, text)
	for _, step := range again[:3] {
		if !step.Same {
			t.Errorf("the second time changes %+v to %+v", *step.Before, step.After)
		}
	}
}

// A line for shares does not change the option on them, and a price that may be for one share does not
// become that of a contract.
func TestPlanOptions(t *testing.T) {
	calls := domain.Holding{ID: "calls", Ticker: "A", Name: "Alpha calls", Shares: 2, CostBasisMinor: 30000, CurrentPriceMinorPerShare: 22000, SecurityType: domain.SecurityOption}
	steps, missing, left := planned(t, []domain.Holding{calls}, "Symbol,Name,Shares,Price,Type\nA,Alpha,10,300,Stock\nA,Beta puts,1,3,Option\n")
	if len(steps) != 2 || steps[0].Before != nil || steps[1].Before != nil || len(missing) != 1 || left != nil {
		t.Fatalf("%+v, missing %+v, left out %+v", steps, missing, left)
	}
	if puts := steps[1].After; puts.SecurityType != domain.SecurityOption || puts.Price != nil || puts.CurrentPriceMinorPerShare != 0 {
		t.Errorf("%+v", puts)
	}
	for name, text := range map[string]string{
		"called an option": "Symbol,Name,Shares,Price,Average Cost,Type\nA260717C,Alpha calls,3,2.2,1.5,Option\n",
		"by its name only": "Symbol,Name,Shares,Price,Average Cost\nA260717C,Alpha calls,3,2.2,1.5\n",
	} {
		steps, missing, _ := planned(t, []domain.Holding{calls}, text)
		if after := steps[0].After; missing != nil || after.ID != "calls" || after.Shares != 3 || after.CurrentPriceMinorPerShare != 22000 || after.CostKnown {
			t.Errorf("%s: %+v", name, after)
		}
	}
	untyped := calls
	untyped.SecurityType = domain.SecurityStock
	if steps, _, _ := planned(t, []domain.Holding{untyped}, "Symbol,Name,Shares,Type\nA,Alpha calls,3,Option\n"); steps[0].Before == nil || steps[0].After.SecurityType != domain.SecurityStock {
		t.Errorf("an older record becomes something else: %+v", steps[0])
	}
}

// A price kept in cents and the same price in a file are no change, and other shares without a cost
// make the cost unknown instead of a gain.
func TestPlanKeepsTheMeaning(t *testing.T) {
	old := domain.Holding{ID: "a", Ticker: "A", Name: "Alpha", Shares: 10, CostBasisMinor: 1000, CurrentPriceMinorPerShare: 500, PriceAsOf: day(2026, 12, 22)}
	steps, _, _ := planned(t, []domain.Holding{old}, "Symbol,Shares,Price\nA,10,5.00\n")
	if !steps[0].Same {
		t.Errorf("changed %+v", steps[0].After)
	}
	newer := old
	newer.PriceAsOf = day(2026, 12, 23)
	steps, _, _ = planned(t, []domain.Holding{newer}, "Symbol,Shares,Price\nA,10,4.00\n")
	if !steps[0].Same {
		t.Errorf("an older price replaced a newer one: %+v", steps[0].After)
	}
	steps, _, _ = planned(t, []domain.Holding{old}, "Symbol,Shares\nA,15\n")
	if h := steps[0].After; h.Shares != 15 || h.CostKnown || h.CostBasisMinor != 0 {
		t.Errorf("more shares without a cost: %+v", h)
	}
}

// Whatever is in a file, reading it does not fail in a bad way, and what it reads is not negative.
func FuzzReadList(f *testing.F) {
	f.Add("Symbol,Shares,Cost Basis,Price\nA,10,100,5\n")
	f.Add("Name;Shares\nA;1.234,5\n")
	f.Add("\ufeffSymbol\tShares\n\"A\tB\n")
	f.Fuzz(func(t *testing.T, text string) {
		list, err := ReadList(text, "USD", nil, nil, nil)
		if err != nil {
			return
		}
		for _, row := range list.Rows {
			if row.Shares <= 0 || row.Cost != nil && *row.Cost < 0 || row.Price != nil && *row.Price < 0 || row.Ticker+row.Name == "" {
				t.Errorf("%q: %s", text, write(row))
			}
		}
		steps, _, _, err := Plan(nil, list, "USD", day(2026, 1, 1))
		for _, step := range steps {
			if got, readErr := quantity.FromFloat(step.After.Shares); err == nil && (readErr != nil || got != step.Row.Shares) {
				t.Errorf("%q: %s became %s", text, step.Row.Shares, got)
			}
		}
	})
}

// Fidelity's list has a last column "Type" with "Cash" or "Margin": the part of the account that a holding is
// held in. With other words in it, such as "Stock", the column has kinds, and "Cash" is one of them.
func TestTypeOfTheAccountIsNoKind(t *testing.T) {
	const head = "Symbol,Description,Quantity,Last Price,Cost Basis Total,Type\n"
	for name, tc := range map[string]struct {
		table string
		kinds []string
	}{
		"Fidelity":          {head + "VTI,TOTAL MARKET,10,300.00,2500.00,Cash\nBND,TOTAL BOND,5,70.00,360.00,Margin\nSPAXX,GOVERNMENT MONEY,20,1.00,20.00,\n", []string{"", "", ""}},
		"kinds":             {head + "VTI,TOTAL MARKET,10,300.00,2500.00,Stock\nUSD,DOLLARS,5,1.00,5.00,Cash\n", []string{"Stock", "Cash"}},
		"a column by name":  {"Symbol,Quantity,Asset Class\nUSD,5,Cash\n", []string{"Cash"}},
		"both, one of each": {"Symbol,Quantity,Asset Class,Type\nVTI,5,Equity,Margin\n", []string{"Equity"}},
	} {
		t.Run(name, func(t *testing.T) {
			list, err := ReadList(tc.table, "USD", nil, nil, nil)
			if err != nil || list.Unsure {
				t.Fatalf("%v, unsure %v about %v", err, list.Unsure, list.Doubt)
			}
			var kinds []string
			for _, row := range list.Rows {
				kinds = append(kinds, row.Kind)
			}
			if !slices.Equal(kinds, tc.kinds) {
				t.Errorf("kinds %q, want %q", kinds, tc.kinds)
			}
		})
	}
	chosen, err := ReadList(head+"USD,DOLLARS,5,1.00,5.00,Cash\n", "USD", nil, map[int]Column{5: KindColumn}, nil)
	if err != nil || chosen.Rows[0].Kind != "Cash" {
		t.Errorf("a person said that it is the kind: %+v, %v", chosen.Rows, err)
	}
}
