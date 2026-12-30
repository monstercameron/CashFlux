// SPDX-License-Identifier: MIT

package activity_test

import (
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func on(day int) time.Time { return time.Date(2026, time.March, day, 0, 0, 0, 0, time.UTC) }

// fixture is a household with an account, a card whose amounts are stored the other way around, and
// two members. Nothing of it is in the history.
type fixture struct {
	*kerneltest.Fixture
	t    *testing.T
	area activity.API
}

func newFixture(t *testing.T, options ...func(*kernel.Config)) fixture {
	f := kerneltest.New(t, options...)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "member-owner", Name: "Priya", Role: domain.RoleOwner},
		domain.Member{ID: "member-admin", Name: "Alex", Role: domain.RoleAdmin}, domain.Member{ID: "member-viewer", Name: "Mia", Role: domain.RoleViewer})
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "checking", Name: "Everyday checking", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(100000), OwnerID: domain.GroupOwnerID},
		domain.Account{ID: "visa", Name: "Visa", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: usd(50000), LiabilitySign: domain.LiabilityPositiveOwed, OwnerID: domain.GroupOwnerID})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}, domain.Category{ID: "cafe", Name: "Cafés", ParentID: "food", Kind: domain.KindExpense})
	return fixture{f, t, activity.New(f.Kernel)}
}

func write[T any](f fixture, name string, c kernel.Collection[T], values ...T) string {
	f.t.Helper()
	return f.do(kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, value := range values {
			if err := kernel.Put(tx, c, value); err != nil {
				return err
			}
		}
		return nil
	}})
}

func get[T any](f fixture, c kernel.Collection[T], id string) (T, bool) {
	f.t.Helper()
	exists := false
	value, err := kernel.Query(f.t.Context(), f.Kernel, func(r kernel.Reader) (value T, err error) {
		value, exists, err = kernel.Get(r, c, id)
		return value, err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return value, exists
}

func remove[T any](f fixture, name string, c kernel.Collection[T], id string) string {
	f.t.Helper()
	return f.do(kernel.Command{Name: name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, c, id)
		return err
	}})
}

// do runs a command and returns the id of its change.
func (f fixture) do(cmd kernel.Command) string {
	f.t.Helper()
	receipt, err := f.Do(f.t.Context(), cmd)
	if err != nil {
		f.t.Fatalf("%s: %v", cmd.Name, err)
	}
	return receipt.EntryID
}

func (f fixture) page(view activity.View) activity.Page {
	f.t.Helper()
	page, err := f.area.Page(f.t.Context(), view)
	if err != nil {
		f.t.Fatal(err)
	}
	return page
}

func (f fixture) change(id string) activity.Details {
	f.t.Helper()
	details, err := f.area.Change(f.t.Context(), id)
	if err != nil {
		f.t.Fatal(err)
	}
	return details
}

func (f fixture) plan(id string) activity.Plan {
	f.t.Helper()
	plan, err := f.area.Plan(f.t.Context(), id)
	if err != nil {
		f.t.Fatal(err)
	}
	return plan
}

func (f fixture) undo(id string) string {
	f.t.Helper()
	receipt, err := f.area.Undo(f.t.Context(), id, f.plan(id).Stamp)
	if err != nil {
		f.t.Fatalf("undo: %v", err)
	}
	return receipt.EntryID
}

func ids(page activity.Page) []string {
	var out []string
	for _, day := range page.Days {
		for _, change := range day.Changes {
			out = append(out, change.ID)
		}
	}
	return out
}

func shopping(id, payee string, cents int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", Payee: payee, Desc: payee, Amount: usd(cents), Date: on(18), CategoryID: "food"}
}

// The examples of docs/port/pages/activity.md, "Expected results" (#593, #597).
func TestAChangeSaysWhatHappened(t *testing.T) {
	f := newFixture(t)
	added := write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -8420))
	edited := write(f, "transactions.edit", kernel.Transactions, shopping("t", "Whole Foods", -6200))

	page := f.page(activity.View{})
	if len(page.Days) != 1 || !page.Days[0].Day.Equal(on(18)) || !page.Today.Equal(on(18)) || page.Matching != 2 || page.HasOlder || !page.CanEdit {
		t.Fatalf("late in the evening the page is %+v", page)
	}
	first := page.Days[0].Changes[1]
	want := activity.Change{
		ID: added, Command: "transactions.add", At: f.Now(), Day: on(18), By: activity.Person{ID: "member-owner", Name: "Priya", You: true},
		Action: activity.Added, Kind: activity.Transaction, Name: "Whole Foods", Records: 1, State: activity.Possible,
		// What was added is told as it was then, and not as it is today.
		Fields: []activity.Field{{Key: activity.FieldAmount, Now: usd(-8420)}}, FieldCount: 6,
	}
	if !first.At.Equal(want.At) {
		t.Errorf("at %v", first.At)
	}
	first.At = want.At
	if !reflect.DeepEqual(first, want) {
		t.Errorf("got  %+v\nwant %+v", first, want)
	}
	second := f.change(edited)
	if want := []activity.Field{{Key: activity.FieldAmount, Now: usd(-6200), Before: usd(-8420)}}; !reflect.DeepEqual(second.Fields, want) || second.OtherFields != 0 {
		t.Errorf("got %+v and %d others", second.Fields, second.OtherFields)
	}
	if second.Open != (activity.Ref{Kind: activity.Transaction, ID: "t"}) || len(second.Later) != 0 {
		t.Errorf("got %+v", second)
	}
	details := f.change(added)
	var keys []activity.FieldKey
	for _, field := range details.Fields {
		keys = append(keys, field.Key)
	}
	if want := []activity.FieldKey{activity.FieldAmount, activity.FieldPayee, activity.FieldName, activity.FieldDay, activity.FieldCategory, activity.FieldAccount}; len(details.Later) != 1 || details.Later[0].ID != edited || !slices.Equal(keys, want[:len(keys)]) {
		t.Errorf("got %v, later %+v", keys, details.Later)
	}

	removed := remove(f, "transactions.remove", kernel.Transactions, "t")
	gone := f.change(removed)
	if gone.Change.Action != activity.Removed || gone.Fields[0] != (activity.Field{Key: activity.FieldAmount, Before: usd(-6200)}) || gone.Open != (activity.Ref{}) {
		t.Errorf("removing is %+v", gone)
	}
	if _, err := f.area.Change(t.Context(), "nothing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

// A debt that is stored the other way around reads like any other: what is spent and what is owed
// are negative.
func TestAmountsOfDebtsReadTheRightWayAround(t *testing.T) {
	f := newFixture(t)
	charge := shopping("t", "Shoes", 9000)
	charge.AccountID = "visa"
	spent := write(f, "transactions.add", kernel.Transactions, charge)
	if got := f.change(spent).Fields[0]; got.Now != usd(-9000) {
		t.Errorf("a purchase on a card is %v", got.Now)
	}
	plan := f.plan(spent)
	want := []activity.Balance{{AccountID: "visa", Account: "Visa", Now: usd(59000), After: usd(50000), Owed: true, Debt: true}}
	if !reflect.DeepEqual(plan.Balances, want) {
		t.Errorf("got %+v", plan.Balances)
	}
	refund := shopping("r", "Refund", 0)
	refund.AccountID, refund.Amount = "visa", usd(-70000)
	paid := write(f, "transactions.add", kernel.Transactions, refund)
	crossed := f.plan(paid).Balances
	if len(crossed) != 1 || !crossed[0].Debt || crossed[0].Owed || crossed[0].NowSide() != activity.SideFavor || crossed[0].AfterSide() != activity.SideOwed ||
		crossed[0].Now != usd(11000) || crossed[0].After != usd(-59000) {
		t.Errorf("crossed debt got %+v", crossed)
	}
	opened := write(f, "accounts.add", kernel.Accounts, domain.Account{ID: "loan", Name: "Loan", Class: domain.ClassLiability, Currency: "USD", OpeningBalance: usd(70000), LiabilitySign: domain.LiabilityPositiveOwed})
	if got := f.change(opened).Fields[0]; got.Key != activity.FieldOpening || got.Now != usd(-70000) {
		t.Errorf("got %+v", got)
	}
}

func TestSettingsAndSecrets(t *testing.T) {
	f := newFixture(t)
	set := func(s settings.Settings) string {
		return f.do(kernel.Command{Name: "currencies.set-rate", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error { return kernel.PutSettings(tx, s) }})
	}
	set(settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.08, "GBP": 1.3})})
	id := set(settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.17, "GBP": 1.3})})
	low, _ := money.NewRate(108, 100)
	high, _ := money.NewRate(117, 100)
	got := f.change(id)
	if got.Change.Name != "EUR" || got.Change.Kind != activity.Setting || len(got.Fields) != 1 || got.Fields[0].Key != activity.FieldExchange ||
		got.Fields[0].Now.(money.Rate).Cmp(high) != 0 || got.Fields[0].Before.(money.Rate).Cmp(low) != 0 || got.Open != (activity.Ref{}) {
		t.Errorf("a rate is %+v", got)
	}
	connect := func(token string) string {
		return f.do(kernel.Command{Name: "settings.connect", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.SetValue(tx, kernel.SettingValues, "cashflux:prefs", `{"serverToken":"`+token+`"}`)
		}})
	}
	connect("first")
	secret := connect("do-not-tell")
	if got := f.change(secret); len(got.Fields) != 0 || got.OtherFields != 1 || got.Change.State != activity.Fixed || got.Change.Name != "" {
		t.Errorf("a secret is %+v", got)
	}
	if plan := f.plan(secret); plan.Blocked != activity.Unavailable {
		t.Errorf("got %+v", plan)
	}
}

func TestSources(t *testing.T) {
	f := newFixture(t)
	through := func(kind kernel.CauseKind, needs kernel.Access, id string) string {
		receipt, err := f.Do(kernel.Through(t.Context(), kernel.Cause{Kind: kind}), kernel.Command{Name: "test", Needs: needs, Plan: func(tx *kernel.Tx) error {
			return kernel.Put(tx, kernel.Transactions, shopping(id, id, -100))
		}})
		if err != nil {
			t.Fatal(err)
		}
		return receipt.EntryID
	}
	you := activity.Person{ID: "member-owner", Name: "Priya", You: true}
	for _, tt := range []struct {
		kind   kernel.CauseKind
		needs  kernel.Access
		source activity.Source
		group  activity.SourceGroup
		by     activity.Person
	}{
		{"", kernel.EditRecords, activity.ByHand, activity.Hand, you},
		{kernel.CauseRule, kernel.EditRecords, activity.ByRule, activity.Rules, activity.Person{}},
		{kernel.CauseWorkflow, kernel.Automatic, activity.ByWorkflow, activity.Rules, activity.Person{}},
		{kernel.CauseAssistant, kernel.EditRecords, activity.ByAssistant, activity.Assistant, you},
		{kernel.CauseImport, kernel.EditRecords, activity.ByImport, activity.Import, you},
		{"", kernel.Automatic, activity.ByItself, activity.App, activity.Person{}},
	} {
		id := through(tt.kind, tt.needs, "by "+string(tt.source))
		got := f.change(id).Change
		if got.Source != tt.source || got.By != tt.by {
			t.Errorf("%q: got %q by %+v", tt.kind, got.Source, got.By)
		}
		if found := ids(f.page(activity.View{Source: tt.group})); !slices.Contains(found, id) || len(found) > 2 {
			t.Errorf("the filter %q gives %v", tt.group, found)
		}
		if mine := ids(f.page(activity.View{MemberID: "member-owner"})); slices.Contains(mine, id) != tt.by.You {
			t.Errorf("%q belongs to the member: %v", tt.kind, !tt.by.You)
		}
	}
	// The app moves the surplus of a month when it starts. Whoever opened it did not do that.
	receipt, err := f.Do(t.Context(), kernel.Command{Name: "accounts.monthly-sweep", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, shopping("sweep", "Monthly extra", -100))
	}})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.change(receipt.EntryID).Change; got.Source != activity.ByItself || got.By != (activity.Person{}) {
		t.Errorf("the monthly transfer is by %+v, %q", got.By, got.Source)
	}
	upkeep := through("", kernel.Automatic, "bill")
	if got := f.change(f.undo(upkeep)).Change; got.Source != activity.ByHand || got.By != you {
		t.Errorf("undoing upkeep is by %+v, %q", got.By, got.Source)
	}
}

func TestOpening(t *testing.T) {
	f := newFixture(t)
	opening := func(view activity.View) activity.Opening { return f.page(view).Opening }
	if got := opening(activity.View{MemberID: "member-admin"}); got != (activity.Opening{}) {
		t.Errorf("without a history: %+v", got)
	}
	write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -100))
	if got := opening(activity.View{Search: "nothing"}); got.Case != activity.OnlyYou || got.Count != 1 || got.Mine != 1 {
		t.Errorf("a filter changed it: %+v", got)
	}
	alex := activity.Person{ID: "member-admin", Name: "Alex"}
	if got := opening(activity.View{MemberID: "member-admin"}); got.Case != activity.Never || got.Person != alex {
		t.Errorf("got %+v", got)
	}
	f.Identity.Become(domain.RoleAdmin)
	if got := opening(activity.View{}); got.Case != activity.OnlyOne || got.Person.Name != "Priya" || got.Person.You {
		t.Errorf("got %+v", got)
	}
	write(f, "transactions.edit", kernel.Transactions, shopping("t", "Whole Foods", -200))
	if got := opening(activity.View{}); got.Case != activity.Mixed || got.Count != 2 || got.Mine != 1 {
		t.Errorf("got %+v", got)
	}
	f.Identity.Become(domain.RoleViewer)
	if got := opening(activity.View{}); got.Case != activity.Others || f.page(activity.View{}).CanEdit {
		t.Errorf("got %+v", got)
	}
	f.Clock.Set(f.Now().AddDate(0, 0, 3))
	if got := opening(activity.View{MemberID: "member-admin"}); got.Case != activity.Quiet || !got.LastDay.Equal(on(18)) || got.Person != alex {
		t.Errorf("got %+v", got)
	}
	if got := opening(activity.View{Record: activity.Ref{Kind: activity.Transaction, ID: "t"}}); got.Case != activity.OneRecord || got.Count != 2 || got.Record != "Whole Foods" {
		t.Errorf("got %+v", got)
	}
	if got := opening(activity.View{Record: activity.Ref{Kind: activity.Category, ID: "food"}}); got.Case != activity.Never || got.Record != "Food" {
		t.Errorf("got %+v", got)
	}
}

func TestFilters(t *testing.T) {
	f := newFixture(t)
	category := write(f, "categories.edit", kernel.Categories, domain.Category{ID: "cafe", Name: "Cafés and bars", ParentID: "food", Kind: domain.KindExpense})
	f.Clock.Set(f.Now().AddDate(0, 0, 1))
	yesterday := write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -100), shopping("u", "Zürich", -100))
	f.Clock.Set(f.Now().AddDate(0, 0, 1))
	bill := write(f, "recurring.add", kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-1000), Cadence: "monthly", NextDue: on(25)})
	for name, tt := range map[string]struct {
		view activity.View
		want []string
	}{
		"everything":                    {activity.View{}, []string{bill, yesterday, category}},
		"today":                         {activity.View{Days: 1}, []string{bill}},
		"two days":                      {activity.View{Days: 2}, []string{bill, yesterday}},
		"without accents":               {activity.View{Search: " CAFES "}, []string{category}},
		"another record of the command": {activity.View{Search: "zurich"}, []string{yesterday}},
		"bills":                         {activity.View{Group: activity.Bills}, []string{bill}},
		"categories":                    {activity.View{Group: activity.Categories}, []string{category}},
		"a category with its own":       {activity.View{Record: activity.Ref{Kind: activity.Category, ID: "food"}}, []string{category}},
		"one record":                    {activity.View{Record: activity.Ref{Kind: activity.Transaction, ID: "u"}}, []string{yesterday}},
		"an id of another kind":         {activity.View{Record: activity.Ref{Kind: activity.Budget, ID: "u"}}, nil},
		"somebody nobody knows":         {activity.View{MemberID: "nobody"}, nil},
	} {
		page := f.page(tt.view)
		if got := ids(page); !slices.Equal(got, tt.want) || page.Matching != len(tt.want) {
			t.Errorf("%s: got %v, want %v", name, got, tt.want)
		}
	}
}

// Every group finds the changes to its kinds of records and no others (#434).
func TestGroups(t *testing.T) {
	f := newFixture(t)
	want := map[activity.Group]string{
		activity.Transactions: write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -100)),
		activity.Accounts:     write(f, "accounts.add", kernel.Accounts, domain.Account{ID: "savings", Name: "Savings", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(0), OwnerID: domain.GroupOwnerID}),
		activity.Bills:        write(f, "recurring.add", kernel.Recurring, domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-1000), Cadence: "monthly", NextDue: on(25)}),
		activity.Budgets:      write(f, "budgets.add", kernel.Budgets, domain.Budget{ID: "food", Name: "Food", CategoryID: "food", Period: domain.PeriodMonthly, Limit: usd(50000), OwnerID: domain.GroupOwnerID}),
		activity.Goals:        write(f, "goals.add", kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(100000), OwnerID: domain.GroupOwnerID}),
		activity.ToDos:        write(f, "tasks.add", kernel.Tasks, domain.Task{ID: "call", Title: "Call the bank", Status: domain.StatusOpen}),
		activity.Categories:   write(f, "categories.add", kernel.Categories, domain.Category{ID: "pets", Name: "Pets", Kind: domain.KindExpense}),
		activity.Files:        write(f, "artifacts.add", kernel.Artifacts, domain.Artifact{ID: "receipt", Name: "Receipt.pdf"}),
		activity.Household:    write(f, "members.add", kernel.Members, domain.Member{ID: "sam", Name: "Sam", Role: domain.RoleViewer}),
	}
	for group, id := range want {
		if got := ids(f.page(activity.View{Group: group})); !slices.Equal(got, []string{id}) {
			t.Errorf("the group %q gives %v, want %s", group, got, id)
		}
	}
	others := []string{
		write(f, "pages.add", kernel.CustomPages, domain.CustomPage{ID: "page", Name: "Rainy days", Slug: "rainy"}),
		write(f, "events.add", kernel.Events, domain.Event{ID: "wedding", Name: "Wedding", Start: on(25)}),
	}
	slices.Reverse(others)
	if got := ids(f.page(activity.View{Group: activity.AnythingElse})); !slices.Equal(got, others) {
		t.Errorf("anything else: got %v, want %v", got, others)
	}
}

// addFile books two transactions as an import does, which writes its own notes first and the file last.
func addFile(f fixture, name string) string {
	return f.do(kernel.Command{Name: "documents.add", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return errors.Join(
			kernel.SetValue(tx, kernel.Values, "cashflux:import-format:bank", "1"),
			kernel.Put(tx, kernel.Transactions, shopping("a", "Whole Foods", -100)),
			kernel.Put(tx, kernel.Transactions, shopping("b", "Rent", -200)),
			kernel.SetValue(tx, kernel.Values, "cashflux:import:march", "{}"),
			kernel.Put(tx, kernel.Documents, domain.Document{ID: "march", Filename: name}))
	}})
}

// An import is about its file, and an undo of it too (#434).
func TestAnImportHasTheNameOfItsFile(t *testing.T) {
	f := newFixture(t)
	id := addFile(f, "March statement.csv")
	got := f.change(id)
	if got.Change.Name != "March statement.csv" || got.Change.Kind != activity.File || got.Change.Action != activity.Added || got.Change.Records != 1 {
		t.Errorf("got %+v", got.Change)
	}
	if got.Change.Source != activity.ByImport || !got.Change.By.You {
		t.Errorf("it came from %q by %+v", got.Change.Source, got.Change.By)
	}
	if found := ids(f.page(activity.View{Source: activity.Import, Search: "march"})); !slices.Equal(found, []string{id}) {
		t.Errorf("the imports are %v", found)
	}
	undone := f.change(f.undo(id)).Change
	if undone.Name != "March statement.csv" || undone.Action != activity.Undid || undone.Source != activity.ByHand || undone.Records != 1 {
		t.Errorf("undone: %+v", undone)
	}
}

// A change from another device keeps who made it and when, and stands under this household's day,
// here the evening before (#434, #594).
func TestAChangeFromAnotherDevice(t *testing.T) {
	f := newFixture(t)
	mine := write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -100))
	at := time.Date(2026, time.March, 18, 4, 30, 0, 0, time.UTC)
	kerneltest.Seed(t, f.Fixture, kernel.History, auditlog.Entry{
		ID: "phone", At: at, Command: "transactions.edit", Actor: "Alex", MemberID: "member-admin", MemberName: "Alex", Needs: string(kernel.EditRecords),
		Changes: []auditlog.RecordChange{{Table: kernel.Transactions.Table(), ID: "u", Name: "Rent"}},
	})
	got := f.change("phone").Change
	if got.Name != "Rent" || got.By != (activity.Person{ID: "member-admin", Name: "Alex"}) || got.Source != activity.ByHand || !got.At.Equal(at) || !got.Day.Equal(on(17)) {
		t.Errorf("got %+v", got)
	}
	if all := ids(f.page(activity.View{})); !slices.Equal(all, []string{mine, "phone"}) {
		t.Errorf("the list is %v", all)
	}
	if alex := ids(f.page(activity.View{MemberID: "member-admin"})); !slices.Equal(alex, []string{"phone"}) {
		t.Errorf("what Alex did is %v", alex)
	}
}

// What is counted for a day is what the list shows for it, whatever else the view asks for.
func TestLately(t *testing.T) {
	f := newFixture(t)
	f.Clock.Set(kerneltest.Now.AddDate(0, 0, -30))
	for day := range 31 {
		if day%3 == 0 {
			write(f, "transactions.edit", kernel.Transactions, shopping("t", "Whole Foods", -int64(day)-1))
			write(f, "categories.edit", kernel.Categories, domain.Category{ID: "cafe", Name: strings.Repeat("Cafe", day+1), ParentID: "food", Kind: domain.KindExpense})
		}
		if day == 27 {
			f.undo(write(f, "transactions.edit", kernel.Transactions, shopping("t", "Rent", -5000)))
		}
		if day < 30 {
			f.Clock.Set(f.Now().AddDate(0, 0, 1))
		}
	}
	f.Identity.Become(domain.RoleAdmin)
	write(f, "transactions.edit", kernel.Transactions, shopping("t", "Whole Foods", -7000))
	for name, view := range map[string]activity.View{
		"everything": {}, "categories": {Group: activity.Categories}, "words": {Search: "foods"}, "a member": {MemberID: "member-owner"},
		"by hand": {Source: activity.Hand}, "nobody": {MemberID: "nobody"}, "one record": {Record: activity.Ref{Kind: activity.Transaction, ID: "t"}},
	} {
		page := f.page(view)
		if len(page.Lately) != 28 || !page.Lately[27].Day.Equal(on(18)) || !page.Lately[0].Day.Equal(on(18).AddDate(0, 0, -27)) {
			t.Fatalf("%s: the days are %+v", name, page.Lately)
		}
		view.Days, view.Limit = 2, 1
		if again := f.page(view); !slices.Equal(again.Lately, page.Lately) {
			t.Errorf("%s: a shorter list changes the counts", name)
		}
		view.Days, view.Limit = 0, 0
		for _, day := range page.Lately {
			view.Day = day.Day
			got, mine := f.page(view), 0
			for _, shown := range got.Days {
				for _, change := range shown.Changes {
					if !change.Day.Equal(day.Day) {
						t.Errorf("%s: %s shows a change of %s", name, day.Day, change.Day)
					}
					if change.By.You {
						mine++
					}
				}
			}
			if len(ids(got)) != day.Count || got.Matching != day.Count || mine != day.Mine {
				t.Errorf("%s: %s counts %d, %d mine, and shows %d, %d mine", name, day.Day, day.Count, day.Mine, len(ids(got)), mine)
			}
		}
	}
	today := f.page(activity.View{}).Lately[27]
	if today.Count != 3 || today.Mine != 1 {
		t.Errorf("today has %+v", today)
	}
	kerneltest.Seed(t, f.Fixture, kernel.History, auditlog.Entry{ID: "user", At: f.Now(), Actor: "user", Action: "added", EntityType: "budget", Summary: "Added a budget"})
	if today = f.page(activity.View{}).Lately[27]; today.Count != 4 || today.Mine != 0 {
		t.Errorf("with a change nobody signed, today has %+v", today)
	}
}

// The last day is never cut in half, and nothing is lost without saying so.
func TestLimit(t *testing.T) {
	f := newFixture(t)
	for day := range 3 {
		for range 3 {
			write(f, "transactions.edit", kernel.Transactions, shopping("t", "Whole Foods", -int64(len(ids(f.page(activity.View{}))))-1))
		}
		f.Clock.Set(kerneltest.Now.AddDate(0, 0, day+1))
	}
	page := f.page(activity.View{Limit: 4})
	if len(page.Days) != 2 || len(page.Days[1].Changes) != 3 || !page.HasOlder || page.Matching != 9 {
		t.Errorf("got %d days, %d matching, older %v", len(page.Days), page.Matching, page.HasOlder)
	}
	if page := f.page(activity.View{Limit: 7}); len(ids(page)) != 9 || page.HasOlder {
		t.Errorf("got %d", len(ids(page)))
	}
}

// Earlier versions recorded a text, and at first not even when.
func TestEarlierVersions(t *testing.T) {
	f := newFixture(t)
	kerneltest.Seed(t, f.Fixture, kernel.History,
		auditlog.Entry{ID: "old", At: f.Now(), Actor: "rule", Action: "updated", EntityType: "transaction", EntityID: "t", Summary: "Updated a transaction"},
		auditlog.Entry{ID: "undated", Actor: "user", Action: "added", EntityType: "data", Summary: "Added a budget"})
	page := f.page(activity.View{})
	if got := ids(page); !slices.Equal(got, []string{"old", "undated"}) || !page.Days[1].Day.IsZero() {
		t.Fatalf("got %+v", page)
	}
	old := page.Days[0].Changes[0]
	if old.State != activity.EarlierVersion || old.Name != "Updated a transaction" || old.Kind != activity.Transaction || old.Source != activity.ByRule || old.Command != "" || old.Records != 1 {
		t.Errorf("got %+v", old)
	}
	if got := page.Days[1].Changes[0]; got.Kind != activity.Other || got.Action != activity.Added || !got.At.IsZero() || got.By != (activity.Person{}) {
		t.Errorf("got %+v", got)
	}
	if got := ids(f.page(activity.View{Search: "budget"})); !slices.Equal(got, []string{"undated"}) {
		t.Errorf("found %v", got)
	}
	if got := ids(f.page(activity.View{Record: activity.Ref{Kind: activity.Transaction, ID: "t"}})); !slices.Equal(got, []string{"old"}) {
		t.Errorf("found %v", got)
	}
	if plan := f.plan("old"); plan.Blocked != activity.Unavailable {
		t.Errorf("got %+v", plan)
	}
	if _, err := f.area.Undo(t.Context(), "old", f.plan("old").Stamp); code(err) != activity.ProblemBlocked || len(kerneltest.Sentences(t, err)) != 1 {
		t.Errorf("got %v", err)
	}
}

// An entry with a day and no time stands on that day wherever the household lives, and below what
// happened at a known time of it. Read as an instant, it was a day early west of UTC.
func TestDaysWithoutATime(t *testing.T) {
	for _, zone := range []*time.Location{time.FixedZone("UTC-5", -5*60*60), time.UTC, time.FixedZone("UTC+13", 13*60*60)} {
		t.Run(zone.String(), func(t *testing.T) {
			f := newFixture(t)
			at := func(day, hour int) time.Time { return time.Date(2026, time.March, day, hour, 10, 0, 0, zone) }
			f.Clock.Set(at(20, 9))
			entry := func(id string, at time.Time) auditlog.Entry {
				return auditlog.Entry{ID: id, At: at, Actor: "Priya", Action: "added", EntityType: "budget", Summary: id}
			}
			kerneltest.Seed(t, f.Fixture, kernel.History, entry("day", on(18)), entry("late", at(18, 23)), entry("early", at(18, 1)), entry("before", at(17, 23)), entry("next", at(19, 1)))
			page := f.page(activity.View{})
			if got := ids(page); !slices.Equal(got, []string{"next", "late", "early", "day", "before"}) || len(page.Days) != 3 {
				t.Fatalf("got %v on %d days", got, len(page.Days))
			}
			if got := page.Days[1]; !got.Day.Equal(on(18)) || !got.Changes[2].At.IsZero() || !got.Changes[2].Day.Equal(on(18)) || got.Changes[0].At.Hour() != 23 {
				t.Errorf("got %+v", got)
			}
			if got := ids(f.page(activity.View{Days: 2})); !slices.Equal(got, []string{"next"}) {
				t.Errorf("the last two days have %v", got)
			}
		})
	}
}

// Earlier versions wrote the name of a member, or a word that says nothing about who it was.
func TestWhoMadeAnEarlierChange(t *testing.T) {
	f := newFixture(t)
	kerneltest.Seed(t, f.Fixture, kernel.Members, domain.Member{ID: "sam-1", Name: "Sam"}, domain.Member{ID: "sam-2", Name: "Sam"})
	for actor, want := range map[string]activity.Person{
		"priya": {ID: "member-owner", Name: "Priya", You: true}, "member-admin": {ID: "member-admin", Name: "Alex"},
		"Robin": {Name: "Robin"}, "Sam": {Name: "Sam"}, "user": {}, "": {}, "assistant": {},
	} {
		kerneltest.Seed(t, f.Fixture, kernel.History, auditlog.Entry{ID: "by " + actor, At: f.Now(), Actor: actor, Action: "added", EntityType: "budget", Summary: "Added a budget"})
		if got := f.change("by " + actor).Change.By; got != want {
			t.Errorf("%q: got %+v, want %+v", actor, got, want)
		}
	}
}

// The opening says how many changes were the reader's only when that is known.
func TestOpeningOfUnsignedChanges(t *testing.T) {
	f := newFixture(t)
	write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -100))
	kerneltest.Seed(t, f.Fixture, kernel.History, auditlog.Entry{ID: "rule", At: f.Now(), Actor: "rule", Action: "added", EntityType: "budget", Summary: "Added a budget"})
	if got := f.page(activity.View{}).Opening; got.Case != activity.Mixed || got.Mine != 1 {
		t.Errorf("a rule is nobody's: %+v", got)
	}
	kerneltest.Seed(t, f.Fixture, kernel.History, auditlog.Entry{ID: "user", At: f.Now(), Actor: "user", Action: "added", EntityType: "budget", Summary: "Added a budget"})
	if got := f.page(activity.View{}).Opening; got.Case != activity.Unsigned || got.Count != 3 || got.Mine != 0 {
		t.Errorf("got %+v", got)
	}
}

func code(err error) string {
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid) {
		return invalid.Problems[0].Code
	}
	return ""
}

func TestPlanTakesLaterChangesAlong(t *testing.T) {
	f := newFixture(t)
	added := write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -8420))
	edited := write(f, "transactions.edit", kernel.Transactions, shopping("t", "Whole Foods", -6200))
	unrelated := write(f, "transactions.add", kernel.Transactions, shopping("u", "Bakery", -500))

	plan := f.plan(edited)
	if want := []activity.Field{{Key: activity.FieldAmount, Now: usd(-6200), Before: usd(-8420)}}; plan.Effect != activity.Changed || plan.Records != 1 || len(plan.Also) != 0 || !reflect.DeepEqual(plan.Fields, want) || plan.PutsBack {
		t.Errorf("undoing an edit is %+v", plan)
	}
	if want := []activity.Balance{{AccountID: "checking", Account: "Everyday checking", Now: usd(93300), After: usd(91080)}}; !reflect.DeepEqual(plan.Balances, want) {
		t.Errorf("got %+v", plan.Balances)
	}
	plan = f.plan(added)
	if plan.Effect != activity.Removed || plan.Records != 1 || len(plan.Also) != 1 || plan.Also[0].ID != edited || plan.Fields[0] != (activity.Field{Key: activity.FieldAmount, Now: usd(-6200)}) {
		t.Errorf("undoing what was added is %+v", plan)
	}
	undo := f.undo(added)
	if _, ok := get(f, kernel.Transactions, "t"); ok {
		t.Error("the transaction is still there")
	}
	if _, ok := get(f, kernel.Transactions, "u"); !ok || f.change(unrelated).Change.State != activity.Possible {
		t.Error("undoing took another change back")
	}
	reversal := f.change(undo)
	if reversal.Change.Action != activity.Undid || reversal.Change.State != activity.Reversal || reversal.Change.Name != "Whole Foods" || reversal.Reversed != added || reversal.Open != (activity.Ref{}) {
		t.Errorf("the undo is %+v", reversal)
	}
	if plan := f.plan(undo); plan.Blocked != activity.Unavailable {
		t.Errorf("got %+v", plan)
	}
	for _, id := range []string{added, edited} {
		if got := f.change(id).Change; got.State != activity.Undone || got.Undone == nil || !got.Undone.By.You || !got.Undone.Day.Equal(on(18)) {
			t.Errorf("got %+v", got)
		}
	}
	back := f.plan(added)
	if !back.PutsBack || back.Effect != activity.Added || len(back.Also) != 1 || back.Also[0].ID != edited || back.Fields[0] != (activity.Field{Key: activity.FieldAmount, Before: usd(-6200)}) {
		t.Errorf("putting back is %+v", back)
	}
	put := f.undo(added)
	if got, ok := get(f, kernel.Transactions, "t"); !ok || got.Amount != usd(-6200) {
		t.Errorf("got %+v", got)
	}
	if got := f.change(put).Change; got.Action != activity.PutBack || got.State != activity.Reversal {
		t.Errorf("got %+v", got)
	}
	if got := f.change(added).Change; got.State != activity.Possible {
		t.Errorf("after putting back it is %q", got.State)
	}
	if plan := f.plan(added); plan.PutsBack || plan.Effect != activity.Removed || len(plan.Also) != 1 || plan.Also[0].ID != edited {
		t.Errorf("undoing again is %+v", plan)
	}
	// What was put back together stands together.
	if plan := f.plan(edited); plan.Effect != activity.Removed || len(plan.Also) != 1 || plan.Also[0].ID != added {
		t.Errorf("undoing the edit again is %+v", plan)
	}
}

// What a person confirmed is what happens, or nothing does.
func TestStamp(t *testing.T) {
	f := newFixture(t)
	added := write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -8420))
	stamp := f.plan(added).Stamp
	write(f, "transactions.edit", kernel.Transactions, shopping("t", "Whole Foods", -6200))
	if _, err := f.area.Undo(t.Context(), added, stamp); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("got %v", err)
	}
	if _, ok := get(f, kernel.Transactions, "t"); !ok {
		t.Error("something was undone")
	}
	if _, err := f.area.Undo(t.Context(), "nothing", stamp); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	if _, err := f.area.Plan(t.Context(), "nothing"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestRoles(t *testing.T) {
	f := newFixture(t)
	id := write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -8420))
	stamp := f.plan(id).Stamp
	f.Identity.Become(domain.RoleViewer)
	if got := f.change(id).Change.State; got != activity.NotAllowed {
		t.Errorf("got %q", got)
	}
	if plan := f.plan(id); plan.Blocked != activity.Unavailable {
		t.Errorf("got %+v", plan)
	}
	if _, err := f.area.Undo(t.Context(), id, stamp); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("got %v", err)
	}
}

func TestStates(t *testing.T) {
	f := newFixture(t)
	final := f.do(kernel.Command{Name: "backup.restore", Needs: kernel.EditRecords, Final: "test.final", Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, shopping("final", "Final", -1))
	}})
	kept := write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -8420))
	undone := write(f, "transactions.add", kernel.Transactions, shopping("u", "Bakery", -100))
	f.undo(undone)
	if got := f.change(final).Change; got.State != activity.Fixed || got.Final != "test.final" {
		t.Errorf("got %q, %q", got.State, got.Final)
	}
	f.Clock.Set(f.Now().AddDate(0, 0, 91))
	if got := f.change(kept).Change.State; got != activity.TooOld {
		t.Errorf("got %q", got)
	}
	if got := f.change(undone).Change.State; got != activity.UndoneForGood {
		t.Errorf("got %q", got)
	}
}

func TestWhatStandsInTheWay(t *testing.T) {
	f := newFixture(t)
	category := write(f, "categories.add", kernel.Categories, domain.Category{ID: "gifts", Name: "Gifts", Kind: domain.KindExpense})
	present := shopping("t", "Flowers", -100)
	present.CategoryID = "gifts"
	kerneltest.Seed(t, f.Fixture, kernel.Transactions, present) // as an earlier version did
	if plan := f.plan(category); plan.Blocked != activity.InUse || plan.BlockedBy != "Flowers" {
		t.Errorf("got %q by %q", plan.Blocked, plan.BlockedBy)
	}
	edited := write(f, "categories.edit", kernel.Categories, domain.Category{ID: "cafe", Name: "Bars", ParentID: "food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f.Fixture, kernel.Categories, domain.Category{ID: "cafe", Name: "Pubs", ParentID: "food", Kind: domain.KindExpense})
	if plan := f.plan(edited); plan.Blocked != activity.ChangedSince || plan.BlockedBy != "Pubs" && plan.BlockedBy != "Bars" {
		t.Errorf("got %q by %q", plan.Blocked, plan.BlockedBy)
	}
	if _, err := f.area.Undo(t.Context(), edited, f.plan(edited).Stamp); code(err) != activity.ProblemBlocked || len(kerneltest.Sentences(t, err)) != 1 {
		t.Errorf("got %v", err)
	}
	// A later change that is final stands in the way of the one before it.
	first := write(f, "transactions.add", kernel.Transactions, shopping("v", "Hotel", -100))
	f.do(kernel.Command{Name: "test.final", Needs: kernel.EditRecords, Final: "test.final", Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, shopping("v", "Hotel Astoria", -100))
	}})
	if plan := f.plan(first); plan.Blocked != activity.ChangedSince || plan.BlockedBy != "Hotel Astoria" {
		t.Errorf("got %q by %q", plan.Blocked, plan.BlockedBy)
	}
	// A Whole entry blocks an earlier change with ChangedSince (not InUse) and reports its record count.
	earlier := write(f, "transactions.add", kernel.Transactions, shopping("w", "Corner Shop", -500))
	kerneltest.Seed(t, f.Fixture, kernel.History, auditlog.Entry{
		ID: "whole-1", At: f.Now().Add(time.Minute), Actor: "user", Action: "deleted",
		Command: "setup.startOwn", Needs: "records", Whole: true, Records: 42, Dropped: true,
	})
	if got := f.change("whole-1").Change; got.State != activity.Fixed || got.Records != 42 || got.Name != "" {
		t.Errorf("whole entry in activity = %+v", got)
	}
	if plan := f.plan(earlier); plan.Blocked != activity.ChangedSince {
		t.Errorf("plan blocked by whole = %q, want %q", plan.Blocked, activity.ChangedSince)
	}
}

func TestBalanceTypedInSince(t *testing.T) {
	f := newFixture(t)
	id := write(f, "transactions.add", kernel.Transactions, shopping("t", "Whole Foods", -8420))
	f.Clock.Set(f.Now().AddDate(0, 0, 2))
	account, _ := get(f, kernel.Accounts, "checking")
	account.BalanceAsOf = f.Now()
	write(f, "accounts.edit", kernel.Accounts, account)
	plan := f.plan(id)
	if len(plan.Also) != 0 || len(plan.Balances) != 1 || !plan.Balances[0].TypedIn.Equal(on(20)) {
		t.Errorf("got %+v", plan)
	}
}

// The page tells which matches the reactions of an Undo open again. This one opens what no longer adds up, as the
// one of accounts does, which internal/kernel/apphost tests with this page (undo_statements_test.go). The day of a
// statement is a date on paper, and is not moved by a time zone.
func TestStatementsAreMatchedAgain(t *testing.T) {
	reopen := kernel.Hook{Name: "test.reopen", Tables: []string{kernel.Transactions.Table()}, Mends: true, Run: func(tx *kernel.Tx) error {
		account, _, err := kernel.Get(tx, kernel.Accounts, "checking")
		if err != nil {
			return err
		}
		rows, err := kernel.List(tx, kernel.Transactions)
		if err != nil {
			return err
		}
		account.Reconciliations = slices.DeleteFunc(slices.Clone(account.Reconciliations), func(match domain.Reconciliation) bool {
			return !reconcile.Holds(account, rows, match)
		})
		return kernel.Put(tx, kernel.Accounts, account)
	}}
	f := newFixture(t, func(c *kernel.Config) { c.Reactions = []kernel.Hook{reopen} })
	matched := shopping("t", "Whole Foods", -8420)
	matched.Cleared, matched.ClearedAt = true, f.Now()
	id := write(f, "transactions.add", kernel.Transactions, matched)
	account, _ := get(f, kernel.Accounts, "checking")
	account.Reconciliations = []domain.Reconciliation{{At: f.Now(), StatementDate: on(18), StatementBalance: usd(91580)}}
	write(f, "accounts.reconcile", kernel.Accounts, account)
	plan := f.plan(id)
	want := []activity.Statement{{AccountID: "checking", Account: "Everyday checking", Day: on(18)}}
	if !reflect.DeepEqual(plan.Reopens, want) || plan.Blocked != activity.NotBlocked {
		t.Errorf("got %+v, %q", plan.Reopens, plan.Blocked)
	}
	other := write(f, "transactions.add", kernel.Transactions, shopping("u", "Bakery", -100))
	if plan := f.plan(other); len(plan.Reopens) != 0 {
		t.Errorf("an entry that is not ticked reopens %+v", plan.Reopens)
	}
}

func TestManyRecords(t *testing.T) {
	f := newFixture(t)
	var all []domain.Transaction
	for i := range 25 {
		all = append(all, shopping(string(rune('a'+i)), "Shop "+string(rune('A'+i)), -100))
	}
	got := f.change(write(f, "transactions.import", kernel.Transactions, all...))
	if got.Change.Records != 25 || len(got.Records) != 20 || got.MoreRecords != 4 || got.Records[0].Name != "Shop B" || got.Records[0].Fields[0].Now != usd(-100) {
		t.Errorf("got %d records, %d listed, %d more", got.Change.Records, len(got.Records), got.MoreRecords)
	}
}

// Every kind of record tells its details, with names instead of ids.
func TestDetailsOfEveryKind(t *testing.T) {
	f := newFixture(t)
	keysOf := func(fields []activity.Field) map[activity.FieldKey]any {
		out := make(map[activity.FieldKey]any)
		for _, field := range fields {
			out[field.Key] = field.Now
		}
		return out
	}
	apr := 4.5
	percent, _ := money.Percent(apr)
	low := domain.Task{ID: "todo", Title: "Call the bank", Status: domain.StatusOpen, Due: on(20), Priority: domain.PriorityHigh, MemberID: "member-admin"}
	finished := low
	finished.Status, finished.DoneAt = domain.StatusDone, f.Now()
	write(f, "todo.add", kernel.Tasks, low)
	split := shopping("split", "Market", -300)
	split.CategoryID, split.Tags = "", []string{"food", "fun"}
	split.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: usd(-100)}, {CategoryID: "cafe", Amount: usd(-200)}}
	for name, tt := range map[string]struct {
		id   string
		kind activity.Kind
		want map[activity.FieldKey]any
	}{
		"account": {write(f, "x", kernel.Accounts, domain.Account{ID: "new", Name: "Savings", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(500), InterestRateAPR: &apr, OwnerID: "member-admin", CreditLimit: usd(0)}),
			activity.Account, map[activity.FieldKey]any{activity.FieldOpening: usd(500), activity.FieldName: "Savings", activity.FieldRate: percent, activity.FieldCurrency: "USD", activity.FieldMember: "Alex"}},
		"goal": {write(f, "x", kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", CurrentAmount: usd(100), TargetAmount: usd(900), TargetDate: on(30), DoneAt: f.Now(), OwnerID: domain.GroupOwnerID}),
			activity.Goal, map[activity.FieldKey]any{activity.FieldAmount: usd(100), activity.FieldTarget: usd(900), activity.FieldName: "Trip", activity.FieldTargetDay: on(30), activity.FieldDone: true}},
		"task": {write(f, "todo.finish", kernel.Tasks, finished), activity.ToDo, map[activity.FieldKey]any{activity.FieldDone: true}},
		"split": {write(f, "x", kernel.Transactions, split), activity.Transaction, map[activity.FieldKey]any{activity.FieldAmount: usd(-300), activity.FieldPayee: "Market", activity.FieldName: "Market",
			activity.FieldDay: on(18), activity.FieldAccount: "Everyday checking", activity.FieldSplit: 2, activity.FieldTags: "food, fun"}},
	} {
		got := f.change(tt.id)
		if keys := keysOf(got.Fields); got.Change.Kind != tt.kind || len(keys) != len(tt.want) {
			t.Errorf("%s: got %q, %v", name, got.Change.Kind, keys)
		} else {
			for key, want := range tt.want {
				if rate, ok := want.(money.Rate); ok && rate.Cmp(keys[key].(money.Rate)) == 0 {
					continue
				}
				if day, ok := want.(time.Time); ok && day.Equal(keys[key].(time.Time)) {
					continue
				}
				if !reflect.DeepEqual(keys[key], want) {
					t.Errorf("%s: %s is %v, not %v", name, key, keys[key], want)
				}
			}
		}
	}
}

// The purchase of a card that is gone reads as it did.
func TestAccountsThatAreGone(t *testing.T) {
	f := newFixture(t)
	charge := shopping("t", "Shoes", 9000)
	charge.AccountID = "visa"
	spent := write(f, "transactions.add", kernel.Transactions, charge)
	remove(f, "transactions.remove", kernel.Transactions, "t")
	gone := remove(f, "accounts.remove", kernel.Accounts, "visa")
	got := f.change(spent)
	if got.Fields[0].Now != usd(-9000) || got.Fields[len(got.Fields)-1] != (activity.Field{Key: activity.FieldAccount, Now: "Visa"}) {
		t.Errorf("got %+v", got.Fields)
	}
	// Bringing the account back changes no balance: it had none.
	if plan := f.plan(gone); plan.Effect != activity.Added || len(plan.Balances) != 0 || plan.Blocked != activity.NotBlocked {
		t.Errorf("got %+v", plan)
	}
}

// Undoing never leaves books that do not add up: here a transfer would lose one of its sides. When that side stood
// alone before the change, and nothing touched it since, it may do so again.
func TestBooks(t *testing.T) {
	from := domain.Transaction{ID: "from", AccountID: "checking", TransferAccountID: "savings", Amount: usd(-1000), Date: on(18), Desc: "Set aside"}
	to := domain.Transaction{ID: "to", AccountID: "savings", TransferAccountID: "checking", Amount: usd(1000), Date: on(18), Desc: "Set aside"}
	household := func() fixture {
		f := newFixture(t)
		kerneltest.Seed(t, f.Fixture, kernel.Accounts, domain.Account{ID: "savings", Name: "Savings", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(0), OwnerID: domain.GroupOwnerID})
		return f
	}
	refused := func(f fixture, id string) {
		t.Helper()
		plan := f.plan(id)
		if plan.Blocked != activity.BreaksRule || plan.Broken.Code != activity.RuleBooks+string(integrity.CheckTransferOrphan) || !slices.Equal(plan.Broken.Args, []any{"Set aside"}) {
			t.Errorf("got %q, %+v", plan.Blocked, plan.Broken)
		}
		if _, err := f.area.Undo(t.Context(), id, plan.Stamp); code(err) != plan.Broken.Code {
			t.Errorf("undoing it gives %v", err)
		}
	}
	f := household()
	first := write(f, "transactions.add", kernel.Transactions, from)
	write(f, "transactions.add", kernel.Transactions, to)
	refused(f, first)

	f = household()
	kerneltest.Seed(t, f.Fixture, kernel.Transactions, to)
	second := write(f, "transactions.add", kernel.Transactions, from)
	if plan := f.plan(second); plan.Blocked != activity.NotBlocked {
		t.Errorf("got %q, %+v", plan.Blocked, plan.Broken)
	}
	to.Desc = "For the holidays"
	write(f, "transactions.edit", kernel.Transactions, to)
	if plan := f.plan(second); plan.Blocked != activity.BreaksRule {
		t.Errorf("somebody has worked on the other side since, and still %q", plan.Blocked)
	}
}

// Named values are kept without a kind of their own. What they begin with tells it.
func TestNamedValues(t *testing.T) {
	f := newFixture(t)
	for key, want := range map[string]activity.Kind{
		"recurring-occurrence:rent|2026-03-25": activity.Bill, "cashflux:budgets:rollover": activity.Budget, "cashflux:something": activity.Setting,
	} {
		id := f.do(kernel.Command{Name: "test", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error { return kernel.SetValue(tx, kernel.Values, key, `"x"`) }})
		if got := f.change(id); got.Change.Kind != want || got.Open != (activity.Ref{}) {
			t.Errorf("%s: got %q, open %+v", key, got.Change.Kind, got.Open)
		}
	}
	// A setting that a command wrote on the way is not what the change is about.
	id := f.do(kernel.Command{Name: "test", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.SetValue(tx, kernel.Values, "cashflux:something", `"y"`); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.CustomPages, domain.CustomPage{ID: "page", Name: "My page"})
	}})
	got := f.change(id)
	if got.Change.Kind != activity.CustomPage || got.Change.Name != "My page" || got.Change.Records != 1 || len(got.Records) != 1 || got.Records[0].Kind != activity.Setting {
		t.Errorf("got %+v", got)
	}
	if found := ids(f.page(activity.View{Group: activity.AnythingElse})); !slices.Equal(found, []string{id}) {
		t.Errorf("found %v", found)
	}
}

// Whoever made an earlier entry was written where a member's name goes.
func TestEarlierSources(t *testing.T) {
	f := newFixture(t)
	want := map[string]activity.Source{"Rule": activity.ByRule, "import": activity.ByImport, "assistant": activity.ByAssistant, "system": activity.ByItself, "user": activity.ByHand}
	for actor := range want {
		kerneltest.Seed(t, f.Fixture, kernel.History, auditlog.Entry{ID: actor, At: f.Now(), Actor: actor, Action: "deleted", EntityType: "budget", Summary: "Deleted a budget"})
	}
	for actor, source := range want {
		if got := f.change(actor).Change; got.Source != source || got.Action != activity.Removed || got.Kind != activity.Budget {
			t.Errorf("%s: got %+v", actor, got)
		}
	}
}

// A balance nobody can work out is named, and never shown as an amount.
func TestBalancesThatAreUnknown(t *testing.T) {
	f := newFixture(t)
	f.Broken("a sum that is larger than any number", integrity.CheckBalance)
	kerneltest.Seed(t, f.Fixture, kernel.Accounts, domain.Account{ID: "old", Name: "Attic", Class: domain.ClassAsset, Currency: "USD", OpeningBalance: usd(0), Archived: true, OwnerID: domain.GroupOwnerID})
	kerneltest.Seed(t, f.Fixture, kernel.Transactions, shopping("huge", "Hotel", math.MaxInt64))
	attic := shopping("a", "Box", -100)
	attic.AccountID = "old"
	plan := f.plan(write(f, "test", kernel.Transactions, attic, shopping("t", "Whole Foods", -100)))
	if !slices.Equal(plan.Unknown, []string{"Everyday checking"}) || len(plan.Balances) != 1 || plan.Balances[0].Account != "Attic" {
		t.Errorf("got %+v, unknown %v", plan.Balances, plan.Unknown)
	}
}

// What an undo was about may be gone from the history before the undo is.
func TestAnUndoOfSomethingForgotten(t *testing.T) {
	f := newFixture(t)
	kerneltest.Seed(t, f.Fixture, kernel.History, auditlog.Entry{ID: "undo", At: f.Now(), Action: auditlog.ActionUndone, Command: "transactions.add", Undoes: []string{"gone"}})
	got := f.change("undo")
	if got.Change.Action != activity.Undid || got.Change.State != activity.Reversal || got.Reversed != "" {
		t.Errorf("got %+v", got)
	}
}
