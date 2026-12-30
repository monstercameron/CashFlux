// SPDX-License-Identifier: MIT

package recurring

import (
	"context"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// carBill looks like the payment of the car loan of setup, which asks for $480.00.
func carBill(change func(*domain.Recurring)) domain.Recurring {
	b := bill("car-bill", day(3, 17))
	b.Label, b.Amount = "Car payment", usd(-48000)
	if change != nil {
		change(&b)
	}
	return b
}

// The link is saved as soon as it is certain, together with what made it so, and Undo takes both back.
func TestTheLinkIsSavedWhenItIsCertain(t *testing.T) {
	toLoan := func(tx *kernel.Tx) error {
		if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: "moved", AccountID: "chk", Date: day(3, 17), Amount: usd(-55000), TransferAccountID: "car", TransferGroupID: "g"}); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.TxnLinks, domain.BillLink("car-bill", day(3, 17), "moved", tx.Now()))
	}
	for name, c := range map[string]struct {
		bill domain.Recurring
		do   func(*kerneltest.Fixture, API) (kernel.Receipt, error)
		pays string
	}{
		"it is paid": {carBill(nil), func(_ *kerneltest.Fixture, api API) (kernel.Receipt, error) {
			paid, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17)})
			return paid.Receipt, err
		}, "car"},
		"it is paid with more, for good": {carBill(nil), func(_ *kerneltest.Fixture, api API) (kernel.Receipt, error) {
			paid, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17), Amount: usd(60000), UseAmount: true})
			return paid.Receipt, err
		}, "car"},
		"it books itself": {carBill(func(b *domain.Recurring) { b.Autopost = true }), func(_ *kerneltest.Fixture, api API) (kernel.Receipt, error) {
			posted, err := api.PostDue(t.Context())
			return posted.Receipt, err
		}, "car"},
		"a new price is accepted": {carBill(nil), func(_ *kerneltest.Fixture, api API) (kernel.Receipt, error) {
			return api.AcceptPrice(t.Context(), PriceChange{ID: "car-bill", Price: usd(60000)})
		}, "car"},
		"a transfer to the loan is matched to it": {bill("car-bill", day(3, 17)), func(f *kerneltest.Fixture, _ API) (kernel.Receipt, error) {
			return f.Do(t.Context(), kernel.Command{Name: "test.link", Needs: kernel.EditRecords, Plan: toLoan})
		}, "car"},
		"an ordinary payment is matched to it, and money back to that": {bill("car-bill", day(3, 17)), func(f *kerneltest.Fixture, _ API) (kernel.Receipt, error) {
			return f.Do(t.Context(), kernel.Command{Name: "test.link", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				for id, amount := range map[string]int64{"spent": -55000, "back": 5000} {
					if err := kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: id, AccountID: "chk", Date: day(3, 17), Amount: usd(amount)}); err != nil {
						return err
					}
				}
				if err := kernel.Put(tx, kernel.TxnLinks, domain.TxnLink{ID: "back", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"spent", "back"}}); err != nil {
					return err
				}
				return kernel.Put(tx, kernel.TxnLinks, domain.BillLink("car-bill", day(3, 17), "spent", tx.Now()))
			}})
		}, ""},
		"somebody said that it pays none": {carBill(func(b *domain.Recurring) { b.PaysNoDebt = true }), func(_ *kerneltest.Fixture, api API) (kernel.Receipt, error) {
			paid, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17)})
			return paid.Receipt, err
		}, ""},
		"it pays something else": {bill("car-bill", day(3, 17)), func(_ *kerneltest.Fixture, api API) (kernel.Receipt, error) {
			paid, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17)})
			return paid.Receipt, err
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, c.bill)
			before := item(t, f, "car-bill")
			receipt, err := c.do(f, api)
			if err != nil {
				t.Fatal(err)
			}
			if got := item(t, f, "car-bill"); got.PaysAccountID != c.pays {
				t.Errorf("it pays %q, want %q", got.PaysAccountID, c.pays)
			}
			if _, err := f.Kernel.Undo(t.Context(), receipt); err != nil {
				t.Fatal(err)
			}
			if got := item(t, f, "car-bill"); got.PaysAccountID != before.PaysAccountID || got.Amount != before.Amount {
				t.Errorf("after Undo it is %+v", got)
			}
		})
	}
}

// With a link every later payment lowers the loan, whatever it costs by then.
func TestALinkedBillLowersTheLoanWithAnyAmount(t *testing.T) {
	f, api := setup(t, carBill(func(b *domain.Recurring) { b.PaysAccountID, b.Label, b.Amount = "car", "Honda", usd(-70000) }))
	if _, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17)}); err != nil {
		t.Fatal(err)
	}
	arrived := false
	for _, row := range booked(t, f) {
		arrived = arrived || row.AccountID == "car" && row.TransferAccountID == "chk" && money.New(max(row.Amount.Amount, -row.Amount.Amount), "USD") == usd(70000)
	}
	if !arrived {
		t.Errorf("nothing arrived on the loan: %+v", booked(t, f))
	}
}

func TestSomebodyChoosesWhichDebtABillPays(t *testing.T) {
	f, api := setup(t, carBill(nil))
	form, err := api.Form(t.Context(), "car-bill")
	if err != nil || form.PaysAccountID != "car" || form.PaysNoDebt {
		t.Fatalf("the form says %q, %v, %v", form.PaysAccountID, form.PaysNoDebt, err)
	}
	// Another amount for good: the debt that the form showed is kept.
	form.Amount = usd(-70000)
	if _, err := api.Edit(t.Context(), form); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "car-bill"); got.PaysAccountID != "car" || got.Amount != usd(-70000) {
		t.Errorf("saved %+v", got)
	}
	edit := func(change func(*Form)) error {
		t.Helper()
		form, err := api.Form(t.Context(), "car-bill")
		if err != nil {
			t.Fatal(err)
		}
		change(&form)
		_, err = api.Edit(t.Context(), form)
		return err
	}
	if err := edit(func(f *Form) { f.PaysAccountID, f.PaysNoDebt, f.Amount = "", true, usd(-48000) }); err != nil {
		t.Fatal(err)
	}
	if form, err = api.Form(t.Context(), "car-bill"); err != nil || form.PaysAccountID != "" || !form.PaysNoDebt {
		t.Errorf("cleared, and the form says %q, %v, %v", form.PaysAccountID, form.PaysNoDebt, err)
	}
	refused(t, edit(func(f *Form) { f.PaysAccountID = "eur" }), ProblemDebt)
	refused(t, edit(func(f *Form) { f.PaysAccountID = "gone" }), ProblemDebt)
	refused(t, edit(func(f *Form) { f.PaysAccountID, f.AccountID = "car", "car" }), ProblemDebt)
	if err := edit(func(f *Form) { f.PaysAccountID, f.Amount = "car", usd(48000) }); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "car-bill"); got.PaysAccountID != "" || got.PaysNoDebt {
		t.Errorf("income pays %q", got.PaysAccountID)
	}
	choices, err := api.Choices(t.Context())
	if err != nil || len(choices.Debts) != 1 || choices.Debts[0].ID != "car" {
		t.Errorf("the debts to choose from are %+v, %v", choices.Debts, err)
	}
}

// A debt that was closed since is no reason to refuse another change of the bill.
func TestAStaleDebtDoesNotStopAnEdit(t *testing.T) {
	f, api := setup(t, carBill(func(b *domain.Recurring) { b.PaysAccountID = "car" }))
	mustDo(t, f, func(tx *kernel.Tx) error {
		loan, err := kernel.Require(tx, kernel.Accounts, "car")
		if err != nil {
			return err
		}
		loan.Archived = true
		return kernel.Put(tx, kernel.Accounts, loan)
	})
	form, err := api.Form(t.Context(), "car-bill")
	if err != nil {
		t.Fatal(err)
	}
	form.Name = "Old car"
	if _, err := api.Edit(t.Context(), form); err != nil {
		t.Errorf("renaming it: %v", err)
	}
}

// When a record cannot be read it is not known which debt a payment went to. Nothing is saved then, rather
// than a payment without the link or with a wrong one.
func TestNothingIsSavedWhenTheDebtCannotBeRead(t *testing.T) {
	match := func(rows ...domain.Transaction) func(*kerneltest.Fixture, API) error {
		return func(f *kerneltest.Fixture, _ API) error {
			_, err := f.Do(t.Context(), kernel.Command{Name: "test.link", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				for _, row := range rows {
					if err := kernel.Create(tx, kernel.Transactions, row); err != nil {
						return err
					}
				}
				return kernel.Put(tx, kernel.TxnLinks, domain.BillLink("car-bill", day(3, 17), "moved", tx.Now()))
			}})
			return err
		}
	}
	moved := domain.Transaction{ID: "moved", AccountID: "chk", Date: day(3, 17), Amount: usd(-55000), TransferAccountID: "car", TransferGroupID: "g"}
	pay := func(_ *kerneltest.Fixture, api API) error {
		_, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17)})
		return err
	}
	for name, c := range map[string]struct {
		table, id string
		do        func(*kerneltest.Fixture, API) error
	}{
		"the loan of a matched transfer": {"accounts", "car", match(moved)},
		"the matched transfer":           {"transactions", "moved", match()},
		"the bill of a match":            {"recurring", "car-bill", match(moved)},
		"another account":                {"accounts", "broken", pay},
		"the loan that is chosen": {"accounts", "car", func(f *kerneltest.Fixture, api API) error {
			_, err := f.Do(t.Context(), kernel.Command{Name: "test.choose", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				var problems kernel.Problems
				bill := carBill(nil)
				if err := paysDebt(tx, &problems, Draft{Amount: bill.Amount, PaysAccountID: "car"}, &bill, bill); err != nil {
					return err
				}
				return kernel.Put(tx, kernel.Recurring, bill)
			}})
			return err
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, bill("car-bill", day(3, 17)))
			f.Unreadable("a payment is not booked without knowing its debt")
			f.Store.Write(t, c.table, c.id, "not a record")
			before := f.Store.Dump()
			if err := c.do(f, api); err == nil {
				t.Error("nothing was reported")
			}
			if !reflect.DeepEqual(f.Store.Dump(), before) {
				t.Error("something was saved")
			}
		})
	}
}

// A bill whose debt is paid off or archived has nothing to pay. The page says so and counts it nowhere, and nothing
// is booked. Another bill that pays off the debt first does the same.
func TestABillWaitsWhileItsDebtNeedsNothing(t *testing.T) {
	linked := func(b *domain.Recurring) { b.PaysAccountID, b.Autopost = "car", true }
	extra := carBill(func(b *domain.Recurring) {
		b.ID, b.Label, b.PaysAccountID, b.NextDue = "extra", "Extra", "car", day(3, 25)
	})
	for name, c := range map[string]struct {
		change func(*domain.Account)
		want   map[string]Wait
		booked int
	}{
		"it is owed": {nil, map[string]Wait{"car-bill": "", "extra": ""}, 1},
		"paid off": {func(car *domain.Account) { car.OpeningBalance = usd(0) },
			map[string]Wait{"car-bill": WaitsPaidOff, "extra": WaitsPaidOff}, 0},
		"archived": {func(car *domain.Account) { car.Archived = true },
			map[string]Wait{"car-bill": WaitsArchived, "extra": WaitsArchived}, 0},
		"the first bill pays it off": {func(car *domain.Account) { car.OpeningBalance = usd(-10000) },
			map[string]Wait{"car-bill": "", "extra": WaitsEnds}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			f, api := setup(t, carBill(linked), extra)
			if _, err := f.Do(t.Context(), kernel.Command{Name: "test.car", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				car, err := kernel.Require(tx, kernel.Accounts, "car")
				if err != nil || c.change == nil {
					return err
				}
				c.change(&car)
				return kernel.Put(tx, kernel.Accounts, car)
			}}); err != nil {
				t.Fatal(err)
			}
			page, err := api.Page(t.Context(), View{})
			if err != nil {
				t.Fatal(err)
			}
			got, year := map[string]Wait{}, int64(0)
			for _, item := range page.Items {
				if _, ok := c.want[item.ID]; !ok {
					continue
				}
				got[item.ID] = item.Waits
				if item.Waits == "" {
					year -= item.Year.Amount
				} else if !item.NextDue.IsZero() || item.Debt == "" || item.Percent != 0 {
					t.Errorf("%s waits: next on %s, %d%%, pays %q", item.ID, item.NextDue, item.Percent, item.Debt)
				}
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
			for _, group := range page.Groups {
				if group.Kind == DebtPayment && group.Year.Amount.Amount != year {
					t.Errorf("the debts cost %v a year, want %d", group.Year.Amount, year)
				}
			}
			if detail, err := api.Item(t.Context(), "extra"); err != nil || detail.Waits != c.want["extra"] || (detail.Bill == nil) != (detail.Waits != "") {
				t.Errorf("the bill by itself: %q, %+v, %v", detail.Waits, detail.Bill, err)
			}
			posted, err := api.PostDue(t.Context())
			if err != nil || posted.Count != c.booked {
				t.Errorf("%d booked, %v, want %d", posted.Count, err, c.booked)
			}
		})
	}
}

// When something cannot be read, no command books, marks or skips anything by a guess.
func TestCommandsStopAtWhatTheyCannotRead(t *testing.T) {
	broken := map[string]func(*kerneltest.Fixture){
		"what is paid": func(f *kerneltest.Fixture) {
			mustDo(t, f, func(tx *kernel.Tx) error { return kernel.SetValue(tx, kernel.Values, bills.PaidKey, "[") })
		},
	}
	for _, table := range []string{"accounts", "transactions", "txnlinks", "subcancellations"} {
		broken[table] = func(f *kerneltest.Fixture) { f.Store.Write(t, table, "broken", "not a record") }
	}
	for what, spoil := range broken {
		f, api := setup(t, carBill(func(b *domain.Recurring) { b.PaysAccountID, b.Autopost = "car", true }))
		f.Unreadable("a command names what it cannot read")
		spoil(f)
		before := f.Store.Dump()
		for name, do := range map[string]func() error{
			"Pay":     func() error { _, err := api.Pay(t.Context(), Payment{ID: "car-bill", Due: day(3, 17)}); return err },
			"PostDue": func() error { _, err := api.PostDue(t.Context()); return err },
			"Item":    func() error { _, err := api.Item(t.Context(), "car-bill"); return err },
			"Later":   func() error { _, err := api.Later(t.Context()); return err },
			"Page":    func() error { _, err := api.Page(t.Context(), View{}); return err },
			"Export":  func() error { _, err := api.Export(t.Context(), View{}); return err },
		} {
			// What was marked as paid is a saved value: the pages open without it and the app names it.
			looks := what == "what is paid" && name != "Pay" && name != "PostDue"
			if err := do(); (err == nil) != looks {
				t.Errorf("%s: %s got %v", what, name, err)
			}
		}
		if what == "what is paid" {
			for _, do := range []func() (kernel.Receipt, error){
				func() (kernel.Receipt, error) { return api.MarkPaid(t.Context(), "car", day(3, 17)) },
				func() (kernel.Receipt, error) { return api.MarkAllPaid(t.Context(), Bill{ID: "car", Due: day(3, 17)}) },
				func() (kernel.Receipt, error) { return api.Skip(t.Context(), "car-bill", day(3, 17)) },
				func() (kernel.Receipt, error) { return api.Unmatch(t.Context(), Match{TransactionID: "none"}) },
			} {
				if _, err := do(); err == nil {
					t.Errorf("%s: the marks were replaced", what)
				}
			}
			if form, err := api.Form(t.Context(), "car-bill"); err == nil {
				form.NextDue = day(5, 17)
				if _, err := api.Edit(t.Context(), form); err == nil {
					t.Errorf("%s: the bill moved past what may be open", what)
				}
			}
		}
		if _, err := api.Review(t.Context()); what != "what is paid" && what != "txnlinks" && err == nil {
			t.Errorf("%s: the review says nothing about it", what)
		}
		if what == "subcancellations" {
			for name, do := range map[string]func(context.Context, string) (kernel.Receipt, error){
				"Uncancel": api.Uncancel,
				"Cancel":   func(ctx context.Context, name string) (kernel.Receipt, error) { return api.Cancel(ctx, name) },
				"Add": func(ctx context.Context, name string) (kernel.Receipt, error) {
					return api.Add(ctx, Draft{ID: "new", Name: name, Amount: usd(-100), Cadence: domain.CadenceMonthly, NextDue: day(4, 1), AccountID: "chk"})
				},
			} {
				if _, err := do(t.Context(), "Car payment"); err == nil {
					t.Errorf("%s: %s says nothing about it", what, name)
				}
			}
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("%s: something was saved", what)
		}
	}
	for _, table := range []string{"goals", "budgets", "categories", "recurring", "payeealiases"} {
		f, api := setup(t, carBill(nil))
		f.Unreadable("a page names what it cannot read")
		f.Store.Write(t, table, "broken", "not a record")
		if _, err := api.Item(t.Context(), "car-bill"); err == nil {
			t.Errorf("%s: the bill says nothing about it", table)
		}
		if _, err := api.PostDue(t.Context()); (err == nil) != (table != "recurring") {
			t.Errorf("%s: PostDue: %v", table, err)
		}
	}
}

// A bill that a transfer paid is paid: paying it says so. A bill whose debt is archived cannot be paid, and an amount
// that is no amount is refused.
func TestWhatPayingABillOfADebtRefuses(t *testing.T) {
	f, api := setup(t, carBill(func(b *domain.Recurring) { b.PaysAccountID = "car" }))
	pay := func(change func(*Payment)) (Paid, error) {
		payment := Payment{ID: "car-bill", Due: day(3, 17)}
		if change != nil {
			change(&payment)
		}
		return api.Pay(t.Context(), payment)
	}
	if _, err := pay(func(p *Payment) { p.Amount, p.UseAmount = usd(money.MaxMinor+1), true }); err == nil {
		t.Error("an amount that is too large was booked")
	}
	archive := func(archived bool) {
		mustDo(t, f, func(tx *kernel.Tx) error {
			car, err := kernel.Require(tx, kernel.Accounts, "car")
			if err != nil {
				return err
			}
			car.Archived, car.DueDayOfMonth = archived, 17
			return kernel.Put(tx, kernel.Accounts, car)
		})
	}
	archive(true)
	if _, err := pay(nil); err == nil {
		t.Error("a payment to an archived debt was booked")
	}
	archive(false)
	mustDo(t, f, func(tx *kernel.Tx) error {
		out := domain.Transaction{ID: "out", AccountID: "chk", Date: day(3, 16), Amount: usd(-48000), TransferAccountID: "car", TransferGroupID: "g"}
		in := domain.Transaction{ID: "in", AccountID: "car", Date: day(3, 16), Amount: usd(48000), TransferAccountID: "chk", TransferGroupID: "g"}
		if err := kernel.Create(tx, kernel.Transactions, out); err != nil {
			return err
		}
		return kernel.Create(tx, kernel.Transactions, in)
	})
	before := len(booked(t, f))
	paid, err := pay(nil)
	if err != nil || !paid.Already || len(booked(t, f)) != before {
		t.Errorf("already paid: %v, %v, %d entries more", paid.Already, err, len(booked(t, f))-before)
	}
	dump := f.Store.Dump()
	marked, err := api.MarkPaid(t.Context(), bills.RecurringBill("car-bill"), day(3, 17))
	if err != nil || marked.Changed() || !reflect.DeepEqual(dump, f.Store.Dump()) {
		t.Errorf("MarkPaid on already-paid debt bill changed store: changed=%v err=%v", marked.Changed(), err)
	}
	markedOwn, err := api.MarkPaid(t.Context(), "car", day(3, 17))
	if err != nil || markedOwn.Changed() || !reflect.DeepEqual(dump, f.Store.Dump()) {
		t.Errorf("MarkPaid on already-paid debt changed store: changed=%v err=%v", markedOwn.Changed(), err)
	}
}
