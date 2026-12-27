// SPDX-License-Identifier: MIT

package studio_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/cardgraph"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

var (
	transactions = studio.Step{Kind: studio.Take, Of: studio.Transactions}
	draw         = studio.Step{Kind: studio.Show}
)

func take(formula string) studio.Step { return studio.Step{Kind: studio.Take, Formula: formula} }

func keep(column string, test studio.Test, value string) studio.Step {
	return studio.Step{Kind: studio.Keep, Column: column, Test: test, Value: value}
}

func sum(how studio.Sum, column, by string) studio.Step {
	return studio.Step{Kind: studio.AddUp, Sum: how, Column: column, By: by}
}

func from(s studio.Step, ids ...string) studio.Step {
	s.From = ids
	return s
}

func named(name string, s studio.Step) studio.Step {
	s.Name = name
	return s
}

func as(kind studio.Kind) studio.Step { return studio.Step{Kind: studio.Show, As: kind} }

func of(listed studio.Listed, limits studio.List) studio.Step {
	return studio.Step{Kind: studio.Take, Of: listed, List: limits}
}

func TestWhatStepsShow(t *testing.T) {
	h := household(t)
	for _, c := range []struct {
		draft studio.Draft
		want  string
	}{
		{steps(transactions, draw), "Zug -10.00; Cafe -25.00; Market -100.00; Landlord -1000.00; Work 3000.00"},
		{steps(transactions, studio.Step{Kind: studio.Show, List: studio.List{Rows: 1, Order: studio.Largest}}), "Work 3000.00; +4; without CHF"},
		{steps(transactions, keep("category", studio.Is, "food"), sum(studio.Added, "signed", ""), draw), "-40.00; without CHF"},
		{steps(transactions, keep("category", studio.IsNot, "food"), sum(studio.Added, "signed", ""), draw), "1915.00"},
		{steps(of(studio.Transactions, studio.List{CategoryID: "food"}), sum(studio.Added, "amount", ""), draw), "65.00; without CHF"},
		{steps(of(studio.Transactions, studio.List{MemberID: "ben"}), sum(studio.Added, "amount", ""), draw), "85.00; without CHF"},
		{steps(transactions, keep("name", studio.Contains, "AR"), draw), "Market -100.00"},
		{steps(transactions, keep("account", studio.Is, "card"), draw), "Cafe -25.00"},
		{steps(transactions, keep("kind", studio.Is, "income"), draw), "Work 3000.00"},
		{steps(transactions, keep("amount", studio.More, "100"), draw), "Landlord -1000.00; Work 3000.00; without CHF"},
		{steps(transactions, keep("amount", studio.Less, "100"), draw), "Cafe -25.00; without CHF"},
		{steps(transactions, keep("amount", studio.Is, "100"), draw), "Market -100.00; without CHF"},
		{steps(transactions, keep("amount", studio.IsNot, "100"), draw), "Cafe -25.00; Landlord -1000.00; Work 3000.00; without CHF"},
		{steps(transactions, keep("amount", studio.Contains, "100"), draw), "trouble formula; studio.problem.column"},
		{steps(transactions, keep("amount", studio.More, "much"), draw), "trouble formula; studio.problem.formula"},
		{steps(transactions, keep("amount", studio.More, ""), draw), "waiting"},
		{steps(transactions, keep("", studio.More, ""), draw), "waiting"},
		{steps(transactions, keep("day", studio.Is, "2026-03-10"), draw), "Market -100.00"},
		{steps(transactions, keep("day", studio.More, "2026-03-10"), draw), "Zug -10.00; Cafe -25.00"},
		{steps(transactions, keep("day", studio.Less, "2026-03"), draw), "empty"},
		{steps(transactions, keep("month", studio.Is, "2026-03-31"), sum(studio.Rows, "", ""), draw), "#5.00"},
		{steps(transactions, keep("day", studio.Contains, "-1"), draw), "Zug -10.00; Cafe -25.00; Market -100.00"},
		{steps(transactions, keep("day", studio.Is, "soon"), draw), "trouble formula; studio.problem.choose"},
		{steps(of(studio.Tasks, studio.List{}), keep("day", studio.More, "2026-01-01"), draw), "Call the bank"},
		{steps(transactions, keep("limit", studio.Is, "1"), draw), "trouble formula; studio.problem.column"},
		{steps(transactions, keep("name", studio.More, "a"), draw), "trouble formula; studio.problem.column"},
		{steps(of(studio.Budgets, studio.List{}), keep("used", studio.More, "50"), draw), "House 1060.00 of 2000.00 53%; without CHF"},
		{steps(of(studio.Budgets, studio.List{}), keep("limit", studio.More, "50"), draw), "House 1060.00 of 2000.00 53%; without CHF"},
		{steps(of(studio.Bills, studio.List{}), keep("status", studio.IsNot, "late"), draw), "Power 80.00"},
		{steps(transactions, sum(studio.Added, "amount", "category"), as(studio.Records)), "Pay 3000.00; House 1060.00; Food 40.00; Eating out 25.00; without CHF"},
		{steps(transactions, sum(studio.Added, "amount", "category"), as(studio.Chart)), "Pay 3000.00 7273; House 1060.00 2570; Food 40.00 97; Eating out 25.00 60; leads Pay72.73%; without CHF"},
		{steps(transactions, sum(studio.Rows, "", "account"), as(studio.Chart)), "Bank #3.00 6000; Abroad #1.00 2000; Card #1.00 2000; leads Bank60.00%"},
		{steps(transactions, sum(studio.Rows, "", "day"), as(studio.Records)), "03-02 #1.00; 03-03 #1.00; 03-10 #1.00; 03-12 #1.00; 03-14 #1.00"},
		{steps(transactions, sum(studio.Added, "amount", "month"), as(studio.Chart)), "03-18 4125.00; highest 4125.00; without CHF"},
		{steps(transactions, sum(studio.Added, "amount", "day"), as(studio.Chart)), "03-02 3000.00; 03-03 1000.00; 03-10 100.00; 03-12 25.00; 03-14 0.00; highest 3000.00; without CHF"},
		{steps(transactions, sum(studio.Average, "amount", "account"), draw), "Bank 1366.67; Card 25.00; without CHF"},
		{steps(transactions, sum(studio.Rows, "", "kind"), sum(studio.Greatest, "amount", ""), draw), "#4.00"},
		{steps(transactions, sum(studio.Average, "amount", ""), draw), "1031.25; without CHF"},
		{steps(transactions, sum(studio.Smallest, "amount", ""), draw), "25.00; without CHF"},
		{steps(transactions, sum(studio.Greatest, "signed", ""), draw), "3000.00; without CHF"},
		{steps(transactions, sum(studio.Rows, "", ""), draw), "#5.00"},
		{steps(transactions, keep("name", studio.Is, "nobody"), sum(studio.Added, "amount", ""), draw), "0.00"},
		{steps(transactions, keep("name", studio.Is, "nobody"), sum(studio.Average, "amount", ""), draw), "trouble formula; studio.problem.noValue"},
		{steps(transactions, keep("name", studio.Is, "nobody"), sum(studio.Added, "amount", "kind"), as(studio.Chart)), "empty"},
		{steps(transactions, sum(studio.Added, "", ""), draw), "waiting"},
		{steps(transactions, sum("", "", ""), draw), "waiting"},
		{steps(transactions, sum(studio.Added, "name", ""), draw), "trouble formula; studio.problem.column"},
		{steps(transactions, sum(studio.Added, "gone", ""), draw), "trouble formula; studio.problem.column"},
		{steps(transactions, sum(studio.Rows, "", "amount"), draw), "trouble formula; studio.problem.column"},
		{steps(transactions, sum(studio.Rows, "", "gone"), draw), "trouble formula; studio.problem.column"},
		{steps(of(studio.Goals, studio.List{}), sum(studio.Rows, "", "kind"), draw), "financial #1.00"},
		{steps(of(studio.Budgets, studio.List{}), sum(studio.Added, "limit", "category"), draw), "House 2000.00; without CHF"},
		{steps(of(studio.Bills, studio.List{}), sum(studio.Added, "amount", "status"), draw), "open 80.00"},
		{steps(of(studio.Accounts, studio.List{}), sum(studio.Added, "amount", ""), draw), "3675.00; without CHF"},
		{steps(of(studio.Categories, studio.List{}), sum(studio.Added, "amount", ""), draw), "1125.00; without CHF"},
		{steps(take("income"), draw), "3000.00"},
		{steps(take(""), draw), "waiting"},
		{steps(take("income + 1"), draw), "3001.00"},
		{steps(take("income"), as(studio.Records)), "trouble formula; studio.problem.steps"},
		{steps(take("income"), as(studio.Chart)), "trouble formula; studio.problem.steps"},
		{steps(transactions, as(studio.Chart)), "trouble formula; studio.problem.steps"},
		{steps(transactions, as(studio.Figure)), "trouble formula; studio.problem.steps"},
		{steps(transactions), "waiting"},
		{steps(), "waiting"},
		{steps(take("income"), studio.Step{Kind: studio.Show, Line: studio.Line{Target: "expense", Below: "of {{expense}}", Compare: true}}), "3000.00 (of 1125.00) of 1125.00 266% before 1000.00 change 2000.00; without CHF"},
		{steps(take("income"), studio.Step{Kind: studio.Show, Line: studio.Line{Target: "gone"}}), "trouble figure; studio.problem.unknown"},
		{steps(named("spent", take("expense")), studio.Step{Kind: studio.Work, Formula: "spent / income * 100"}, studio.Step{Kind: studio.Show, Line: studio.Line{Shown: studio.Percent, Below: "for {{spent}}"}}), "37.50% (for 1125.00); without CHF"},
		{steps(named("x", studio.Step{Kind: studio.Work, Formula: "y"}), named("y", studio.Step{Kind: studio.Work, Formula: "x"}), draw), "trouble formula; studio.problem.circle"},
		{steps(named("x", studio.Step{Kind: studio.Work, Formula: "x + 1"}), draw), "trouble formula; studio.problem.circle"},
		{steps(named("income", studio.Step{Kind: studio.Work, Formula: "income * 2"}), draw), "6000.00"},
		{steps(from(keep("name", studio.Is, "a"), "b"), from(keep("name", studio.Is, "a"), "a")), "trouble formula; studio.problem.circle"},
		{steps(named("rows", transactions), studio.Step{Kind: studio.Work, Formula: "rows + 1"}, draw), "trouble figure; studio.problem.unknown"},
		{steps(named("bad", take("1 / 0")), studio.Step{Kind: studio.Work, Formula: "bad + 1"}, draw), "trouble formula; studio.problem.noValue"},
		{steps(named("bad", of(studio.Transactions, studio.List{AccountID: "gone"})), studio.Step{Kind: studio.Work, Formula: "bad + 1"}, draw), "trouble formula; studio.problem.noValue"},
		{steps(take("income"), take("expense"), from(studio.Step{Kind: studio.Choose, Formula: "income > expense"}, "a", "b"), draw), "3000.00"},
		{steps(take("income"), take("expense"), from(studio.Step{Kind: studio.Choose, Formula: "income < expense"}, "a", "b"), draw), "1125.00; without CHF"},
		{steps(take("income"), from(studio.Step{Kind: studio.Choose, Formula: "1 > 2"}, "a"), draw), "waiting"},
		{steps(take("income"), from(studio.Step{Kind: studio.Choose, Formula: ""}, "a"), draw), "waiting"},
		{steps(take("income"), studio.Step{Kind: studio.Show, Value: "In"}, of(studio.Tasks, studio.List{}), draw, from(studio.Step{Kind: studio.Join}, "b", "d")), "[3000.00]; [Call the bank; Attic]"},
		{steps(take("gone"), draw, take("income"), draw, from(studio.Step{Kind: studio.Join}, "b", "d")), "[trouble figure; studio.problem.unknown]; [3000.00]"},
		{steps(take("income"), from(studio.Step{Kind: studio.Join}, "a")), "trouble formula; studio.problem.steps"},
		{steps(studio.Step{Kind: studio.Join}), "waiting"},
		{steps(take(""), draw, studio.Step{Kind: studio.Join}), "waiting"},
		{steps(studio.Step{Kind: studio.Button, Press: studio.AddTask, Value: "Buy tea"}), "button a addTask Buy tea"},
		{steps(studio.Step{Kind: studio.Button}), "waiting"},
		{steps(studio.Step{Kind: "odd"}, draw), "trouble formula; studio.problem.steps"},
		{steps(studio.Step{Kind: studio.Former}, draw), "trouble formula; studio.problem.steps"},
		{steps(studio.Step{Kind: studio.Take, Chart: studio.ChartOf{Over: studio.Flow, Months: 2}}, draw), "02-28 1000.00/200.00; 03-18 3000.00/1125.00; kept 2675.00; without CHF"},
		{steps(studio.Step{Kind: studio.Take, Chart: studio.ChartOf{Over: studio.Flow, Months: 2}}, sum(studio.Added, "amount", ""), draw), "trouble formula; studio.problem.column"},
		{steps(studio.Step{Kind: studio.Take, Chart: studio.ChartOf{Over: studio.Shares}}, sum(studio.Greatest, "amount", ""), draw), "1060.00; without CHF"},
		{steps(studio.Step{Kind: studio.Take, Chart: studio.ChartOf{Over: studio.Shares}}, draw), "House 1060.00 9422; Food 65.00 578; leads House94.22%; without CHF"},
		{steps(studio.Step{Kind: studio.Take, Chart: studio.ChartOf{Over: studio.OfFigure, Formula: "savings_rate", Months: 2}}, sum(studio.Average, "amount", ""), draw), "#71.25; without CHF"},
		{steps(studio.Step{Kind: studio.Take, Chart: studio.ChartOf{Over: studio.Spending, CategoryID: "gone"}}, draw), "trouble record"},
		{steps(studio.Step{Kind: studio.Take, Chart: studio.ChartOf{Over: studio.Spending, Months: 2}}, keep("month", studio.Less, "2026-03"), draw), "02-28 200.00; without CHF"},
		{steps(take("income"), keep("name", studio.Is, "a"), draw), "trouble formula; studio.problem.column"},
	} {
		if got := text(h.show(t, c.draft)); got != c.want {
			t.Errorf("%+v\n shows %s\nwant %s", c.draft, got, c.want)
		}
	}
}

// TestWhatStepsSay checks what the form learns of each step.
func TestWhatStepsSay(t *testing.T) {
	h := household(t)
	shown := h.show(t, steps(transactions, sum(studio.Added, "amount", "category"), take("savings_rate"), of(studio.Tasks, studio.List{MemberID: "gone"}), take("1 / 0"), take(""), as(studio.Chart), from(draw, "b")))
	var got []string
	for _, step := range shown.Steps {
		var columns []string
		for _, column := range step.Columns {
			columns = append(columns, column.Name)
		}
		one := fmt.Sprintf("%s %d %v %s %s", step.ID, step.Rows, step.Grouped, value(step.Value), strings.Join(columns, " "))
		if step.Problem != nil {
			one += step.Problem.Field + " " + step.Problem.Code
		}
		got = append(got, one)
	}
	if want := []string{
		"a 5 false nothing name category account kind amount signed day month", "b 4 true nothing category amount", "c -1 false 62.50% ",
		"d -1 false nothing list studio.problem.choose", "e -1 false nothing formula studio.problem.zero", "f -1 false nothing ", "g -1 false nothing ", "h -1 false nothing ",
	}; !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestMadeOfSteps checks that a tile shows the same when it is made of steps.
// TestWhatStepsWaitFor fails when a form cannot tell a step that needs a choice from one that waits for
// another, or from one that has nothing to say.
func TestWhatStepsWaitFor(t *testing.T) {
	h := household(t)
	flow := studio.Step{Kind: studio.Take, Chart: studio.ChartOf{Over: studio.Flow, Months: 6}}
	named := take("")
	named.Name = "mine"
	for _, c := range []struct {
		name  string
		draft studio.Draft
		want  []studio.StepWait
	}{
		{"nothing to choose", steps(transactions, draw), []studio.StepWait{"", ""}},
		{"a chart in and out", steps(flow, draw), []studio.StepWait{"", ""}},
		{"no column yet", steps(transactions, studio.Step{Kind: studio.Keep}, draw), []studio.StepWait{"", studio.WaitsForChoice, studio.WaitsForStep}},
		{"no figure yet", steps(take(""), draw), []studio.StepWait{studio.WaitsForChoice, studio.WaitsForStep}},
		{"nothing before it", steps(draw), []studio.StepWait{studio.WaitsForChoice}},
		{"a formula that names one", steps(named, studio.Step{Kind: studio.Work, Formula: "mine * 2"}), []studio.StepWait{studio.WaitsForChoice, studio.WaitsForStep}},
		{"a problem is no waiting", steps(take("1 / 0"), draw), []studio.StepWait{"", ""}},
	} {
		var got []studio.StepWait
		for _, step := range h.show(t, c.draft).Steps {
			if got = append(got, step.Waits); step.Waits != "" && step.Problem != nil {
				t.Errorf("%s: %s waits and has a problem", c.name, step.ID)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestMadeOfSteps(t *testing.T) {
	h := household(t)
	one := figure("expense")
	one.Lines[0] = studio.Line{Formula: "expense", Target: "income", Below: "of {{income}}", Compare: true}
	for _, d := range []studio.Draft{
		one, figure("savings_rate"), figure("income / 3"), list(studio.List{Of: studio.Transactions, CategoryID: "food", Order: studio.Largest, Rows: 2}), list(studio.List{Of: studio.Budgets}),
		chart(studio.ChartOf{Over: studio.Flow, Months: 3}), chart(studio.ChartOf{Over: studio.Shares}), chart(studio.ChartOf{Over: studio.OfFigure, Formula: "savings_rate", Months: 3}), steps(transactions, draw),
	} {
		made, err := h.ToSteps(t.Context(), d)
		if err != nil {
			t.Fatal(err)
		}
		if before, after := text(h.show(t, d)), text(h.show(t, made)); before != after || made.Kind != studio.Steps {
			t.Errorf("%s shows %s\nand of steps %s", d.Kind, before, after)
		}
	}
	made, err := h.ToSteps(t.Context(), figure("income", "expense"))
	if err != nil {
		t.Fatal(err)
	}
	if got := text(h.show(t, made)); got != "[3000.00]; [1125.00; without CHF]; without CHF" {
		t.Errorf("two figures show %s", got)
	}
	if _, err := h.ToSteps(t.Context(), note("Hello")); problems(err) != "kind steps" {
		t.Errorf("a note became steps: %v", err)
	}
}

// TestCardsOfEarlierVersions checks the steps that only cards of the earlier builder have.
func TestCardsOfEarlierVersions(t *testing.T) {
	node := func(id string, kind string, props ...string) cardgraph.Node {
		n := cardgraph.Node{ID: cardgraph.NodeID(id), Kind: kind, Props: map[string]string{}}
		for i := 0; i < len(props); i += 2 {
			n.Props[props[i]] = props[i+1]
		}
		return n
	}
	rows, shown := node("rows", cardgraph.KindSourceDataset, "which", "transactions"), node("list", cardgraph.KindVizList, "limit", "10")
	income, spent := node("in", cardgraph.KindSourceScalar, "name", "income"), node("out", cardgraph.KindSourceScalar, "name", "expense")
	filter := func(props ...string) []cardgraph.Node {
		return []cardgraph.Node{rows, node("keep", cardgraph.KindFilter, props...), shown}
	}
	rule := func(props ...string) []cardgraph.Node {
		return []cardgraph.Node{rows, node("keep", cardgraph.KindRule, props...), shown}
	}
	through := [][3]string{{"rows", "keep", "in"}, {"keep", "list", "in"}}
	const all = "Zug -10.00; Cafe -25.00; Market -100.00; Landlord -1000.00; Work 3000.00; Market -200.00; Work 1000.00"
	for name, c := range map[string]struct {
		nodes []cardgraph.Node
		edges [][3]string
		want  string
	}{
		"at least":             {filter("col", "amount", "op", ">=", "value", "100"), through, "Market -100.00; Landlord -1000.00; Work 3000.00; Market -200.00; Work 1000.00; without CHF"},
		"at most":              {filter("col", "amount", "op", "<=", "value", "100"), through, "Cafe -25.00; Market -100.00; without CHF"},
		"no column":            {filter("op", ">=", "value", "100"), through, all},
		"an unknown test":      {filter("col", "payee", "op", "~", "value", "cafe"), through, "Cafe -25.00"},
		"words":                {rule("textcol", "desc", "any", "land, MARK,"), through, "Market -100.00; Landlord -1000.00; Market -200.00"},
		"words and an amount":  {rule("textcol", "desc", "any", "land,mark", "min", "0", "max", "500"), through, "Market -100.00; Market -200.00"},
		"between two amounts":  {rule("amountcol", "amount", "min", "100", "max", "1000"), through, "Market -100.00; Landlord -1000.00; Market -200.00; Work 1000.00; without CHF"},
		"a rule of nothing":    {rule("textcol", "desc", "any", " , ", "min", "much"), through, all},
		"a rule about no word": {rule("textcol", "gone", "any", "x"), through, "trouble formula; studio.problem.column"},
		"a figure and another": {[]cardgraph.Node{income, spent, node("v", cardgraph.KindVizStat, "title", "Money")}, [][3]string{{"in", "v", "value"}, {"out", "v", "prev"}}, "3000.00 before 1125.00 change 1875.00; without CHF"},
		"a share":              {[]cardgraph.Node{node("rate", cardgraph.KindSourceScalar, "name", "savings_rate"), node("v", cardgraph.KindVizStat, "format", "percent")}, [][3]string{{"rate", "v", "value"}}, "62.50%; without CHF"},
		"a figure of rows":     {[]cardgraph.Node{rows, node("v", cardgraph.KindVizStat)}, [][3]string{{"rows", "v", "value"}}, "trouble formula; studio.problem.steps"},
		"a figure of nothing":  {[]cardgraph.Node{node("v", cardgraph.KindVizStat)}, nil, "trouble formula; studio.problem.choose"},
		"a coloured figure":    {[]cardgraph.Node{income, node("k", cardgraph.KindVizKPI), node("red", cardgraph.KindLiteralColor, "value", "red"), node("v", cardgraph.KindStyleAccent)}, [][3]string{{"in", "k", "value"}, {"k", "v", "in"}, {"red", "v", "accent"}}, "3000.00"},
	} {
		h := household(t)
		id := h.card(t, "Mine", c.nodes, c.edges...)
		got, err := h.Tile(t.Context(), id, studio.View{})
		if err != nil {
			t.Fatal(err)
		}
		if text(got) != c.want {
			t.Errorf("%s: %s, want %s", name, text(got), c.want)
		}
	}
}

// card stores a card of the builder of an earlier version.
func (h *home) card(t *testing.T, name string, nodes []cardgraph.Node, edges ...[3]string) string {
	t.Helper()
	graph := cardgraph.Graph{Root: nodes[len(nodes)-1].ID, Nodes: nodes}
	for _, edge := range edges {
		graph.Edges = append(graph.Edges, cardgraph.Edge{From: cardgraph.PortRef{Node: cardgraph.NodeID(edge[0]), Port: "out"}, To: cardgraph.PortRef{Node: cardgraph.NodeID(edge[1]), Port: edge[2]}})
	}
	raw, err := json.Marshal(map[string]cardgraph.Graph{name: graph})
	if err != nil {
		t.Fatal(err)
	}
	h.Store.Write(t, "appkv", "cashflux:wb-cards", string(raw))
	return "wb:" + name
}

func TestStepsSignedSumsAndLargestBySize(t *testing.T) {
	f := kerneltest.New(t)
	h := &home{Fixture: f, API: studio.New(f.Kernel, studio.Deeds{})}
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(1000_00), OwnerID: domain.GroupOwnerID},
		domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: usd(-2000_00), LiabilitySign: domain.LiabilityNegativeOwed, OwnerID: domain.GroupOwnerID},
	)
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "groc", Name: "Groceries", Kind: domain.KindExpense},
		domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense},
	)
	kerneltest.Seed(t, f, kernel.Budgets,
		domain.Budget{ID: "b-groc", Name: "Groceries", CategoryID: "groc", Period: domain.PeriodMonthly, Limit: usd(500_00), OwnerID: domain.GroupOwnerID},
		domain.Budget{ID: "b-shop", Name: "Shopping", CategoryID: "shop", Period: domain.PeriodMonthly, Limit: usd(500_00), OwnerID: domain.GroupOwnerID},
	)
	// Groceries: $20 spent. Shopping: $60 spent + $100 unlinked MoneyBack => net -$40.
	// Total net spending = -$20.00; Shopping has larger magnitude ($40 > $20).
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "t-groc", AccountID: "chk", Date: day(time.March, 3), Payee: "Market", Amount: usd(-20_00), CategoryID: "groc"},
		domain.Transaction{ID: "t-shop", AccountID: "chk", Date: day(time.March, 4), Payee: "Store", Amount: usd(-60_00), CategoryID: "shop"},
		domain.Transaction{ID: "t-back", AccountID: "chk", Date: day(time.March, 5), Payee: "Return", Amount: usd(100_00), CategoryID: "shop", MoneyBack: true},
	)

	for _, c := range []struct {
		name  string
		draft studio.Draft
		want  string
	}{
		{"categories added", steps(of(studio.Categories, studio.List{}), sum(studio.Added, "amount", ""), draw), "-20.00"},
		{"categories average", steps(of(studio.Categories, studio.List{}), sum(studio.Average, "amount", ""), draw), "-10.00"},
		{"categories greatest", steps(of(studio.Categories, studio.List{}), sum(studio.Greatest, "amount", ""), draw), "20.00"},
		{"categories smallest", steps(of(studio.Categories, studio.List{}), sum(studio.Smallest, "amount", ""), draw), "-40.00"},
		{"categories count", steps(of(studio.Categories, studio.List{}), sum(studio.Rows, "", ""), draw), "#2.00"},
		{"categories largest by size", steps(of(studio.Categories, studio.List{}), studio.Step{Kind: studio.Show, List: studio.List{Order: studio.Largest}}), "Shopping -40.00; Groceries 20.00"},
		{"budgets added", steps(of(studio.Budgets, studio.List{}), sum(studio.Added, "amount", ""), draw), "-20.00"},
		{"budgets smallest", steps(of(studio.Budgets, studio.List{}), sum(studio.Smallest, "amount", ""), draw), "-40.00"},
		{"budgets largest by size", steps(of(studio.Budgets, studio.List{}), studio.Step{Kind: studio.Show, List: studio.List{Order: studio.Largest}}), "Shopping -40.00 of 500.00 -8%; Groceries 20.00 of 500.00 4%"},
		{"accounts added", steps(of(studio.Accounts, studio.List{}), sum(studio.Added, "amount", ""), draw), "-980.00"},
		{"accounts largest by size", steps(of(studio.Accounts, studio.List{}), studio.Step{Kind: studio.Show, List: studio.List{Order: studio.Largest}}), "Card -2000.00; Checking 1020.00"},
		{"transactions spending added", steps(transactions, keep("kind", studio.Is, "spending"), sum(studio.Added, "amount", ""), draw), "-20.00"},
		{"transactions largest by size", steps(transactions, studio.Step{Kind: studio.Show, List: studio.List{Order: studio.Largest}}), "Return 100.00; Store -60.00; Market -20.00"},
		{"grouped by category largest by size", steps(transactions, sum(studio.Added, "amount", "category"), as(studio.Records)), "Shopping -40.00; Groceries 20.00"},
	} {
		if got := text(h.show(t, c.draft)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
