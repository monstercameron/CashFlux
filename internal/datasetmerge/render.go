// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/categoryids"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/docexpiry"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/smoothing"
	"github.com/monstercameron/CashFlux/internal/tiles"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// become says which id comes in the place of one.
type become = func(table, id string) string

// render returns a record of the source as the target gets it.
func (j *join) render(n *node) (tree, error) {
	id := j.current(n)
	switch n.table {
	case kernel.TransferGroups:
		sides := tree{}
		for side := range n.record["sides"].(tree) {
			sides[j.now(kernel.Transactions.Table(), side)] = true
		}
		return tree{"id": id, "sides": sides}, nil
	case kernel.History.Table():
		return j.entry(n)
	}
	out := clone(n.record)
	j.followNames(n.table, out, func(key) {})
	if err := j.followKeys(n, out); err != nil {
		return nil, err
	}
	followIDs(n.table, out, j.now)
	j.finish(n, out, id)
	return out, nil
}

// followIDs replaces the ids that a record names. Those that say what they are for in a form of their own are left to
// followKeys, because only the source knows what they were made from.
func followIDs(table string, record tree, now become) {
	kernel.Follow(kernel.Pointers(table), record, now)
	switch table {
	case kernel.TransferGroups:
		sides := tree{}
		for side := range record["sides"].(tree) {
			sides[now(kernel.Transactions.Table(), side)] = true
		}
		record["sides"] = sides
	case kernel.Goals.Table():
		if custom, ok := record["custom"].(tree); ok && text(custom, smoothing.GoalCustomKey) != "" {
			custom[smoothing.GoalCustomKey] = now(kernel.Recurring.Table(), text(custom, smoothing.GoalCustomKey))
		}
	case kernel.WorkflowRuns.Table():
		if text(record, "event") == string(workflow.TriggerBillDue) {
			causes, _ := record["causeIds"].([]any)
			for i, cause := range causes {
				if id, day, ok := strings.Cut(cause.(string), "@"); ok {
					causes[i] = now(kernel.Recurring.Table(), id) + "@" + day
				}
			}
		}
	case kernel.History.Table():
		undoes, _ := record["Undoes"].([]any)
		for i, id := range undoes {
			undoes[i] = now(table, id.(string))
		}
	case kernel.CustomPages.Table(), kernel.Placements.Table():
		followCategories(record, now)
		layout, _ := record["layout"].([]any)
		for _, item := range layout {
			if item, ok := item.(tree); ok { // the tile, or a widget of the page itself
				stored := now(kernel.Placements.Table(), tiles.Surface+"/"+text(item, "ID"))
				item["ID"] = strings.TrimPrefix(stored, tiles.Surface+"/")
			}
		}
	}
}

// followCategories does it for the categories of a tile, which stand in many forms.
func followCategories(record tree, now become) {
	raw, err := json.Marshal(record)
	if err != nil {
		return
	}
	itself := func(id string) string { return id }
	ids, err := categoryids.In(raw, itself)
	if err != nil {
		return
	}
	before := raw
	for _, id := range ids {
		if to := now(kernel.Categories.Table(), id); to != id {
			if raw, err = categoryids.Move(raw, id, to, itself); err != nil {
				return
			}
		}
	}
	var changed tree
	if string(raw) == string(before) || decode(raw, &changed) != nil {
		return
	}
	clear(record)
	for name, value := range changed {
		record[name] = value
	}
}

// finish gives a record its own id, and changes what there can only be once in a household.
func (j *join) finish(n *node, out tree, id string) {
	if n.table == kernel.Placements.Table() {
		var surface string
		surface, id, _ = strings.Cut(id, "/")
		spec, _ := out["spec"].(tree)
		layout, _ := out["layout"].(tree)
		for _, part := range []struct {
			in         tree
			field, now string
		}{{spec, "surface", surface}, {spec, "id", id}, {layout, "ID", id}} {
			if text(part.in, part.field) != "" {
				part.in[part.field] = part.now
			}
		}
		out["surface"] = surface
	}
	// A mark about the sign of a debt says nothing about a record with another id.
	if mark, ok := out["debtMark"].(tree); ok && text(mark, "id") == n.id {
		mark["id"] = id
	}
	out[idField(n.table)] = id
	switch n.table {
	case kernel.Members.Table():
		first := slices.IndexFunc(j.into.ds.Members, func(m domain.Member) bool { return m.IsDefault })
		if out["isDefault"] == true && first >= 0 && j.into.ds.Members[first].ID != id {
			delete(out, "isDefault")
			if text(out, "role") == "" {
				out["role"] = string(domain.RoleOwner) // which the first person of a household is without a word
			}
		}
	case kernel.CustomPages.Table():
		out["slug"] = j.slug(n)
	case kernel.Accounts.Table(), kernel.Budgets.Table(), kernel.Goals.Table(), kernel.AccountGroups.Table():
		if name := j.newName(n.key); name != "" {
			out["varName"] = name
		}
	case kernel.CustomFields.Table():
		field := slices.IndexFunc(j.fields, func(f customfields.Def) bool { return f.ID == n.id })
		out["key"] = j.newKey(j.fields[field])
	}
}

// followKeys replaces what tells the transfers of a workflow, and the reminder of a paper, apart, and what a goal remembers of
// its transfers and purchases.
func (j *join) followKeys(n *node, out tree) error {
	switch n.table {
	case kernel.Goals.Table():
		j.entries(out)
		return j.paid(out)
	case kernel.Workflows.Table():
		j.eachEffect(out["actions"], n.id)
	case kernel.WorkflowRuns.Table():
		j.eachEffect(out["effects"], text(n.record, "workflowId"))
	case kernel.Tasks.Table():
		if custom, ok := out["custom"].(tree); ok && text(custom, docexpiry.TaskField) != "" {
			custom[docexpiry.TaskField] = j.reminder(text(custom, docexpiry.TaskField), text(n.record, "relatedId"))
		}
	}
	return nil
}

func (j *join) eachEffect(list any, workflowID string) {
	effects, _ := list.([]any)
	for _, effect := range effects {
		if effect, ok := effect.(tree); ok && text(effect, "dedupeKey") != "" {
			effect["dedupeKey"] = j.scoped(text(effect, "dedupeKey"), workflowID, text(effect, "transferFromAccountId"))
		}
	}
}
