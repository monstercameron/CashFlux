// SPDX-License-Identifier: MIT

package datasetmerge

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dashlayout"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func written(t *testing.T, ds store.Dataset) []byte {
	t.Helper()
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func merged(t *testing.T, target, source []byte) (store.Dataset, Report) {
	t.Helper()
	raw, report, err := Merge(target, source, PreferTarget)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := store.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	again, second, err := Merge(raw, source, PreferTarget)
	if err != nil {
		t.Fatal(err)
	}
	if second.TotalAdded+second.Conflicts > 0 || string(again) != string(raw) {
		t.Errorf("joined once more, something is added: %+v", second.Collections)
	}
	return ds, report
}

func changeFor(r Report, name string) CollectionChange {
	for _, c := range r.Collections {
		if c.Name == name {
			return c
		}
	}
	return CollectionChange{}
}

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func payment(id, account string, amount int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: account, Payee: id, Amount: usd(-amount), Date: time.Date(2026, 4, 3, 0, 0, 0, 0, time.UTC)}
}

func TestEveryRecordComesAlong(t *testing.T) {
	a := store.Dataset{Accounts: []domain.Account{{ID: "chk", Name: "Checking", Currency: "USD"}},
		Transactions: []domain.Transaction{payment("a", "chk", 1), payment("b", "chk", 2)}}
	b := store.Dataset{Accounts: a.Accounts, Transactions: []domain.Transaction{payment("b", "chk", 2), payment("c", "chk", 3)}}
	ds, report := merged(t, written(t, a), written(t, b))
	if len(ds.Transactions) != 3 || len(ds.Accounts) != 1 {
		t.Errorf("%d payments in %d accounts, want 3 in 1", len(ds.Transactions), len(ds.Accounts))
	}
	if got, want := changeFor(report, "transactions"), (CollectionChange{"transactions", 1, 0, 1, 1, 3}); got != want {
		t.Errorf("reported %+v, want %+v", got, want)
	}
}

// Both households began with the account "chk", and it is not the same one.
func TestTwoRecordsWithOneIDStayTwo(t *testing.T) {
	house := func(name string, amount int64) store.Dataset {
		return store.Dataset{Accounts: []domain.Account{{ID: "chk", Name: name, Currency: "USD"}},
			Transactions: []domain.Transaction{payment("t1", "chk", amount), payment(name, "chk", amount)}}
	}
	for _, policy := range []Policy{PreferTarget, PreferSource, "nonsense"} {
		raw, report, err := Merge(written(t, house("Ours", 5)), written(t, house("Theirs", 7)), policy)
		if err != nil {
			t.Fatal(err)
		}
		ds, err := store.Import(raw)
		if err != nil {
			t.Fatal(err)
		}
		if report.Conflicts != 2 || len(ds.Accounts) != 2 || ds.Accounts[0].Name != "Ours" || ds.Accounts[0].ID != "chk" {
			t.Fatalf("%s: %+v, %d with a new id", policy, ds.Accounts, report.Conflicts)
		}
		for _, p := range ds.Transactions {
			if want := map[int64]string{-5: "chk", -7: ds.Accounts[1].ID}[p.Amount.Amount]; p.AccountID != want {
				t.Errorf("%s: %+v is in %s, want %s", policy, p, p.AccountID, want)
			}
		}
	}
}

func TestEveryListOfASnapshotIsJoined(t *testing.T) {
	known := make(map[string]bool)
	for _, k := range kinds {
		known[k.list] = true
	}
	of := reflect.TypeFor[store.Dataset]()
	for i := range of.NumField() {
		name, _, _ := strings.Cut(of.Field(i).Tag.Get("json"), ",")
		if known[name] == others[name] {
			t.Errorf("%s is in kinds: %v, in others: %v", name, known[name], others[name])
		}
	}
}

// Every field that names a record says its new id. The record and the one that it names are made from the types.
func TestEveryPointerFollowsANewID(t *testing.T) {
	for _, k := range kinds {
		for _, p := range kernel.Pointers(k.table) {
			if p.Path[0] == "*" || p.To == kernel.TransferGroups {
				continue // tiles and transfers have tests of their own
			}
			if k.list == "transactions" && p.Path[0] == "memberId" {
				continue // an earlier version wrote it, and reading it makes it one of memberIds
			}
			to := p.To
			word := map[string]string{"relatedType": "account", "event": "txn-added"}[p.By]
			if word != "" {
				to = kernel.KindTable(word)
			}
			list := kinds[slices.IndexFunc(kinds, func(k kind) bool { return k.table == to })].list
			names := tree{idField(k.table): "one", "surface": "studio"}
			if p.By != "" {
				names[p.By] = word
			}
			put(names, typeOf(k.list), p)
			mine, theirs := tree{"id": "x"}, tree{"id": "x"}
			label := labelOf(typeOf(list))
			mine[label], theirs[label] = "mine", "theirs"
			target := tree{list: []any{mine}}
			source := tree{list: []any{theirs}, k.list: []any{names}}
			if k.list == list {
				source[list] = []any{theirs, names}
			}
			raw, _, err := Merge([]byte(contents(target)), []byte(contents(source)), PreferTarget)
			where := k.list + "." + strings.Join(p.Path, ".")
			if err != nil {
				t.Errorf("%s: %v", where, err)
				continue
			}
			var doc map[string]json.RawMessage
			var records, named []tree
			if json.Unmarshal(raw, &doc) != nil || decode(doc[k.list], &records) != nil || decode(doc[list], &named) != nil {
				t.Fatalf("%s: %s", where, raw)
			}
			id := ""
			for _, record := range named {
				if text(record, label) == "theirs" {
					id = text(record, "id")
				}
			}
			var got []string
			for _, record := range records {
				if strings.HasPrefix(idOf(k.table, record), "one") || k.table == kernel.Placements.Table() {
					kernel.Follow([]kernel.Pointer{p}, record, func(_, id string) string { got = append(got, id); return id })
				}
			}
			if id == "" || id == "x" || len(got) != 1 || got[0] != id {
				t.Errorf("%s names %v, and the record is %q now", where, got, id)
			}
		}
	}
}

func typeOf(list string) reflect.Type {
	of := reflect.TypeFor[store.Dataset]()
	for i := range of.NumField() {
		if name, _, _ := strings.Cut(of.Field(i).Tag.Get("json"), ","); name == list {
			return of.Field(i).Type.Elem()
		}
	}
	panic(list)
}

func labelOf(of reflect.Type) string {
	for _, name := range []string{"Name", "Label", "Payee", "Title", "Symbol", "Filename"} {
		if field, ok := of.FieldByName(name); ok {
			label, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			return label
		}
	}
	return "accountId" // something that no list has
}

// put writes the id "x" where a pointer leads, in the form that the type has there.
func put(record tree, of reflect.Type, p kernel.Pointer) {
	at := record
	for i, name := range p.Path {
		var next reflect.Type
		for _, field := range reflect.VisibleFields(of) {
			tag, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if tag == name || tag == "" && field.Name == name {
				next = field.Type
			}
		}
		if next == nil {
			return // reported, because nothing is named
		}
		isList := false
		for next.Kind() == reflect.Pointer || next.Kind() == reflect.Slice {
			isList = isList || next.Kind() == reflect.Slice
			next = next.Elem()
		}
		var value any = "x"
		inner := tree{}
		switch {
		case i < len(p.Path)-1:
			value = inner
		case p.Names && next.Kind() == reflect.String:
			value = tree{"x": "1"}
		case p.Names && next.Elem().Kind() == reflect.Struct:
			value = tree{"x": tree{}}
		case p.Names && next.Elem().Kind() == reflect.Bool:
			value = tree{"x": true}
		case p.Names:
			value = tree{"x": 1}
		}
		if isList {
			value = []any{value}
		}
		at[name] = value
		at, of = inner, next
	}
}

func TestFormulasAreAboutTheSameThings(t *testing.T) {
	house := func(accountID, name, formula string) store.Dataset {
		return store.Dataset{Accounts: []domain.Account{{ID: accountID, Name: name, Currency: "USD"}},
			CustomFields: []customfields.Def{{ID: "f-" + accountID, EntityType: "account", Key: "rank", Label: name, Type: customfields.TypeNumber}},
			Molecules:    []domain.Molecule{{Name: "spare", Title: name, Formula: "account_checking_balance - 1"}},
			Formulas:     []domain.Formula{{ID: "sum", Name: name, Expr: formula}},
			Workflows:    []workflow.Workflow{{ID: "w-" + accountID, Name: name, Condition: formula, Actions: []workflow.Action{{Kind: "notify", Message: "You have {{spare}} left of {{account_checking_balance}}"}}}}}
	}
	const formula = "account_checking_balance + spare * cf_acct_rank"
	a, b := house("a", "Checking", formula), house("b", "Checking", formula)
	b.Accounts[0].Custom = map[string]any{"rank": 3.0}
	b.Molecules[0].Title = "Something else"
	ds, _ := merged(t, written(t, a), written(t, b))
	theirs := ds.Accounts[1]
	if theirs.ID != "b" || theirs.VarName == "" || ds.Accounts[0].VarName != "" {
		t.Fatalf("the accounts are %+v", ds.Accounts)
	}
	start, spare, field := "account_"+theirs.VarName+"_", ds.Molecules[1].Name, ds.CustomFields[1].Key
	if field == "rank" || theirs.Custom[field] != 3.0 || theirs.Custom["rank"] != nil {
		t.Errorf("the rank of the account is %v, and the field is %q", theirs.Custom, field)
	}
	want := start + "balance + " + spare + " * cf_acct_" + field
	if ds.Formulas[0].Expr != formula || ds.Workflows[0].Condition != formula {
		t.Errorf("a formula of the target has changed: %+v", ds.Formulas[0])
	}
	if got := ds.Formulas[1].Expr; got != want {
		t.Errorf("the formula is %q, want %q", got, want)
	}
	if got := ds.Workflows[1].Condition; got != want {
		t.Errorf("the condition is %q, want %q", got, want)
	}
	if got, want := ds.Molecules[1].Formula, start+"balance - 1"; got != want {
		t.Errorf("the figure is %q, want %q", got, want)
	}
	if got, want := ds.Workflows[1].Actions[0].Message, "You have {{"+spare+"}} left of {{"+start+"balance}}"; got != want {
		t.Errorf("the message is %q, want %q", got, want)
	}
}

func TestTheFirstPersonStaysTheOnlyOne(t *testing.T) {
	a := store.Dataset{Members: []domain.Member{{ID: "m1", Name: "Alice", IsDefault: true}}}
	b := store.Dataset{Members: []domain.Member{{ID: "m1", Name: "Bob", IsDefault: true}}}
	ds, _ := merged(t, written(t, a), written(t, b))
	if len(ds.Members) != 2 || !ds.Members[0].IsDefault || ds.Members[1].IsDefault || ds.Members[1].Role != domain.RoleOwner {
		t.Errorf("the people are %+v", ds.Members)
	}
}

func TestPagesKeepTheirTiles(t *testing.T) {
	house := func(title string) store.Dataset {
		return store.Dataset{
			CustomPages: []domain.CustomPage{{ID: "p", Name: title, Slug: "mine", Layout: []dashlayout.Item{{ID: "t"}, {ID: "w"}},
				Widgets: []domain.PageWidget{{ID: "w", Type: "text", Title: title}}}},
			Placements: []domain.Placement{
				{ID: "t", Surface: "studio", Spec: domain.WidgetSpec{ID: "t", Kind: domain.KindText, Title: title}},
				{ID: "old", Surface: "page:mine", Spec: domain.WidgetSpec{ID: "old", Kind: domain.KindText, Title: title}},
				{ID: "cash", Surface: "dashboard", Spec: domain.WidgetSpec{ID: "cash", Kind: domain.KindText, Title: title}}}}
	}
	ds, _ := merged(t, written(t, house("Ours")), written(t, house("Theirs")))
	if len(ds.CustomPages) != 2 || len(ds.Placements) != 5 {
		t.Fatalf("%d pages and %d tiles, want 2 and 5: where a tile stands on Home is not joined", len(ds.CustomPages), len(ds.Placements))
	}
	page, tile, old := ds.CustomPages[1], ds.Placements[3], ds.Placements[4]
	if page.Name != "Theirs" || page.ID == "p" || page.Slug == "mine" {
		t.Errorf("the page is %+v", page)
	}
	if tile.ID == "t" || tile.Spec.ID != tile.ID || page.Layout[0].ID != tile.ID || page.Layout[1].ID != "w" {
		t.Errorf("the page has %+v, and the tile is %q with %q in it", page.Layout, tile.ID, tile.Spec.ID)
	}
	if old.Surface != "page:"+page.Slug {
		t.Errorf("a tile of the page at %q is on %q", page.Slug, old.Surface)
	}
}

func TestWhatTheServerDoesNotKnowIsNotLost(t *testing.T) {
	version := `"schemaVersion":3,`
	target := `{` + version + `"mystery":[{"name":"one"}],"accounts":[{"id":"a","name":"Checking"}]}`
	raw, report, err := Merge([]byte(target), []byte(`{`+version+`"mystery":[{"name":"three"}]}`), PreferTarget)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"mystery":[{"name":"one"}]`) || !slices.Equal(report.UnmergeableCollections, []string{"mystery"}) {
		t.Errorf("%v in %s", report.UnmergeableCollections, raw)
	}
	_, _, err = Merge([]byte(target), []byte(`{`+version+`"accounts":[{"id":"b","shape":"round"}]}`), PreferTarget)
	if !errors.Is(err, ErrMore) {
		t.Errorf("a detail that is not known is dropped: %v", err)
	}
}

func TestMergeRejectsSnapshotsItCannotRead(t *testing.T) {
	for _, pair := range [][2]string{{`not json`, `{}`}, {`{}`, `[1,2,3]`}, {`{"schemaVersion":99}`, `{}`}} {
		if _, _, err := Merge([]byte(pair[0]), []byte(pair[1]), PreferTarget); err == nil {
			t.Errorf("%v was joined", pair)
		}
	}
}

// Two households whose weeks begin on other days are joined. Each budget keeps its days, its amounts, what was added to
// a week and what it carries, and joining the same household again adds nothing.
func TestBudgetsKeepTheirWeeks(t *testing.T) {
	household := func(first, id string) []byte {
		ds := store.EmptyDataset()
		ds.Settings.BaseCurrency = "USD"
		ds.SettingsKV = map[string]string{"cashflux:prefs": `{"weekStart":"` + first + `"}`}
		if id != "" {
			start := time.Date(2026, time.March, 2, 0, 0, 0, 0, time.UTC) // a Monday
			ds.Budgets = []domain.Budget{{ID: id, Name: id, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "food", Period: domain.PeriodWeekly, Limit: usd(100_00),
				EffectiveFrom: start, Rollover: true, RolloverStart: start, LimitHistory: map[string]int64{"2026-03-02": 90_00, "2026-04-06": 100_00}, PeriodBoosts: map[string]int64{"2026-04-13": 50_00}}}
			ds.Categories = []domain.Category{{ID: "food", Name: "Food", Kind: domain.KindExpense}}
		}
		return written(t, ds)
	}
	from := household("monday", "b")
	joined, _ := merged(t, household("sunday", ""), from)
	if len(joined.Budgets) != 1 {
		t.Fatalf("%d budgets came along", len(joined.Budgets))
	}
	b := joined.Budgets[0]
	start, end := budgeting.RangeOn(b, time.Date(2026, time.April, 16, 0, 0, 0, 0, time.UTC), time.Sunday, time.Time{})
	if start.Format(time.DateOnly) != "2026-04-13" || end.Format(time.DateOnly) != "2026-04-20" || b.PeriodBoost(start) != 50_00 || b.LimitHistory["2026-04-06"] != 100_00 || b.RolloverStart.Day() != 2 || b.EffectiveFrom.Day() != 2 {
		t.Errorf("the week is %s to %s of %+v", start, end, b)
	}
	again, report := merged(t, written(t, joined), from)
	if len(again.Budgets) != 1 || changeFor(report, "budgets").Added != 0 || !reflect.DeepEqual(again.Budgets[0], b) {
		t.Errorf("joined again there are %+v, %+v", again.Budgets, report)
	}
	same, _ := merged(t, household("monday", ""), from)
	if len(same.Budgets[0].GridHistory) > 0 {
		t.Errorf("with the same weeks it needs no %v", same.Budgets[0].GridHistory)
	}
}

// In one household what is left stays in every budget, because it counts in envelopes; in the other it does not. A budget that
// comes from one to the other goes on as it was, with what was written down of the time before, and joining again adds nothing.
func TestBudgetsKeepWhatStaysInThem(t *testing.T) {
	may := time.Date(2026, time.May, 10, 0, 0, 0, 0, time.UTC)
	household := func(method budgeting.Methodology, id string) []byte {
		ds := store.EmptyDataset()
		ds.Settings.BaseCurrency, ds.Settings.BudgetMethodology = "USD", string(method)
		if id != "" {
			since := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
			ds.Budgets = []domain.Budget{{ID: id, Name: id, Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID, CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(100_00),
				EffectiveFrom: since, RolloverStart: since.AddDate(0, 3, 0), CarriedUntil: map[string]domain.CarriedOver{"2026-03-01": {Since: since, CapPeriods: 2}}}}
			ds.Categories = []domain.Category{{ID: "food", Name: "Food", Kind: domain.KindExpense}}
		}
		return written(t, ds)
	}
	for _, pair := range [][2]budgeting.Methodology{{budgeting.MethodSimple, budgeting.MethodEnvelope}, {budgeting.MethodEnvelope, budgeting.MethodSimple},
		{budgeting.MethodEnvelope, budgeting.MethodFlex}, {budgeting.MethodEnvelope, budgeting.MethodEnvelope}} {
		ours, theirs := pair[0], pair[1]
		from := household(theirs, "b")
		joined, _ := merged(t, household(ours, ""), from)
		if len(joined.Budgets) != 1 || joined.Settings.BudgetMethodology != string(ours) {
			t.Fatalf("%s to %s: %+v, %+v", theirs, ours, joined.Budgets, joined.Settings)
		}
		b, in := joined.Budgets[0], budgeting.ViewInput{HouseholdMethod: ours}
		if got, want := in.CarriesOn(b, may), theirs == budgeting.MethodEnvelope; got != want || !in.CarriesOn(b, may.AddDate(0, -3, 0)) || in.CarriesOn(b, may.AddDate(0, -2, 0)) {
			t.Errorf("%s to %s: what is left in May stays: %t, want %t; %+v", theirs, ours, got, want, b)
		}
		if (ours == theirs) != (b.Methodology == "") {
			t.Errorf("%s to %s: its own way is %q", theirs, ours, b.Methodology)
		}
		again, report := merged(t, written(t, joined), from)
		if len(again.Budgets) != 1 || changeFor(report, "budgets").Added != 0 || !reflect.DeepEqual(again.Budgets[0], b) {
			t.Errorf("joined again there are %+v, %+v", again.Budgets, report)
		}
	}
}

func TestMergeCarriesAndRemapsCardDeclinedKey(t *testing.T) {
	household := func(label string) []byte {
		ds := store.EmptyDataset()
		ds.Settings.BaseCurrency = "USD"
		ds.Accounts = []domain.Account{{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared}}
		ds.Recurring = []domain.Recurring{{ID: "bill1", Label: label, Amount: usd(-1500), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, 3, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk"}}
		ds.KV = map[string]string{bills.CardDeclinedKey: `["bill1"]`}
		return written(t, ds)
	}
	joined, _ := merged(t, household("Mine"), household("Theirs"))
	var got []string
	if err := json.Unmarshal([]byte(joined.KV[bills.CardDeclinedKey]), &got); err != nil {
		t.Fatalf("decode CardDeclinedKey: %v (%q)", err, joined.KV[bills.CardDeclinedKey])
	}
	if len(got) != 2 || got[0] != "bill1" || got[1] == "bill1" {
		t.Errorf("CardDeclinedKey = %v, want [bill1 <remapped>]", got)
	}
}
