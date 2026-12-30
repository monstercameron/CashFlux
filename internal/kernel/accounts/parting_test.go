// SPDX-License-Identifier: MIT

package accounts_test

import (
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/txntemplate"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

// mixed is a household in which two devices left entries in two currencies on the account spare, which is in euros by now.
func mixed(t *testing.T) (*kerneltest.Fixture, accounts.API) {
	t.Helper()
	f, api := household(t)
	f.Broken("two devices left entries in two currencies on one account", integrity.CheckCurrencyMismatch)
	spare := asset("spare", "Spare", domain.TypeChecking)
	spare.Currency, spare.OpeningBalance, spare.VarName = "EUR", money.New(400_00, "EUR"), "extra"
	kerneltest.Seed(t, f, kernel.Accounts, spare)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "euros", AccountID: "spare", Date: day(3), Amount: money.New(-5_00, "EUR"), Desc: "Bread"},
		domain.Transaction{ID: "dollars", AccountID: "spare", Date: day(4), Amount: usd(-7_00), Desc: "Milk"},
		domain.Transaction{ID: "went", AccountID: "checking", TransferAccountID: "spare", TransferGroupID: "g", Date: day(5), Amount: usd(-20_00), Desc: "Move"},
		domain.Transaction{ID: "came", AccountID: "spare", TransferAccountID: "checking", TransferGroupID: "g", Date: day(5), Amount: usd(20_00), Desc: "Move"},
		domain.Transaction{ID: "old out", AccountID: "spare", TransferAccountID: "savings", Date: day(6), Amount: usd(-3_00), Desc: "Move"},
		domain.Transaction{ID: "old in", AccountID: "savings", TransferAccountID: "spare", Date: day(6), Amount: usd(3_00), Desc: "Move"},
		domain.Transaction{ID: "yen", AccountID: "spare", Date: day(7), Amount: money.New(900, "JPY"), Desc: "Coins"},
	)
	return f, api
}

// sums adds up the entries on spare and its other halves by currency, and what the balances count of them.
func sums(t *testing.T, f *kerneltest.Fixture, api accounts.API) (entries, balances map[string]int64) {
	t.Helper()
	entries, balances = map[string]int64{}, map[string]int64{}
	for _, x := range kerneltest.All(t, f, kernel.Transactions) {
		if strings.HasPrefix(x.AccountID, "spare") {
			entries[x.Amount.Currency] += x.Amount.Amount
		}
	}
	for _, a := range kerneltest.All(t, f, kernel.Accounts) {
		if !strings.HasPrefix(a.ID, "spare") {
			continue
		}
		b, err := api.Balance(t.Context(), a.ID)
		if err != nil {
			t.Fatal(err)
		}
		balances[a.Currency] += b.Now.Amount - a.OpeningBalance.Amount
	}
	return entries, balances
}

func TestEntriesInAnotherCurrencyGetAnAccountOfTheirOwn(t *testing.T) {
	f, api := mixed(t)
	concern := func(id string) (accounts.Concern, bool) {
		all := details(t, api, id, 1).Concerns
		at := slices.IndexFunc(all, func(c accounts.Concern) bool { return c.Kind == accounts.OtherCurrency })
		if at < 0 {
			return accounts.Concern{}, false
		}
		return all[at], true
	}
	if c, ok := concern("spare"); !ok || c.Count != 4 || !slices.Equal(c.Missing, []string{"JPY", "USD"}) || c.Account != "Spare" {
		t.Fatalf("the page says %+v", c)
	}
	if !slices.ContainsFunc(page(t, api, accounts.View{}).Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.OtherCurrency }) {
		t.Error("the list says nothing")
	}
	entries, _ := sums(t, f, api)
	before := f.Store.Dump()
	receipt, err := api.SeparateCurrencies(t.Context(), "spare")
	if err != nil {
		t.Fatal(err)
	}
	on := map[string][2]string{}
	for _, x := range kerneltest.All(t, f, kernel.Transactions) {
		on[x.ID] = [2]string{x.AccountID, x.TransferAccountID}
	}
	for id, want := range map[string][2]string{
		"euros": {"spare", ""}, "dollars": {"spare-in-usd", ""}, "yen": {"spare-in-jpy", ""},
		"went": {"checking", "spare-in-usd"}, "came": {"spare-in-usd", "checking"},
		"old out": {"spare-in-usd", "savings"}, "old in": {"savings", "spare-in-usd"},
	} {
		if on[id] != want {
			t.Errorf("%s is on %v, want %v", id, on[id], want)
		}
	}
	dollars := record(t, f, kernel.Accounts, "spare-in-usd")
	if dollars.Name != "Spare (USD)" || dollars.Currency != "USD" || dollars.OpeningBalance != usd(0) || dollars.VarName != "" || dollars.Type != domain.TypeChecking {
		t.Errorf("the new account is %+v", dollars)
	}
	if kept := record(t, f, kernel.Accounts, "spare"); kept.OpeningBalance != money.New(400_00, "EUR") || kept.VarName != "extra" || kept.Name != "Spare" {
		t.Errorf("the account became %+v", kept)
	}
	// Nothing is dropped and nothing converted, and now the balances count every entry.
	after, counted := sums(t, f, api)
	if !reflect.DeepEqual(entries, after) || !reflect.DeepEqual(after, counted) {
		t.Errorf("there was %v and is %v, and the balances count %v", entries, after, counted)
	}
	for _, id := range []string{"spare", "spare-in-usd", "spare-in-jpy"} {
		if c, ok := concern(id); ok {
			t.Errorf("%s still has %+v", id, c)
		}
	}
	if again, err := api.SeparateCurrencies(t.Context(), "spare"); err != nil || again.Changed() {
		t.Errorf("a second time changed %v, %v", again.Changed(), err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("Undo does not restore everything: %v", err)
	}
}

// What the balance leaves out later goes to the account that is there already, unless somebody turned that one too.
func TestALaterEntryGoesToTheAccountThatIsThere(t *testing.T) {
	f, api := mixed(t)
	separate := func() {
		t.Helper()
		if _, err := api.SeparateCurrencies(t.Context(), "spare"); err != nil {
			t.Fatal(err)
		}
	}
	separate()
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "late", AccountID: "spare", Date: day(8), Amount: usd(-1_00)})
	separate()
	if got := record(t, f, kernel.Transactions, "late").AccountID; got != "spare-in-usd" {
		t.Errorf("it is on %s", got)
	}
	turned := record(t, f, kernel.Accounts, "spare-in-usd")
	turned.Currency, turned.OpeningBalance = "EUR", money.New(0, "EUR")
	kerneltest.Seed(t, f, kernel.Accounts, turned)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "later", AccountID: "spare", Date: day(8), Amount: usd(-1_00)})
	separate()
	if got := record(t, f, kernel.Transactions, "later").AccountID; got != "spare-in-usd-2" {
		t.Errorf("it is on %s", got)
	}
	if from, ok := accounts.PartedFrom("spare-in-usd-2"); !ok || from != "spare" {
		t.Errorf("it comes from %q", from)
	}
	if _, ok := accounts.PartedFrom("spare"); ok {
		t.Error("an ordinary account comes from another one")
	}
}

// A sync knows what the account was, and which records were made for it although they say no currency. They go along with
// what it was, and everything else stays.
func TestPartTakesWhatWasMadeForTheAccountAsItWas(t *testing.T) {
	f, api := mixed(t)
	kerneltest.Seed(t, f, kernel.Accounts, asset("savings-2", "Spare (USD)", domain.TypeSavings))
	seed := func(mark, account string) {
		kerneltest.Seed(t, f, kernel.Holdings, domain.Holding{ID: "h" + mark, AccountID: account, Name: "A fund", Shares: 1, CostBasisMinor: 9007199254740993})
		kerneltest.Seed(t, f, kernel.RealizedSales, domain.RealizedSale{ID: "s" + mark, AccountID: account, Name: "A share"})
		kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "r" + mark, AccountID: account, Label: "Rent", Amount: usd(-9_00), Cadence: domain.CadenceMonthly, NextDue: day(20)})
		kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{ID: "e" + mark, FromID: account, DestinationID: "savings", Amount: usd(1_00), Currency: "USD"})
		kerneltest.Seed(t, f, kernel.SweepRules, domain.SweepRule{ID: "w" + mark, SourceAccountID: account, DestAccountID: "savings", KeepMinor: 5_00})
		kerneltest.Seed(t, f, kernel.Workflows, workflow.Workflow{ID: "f" + mark, Actions: []workflow.Action{{Kind: workflow.ActionTransfer, TransferFromAccountID: account, TransferToAccountID: "savings", TransferAmount: 3_00}}})
		kerneltest.Seed(t, f, kernel.Rules, rules.Rule{ID: "u" + mark, SetBillAccountID: account, Conditions: []rules.RuleCondition{{Field: rules.ConditionFieldAccount, Op: rules.ConditionOpIs, Value: account}}})
	}
	kerneltest.Seed(t, f, kernel.Rules, rules.Rule{ID: "bill then", SetBillAccountID: "spare"},
		rules.Rule{ID: "asks then", Conditions: []rules.RuleCondition{{Field: rules.ConditionFieldAccount, Op: rules.ConditionOpIs, Value: "spare"}}},
		rules.Rule{ID: "other then", SetBillAccountID: "savings"})
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "bill then", AccountID: "checking", BillAccountID: "spare", Date: day(9), Amount: usd(-2_00)})
	seed(" then", "spare")
	seed(" now", "spare")
	kerneltest.Seed(t, f, kernel.DebtPayments, domain.DebtPaymentLink{ID: "l", DebtAccountID: "spare", Currency: "USD", TransactionIDs: []string{"came"}})
	kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "g", Name: "Trip", TargetAmount: usd(100_00), CurrentAmount: usd(0), Allocations: []domain.GoalAllocation{{AccountID: "spare", Amount: usd(2_00)}}})
	templates, err := txntemplate.Marshal(txntemplate.Store{Items: []domain.TxnTemplate{{ID: "a", AccountID: "spare", AmountMinor: 1}, {ID: "b", AccountID: "spare", AmountMinor: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	run := func(plan func(*kernel.Tx) error) {
		t.Helper()
		if _, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test", Needs: kernel.EditRecords, Plan: plan}); err != nil {
			t.Fatal(err)
		}
	}
	run(func(tx *kernel.Tx) error {
		if err := kernel.SetValue(tx, kernel.Values, txntemplate.Key, templates); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.SettingValues, kernelread.PreferencesKey, `{"roundUpFromAccountId":"spare","roundUpGranularityMinor":100,"of a later version":[1]}`)
	})
	was := asset("spare", "Spare", domain.TypeChecking)
	was.OpeningBalance = usd(1_000_00)
	history := []domain.BalanceSnapshot{{ID: "p", AccountID: "spare", BalanceMinor: 1_000_00, Currency: "USD", AsOf: day(1)}, {ID: "q", AccountID: "savings", AsOf: day(1)}}
	var all map[kernel.RecordRef]bool
	run(func(tx *kernel.Tx) (err error) {
		if all, err = accounts.UsesOf(tx, "spare"); err != nil {
			return err
		}
		uses := map[kernel.RecordRef]bool{}
		for ref := range all {
			uses[ref] = strings.HasSuffix(ref.ID, " then") || strings.HasSuffix(ref.ID, "/a") || ref.Table == kernel.SettingValues.Table()
		}
		return accounts.Part(tx, was, history, uses)
	})
	const into = "spare-in-usd"
	got := map[string]string{
		"h now": record(t, f, kernel.Holdings, "h now").AccountID, "h then": record(t, f, kernel.Holdings, "h then").AccountID,
		"s now": record(t, f, kernel.RealizedSales, "s now").AccountID, "s then": record(t, f, kernel.RealizedSales, "s then").AccountID,
		"r now": record(t, f, kernel.Recurring, "r now").AccountID, "r then": record(t, f, kernel.Recurring, "r then").AccountID,
		"e now": record(t, f, kernel.Earmarks, "e now").FromID, "e then": record(t, f, kernel.Earmarks, "e then").FromID,
		"w now": record(t, f, kernel.SweepRules, "w now").SourceAccountID, "w then": record(t, f, kernel.SweepRules, "w then").SourceAccountID,
		"f now": record(t, f, kernel.Workflows, "f now").Actions[0].TransferFromAccountID, "f then": record(t, f, kernel.Workflows, "f then").Actions[0].TransferFromAccountID,
		"u now": record(t, f, kernel.Rules, "u now").Conditions[0].Value, "u then": record(t, f, kernel.Rules, "u then").Conditions[0].Value,
		"bill now": record(t, f, kernel.Rules, "u now").SetBillAccountID, "bill then": record(t, f, kernel.Rules, "u then").SetBillAccountID,
	}
	for name, id := range got {
		if want := map[bool]string{true: into, false: "spare"}[strings.HasSuffix(name, " then")]; id != want {
			t.Errorf("%s is on %s, want %s", name, id, want)
		}
	}
	if rule, asks, other := record(t, f, kernel.Rules, "bill then"), record(t, f, kernel.Rules, "asks then"), record(t, f, kernel.Rules, "other then"); rule.SetBillAccountID != into ||
		asks.Conditions[0].Value != into || other.SetBillAccountID != "savings" || !all[kernel.RefOf(kernel.Transactions, "bill then")] {
		t.Errorf("the rules are %+v, %+v and %+v", rule, asks, other)
	}
	if basis := record(t, f, kernel.Holdings, "h then").CostBasisMinor; basis != 9007199254740993 {
		t.Errorf("the cost became %d", basis)
	}
	if l, g := record(t, f, kernel.DebtPayments, "l").DebtAccountID, record(t, f, kernel.Goals, "g").Allocations[0].AccountID; l != into || g != into {
		t.Errorf("the payment is on %s, and the goal has money in %s", l, g)
	}
	var kept struct {
		Items []domain.TxnTemplate `json:"items"`
	}
	value := func(space kernel.Keyspace, name string) string {
		raw, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (string, error) {
			raw, _, err := kernel.Value(r, space, name)
			return raw, err
		})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	if err := json.Unmarshal([]byte(value(kernel.Values, txntemplate.Key)), &kept); err != nil || len(kept.Items) != 2 || kept.Items[0].AccountID != into || kept.Items[1].AccountID != "spare" {
		t.Errorf("the templates are %+v, %v", kept, err)
	}
	if raw := value(kernel.SettingValues, kernelread.PreferencesKey); !strings.Contains(raw, `"roundUpFromAccountId":"spare-in-usd"`) || !strings.Contains(raw, "of a later version") {
		t.Errorf("the preferences are %s", raw)
	}
	dollars := record(t, f, kernel.Accounts, into)
	if dollars.Name != "Spare (USD 2)" || dollars.OpeningBalance != usd(1_000_00) {
		t.Errorf("the account is %q with %v", dollars.Name, dollars.OpeningBalance)
	}
	if p := record(t, f, kernel.BalanceSnapshots, "p-in-usd"); p.AccountID != into || exists(t, f, kernel.BalanceSnapshots, "q-in-usd") {
		t.Errorf("the balance history has %+v", p)
	}
	if b, err := api.Balance(t.Context(), into); err != nil || b.Now != usd(1_000_00-7_00+20_00-3_00) {
		t.Errorf("it holds %v, %v", b.Now, err)
	}
}

// Without anything to move no account appears.
func TestPartWithoutAnythingToMove(t *testing.T) {
	f, api := household(t)
	was := asset("spare", "Spare", domain.TypeChecking)
	was.Currency, was.OpeningBalance = "EUR", money.New(5, "EUR")
	receipt, err := f.Kernel.Do(context.Background(), kernel.Command{Name: "test", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return accounts.Part(tx, was, nil, nil)
	}})
	if err != nil || receipt.Changed() {
		t.Errorf("changed %v, %v", receipt.Changed(), err)
	}
	if done, err := api.SeparateCurrencies(t.Context(), "checking"); err != nil || done.Changed() {
		t.Errorf("changed %v, %v", done.Changed(), err)
	}
}

// An account that stands in several groups stays in the first one of the household's order. The groups stay.
func TestAnAccountStaysInTheFirstOfItsGroups(t *testing.T) {
	f, _ := household(t)
	kerneltest.Seed(t, f, kernel.AccountGroups,
		domain.AccountGroup{ID: "b", Name: "Later", Order: 2, AccountIDs: []string{"checking", "spare", "savings"}},
		domain.AccountGroup{ID: "a", Name: "First", Order: 1, AccountIDs: []string{"spare", "checking"}},
		domain.AccountGroup{ID: "c", Name: "Last", Order: 3, AccountIDs: []string{"spare"}},
	)
	for i, changes := range []bool{true, false} {
		receipt, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "test", Needs: kernel.EditRecords, Plan: accounts.KeepOneGroup})
		if err != nil || receipt.Changed() != changes {
			t.Errorf("time %d changed %v, %v", i+1, receipt.Changed(), err)
		}
		for id, want := range map[string][]string{"a": {"spare", "checking"}, "b": {"savings"}, "c": {}} {
			if got := record(t, f, kernel.AccountGroups, id).AccountIDs; !slices.Equal(got, want) {
				t.Errorf("group %s has %v, want %v", id, got, want)
			}
		}
	}
}

// A file that somebody changed by hand has "usd" or " EUR". An account was made for each spelling, and nobody could read
// the balance of it.
func TestAnotherSpellingIsNoOtherCurrency(t *testing.T) {
	f, api := mixed(t)
	for id, code := range map[string]string{"small": "usd", "wide": " USD ", "own": "eur"} {
		amount := money.Money{Amount: 6_00, Currency: code}
		half := money.Money{Amount: 3_00, Currency: code}
		f.Store.Write(t, "transactions", id, domain.Transaction{ID: id, AccountID: "spare", Date: day(4), Amount: amount, Desc: "By hand",
			Splits: []domain.CategorySplit{{CategoryID: "food", Amount: half}, {CategoryID: "fun", Amount: half}}})
	}
	before := f.Store.Dump()
	receipt, err := api.SeparateCurrencies(t.Context(), "spare")
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]money.Money{"spare": money.New(400_00-5_00+6_00, "EUR"), "spare-in-usd": usd(-7_00 + 20_00 - 3_00 + 6_00 + 6_00), "spare-in-jpy": money.New(900, "JPY")} {
		if b, err := api.Balance(t.Context(), id); err != nil || b.Now != want {
			t.Errorf("%s holds %v, want %v (%v)", id, b.Now, want, err)
		}
	}
	if line := record(t, f, kernel.Transactions, "small").Splits[1]; line.Amount != usd(3_00) {
		t.Errorf("a part of the payment is %v", line.Amount)
	}
	for _, a := range kerneltest.All(t, f, kernel.Accounts) {
		if from, _ := accounts.PartedFrom(a.ID); from == "spare" && a.ID != "spare-in-usd" && a.ID != "spare-in-jpy" {
			t.Errorf("there is %s in %q", a.ID, a.Currency)
		}
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("Undo does not restore everything: %v", err)
	}
}

// The new account is called like the old one with its currency behind it. A name that fills all its room left none for
// that, and the command was refused, which also ended a sync.
func TestAnAccountWithTheLongestNameIsSeparated(t *testing.T) {
	f, api := mixed(t)
	spare := record(t, f, kernel.Accounts, "spare")
	spare.Name = strings.Repeat("é", domain.LongestText)
	kerneltest.Seed(t, f, kernel.Accounts, spare)
	receipt, err := api.SeparateCurrencies(t.Context(), "spare")
	if err != nil {
		t.Fatal(err)
	}
	if name := record(t, f, kernel.Accounts, "spare-in-usd").Name; !strings.HasSuffix(name, "é (USD)") {
		t.Errorf("it is called %q", name[len(name)-20:])
	}
	if got := record(t, f, kernel.Accounts, "spare").Name; got != spare.Name {
		t.Error("the account itself has another name")
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil {
		t.Error(err)
	}
}
