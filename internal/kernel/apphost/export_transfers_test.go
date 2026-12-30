// SPDX-License-Identifier: MIT

package apphost_test

import (
	"bytes"
	"encoding/csv"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// movingHome has $108.37 that went from Checking to Savings, where €100.00 arrived, $50.00 that went to the card, and
// a purchase from each of Checking and the card.
func movingHome(t *testing.T) *c52Env {
	e := emptyMovingHome(t)
	arrived := money.New(100_00, "EUR")
	for _, moved := range []accounts.Transfer{
		{ID: "saved", FromAccountID: "a", ToAccountID: "sav", Amount: money.New(108_37, "USD"), Received: &arrived, Day: sept(10), Description: "To savings"},
		{ID: "paid", FromAccountID: "a", ToAccountID: "card", Amount: money.New(50_00, "USD"), Day: sept(12), Description: "Card payment"},
	} {
		if _, err := e.host.Accounts.Transfer(e.ctx, moved); err != nil {
			t.Fatal(err)
		}
	}
	for _, account := range []string{"a", "card"} {
		e.addTxn(transactions.Draft{ID: "tea-" + account, AccountID: account, Day: sept(14), Payee: "Tea", CategoryID: "food", Amount: c52Money(4_00, "USD")})
	}
	return e
}

func emptyMovingHome(t *testing.T) *c52Env {
	e := newC52Env(t, sept(30))
	e.addAccount("a", "Checking", domain.TypeChecking, "USD", 1000_00, "", false)
	e.addAccount("sav", "Savings", domain.TypeSavings, "EUR", 1000_00, "", false)
	e.addAccount("card", "Card", domain.TypeCreditCard, "USD", 200_00, "", true)
	e.addCategory("food", "Food", categories.Spending)
	return e
}

// exported returns the file of these transactions, or of all that a view has, and what its lines come to per account in
// hundredths.
func (e *c52Env) exported(view transactions.View, ids ...string) ([]byte, map[string]int64) {
	e.t.Helper()
	file, err := e.host.Transactions.Export(e.ctx, view, ids)
	if err != nil {
		e.t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(file.Data, []byte("\xef\xbb\xbf")))).ReadAll()
	if err != nil {
		e.t.Fatal(err)
	}
	account, amount := slices.Index(rows[0], "account_id"), slices.Index(rows[0], "amount")
	sums := map[string]int64{}
	for _, row := range rows[1:] {
		minor, err := money.ParseMinor(row[amount], 2)
		if err != nil {
			e.t.Fatal(err)
		}
		sums[row[account]] += minor
	}
	return file.Data, sums
}

// A list shows a transfer in one row. In a file the lines of each account come to what its balance changed by, so both
// sides are there: of everything, of chosen rows, and of two accounts. A file about one account has only its own lines.
func TestTheFileOfTransactionsHasBothSidesOfATransfer(t *testing.T) {
	e := movingHome(t)
	all := transactions.Time{Kind: transactions.AllDays}
	sides := func(names ...string) (ids []string) {
		for _, x := range e.app.Transactions() {
			if x.IsTransfer() && slices.Contains(names, x.AccountID) {
				ids = append(ids, x.ID)
			}
		}
		return ids
	}
	for name, c := range map[string]struct {
		view transactions.View
		ids  []string
		want map[string]int64
	}{
		"everything":        {transactions.View{Time: all}, nil, map[string]int64{"a": -162_37, "sav": 100_00, "card": 46_00}},
		"as a table":        {transactions.View{Time: all, Table: true}, nil, map[string]int64{"a": -162_37, "sav": 100_00, "card": 46_00}},
		"two accounts":      {transactions.View{Time: all, AccountIDs: []string{"a", "card"}}, nil, map[string]int64{"a": -162_37, "card": 46_00}},
		"one account":       {transactions.View{Time: all, AccountIDs: []string{"a"}}, nil, map[string]int64{"a": -162_37}},
		"chosen rows":       {transactions.View{Time: all}, sides("sav"), map[string]int64{"a": -108_37, "sav": 100_00}},
		"both sides chosen": {transactions.View{Time: all}, sides("a", "card"), map[string]int64{"a": -158_37, "sav": 100_00, "card": 50_00}},
		"chosen in one":     {transactions.View{Time: all, AccountIDs: []string{"sav"}}, sides("sav"), map[string]int64{"sav": 100_00}},
	} {
		if _, got := e.exported(c.view, c.ids...); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: the lines come to %v, want %v", name, got, c.want)
		}
	}
}

// The file with everything, added to a household with the same accounts and nothing else, gives the same balances.
func TestTheFileOfTransactionsBringsTheBalancesBack(t *testing.T) {
	from, to := movingHome(t), emptyMovingHome(t)
	data, _ := from.exported(transactions.View{Time: transactions.Time{Kind: transactions.AllDays}})
	if _, err := to.host.Documents.Read(to.ctx, "file", documents.File{Name: "transactions.csv", Data: data}); err != nil {
		t.Fatal(err)
	}
	list, err := to.host.Documents.Page(to.ctx, documents.View{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Open) != 3 {
		t.Fatalf("the file has 3 accounts and became %+v", list.Open)
	}
	for _, one := range list.Open {
		r, err := to.host.Documents.Review(to.ctx, one.ID)
		if err != nil {
			t.Fatal(err)
		}
		r = to.answered(one.ID, map[documents.QuestionKind]string{
			documents.QuestionAccount: r.Questions[0].Example, // the file calls each account by its id
			documents.QuestionSign:    documents.SignMinus,
		})
		for _, l := range r.Lines.Need {
			to.done(to.host.Documents.Decide(to.ctx, one.ID, documents.Decision{Kind: documents.Transfer, TransactionID: l.Others[0].TransactionID}, l.ID))
		}
		to.addFile(one.ID)
	}
	for _, account := range []string{"a", "sav", "card"} {
		if got, want := to.balance(account), from.balance(account); got != want {
			t.Errorf("%s holds %d, want %d", account, got, want)
		}
	}
}
