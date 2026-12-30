// SPDX-License-Identifier: MIT

package settings

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/engineenv"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/plainname"
)

// fieldRecords are the kinds of record that can have fields, in the order of the section.
var fieldRecords = []string{"account", "transaction", "budget", "cover", "goal", "member"}

// holder is where one kind of record keeps the values of its fields.
type holder interface {
	// each calls visit with the values of every record.
	each(r kernel.Reader, visit func(record kernel.RecordRef, values map[string]any)) error
	// change replaces the values of every record for which next returns others.
	change(tx *kernel.Tx, next func(values map[string]any) (map[string]any, bool)) error
}

type holderOf[T any] struct {
	records kernel.Collection[T]
	values  func(T) map[string]any
	with    func(T, map[string]any) T
}

func (h holderOf[T]) each(r kernel.Reader, visit func(kernel.RecordRef, map[string]any)) error {
	records, err := kernel.List(r, h.records)
	for _, record := range records {
		visit(kernel.RefOf(h.records, h.records.ID(record)), h.values(record))
	}
	return err
}

func (h holderOf[T]) change(tx *kernel.Tx, next func(map[string]any) (map[string]any, bool)) error {
	records, err := kernel.List(tx, h.records)
	if err != nil {
		return err
	}
	return h.changeEach(records, next, func(record T) error { return kernel.Put(tx, h.records, record) })
}

func (h holderOf[T]) changeEach(records []T, next func(map[string]any) (map[string]any, bool), put func(T) error) error {
	for _, record := range records {
		values, changed := next(h.values(record))
		if !changed {
			continue
		}
		if err := put(h.with(record, values)); err != nil {
			return err
		}
	}
	return nil
}

// goalHolder changes goals through goalbook, as everybody has to.
type goalHolder struct{ holderOf[domain.Goal] }

func (h goalHolder) change(tx *kernel.Tx, next func(map[string]any) (map[string]any, bool)) error {
	goals, err := goalbook.All(tx, tx.Today())
	if err != nil {
		return err
	}
	return h.changeEach(goals, next, func(goal domain.Goal) error { return goalbook.Put(tx, goal) })
}

var holders = map[string]holder{
	"account": holderOf[domain.Account]{kernel.Accounts,
		func(a domain.Account) map[string]any { return a.Custom },
		func(a domain.Account, v map[string]any) domain.Account { a.Custom = v; return a }},
	"transaction": holderOf[domain.Transaction]{kernel.Transactions,
		func(t domain.Transaction) map[string]any { return t.Custom },
		func(t domain.Transaction, v map[string]any) domain.Transaction { t.Custom = v; return t }},
	"budget": holderOf[domain.Budget]{kernel.Budgets,
		func(b domain.Budget) map[string]any { return b.Custom },
		func(b domain.Budget, v map[string]any) domain.Budget { b.Custom = v; return b }},
	"cover": holderOf[domain.Budget]{kernel.Budgets,
		func(b domain.Budget) map[string]any {
			if b.RecurringCover == nil {
				return nil
			}
			return b.RecurringCover.Custom
		},
		func(b domain.Budget, v map[string]any) domain.Budget {
			if b.RecurringCover == nil {
				return b
			}
			cover := *b.RecurringCover
			cover.Custom = v
			b.RecurringCover = &cover
			return b
		}},
	"goal": goalHolder{holderOf[domain.Goal]{kernel.Goals,
		func(g domain.Goal) map[string]any { return g.Custom },
		func(g domain.Goal, v map[string]any) domain.Goal { g.Custom = v; return g }}},
	"member": holderOf[domain.Member]{kernel.Members,
		func(m domain.Member) map[string]any { return m.Custom },
		func(m domain.Member, v map[string]any) domain.Member { m.Custom = v; return m }},
}

// draftOf returns a stored field as a form shows it.
func draftOf(def customfields.Def) FieldDraft {
	return FieldDraft{ID: def.ID, For: def.EntityType, Name: def.Label, Key: def.Key, Kind: def.Type, Choices: slices.Clone(def.Options), Required: def.Required}
}

func (s service) Fields(ctx context.Context) (Fields, error) {
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Fields, error) {
		defs, err := kernel.List(r, kernel.CustomFields)
		if err != nil {
			return Fields{}, err
		}
		used, err := usedNames(r)
		if err != nil {
			return Fields{}, err
		}
		out := Fields{Records: slices.Clone(fieldRecords)}
		for _, record := range fieldRecords {
			defsForRecord := fieldsFor(defs, record)
			if len(defsForRecord) == 0 {
				continue
			}
			counts := make([]int, len(defsForRecord))
			if err := holders[record].each(r, func(_ kernel.RecordRef, values map[string]any) {
				for i, def := range defsForRecord {
					if values[def.Key] != nil {
						counts[i]++
					}
				}
			}); err != nil {
				return Fields{}, err
			}
			group := FieldGroup{For: record}
			for i, def := range defsForRecord {
				field := Field{FieldDraft: draftOf(def), InFormula: used.has(def), Used: counts[i]}
				if field.Stamp, err = kernel.StampOf(r, kernel.CustomFields, def.ID); err != nil {
					return Fields{}, err
				}
				group.Fields = append(group.Fields, field)
			}
			out.Groups = append(out.Groups, group)
		}
		return out, nil
	})
	if err != nil {
		return Fields{}, err
	}
	out.CanEdit = s.canEdit()
	return out, nil
}

func fieldsFor(defs []customfields.Def, record string) []customfields.Def {
	return slices.DeleteFunc(customfields.Sorted(defs), func(d customfields.Def) bool { return d.EntityType != record })
}

func sameLabel(a, b customfields.Def) bool {
	return strings.EqualFold(strings.TrimSpace(a.Label), strings.TrimSpace(b.Label))
}

func sameKey(a, b customfields.Def) bool { return strings.EqualFold(a.Key, b.Key) }

// check turns a draft into a field. was is the field as it is stored, and empty for a new one. Others are the
// fields of the same kind of record without it.
func (d FieldDraft) check(was customfields.Def, others []customfields.Def) (customfields.Def, error) {
	out := customfields.Def{ID: d.ID, EntityType: d.For, Key: strings.TrimSpace(d.Key), Label: strings.TrimSpace(d.Name), Type: d.Kind, Required: d.Required}
	var problems kernel.Problems
	if holders[d.For] == nil {
		problems.Add("for", ProblemChoice)
	}
	if !d.Kind.Valid() {
		problems.Add("kind", ProblemChoice)
	}
	if _, twin := kernel.Twin(kernel.CustomFields, was, out, others, sameLabel); twin || out.Label == "" {
		problems.Add("name", ProblemName)
	}
	taken := func(key string) bool {
		_, twin := kernel.Twin(kernel.CustomFields, was, customfields.Def{ID: d.ID, Key: key}, others, sameKey)
		return twin || customfields.ReservedKey(key)
	}
	if out.Key == "" {
		out.Key = keyFrom(out.Label, taken)
	} else if !customfields.ValidKey(out.Key) || taken(out.Key) {
		problems.Add("key", ProblemKey)
	}
	if d.Kind == FieldChoice {
		seen := make(map[string]bool, len(d.Choices))
		for _, choice := range d.Choices {
			choice = strings.TrimSpace(plainname.Clean(choice))
			key := strings.ToLower(choice)
			if kernel.Seen(choice) && !seen[key] {
				seen[key] = true
				out.Options = append(out.Options, choice)
			}
		}
		if len(out.Options) < 2 {
			problems.Add("choices", ProblemChoices)
		}
	}
	return out, problems.Err()
}

var notInKey = regexp.MustCompile(`[^a-z0-9]+`)

// keyFrom makes a name for formulas that nobody uses yet.
func keyFrom(name string, taken func(string) bool) string {
	base := cmp.Or(strings.Trim(notInKey.ReplaceAllString(strings.ToLower(name), "_"), "_"), "field")
	key := base
	for n := 2; taken(key); n++ {
		key = base + "_" + strconv.Itoa(n)
	}
	return key
}

// othersOf returns the fields of a kind of record without one of them.
func othersOf(r kernel.Reader, record, id string) ([]customfields.Def, error) {
	defs, err := kernel.List(r, kernel.CustomFields)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(fieldsFor(defs, record), func(d customfields.Def) bool { return d.ID == id }), nil
}

func (s service) AddField(ctx context.Context, draft FieldDraft) (kernel.Receipt, error) {
	return s.change(ctx, "addField", func(tx *kernel.Tx) error {
		if !kernel.Seen(strings.TrimSpace(draft.ID)) {
			return invalid("id", ProblemName)
		}
		others, err := othersOf(tx, draft.For, draft.ID)
		if err != nil {
			return err
		}
		def, err := draft.check(customfields.Def{}, others)
		if err != nil {
			return err
		}
		if len(others) > 0 {
			def.Order = others[len(others)-1].Order + 1
		}
		return kernel.Create(tx, kernel.CustomFields, def, func(d *customfields.Def) { d.Order = 0 })
	})
}

func (s service) EditField(ctx context.Context, edit FieldEdit) (kernel.Receipt, error) {
	return s.change(ctx, "editField", func(tx *kernel.Tx) error {
		before, err := kernel.Require(tx, kernel.CustomFields, edit.ID)
		if err != nil {
			return err
		}
		edit.For, edit.Kind = before.EntityType, before.Type
		others, err := othersOf(tx, before.EntityType, before.ID)
		if err != nil {
			return err
		}
		after, err := edit.check(before, others)
		if err != nil {
			return err
		}
		after.Order = before.Order
		if reflect.DeepEqual(draftOf(before), draftOf(after)) {
			return nil
		}
		if _, err := kernel.RequireStamp(tx, kernel.CustomFields, edit.ID, edit.Stamp); err != nil {
			return err
		}
		shared := sharesKey(others, before.Key)
		if err := checkMove(tx, before, after, shared); err != nil {
			return err
		}
		if after.Key != before.Key {
			if err := holders[before.EntityType].change(tx, renamed(before.Key, after.Key, shared)); err != nil {
				return err
			}
		}
		return kernel.Put(tx, kernel.CustomFields, after)
	})
}

// sharesKey reports whether another field has the same name for formulas, as an earlier version allowed
// (#635). The values under it are then those of both, and formulas still find the other one.
func sharesKey(others []customfields.Def, key string) bool {
	return slices.ContainsFunc(others, func(o customfields.Def) bool { return o.Key == key })
}

// unlisted returns the choice that a record has although the field no longer offers it, or nothing.
func unlisted(before, after customfields.Def, values map[string]any) string {
	choice, _ := values[before.Key].(string)
	if before.Type != FieldChoice || slices.Contains(after.Options, choice) {
		return ""
	}
	return choice
}

// checkMove refuses a change that something else in the household would not survive.
func checkMove(r kernel.Reader, before, after customfields.Def, shared bool) error {
	var problems kernel.Problems
	if after.Key != before.Key && !shared {
		used, err := usedNames(r)
		if err != nil {
			return err
		}
		if used.has(before) {
			problems.Add("key", ProblemKeyUsed)
		}
	}
	gone := make(map[string]bool)
	if err := holders[before.EntityType].each(r, func(_ kernel.RecordRef, values map[string]any) {
		if choice := unlisted(before, after, values); choice != "" {
			gone[choice] = true
		}
	}); err != nil {
		return err
	}
	if len(gone) > 0 {
		problems.Add("choices", ProblemChoiceUsed, slices.Min(slices.Collect(maps.Keys(gone))))
	}
	return problems.Err()
}

// renamed moves the value of a field to another key, or copies it when another field keeps it as well,
// and removed takes it out.
func renamed(from, to string, shared bool) func(map[string]any) (map[string]any, bool) {
	return func(values map[string]any) (map[string]any, bool) {
		value, has := values[from]
		if !has {
			return nil, false
		}
		values = maps.Clone(values)
		if !shared {
			delete(values, from)
		}
		values[to] = value
		return values, true
	}
}

func removed(key string) func(map[string]any) (map[string]any, bool) {
	return func(values map[string]any) (map[string]any, bool) {
		if _, has := values[key]; !has {
			return nil, false
		}
		values = maps.Clone(values)
		delete(values, key)
		if len(values) == 0 {
			return nil, true
		}
		return values, true
	}
}

func (s service) RemoveField(ctx context.Context, id string) (kernel.Receipt, error) {
	return s.change(ctx, "removeField", func(tx *kernel.Tx) error {
		def, ok, err := kernel.Get(tx, kernel.CustomFields, id)
		if err != nil || !ok {
			return err
		}
		others, err := othersOf(tx, def.EntityType, id)
		if err != nil {
			return err
		}
		if !sharesKey(others, def.Key) {
			if err := takeValues(tx, def); err != nil {
				return err
			}
		}
		_, err = kernel.Delete(tx, kernel.CustomFields, id)
		return err
	})
}

// takeValues removes the values of a field from the records, unless a formula needs them.
func takeValues(tx *kernel.Tx, def customfields.Def) error {
	used, err := usedNames(tx)
	if err != nil {
		return err
	}
	if used.has(def) {
		return invalid("key", ProblemKeyUsed)
	}
	holder := holders[def.EntityType]
	if holder == nil {
		return nil
	}
	return holder.change(tx, removed(def.Key))
}

// names are the names that formulas, conditions and charts of the household use, with the places of each.
type names map[string][]kernel.RecordRef

// chartField marks the key of a field that a chart is split by, which stands there without the
// beginning it has in formulas.
const chartField = "chart field "

// has reports whether one of them is this field.
func (n names) has(def customfields.Def) bool { return len(n.places(def)) > 0 }

// places returns where this field stands.
func (n names) places(def customfields.Def) []kernel.RecordRef {
	// Texts and dates have a name in conditions too, made in the same way.
	def.Type = FieldNumber
	out := slices.Clone(n[engineenv.CustomFieldVar(def)])
	if def.EntityType == "transaction" {
		out = append(out, n[chartField+def.Key]...)
	}
	return out
}

var identifier = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)

const (
	cardsKey = "cashflux:wb-cards"
	boardKey = "cashflux:board"
)

// usedNames looks through everything that can hold a formula, a condition or a chart. A name that is
// only in a text for people counts too: the person can take it out there, while a formula that lost
// its field would give a wrong figure.
func usedNames(r kernel.Reader) (names, error) {
	out := make(names)
	for _, read := range []func() error{
		collect(r, kernel.Formulas, out), collect(r, kernel.Molecules, out), collect(r, kernel.Placements, out),
		collect(r, kernel.CustomPages, out), collect(r, kernel.Workflows, out), collect(r, kernel.Tasks, out),
		collect(r, kernel.Budgets, out), collect(r, kernel.Rules, out),
	} {
		if err := read(); err != nil {
			return nil, err
		}
	}
	for _, name := range []string{cardsKey, boardKey} {
		for _, space := range []kernel.Keyspace{kernel.Values, kernel.SettingValues} {
			text, _, err := kernel.Value(r, space, name)
			if err != nil {
				return nil, err
			}
			out.addJSON(space.Ref(name), []byte(text))
		}
	}
	return out, nil
}

func collect[T any](r kernel.Reader, c kernel.Collection[T], out names) func() error {
	return func() error {
		records, err := kernel.List(r, c)
		if err != nil {
			return err
		}
		for _, record := range records {
			raw, err := json.Marshal(record)
			if err != nil {
				return fmt.Errorf("read %s for names: %w", c.Table(), err)
			}
			out.addJSON(kernel.RefOf(c, c.ID(record)), raw)
		}
		return nil
	}
}

func (n names) addJSON(place kernel.RecordRef, raw []byte) {
	var value any
	if json.Unmarshal(raw, &value) == nil {
		n.add(place, "", value)
	}
}

func (n names) add(place kernel.RecordRef, part string, value any) {
	switch value := value.(type) {
	case map[string]any:
		for part, inner := range value {
			n.add(place, part, inner)
		}
	case []any:
		for _, inner := range value {
			n.add(place, part, inner)
		}
	case string:
		if strings.EqualFold(part, "fieldKey") {
			n.put(place, chartField+value)
		}
		for _, name := range identifier.FindAllString(value, -1) {
			n.put(place, name)
		}
	}
}

func (n names) put(place kernel.RecordRef, name string) {
	if at := n[name]; len(at) == 0 || at[len(at)-1] != place { // each place counts once
		n[name] = append(at, place)
	}
}
