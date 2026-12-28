// SPDX-License-Identifier: MIT

package figures

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/engineenv"
)

// A name such as goal_trip_target says which goal it is about only until another one is called the same, and only until
// that goal gets another name or is removed. So a formula that is saved has goal_trip__3f2a9c0b1d4e_target: the mark
// between the name and the field is made from the id of the record and belongs to it for good. Both names mean the same
// figure for as long as the record is there, people read and type the short one, and the one with the mark never means
// another record. It holds no order and no number, so that two devices that save a formula write the same.

// markLength is how many characters a mark has: 48 bits, which no two records of one kind in a household share.
const markLength = 12

// markOf returns the mark of a record.
func markOf(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:markLength/2])
}

// Record is what formulas call one record of a household.
type Record struct {
	// Word is the kind of record in a name, such as "goal", and Name what the household calls it.
	Word, ID, Name string
	// Prefix starts the names of its figures today, such as "goal_trip_2_".
	Prefix string
	// Alike is how many records of the kind have a name that formulas cannot tell apart from this one, itself too.
	Alike int
	// Made is when it was made, or zero when nobody knows.
	Made time.Time
	slug string
}

// Kept returns the name of one of its figures that belongs to it for good. A record without an id has none but the
// name of today.
func (r Record) Kept(field string) string {
	if r.ID == "" {
		return r.Prefix + field
	}
	return r.Word + "_" + r.slug + "__" + markOf(r.ID) + "_" + field
}

// Title returns its name for a list or a label. A newer one of two that are called the same has the number behind it that it
// has in formulas.
func (r Record) Title() string {
	number, ok := strings.CutPrefix(r.Prefix, r.Word+"_"+r.slug+"_")
	if number = strings.TrimSuffix(number, "_"); !ok || number == "" {
		return r.Name
	}
	return r.Name + " (" + number + ")"
}

// Fields returns the figures that a record has, by what stands behind its name.
func (r Record) Fields() []string { return slices.Collect(maps.Keys(families[r.Word].fields)) }

// families are the kinds of records that have figures of their own.
var families = map[string]struct {
	subject Subject
	fields  map[string]kind
}{
	"account": {OfAccounts, accountFields}, "group": {OfAccounts, groupFields}, "pool": {OfAccounts, poolFields},
	"budget": {OfBudgets, budgetFields}, "goal": {OfGoals, goalFields}, "debt": {OfDebts, debtFields},
	"event": {OfEvents, eventFields}, "plan": {OfPlans, planFields}, "recurring": {OfPayments, recurringFields},
}

// RecordsOf returns the records of a household that have figures of their own.
func RecordsOf(d engineenv.Data) []Record {
	var out []Record
	add := func(word, id, name, called, prefix string, made time.Time) {
		out = append(out, Record{Word: word, ID: id, Name: name, Prefix: prefix, Made: made, slug: engineenv.Slug(cmp.Or(called, name))})
	}
	never := time.Time{}
	for _, base := range engineenv.AccountVarBases(d.Accounts) {
		add("account", base.Account.ID, base.Account.Name, base.Account.VarName, base.Prefix, never)
	}
	for _, base := range engineenv.GroupVarBases(d.Groups) {
		add("group", base.Group.ID, base.Group.Name, base.Group.VarName, base.Prefix, never)
	}
	for _, base := range engineenv.PoolVarBases(d.Pools) {
		add("pool", "", base.Pool.Name, base.Pool.VarName, base.Prefix, never)
	}
	for _, base := range engineenv.BudgetVarBases(d.Budgets) {
		add("budget", base.Budget.ID, base.Budget.Name, base.Budget.VarName, base.Prefix, never)
	}
	for _, base := range engineenv.GoalVarBases(d.Goals) {
		add("goal", base.Goal.ID, base.Goal.Name, base.Goal.VarName, base.Prefix, base.Goal.CreatedAt)
	}
	for _, base := range engineenv.DebtVarBases(d.Accounts) {
		add("debt", base.Account.ID, base.Account.Name, base.Account.VarName, base.Prefix, never)
	}
	for _, base := range engineenv.EventVarBases(d.Events) {
		add("event", base.Event.ID, base.Event.Name, base.Event.VarName, base.Prefix, base.Event.Created)
	}
	for _, base := range engineenv.PlanVarBases(d.Plans) {
		add("plan", base.Plan.ID, base.Plan.Name, "", base.Prefix, never)
	}
	for _, base := range engineenv.RecurringVarBases(d.Recurring) {
		add("recurring", base.Recurring.ID, base.Recurring.Label, "", base.Prefix, base.Recurring.CreatedAt)
	}
	alike := make(map[string]int, len(out))
	for _, r := range out {
		alike[r.Word+"_"+r.slug]++
	}
	for i, r := range out {
		out[i].Alike = alike[r.Word+"_"+r.slug]
	}
	return out
}

// Calls knows the figures of the records of a household by both of their names.
type Calls struct {
	byPrefix, byMark map[string]Record
}

// NewCalls returns what formulas call some records.
func NewCalls(records []Record) Calls {
	out := Calls{byPrefix: make(map[string]Record, len(records)), byMark: make(map[string]Record, len(records))}
	for _, r := range records {
		out.byPrefix[r.Prefix] = r
		if r.ID != "" {
			out.byMark[r.Word+"_"+markOf(r.ID)] = r
		}
	}
	return out
}

// Under returns the record whose names start with a prefix today.
func (c Calls) Under(prefix string) Record { return c.byPrefix[prefix] }

// MayName reports whether a text can have the name of a figure of a record in it. It is quick, and no is certain.
func MayName(text []byte) bool {
	for word := range families {
		if bytes.Contains(text, []byte(word+"_")) {
			return true
		}
	}
	return false
}

// marked takes a name with a mark apart. ok is false for any other name.
func marked(name string) (word, slug, mark, field string, ok bool) {
	before, after, found := strings.Cut(name, "__")
	word, slug, named := strings.Cut(before, "_")
	if !found || !named || len(after) < markLength+2 || after[markLength] != '_' || strings.Trim(after[:markLength], "0123456789abcdef") != "" {
		return "", "", "", "", false
	}
	mark, field = after[:markLength], after[markLength+1:]
	family, known := families[word]
	_, has := family.fields[field]
	return word, slug, mark, field, known && has
}

// Marked reports whether a name belongs to one record for good.
func Marked(name string) bool {
	_, _, _, _, ok := marked(name)
	return ok
}

// Plain returns a name without its mark, for a text that says what is gone. No formula may use it for what it returns.
func Plain(name string) string {
	word, slug, _, field, ok := marked(name)
	if !ok {
		return name
	}
	return word + "_" + slug + "_" + field
}

// Record returns the record that a name is about today, by either of its names, and the field.
func (c Calls) Record(name string) (Record, string, bool) {
	if word, _, mark, field, ok := marked(name); ok {
		r, there := c.byMark[word+"_"+mark]
		return r, field, there
	}
	// Names have underscores of their own, so the longest one that fits is meant, as the figures are listed.
	for at := strings.LastIndexByte(name, '_'); at > 0; at = strings.LastIndexByte(name[:at], '_') {
		if r, ok := c.byPrefix[name[:at+1]]; ok {
			if _, has := families[r.Word].fields[name[at+1:]]; has {
				return r, name[at+1:], true
			}
		}
	}
	return Record{}, "", false
}

// Today returns the name that a figure has today. A name that belongs to a record that is gone stays as it is, and means
// nothing.
func (c Calls) Today(name string) string {
	if !strings.Contains(name, "__") {
		return name
	}
	if r, field, ok := c.Record(name); ok {
		return r.Prefix + field
	}
	return name
}

// Kept returns the name that belongs to the record a figure is about today. Every other name stays as it is.
func (c Calls) Kept(name string) string {
	if r, field, ok := c.Record(name); ok && !Marked(name) {
		return r.Kept(field)
	}
	return name
}

// Shown puts the names of today in a formula, for whoever reads or changes it.
func (c Calls) Shown(formula string) string {
	if !strings.Contains(formula, "__") {
		return formula
	}
	return Rename(formula, c.Today)
}
