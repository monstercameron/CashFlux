// SPDX-License-Identifier: MIT

package categories

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/categoryids"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/learntally"
	"github.com/monstercameron/CashFlux/internal/moneyback"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/savedtxnview"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// The names of the values that hold ids of categories and have no name of their own elsewhere.
const (
	essentialsKey = "regularSpendOverrides.v1"
	viewsKey      = "cashflux:saved-txn-views"
	ignoredKey    = "cashflux:subs-detect-prefs"
	taxKey        = "cashflux:taxes"
	tallyKey      = "cashflux:learn-tally"
	filterKey     = "cashflux:tx-filter"
	linesKey      = "cashflux:import-lines:"
	reviewKey     = "cashflux:import-draft:"
)

// write saves one thing that names another category now.
type write func(*kernel.Tx) error

func save(tx *kernel.Tx, writes []write) error {
	for _, write := range writes {
		if err := write(tx); err != nil {
			return err
		}
	}
	return nil
}

// place is where ids of categories are stored. Uses, Merge, Remove and what a merge says beforehand
// all go through the same list, so that they cannot disagree about what names a category (#646).
type place interface {
	// uses hands over everything there is, with the ids it names.
	uses(b *books, add func(ids []string, use Use)) error
	// moves returns what has to be written to put to in the place of from. An empty to only takes
	// from away.
	moves(b *books, from, to string) ([]write, error)
}

// places are the uses of a category in the order they are listed.
var places = []place{
	budgetRecords{records[domain.Budget]{UsedByBudget, kernel.Budgets, func(v domain.Budget) (string, string) { return v.ID, v.Name }}},
	goalRecords{records[domain.Goal]{UsedByGoal, kernel.Goals, func(v domain.Goal) (string, string) { return v.ID, v.Name }}},
	billRecords{records[domain.Recurring]{UsedByBill, kernel.Recurring, func(v domain.Recurring) (string, string) { return v.ID, v.Label }}},
	records[rules.Rule]{UsedByRules, kernel.Rules, func(rules.Rule) (string, string) { return "", "" }},
	value{UsedByFavorite, kernel.Values, txntemplate.Key, favorites},
	records[workflow.Workflow]{UsedByWorkflow, kernel.Workflows, func(v workflow.Workflow) (string, string) { return v.ID, v.Name }},
	value{UsedByFilter, kernel.SettingValues, viewsKey, savedFilters},
	tiles{records[domain.Placement]{UsedByTile, kernel.Placements, func(v domain.Placement) (string, string) { return v.ID, v.Spec.Title }}},
	widgets{},
	value{UsedByIncome, kernel.SettingValues, kernelread.PreferencesKey, nil},
	value{UsedByTaxes, kernel.SettingValues, taxKey, nil},
	value{UsedByEssentials, kernel.Values, essentialsKey, nil},
	value{UsedByIgnored, kernel.SettingValues, ignoredKey, nil},
}

// followers move along with a merge and lose the id when its category is deleted, and nobody has to
// be told: what the app has learned about payees, the filter that was last open, imports with what they need
// to be taken back, and the categories that money back gets again without its mark.
var followers = []place{learned{}, value{"", kernel.Values, filterKey, nil}, imports{}, takenOff{}}

// unlisted is a place that is not among the uses of a category.
type unlisted struct{}

func (unlisted) uses(*books, func([]string, Use)) error { return nil }

func (b *books) resolve(idOrName string) string {
	if b.exists(idOrName) {
		return idOrName
	}
	for _, c := range b.all {
		if strings.EqualFold(c.Name, idOrName) {
			return c.ID
		}
	}
	return idOrName
}

// usesDeps are the tables with something that can name a category, and the categories themselves: some
// places name one by its name.
var usesDeps = []string{
	kernel.Categories.Table(), kernel.Budgets.Table(), kernel.Goals.Table(), kernel.Recurring.Table(), kernel.Rules.Table(),
	kernel.Workflows.Table(), kernel.Placements.Table(), kernel.CustomPages.Table(), kernel.Values.Table(), kernel.SettingValues.Table(),
}

// uses returns what names each category, in the order of places and then by name. The page and every
// category that is opened ask for it, so it is kept until something it depends on changes.
func (b *books) uses() (map[string][]Use, error) {
	if b.known != nil {
		return b.known, nil
	}
	var err error
	b.known, err = kernel.Cached(b.r, "categories.uses", "", usesDeps, cloneUses, func() (map[string][]Use, error) {
		own := &books{r: b.r}
		all, err := kernel.List(b.r, kernel.Categories)
		if err != nil {
			return nil, err
		}
		own.nest(all)
		return own.readUses()
	})
	return b.known, err
}

func cloneUses(in map[string][]Use) map[string][]Use {
	out := make(map[string][]Use, len(in))
	for id, list := range in {
		out[id] = slices.Clone(list)
	}
	return out
}

func (b *books) readUses() (map[string][]Use, error) {
	out := map[string][]Use{}
	for _, p := range places {
		here := map[string][]Use{}
		if err := p.uses(b, func(ids []string, use Use) {
			for _, id := range ids {
				here[id] = append(here[id], use)
			}
		}); err != nil {
			return nil, err
		}
		for id, list := range here {
			slices.SortStableFunc(list, func(x, y Use) int { return inOrder(x.Name, y.Name, x.ID, y.ID) })
			if list[0].Kind == UsedByRules {
				list = []Use{{Kind: UsedByRules, Count: len(list)}}
			}
			out[id] = append(out[id], list...)
		}
	}
	return out, nil
}

// moves returns what puts to in the place of from everywhere, except in other categories.
func (b *books) moves(from, to string) ([]write, error) {
	out := b.moveRows(from, to)
	for _, p := range slices.Concat(places, followers) {
		writes, err := p.moves(b, from, to)
		if err != nil {
			return nil, err
		}
		out = append(out, writes...)
	}
	return out, nil
}

func (b *books) moveRows(from, to string) []write {
	var out []write
	target, hasTarget := b.byID[to]
	for i, t := range b.transactions {
		if !slices.Contains(named(t), from) {
			continue
		}
		if t.IsTransfer() {
			t.ClearTransferExtras()
		} else {
			if t.CategoryID == from {
				if t.HasSplits() || (to != "" && hasTarget && !t.CategoryFits(target.Kind)) {
					t.CategoryID = ""
				} else {
					t.CategoryID = to
				}
			}
			// Two lines of one category stay two: each can be for another person.
			t.Splits = slices.Clone(t.Splits)
			for j := range t.Splits {
				if t.Splits[j].CategoryID == from {
					if to != "" && hasTarget && !t.CategoryFits(target.Kind) {
						t.Splits[j].CategoryID = ""
					} else {
						t.Splits[j].CategoryID = to
					}
				}
			}
		}
		b.transactions[i] = t
		movedTx := t
		out = append(out, func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.Transactions, movedTx) })
	}
	return out
}

// records are places in a kind of record.
type records[T any] struct {
	kind UseKind
	from kernel.Collection[T]
	name func(T) (id, name string)
}

func (p records[T]) uses(b *books, add func([]string, Use)) error {
	all, err := kernel.List(b.r, p.from)
	if err != nil {
		return err
	}
	for _, v := range all {
		ids, err := idsOf(b, v)
		if err != nil {
			return err
		}
		id, name := p.name(v)
		add(ids, Use{Kind: p.kind, ID: id, Name: name, Count: 1})
	}
	return nil
}

func (p records[T]) moves(b *books, from, to string) ([]write, error) {
	all, err := kernel.List(b.r, p.from)
	if err != nil {
		return nil, err
	}
	return movesOf(b, all, from, to, func(tx *kernel.Tx, next T) error { return kernel.Put(tx, p.from, next) })
}

func movesOf[T any](b *books, all []T, from, to string, put func(*kernel.Tx, T) error) ([]write, error) {
	var out []write
	for _, v := range all {
		next, changed, err := moved(b, v, from, to)
		if err != nil {
			return nil, err
		}
		if changed {
			out = append(out, func(tx *kernel.Tx) error { return put(tx, next) })
		}
	}
	return out, nil
}

// billRecords hides soft-removed bills from category usage and leaves them alone when a category is
// deleted without a replacement so past-month budget figures stay intact.
type billRecords struct{ records[domain.Recurring] }

func (p billRecords) uses(b *books, add func([]string, Use)) error {
	all, err := kernel.List(b.r, p.from)
	if err != nil {
		return err
	}
	for _, v := range all {
		if !v.RemovedOn.IsZero() {
			continue
		}
		ids, err := idsOf(b, v)
		if err != nil {
			return err
		}
		id, name := p.name(v)
		add(ids, Use{Kind: p.kind, ID: id, Name: name, Count: 1})
	}
	return nil
}

func (p billRecords) moves(b *books, from, to string) ([]write, error) {
	all, err := kernel.List(b.r, p.from)
	if err != nil {
		return nil, err
	}
	if to == "" {
		all = slices.DeleteFunc(all, func(v domain.Recurring) bool { return !v.RemovedOn.IsZero() })
	}
	return movesOf(b, all, from, to, func(tx *kernel.Tx, next domain.Recurring) error { return kernel.Put(tx, p.from, next) })
}

// goalRecords are goals, which are changed through goalbook.
type goalRecords struct{ records[domain.Goal] }

func (p goalRecords) moves(b *books, from, to string) ([]write, error) {
	all, err := goalbook.All(b.r, b.today)
	if err != nil {
		return nil, err
	}
	return movesOf(b, all, from, to, goalbook.Put)
}

// tiles are the tiles of the boards. The history records what somebody made and leaves out the others, so an Undo
// from Activity could not bring their category back. Those keep the id, and count for the category that it
// stands for now.
type tiles struct{ records[domain.Placement] }

func recordedTile(v domain.Placement) bool {
	return kernel.InHistory(kernel.Placements.Table(), v.Surface+"/"+v.ID)
}

func (p tiles) uses(b *books, add func([]string, Use)) error {
	all, err := kernel.List(b.r, p.from)
	if err != nil {
		return err
	}
	for _, v := range all {
		ids, err := idsOf(b, v)
		if err != nil {
			return err
		}
		if !recordedTile(v) {
			for i, id := range ids {
				if ids[i], err = kernel.Successor(b.r, kernel.Categories.Table(), id); err != nil {
					return err
				}
			}
			ids = slices.DeleteFunc(ids, func(id string) bool { return id == "" })
		}
		id, name := p.name(v)
		add(ids, Use{Kind: p.kind, ID: id, Name: name, Count: 1})
	}
	return nil
}

func (p tiles) moves(b *books, from, to string) ([]write, error) {
	all, err := kernel.List(b.r, p.from)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(v domain.Placement) bool { return !recordedTile(v) })
	return movesOf(b, all, from, to, func(tx *kernel.Tx, next domain.Placement) error { return kernel.Put(tx, p.from, next) })
}

func idsOf(b *books, value any) ([]string, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("categories: read a record: %w", err)
	}
	return categoryids.In(raw, b.resolve)
}

func moved[T any](b *books, value T, from, to string) (next T, changed bool, err error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return value, false, fmt.Errorf("categories: read a record: %w", err)
	}
	done, err := categoryids.Move(raw, from, to, b.resolve)
	if err != nil || bytes.Equal(raw, done) {
		return value, false, err
	}
	return next, true, json.Unmarshal(done, &next)
}

// widgets are the tiles of the household's own pages from before tiles were kept by themselves.
type widgets struct{}

func (widgets) uses(b *books, add func([]string, Use)) error {
	pages, err := kernel.List(b.r, kernel.CustomPages)
	if err != nil {
		return err
	}
	for _, page := range pages {
		for _, w := range page.Widgets {
			ids, err := idsOf(b, w)
			if err != nil {
				return err
			}
			name := w.Title
			if name == "" && w.Spec != nil {
				name = w.Spec.Title
			}
			if name == "" {
				name = page.Name
			}
			add(ids, Use{Kind: UsedByTile, ID: "pw:" + page.ID + ":" + w.ID, Name: name, Count: 1})
		}
	}
	return nil
}

func (widgets) moves(b *books, from, to string) ([]write, error) {
	return records[domain.CustomPage]{from: kernel.CustomPages}.moves(b, from, to)
}

// value is a place in a named value. each says which things in it have a name of their own; without
// it the value is one thing.
type value struct {
	kind  UseKind
	space kernel.Keyspace
	name  string
	each  func(b *books, raw string, add func([]string, Use)) error
}

// uses reads the ids as they are stored, to find those that are missing. One that went into another category
// counts for that one, as every page reads it.
func (p value) uses(b *books, add func([]string, Use)) error {
	raw, _, err := kernel.Stored(b.r, p.space, p.name)
	if err != nil || raw == "" {
		return err
	}
	var failed error
	now := func(ids []string, use Use) {
		ids = slices.Clone(ids)
		for i, id := range ids {
			next, err := kernel.Successor(b.r, kernel.Categories.Table(), id)
			failed = cmp.Or(failed, err)
			ids[i] = cmp.Or(next, id)
		}
		slices.Sort(ids)
		add(slices.Compact(ids), use)
	}
	if p.each != nil {
		return cmp.Or(p.each(b, raw, now), failed)
	}
	ids, err := categoryids.In([]byte(raw), b.resolve)
	if err != nil {
		return cmp.Or(kernel.MayGuess(b.r, p.name), failed)
	}
	now(ids, Use{Kind: p.kind, Count: 1})
	return failed
}

func (p value) moves(b *books, from, to string) ([]write, error) {
	raw, _, err := kernel.Stored(b.r, p.space, p.name)
	if err != nil || raw == "" {
		return nil, err
	}
	next, err := kernel.Passed(p.space, p.name, raw, kernel.Categories.Table(), from, to)
	if err != nil || next == raw {
		return nil, err
	}
	return []write{func(tx *kernel.Tx) error { return kernel.SetValue(tx, p.space, p.name, next) }}, nil
}

func favorites(b *books, raw string, add func([]string, Use)) error {
	var saved txntemplate.Store
	_ = json.Unmarshal([]byte(raw), &saved) // favorites that nobody can read have no categories
	for _, t := range saved.Items {
		if t.CategoryID != "" {
			add([]string{t.CategoryID}, Use{Kind: UsedByFavorite, ID: t.ID, Name: t.Name, Count: 1})
		}
	}
	return nil
}

func savedFilters(b *books, raw string, add func([]string, Use)) error {
	var kept map[string]string
	_ = json.Unmarshal([]byte(raw), &kept) // and neither have such filters
	for _, v := range savedtxnview.List(kept) {
		ids, err := idsOf(b, v)
		if err != nil {
			return err
		}
		add(ids, Use{Kind: UsedByFilter, ID: v.ID, Name: v.Name, Count: 1})
	}
	return nil
}

// learned is how often a payee was filed where, from which the app suggests a category.
type learned struct{ unlisted }

func (learned) moves(b *books, from, to string) ([]write, error) {
	tally, _, err := kernel.Saved[learntally.Tally](b.r, kernel.SettingValues, tallyKey)
	if err != nil {
		return nil, err
	}
	changed := false
	for _, times := range tally {
		n, ok := times[from]
		if !ok {
			continue
		}
		delete(times, from)
		if to != "" {
			times[to] += n
		}
		changed = true
	}
	if !changed {
		return nil, nil
	}
	next, err := json.Marshal(tally)
	if err != nil {
		return nil, fmt.Errorf("categories: write what was learned: %w", err)
	}
	return []write{func(tx *kernel.Tx) error { return kernel.SetValue(tx, kernel.SettingValues, tallyKey, string(next)) }}, nil
}

// imports are the lines of files, with the category a person chose, and what a payment was filed in
// before an import changed it.
type imports struct{ unlisted }

func (imports) moves(b *books, from, to string) ([]write, error) {
	documents, err := kernel.List(b.r, kernel.Documents)
	if err != nil {
		return nil, err
	}
	var out []write
	for _, d := range documents {
		for _, key := range []string{linesKey, reviewKey} {
			writes, err := value{"", kernel.Values, key + d.ID, nil}.moves(b, from, to)
			if err != nil {
				return nil, err
			}
			out = append(out, writes...)
		}
	}
	return out, nil
}

// takenOff are the income categories that payments had before they were marked as money back.
type takenOff struct{ unlisted }

func (takenOff) moves(b *books, from, to string) ([]write, error) {
	var out []write
	for _, t := range b.transactions {
		if !t.IsMoneyBack() {
			continue
		}
		key := moneyback.Key(t.ID)
		raw, _, err := kernel.Value(b.r, kernel.Values, key)
		if err != nil {
			return nil, err
		}
		was, err := moneyback.Read(raw)
		if err != nil {
			return nil, err
		}
		next := was.Move(from, to).String()
		switch next {
		case raw:
		case "":
			out = append(out, func(tx *kernel.Tx) error { return kernel.ClearValue(tx, kernel.Values, key) })
		default:
			out = append(out, func(tx *kernel.Tx) error { return kernel.SetValue(tx, kernel.Values, key, next) })
		}
	}
	return out, nil
}

// budgetRecords hides ended budgets from category usage and leaves them alone when a category is
// deleted without a replacement so past-month budget figures stay intact.
type budgetRecords struct{ records[domain.Budget] }

func (p budgetRecords) uses(b *books, add func([]string, Use)) error {
	all, err := kernel.List(b.r, p.from)
	if err != nil {
		return err
	}
	for _, v := range all {
		if !v.EndedOn.IsZero() {
			continue
		}
		ids, err := idsOf(b, v)
		if err != nil {
			return err
		}
		id, name := p.name(v)
		add(ids, Use{Kind: p.kind, ID: id, Name: name, Count: 1})
	}
	return nil
}

func (p budgetRecords) moves(b *books, from, to string) ([]write, error) {
	all, err := kernel.List(b.r, p.from)
	if err != nil {
		return nil, err
	}
	if to == "" {
		all = slices.DeleteFunc(all, func(v domain.Budget) bool { return !v.EndedOn.IsZero() })
	}
	return movesOf(b, all, from, to, func(tx *kernel.Tx, next domain.Budget) error { return kernel.Put(tx, p.from, next) })
}
