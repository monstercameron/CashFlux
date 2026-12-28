// SPDX-License-Identifier: MIT

package apphost_test

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// stored are all records but those of imports, by table, as they are written.
func (e *c52Env) stored() map[string]any {
	e.t.Helper()
	all, err := e.app.Store().Snapshot()
	if err != nil {
		e.t.Fatal(err)
	}
	all.AuditEntries, all.Documents = nil, nil
	raw, err := json.Marshal(all)
	if err != nil {
		e.t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		e.t.Fatal(err)
	}
	forgetImports(out)
	for name, table := range out {
		if rows, ok := table.(map[string]any); table == nil || ok && len(rows) == 0 {
			delete(out, name)
		}
	}
	return out
}

// forgetImports takes the values with the history of imports out, wherever they are.
func forgetImports(in any) {
	switch v := in.(type) {
	case map[string]any:
		for name, value := range v {
			if strings.HasPrefix(name, "cashflux:import") || strings.HasPrefix(name, "cashflux:gone:") {
				delete(v, name)
				continue
			}
			forgetImports(value)
		}
	case []any:
		for _, value := range v {
			forgetImports(value)
		}
	}
}

func (e *c52Env) pay(id string, day int, minor int64, category string) {
	e.t.Helper()
	d := transactions.Draft{ID: id, AccountID: "a", Day: sept(day), Payee: "Store", CategoryID: category, ComesIn: minor > 0}
	amount := money.New(max(minor, -minor), "USD")
	d.Amount = &amount
	e.done(e.host.Transactions.Add(e.ctx, d))
}

func (e *c52Env) refOf(id string) transactions.Ref {
	e.t.Helper()
	refs, err := e.host.Transactions.Refs(e.ctx, []string{id})
	if err != nil || len(refs) != 1 {
		e.t.Fatalf("%s: %v", id, err)
	}
	return refs[0]
}

func (e *c52Env) write(plan func(tx *kernel.Tx) error) {
	e.t.Helper()
	e.done(e.host.Kernel.Do(e.ctx, kernel.Command{Name: "test.write", Needs: kernel.EditRecords, Plan: plan}))
}

// join adds a file for Savings whose first line is the other side of this payment.
func (e *c52Env) join(id, line, transactionID string) {
	e.t.Helper()
	if _, err := e.host.Documents.Read(e.ctx, id, documents.File{Name: id, AccountID: "sav", Data: []byte("Date,Description,Amount\n" + line + "\n2026-09-25,FEE,-1.25\n")}); err != nil {
		e.t.Fatal(err)
	}
	r, err := e.host.Documents.Review(e.ctx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, q := range r.Questions {
		if q.Open {
			e.done(e.host.Documents.Answer(e.ctx, id, q.Kind, documents.SignMinus))
		}
	}
	at := slices.IndexFunc(r.Lines.Need, func(l documents.Line) bool { return l.Doubt == documents.DoubtTransfer })
	if at < 0 {
		e.t.Fatalf("%s: no line asks about a transfer: %+v", id, r.Lines)
	}
	e.done(e.host.Documents.Decide(e.ctx, id, documents.Decision{Kind: documents.Transfer, TransactionID: transactionID}, r.Lines.Need[at].ID))
	e.addFile(id)
	for _, t := range e.app.Transactions() {
		if t.ID == transactionID && !t.IsTransfer() {
			e.t.Fatalf("%s is no transfer", transactionID)
		}
	}
}

func (e *c52Env) takeBack(id string) kernel.Receipt {
	e.t.Helper()
	r, err := e.host.Documents.TakeBack(e.ctx, id, documents.ChangedAsk)
	e.done(r, err)
	return r
}

func joinHome(t *testing.T) *c52Env {
	e := newC52Env(t, sept(30))
	for id, kind := range map[string]domain.AccountType{"a": domain.TypeChecking, "sav": domain.TypeSavings, "card": domain.TypeCreditCard} {
		e.done(e.host.Accounts.Add(e.ctx, accounts.Draft{ID: id, Details: accountedit.Details{Name: "Account " + id, Type: kind, Currency: "USD", OwnerID: domain.GroupOwnerID},
			Start: &accounts.Start{Amount: money.New(1000_00, "USD"), Owed: kind == domain.TypeCreditCard}}))
	}
	for id, kind := range map[string]categories.Kind{"shop": categories.Spending, "food": categories.Spending, "pay": categories.Income} {
		e.done(e.host.Categories.Add(e.ctx, categories.Draft{ID: id, Name: "Category " + id, Kind: kind}))
	}
	return e
}

// A payment that an import makes one side of a transfer has everything again when the import is taken back:
// the same records as if the file had never been there.
func TestTakingAnImportBackRestoresThePayment(t *testing.T) {
	for name, prepare := range map[string]func(e *c52Env){
		"a purchase": func(*c52Env) {},
		"a refund": func(e *c52Env) {
			e.pay("back", 9, 100_00, "pay")
			e.done(e.host.Transactions.Link(e.ctx, transactions.Link{Transaction: e.refOf("back"), Kind: transactions.LinkRefund, RecordID: "buy"}))
		},
		"two refunds": func(e *c52Env) {
			for i, id := range []string{"back1", "back2"} {
				e.pay(id, 9+i, 70_00, "pay")
				e.done(e.host.Transactions.Link(e.ctx, transactions.Link{Transaction: e.refOf(id), Kind: transactions.LinkRefund, RecordID: "buy"}))
			}
		},
		"an order of two": func(e *c52Env) {
			e.pay("buy2", 4, -20_00, "shop")
			e.done(e.host.Transactions.Group(e.ctx, "g", []transactions.Ref{e.refOf("buy"), e.refOf("buy2")}))
		},
		"an order of three": func(e *c52Env) {
			e.pay("buy0", 2, -10_00, "shop")
			e.pay("buy2", 4, -20_00, "shop")
			e.done(e.host.Transactions.Group(e.ctx, "g", []transactions.Ref{e.refOf("buy"), e.refOf("buy2"), e.refOf("buy0")}))
		},
		"a bill": func(e *c52Env) {
			e.write(func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "gym", Label: "Store", AccountID: "a", CategoryID: "shop", Amount: money.New(-100_00, "USD"),
					Cadence: domain.CadenceMonthly, NextDue: sept(3), CreatedAt: sept(1)})
			})
		},
		"a payment of a debt": func(e *c52Env) {
			e.write(func(tx *kernel.Tx) error {
				x, err := kernel.Require(tx, kernel.Transactions, "buy")
				if err != nil {
					return err
				}
				x.BillAccountID = "card"
				if err := kernel.Put(tx, kernel.Transactions, x); err != nil {
					return err
				}
				return kernel.Put(tx, kernel.DebtPayments, domain.DebtPaymentLink{ID: "paid", TransactionIDs: []string{"buy"}, DebtAccountID: "card", Currency: "USD",
					PrincipalMinor: 90_00, InterestMinor: 10_00, Method: domain.DebtPaymentStatement, Source: domain.DebtPaymentConfirmed, CreatedAt: sept(4)})
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := joinHome(t)
			e.pay("buy", 3, -100_00, "shop")
			prepare(e)
			before := e.stored()
			e.join("file", "2026-09-04,DEPOSIT,100.00", "buy")
			undone := e.takeBack("file")
			if after := e.stored(); !reflect.DeepEqual(before, after) {
				t.Errorf("the records differ:\n%s", differ(before, after))
			}
			if slices.ContainsFunc(undone.Notices, func(n kernel.Notice) bool { return n.Code == documents.NoticeUnlinked }) {
				t.Errorf("it says that something is lost: %+v", undone.Notices)
			}
		})
	}
}

// Money that comes back can be the other side of a transfer as well.
func TestTakingAnImportBackRestoresMoneyBack(t *testing.T) {
	e := joinHome(t)
	e.pay("back", 3, 100_00, "pay")
	e.write(func(tx *kernel.Tx) error {
		x, err := kernel.Require(tx, kernel.Transactions, "back")
		if err != nil {
			return err
		}
		x.MoneyBack = true
		return kernel.Put(tx, kernel.Transactions, x)
	})
	before := e.stored()
	e.join("file", "2026-09-04,WITHDRAWAL,-100.00", "back")
	e.takeBack("file")
	if after := e.stored(); !reflect.DeepEqual(before, after) {
		t.Errorf("the records differ:\n%s", differ(before, after))
	}
}

// Two payments of one order become transfers by two files, and these are taken back in either order.
func TestTakingBackTwoImportsRestoresAnOrder(t *testing.T) {
	for _, order := range [][]string{{"one", "two"}, {"two", "one"}} {
		e := joinHome(t)
		e.pay("buy0", 2, -10_00, "shop")
		e.pay("buy1", 3, -100_00, "shop")
		e.pay("buy2", 4, -20_00, "shop")
		e.done(e.host.Transactions.Group(e.ctx, "g", []transactions.Ref{e.refOf("buy0"), e.refOf("buy1"), e.refOf("buy2")}))
		before := e.stored()
		e.join("one", "2026-09-04,DEPOSIT,100.00", "buy1")
		e.join("two", "2026-09-05,DEPOSIT,20.00", "buy2")
		for _, id := range order {
			e.takeBack(id)
		}
		if after := e.stored(); !reflect.DeepEqual(before, after) {
			t.Errorf("%v: the records differ:\n%s", order, differ(before, after))
		}
	}
}

// What a person has linked anew since stays, and they are told that the old link does not come back.
func TestTakingAnImportBackLeavesNewLinks(t *testing.T) {
	e := joinHome(t)
	e.pay("buy", 3, -100_00, "shop")
	e.pay("other", 4, -100_00, "shop")
	e.pay("back", 9, 100_00, "pay")
	e.done(e.host.Transactions.Link(e.ctx, transactions.Link{Transaction: e.refOf("back"), Kind: transactions.LinkRefund, RecordID: "buy"}))
	e.join("file", "2026-09-04,DEPOSIT,100.00", "buy")
	e.done(e.host.Transactions.Link(e.ctx, transactions.Link{Transaction: e.refOf("back"), Kind: transactions.LinkRefund, RecordID: "other"}))
	r := e.takeBack("file")
	links, err := e.app.Store().ListTxnLinks()
	if err != nil || len(links) != 1 || !links[0].HasTxn("other") || !links[0].HasTxn("back") {
		t.Errorf("got %+v, %v", links, err)
	}
	if !slices.ContainsFunc(r.Notices, func(n kernel.Notice) bool { return n.Code == documents.NoticeUnlinked && n.Args[0] == 1 }) {
		t.Errorf("nobody is told: %+v", r.Notices)
	}
}

// differ names the tables that are not the same, with both contents.
func differ(before, after map[string]any) string {
	var out []string
	for name := range after {
		if _, was := before[name]; !was {
			is, _ := json.Marshal(after[name])
			out = append(out, name+" is new: "+string(is))
		}
	}
	for name := range before {
		if !reflect.DeepEqual(before[name], after[name]) {
			was, _ := json.Marshal(before[name])
			is, _ := json.Marshal(after[name])
			out = append(out, name+"\n  was "+string(was)+"\n  is  "+string(is))
		}
	}
	slices.Sort(out)
	return strings.Join(out, "\n")
}
