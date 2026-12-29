// SPDX-License-Identifier: MIT

package transactions_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

func offered(t testing.TB, api transactions.API, id, search string) map[transactions.LinkKind][]string {
	t.Helper()
	groups, err := api.LinkOffer(t.Context(), id, search)
	if err != nil {
		t.Fatal(err)
	}
	out := map[transactions.LinkKind][]string{}
	for _, g := range groups {
		for _, c := range g.Choices {
			out[g.Kind] = append(out[g.Kind], c.RecordID)
		}
	}
	return out
}

func linkable(t testing.TB) (*kerneltest.Fixture, transactions.API) {
	f, api := household(t)
	bill := func(id, label string, minor int64, due time.Time) domain.Recurring {
		return domain.Recurring{ID: id, Label: label, Amount: usd(-minor), Cadence: domain.CadenceMonthly, NextDue: due, AccountID: "checking"}
	}
	kerneltest.Seed(t, f, kernel.Recurring, bill("gym", "Gym", 25_00, day(15)), bill("rent", "Rent", 900_00, day(1)),
		domain.Recurring{ID: "wage", Label: "Wage", Amount: usd(3000_00), Cadence: domain.CadenceMonthly, NextDue: day(1)})
	kerneltest.Seed(t, f, kernel.Transactions, spent("gym-paid", "Gym", "fun", day(14), 25_00), spent("coat", "Coats", "fun", day(3), 90_00),
		spent("coat-back", "Coats", "", day(15), -50_00), spent("coat-back-2", "Coats", "", day(16), -60_00))
	return f, api
}

func TestLinkOffer(t *testing.T) {
	f, api := linkable(t)
	kinds := map[transactions.LinkKind][]string{}
	same(t, "bill", offered(t, api, "gym-paid", ""), map[transactions.LinkKind][]string{transactions.LinkBill: {"gym"}})
	same(t, "money back", offered(t, api, "coat-back", ""), map[transactions.LinkKind][]string{transactions.LinkRefund: {"coat"}})
	same(t, "from the purchase", offered(t, api, "coat", "")[transactions.LinkRefund], []string{"coat-back-2", "coat-back"})
	same(t, "nothing", offered(t, api, "mystery", ""), kinds)
	same(t, "searched", offered(t, api, "mystery", "rent")[transactions.LinkBill], []string{"rent"})
	same(t, "by amount", offered(t, api, "mystery", "900")[transactions.LinkBill], []string{"rent"})
	same(t, "a debt", offered(t, api, "mystery", "vis")[transactions.LinkDebt], []string{"card"})
	same(t, "a transfer", offered(t, api, "out", "vis"), kinds)
	kerneltest.Seed(t, f, kernel.DebtPayeeRules, domain.DebtPayeeRule{ID: "r", Payee: "xj99", DebtAccountID: "card"})
	same(t, "a debt as before", offered(t, api, "mystery", "")[transactions.LinkDebt], []string{"card"})
}

func TestLinkBill(t *testing.T) {
	f, api := linkable(t)
	link := transactions.Link{Transaction: refs(t, api, "gym-paid")[0], Kind: transactions.LinkBill, RecordID: "gym", Due: day(15)}
	receipt := done(t)(api.Link(t.Context(), link))
	same(t, "one record", len(receipt.Changes), 1)
	same(t, "twice is no error", len(done(t)(api.Link(t.Context(), link)).Changes), 0)
	same(t, "not offered again", offered(t, api, "gym-paid", "gym")[transactions.LinkBill], []string(nil))
	other := link
	other.Transaction = refs(t, api, "mystery")[0]
	refused(t, transactions.ProblemLinkTaken)(api.Link(t.Context(), other))
	link.RecordID, link.Due = "rent", day(1)
	refused(t, transactions.ProblemLinkTaken)(api.Link(t.Context(), link))
	other.RecordID, other.Due = "rent", day(2)
	if _, err := api.Link(t.Context(), other); err == nil {
		t.Error("linked to a day on which nothing is due")
	}
	other.Transaction, other.Due = refs(t, api, "pay")[0], day(1)
	refused(t, transactions.ProblemLinkWay)(api.Link(t.Context(), other))

	details, err := api.Transaction(t.Context(), "gym-paid")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "belongs", details.Belongs, []transactions.Belongs{{Kind: transactions.LinkBill, RecordID: "gym", Name: "Gym", Due: day(15), CanUnlink: true}})
	done(t)(api.Unlink(t.Context(), transactions.Link{Transaction: refs(t, api, "gym-paid")[0], Kind: transactions.LinkBill, RecordID: "gym", Due: day(15)}))
	same(t, "unlinked", exists(t, f, kernel.TxnLinks, "billmatch-gym|2026-03-15"), false)
	same(t, "remembered", f.Store.Dump()["appkv"]["cashflux:billmatch:refused"], `"[\"gym|2026-03-15|gym-paid\"]"`)
}

func TestLinkRefund(t *testing.T) {
	f, api := linkable(t)
	at := func(id string) transactions.Ref { return refs(t, api, id)[0] }
	done(t)(api.Link(t.Context(), transactions.Link{Transaction: at("coat-back"), Kind: transactions.LinkRefund, RecordID: "coat"}))
	same(t, "again", len(done(t)(api.Link(t.Context(), transactions.Link{Transaction: at("coat"), Kind: transactions.LinkRefund, RecordID: "coat-back"})).Changes), 0)
	// Forty of the ninety are left; the other twenty that came are income.
	done(t)(api.Link(t.Context(), transactions.Link{Transaction: at("coat"), Kind: transactions.LinkRefund, RecordID: "coat-back-2"}))
	shop := page(t, api, transactions.View{Shop: "Coats"}).Answer
	same(t, "what is left", amounts(shop.Spent, shop.In, shop.Back), []int64{0, 20_00, 0})
	refused(t, transactions.ProblemLinkTaken)(api.Link(t.Context(), transactions.Link{Transaction: at("coat-back"), Kind: transactions.LinkRefund, RecordID: "shoes"}))
	refused(t, transactions.ProblemLinkWay)(api.Link(t.Context(), transactions.Link{Transaction: at("coat"), Kind: transactions.LinkRefund, RecordID: "shoes"}))
	refused(t, transactions.ProblemLinkCurrency)(api.Link(t.Context(), transactions.Link{Transaction: at("pay"), Kind: transactions.LinkRefund, RecordID: "cafe"}))
	refused(t, transactions.ProblemLinkTaken)(api.Link(t.Context(), transactions.Link{Transaction: at("pay"), Kind: transactions.LinkRefund, RecordID: "coat"}))

	details, err := api.Transaction(t.Context(), "coat")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "both", []any{len(details.Belongs), *details.Belongs[0].Amount, *details.Belongs[1].Amount, *details.Back}, []any{2, usd(50_00), usd(40_00), usd(90_00)})
	done(t)(api.Unlink(t.Context(), transactions.Link{Transaction: at("coat"), Kind: transactions.LinkRefund, RecordID: "coat-back"}))
	same(t, "one is left", []bool{exists(t, f, kernel.TxnLinks, "refund-coat-back"), exists(t, f, kernel.TxnLinks, "refund-coat-back-2")}, []bool{false, true})
}

func TestLinkDebt(t *testing.T) {
	f, api := linkable(t)
	at := func(id string) transactions.Ref { return refs(t, api, id)[0] }
	done(t)(api.Link(t.Context(), transactions.Link{Transaction: at("mystery"), Kind: transactions.LinkDebt, RecordID: "card"}))
	same(t, "linked", record(t, f, kernel.Transactions, "mystery").BillAccountID, "card")
	refused(t, transactions.ProblemLinkWay)(api.Link(t.Context(), transactions.Link{Transaction: at("coat"), Kind: transactions.LinkDebt, RecordID: "savings"}))
	refused(t, transactions.ProblemLinkWay)(api.Link(t.Context(), transactions.Link{Transaction: at("card-back"), Kind: transactions.LinkDebt, RecordID: "card"}))
	kerneltest.Seed(t, f, kernel.DebtPayments, domain.DebtPaymentLink{ID: "p", DebtAccountID: "card", TransactionIDs: []string{"mystery"}},
		domain.DebtPaymentLink{ID: "q", DebtAccountID: "card", TransactionIDs: []string{"coat"}})
	coat, err := api.Transaction(t.Context(), "coat")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "known from the payment", coat.Belongs[0].Name, "Visa")
	done(t)(api.Unlink(t.Context(), transactions.Link{Transaction: at("mystery"), Kind: transactions.LinkDebt, RecordID: "card"}))
	same(t, "unlinked", []any{record(t, f, kernel.Transactions, "mystery").BillAccountID, exists(t, f, kernel.DebtPayments, "p"), exists(t, f, kernel.DebtPayments, "q")}, []any{"", false, true})
	if _, err := api.Link(t.Context(), transactions.Link{Transaction: at("coat"), Kind: transactions.LinkGoal, RecordID: "x"}); err == nil {
		t.Error("linked to a goal")
	}
}

func TestGroupAndEvent(t *testing.T) {
	f, api := linkable(t)
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "trip", Name: "Paris", Start: day(9)})
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.EventLink("trip", "coat", day(9)))
	done(t)(api.Group(t.Context(), "group", refs(t, api, "coat", "mystery", "gym-paid")))
	same(t, "in order", record(t, f, kernel.TxnLinks, "group").TxnIDs, []string{"coat", "mystery", "gym-paid"})
	refused(t, transactions.ProblemGrouped)(api.Group(t.Context(), "second", refs(t, api, "coat", "shoes")))
	refused(t, transactions.ProblemGroupFew)(api.Group(t.Context(), "second", refs(t, api, "coat", "coat")[:1]))
	refused(t, transactions.ProblemGroupTransfer)(api.Group(t.Context(), "second", refs(t, api, "shoes", "out")))

	details, err := api.Transaction(t.Context(), "coat")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "belongs", []any{details.Belongs[0].Kind, *details.Belongs[0].Amount, details.Belongs[1].Name}, []any{transactions.LinkOrder, usd(-127_00), "Paris"})
	unlink := func(id string, kind transactions.LinkKind, record string) {
		t.Helper()
		done(t)(api.Unlink(t.Context(), transactions.Link{Transaction: refs(t, api, id)[0], Kind: kind, RecordID: record}))
	}
	unlink("coat", transactions.LinkEvent, "trip")
	same(t, "no event", []bool{exists(t, f, kernel.TxnLinks, "event-trip-coat"), exists(t, f, kernel.TxnLinks, "notevent-trip-coat")}, []bool{false, true})
	unlink("coat", transactions.LinkOrder, "group")
	same(t, "two are left", record(t, f, kernel.TxnLinks, "group").TxnIDs, []string{"mystery", "gym-paid"})
	unlink("mystery", transactions.LinkOrder, "group")
	same(t, "one is no group", exists(t, f, kernel.TxnLinks, "group"), false)
}

func TestRemoveTakesEverythingAlong(t *testing.T) {
	f, api := linkable(t)
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "trip", Name: "Paris", Start: day(9)})
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.EventLink("trip", "coat", day(9)), domain.RefundLink("coat", "coat-back", day(15)), domain.BillLink("gym", day(15), "coat", day(15)))
	kerneltest.Seed(t, f, kernel.DebtPayments, domain.DebtPaymentLink{ID: "p", DebtAccountID: "card", TransactionIDs: []string{"coat"}})
	f.Store.Write(t, "appkv", "regularSpendOverrides.v1", `{"oneOffTransactionIds":["coat","shoes"]}`)
	done(t)(api.Group(t.Context(), "group", refs(t, api, "coat", "mystery", "gym-paid")))
	before := f.Store.Dump()
	receipt := done(t)(api.Remove(t.Context(), refs(t, api, "coat", "out")))
	for table, rows := range f.Store.Dump() {
		for id, raw := range rows {
			if strings.Contains(raw, `"coat"`) || strings.Contains(raw, `"in"`) || strings.Contains(raw, `"out"`) {
				t.Errorf("%s %s still says %s", table, id, raw)
			}
		}
	}
	if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	same(t, "undone", f.Store.Dump(), before)
	refused(t, transactions.ProblemNothingChosen)(api.Remove(t.Context(), nil))
	same(t, "what is gone", func() int { r, _ := api.Refs(t.Context(), []string{"gone", "coat"}); return len(r) }(), 1)

	// The other half of a pair of which one is chosen twice goes once.
	done(t)(api.Remove(t.Context(), refs(t, api, "out", "in")))
	same(t, "both sides", []bool{exists(t, f, kernel.Transactions, "out"), exists(t, f, kernel.Transactions, "in")}, []bool{false, false})
}

func TestAPurchaseThatBecomesIncomeHasNoRefund(t *testing.T) {
	f, api := household(t)
	edit := form(t, api, "shoes")
	edit.ComesIn, edit.CategoryID = true, "pay"
	done(t)(api.Edit(t.Context(), edit.Edit))
	same(t, "refund", exists(t, f, kernel.TxnLinks, "refund-shoes-back"), false)
}

func TestReceipts(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Artifacts, domain.Artifact{ID: "file", Name: "receipt.png", Kind: "image", MIME: "image/png"})
	done(t)(api.AttachReceipt(t.Context(), "mystery", transactions.Receipt{FileID: "file"}))
	same(t, "twice", len(done(t)(api.AttachReceipt(t.Context(), "mystery", transactions.Receipt{FileID: "file"})).Changes), 0)
	same(t, "kept", record(t, f, kernel.Transactions, "mystery").Attachments, []domain.AttachmentRef{{ArtifactID: "file", Name: "receipt.png", Kind: "image", MIME: "image/png"}})
	details, err := api.Transaction(t.Context(), "mystery")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "shown", details.Receipts, []transactions.Receipt{{FileID: "file", Name: "receipt.png", MIME: "image/png"}})
	done(t)(api.TakeOffReceipt(t.Context(), "mystery", "file"))
	same(t, "taken off", []any{len(record(t, f, kernel.Transactions, "mystery").Attachments), exists(t, f, kernel.Artifacts, "file")}, []any{0, true})
	if _, err := api.AttachReceipt(t.Context(), "mystery", transactions.Receipt{FileID: "gone"}); err == nil {
		t.Error("attached a file that is gone")
	}
	if _, err := api.AttachReceipt(t.Context(), "gone", transactions.Receipt{FileID: "file"}); err == nil {
		t.Error("attached to nothing")
	}
}

func TestDetailsShowsSharedCostAndSoleAccountOwner(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{
			ID: "joint", Name: "Joint Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
		},
		domain.Account{
			ID: "priya-chk", Name: "Priya Checking", OwnerID: "ben", Scope: domain.ScopeIndividual,
			Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
		},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{
			ID: "tx-joint", AccountID: "joint", Payee: "Main Street Barbers", CategoryID: "fun",
			Date: day(10), Amount: usd(-4471), MemberIDs: []string{"ana"},
		},
		domain.Transaction{
			ID: "tx-own", AccountID: "priya-chk", Payee: "Coffee", CategoryID: "fun",
			Date: day(10), Amount: usd(-500), MemberIDs: []string{"ana"},
		},
	)
	kerneltest.Seed(t, f, kernel.SharedExpenses,
		domain.SharedExpense{
			ID: "cost-barbers", Desc: "Main Street Barbers", Date: day(10), PayerID: "ana",
			TransactionID: "tx-joint",
			Shares:        []domain.SharedExpenseShare{{MemberID: "ana", Amount: usd(2236)}, {MemberID: "ben", Amount: usd(2235)}},
		},
		domain.SharedExpense{
			ID: "cost-old", Desc: "Old unlinked cost", Date: day(1), PayerID: "ben",
			Shares: []domain.SharedExpenseShare{{MemberID: "ana", Amount: usd(3200)}, {MemberID: "ben", Amount: usd(3200)}},
		},
	)

	joint, err := api.Transaction(t.Context(), "tx-joint")
	if err != nil {
		t.Fatal(err)
	}
	if joint.AccountOwnerID != "" {
		t.Errorf("joint AccountOwnerID = %q, want empty", joint.AccountOwnerID)
	}
	wantTotal := usd(4471)
	same(t, "joint belongs", joint.Belongs, []transactions.Belongs{{
		Kind: transactions.LinkShared, RecordID: "cost-barbers", Name: "Main Street Barbers", Amount: &wantTotal,
	}})

	own, err := api.Transaction(t.Context(), "tx-own")
	if err != nil {
		t.Fatal(err)
	}
	if own.AccountOwnerID != "ben" {
		t.Errorf("personal AccountOwnerID = %q, want ben", own.AccountOwnerID)
	}
	if len(own.Belongs) != 0 {
		t.Errorf("unsplit payment Belongs = %+v, want none", own.Belongs)
	}
}

func TestDetailsNamesTheGoalThatPaidByCategory(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Goals,
		domain.Goal{
			ID: "goal-car", Name: "Car repairs", TargetAmount: usd(500_00),
			Spent: []domain.GoalSpending{
				{TransactionID: "paid-by-goal", Amount: usd(80_00), Day: day(10)},
				{TransactionID: "empty-goal", Amount: usd(0), Day: day(11)},
				{TransactionID: "both", Amount: usd(40_00), Day: day(12)},
			},
		},
	)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "paid-by-goal", AccountID: "checking", Payee: "Garage", CategoryID: "fun", Date: day(10), Amount: usd(-80_00)},
		domain.Transaction{ID: "empty-goal", AccountID: "checking", Payee: "Garage", CategoryID: "fun", Date: day(11), Amount: usd(-20_00)},
		domain.Transaction{ID: "both", AccountID: "checking", GoalID: "goal-car", Payee: "Garage", CategoryID: "fun", Date: day(12), Amount: usd(-40_00)},
	)

	dPaid, err := api.Transaction(t.Context(), "paid-by-goal")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "paid by goal", dPaid.Belongs, []transactions.Belongs{{
		Kind: transactions.LinkGoal, RecordID: "goal-car", Name: "Car repairs", CanUnlink: false,
	}})

	dEmpty, err := api.Transaction(t.Context(), "empty-goal")
	if err != nil {
		t.Fatal(err)
	}
	if len(dEmpty.Belongs) != 0 {
		t.Errorf("zero Spent entry Belongs = %+v, want none", dEmpty.Belongs)
	}

	dBoth, err := api.Transaction(t.Context(), "both")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "goal named once when both GoalID and Spent match", dBoth.Belongs, []transactions.Belongs{{
		Kind: transactions.LinkGoal, RecordID: "goal-car", Name: "Car repairs", CanUnlink: false,
	}})
}
