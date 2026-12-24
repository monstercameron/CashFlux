// SPDX-License-Identifier: MIT

package tiles

import (
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/cardgraph"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// nowhere is the id of a step that does not exist: what an input that was never connected takes
// from, so that the tile says that something is missing.
const nowhere = "-"

// FromCard turns a card of the builder into a tile made of steps.
func FromCard(id, title string, graph cardgraph.Graph) Tile {
	card := card{graph: graph, inputs: map[cardgraph.NodeID]map[string]string{}, names: map[string]string{}}
	card.name()
	for _, edge := range graph.Edges {
		if card.inputs[edge.To.Node] == nil {
			card.inputs[edge.To.Node] = map[string]string{}
		}
		card.inputs[edge.To.Node][edge.To.Port] = string(edge.From.Node)
	}
	t := Tile{ID: id, Title: title, Kind: Stepped, Time: OnPage}
	for _, node := range card.inOrder() {
		t.Steps = append(t.Steps, card.step(node))
	}
	t.Width = t.fit(max(graph.Cols, Half))
	t.anyDay()
	return t
}

type card struct {
	graph  cardgraph.Graph
	inputs map[cardgraph.NodeID]map[string]string
	// names is what formulas call each step.
	names map[string]string
}

// name gives every step whose value a formula can take a name.
func (c *card) name() {
	taken := map[string]bool{}
	for _, node := range c.graph.Nodes {
		if node.Var != "" {
			c.names[string(node.ID)] = node.Var
			taken[node.Var] = true
		}
	}
	for _, node := range c.graph.Nodes {
		if node.Var != "" {
			continue
		}
		name := "step_" + strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' {
				return r
			}
			return '_'
		}, strings.ToLower(string(node.ID)))
		for taken[name] {
			name += "_"
		}
		taken[name], c.names[string(node.ID)] = true, name
	}
}

// inOrder returns the nodes so that each stands after those it takes from, and the one that the card
// shows last. A card that goes in a circle keeps its order.
func (c *card) inOrder() []cardgraph.Node {
	order, err := cardgraph.TopoOrder(c.graph)
	if err != nil {
		return c.graph.Nodes
	}
	if at := slices.Index(order, c.graph.Root); at >= 0 {
		order = append(slices.Delete(order, at, at+1), c.graph.Root)
	}
	out := make([]cardgraph.Node, 0, len(order))
	for _, id := range order {
		for _, node := range c.graph.Nodes {
			if node.ID == id {
				out = append(out, node)
				break
			}
		}
	}
	return out
}

// from returns the steps behind some inputs of a node.
func (c *card) from(node cardgraph.Node, ports ...string) []string {
	out := make([]string, 0, len(ports))
	for _, port := range ports {
		source := c.inputs[node.ID][port]
		if source == "" {
			source = nowhere
		}
		out = append(out, source)
	}
	return out
}

// called returns the name of the step behind an input.
func (c *card) called(node cardgraph.Node, port string) string {
	if name, ok := c.names[c.inputs[node.ID][port]]; ok {
		return name
	}
	return "nothing"
}

// step turns a node into a step. One that no step of today can say stays as it was.
func (c *card) step(node cardgraph.Node) Step {
	s := Step{ID: string(node.ID), Name: c.names[string(node.ID)]}
	set := node.Props
	old := &Old{Kind: node.Kind, Props: set, Inputs: c.inputs[node.ID]}
	switch node.Kind {
	case cardgraph.KindSourceScalar:
		s.Kind, s.Formula = Take, strings.TrimSpace(set["name"])
	case cardgraph.KindLiteralNumber:
		s.Kind, s.Formula = Work, strings.TrimSpace(set["value"])
	case cardgraph.KindLiteralBool:
		s.Kind, s.Formula = Work, "1 == 0"
		if strings.EqualFold(strings.TrimSpace(set["value"]), "true") {
			s.Formula = "1 == 1"
		}
	case cardgraph.KindCompare:
		s.Kind, s.Formula = Work, c.called(node, "a")+" "+strings.TrimSpace(set["op"])+" "+c.called(node, "b")
	case cardgraph.KindFormula:
		s.Kind = Work
		s.Formula = figures.Rename(set["expr"], func(name string) string {
			if (name == "a" || name == "b") && c.inputs[node.ID][name] != "" {
				return c.called(node, name)
			}
			return name
		})
	case cardgraph.KindBranchNumber:
		s.Kind, s.Formula, s.From = Choose, c.called(node, "cond"), c.from(node, "whenTrue", "whenFalse")
	case cardgraph.KindVizKPI, cardgraph.KindVizText, cardgraph.KindVizBadge, cardgraph.KindVizProgress:
		s.Kind, s.As, s.From, s.Line = Show, Figure, c.from(node, "value"), c.line(node)
	case cardgraph.KindVizChart:
		s.Kind, s.As, s.From = Show, Charted, c.from(node, "series")
	case cardgraph.KindVizList:
		s.Kind, s.As, s.From = Show, Records, c.from(node, "in")
		if limit, err := strconv.Atoi(strings.TrimSpace(set["limit"])); err == nil {
			s.List.Rows = rows(limit)
		}
	case cardgraph.KindVizStack:
		s.Kind = Join
		for _, port := range []string{"block1", "block2", "block3", "block4"} {
			if source := c.inputs[node.ID][port]; source != "" {
				s.From = append(s.From, source)
			}
		}
	case cardgraph.KindUIButton, cardgraph.KindUIToggle:
		return button(s, set, old)
	default:
		return c.rows(node, s, old)
	}
	if s.Kind == Show {
		s.Value = strings.TrimSpace(set["title"])
	}
	return s
}

// line is how a figure of a card was shown: as a percentage, with a line below and out of something.
func (c *card) line(node cardgraph.Node) Line {
	line := Line{Below: oldText(node.Props["sub"])}
	if node.Props["format"] == AsPercent {
		line.Shown = AsPercent
	}
	inputs := c.inputs[node.ID]
	if inputs["max"] != "" {
		line.Target = c.called(node, "max")
	}
	for _, other := range c.graph.Nodes {
		if string(other.ID) == inputs["sub"] && other.Kind == cardgraph.KindLiteralText {
			line.Below = other.Props["value"]
		}
	}
	return line
}

// rows turns a node about rows into a step.
func (c *card) rows(node cardgraph.Node, s Step, old *Old) Step {
	set := node.Props
	test := map[string]string{"==": "is", "": "is", "!=": "isNot", "contains": "contains", ">": "more", "<": "less"}[set["op"]]
	column := OldColumn(strings.TrimSpace(set["col"]))
	switch {
	case node.Kind == cardgraph.KindSourceDataset && slices.Contains([]string{Transactions, Accounts, Budgets, Goals, Bills, Tasks}, set["which"]):
		s.Kind, s.Of = Take, set["which"]
	case node.Kind == cardgraph.KindSourceDataset && set["which"] == "net_worth_series":
		s.Kind, s.Chart = Take, Chart{Over: OverWorth, Months: 6}
	case node.Kind == cardgraph.KindFilter && test != "" && column != "":
		s.Kind, s.From, s.Column, s.Test, s.Value = Keep, c.from(node, "in"), column, test, oldValue(column, set["value"])
	case node.Kind == cardgraph.KindGroupBy:
		s.Kind, s.From, s.Column, s.Sum, s.By = AddUp, c.from(node, "in"), OldColumn(set["value"]), oldSum(set["fn"]), OldColumn(set["group"])
	case node.Kind == cardgraph.KindAggregate:
		s.Kind, s.From, s.Column, s.Sum = AddUp, c.from(node, "in"), column, oldSum(set["fn"])
	default:
		s.Kind, s.Old = Former, old
		for _, port := range []string{"in", "value", "prev"} {
			if source := old.Inputs[port]; source != "" {
				s.From = append(s.From, source)
			}
		}
	}
	return s
}

func oldSum(fn string) string {
	switch fn {
	case "count":
		return "rows"
	case "avg":
		return "average"
	case "min":
		return "smallest"
	case "max":
		return "greatest"
	}
	return "added"
}

// button turns a button or a switch into a button. A switch said "Mark all updated" and booked the
// payments that were due (#633), so a label that came with it is dropped and the button says what it
// does.
func button(s Step, set map[string]string, old *Old) Step {
	s.Kind = Button
	switch workflow.ActionKind(set["action"]) {
	case workflow.ActionPostRecurring:
		s.Press = "bookDue"
	case workflow.ActionApplyRules:
		s.Press = "applyRules"
	case workflow.ActionCreateTask:
		s.Press = "addTask"
	default:
		s.Kind, s.Old = Former, old
		return s
	}
	if label := strings.TrimSpace(set["label"]); !slices.Contains([]string{"", "Run", "Done", "Mark all updated"}, label) {
		s.Value = label
	}
	return s
}
