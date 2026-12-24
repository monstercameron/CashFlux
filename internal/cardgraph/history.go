// SPDX-License-Identifier: MIT

package cardgraph

import "maps"

// History holds undo and redo snapshots for a widget builder graph, keeping
// consecutive typing changes in the same field as a single undo step.
type History struct {
	Undo    []Graph
	Redo    []Graph
	lastKey string
}

// CloneGraph returns a deep copy of g so later mutations cannot alter saved history snapshots.
func CloneGraph(g Graph) Graph {
	out := g
	if g.Nodes != nil {
		out.Nodes = make([]Node, len(g.Nodes))
		for i, n := range g.Nodes {
			cp := n
			if n.Props != nil {
				cp.Props = maps.Clone(n.Props)
			}
			out.Nodes[i] = cp
		}
	}
	if g.Edges != nil {
		out.Edges = append([]Edge(nil), g.Edges...)
	}
	return out
}

// Push records a discrete edit snapshot (add/delete node, wire/disconnect edge,
// resize, preset/card load) and clears the redo stack.
func (h *History) Push(prev Graph) {
	h.Undo = append(h.Undo, CloneGraph(prev))
	h.Redo = nil
	h.lastKey = ""
}

// PushTyped records prev only when starting a new typing run for fieldKey, so
// typing multiple characters in one field collapses into a single undo step.
func (h *History) PushTyped(prev Graph, fieldKey string) {
	if fieldKey == "" || h.lastKey != fieldKey {
		h.Undo = append(h.Undo, CloneGraph(prev))
		h.lastKey = fieldKey
	}
	h.Redo = nil
}

// BreakCoalesce ends the active typing run so the next keystroke begins a new undo step.
func (h *History) BreakCoalesce() {
	h.lastKey = ""
}

// PopUndo pops the most recent snapshot, pushing current onto Redo.
func (h *History) PopUndo(current Graph) (Graph, bool) {
	if len(h.Undo) == 0 {
		return current, false
	}
	prev := h.Undo[len(h.Undo)-1]
	h.Undo = h.Undo[:len(h.Undo)-1]
	h.Redo = append(h.Redo, CloneGraph(current))
	h.lastKey = ""
	return CloneGraph(prev), true
}

// PopRedo pops the most recently undone snapshot, pushing current onto Undo.
func (h *History) PopRedo(current Graph) (Graph, bool) {
	if len(h.Redo) == 0 {
		return current, false
	}
	next := h.Redo[len(h.Redo)-1]
	h.Redo = h.Redo[:len(h.Redo)-1]
	h.Undo = append(h.Undo, CloneGraph(current))
	h.lastKey = ""
	return CloneGraph(next), true
}
