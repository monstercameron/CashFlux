// SPDX-License-Identifier: MIT

package documents

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/moneyback"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// dropOfTransfers does what other areas do: a payment that becomes a transfer loses its links, and is taken
// for the payment of a bill for saving.
func dropOfTransfers(tx *kernel.Tx) error {
	deltas, err := kernel.Deltas(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	for _, d := range deltas {
		if d.Before == nil || d.After == nil || d.Before.IsTransfer() || !d.After.IsTransfer() {
			continue
		}
		links, err := kernel.List(tx, kernel.TxnLinks)
		if err != nil {
			return err
		}
		for _, l := range links {
			if !l.HasTxn(d.ID) {
				continue
			}
			if l.TxnIDs = slices.DeleteFunc(slices.Clone(l.TxnIDs), func(id string) bool { return id == d.ID }); l.Kind == domain.TxnLinkOrderGroup && len(l.TxnIDs) > 1 {
				err = kernel.Put(tx, kernel.TxnLinks, l)
			} else {
				_, err = kernel.Delete(tx, kernel.TxnLinks, l.ID)
			}
			if err != nil {
				return err
			}
		}
		payments, err := kernel.List(tx, kernel.DebtPayments)
		if err != nil {
			return err
		}
		for _, p := range payments {
			if slices.Contains(p.TransactionIDs, d.ID) {
				if _, err := kernel.Delete(tx, kernel.DebtPayments, p.ID); err != nil {
					return err
				}
			}
		}
		if err := kernel.Put(tx, kernel.TxnLinks, domain.TxnLink{ID: "saving-" + d.ID, Kind: domain.TxnLinkEventTxn, TxnIDs: []string{d.ID}}); err != nil {
			return err
		}
	}
	return nil
}

func newLinkedHome(t *testing.T) home {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) {
		c.Reactions = append([]kernel.Hook{{Name: "test.drop", Tables: []string{kernel.Transactions.Table()}, Run: dropOfTransfers}}, Reactions()...)
	})
	f.Clock.Set(on(time.July, 1).Add(10 * time.Hour))
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", "Checking", domain.TypeChecking, 1000_00), account("savings", "Savings", domain.TypeSavings, 0),
		account("card", "Card", domain.TypeCreditCard, 0))
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "home", Name: "Home", Kind: domain.KindExpense}, domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome})
	kerneltest.Seed(t, f, kernel.Recurring, domain.Recurring{ID: "gym", Label: "Gym", AccountID: "checking", Amount: money.New(-30_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: on(time.June, 15)})
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	return home{t, f, newService(f.Kernel, aidesk.New(f.Kernel, nil))}
}

// joins makes payments the other sides of the lines of one file for Savings.
func (h home) joins(id string, payments ...string) {
	h.Helper()
	text := "06/28/2026,FEE,-1.00\n"
	for _, p := range payments {
		x := h.transaction(p)
		text += x.Date.Format("01/02/2006") + ",FOR " + p + "," + money.FormatMinor(-x.Amount.Amount, 2) + "\n"
	}
	h.read(id, "savings", text)
	for _, p := range payments {
		r := h.review(id)
		for _, l := range slices.Concat(r.Lines.Need, r.Lines.New) {
			if l.Text == "FOR "+p {
				h.decide(id, Decision{Kind: Transfer, TransactionID: p}, l.ID)
			}
		}
	}
	h.add(id)
}

// linked are the links and divisions there are, by id.
func (h home) linked() map[string]any {
	out := map[string]any{}
	for _, l := range kerneltest.All(h, h.Fixture, kernel.TxnLinks) {
		out[l.ID] = l
	}
	for _, p := range kerneltest.All(h, h.Fixture, kernel.DebtPayments) {
		out[p.ID] = p
	}
	return out
}

func TestLinksComeBackWithTheImport(t *testing.T) {
	refund := domain.RefundLink("a", "back", on(time.June, 20))
	order := domain.TxnLink{ID: "order", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"a", "b", "c"}, Note: "No. 7", CreatedAt: on(time.June, 20)}
	bill := domain.TxnLink{ID: "bill", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"a"}, RecurringID: "gym", OccurrenceDate: on(time.June, 15)}
	paid := domain.DebtPaymentLink{ID: "paid", TransactionIDs: []string{"a", "b"}, DebtAccountID: "card", Currency: "USD", PrincipalMinor: 30_00}
	put := func(l domain.TxnLink) func(tx *kernel.Tx) error {
		return func(tx *kernel.Tx) error { return kernel.Put(tx, kernel.TxnLinks, l) }
	}
	for name, c := range map[string]struct {
		links []domain.TxnLink
		paid  []domain.DebtPaymentLink
		joins [][]string
		// meanwhile is what happens before the imports are taken back.
		meanwhile func(tx *kernel.Tx) error
		lost      int
		want      map[string][]string // the payments of each link, when they are others than before
	}{
		"a refund":                    {links: []domain.TxnLink{refund}, joins: [][]string{{"a"}}},
		"both sides of a refund":      {links: []domain.TxnLink{refund}, joins: [][]string{{"a", "back"}}},
		"a due date":                  {links: []domain.TxnLink{bill}, joins: [][]string{{"a"}}},
		"a debt":                      {paid: []domain.DebtPaymentLink{paid}, joins: [][]string{{"a", "b"}}},
		"one of an order":             {links: []domain.TxnLink{order}, joins: [][]string{{"b"}}},
		"the last of an order":        {links: []domain.TxnLink{order}, joins: [][]string{{"c"}}},
		"all of an order in one file": {links: []domain.TxnLink{order}, joins: [][]string{{"a", "b", "c"}}},
		"an order in two files":       {links: []domain.TxnLink{order}, joins: [][]string{{"b"}, {"a"}}},
		"everything":                  {links: []domain.TxnLink{refund, order, bill}, paid: []domain.DebtPaymentLink{paid}, joins: [][]string{{"a"}}},
		"the refund is for something else now": {
			links: []domain.TxnLink{refund}, joins: [][]string{{"a"}}, lost: 1, want: map[string][]string{refund.ID: {"b", "back"}},
			meanwhile: put(domain.RefundLink("b", "back", on(time.June, 21))),
		},
		"other money back came for it": {
			links: []domain.TxnLink{refund}, joins: [][]string{{"back"}}, lost: 1, want: map[string][]string{"refund-more": {"a", "more"}},
			meanwhile: func(tx *kernel.Tx) error {
				if err := kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "more", AccountID: "checking", Date: on(time.June, 21), Amount: money.New(30_00, "USD")}); err != nil {
					return err
				}
				return kernel.Put(tx, kernel.TxnLinks, domain.TxnLink{ID: "refund-more", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"a", "more"}})
			},
		},
		"another payment has the due date": {
			links: []domain.TxnLink{bill}, joins: [][]string{{"a"}}, lost: 1, want: map[string][]string{"other": {"b"}},
			meanwhile: put(domain.TxnLink{ID: "other", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"b"}, RecurringID: "gym", OccurrenceDate: on(time.June, 15)}),
		},
		"the app has booked the due date": {
			links: []domain.TxnLink{bill}, joins: [][]string{{"a"}}, lost: 1, want: map[string][]string{},
			meanwhile: func(tx *kernel.Tx) error {
				return kernel.SetValue(tx, kernel.Values, bills.BookedKey("gym", on(time.June, 15)), "x")
			},
		},
		"the bill is gone": {
			links: []domain.TxnLink{bill}, joins: [][]string{{"a"}}, lost: 1, want: map[string][]string{},
			meanwhile: func(tx *kernel.Tx) error { _, err := kernel.Delete(tx, kernel.Recurring, "gym"); return err },
		},
		"the rest is in another order": {
			links: []domain.TxnLink{{ID: "order", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"a", "b"}}}, joins: [][]string{{"a"}}, lost: 1,
			want: map[string][]string{"new": {"b", "c"}}, meanwhile: put(domain.TxnLink{ID: "new", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"b", "c"}}),
		},
		"another division has the payment": {
			paid: []domain.DebtPaymentLink{paid}, joins: [][]string{{"a"}}, lost: 1, want: map[string][]string{"again": {"b"}},
			meanwhile: func(tx *kernel.Tx) error {
				return kernel.Put(tx, kernel.DebtPayments, domain.DebtPaymentLink{ID: "again", TransactionIDs: []string{"b"}, DebtAccountID: "card"})
			},
		},
		"the debt is gone": {
			paid: []domain.DebtPaymentLink{paid}, joins: [][]string{{"a"}}, lost: 1, want: map[string][]string{},
			meanwhile: func(tx *kernel.Tx) error { _, err := kernel.Delete(tx, kernel.Accounts, "card"); return err },
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newLinkedHome(t)
			for i, id := range []string{"a", "b", "c", "back"} {
				h.typed(id, on(time.June, 14+i), "Pay "+id, map[bool]int64{true: 30_00, false: -30_00 - int64(i)}[id == "back"])
			}
			kerneltest.Seed(t, h.Fixture, kernel.TxnLinks, c.links...)
			kerneltest.Seed(t, h.Fixture, kernel.DebtPayments, c.paid...)
			before := h.linked()
			for i, payments := range c.joins {
				h.joins([]string{"one", "two"}[i], payments...)
			}
			if c.meanwhile != nil {
				h.ok(h.Kernel.Do(t.Context(), kernel.Command{Name: "test.meanwhile", Needs: kernel.EditRecords, Plan: c.meanwhile}))
			}
			var notices []kernel.Notice
			for i := range c.joins {
				r, err := h.s.TakeBack(t.Context(), []string{"one", "two"}[i], ChangedAsk)
				h.ok(r, err)
				notices = append(notices, r.Notices...)
			}
			if c.want == nil && !reflect.DeepEqual(h.linked(), before) {
				t.Errorf("got\n%+v\nwant\n%+v", h.linked(), before)
			}
			got := map[string][]string{}
			for id, l := range h.linked() {
				switch l := l.(type) {
				case domain.TxnLink:
					got[id] = l.TxnIDs
				case domain.DebtPaymentLink:
					got[id] = l.TransactionIDs
				}
			}
			if c.want != nil && !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
			lost := 0
			for _, n := range notices {
				if n.Code == NoticeUnlinked {
					lost += n.Args[0].(int)
				}
			}
			if lost != c.lost {
				t.Errorf("it says that %d did not come back, want %d", lost, c.lost)
			}
		})
	}
}

// The category that a payment had before it was marked as money back is still known afterwards.
func TestMoneyBackComesBackWithItsCategory(t *testing.T) {
	h := newLinkedHome(t)
	h.typed("back", on(time.June, 15), "Store", 30_00)
	h.change("back", func(x *domain.Transaction) { x.MoneyBack = true })
	h.Store.Write(t, "appkv", moneyback.Key("back"), `{"category":"pay"}`)
	h.joins("one", "back")
	h.Store.Write(t, "appkv", moneyback.Key("back"), "")
	h.ok(h.s.TakeBack(t.Context(), "one", ChangedAsk))
	raw, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (string, error) {
		raw, _, err := kernel.Value(r, kernel.Values, moneyback.Key("back"))
		return raw, err
	})
	if x := h.transaction("back"); err != nil || !x.MoneyBack || raw != `{"category":"pay"}` {
		t.Errorf("money back %v, group %q, value %q, %v", x.MoneyBack, x.TransferGroupID, raw, err)
	}
}

// A payment that was deleted since is not missed, and its links are not either.
func TestLinksOfADeletedPaymentAreNotMissed(t *testing.T) {
	h := newLinkedHome(t)
	h.typed("a", on(time.June, 15), "Store", -30_00)
	h.typed("back", on(time.June, 16), "Store", 30_00)
	kerneltest.Seed(t, h.Fixture, kernel.TxnLinks, domain.RefundLink("a", "back", on(time.June, 20)))
	h.joins("one", "a")
	h.change("a", nil)
	r, err := h.s.TakeBack(t.Context(), "one", ChangedAsk)
	h.ok(r, err)
	if slices.ContainsFunc(r.Notices, func(n kernel.Notice) bool { return n.Code == NoticeUnlinked }) {
		t.Errorf("got %+v", r.Notices)
	}
}
