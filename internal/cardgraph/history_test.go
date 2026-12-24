// SPDX-License-Identifier: MIT

package cardgraph

import "testing"

func TestHistoryCoalescesTypingAndRestoresSize(t *testing.T) {
	var h History
	g := Graph{
		Cols:  2,
		Rows:  1,
		Nodes: []Node{{ID: "n1", Kind: "kpi", Props: map[string]string{"title": ""}}},
	}

	// Typing "Cash" into one field creates a single undo step.
	for _, typed := range []string{"C", "Ca", "Cas", "Cash"} {
		h.PushTyped(g, "prop:n1:title")
		g = CloneGraph(g)
		g.Nodes[0].Props["title"] = typed
	}
	if len(h.Undo) != 1 {
		t.Fatalf("typing 4 letters produced %d undo steps, want 1", len(h.Undo))
	}

	// Typing into a second field creates a second undo step.
	h.PushTyped(g, "var:n1")
	g = CloneGraph(g)
	g.Nodes[0].Var = "my_cash"
	if len(h.Undo) != 2 {
		t.Fatalf("typing in second field produced %d undo steps, want 2", len(h.Undo))
	}

	// BreakCoalesce starts a fresh undo step even for the same field.
	h.BreakCoalesce()
	h.PushTyped(g, "var:n1")
	g = CloneGraph(g)
	g.Nodes[0].Var = "cash_total"
	if len(h.Undo) != 3 {
		t.Fatalf("after BreakCoalesce got %d undo steps, want 3", len(h.Undo))
	}

	// Discrete edge wire and resize each record an undo step and clear redo.
	h.Push(g)
	g = CloneGraph(g)
	g.Edges = append(g.Edges, Edge{From: PortRef{Node: "n0", Port: OutPort}, To: PortRef{Node: "n1", Port: "in"}})

	h.Push(g)
	g = CloneGraph(g)
	g.Cols, g.Rows = 4, 2

	// Undo restores size.
	prev, ok := h.PopUndo(g)
	if !ok || prev.Cols != 2 || prev.Rows != 1 {
		t.Fatalf("undo after resize = (%d,%d, ok=%v), want (2,1, true)", prev.Cols, prev.Rows, ok)
	}
	g = prev

	// Undo removes wired edge.
	prev, ok = h.PopUndo(g)
	if !ok || len(prev.Edges) != 0 {
		t.Fatalf("undo after wire = (edges=%d, ok=%v), want (0, true)", len(prev.Edges), ok)
	}
	g = prev

	// Redo brings back edge and size.
	nx, ok := h.PopRedo(g)
	if !ok || len(nx.Edges) != 1 {
		t.Fatalf("redo wire = (edges=%d, ok=%v), want (1, true)", len(nx.Edges), ok)
	}
	g = nx
	nx, ok = h.PopRedo(g)
	if !ok || nx.Cols != 4 || nx.Rows != 2 {
		t.Fatalf("redo resize = (%d,%d, ok=%v), want (4,2, true)", nx.Cols, nx.Rows, ok)
	}
	g = nx

	// Undo back through resize, wire, and the three typing steps.
	for _, want := range []struct {
		cols, rows int
		edges      int
		v, title   string
	}{
		{2, 1, 1, "cash_total", "Cash"},
		{2, 1, 0, "cash_total", "Cash"},
		{2, 1, 0, "my_cash", "Cash"},
		{2, 1, 0, "", "Cash"},
		{2, 1, 0, "", ""},
	} {
		prev, ok = h.PopUndo(g)
		if !ok || prev.Cols != want.cols || prev.Rows != want.rows || len(prev.Edges) != want.edges || prev.Nodes[0].Var != want.v || prev.Nodes[0].Props["title"] != want.title {
			t.Fatalf("undo = (cols=%d rows=%d edges=%d var=%q title=%q ok=%v), want (%d,%d,%d,%q,%q,true)",
				prev.Cols, prev.Rows, len(prev.Edges), prev.Nodes[0].Var, prev.Nodes[0].Props["title"], ok,
				want.cols, want.rows, want.edges, want.v, want.title)
		}
		g = prev
	}
	if _, ok := h.PopUndo(g); ok {
		t.Fatal("expected empty undo stack")
	}
}
