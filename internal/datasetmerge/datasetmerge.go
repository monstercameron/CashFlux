// SPDX-License-Identifier: MIT

// Package datasetmerge joins two households into one: everything that the source has recorded goes into the target.
//
// Nothing is dropped and nothing is mixed. A record with the same id and the same contents in both is one record. With the same
// id and other contents it is two: that of the target stays as it is, and that of the source gets another id, which everything
// that names it then says. That holds as well for ids that the app works out from a month, a due date or a record, see made.go.
//
// Settings, preferences and the state of the app stay those of the target, and the report names what the source had chosen, see
// left.go. An amount never changes its currency, see money.go.
//
// Joining the same source again adds nothing.
package datasetmerge

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Policy said which side won when both had another version of a record. Both are kept now, so it decides nothing any more. It is
// still here because callers of the server send it.
type Policy string

const (
	// PreferTarget is what an unknown policy counts as.
	PreferTarget Policy = "prefer-target"
	// PreferSource is the other one.
	PreferSource Policy = "prefer-source"
)

// CollectionChange is what happened to one kind of records.
type CollectionChange struct {
	// Name is the JSON key, e.g. "transactions".
	Name string `json:"name"`
	// Added counts records that only the source had.
	Added int `json:"added"`
	// Conflicts counts records of the source whose id was taken. Both are kept, and that of the source has a new id. Of a
	// payment that can also be because its account has one.
	Conflicts int `json:"conflicts"`
	// Identical counts records that both had.
	Identical int `json:"identical"`
	// TargetOnly counts records that only the target had.
	TargetOnly int `json:"targetOnly"`
	// Total is the record count after joining.
	Total int `json:"total"`
}

// Report says what joining did, or would do.
type Report struct {
	Policy      Policy             `json:"policy"`
	Collections []CollectionChange `json:"collections"`
	TotalAdded  int                `json:"totalAdded"`
	Conflicts   int                `json:"conflicts"`
	// KeptFromTarget lists the parts that are no records and that differed: settings, preferences and the state of the app.
	// They stay as the target has them.
	KeptFromTarget []string `json:"keptFromTarget,omitempty"`
	// NotTaken are the settings among them that people of the source had chosen, so that somebody can choose them again.
	NotTaken []Setting `json:"notTaken,omitempty"`
	// UnmergeableCollections names the parts of the source that this version does not know. They are not taken.
	UnmergeableCollections []string `json:"unmergeableCollections,omitempty"`
	// MainCurrency is that of the source, when the target counts in another one. Amounts keep their currency, but a number in a
	// formula or a condition has none, so somebody has to look at those.
	MainCurrency string `json:"mainCurrency,omitempty"`
	// WithoutRate are the currencies of the source for which the target has no exchange rate. Until it has one, no total can
	// count what is in them.
	WithoutRate []string `json:"withoutRate,omitempty"`
}

// Merge joins source into target and returns the new snapshot of the target.
func Merge(target, source []byte, policy Policy) ([]byte, Report, error) {
	if policy != PreferSource {
		policy = PreferTarget
	}
	report := Report{Policy: policy}
	fail := func(what string, err error) ([]byte, Report, error) {
		return nil, report, fmt.Errorf("datasetmerge: %s: %w", what, err)
	}
	into, err := open(target)
	if err != nil {
		return fail("read target snapshot", err)
	}
	from, err := open(source)
	if err != nil {
		return fail("read source snapshot", err)
	}
	// In both, or a record that both have would be two of which one is called otherwise.
	plainname.In(&into.ds)
	plainname.In(&from.ds)
	report.KeptFromTarget = kept(into, from)
	report.UnmergeableCollections = from.unknown()
	if report.MainCurrency, err = settleMoney(into, from); err != nil {
		return fail("join the amounts", err)
	}
	keepWeeks(into, from)
	keepCarry(into, from)
	j, err := newJoin(into, from)
	if err != nil {
		return fail("read the records", err)
	}
	report.WithoutRate = j.withoutRate()
	if err := j.settle(); err != nil {
		return fail("compare the records", err)
	}
	report.NotTaken = j.notTaken()
	out, err := j.document(&report)
	if err != nil {
		return fail("write the household", err)
	}
	return out, report, nil
}

// keepWeeks lets the budgets of the source say by which weeks they count, when the target counts by others. Its first day
// of the week and its payday are not taken. So every period of these budgets keeps its days, its amount, what was added to it
// and what it carries over. The app moves such a budget to the weeks of the target when somebody changes it.
func keepWeeks(into, from *household) {
	ours, ok := store.BudgetGrid(into.ds)
	theirs, known := store.BudgetGrid(from.ds)
	if !ok || !known {
		return
	}
	for i, b := range from.ds.Budgets {
		if b = budgeting.WithGrid(b, theirs); budgeting.OtherGrid(b, ours) {
			from.ds.Budgets[i] = b
		}
	}
}

// keepCarry gives a budget of the source its own way of budgeting, when what is left would stay in it by the way of one household
// and not by that of the other. So each of its periods has what it had. The way of the target stays as it is.
func keepCarry(into, from *household) {
	ours := budgeting.ViewInput{HouseholdMethod: budgeting.ParseMethodology(into.ds.Settings.BudgetMethodology)}
	theirs := budgeting.ViewInput{HouseholdMethod: budgeting.ParseMethodology(from.ds.Settings.BudgetMethodology)}
	for i, b := range from.ds.Budgets {
		switch carries := theirs.Carries(b); {
		case carries == ours.Carries(b):
		case carries:
			from.ds.Budgets[i].Methodology = string(budgeting.MethodEnvelope)
		default:
			from.ds.Budgets[i].Methodology = string(budgeting.MethodSimple)
		}
	}
}

// kept returns the parts of the target that stay although the source has something else there.
func kept(into, from *household) []string {
	var out []string
	if contents(into.ds.Settings) != contents(from.ds.Settings) {
		out = append(out, "settings")
	}
	state := &join{carries: carriedValues()}
	for _, part := range []struct {
		name         string
		mine, theirs map[string]string
	}{{"appState", into.ds.KV, from.ds.KV}, {"settingsState", into.ds.SettingsKV, from.ds.SettingsKV}} {
		for name, value := range part.theirs {
			if _, comes := state.carriedAs(name); !(comes && part.name == "appState") && part.mine[name] != value {
				out = append(out, part.name)
				break
			}
		}
	}
	return out
}

// document returns the target with the records of the source, and counts them.
func (j *join) document(report *Report) ([]byte, error) {
	added := make(map[string][]tree)
	counts := make(map[string]*CollectionChange)
	for _, k := range kinds {
		counts[k.table] = &CollectionChange{Name: k.list}
	}
	for _, n := range j.order {
		count := counts[n.table]
		if count == nil {
			continue // the two sides of a transfer are no record
		}
		record, err := j.render(n)
		if err != nil {
			return nil, err
		}
		id := j.current(n)
		if there := j.there[key{n.table, id}]; there != nil {
			count.Identical++
			goOn(n.table, there, record)
			continue
		}
		if count.Added++; id != n.id {
			count.Added--
			count.Conflicts++
		}
		added[n.table] = append(added[n.table], record)
	}
	doc, err := j.into.document()
	if err != nil {
		return nil, err
	}
	for _, name := range j.into.unknown() {
		doc[name] = j.into.doc[name]
	}
	records, err := j.into.records()
	if err != nil {
		return nil, err
	}
	for _, k := range kinds {
		all := records[k.table]
		for i, record := range all {
			all[i] = j.there[key{k.table, idOf(k.table, record)}] // with its progress
		}
		counts[k.table].TargetOnly = len(all) - counts[k.table].Identical
		records[k.table] = append(all, added[k.table]...)
	}
	if err := j.settleNames(records); err != nil {
		return nil, err
	}
	for _, k := range kinds {
		all, count := records[k.table], counts[k.table]
		if count.Total = len(all); count.Total == 0 {
			continue
		}
		if doc[k.list], err = json.Marshal(all); err != nil {
			return nil, err
		}
		report.Collections = append(report.Collections, *count)
		report.TotalAdded += count.Added
		report.Conflicts += count.Conflicts
	}
	slices.SortFunc(report.Collections, func(a, b CollectionChange) int { return strings.Compare(a.Name, b.Name) })
	values, err := j.values()
	if err != nil {
		return nil, err
	}
	if doc["appState"], err = json.Marshal(values); err != nil {
		return nil, err
	}
	return json.Marshal(doc)
}
