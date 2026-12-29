// SPDX-License-Identifier: MIT

package apphost

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// mortgageWithTaxes is a loan that asks for $1,500 on a day of the month, $200 of it for taxes and insurance.
func mortgageWithTaxes(t *testing.T, now *time.Time, due int, rows ...domain.Transaction) *Host {
	t.Helper()
	apr, part := 6.0, money.New(200_00, "USD")
	h, _, _ := openLoanApp(t, func() time.Time { return *now }, []domain.Account{
		{ID: "checking", Name: "Checking", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking,
			Currency: "USD", OpeningBalance: money.New(50_000_00, "USD")},
		{ID: "home", Name: "Mortgage", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassLiability, Type: domain.TypeMortgage,
			Currency: "USD", OpeningBalance: money.New(-200_000_00, "USD"), InterestRateAPR: &apr, MinPayment: money.New(1_500_00, "USD"), PaymentIncludes: &part, DueDayOfMonth: due},
	}, rows, nil)
	return h
}

func payMortgage(t *testing.T, h *Host, id string, day time.Time) {
	t.Helper()
	if _, err := h.Accounts.Transfer(t.Context(), accounts.Transfer{
		ID: id, FromAccountID: "checking", ToAccountID: "home", Amount: money.New(1_500_00, "USD"), Day: day,
	}); err != nil {
		t.Fatal(err)
	}
}

// taxesOf are the days with an entry for taxes and insurance, by what follows the loan in its id.
func taxesOf(t *testing.T, h *Host) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, row := range transactionsOf(t, h) {
		if key, ok := strings.CutPrefix(row.ID, repay.IncludedPrefix+"home-"); ok {
			if row.Amount.Amount != -200_00 {
				t.Errorf("%s is %v, want $200", row.ID, row.Amount)
			}
			out[key] = row.Date.Format("01-02")
		}
	}
	return out
}

// Two regular payments in one calendar month each contain taxes and insurance. Only the first one had an entry,
// so the loan came out $200 lower than it is, for good.
func TestTwoPaymentsInOneMonthBothContainTaxes(t *testing.T) {
	type step struct {
		id     string
		day    time.Time
		remove bool
	}
	pay := func(id string, month time.Month, day int) step { return step{id: id, day: utcOn(2026, month, day)} }
	for name, c := range map[string]struct {
		due   int
		steps []step
		want  map[string]string
	}{
		"ahead for the next month": {3, []step{pay("a", 3, 3), pay("b", 3, 30), pay("c", 5, 3)},
			map[string]string{"2026-03": "03-03", "2026-03-next": "03-30", "2026-05": "05-03"}},
		"late, and then on time": {28, []step{pay("a", 2, 28), pay("b", 4, 2), pay("c", 4, 28)},
			map[string]string{"2026-02": "02-28", "2026-04": "04-02", "2026-04-next": "04-28"}},
		"late and ahead on one day": {3, []step{pay("a", 2, 3), pay("b", 3, 30), pay("c", 3, 31), pay("d", 5, 3)},
			map[string]string{"2026-02": "02-03", "2026-03": "03-30", "2026-03-next": "03-31", "2026-05": "05-03"}},
		"something extra in April, which was paid in March": {3, []step{pay("a", 3, 3), pay("b", 3, 30), pay("c", 4, 3)},
			map[string]string{"2026-03": "03-03", "2026-03-next": "03-30"}},
		"the extra one is removed": {3, []step{pay("a", 3, 3), pay("b", 3, 30), pay("c", 4, 3), {id: "c", day: utcOn(2026, 4, 3), remove: true}},
			map[string]string{"2026-03": "03-03", "2026-03-next": "03-30"}},
		"the payment ahead is removed": {3, []step{pay("a", 3, 3), pay("b", 3, 30), {id: "b", day: utcOn(2026, 3, 30), remove: true}},
			map[string]string{"2026-03": "03-03"}},
		"late, ahead and further ahead": {24, []step{pay("a", 7, 24), pay("b", 9, 5), pay("c", 9, 15), pay("d", 9, 30), pay("e", 11, 24)},
			map[string]string{"2026-07": "07-24", "2026-09": "09-05", "2026-09-next": "09-15", "2026-09-next-2": "09-30", "2026-11": "11-24"}},
		"always at the end of the month before": {3, []step{pay("a", 2, 27), pay("b", 3, 31), pay("c", 4, 30)},
			map[string]string{"2026-02": "02-27", "2026-03": "03-31", "2026-04": "04-30"}},
	} {
		t.Run(name, func(t *testing.T) {
			now := utcOn(2026, 2, 1).Add(12 * time.Hour)
			h := mortgageWithTaxes(t, &now, c.due)
			for _, s := range c.steps {
				if now = s.day.Add(12 * time.Hour); !s.remove {
					payMortgage(t, h, s.id, s.day)
					continue
				}
				if _, err := h.Transactions.Remove(t.Context(), []transactions.Ref{refTo(t, h, transfer.RowID(s.id, "in"))}); err != nil {
					t.Fatal(err)
				}
			}
			if got := taxesOf(t, h); !maps.Equal(got, c.want) {
				t.Errorf("taxes and insurance %v, want %v", got, c.want)
			}
		})
	}
}

// What is shown before a payment is what is there after it, also for a second one in the month.
func TestThePreviewOfASecondPaymentHasItsTaxes(t *testing.T) {
	now := utcOn(2026, 3, 3).Add(12 * time.Hour)
	h := mortgageWithTaxes(t, &now, 3)
	payMortgage(t, h, "a", utcOn(2026, 3, 3))
	now = utcOn(2026, 3, 30).Add(12 * time.Hour)
	seen, err := h.Accounts.PreviewTransfer(t.Context(), accounts.Transfer{ID: "b", FromAccountID: "checking", ToAccountID: "home", Amount: money.New(1_500_00, "USD"), Day: utcOn(2026, 3, 30)})
	if err != nil {
		t.Fatal(err)
	}
	payMortgage(t, h, "b", utcOn(2026, 3, 30))
	// March 30 pays April 3: $1,500 minus $200 taxes minus $998.50 April interest (0.5% of $199,700) = $301.50.
	if seen.To.Change.Amount != 301_50 {
		t.Errorf("the loan changes by %v in the preview, want $301.50", seen.To.Change)
	}
	rows := transactionsOf(t, h)
	if at := slices.IndexFunc(rows, func(row domain.Transaction) bool { return row.ID == repay.IncludedPrefix+"home-2026-03-next" }); at < 0 {
		t.Error("the second payment has no taxes and insurance")
	}
}

// Entries that were booked before keep their ids and amounts, and old payments get no entry when something
// else changes. Two devices that save the same payment make the same second entry.
func TestASecondTaxesEntryLeavesOldOnesAlone(t *testing.T) {
	old := func(id string, day time.Time) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "home", Date: day, Amount: money.New(1_500_00, "USD"), TransferAccountID: "checking", TransferGroupID: id}
	}
	first := domain.Transaction{ID: repay.IncludedPrefix + "home-2026-03", AccountID: "home", Date: utcOn(2026, 3, 3), Amount: money.New(-200_00, "USD")}
	var seen [2]map[string]string
	for i := range seen {
		now := utcOn(2026, 5, 3).Add(12 * time.Hour)
		h := mortgageWithTaxes(t, &now, 3, old("a", utcOn(2026, 3, 3)), old("b", utcOn(2026, 3, 30)), first)
		payMortgage(t, h, "c", utcOn(2026, 5, 3))
		if got, want := taxesOf(t, h), map[string]string{"2026-03": "03-03", "2026-05": "05-03"}; !maps.Equal(got, want) {
			t.Fatalf("taxes and insurance %v after the payment of May, want %v", got, want)
		}
		now = utcOn(2026, 5, 30).Add(12 * time.Hour)
		payMortgage(t, h, "d", utcOn(2026, 5, 30))
		seen[i] = taxesOf(t, h)
	}
	if want := map[string]string{"2026-03": "03-03", "2026-05": "05-03", "2026-05-next": "05-30"}; !maps.Equal(seen[0], want) || !maps.Equal(seen[0], seen[1]) {
		t.Errorf("one device has %v and the other %v, want %v", seen[0], seen[1], want)
	}
}

// Lenders raise a payment when the taxes go up. The payments of the months before were smaller than the new one
// and counted as something extra, so all their taxes and insurance were gone and the loan was that much lower.
func TestARaisedPaymentLeavesTheTaxesOfEarlierMonths(t *testing.T) {
	now := utcOn(2026, 1, 3).Add(12 * time.Hour)
	h := mortgageWithTaxes(t, &now, 3)
	for month := time.January; month <= time.March; month++ {
		now = utcOn(2026, month, 3).Add(12 * time.Hour)
		payMortgage(t, h, month.String(), utcOn(2026, month, 3))
	}
	want := taxesOf(t, h)
	owed := func() money.Money {
		t.Helper()
		page := loanPage(t, h)
		if page.Loan == nil || page.Loan.Owed == nil {
			t.Fatal("nothing is known of the loan")
		}
		return *page.Loan.Owed
	}
	before := owed()
	form, err := h.Loans.Form(t.Context(), "home")
	if err != nil {
		t.Fatal(err)
	}
	raised, part := money.New(1_600_00, "USD"), money.New(300_00, "USD")
	edit := form.Edit
	edit.Payment, edit.Includes = &raised, &part
	seen, err := h.Loans.PreviewTerms(t.Context(), edit.Terms)
	if err != nil || seen.Months != 0 || !seen.OwedChange.IsZero() {
		t.Errorf("the preview changes %d months by %v (%v), want nothing", seen.Months, seen.OwedChange, err)
	}
	if _, err := h.Loans.SetTerms(t.Context(), edit); err != nil {
		t.Fatal(err)
	}
	if got := taxesOf(t, h); !maps.Equal(got, want) || owed() != before {
		t.Errorf("taxes and insurance %v and %v owed after the raise, before it %v and %v", got, owed(), want, before)
	}
	// A change to an old payment leaves the months after it as well.
	row := refTo(t, h, transfer.RowID("January", "in"))
	if _, err := h.Transactions.Remove(t.Context(), []transactions.Ref{row}); err != nil {
		t.Fatal(err)
	}
	delete(want, "2026-01")
	if got := taxesOf(t, h); !maps.Equal(got, want) {
		t.Errorf("taxes and insurance %v without the payment of January, want %v", got, want)
	}
}
