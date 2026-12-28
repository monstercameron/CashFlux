// SPDX-License-Identifier: MIT

package kernel

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
)

// This file keeps settings, saved views and the other named values from naming records that are gone.
// links.go does the same for records. A record that goes is taken out of every value that the history records
// in the step that removes it, or the heir comes in its place (LetGo), and an undo brings that back. A value
// that the history leaves out keeps the id. Books of an earlier version, and an undo that takes back what
// added a record, can leave such an id too. Value reads around them, so that every page understands a value
// alike: what was for a person who is gone is for the heir or for everybody, a rule about an account that is
// gone is off, and a filter for one finds nothing.

// names says which records a named value names. Every value of recordedValues is in namedValues, or on the
// list of the test that says why it names none.
type names struct {
	space Keyspace
	// name is the name of the value, or how it starts when it ends in a colon.
	name string
	// in are the fields that hold ids, however deep they stand: a text, texts joined with commas, a list,
	// or an object from anything to an id.
	in map[string]naming
	// categories says that a field with "categor" in its name holds ids of categories.
	categories bool
	// tells says that the pages tell when a category is gone and show no total, so its id stays in what
	// they read. One that went into another is still that other one.
	tells bool
	// parts, rest and text are tables: the fields of the value are named after records, the name of the
	// value ends with the id of one, or the value is an id. A part of somebody who is gone is never read, and
	// is there again when they are.
	parts, rest, text string
}

// naming is what one field names.
type naming struct {
	table string
	// off is the field that says that the rule is on, or its limit. It goes off when nothing is left in a
	// field that had something, because a rule about one account is no rule about all of them.
	off string
	// whole says that what the field stands in means nothing without the record, and goes with it.
	whole bool
	// none says that a filter for records that are all gone finds nothing. Without it, it would show the money
	// of everybody under the name of one account. For people and categories the word means something else, so
	// that filter lets everything through again.
	none bool
}

// nobody is what stands in a filter that finds nothing.
const nobody = "none"

// inFilter are the fields of a filter for transactions, of the page now and of the one before.
var inFilter = map[string]naming{
	"accounts": {table: Accounts.table, none: true}, "account": {table: Accounts.table, none: true},
	"billAccount": {table: Accounts.table, none: true}, "bank": {table: Institutions.table, none: true},
	"budget": {table: Budgets.table, none: true}, "event": {table: Events.table, none: true},
	"bill": {table: Recurring.table, none: true}, "import": {table: Documents.table, none: true},
	"categories": {table: Categories.table, off: "threshold"}, "category": {table: Categories.table, off: "threshold"},
	"members": {table: Members.table, off: "threshold"}, "member": {table: Members.table, off: "threshold"},
}

// inScope are the fields of a filter that earlier versions saved for reports.
var inScope = map[string]naming{"AccountIDs": {table: Accounts.table, none: true}, "Owners": {table: Members.table}}

// inImport are the fields of an import that is looked through.
var inImport = map[string]naming{"account": {table: Accounts.table}, "for": {table: Accounts.table}, "proposed": {table: Categories.table}}

var namedValues = []names{
	{space: SettingValues, name: "cashflux:saved-txn-views", in: inFilter},
	{space: Values, name: "cashflux:tx-filter", in: inFilter},
	{space: Values, name: "cashflux:reports", parts: Members.table, in: map[string]naming{
		"accountIds": {table: Accounts.table, none: true}, "bankId": {table: Institutions.table, none: true}, "memberIds": {table: Members.table}}},
	{space: Values, name: "cashflux:saved-reports", in: inScope},
	{space: SettingValues, name: "cashflux:saved-scopes", in: inScope},
	{space: SettingValues, name: "cashflux:todo-views", in: map[string]naming{"member": {table: Members.table}}},
	{space: SettingValues, name: "cashflux:notify:ruleconfig", in: map[string]naming{"members": {table: Members.table}}},
	{space: Values, name: "cashflux:notify:feed", in: map[string]naming{"memberId": {table: Members.table}}},
	{space: Values, name: "cashflux:goals:roundupconfig", in: map[string]naming{
		"targetGoalId": {table: Goals.table, off: "enabled"}, "accountIds": {table: Accounts.table, off: "enabled"}}},
	{space: Values, name: "cashflux:budgets:sweepconfig", in: map[string]naming{
		"targetGoalId": {table: Goals.table, off: "enabled"}, "budgetIds": {table: Budgets.table, off: "enabled"}}},
	{space: SettingValues, name: "cashflux:prefs", categories: true, tells: true, in: map[string]naming{
		"sweepFromAccountId": {table: Accounts.table, off: "sweepEnabled"}, "sweepToAccountId": {table: Accounts.table, off: "sweepEnabled"},
		"roundUpFromAccountId": {table: Accounts.table, off: "roundUpEnabled"}, "roundUpToAccountId": {table: Accounts.table, off: "roundUpEnabled"}}},
	{space: Values, name: "cashflux:txntemplates", categories: true, in: map[string]naming{"accountId": {table: Accounts.table, whole: true}}},
	{space: SettingValues, name: "cashflux:standing-instructions", in: map[string]naming{"subject": {table: Accounts.table, whole: true}}},
	{space: Values, name: "cashflux:invest:pools", in: map[string]naming{"accountIds": {table: Accounts.table}}},
	{space: Values, name: "cashflux:allocate:out:account:", rest: Accounts.table},
	{space: Values, name: "cashflux:allocate:out:goal:", rest: Goals.table},
	{space: Values, name: "cashflux:reconcile:draft:", rest: Accounts.table},
	{space: Values, name: "cashflux:nav-menu:", rest: Members.table},
	{space: Values, name: "cashflux:budgets:sweepprompt:member:", rest: Members.table},
	{space: SettingValues, name: "cashflux:acct-grp-collapsed:", rest: AccountGroups.table},
	{space: Values, name: "cashflux:networth:choices", parts: Members.table},
	{space: SettingValues, name: "cashflux:taxes", categories: true},
	{space: Values, name: "regularSpendOverrides.v1", categories: true},
	{space: SettingValues, name: "cashflux:subs-detect-prefs", categories: true},
	{space: Values, name: "cashflux:import-lines:", categories: true, in: map[string]naming{"proposed": {table: Categories.table}}},
	{space: Values, name: "cashflux:import-draft:", categories: true, in: inImport},
	{space: Values, name: "cashflux:import-account:", text: Accounts.table},
}

// namesOf returns what a named value names.
func namesOf(space Keyspace, name string) (names, bool) {
	at := slices.IndexFunc(namedValues, func(n names) bool {
		return n.space == space && (n.name == name || strings.HasSuffix(n.name, ":") && strings.HasPrefix(name, n.name))
	})
	if at < 0 {
		return names{}, false
	}
	return namedValues[at], true
}

// NamesRecords reports whether a named value names records and lets go of them when they go.
func NamesRecords(table, name string) bool {
	_, ok := namesOf(Keyspace{table}, name)
	return ok && !staysNamed(Keyspace{table}, name)
}

// KeepsNames reports whether a named value names records and keeps those that are gone.
func KeepsNames(table, name string) bool {
	_, ok := namesOf(Keyspace{table}, name)
	return ok && staysNamed(Keyspace{table}, name)
}

// words stand in the place of an id and name no record: nobody in particular, and the household.
var words = []string{"", nobody, domain.GroupOwnerID}

// errDamaged says that a named value cannot be read.
var errDamaged = errors.New("kernel: a stored value is damaged")

// Passed returns a stored value with the record to in the place of from, or without from when to is empty.
// One that names from nowhere comes back as it is, and so does one that keeps its ids.
func Passed(space Keyspace, name, raw, table, from, to string) (string, error) {
	n, ok := namesOf(space, name)
	if !ok || staysNamed(space, name) {
		return raw, nil
	}
	return n.with(raw, func(t, id string) (string, error) {
		if t == table && id == from {
			return to, nil
		}
		return id, nil
	})
}

// present returns a stored value as it is to be read.
func present(r Reader, space Keyspace, name, raw string) (string, bool, error) {
	n, listed := namesOf(space, name)
	if !listed || n.tells { // the preferences are still read as they are
		return raw, true, nil
	}
	next, err := n.with(raw, func(table, id string) (string, error) {
		now, err := Successor(r, table, id)
		if now == "" && n.tells && table == Categories.table {
			now = id
		}
		return now, err
	})
	if errors.Is(err, errDamaged) {
		return raw, true, nil // the page that needs it says so
	}
	return next, err == nil && (next != "" || raw == ""), err
}

// HeirKey is the value that says who got the things of somebody who left.
func HeirKey(personID string) string { return "cashflux:household:left:heir:" + personID }

// MergesKey is the value that says which category went into which.
const MergesKey = "cashflux:category-merges"

// Successor returns the record that an id stands for now: the record itself, the one that took its place, or
// "" when it is gone. Somebody who left can have passed their things on, and a category can have gone into
// another one. That can happen several times. An Undo takes both back, and then the id is itself again.
func Successor(r Reader, table, id string) (string, error) {
	for seen := map[string]bool{"": true}; !seen[id]; {
		record, err := r.record(table, id)
		if err != nil || record != nil {
			return id, err
		}
		seen[id] = true
		if id, err = passedTo(r, table, id); err != nil {
			return "", err
		}
	}
	return "", nil
}

func passedTo(r Reader, table, id string) (string, error) {
	switch table {
	case Members.table:
		heir, _, err := Stored(r, Values, HeirKey(id))
		return heir, err
	case Categories.table:
		raw, _, err := Stored(r, Values, MergesKey)
		var into map[string]string
		if err != nil || raw == "" || json.Unmarshal([]byte(raw), &into) != nil {
			return "", err
		}
		return into[id], nil
	}
	return "", nil
}

// staysNamed reports whether a value keeps the id of a record that goes. An Undo from Activity can't bring
// back a value that the history does not record, so nothing takes the id out: Value reads around it, and it
// counts again when the record is back.
func staysNamed(space Keyspace, name string) bool { return !InHistory(space.table, name) }

// InHistory reports whether the history records a record or a named value, or some of it. What it leaves out must
// keep the ids that it names, and be read with Successor.
func InHistory(table, id string) bool { return !recordedOf(table, id).skip }

// LetGo takes a record that is gone out of every named value that the history records, or puts another one in
// its place when to is not empty. What only says something about that record goes with it.
func LetGo(tx *Tx, table, id, to string) error {
	if id == "" {
		return nil
	}
	for _, n := range namedValues {
		if staysNamed(n.space, n.name) {
			continue
		}
		if n.rest == table {
			if err := ClearValue(tx, n.space, n.name+id); err != nil {
				return err
			}
		}
		if !n.has(table) {
			continue
		}
		all := []string{n.name}
		if strings.HasSuffix(n.name, ":") {
			every, err := Names(tx, n.space)
			if err != nil {
				return err
			}
			all = slices.DeleteFunc(every, func(name string) bool { return !strings.HasPrefix(name, n.name) })
		}
		for _, name := range all {
			if err := letGo(tx, n.space, name, table, id, to); err != nil {
				return err
			}
		}
	}
	return nil
}

func letGo(tx *Tx, space Keyspace, name, table, id, to string) error {
	raw, ok, err := Stored(tx, space, name)
	if err != nil || !ok || !strings.Contains(raw, id) {
		return err
	}
	next, err := Passed(space, name, raw, table, id, to)
	switch {
	case errors.Is(err, errDamaged):
		return nil // nobody can read a name in it
	case err != nil:
		return err
	case next == raw:
		return nil
	case next == "":
		return ClearValue(tx, space, name)
	}
	return SetValue(tx, space, name, next)
}

// has reports whether the contents of the value can name a record of a table.
func (n names) has(table string) bool {
	if n.parts == table || n.text == table || n.categories && table == Categories.table {
		return true
	}
	for _, one := range n.in {
		if one.table == table {
			return true
		}
	}
	return false
}

// lettingGo lets go of whatever a command removes, by any way. It runs after the reactions of the areas.
var lettingGo = func() Hook {
	var tables []string
	for table := range rewriters {
		if slices.ContainsFunc(namedValues, func(n names) bool { return n.rest == table || n.has(table) }) {
			tables = append(tables, table)
		}
	}
	slices.Sort(tables)
	return Hook{Name: "kernel.letting-go", Tables: tables, Run: func(tx *Tx) error {
		for _, change := range tx.changes() {
			if change.After != nil || !slices.Contains(tables, change.Table) {
				continue
			}
			if err := LetGo(tx, change.Table, change.ID, ""); err != nil {
				return err
			}
		}
		return nil
	}}
}()

// become says which id comes in the place of one, "" for none.
type become func(table, id string) (string, error)

// with returns a value with its ids replaced.
func (n names) with(raw string, next become) (string, error) {
	if n.text != "" {
		return next(n.text, raw)
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return raw, fmt.Errorf("%w: %s: %w", errDamaged, n.name, err)
	}
	w := walker{names: n, become: next}
	value, _, err := w.walk(value)
	if err != nil || !w.changed {
		return raw, err
	}
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return raw, fmt.Errorf("kernel: write %s: %w", n.name, err)
	}
	return strings.TrimSuffix(out.String(), "\n"), nil
}

type walker struct {
	names
	become  become
	changed bool
}

// left is what became of the things around a field that lost its last name.
type left struct {
	off  []string // fields that go off, in the nearest object that has them
	gone bool     // the object means nothing any more
}

func (w *walker) walk(value any) (any, left, error) {
	var out left
	switch v := value.(type) {
	case map[string]any:
		return w.object(v)
	case []any:
		kept := v[:0]
		for _, each := range v {
			next, inner, err := w.walk(each)
			if err != nil {
				return value, out, err
			}
			out.off = append(out.off, inner.off...)
			if !inner.gone {
				kept = append(kept, next)
			}
		}
		return kept, out, nil
	case string:
		if !strings.HasPrefix(v, "{") { // saved views are kept as text
			return v, out, nil
		}
		next, err := w.with(v, w.become)
		if errors.Is(err, errDamaged) {
			return v, out, nil // a text that only begins like that
		}
		w.changed = w.changed || next != v
		return next, out, err
	}
	return value, out, nil
}

func (w *walker) object(v map[string]any) (any, left, error) {
	var out left
	for key, value := range v {
		var inner left
		var err error
		field, listed := w.field(key)
		if ids, ok := idsIn(value); listed && ok {
			var empty bool
			if v[key], empty, err = w.choice(field, value, ids); empty {
				inner = left{gone: field.whole}
				if field.off != "" {
					inner.off = []string{field.off}
				}
			}
			out.gone = out.gone || inner.gone
		} else {
			v[key], inner, err = w.walk(value)
			if inner.gone {
				delete(v, key)
			}
		}
		if err != nil {
			return v, out, err
		}
		out.off = append(out.off, inner.off...)
	}
	out.off = slices.DeleteFunc(out.off, func(name string) bool {
		on, here := v[name]
		if _, isSwitch := on.(bool); isSwitch {
			v[name] = false
		} else {
			delete(v, name) // a limit
		}
		return here
	})
	return v, out, nil
}

// field returns what a field of the value names.
func (n names) field(key string) (naming, bool) {
	field, listed := n.in[key]
	if !listed && n.categories && strings.Contains(strings.ToLower(key), "categor") {
		return naming{table: Categories.table}, true
	}
	return field, listed
}

// idsIn returns the ids of a field, or false when it holds something else.
func idsIn(value any) ([]string, bool) {
	var ids []string
	add := func(each any) bool {
		id, ok := each.(string)
		ids = append(ids, id)
		return ok
	}
	switch v := value.(type) {
	case string:
		return strings.Split(v, ","), !strings.HasPrefix(v, "{") // a view by its id, which can be any word
	case []any:
		for _, each := range v {
			if !add(each) {
				return nil, false
			}
		}
		return ids, true
	case map[string]any:
		for _, each := range v {
			if !add(each) {
				return nil, false
			}
		}
		return ids, true
	}
	return nil, false
}

// choice returns a field with its ids replaced, and whether it lost the last of them.
func (w *walker) choice(field naming, value any, ids []string) (any, bool, error) {
	next := make(map[string]string, len(ids))
	changed := false
	for _, id := range ids {
		next[id] = id
		if slices.Contains(words, id) {
			continue
		}
		now, err := w.become(field.table, id)
		if err != nil {
			return value, false, err
		}
		next[id], changed = now, changed || now != id
	}
	if !changed {
		return value, false, nil
	}
	w.changed = true
	if v, ok := value.(map[string]any); ok {
		for key, id := range v {
			if v[key] = next[id.(string)]; v[key] == "" {
				delete(v, key)
			}
		}
		return v, len(v) == 0, nil
	}
	kept := make([]string, 0, len(ids))
	for _, id := range ids {
		if now := next[id]; now != "" && !slices.Contains(kept, now) {
			kept = append(kept, now)
		}
	}
	if len(kept) == 0 && field.none {
		kept = append(kept, nobody)
	}
	if _, text := value.(string); text {
		return strings.Join(kept, ","), len(kept) == 0, nil
	}
	return kept, len(kept) == 0, nil
}
