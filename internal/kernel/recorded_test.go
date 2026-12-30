// SPDX-License-Identifier: MIT

package kernel

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// kinds are the types behind every collection, by table.
func kinds(t *testing.T) map[string]reflect.Type {
	t.Helper()
	out := make(map[string]reflect.Type)
	add := func(table string, of reflect.Type) { out[table] = of }
	add(household.table, elem(household))
	add(Members.table, elem(Members))
	add(Accounts.table, elem(Accounts))
	add(AccountGroups.table, elem(AccountGroups))
	add(Institutions.table, elem(Institutions))
	add(BalanceSnapshots.table, elem(BalanceSnapshots))
	add(Categories.table, elem(Categories))
	add(Transactions.table, elem(Transactions))
	add(TxnLinks.table, elem(TxnLinks))
	add(PayeeAliases.table, elem(PayeeAliases))
	add(Rules.table, elem(Rules))
	add(Documents.table, elem(Documents))
	add(Recurring.table, elem(Recurring))
	add(Cancellations.table, elem(Cancellations))
	add(Ignores.table, elem(Ignores))
	add(Budgets.table, elem(Budgets))
	add(Goals.table, elem(Goals))
	add(Earmarks.table, elem(Earmarks))
	add(AllocProfiles.table, elem(AllocProfiles))
	add(Plans.table, elem(Plans))
	add(Events.table, elem(Events))
	add(SweepRules.table, elem(SweepRules))
	add(DebtPayments.table, elem(DebtPayments))
	add(DebtPayeeRules.table, elem(DebtPayeeRules))
	add(Holdings.table, elem(Holdings))
	add(RealizedSales.table, elem(RealizedSales))
	add(SharedExpenses.table, elem(SharedExpenses))
	add(Settlements.table, elem(Settlements))
	add(Tasks.table, elem(Tasks))
	add(CustomFields.table, elem(CustomFields))
	add(SavedInsights.table, elem(SavedInsights))
	add(Conversations.table, elem(Conversations))
	add(Formulas.table, elem(Formulas))
	add(CustomPages.table, elem(CustomPages))
	add(Placements.table, elem(Placements))
	add(Molecules.table, elem(Molecules))
	add(Artifacts.table, elem(Artifacts))
	add(Workflows.table, elem(Workflows))
	add(WorkflowRuns.table, elem(WorkflowRuns))
	for table := range rewriters {
		if out[table] == nil {
			t.Errorf("the test does not know the type behind %s", table)
		}
	}
	return out
}

func elem[T any](Collection[T]) reflect.Type { return reflect.TypeFor[T]() }

// stored returns the names a type's fields are stored under, with their types.
func stored(of reflect.Type) map[string]reflect.Type {
	out := make(map[string]reflect.Type)
	for i := range of.NumField() {
		field := of.Field(i)
		name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
		switch {
		case !field.IsExported() || name == "-":
		case field.Anonymous && name == "":
			maps.Copy(out, stored(field.Type))
		case name == "":
			out[field.Name] = field.Type
		default:
			out[name] = field.Type
		}
	}
	return out
}

// secret finds names that look like something nobody else may see.
var secret = regexp.MustCompile(`(?i)key|token|secret|passw|passc|passp|pin$|pins$|hash|salt|csrf|url|endpoint|credential|vault|oauth|email|address`)

// harmless are the names among those that hold no secret, by the type they stand in.
var harmless = map[string]string{
	"domain.Institution.supportUrl":       "the public page of a bank",
	"customfields.Def.key":                "the name of a field",
	"domain.Placement.sourceLibKey":       "the name of a tile",
	"domain.Block.textKey":                "the name of a text",
	"domain.BlobRef.hash":                 "the checksum of a file",
	"workflow.Action.dedupeKey":           "the name of a step",
	"workflow.Effect.dedupeKey":           "the name of a step",
	"domain.ChatMessage.tokens":           "a count",
	"domain.ChatMessage.promptTokens":     "a count",
	"domain.ChatMessage.completionTokens": "a count",
	"domain.Conversation.tokenBudget":     "a count",
	"aispend.Bucket.tokens":               "a count",
}

// Every part of every kind of record is on exactly one list, so that a new secret cannot get into
// the history, and with it into exports, backups and other devices, without anybody deciding so.
func TestEveryPartIsOnAList(t *testing.T) {
	all := kinds(t)
	for table := range recorded {
		if all[table] == nil {
			t.Errorf("recorded.go names %s, which is no kind of record", table)
		}
	}
	for table, of := range all {
		p, ok := recorded[table]
		if !ok {
			t.Errorf("recorded.go does not say what the history records of %s", table)
			continue
		}
		if p == allView {
			continue
		}
		checkLists(t, table, p, of)
	}
	checkLists(t, Placements.table, madeTiles, reflect.TypeFor[domain.Placement]())
	checkLists(t, prefs.StorageKey, recordedValues[prefs.StorageKey], reflect.TypeFor[prefs.Prefs]())
}

func checkLists(t *testing.T, table string, p parts, of reflect.Type) {
	t.Helper()
	have := stored(of)
	listed := strings.Fields(p.name + " " + p.kept + " " + p.hidden + " " + p.view)
	for name := range have {
		if n := len(slices.DeleteFunc(slices.Clone(listed), func(l string) bool { return l != name })); n != 1 {
			t.Errorf("%s.%s is on %d lists of recorded.go, want 1: kept, hidden for a secret, or view", table, name, n)
		}
	}
	seen := make(map[reflect.Type]bool)
	var walk func(of reflect.Type, skip map[string]bool)
	walk = func(of reflect.Type, skip map[string]bool) {
		for of.Kind() == reflect.Pointer || of.Kind() == reflect.Slice || of.Kind() == reflect.Map || of.Kind() == reflect.Array {
			of = of.Elem()
		}
		if of.Kind() != reflect.Struct || of.PkgPath() == "time" || seen[of] {
			return
		}
		seen[of] = true
		for name, field := range stored(of) {
			if skip[name] {
				continue
			}
			if full := of.String() + "." + name; secret.MatchString(name) && harmless[full] == "" {
				t.Errorf("%s looks like a secret and the history would record it: hide it in recorded.go, or say in this test why it is none", full)
			}
			walk(field, nil)
		}
	}
	as := p.read()
	skip := maps.Clone(as.hidden)
	maps.Copy(skip, as.view)
	walk(of, skip)
}

func TestNamedValuesHaveOneRule(t *testing.T) {
	for name, want := range map[string]parts{
		"cashflux:budgets:sweepconfig":        allKept,
		"cashflux:budgets:sweepprompt:member": allView,
		"cashflux:prefs":                      recordedValues[prefs.StorageKey],
	} {
		if got := recordedOf(Values.table, name); !reflect.DeepEqual(got, want.read()) {
			t.Errorf("%s is recorded as %+v", name, got)
		}
	}
	if recordedOf(SettingValues.table, "cashflux:brand-new").known || recordedOf("nonsense", "1").known {
		t.Error("something nobody decided about counts as decided")
	}
	if recordedOf(Placements.table, "studio/tile").skip || !recordedOf(Placements.table, "dashboard/tile").skip {
		t.Error("what a tile shows belongs in the history, and where it is does not")
	}
	if !recordedOf(historyTable, "e").skip {
		t.Error("the history records itself")
	}
}

// Whoever is asked for a secret gets its name and no value, before and after.
func TestSecretsAreNeverRecorded(t *testing.T) {
	const word = "do-not-tell"
	value := func(of reflect.Type, name string) json.RawMessage {
		out := reflect.New(of).Elem()
		for i := range of.NumField() {
			if stored, _, _ := strings.Cut(of.Field(i).Tag.Get("json"), ","); stored == name && of.Field(i).Type.Kind() == reflect.String {
				out.Field(i).SetString(word)
			}
		}
		raw, err := json.Marshal(out.Interface())
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	text := func(raw json.RawMessage) json.RawMessage {
		out, err := json.Marshal(string(raw))
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	found := 0
	try := func(table, id string, of reflect.Type, p parts, wrap func(json.RawMessage) json.RawMessage) {
		for _, name := range strings.Fields(p.hidden) {
			with, without := wrap(value(of, name)), wrap(value(of, ""))
			if !strings.Contains(string(with), word) {
				continue // not a text
			}
			found++
			for _, change := range []Change{{table, id, without, with}, {table, id, with, without}, {table, id, nil, with}, {table, id, with, nil}} {
				got := Describe([]Change{change})
				raw, err := json.Marshal(got)
				if err != nil || len(got) != 1 || !slices.Contains(got[0].Hidden, name) || strings.Contains(string(raw), word) {
					t.Errorf("%s.%s is recorded as %s, %v", id, name, raw, err)
				}
			}
		}
	}
	for table, of := range kinds(t) {
		try(table, table, of, recorded[table], func(raw json.RawMessage) json.RawMessage { return raw })
	}
	try(SettingValues.table, prefs.StorageKey, reflect.TypeFor[prefs.Prefs](), recordedValues[prefs.StorageKey], text)
	if found < 5 {
		t.Errorf("tried %d secrets", found)
	}
}

// loosePointers are the parts that hold an id and may point to nothing, with the reason.
var loosePointers = map[string]string{
	"members.prefs.defaultAccountId":             "a choice, and without it the household's counts",
	"members.prefs.defaultMemberId":              "a choice, and without it the household's counts",
	"settings.defaultAccountId":                  "a choice, and without it the first account counts",
	"transactions.transferGroupId":               "a name the two sides share, not a record",
	"transactions.sourceDocId":                   "says where the row came from, also when the file is gone",
	"documents.checkpointId":                     "a backup on this device",
	"realizedsales.holdingId":                    "a position that was sold is gone",
	"transactions.holdingId":                     "a dividend stays when its holding is sold or removed",
	"realizedsales.closed.id":                    "the position as it was",
	"realizedsales.closed.accountId":             "the position as it was",
	"realizedsales.closed.lots.id":               "the position as it was",
	"custompages.layout.ID":                      "its own id",
	"realizedsales.used.lotId":                   "a lot that was sold is gone",
	"goals.contributions.id":                     "its own id",
	"goals.contributions.memberId":               "says who it was, also after they left",
	"goals.contributions.accountId":              "says where it came from",
	"goals.spent.accountId":                      "says where it came from",
	"goals.spent.categoryId":                     "says what the money was for, also when the category is gone",
	"goals.moves.id":                             "its own id",
	"goals.moves.accountId":                      "says where it came from",
	"debt_payee_rules.workspaceId":               "not a record",
	"workflowruns.causeIds":                      "says what started it, also when that is gone",
	"custompages.widgets.binding.artifactId":     "a tile without its file says so",
	"custompages.widgets.spec.nativeId":          "the name of a tile",
	"custompages.widgets.id":                     "its own id",
	"custompages.widgets.spec.id":                "its own id",
	"workflowruns.workflowId":                    "a log",
	"workflowruns.effects.txnId":                 "a log",
	"workflowruns.effects.categoryId":            "a log",
	"workflowruns.effects.transferFromAccountId": "a log",
	"workflowruns.effects.transferToAccountId":   "a log",
	"holdings.lots.id":                           "its own id",
	"plans.items.id":                             "its own id",
	"accounts.debtRepair.id":                     "its own id",
	"transactions.debtMark.id":                   "its own id",
	"balance_snapshots.debtMark.id":              "its own id",
	"accounts.saidBalances.knownTxnIds":          "says what was in a balance already, also when that is gone",
	"earmarks.knownTxnIds":                       "says what was there already, also when that is gone",
	"recurring.history.categoryId":               "says where it was filed then, also when that is gone",
	"recurring.history.accountId":                "says what paid it then, also when that is gone",
}

var isID = regexp.MustCompile(`(ID|IDs|Id|Ids)$|^id$`)

// Every part that holds an id is a link, or is listed with the reason why it may point to nothing.
func TestEveryIDIsALinkOrLoose(t *testing.T) {
	for table, of := range kinds(t) {
		if recorded[table] == allView {
			continue
		}
		var visit func(of reflect.Type, path []string, set func(reflect.Value) reflect.Value)
		visit = func(of reflect.Type, path []string, get func(reflect.Value) reflect.Value) {
			for i := range of.NumField() {
				field := of.Field(i)
				name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
				if name == "" {
					name = field.Name
				}
				here := append(slices.Clone(path), name)
				if field.Anonymous {
					here = path
				}
				at := func(root reflect.Value) reflect.Value { return get(root).Field(i) }
				kind := field.Type
				switch kind.Kind() {
				case reflect.Pointer, reflect.Slice:
					kind = kind.Elem()
				}
				if kind.Kind() == reflect.Struct && kind.PkgPath() != "time" && len(path) < 4 {
					inner := func(root reflect.Value) reflect.Value {
						v := at(root)
						switch v.Kind() {
						case reflect.Pointer:
							if v.IsNil() {
								v.Set(reflect.New(kind))
							}
							return v.Elem()
						case reflect.Slice:
							if v.Len() == 0 {
								v.Set(reflect.MakeSlice(v.Type(), 1, 1))
							}
							return v.Index(0)
						}
						return v
					}
					visit(kind, here, inner)
					continue
				}
				if !isID.MatchString(name) || kind.Kind() != reflect.String || len(path) == 0 && strings.EqualFold(name, "id") {
					continue
				}
				root := reflect.New(kinds(t)[table]).Elem()
				if v := at(root); v.Kind() == reflect.Slice {
					v.Set(reflect.ValueOf([]string{"marker"}))
				} else {
					v.SetString("marker")
				}
				if kind := root.FieldByName("RelatedType"); kind.IsValid() {
					kind.SetString(string(domain.RelatedAccount)) // what a to-do names depends on it
				}
				full := table + "." + strings.Join(here, ".")
				isLink := slices.ContainsFunc(links, func(l link) bool {
					return l.from == table && slices.Contains(l.ids(root.Interface()), "marker")
				})
				if isLink == (loosePointers[full] != "") {
					t.Errorf("%s: a link in links.go %v, may point to nothing %q; want one of them", full, isLink, loosePointers[full])
				}
				if table != settingsTable { // the settings of a household are no record of it
					checkPointer(t, table, full, root.Interface())
				}
			}
		}
		visit(of, nil, func(root reflect.Value) reflect.Value { return root })
	}
}

// noRecord are the loose pointers whose id is of no record that could get another one.
var noRecord = []string{"its own id", "a backup on this device", "not a record", "the name of a tile", "a lot that was sold is gone", "the position as it was"}

// checkPointer checks that a field with an id, which holds "marker", is in pointers with the tables that the links name.
func checkPointer(t *testing.T, table, full string, record any) {
	t.Helper()
	raw, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	var tree map[string]any
	if err := json.Unmarshal(raw, &tree); err != nil {
		t.Fatal(err)
	}
	for by, word := range map[string]string{"relatedType": "account", "event": "txn-added"} {
		tree[by] = word
	}
	var to []string
	Follow(Pointers(table), tree, func(table, id string) string {
		if id == "marker" {
			to = append(to, table)
		}
		return id
	})
	want := !slices.Contains(noRecord, loosePointers[full])
	if want && len(to) == 0 {
		t.Errorf("%s is missing in pointers", full)
	}
	for _, l := range links {
		if l.from == table && slices.Contains(l.ids(record), "marker") && !slices.Contains(to, l.to) {
			t.Errorf("%s names one of %s, and pointers says %v", full, l.to, to)
		}
	}
}

func TestPointersAreBetweenCollections(t *testing.T) {
	for table := range pointers {
		if rewriters[table] == nil {
			t.Errorf("%s is no collection", table)
		}
		for _, p := range Pointers(table) {
			if p.By == "" && p.To != TransferGroups && rewriters[p.To] == nil {
				t.Errorf("%s: %v leads to %q, which is no collection", table, p.Path, p.To)
			}
		}
	}
	for word, table := range kindTables {
		if rewriters[table] == nil || KindTable(strings.ToUpper(word)) != table {
			t.Errorf("%q leads to %q", word, table)
		}
	}
}

func TestFollowGivesEveryNameAnotherID(t *testing.T) {
	var record map[string]any
	if err := json.Unmarshal([]byte(`{"a":"1","list":["1","",2],"deep":[{"b":"1"},{"c":3}],"names":{"1":5},"kind":"goal","of":"1","other":"1",
		"tile":{"x":[{"y":"1"}]}}`), &record); err != nil {
		t.Fatal(err)
	}
	fields := PointersIn("a:accounts list:accounts deep.b:members names{}:members of:@kind missing.x:accounts other.x:accounts tile.*.y:tasks")
	Follow(fields, record, func(table, id string) string { return table + id })
	Follow(PointersIn("of:@nothing"), record, func(string, string) string { return "changed" })
	got, err := json.Marshal(record)
	want := `{"a":"accounts1","deep":[{"b":"members1"},{"c":3}],"kind":"goal","list":["accounts1","",2],"names":{"members1":5},"of":"goals1",` +
		`"other":"1","tile":{"x":[{"y":"tasks1"}]}}`
	if err != nil || string(got) != want {
		t.Errorf("got  %s, %v\nwant %s", got, err, want)
	}
}

func TestLinksAreBetweenCollections(t *testing.T) {
	seen := make(map[string]bool)
	for _, l := range links {
		name := fmt.Sprintf("%s to %s", l.from, l.to)
		if seen[name] || rewriters[l.from] == nil || rewriters[l.to] == nil {
			t.Errorf("%s: listed twice, or not between collections", name)
		}
		seen[name] = true
		if _, err := l.decode([]byte("7")); err == nil {
			t.Errorf("%s: a record that cannot be read was accepted", name)
		}
	}
}
