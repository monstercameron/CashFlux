// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/datasetmerge"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
)

func joined(t *testing.T, target, source []byte) (store.Dataset, datasetmerge.Report, []byte) {
	t.Helper()
	raw, report, err := datasetmerge.Merge(target, source, datasetmerge.PreferTarget)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := store.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	return ds, report, raw
}

func snapshotOf(t *testing.T, ds store.Dataset) []byte {
	t.Helper()
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// exampleBooks are the example household.
func exampleBooks(t *testing.T) *books {
	t.Helper()
	e := emptyBooks(t)
	_, err := e.h.Setup.LoadSample(e.ctx)
	e.ok(err)
	return e
}

func (e *books) spareMoney(from, to string, keep int64, last string) {
	e.t.Helper()
	raw, err := json.Marshal(map[string]any{"sweepEnabled": true, "sweepFromAccountId": from, "sweepToAccountId": to,
		"sweepBufferMinor": keep, "sweepLastPeriod": last})
	e.ok(err)
	e.ok(e.app.Store().SetSettingKV(prefs.StorageKey, string(raw)))
	e.ok(e.app.AfterReversal())
}

func (e *books) holds(want map[string]int64) {
	e.t.Helper()
	for id, amount := range want {
		if got := e.balance(id); got != dollars(amount) {
			e.t.Errorf("%s holds %v, want %v", id, got, dollars(amount))
		}
	}
}

// Every household has the same ids for the transfers that it makes once a month.
func TestJoiningKeepsTheMonthlyTransfersOfBoth(t *testing.T) {
	var files [][]byte
	for i, opening := range []int64{1000_00, 700_00} {
		e, name := newBooks(t), string(rune('a'+i))
		e.account(name+"-chk", name+" Checking", domain.TypeChecking, "USD", opening)
		e.account(name+"-sav", name+" Savings", domain.TypeSavings, "USD", 0)
		e.spareMoney(name+"-chk", name+"-sav", 500_00, "2026-03")
		_, err := e.h.Accounts.RunMonthlySweep(e.ctx, "Spare money")
		e.ok(err)
		files = append(files, e.file())
	}
	want := map[string]int64{"a-chk": 500_00, "a-sav": 500_00, "b-chk": 500_00, "b-sav": 200_00}
	for _, way := range [][2]int{{0, 1}, {1, 0}} {
		_, _, raw := joined(t, files[way[0]], files[way[1]])
		e := newBooks(t)
		e.open(raw)
		e.holds(want)
		_, err := e.h.Accounts.RunMonthlySweep(e.ctx, "Spare money")
		e.ok(err)
		e.holds(want)
	}
}

func TestJoiningTheExampleWithItselfAddsNothing(t *testing.T) {
	raw := exampleBooks(t).file()
	ds, report, _ := joined(t, raw, raw)
	if report.TotalAdded != 0 || report.Conflicts != 0 {
		for _, c := range report.Collections {
			t.Logf("%+v", c)
		}
		t.Error("something was added")
	}
	if string(snapshotOf(t, ds)) != string(raw) {
		t.Error("the household has changed")
	}
}

// tableOf says what the kernel calls the lists of a snapshot.
var tableOf = map[string]string{
	"members": "members", "accounts": "accounts", "accountGroups": "accountgroups", "institutions": "institutions",
	"balanceSnapshots": "balance_snapshots", "categories": "categories", "transactions": "transactions", "txnLinks": "txnlinks",
	"rules": "rules", "documents": "documents", "recurring": "recurring", "budgets": "budgets", "goals": "goals", "earmarks": "earmarks",
	"events": "events", "sweepRules": "sweeprules", "debtPaymentLinks": "debt_payment_links", "debtPayeeRules": "debt_payee_rules",
	"holdings": "holdings", "realizedSales": "realizedsales", "sharedExpenses": "sharedexpenses", "settlements": "settlements",
	"tasks": "tasks", "customPages": "custompages", "placements": "placements", "artifacts": "artifacts", "workflows": "workflows",
	"workflowRuns": "workflowruns",
}

type storedDoc map[string]json.RawMessage

func lists(t *testing.T, raw []byte) (storedDoc, map[string][]map[string]any) {
	t.Helper()
	var doc storedDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	out := make(map[string][]map[string]any)
	for list := range tableOf {
		var records []map[string]any
		if raw := doc[list]; raw != nil {
			if err := json.Unmarshal(raw, &records); err != nil {
				t.Fatal(err)
			}
		}
		out[list] = records
	}
	return doc, out
}

func idIn(list string, record map[string]any) string {
	field := "id"
	if list == "rules" {
		field = "ID"
	}
	id, _ := record[field].(string)
	if list == "placements" {
		return record["surface"].(string) + "/" + id
	}
	return id
}

// loose returns the names of records that are not there, with how often each kind is named.
func loose(t *testing.T, raw []byte) map[string]int {
	t.Helper()
	_, all := lists(t, raw)
	there := map[string]bool{"members/group": true}
	for list, records := range all {
		for _, record := range records {
			there[tableOf[list]+"/"+idIn(list, record)] = true
		}
	}
	out := map[string]int{}
	for list, records := range all {
		for _, record := range records {
			kernel.Follow(kernel.Pointers(tableOf[list]), record, func(table, id string) string {
				if _, listed := all[listOf(table)]; listed && !there[table+"/"+id] {
					out[list+" to "+table]++
				}
				return id
			})
		}
	}
	return out
}

func listOf(table string) string {
	for list, name := range tableOf {
		if name == table {
			return list
		}
	}
	return ""
}

// changedCopy changes some of the records, each in a text that only people read.
func changedCopy(t *testing.T, raw []byte, random *rand.Rand, share float64) []byte {
	t.Helper()
	doc, all := lists(t, raw)
	for _, list := range slices.Sorted(maps.Keys(tableOf)) {
		for _, record := range all[list] {
			if random.Float64() >= share {
				continue
			}
			for _, field := range []string{"name", "label", "payee", "title", "Name", "note", "filename", "symbol"} {
				if text, ok := record[field].(string); ok {
					record[field] = text + " (B)"
					break
				}
			}
		}
		if len(all[list]) == 0 {
			continue
		}
		var err error
		if doc[list], err = json.Marshal(all[list]); err != nil {
			t.Fatal(err)
		}
	}
	out, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (e *books) balances() map[string]int64 {
	e.t.Helper()
	out := map[string]int64{}
	for _, a := range e.app.Accounts() {
		out[a.ID] = e.balance(a.ID).Amount
	}
	return out
}

func (e *books) findings() map[string]int {
	e.t.Helper()
	marked, _ := e.app.GetKV(bills.PaidKey)
	paid, err := bills.Paid(marked)
	e.ok(err)
	out := map[string]int{}
	for _, f := range integrity.Run(integrity.Input{Accounts: e.app.Accounts(), Transactions: e.app.Transactions(), Categories: e.app.Categories(),
		Budgets: e.app.Budgets(), Goals: e.app.Goals(), Recurring: e.app.Recurring(), Links: e.app.TxnLinks(), Paid: paid}) {
		out[string(f.Check)]++
	}
	return out
}

// Somebody worked on in a copy of the household, so many records have the same id and other contents.
func TestJoiningAChangedCopyKeepsBoth(t *testing.T) {
	t.Parallel()
	raw := exampleBooks(t).file()
	for seed := range uint64(6) {
		share := []float64{0.02, 0.1, 0.3, 0.6, 1, 0.005}[seed]
		copied := changedCopy(t, raw, rand.New(rand.NewPCG(seed, 9)), share)
		_, report, once := joined(t, raw, copied)
		t.Logf("share %v: %d with a new id, %d added", share, report.Conflicts, report.TotalAdded)
		if report.Conflicts == 0 {
			t.Errorf("seed %d: nothing is told apart", seed)
		}
		_, again, twice := joined(t, once, copied)
		if again.Conflicts != 0 || again.TotalAdded != 0 {
			t.Errorf("seed %d: joined once more, it adds %+v", seed, again)
		}
		if string(once) != string(twice) {
			t.Errorf("seed %d: joined once more, the household changes", seed)
		}
		if got, want := loose(t, once), loose(t, raw); fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("seed %d: names of records that are not there: %v, before: %v", seed, got, want)
		}
		_, mine := lists(t, raw)
		_, now := lists(t, once)
		for list, records := range mine {
			for i, record := range records {
				if !reflect.DeepEqual(record, now[list][i]) {
					t.Errorf("seed %d: %s %s of the target is another one: %v, was %v", seed, list, idIn(list, record), now[list][i], record)
				}
			}
		}
		agreeOnBalances(t, raw, copied, once)
	}
}

// agreeOnBalances compares every account of the source that has another id with the same one there, and the checks of the books.
func agreeOnBalances(t *testing.T, target, source, once []byte) {
	t.Helper()
	at := func(raw []byte) (*books, map[string]int64) {
		e := emptyBooks(t)
		e.open(raw)
		return e, e.balances()
	}
	_, a := at(target)
	theirs, b := at(source)
	both, now := at(once)
	names := map[string]string{}
	for _, account := range both.app.Accounts() {
		if _, own := a[account.ID]; !own {
			names[account.Name] = account.ID
		}
	}
	for _, account := range theirs.app.Accounts() {
		if id := names[account.Name]; id != "" && now[id] != b[account.ID] {
			t.Errorf("%s holds %d after joining, and %d before", account.Name, now[id], b[account.ID])
		}
	}
	// Two versions of a goal can hold money in one account that is the same in both. Then it holds less than the two say, and it
	// is right that the check tells.
	got := both.findings()
	delete(got, string(integrity.CheckReserved))
	if len(got) > 0 {
		t.Errorf("the check of the books finds %v", got)
	}
}

// twoCopies returns the household after a first person opened it on the day something was due, and after a second one did
// not yet.
func twoCopies(t *testing.T, make func(e *books)) (ahead, behind []byte) {
	t.Helper()
	e := newBooks(t)
	e.account("chk", "Checking", domain.TypeChecking, "USD", 1000_00)
	e.account("sav", "Savings", domain.TypeSavings, "USD", 0)
	make(e)
	behind = e.file()
	e.now = e.now.AddDate(0, 0, 6)
	e.runDue()
	return e.file(), behind
}

func (e *books) runDue() {
	e.t.Helper()
	_, err := e.h.Recurring.PostDue(e.ctx)
	e.ok(err)
	_, err = e.h.Workflows.RunDue(e.ctx)
	e.ok(err)
	e.ok(e.app.AfterReversal())
}

// What one copy of the household has done for a day is not done again after joining, whichever is joined into the other.
func TestJoiningDoesNothingTwice(t *testing.T) {
	fifty := dollars(50_00)
	for name, make := range map[string]func(e *books){
		"workflow": func(e *books) {
			_, err := e.h.Workflows.Add(e.ctx, workflows.Draft{ID: "w", Name: "Monthly", On: true,
				Start:   workflows.Start{Kind: workflows.StartScheduled, Every: workflows.Monthly, FirstDay: e.day(20)},
				Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: "chk", ToAccountID: "sav", Amount: &fifty}}})
			e.ok(err)
		},
		"bill": func(e *books) {
			_, err := e.h.Recurring.Add(e.ctx, recurring.Draft{ID: "gym", Name: "Gym", Amount: dollars(-50_00), Cadence: domain.CadenceMonthly,
				NextDue: e.day(20), AccountID: "chk", CategoryID: "c-food", PostsItself: true})
			e.ok(err)
		},
	} {
		ahead, behind := twoCopies(t, make)
		for _, way := range [][2][]byte{{ahead, behind}, {behind, ahead}} {
			_, _, raw := joined(t, way[0], way[1])
			e := newBooks(t)
			e.now = e.now.AddDate(0, 0, 6)
			e.open(raw)
			e.runDue()
			if got := e.balance("chk"); got != dollars(950_00) {
				t.Errorf("%s: %v in Checking after joining, want $950.00", name, got)
			}
			if n := len(e.app.Recurring()) + len(e.app.Workflows()); n != 1 {
				t.Errorf("%s: there are %d of them now", name, n)
			}
			e.now = e.now.AddDate(0, 1, 0)
			e.runDue()
			if got := e.balance("chk"); got != dollars(900_00) {
				t.Errorf("%s: %v in Checking a month later, want $900.00", name, got)
			}
		}
	}
}

// Two households gave their bill, their workflow and their accounts the same ids, and both have paid for this month.
func TestJoiningTellsTheBillsOfTwoHouseholdsApart(t *testing.T) {
	house := func(price, move, opening int64) *books {
		e := newBooks(t)
		e.account("chk", fmt.Sprint("Checking ", opening), domain.TypeChecking, "USD", opening)
		e.account("sav", fmt.Sprint("Savings ", opening), domain.TypeSavings, "USD", 0)
		amount := dollars(move)
		_, err := e.h.Workflows.Add(e.ctx, workflows.Draft{ID: "w", Name: "Monthly", On: true,
			Start:   workflows.Start{Kind: workflows.StartScheduled, Every: workflows.Monthly, FirstDay: e.day(20)},
			Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: "chk", ToAccountID: "sav", Amount: &amount}}})
		e.ok(err)
		_, err = e.h.Recurring.Add(e.ctx, recurring.Draft{ID: "gym", Name: "Gym", Amount: dollars(-price), Cadence: domain.CadenceMonthly,
			NextDue: e.day(20), AccountID: "chk", CategoryID: "c-food", PostsItself: true})
		e.ok(err)
		e.spareMoney("chk", "sav", opening-100_00, "2026-03")
		_, err = e.h.Accounts.RunMonthlySweep(e.ctx, "Spare money")
		e.ok(err)
		return e
	}
	for _, paid := range [][2]bool{{true, true}, {true, false}, {false, true}} {
		a, b := house(30_00, 50_00, 1000_00), house(20_00, 10_00, 3000_00)
		for i, e := range []*books{a, b} {
			e.now = e.now.AddDate(0, 0, 6)
			if paid[i] {
				e.runDue()
			}
		}
		_, _, raw := joined(t, a.file(), b.file())
		e := newBooks(t)
		e.now = a.now
		e.open(raw)
		// Worked out by hand. The bill and the workflow each come on April 20, May 20 and June 20, within the 90 days
		// from April 15, and what they take stays. The first household has 100.00 above what it keeps and needs three
		// times 30.00 and 50.00, so nothing is spare: 1000.00 less 30.00 and 50.00 is 920.00, and a month later 840.00.
		// The second needs three times 20.00 and 10.00, so 10.00 of its 100.00 is spare: 2990.00 less 20.00 and 10.00
		// is 2960.00, and a month later 2930.00. Savings has what the workflow moved, and those 10.00.
		for months, want := range [][4]int64{{920_00, 50_00, 2960_00, 20_00}, {840_00, 100_00, 2930_00, 30_00}} {
			e.runDue()
			got := map[string]int64{}
			for _, account := range e.app.Accounts() {
				got[account.Name] = e.balance(account.ID).Amount
			}
			if got["Checking 100000"] != want[0] || got["Savings 100000"] != want[1] || got["Checking 300000"] != want[2] || got["Savings 300000"] != want[3] {
				t.Errorf("paid %v, after %d months: %v, want %v", paid, months, got, want)
			}
			e.now = e.now.AddDate(0, 1, 0)
		}
		if got := e.findings(); len(got) > 0 {
			t.Errorf("the check of the books finds %v", got)
		}
	}
}

// What somebody did last in the target can be taken back after joining, although the source has changed the same things later.
func TestAnUndoStillWorksAfterJoining(t *testing.T) {
	e := newBooks(t)
	e.account("chk", "Checking", domain.TypeChecking, "USD", 1000_00)
	raw := e.file()
	receipt, err := e.add("lunch", "chk", "c-food", dollars(12_00), false, e.day(14))
	e.ok(err)
	target := e.file()
	other := newBooks(t)
	other.open(raw)
	other.now = other.now.AddDate(0, 0, 1)
	_, err = other.add("lunch", "chk", "c-food", dollars(9_00), false, other.day(14))
	other.ok(err)
	lunch, err := other.h.Transactions.Refs(other.ctx, []string{"lunch"})
	other.ok(err)
	_, err = other.h.Transactions.Remove(other.ctx, lunch)
	other.ok(err)
	_, _, both := joined(t, target, other.file())
	e.open(both)
	e.now = other.now.Add(time.Hour)
	plan, err := e.h.Activity.Plan(e.ctx, receipt.EntryID)
	e.ok(err)
	_, err = e.h.Activity.Undo(e.ctx, receipt.EntryID, plan.Stamp)
	e.ok(err)
	e.holds(map[string]int64{"chk": 1000_00})
	if _, err := e.h.Activity.Page(e.ctx, activity.View{}); err != nil {
		t.Error(err)
	}
}

// Both households have imported a file into an account with the same id. The one of the source is imported again.
func TestAFileIsNotBookedAgainAfterJoining(t *testing.T) {
	const lines = "Date,Description,Amount\n2026-03-14,%s,-12.00\n2026-03-15,CAFE,-3.00\n"
	house := func(shop string) *books {
		e := newBooks(t)
		e.account("chk", shop, domain.TypeChecking, "USD", 100_00)
		e.importFile("file", "chk", fmt.Sprintf(lines, shop))
		return e
	}
	a, b := house("SHOP"), house("BAKER")
	_, _, raw := joined(t, a.file(), b.file())
	e := newBooks(t)
	e.open(raw)
	id := ""
	for _, account := range e.app.Accounts() {
		if account.Name == "BAKER" {
			id = account.ID
		}
	}
	if id == "" || id == "chk" {
		t.Fatalf("the account of the source is %q", id)
	}
	e.holds(map[string]int64{"chk": 85_00, id: 85_00})
	_, err := e.h.Documents.Read(e.ctx, "again", documents.File{Name: "bank.csv", AccountID: id, Data: []byte(fmt.Sprintf(lines, "BAKER") + "2026-03-20,NEW,-1.00\n")})
	e.ok(err)
	review, err := e.h.Documents.Review(e.ctx, "again")
	e.ok(err)
	if review.Counts.Here != 2 || review.Counts.New != 1 {
		t.Errorf("of three lines, two of which are here: %+v", review.Counts)
	}
	for _, document := range e.app.Documents() {
		if _, err := e.h.Documents.TakeBack(e.ctx, document.ID, ""); err != nil && document.ID != "again" {
			t.Errorf("%s cannot be taken back: %v", document.ID, err)
		}
		if document.ID != "file" && document.ID != "again" {
			e.holds(map[string]int64{id: 100_00})
		}
	}
	e.holds(map[string]int64{"chk": 100_00, id: 100_00})
}

func (e *books) importFile(id, accountID, text string) {
	e.t.Helper()
	_, err := e.h.Documents.Read(e.ctx, id, documents.File{Name: "bank.csv", AccountID: accountID, Data: []byte(text)})
	e.ok(err)
	review, err := e.h.Documents.Review(e.ctx, id)
	e.ok(err)
	_, err = e.h.Documents.Add(e.ctx, id, review.Stamp)
	e.ok(err)
}

// The entry of a goal finds the transfer behind it by an id that is worked out from its own. Both households have set money
// aside in the same form, and in a copy somebody has only written a note to the transfer.
func TestMoneySetAsideIsTakenBackWithItsTransferAfterJoining(t *testing.T) {
	house := func(name string, amount int64) *books {
		e := newBooks(t)
		e.account("chk", name+" Checking", domain.TypeChecking, "USD", 1000_00)
		e.account("sav", name+" Savings", domain.TypeSavings, "USD", 0)
		target, aside := dollars(2000_00), dollars(amount)
		_, err := e.h.Goals.Add(e.ctx, goals.Draft{ID: "trip", Name: name + " trip", Measure: goals.Money, Currency: "USD", Target: &target,
			AccountID: "sav", OwnerID: domain.GroupOwnerID})
		e.ok(err)
		_, err = e.h.Goals.SetAside(e.ctx, goals.SetAside{ID: "aside", GoalID: "trip", AccountID: "sav", FromID: "chk", Amount: &aside})
		e.ok(err)
		return e
	}
	a, b, noted := house("A", 100_00), house("B", 30_00), house("A", 100_00)
	ds, err := store.Import(noted.file())
	noted.ok(err)
	for i := range ds.Transactions {
		if ds.Transactions[i].TransferAccountID == "chk" {
			ds.Transactions[i].Note = "for the trip"
		}
	}
	for name, source := range map[string][]byte{"another household": b.file(), "a copy": snapshotOf(t, ds)} {
		_, _, raw := joined(t, a.file(), source)
		e := newBooks(t)
		e.open(raw)
		if n := len(e.app.Goals()); n != 2 {
			t.Fatalf("%s: there are %d goals, want 2", name, n)
		}
		for _, goal := range e.app.Goals() {
			before := len(e.app.Transactions())
			_, err := e.h.Goals.TakeBack(e.ctx, goal.ID, goal.Contributions[0].ID)
			e.ok(err)
			if gone := before - len(e.app.Transactions()); gone != 2 {
				t.Errorf("%s: taking back what %q has took %d payments along, want both sides of the transfer", name, goal.Name, gone)
			}
		}
		for _, account := range e.app.Accounts() {
			want := dollars(map[domain.AccountType]int64{domain.TypeChecking: 1000_00}[account.Type])
			if got := e.balance(account.ID); got != want {
				t.Errorf("%s: %s holds %v, want %v", name, account.Name, got, want)
			}
		}
	}
}

// The interest of a loan has an id from its month, and the app keeps it up to date by that.
func TestJoiningKeepsTheInterestOfBothLoans(t *testing.T) {
	ds := func(name string, interest int64) store.Dataset {
		day := time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC)
		return store.Dataset{Accounts: []domain.Account{{ID: "loan", Name: name, Currency: "USD", Type: domain.TypeLoan, Class: domain.ClassLiability}},
			Transactions: []domain.Transaction{{ID: "loan-interest-loan-2026-03", AccountID: "loan", Payee: "Interest", Date: day, Amount: dollars(-interest)}}}
	}
	both, _, _ := joined(t, snapshotOf(t, ds("Car", 10_00)), snapshotOf(t, ds("Boat", 20_00)))
	if got, want := both.Transactions[1].ID, repay.ShareID(repay.InterestPrefix, both.Accounts[1].ID, both.Transactions[1].Date); got != want {
		t.Errorf("the interest of the other loan is %q, want %q", got, want)
	}
}
