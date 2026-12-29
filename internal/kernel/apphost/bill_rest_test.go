// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
)

// savedBill is the bill of carHousehold as it is saved.
func savedBill(t *testing.T, h *Host, id string) domain.Recurring {
	t.Helper()
	got, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.Recurring, error) {
		return kernel.Require(r, kernel.Recurring, id)
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func transactionsOf(t *testing.T, h *Host) []domain.Transaction {
	t.Helper()
	rows, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) {
		return kernel.List(r, kernel.Transactions)
	})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// sendToCar transfers dollars from the checking account to the car loan today.
func sendToCar(t *testing.T, h *Host, id string, now time.Time, amount int64) {
	t.Helper()
	if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: id, FromAccountID: "checking", ToAccountID: "car",
		Amount: money.New(amount, "USD"), Day: now}); err != nil {
		t.Fatal(err)
	}
}

// Paying what is left of a bill of $620.00 had made it a bill of $420.00 for good.
func TestPayingTheRestOfABillKeepsItsAmount(t *testing.T) {
	now := utcOn(2026, 3, 10).Add(12 * time.Hour)
	h := carHousehold(t, &now, 620_00, 12, 620_00)
	sendToCar(t, h, "part", now, 200_00)
	paid, err := h.Recurring.Pay(t.Context(), recurring.Payment{ID: "bill", Due: utcOn(2026, 3, 12)})
	if err != nil {
		t.Fatal(err)
	}
	got := savedBill(t, h, "bill")
	if got.Amount != money.New(-620_00, "USD") || !got.NextDue.Equal(utcOn(2026, 4, 12)) || got.PaysAccountID != "car" {
		t.Errorf("the bill is %v, next on %v, and pays %q", got.Amount, got.NextDue, got.PaysAccountID)
	}
	sent := int64(0)
	for _, row := range transactionsOf(t, h) {
		if row.AccountID == "checking" && row.Source == domain.TxnSourceRecurring {
			sent += row.Amount.Amount
		}
	}
	if sent != -420_00 {
		t.Errorf("%d cents were paid, want the 420.00 that were left", sent)
	}
	if _, err := h.Kernel.Undo(t.Context(), paid.Receipt); err != nil {
		t.Fatal(err)
	}
	if got := savedBill(t, h, "bill"); got.Amount != money.New(-620_00, "USD") || !got.NextDue.Equal(utcOn(2026, 3, 12)) {
		t.Errorf("after Undo the bill is %v, next on %v", got.Amount, got.NextDue)
	}
}

// $620.00 to a loan at 7.4% lowers the debt by $520.10, because $99.90 of it is interest. The form had said
// that $99.90 of the bill were left, and the bill stayed without its link.
func TestAWholeLoanPaymentPaysTheBill(t *testing.T) {
	now := utcOn(2026, 3, 10).Add(12 * time.Hour)
	for _, c := range []struct{ send, left int64 }{{620_00, 0}, {700_00, 0}, {619_99, 1}, {200_00, 420_00}} {
		h := carHousehold(t, &now, 620_00, 12, 620_00)
		form, err := h.Accounts.TransferForm(t.Context(), "checking", "car")
		if err != nil || form.Bill == nil {
			t.Fatalf("%+v, %v", form.Bill, err)
		}
		move := accounts.Transfer{ID: "pay", FromAccountID: "checking", ToAccountID: "car", Amount: money.New(c.send, "USD"), Day: now, Bill: &form.Bill.BillDue}
		preview, err := h.Accounts.PreviewTransfer(t.Context(), move)
		if err != nil {
			t.Fatal(err)
		}
		if left := form.Bill.LeftAfter(move.Amount, preview.Arrives); left.Amount != c.left || preview.Arrives == preview.To.Change {
			t.Errorf("sending %d leaves %v, want %d; %v arrives and the debt changes by %v", c.send, left, c.left, preview.Arrives, preview.To.Change)
		}
		if _, err := h.Accounts.Transfer(t.Context(), move); err != nil {
			t.Fatal(err)
		}
		if got := savedBill(t, h, "bill").PaysAccountID; (got == "car") != (c.left == 0) {
			t.Errorf("after sending %d the bill pays %q", c.send, got)
		}
		after, err := h.Accounts.TransferForm(t.Context(), "checking", "car")
		if err != nil {
			t.Fatal(err)
		}
		want := accounts.TransferBill{BillDue: accounts.BillDue{ID: "recurring:bill", Day: utcOn(2026, 3, 12)}, Amount: money.New(c.left, "USD"), InDebt: money.New(c.left, "USD"), From: utcOn(2026, 2, 18)}
		if c.left == 0 {
			want.Day, want.From = utcOn(2026, 4, 12), utcOn(2026, 3, 21)
			want.Amount, want.InDebt = money.New(620_00, "USD"), money.New(620_00, "USD")
		}
		if after.Bill == nil && c.left != 0 || after.Bill != nil && *after.Bill != want {
			t.Errorf("after sending %d the form offers %+v, want %+v", c.send, after.Bill, want)
		}
	}
}

// openBills are the bills up to May that every page lists as still to be paid, by day.
func openBills(t *testing.T, h *Host) map[string]money.Money {
	t.Helper()
	ahead, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) ([]dues.Due, error) {
		book, err := dues.Read(r, h.Kernel.Now())
		if err != nil {
			return nil, err
		}
		return book.Ahead(utcOn(2026, 5, 31))
	})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]money.Money{}
	for _, due := range ahead {
		if due.BillID != "" {
			out[due.Day.Format("01-02")] = due.Amount
		}
	}
	return out
}

// euroHousehold has a loan in dollars and a bill of €500.00 for it, which is $625.00.
func euroHousehold(t *testing.T, now *time.Time, owed, least int64, rates map[string]float64) *Host { // float: rates as people enter them
	t.Helper()
	account := func(id, code string, amount int64) domain.Account {
		return domain.Account{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: code, OpeningBalance: money.New(amount, code)}
	}
	car := account("car", "USD", -owed)
	car.Class, car.Type, car.MinPayment, car.DueDayOfMonth = domain.ClassLiability, domain.TypeLoan, money.New(least, "USD"), 15
	h, _, _ := openLoanApp(t, func() time.Time { return *now }, []domain.Account{account("euros", "EUR", 10_000_00), account("dollars", "USD", 10_000_00), car}, nil, rates)
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.bill", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "bill", Label: "Car payment", Amount: money.New(-500_00, "EUR"), Cadence: domain.CadenceMonthly,
			NextDue: utcOn(2026, 3, 12), AccountID: "euros", PaysAccountID: "car", CreatedAt: utcOn(2026, 3, 1)})
	}}); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestTheRestOfABillInAnotherCurrency(t *testing.T) {
	now := utcOn(2026, 3, 10).Add(12 * time.Hour)
	eur, usd := func(minor int64) money.Money { return money.New(minor, "EUR") }, func(minor int64) money.Money { return money.New(minor, "USD") }
	rate := map[string]float64{"EUR": 1.25}
	for name, c := range map[string]struct {
		owed, least int64
		from        string
		sent        money.Money
		rates       map[string]float64
		// march and april are what Bills asks for, and nothing when there is no such line.
		march, april money.Money
	}{
		"$300.00 are left of the debt":              {400_00, 620_00, "dollars", usd(100_00), rate, eur(-240_00), money.Money{}},
		"$100.00 of $625.00":                        {16_200_00, 620_00, "dollars", usd(100_00), rate, eur(-420_00), eur(-500_00)},
		"€100.00 of €500.00":                        {16_200_00, 620_00, "euros", eur(100_00), rate, eur(-400_00), eur(-500_00)},
		"all of it in dollars":                      {16_200_00, 620_00, "dollars", usd(625_00), rate, money.Money{}, eur(-500_00)},
		"all of it in euros":                        {16_200_00, 620_00, "euros", eur(500_00), rate, money.Money{}, eur(-500_00)},
		"the smallest payment of the lender":        {16_200_00, 200_00, "dollars", usd(200_00), rate, eur(-340_00), eur(-500_00)},
		"in dollars without a rate, less than that": {16_200_00, 620_00, "dollars", usd(100_00), nil, eur(-500_00), eur(-500_00)},
		"in dollars without a rate":                 {16_200_00, 620_00, "dollars", usd(620_00), nil, money.Money{}, eur(-500_00)},
	} {
		t.Run(name, func(t *testing.T) {
			h := euroHousehold(t, &now, c.owed, c.least, c.rates)
			if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: "part", FromAccountID: c.from, ToAccountID: "car", Amount: c.sent, Day: now}); err != nil {
				t.Fatal(err)
			}
			got := openBills(t, h)
			if got["03-12"] != c.march || got["04-12"] != c.april && !c.april.IsZero() {
				t.Errorf("Bills lists %v, want %v and %v", got, c.march, c.april)
			}
			if c.march.IsZero() {
				return
			}
			form, err := h.Accounts.TransferForm(t.Context(), "euros", "car")
			if err != nil || form.Bill == nil || form.Bill.Amount != c.march.Abs() {
				t.Fatalf("the form offers %+v, %v", form.Bill, err)
			}
			if c.rates == nil {
				return
			}
			// Paying exactly that is all of it.
			move := accounts.Transfer{ID: "rest", FromAccountID: "euros", ToAccountID: "car", Amount: form.Bill.Amount, Day: now, Bill: &form.Bill.BillDue}
			if _, err := h.Accounts.Transfer(t.Context(), move); err != nil {
				t.Fatal(err)
			}
			if got := openBills(t, h); !got["03-12"].IsZero() || got["04-12"] != c.april {
				t.Errorf("after the rest Bills lists %v", got)
			}
		})
	}
}

// A bill of €100.00 is no payment of $620.00: the loan keeps its own line.
func TestABillInAnotherCurrencyThatIsTooSmallIsExtra(t *testing.T) {
	now := utcOn(2026, 3, 10).Add(12 * time.Hour)
	for _, c := range []struct {
		least int64
		want  map[string]money.Money
	}{
		{620_00, map[string]money.Money{"03-12": money.New(-500_00, "EUR")}},
		{625_01, map[string]money.Money{"03-12": money.New(-500_00, "EUR")}}, // a cent short is no extra bill
		{640_00, map[string]money.Money{"03-12": money.New(-500_00, "EUR"), "03-15": money.New(-640_00, "USD")}},
	} {
		h := euroHousehold(t, &now, 16_200_00, c.least, map[string]float64{"EUR": 1.25})
		got := openBills(t, h)
		for _, day := range []string{"03-12", "03-15"} {
			if got[day] != c.want[day] {
				t.Errorf("with a smallest payment of %d Bills lists %v on %s, want %v", c.least, got[day], day, c.want[day])
			}
		}
	}
}

// The lender asks for $200.00 and the household pays $700.00: the bill is open until those are paid.
func TestTheSmallestPaymentDoesNotCloseAHigherBill(t *testing.T) {
	now := utcOn(2026, 3, 10).Add(12 * time.Hour)
	h := carHousehold(t, &now, 200_00, 15, 700_00)
	form, err := h.Recurring.Form(t.Context(), "bill")
	if err != nil {
		t.Fatal(err)
	}
	form.PaysAccountID = "car"
	if _, err := h.Recurring.Edit(t.Context(), form); err != nil {
		t.Fatal(err)
	}
	for i, c := range []struct {
		day         time.Time
		sent        int64
		march, next int64
	}{
		{utcOn(2026, 3, 10), 200_00, 500_00, 700_00},
		{utcOn(2026, 3, 14), 100_00, 400_00, 700_00},
		{utcOn(2026, 3, 25), 400_00, 0, 700_00},
	} {
		now = c.day.Add(12 * time.Hour)
		offer, err := h.Accounts.TransferForm(t.Context(), "checking", "car")
		if err != nil || offer.Bill == nil || !offer.Bill.Day.Equal(utcOn(2026, 3, 12)) {
			t.Fatalf("on %s the form offers %+v, %v", c.day.Format(time.DateOnly), offer.Bill, err)
		}
		if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: fmt.Sprint("part", i), FromAccountID: "checking", ToAccountID: "car",
			Amount: money.New(c.sent, "USD"), Day: c.day, Bill: &offer.Bill.BillDue}); err != nil {
			t.Fatal(err)
		}
		if got := openBills(t, h); got["03-12"].Abs().Amount != c.march || got["04-12"].Abs().Amount != c.next {
			t.Errorf("after %s Bills lists %v, want %d and %d", c.day.Format(time.DateOnly), got, c.march, c.next)
		}
	}
}

// A payment that is made late pays the bill that was late, however somebody enters it. It had paid the next
// one as well: its due date was marked, so that nothing seemed to be missing there.
func TestALatePaymentPaysOneBill(t *testing.T) {
	for _, late := range []int{13, 17, 18, 20, 28, 31} {
		now := utcOn(2026, 3, late).Add(12 * time.Hour)
		for name, pay := range map[string]func(t *testing.T, h *Host, bill string){
			"with Pay in Bills": func(t *testing.T, h *Host, bill string) {
				if _, err := h.Recurring.Pay(t.Context(), recurring.Payment{ID: "bill", Due: utcOn(2026, 3, 12)}); err != nil {
					t.Fatal(err)
				}
			},
			"with a transfer for the bill": func(t *testing.T, h *Host, bill string) {
				form, err := h.Accounts.TransferForm(t.Context(), "checking", "car")
				if err != nil || form.Bill == nil || !form.Bill.Day.Equal(utcOn(2026, 3, 12)) {
					t.Fatalf("the form offers %+v, %v", form.Bill, err)
				}
				if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: "x", FromAccountID: "checking", ToAccountID: "car", Amount: money.New(620_00, "USD"), Day: now, Bill: &form.Bill.BillDue}); err != nil {
					t.Fatal(err)
				}
			},
			"with a plain transfer": func(t *testing.T, h *Host, bill string) { sendToCar(t, h, "x", now, 620_00) },
			"marked and entered": func(t *testing.T, h *Host, bill string) {
				if _, err := h.Recurring.MarkPaid(t.Context(), bill, utcOn(2026, 3, 12)); err != nil {
					t.Fatal(err)
				}
				sendToCar(t, h, "x", now, 620_00)
			},
		} {
			for _, own := range []bool{false, true} {
				if own && name == "with Pay in Bills" {
					continue
				}
				t.Run(fmt.Sprintf("%s on March %d, the debt's own bill %t", name, late, own), func(t *testing.T) {
					h := carHousehold(t, &now, 620_00, 12, 620_00)
					for _, day := range []time.Time{utcOn(2026, 1, 12), utcOn(2026, 2, 12)} {
						sendToCar(t, h, day.Format("01"), day, 620_00)
					}
					if own {
						if _, err := h.Recurring.Remove(t.Context(), "bill"); err != nil {
							t.Fatal(err)
						}
					}
					bill := "recurring:bill"
					if own {
						bill = "car"
					}
					pay(t, h, bill)
					if got := openBills(t, h); !got["03-12"].IsZero() || got["04-12"] != money.New(-620_00, "USD") {
						t.Errorf("Bills lists %v", got)
					}
				})
			}
		}
	}
}

// Paying April while March is open leaves March open.
func TestPayingTheNextBillLeavesTheLateOneOpen(t *testing.T) {
	now := utcOn(2026, 3, 20).Add(12 * time.Hour)
	h := carHousehold(t, &now, 620_00, 12, 620_00)
	if _, err := h.Recurring.Pay(t.Context(), recurring.Payment{ID: "bill", Due: utcOn(2026, 4, 12)}); err != nil {
		t.Fatal(err)
	}
	if got := openBills(t, h); got["03-12"] != money.New(-620_00, "USD") || !got["04-12"].IsZero() {
		t.Errorf("Bills lists %v", got)
	}
}

// A late bill that was paid in parts, the last one with Pay, had let go of the parts before it: they counted for
// the next bill as well, so $620.00 paid $932.50.
func TestTheLastPartOfALateBillKeepsTheOthers(t *testing.T) {
	for name, least := range map[string]int64{"the lender asks for the same": 620_00, "the lender asks for less": 200_00} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 3, 20).Add(12 * time.Hour)
			h := carHousehold(t, &now, least, 12, 620_00)
			if form, err := h.Recurring.Form(t.Context(), "bill"); err != nil {
				t.Fatal(err)
			} else {
				form.PaysAccountID = "car"
				if _, err := h.Recurring.Edit(t.Context(), form); err != nil {
					t.Fatal(err)
				}
			}
			sendToCar(t, h, "part", now, 312_50)
			now = utcOn(2026, 3, 25).Add(12 * time.Hour)
			if _, err := h.Recurring.Pay(t.Context(), recurring.Payment{ID: "bill", Due: utcOn(2026, 3, 12)}); err != nil {
				t.Fatal(err)
			}
			if got := openBills(t, h); !got["03-12"].IsZero() || got["04-12"] != money.New(-620_00, "USD") {
				t.Errorf("Bills lists %v, want all of April's", got)
			}
		})
	}
}

// With March and April both late, a transfer for March's bill had closed April's as well: March was marked, and
// the money counted for April, in whose days it came.
func TestATransferForTheOlderOfTwoLateBillsPaysThatOne(t *testing.T) {
	for _, day := range []int{13, 20, 28} {
		now := utcOn(2026, 4, day).Add(12 * time.Hour)
		h := carHousehold(t, &now, 620_00, 12, 620_00)
		for i, want := range []struct{ late, next string }{{"04-12", "05-12"}, {"", "05-12"}} {
			form, err := h.Accounts.TransferForm(t.Context(), "checking", "car")
			if err != nil || form.Bill == nil {
				t.Fatalf("%+v, %v", form.Bill, err)
			}
			if offered := utcOn(2026, time.Month(3+i), 12); !form.Bill.Day.Equal(offered) {
				t.Fatalf("on April %d the form offers the bill of %s, want %s", day, form.Bill.Day.Format(time.DateOnly), offered.Format(time.DateOnly))
			}
			if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{ID: fmt.Sprint("t", i), FromAccountID: "checking", ToAccountID: "car", Amount: money.New(620_00, "USD"), Day: now, Bill: &form.Bill.BillDue}); err != nil {
				t.Fatal(err)
			}
			got := openBills(t, h)
			if len(got) != 1 && want.late == "" || want.late != "" && got[want.late] != money.New(-620_00, "USD") || got[want.next] != money.New(-620_00, "USD") {
				t.Errorf("on April %d after transfer %d Bills lists %v, want %s and %s", day, i+1, got, want.late, want.next)
			}
		}
	}
}
