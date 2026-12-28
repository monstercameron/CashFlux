// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"cmp"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/figures"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

// This file keeps formulas about the same things. A formula says "account_checking_balance" and not the id of the account, so
// two accounts with the same name need different ones, and what the source wrote has to say the new one.

// names are what formulas call the records of the two households.
type names struct {
	// calls are the names of the source by how they start, the longest first.
	calls []call
	// taken are the records of the target by such a word and name, without a number behind it.
	taken map[string][]string
	// calledThere is how the names of a record of the target start, by word.
	calledThere map[key]map[string]string
	// fields are the custom fields of the source, and figuresOf those that a formula can use by the name there.
	fields    []customfields.Def
	figuresOf map[string]customfields.Def
}

// call is a start of names, such as "account_checking_". word is its first part and slug what the record is called.
type call struct {
	start, word, slug string
	owner             key
}

// numbered reports whether the name has a number because another record is called the same. That depends on their order.
func (c call) numbered() bool { return c.start != c.word+"_"+c.slug+"_" }

func (j *join) readNames() names {
	out := names{taken: make(map[string][]string), calledThere: make(map[key]map[string]string),
		fields: j.from.ds.CustomFields, figuresOf: make(map[string]customfields.Def)}
	out.calls = callsIn(j.from)
	slices.SortStableFunc(out.calls, func(a, b call) int { return cmp.Compare(len(b.start), len(a.start)) })
	for _, c := range callsIn(j.into) {
		out.taken[c.word+"_"+c.slug] = append(out.taken[c.word+"_"+c.slug], c.owner.id)
		if out.calledThere[c.owner] == nil {
			out.calledThere[c.owner] = make(map[string]string)
		}
		out.calledThere[c.owner][c.word] = c.start
	}
	for _, field := range out.fields {
		if name := engineenv.CustomFieldVar(field); name != "" {
			out.figuresOf[name] = field
		}
	}
	return out
}

func callsIn(h *household) []call {
	var out []call
	add := func(table, id, word, start, name string) {
		out = append(out, call{start: start, word: word, slug: engineenv.AccountVarSlug(name), owner: key{table, id}})
	}
	for _, b := range engineenv.AccountVarBases(h.ds.Accounts) {
		add(kernel.Accounts.Table(), b.Account.ID, "account", b.Prefix, cmp.Or(b.Account.VarName, b.Account.Name))
	}
	for _, b := range engineenv.DebtVarBases(h.ds.Accounts) {
		add(kernel.Accounts.Table(), b.Account.ID, "debt", b.Prefix, cmp.Or(b.Account.VarName, b.Account.Name))
	}
	for _, b := range engineenv.BudgetVarBases(h.ds.Budgets) {
		add(kernel.Budgets.Table(), b.Budget.ID, "budget", b.Prefix, cmp.Or(b.Budget.VarName, b.Budget.Name))
	}
	for _, b := range engineenv.GoalVarBases(h.ds.Goals) {
		add(kernel.Goals.Table(), b.Goal.ID, "goal", b.Prefix, cmp.Or(b.Goal.VarName, b.Goal.Name))
	}
	groups := make([]engineenv.AccountGroupDef, len(h.ds.AccountGroups))
	for i, g := range h.ds.AccountGroups {
		groups[i] = engineenv.AccountGroupDef{Name: g.Name, VarName: g.VarName, AccountIDs: []string{g.ID}} // to know it again
	}
	for _, b := range engineenv.GroupVarBases(groups) {
		add(kernel.AccountGroups.Table(), b.Group.AccountIDs[0], "group", b.Prefix, cmp.Or(b.Group.VarName, b.Group.Name))
	}
	return out
}

// newName returns the name for formulas that a record of the source gets because another one of the target has its own, or "".
func (j *join) newName(owner key) string {
	id := j.now(owner.table, owner.id)
	for _, c := range j.calls {
		if c.owner != owner {
			continue
		}
		if c.numbered() || slices.ContainsFunc(j.taken[c.word+"_"+c.slug], func(other string) bool { return other != id }) {
			return c.slug + "_" + hashOf(owner.id)[:6]
		}
	}
	return ""
}

// newKey returns the key of a custom field in the target. Values are kept under it, so another field with that key would get them.
func (j *join) newKey(field customfields.Def) string {
	id := j.now(kernel.CustomFields.Table(), field.ID)
	if slices.ContainsFunc(j.into.ds.CustomFields, func(other customfields.Def) bool {
		return other.EntityType == field.EntityType && other.Key == field.Key && other.ID != id
	}) {
		return field.Key + "_" + hashOf(field.ID)[:6]
	}
	return field.Key
}

// slug returns the address of a page in the target.
func (j *join) slug(n *node) string {
	id, own := j.current(n), text(n.record, "slug")
	for _, page := range j.into.ds.CustomPages {
		if page.Slug == own && page.ID != id {
			return own + "-" + hashOf(n.id)[:6]
		}
	}
	return own
}

// calledNow returns what a name in a formula of the source is in the target. note gets the record that it is about.
func (j *join) calledNow(name string, note func(key)) string {
	if k := (key{kernel.Molecules.Table(), name}); j.nodes[k] != nil {
		note(k)
		return j.now(k.table, k.id)
	}
	if field, ok := j.figuresOf[name]; ok {
		note(key{kernel.CustomFields.Table(), field.ID})
		field.Key = j.newKey(field)
		return engineenv.CustomFieldVar(field)
	}
	for _, c := range j.calls {
		rest, ok := strings.CutPrefix(name, c.start)
		if !ok {
			continue
		}
		note(c.owner)
		if slug := j.newName(c.owner); slug != "" {
			return c.word + "_" + slug + "_" + rest
		}
		if start := j.calledThere[key{c.owner.table, j.now(c.owner.table, c.owner.id)}][c.word]; start != "" {
			return start + rest
		}
		return name
	}
	return name
}

// formulaFields hold a formula, whatever record they are in, and texts can have one between double braces.
var formulaFields = []string{"expr", "formula", "condition", "resolvecondition", "amountformula", "weightformula", "target"}

// withFormulas are the kinds of records that can have one.
var withFormulas = []string{kernel.Formulas.Table(), kernel.Molecules.Table(), kernel.Budgets.Table(), kernel.Tasks.Table(),
	kernel.Workflows.Table(), kernel.WorkflowRuns.Table(), kernel.CustomPages.Table(), kernel.Placements.Table()}

// customOf says of which kinds of records a kind of custom field is.
var customOf = map[string][]string{
	kernel.Transactions.Table(): {"transaction"}, kernel.Accounts.Table(): {"account"}, kernel.Budgets.Table(): {"budget", "cover"},
	kernel.Goals.Table(): {"goal"}, kernel.Members.Table(): {"member"}, kernel.Tasks.Table(): {"task"},
}

// followNames puts the names of the target in the formulas and custom fields of a record. note gets every record that it asks
// about.
func (j *join) followNames(table string, record tree, note func(key)) {
	if slices.Contains(withFormulas, table) {
		change := func(name string) string { return j.calledNow(name, note) }
		renameIn(record, change)
	}
	for _, kind := range customOf[table] {
		at := record
		if kind == "cover" {
			at, _ = record["recurringCover"].(tree)
		}
		if custom, ok := at["custom"].(tree); ok {
			j.followFields(kind, custom, note)
		}
	}
}

func (j *join) followFields(kind string, custom tree, note func(key)) {
	moved := tree{}
	for _, field := range j.fields {
		value, ok := custom[field.Key]
		if field.EntityType != kind || !ok {
			continue
		}
		note(key{kernel.CustomFields.Table(), field.ID})
		if now := j.newKey(field); now != field.Key {
			delete(custom, field.Key)
			moved[now] = value
		}
	}
	for name, value := range moved {
		custom[name] = value
	}
}

func renameIn(value any, to func(string) string) {
	switch v := value.(type) {
	case []any:
		for i, each := range v {
			if s, ok := each.(string); ok {
				v[i] = renameText(s, to)
				continue
			}
			renameIn(each, to)
		}
	case tree:
		for name, each := range v {
			s, ok := each.(string)
			switch {
			case !ok:
				renameIn(each, to)
			case slices.Contains(formulaFields, strings.ToLower(name)):
				v[name] = figures.Rename(s, to)
			default:
				v[name] = renameText(s, to)
			}
		}
	}
}

func renameText(s string, to func(string) string) string {
	if !strings.Contains(s, "{{") {
		return s
	}
	pieces := tiles.Pieces(s)
	for i, piece := range pieces {
		if piece.Formula {
			pieces[i].Text = figures.Rename(piece.Text, to)
		}
	}
	return tiles.JoinPieces(pieces)
}
