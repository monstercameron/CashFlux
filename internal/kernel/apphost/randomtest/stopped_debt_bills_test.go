// SPDX-License-Identifier: MIT

package randomtest

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/health"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
)

// debtBill is a bill of a debt that is due on the 10th, and paid is money that went to that debt without naming a bill.
type debtBill struct {
	id, category string
	minor        int64
	added        time.Time
}
type paid struct {
	day   time.Time
	minor int64
}

// A payment to a debt is for the bills that there were on its day. When one of them stops, the months that are over stay as
// they were, and later payments are not for it.
func TestAPaymentToADebtIsForTheBillsOfItsDay(t *testing.T) {
	feb, mar, apr := time.February, time.March, time.April
	jan1 := in2026(time.January, 1)
	car := debtBill{"car", "transport", 1400_00, jan1}
	card := domain.Account{Type: domain.TypeCreditCard, DueDayOfMonth: 10, MinPayment: usd(1400_00)}
	for _, tt := range []struct {
		name  string
		debt  domain.Account
		bills []debtBill
		stops time.Time // the first bill, and then readded is added
		again *debtBill
		paid  []paid
		want  string // transport and rent in February, March and April
	}{
		{"a loan", domain.Account{Type: domain.TypeLoan}, []debtBill{car}, in2026(mar, 15), nil,
			[]paid{{in2026(feb, 10), 1400_00}, {in2026(apr, 10), 1400_00}}, "1400 0 | 0 0 | 0 0"},
		{"a loan with a payment of its own", domain.Account{Type: domain.TypeLoan, DueDayOfMonth: 10, MinPayment: usd(1400_00)}, []debtBill{car}, in2026(mar, 15), nil,
			[]paid{{in2026(feb, 10), 1400_00}, {in2026(apr, 10), 1400_00}}, "1400 0 | 0 0 | 0 0"},
		{"a card", domain.Account{Type: domain.TypeCreditCard}, []debtBill{car}, in2026(mar, 15), nil,
			[]paid{{in2026(feb, 10), 1400_00}, {in2026(apr, 10), 1400_00}}, "1400 0 | 0 0 | 0 0"},
		{"a card with a payment of its own", card, []debtBill{car}, in2026(mar, 15), nil,
			[]paid{{in2026(feb, 10), 1400_00}, {in2026(apr, 10), 1400_00}}, "1400 0 | 0 0 | 0 0"},
		{"paid on the day on which it stops", domain.Account{Type: domain.TypeLoan}, []debtBill{car}, in2026(mar, 10), nil,
			[]paid{{in2026(feb, 10), 1400_00}, {in2026(mar, 10), 1400_00}}, "1400 0 | 1400 0 | 0 0"},
		{"added again in another category", domain.Account{Type: domain.TypeLoan}, []debtBill{car}, in2026(mar, 15), &debtBill{"zcar", "rent", 1400_00, in2026(mar, 15)},
			[]paid{{in2026(feb, 10), 1400_00}, {in2026(apr, 10), 1400_00}}, "1400 0 | 0 0 | 0 1400"},
		{"added again with an id that sorts before the old one", domain.Account{Type: domain.TypeLoan}, []debtBill{car}, in2026(mar, 15), &debtBill{"acar", "rent", 1400_00, in2026(mar, 15)},
			[]paid{{in2026(feb, 10), 1400_00}, {in2026(apr, 10), 1400_00}}, "1400 0 | 0 0 | 0 1400"},
		{"added again and paid on that day", domain.Account{Type: domain.TypeLoan}, []debtBill{car}, in2026(mar, 10), &debtBill{"acar", "rent", 1400_00, in2026(mar, 10)},
			[]paid{{in2026(feb, 10), 1400_00}, {in2026(mar, 10), 1400_00}}, "1400 0 | 0 1400 | 0 0"},
		{"a card, added again", card, []debtBill{car}, in2026(mar, 15), &debtBill{"acar", "rent", 1400_00, in2026(mar, 15)},
			[]paid{{in2026(feb, 10), 1400_00}, {in2026(apr, 10), 1400_00}}, "1400 0 | 0 0 | 0 1400"},
		{"one of three", domain.Account{Type: domain.TypeLoan}, []debtBill{car, {"b", "rent", 200_00, jan1}, {"c", "rent", 100_00, jan1}}, in2026(mar, 1), nil,
			[]paid{{in2026(feb, 10), 1400_00}, {in2026(feb, 11), 200_00}, {in2026(feb, 12), 100_00}, {in2026(apr, 10), 200_00}, {in2026(apr, 11), 100_00}}, "1400 300 | 0 0 | 0 300"},
	} {
		for _, how := range stopWays {
			if how.name == "goes on" {
				continue
			}
			t.Run(tt.name+", "+how.name, func(t *testing.T) {
				f, bills, counted := debtBillHouse(t, tt.debt, tt.bills, tt.paid)
				f.Clock.Set(tt.stops.Add(12 * time.Hour))
				if err := how.stop(t, bills, "car", "Bill car"); err != nil {
					t.Fatal(err)
				}
				if tt.again != nil {
					kerneltest.Seed(t, f, kernel.Recurring, tt.again.record(in2026(apr, 10)))
				}
				f.Clock.Set(in2026(time.May, 5).Add(12 * time.Hour))
				if got := counted(); got != tt.want {
					t.Errorf("transport and rent count %s, by hand %s", got, tt.want)
				}
				if how.name == "cancelled" { // removing it later changes nothing: it stopped when it was cancelled
					if _, err := bills.Remove(t.Context(), "car"); err != nil {
						t.Fatal(err)
					}
					if got := counted(); got != tt.want {
						t.Errorf("once it is removed as well, transport and rent count %s, by hand %s", got, tt.want)
					}
				}
			})
		}
	}
}

// record is the bill as it is saved, when its next payment is due.
func (b debtBill) record(due time.Time) domain.Recurring {
	return domain.Recurring{ID: b.id, Label: "Bill " + b.id, Amount: usd(-b.minor), Cadence: domain.CadenceMonthly,
		NextDue: due, AccountID: "chk", PaysAccountID: "debt", CategoryID: b.category, CreatedAt: b.added}
}

// debtBillHouse is a household on May 5 with a debt, its bills and payments. counted says what the budgets for transport and
// rent count in February, March and April.
func debtBillHouse(t *testing.T, debt domain.Account, all []debtBill, paid []paid) (f *kerneltest.Fixture, bills recurring.API, counted func() string) {
	t.Helper()
	feb := in2026(time.February, 1)
	f, pages, bills := stoppedBillHouse(t, in2026(time.May, 5), in2026(time.February, 10), 5000_00, 0, false)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "rent", Name: "Rent", CategoryID: "rent", OwnerID: budgets.Shared,
		Scope: domain.ScopeShared, Period: domain.PeriodMonthly, Limit: usd(5000_00), EffectiveFrom: feb})
	debt.ID, debt.Name, debt.Class, debt.Currency, debt.OwnerID, debt.Scope = "debt", "Debt", domain.ClassLiability, "USD", budgets.Shared, domain.ScopeShared
	debt.LiabilitySign, debt.OpeningBalance = domain.LiabilityNegativeOwed, usd(-20000_00)
	kerneltest.Seed(t, f, kernel.Accounts, debt)
	for _, b := range all {
		kerneltest.Seed(t, f, kernel.Recurring, b.record(in2026(time.February, 10)))
	}
	for i, p := range paid {
		id := fmt.Sprintf("p%d", i)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: id, AccountID: "chk", TransferAccountID: "debt", TransferGroupID: id, Date: p.day, Payee: "Debt", Amount: usd(-p.minor)},
			domain.Transaction{ID: id + "in", AccountID: "debt", TransferAccountID: "chk", TransferGroupID: id, Date: p.day, Payee: "Checking", Amount: usd(p.minor)})
	}
	return f, bills, func() string {
		var out []string
		for month := time.February; month <= time.April; month++ {
			page, err := pages.Page(t.Context(), budgets.View{From: in2026(month, 1), To: in2026(month+1, 0)})
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, fmt.Sprintf("%d %d", budgetLine(t, page, "transport").PaidByTransfer.Amount/100, budgetLine(t, page, "rent").PaidByTransfer.Amount/100))
		}
		return strings.Join(out, " | ")
	}
}

// A bill that goes on again gets no payment from the time in which nobody waited for it, and keeps those from before that.
func TestADebtBillGoesOnAgain(t *testing.T) {
	feb, mar, apr := time.February, time.March, time.April
	jan1 := in2026(time.January, 1)
	car := debtBill{"car", "transport", 1400_00, jan1}
	each := []paid{{in2026(feb, 10), 1400_00}, {in2026(mar, 10), 1400_00}, {in2026(apr, 10), 1400_00}}
	own := domain.Account{Type: domain.TypeCreditCard, DueDayOfMonth: 10, MinPayment: usd(1400_00)}
	for _, tt := range []struct {
		name   string
		debt   domain.Account
		bills  []debtBill
		goesOn time.Time // the first bill, which stops on March 1
		paid   []paid
		want   string
	}{
		{"a loan", domain.Account{Type: domain.TypeLoan}, []debtBill{car}, in2026(apr, 5), each, "1400 0 | 0 0 | 1400 0"},
		{"a card with a payment of its own", own, []debtBill{car}, in2026(apr, 5), each, "1400 0 | 0 0 | 1400 0"},
		{"paid on the day on which it goes on", domain.Account{Type: domain.TypeLoan}, []debtBill{car}, in2026(apr, 10), each, "1400 0 | 0 0 | 1400 0"},
		{"after all payments", domain.Account{Type: domain.TypeLoan}, []debtBill{car}, in2026(time.May, 1), each, "1400 0 | 0 0 | 0 0"},
		{"one of two", domain.Account{Type: domain.TypeLoan}, []debtBill{car, {"b", "rent", 200_00, jan1}}, in2026(apr, 5),
			[]paid{{in2026(feb, 10), 1600_00}, {in2026(mar, 10), 200_00}, {in2026(apr, 10), 1600_00}}, "1400 200 | 0 200 | 1400 200"},
	} {
		for _, how := range stopWays {
			back := map[string]func(recurring.API) (kernel.Receipt, error){
				"paused":    func(bills recurring.API) (kernel.Receipt, error) { return bills.Pause(t.Context(), "car", false) },
				"cancelled": func(bills recurring.API) (kernel.Receipt, error) { return bills.Uncancel(t.Context(), "Bill car") },
			}[how.name]
			if back == nil {
				continue
			}
			t.Run(tt.name+", "+how.name, func(t *testing.T) {
				f, bills, counted := debtBillHouse(t, tt.debt, tt.bills, tt.paid)
				f.Clock.Set(in2026(mar, 1).Add(12 * time.Hour))
				if err := how.stop(t, bills, "car", "Bill car"); err != nil {
					t.Fatal(err)
				}
				f.Clock.Set(in2026(time.May, 5).Add(12 * time.Hour))
				stopped, dump := counted(), f.Store.Dump()
				f.Clock.Set(tt.goesOn.Add(12 * time.Hour))
				receipt, err := back(bills)
				if err != nil {
					t.Fatal(err)
				}
				f.Clock.Set(in2026(time.May, 5).Add(12 * time.Hour))
				if got := counted(); got != tt.want {
					t.Errorf("transport and rent count %s, by hand %s", got, tt.want)
				}
				if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(dump, f.Store.Dump()) || counted() != stopped {
					t.Errorf("undone, transport and rent count %s, before %s (%v)", counted(), stopped, err)
				}
			})
		}
	}
}

// February was over its limit because of a bill. Health says so on March 2, also when the bill has stopped by then.
func TestHealthKeepsAStoppedBillInTheMonthItRan(t *testing.T) {
	loan := domain.Recurring{ID: "rec-car", Label: "Car payment", Amount: usd(-1400_00), Cadence: domain.CadenceMonthly, NextDue: in2026(time.March, 10),
		AccountID: "chk", PaysAccountID: "loan", CategoryID: "transport", CreatedAt: in2026(time.January, 1)}
	spread := domain.Recurring{ID: "rec-car", Label: "Car payment", Amount: usd(-16800_00), Cadence: domain.CadenceYearly, NextDue: in2026(time.December, 10),
		AccountID: "chk", CategoryID: "transport", CreatedAt: in2026(time.January, 1), SmoothIntoBudgets: true}
	for name, bill := range map[string]domain.Recurring{"paid by transfer": loan, "put aside every month": spread} {
		for _, how := range stopWays {
			t.Run(name+", "+how.name, func(t *testing.T) {
				f, _, bills := stoppedBillHouse(t, in2026(time.March, 2), in2026(time.February, 10), 1300_00, 1400_00, false)
				kerneltest.Seed(t, f, kernel.Recurring, bill)
				if err := how.stop(t, bills, bill.ID, bill.Label); err != nil {
					t.Fatal(err)
				}
				page, err := health.New(f.Kernel).Page(t.Context())
				if err != nil {
					t.Fatal(err)
				}
				if page.Budgets == nil || page.Budgets.Kept != 0 || page.Budgets.Count != 1 {
					t.Errorf("Health says %+v, want 0 of 1 budgets kept", page.Budgets)
				}
			})
		}
	}
}
