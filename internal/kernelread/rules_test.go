// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
)

// Everything the rules depend on arrives: a limit in the household's currency, the names it chose,
// and its accounts, members and categories.
func TestRulesDecideWithTheWholeHousehold(t *testing.T) {
	f := seeded(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "wallet", Name: "Wallet", Currency: "EUR"}, domain.Account{ID: "card", Name: "Card", Currency: "USD"})
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"})
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense})
	kerneltest.Seed(t, f, kernel.PayeeAliases, domain.PayeeAlias{ID: "n", RawPayee: "TX 0091", Display: "Bean"})
	kerneltest.Seed(t, f, kernel.Rules,
		rules.Rule{ID: "name", Match: "Bean", SetCategoryID: "food", SetMemberID: "ana", SetBillAccountID: "card"},
		rules.Rule{ID: "big", SetTags: []string{"big"}, Conditions: []rules.RuleCondition{{Field: rules.ConditionFieldAmount, Op: rules.ConditionOpGt, Value: "500"}}})
	h := read(t, f, kernelread.Rules)
	entry := domain.Transaction{ID: "new", AccountID: "wallet", Payee: "TX 0091", Amount: money.New(-600, "EUR")}
	got, _ := ruleapply.New(h).File(entry)
	if got.CategoryID != "food" || got.PrimaryOwner() != "ana" || got.BillAccountID != "card" || len(got.Tags) != 1 {
		t.Errorf("got %+v", got)
	}
	entry.Amount.Currency = "USD"
	if got, _ := ruleapply.New(h).File(entry); len(got.Tags) != 0 {
		t.Error("a limit in euros fitted dollars")
	}
	for _, table := range []string{"rules", "categories", "accounts", "members", "payeealiases"} {
		f := kerneltest.New(t)
		f.Store.Write(t, table, "broken", 7)
		if _, err := kernel.Query(t.Context(), f.Kernel, kernelread.Rules); err == nil {
			t.Errorf("a damaged record in %s was hidden", table)
		}
		mend(t, f, table)
	}
}

// mend takes a damaged record away again, because the books of the household are read after the test.
func mend(t *testing.T, f *kerneltest.Fixture, table string) {
	t.Helper()
	version, _ := f.Store.Version(t.Context())
	if _, err := f.Store.Commit(t.Context(), version, []kernel.Change{{Table: table, ID: "broken"}}); err != nil {
		t.Fatal(err)
	}
}
