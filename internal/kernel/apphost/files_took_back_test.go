// SPDX-License-Identifier: MIT

package apphost_test

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

const tookBackHead = "Date,Description,Amount,Status\n"

// pending is a home whose first file has a payment of $100 on September 3 that the bank has not booked yet.
func pending(t *testing.T) (e *c52Env, payment string) {
	e = joinHome(t)
	e.now = e.now.Add(time.Minute)
	r := e.readFile("one", tookBackHead+"2026-09-03,STORE,-100.00,Pending\n")
	e.addFile("one")
	d, err := e.host.Documents.Details(e.ctx, "one")
	if err != nil || len(d.Lines.New) != 1 {
		t.Fatalf("got %+v, %+v, %v", r.Lines, d.Lines, err)
	}
	return e, d.Lines.New[0].TransactionID
}

// tookBack reads the second file, in which the bank takes the payment back, and says that it goes.
func (e *c52Env) tookBack(payment string) documents.Review {
	e.t.Helper()
	e.now = e.now.Add(time.Minute)
	r := e.readFile("two", tookBackHead+"2026-09-03,STORE,-100.00,Reverted\n2026-09-20,TAXI,-9.00,Completed\n")
	if len(r.Lines.Left) != 1 || r.TookBack != 1 || r.Lines.Left[0].TookBack.Payment.TransactionID != payment {
		e.t.Fatalf("the review does not name the payment: %+v", r.Lines.Left)
	}
	e.done(e.host.Documents.Decide(e.ctx, "two", documents.Decision{Kind: documents.TakeOut}, r.Lines.Left[0].ID))
	r, err := e.host.Documents.Review(e.ctx, "two")
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

// A payment that is taken out with an import comes back with everything it was tied to: with Undo, and when
// the import is taken back later.
func TestAPaymentThatTheBankTookBackComesBackExactly(t *testing.T) {
	for name, prepare := range map[string]func(e *c52Env, id string){
		"a purchase": func(*c52Env, string) {},
		"a refund": func(e *c52Env, id string) {
			e.pay("back", 9, 100_00, "pay")
			e.done(e.host.Transactions.Link(e.ctx, transactions.Link{Transaction: e.refOf("back"), Kind: transactions.LinkRefund, RecordID: id}))
		},
		"an order of two": func(e *c52Env, id string) {
			e.pay("buy2", 4, -20_00, "shop")
			e.done(e.host.Transactions.Group(e.ctx, "g", []transactions.Ref{e.refOf(id), e.refOf("buy2")}))
		},
		"an order of three": func(e *c52Env, id string) {
			e.pay("buy0", 2, -10_00, "shop")
			e.pay("buy2", 4, -20_00, "shop")
			e.done(e.host.Transactions.Group(e.ctx, "g", []transactions.Ref{e.refOf(id), e.refOf("buy2"), e.refOf("buy0")}))
		},
		"split": func(e *c52Env, id string) {
			e.write(func(tx *kernel.Tx) error {
				x, err := kernel.Require(tx, kernel.Transactions, id)
				if err != nil {
					return err
				}
				x.SetSplits([]domain.CategorySplit{{CategoryID: "food", Amount: money.New(-70_00, "USD")}, {CategoryID: "shop", Amount: money.New(-30_00, "USD")}})
				return kernel.Put(tx, kernel.Transactions, x)
			})
		},
		"a bill": func(e *c52Env, _ string) {
			e.write(func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "gym", Label: "Store", AccountID: "a", CategoryID: "shop", Amount: money.New(-100_00, "USD"),
					Cadence: domain.CadenceMonthly, NextDue: sept(3), CreatedAt: sept(1)})
			})
			if links, err := e.app.Store().ListTxnLinks(); err != nil || len(links) != 1 {
				e.t.Fatalf("the payment is not matched with the bill: %+v, %v", links, err)
			}
		},
		"a payment of a debt": func(e *c52Env, id string) {
			e.write(func(tx *kernel.Tx) error {
				x, err := kernel.Require(tx, kernel.Transactions, id)
				if err != nil {
					return err
				}
				x.BillAccountID = "card"
				if err := kernel.Put(tx, kernel.Transactions, x); err != nil {
					return err
				}
				return kernel.Put(tx, kernel.DebtPayments, domain.DebtPaymentLink{ID: "paid", TransactionIDs: []string{id}, DebtAccountID: "card", Currency: "USD",
					PrincipalMinor: 90_00, InterestMinor: 10_00, Method: domain.DebtPaymentStatement, Source: domain.DebtPaymentConfirmed, CreatedAt: sept(4)})
			})
		},
		"a shared cost": func(e *c52Env, id string) {
			e.addMember("ana", "Ana")
			e.addMember("ben", "Ben")
			e.done(e.host.Household.Split(e.ctx, household.CostDraft{ID: "cost", Amount: c52Money(100_00, "USD"), Currency: "USD", PayerID: "ana", SharedBy: []string{"ana", "ben"},
				How: household.Equally, Day: sept(3), What: "Store", TransactionID: id}))
		},
		"left out of regular spending": func(e *c52Env, id string) {
			e.write(func(tx *kernel.Tx) error {
				return kernel.SetValue(tx, kernel.Values, "regularSpendOverrides.v1", `{"essentialCategoryIds":["food"],"oneOffTransactionIds":["`+id+`"]}`)
			})
		},
		"one side of a transfer": func(e *c52Env, id string) {
			e.done(e.host.Transactions.MakeTransfer(e.ctx, transactions.Pairing{Transaction: e.refOf(id), NewID: "side", AccountID: "sav"}))
			if !slices.ContainsFunc(e.app.Transactions(), func(x domain.Transaction) bool { return x.AccountID == "sav" }) {
				e.t.Fatal("there is no other side")
			}
		},
		"one side of a transfer whose other side has its own file": func(e *c52Env, id string) {
			e.join("savings", "2026-09-04,DEPOSIT,100.00", id)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, id := pending(t)
			prepare(e, id)
			before, had := e.stored(), e.balance("a")
			r := e.tookBack(id)
			e.exactly("Add", func() (kernel.Receipt, error) { return e.host.Documents.Add(e.ctx, "two", r.Stamp) })
			if slices.ContainsFunc(e.app.Transactions(), func(x domain.Transaction) bool { return x.ID == id }) {
				t.Fatal("the payment is still there")
			}
			if got := e.balance("a"); got != had+100_00-9_00 || r.Sums.After.Amount != got {
				t.Errorf("the account has %d, and the review said %v; want %d", got, r.Sums.After, had+100_00-9_00)
			}
			undone := e.takeBack("two")
			if after := e.stored(); !reflect.DeepEqual(before, after) {
				t.Errorf("the records differ:\n%s", differ(before, after))
			}
			if slices.ContainsFunc(undone.Notices, func(n kernel.Notice) bool { return n.Code == documents.NoticeUnlinked }) {
				t.Errorf("it says that something is lost: %+v", undone.Notices)
			}
		})
	}
}

// A finished match with a statement counts on the payment. The review says so before anybody agrees, and the match
// opens again with a word about it, as with every other way to remove a payment.
func TestTakingOutAMatchedPaymentSaysThatTheMatchOpens(t *testing.T) {
	e, id := pending(t)
	e.write(func(tx *kernel.Tx) error {
		x, err := kernel.Require(tx, kernel.Transactions, id)
		if err != nil {
			return err
		}
		x.Cleared, x.ClearedAt = true, sept(4)
		return kernel.Put(tx, kernel.Transactions, x)
	})
	says := money.New(900_00, "USD")
	if _, err := e.host.Accounts.FinishReconciliation(e.ctx, "a", accounts.Finish{Statement: accounts.Statement{Day: sept(10), Balance: &says}}); err != nil {
		t.Fatal(err)
	}
	r := e.tookBack(id)
	if !r.Lines.Left[0].TookBack.Matched {
		t.Error("the review does not say that the payment was matched")
	}
	added, err := e.host.Documents.Add(e.ctx, "two", r.Stamp)
	e.done(added, err)
	if !slices.ContainsFunc(added.Notices, func(n kernel.Notice) bool { return n.Code == accounts.NoticeReopened }) {
		t.Errorf("nobody is told that the match is open: %+v", added.Notices)
	}
}
