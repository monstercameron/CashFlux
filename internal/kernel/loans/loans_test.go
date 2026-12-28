// SPDX-License-Identifier: MIT

package loans_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

func percent(t *testing.T, v float64) *money.Rate {
	t.Helper()
	rate, err := money.Percent(v)
	if err != nil {
		t.Fatal(err)
	}
	return &rate
}

func with(account domain.Account, change func(*domain.Account)) domain.Account {
	change(&account)
	return account
}

func service(t *testing.T, accounts ...domain.Account) (*kerneltest.Fixture, loans.API) {
	t.Helper()
	f := household(t, accounts...)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 2})})
	}}); err != nil {
		t.Fatal(err)
	}
	return f, loans.New(f.Kernel)
}

func page(t *testing.T, api loans.API, view loans.View) loans.Page {
	t.Helper()
	got, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// published is the loan of the Consumer Financial Protection Bureau's sample closing disclosure,
// H-25(B): $162,000 at 3.875% for 30 years, $761.78 a month for the loan and $206.13 for taxes and
// insurance. https://www.consumerfinance.gov/rules-policy/regulations/1026/h/#25-B
func published() domain.Account {
	return domain.Account{ID: "house", Name: "House", Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
		OpeningBalance: usd(-162000_00), InterestRateAPR: ptr(3.875), TermMonths: 360, OriginationDate: on(7, 1),
		Institution: " Ficus Bank ", BalanceAsOf: on(6, 19)}
}

func TestAPublishedMortgage(t *testing.T) {
	_, api := service(t, published())
	got := page(t, api, loans.View{})
	loan := got.Loan
	if loan == nil || loan.State != loans.Ends || !loan.Facts.WorkedOut || loan.Facts.Left != 360 || !loan.Ends.Equal(time.Date(2056, 6, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("%+v", loan)
	}
	// The disclosure names no last payment. This one was worked out apart from the code.
	if loan.Payment != usd(761_78) || loan.Facts.LastPayment != usd(764_68) || loan.Facts.LastWhy != loans.LastRounding {
		t.Errorf("%v a month, published are $761.78; the last one is %v, %q", loan.Payment, loan.Facts.LastPayment, loan.Facts.LastWhy)
	}
	facts := loan.Facts
	if facts.Lender != "Ficus Bank" || facts.Includes != nil || *facts.Payment != loan.Payment || !facts.First.Equal(on(7, 1)) || facts.TermCount != 360 || !facts.TermEnds.Equal(loan.Ends) ||
		facts.Total != usd(162000_00+loan.Interest.Amount) || facts.Type != domain.TypeMortgage || !reflect.DeepEqual(facts.Rate, percent(t, 3.875)) {
		t.Errorf("facts %+v", facts)
	}
	if a := got.Answer; a.Case != loans.Ends || a.Loan != "House" || !a.Last.Equal(loan.Ends) || a.Interest.Amount != loan.Interest || !a.Payment.IsZero() || a.Count != 0 {
		t.Errorf("answer %+v", a)
	}
	if len(got.Concerns) != 0 || got.Gone || !got.CanEdit || !got.CanPay || !got.Today.Equal(on(6, 20)) {
		t.Errorf("page %+v", got)
	}
	if n := len(loan.Balances); n != 31 || loan.Balances[0] != (loans.DayAmount{Day: on(6, 20), Amount: usd(162000_00)}) || !loan.Balances[30].Amount.IsZero() {
		t.Errorf("%d balances", n)
	}
	if loan.Chosen != nil || loan.Place != 0 || len(loan.Stops) < 2 || len(loan.Stops) > 12 || loan.Stops[0].Effect != loans.Cheaper || !loan.Stops[0].Saves.IsZero() {
		t.Errorf("stops %+v", loan.Stops)
	}
	left, interest := int64(162000_00), int64(0)
	for _, year := range loan.Years {
		sum := int64(0)
		for _, m := range year.Months {
			if left -= m.Principal.Amount; m.Payment.Amount != m.Principal.Amount+m.Interest.Amount || m.Left.Amount != left || m.Day.Year() != year.Year {
				t.Errorf("%+v does not tie out", m)
			}
			sum += m.Interest.Amount
		}
		if year.Interest.Amount != sum || year.Left.Amount != left {
			t.Errorf("%d: %v and %v, want %d and %d", year.Year, year.Interest, year.Left, sum, left)
		}
		interest += sum
	}
	if left != 0 || interest != loan.Interest.Amount || len(loan.Years) != 31 || loan.Years[0].Months[0].Interest != usd(523_13) {
		t.Errorf("left %d after %d years, interest %d", left, len(loan.Years), interest)
	}
}

func TestAnExtraAmount(t *testing.T) {
	car := with(carLoan(), func(a *domain.Account) { a.BalanceAsOf = on(6, 19) })
	f, api := service(t, car)
	before := f.Store.Dump()
	plain := page(t, api, loans.View{AccountID: "car"}).Loan
	got := page(t, api, loans.View{AccountID: "car", Extra: "51.67"}).Loan
	c := got.Chosen
	if c == nil || c.Extra != usd(51_67) || c.Pays != usd(671_67) || c.Effect != loans.Sooner || c.Interest.Amount != plain.Interest.Amount-c.Saves.Amount || !c.Saves.IsPositive() ||
		!c.Ends.Before(plain.Ends) || c.Sooner == (loans.Span{}) || got.Ends != plain.Ends || got.Facts.Left != plain.Facts.Left {
		t.Errorf("chosen %+v of %+v", c, got.Row)
	}
	if at := got.Stops; at[got.Place].Extra.Amount > 51_67 || at[got.Place+1].Extra.Amount <= 51_67 {
		t.Errorf("place %d of %+v", got.Place, at)
	}
	if n := len(c.Balances); n == 0 || n >= len(got.Balances) || !c.Balances[n-1].Amount.IsZero() || len(got.Balances) != got.Facts.Left+1 {
		t.Errorf("%d and %d balances", n, len(got.Balances))
	}
	for i, stop := range append(got.Stops, *c) {
		if n := len(stop.Balances); n < 2 || stop.Balances[0] != got.Balances[0] || !stop.Balances[n-1].Day.Equal(stop.Ends) || !stop.Balances[n-1].Amount.IsZero() {
			t.Errorf("stop %d of %v goes along %+v", i, stop.Extra, stop.Balances)
		}
	}
	if !reflect.DeepEqual(got.Stops[0].Balances, got.Balances) {
		t.Error("the same amount has two pictures")
	}
	// $16,200.00 at 7.4 % cost $99.90 in the first month. The extra amount does not change this.
	want := loans.Month{Day: on(7, 5), Payment: usd(620_00), Includes: usd(0), Interest: usd(99_90), Principal: usd(520_10), Left: usd(15679_90)}
	if got.Next == nil || *got.Next != want || *got.Next != *plain.Next {
		t.Errorf("next %+v, want %+v", got.Next, want)
	}
	if years := got.Years; !years[len(years)-1].Months[len(years[len(years)-1].Months)-1].Day.Equal(c.Ends) {
		t.Errorf("the years are not those of the chosen amount")
	}
	// Half of $620 every two weeks is $620 more a year, and $51.67 a month.
	if w := got.TwoWeeks; w == nil || w.Half != usd(310_00) || w.MoreAYear != usd(620_00) || w.Extra != usd(51_67) || w.Saves != c.Saves || w.Sooner != c.Sooner {
		t.Errorf("two weeks %+v", w)
	}
	if all := page(t, api, loans.View{Extra: "99999999"}).Loan.Chosen; all.Extra != usd(16200_00) || !all.Ends.Equal(on(7, 5)) {
		t.Errorf("more than is owed: %+v", all)
	}
	for _, unclear := range []string{"0", "-5", "lots", "1.234", "90000000000000000000"} {
		if got := page(t, api, loans.View{Extra: unclear}).Loan; got.Chosen != nil {
			t.Errorf("%q is %+v", unclear, got.Chosen)
		}
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("looking changed something")
	}
}

func TestWhatIsSaidAboutOneLoan(t *testing.T) {
	never := with(carLoan(), func(a *domain.Account) { a.MinPayment = usd(99_90) })
	for name, tc := range map[string]struct {
		loan  domain.Account
		extra string
		want  loans.Answer
		check func(l *loans.Loan) bool
	}{
		"never": {loan: never, want: loans.Answer{Case: loans.NeverEnds, Loan: "Car loan", Payment: usd(99_90), MonthInterest: usd(99_90)},
			check: func(l *loans.Loan) bool {
				return l.Stops[0].Effect == loans.Still && l.Stops[0].Ends.IsZero() && l.TwoWeeks == nil && len(l.Balances) == 0 && len(l.Years) == 0 && l.Facts.Left == 0
			}},
		"never without the extra": {loan: never, extra: "500", want: loans.Answer{Case: loans.NeverEnds, Loan: "Car loan", Payment: usd(99_90), MonthInterest: usd(99_90)},
			check: func(l *loans.Loan) bool {
				return l.Chosen.Effect == loans.EndsNow && l.Chosen.Interest.IsPositive() && l.Chosen.Saves.IsZero() && len(l.Chosen.Balances) > 0 && len(l.Years) > 0
			}},
		"no rate": {loan: with(carLoan(), func(a *domain.Account) { a.InterestRateAPR = nil }), want: loans.Answer{Case: loans.NeedsRate, Loan: "Car loan"},
			check: func(l *loans.Loan) bool {
				return l.Facts.Rate == nil && len(l.Stops) == 0 && *l.Owed == usd(16200_00) && l.Payment == usd(620_00)
			}},
		"no payment": {loan: with(carLoan(), func(a *domain.Account) { a.MinPayment = money.Money{} }), want: loans.Answer{Case: loans.NeedsPayment, Loan: "Car loan"},
			check: func(l *loans.Loan) bool { return l.Facts.Payment == nil && l.Payment.IsZero() }},
		"no interest": {loan: with(carLoan(), func(a *domain.Account) { a.InterestRateAPR, a.MinPayment = ptr(0.0), usd(8100_00) }),
			want:  loans.Answer{Case: loans.Ends, Loan: "Car loan", Last: on(8, 5), Interest: kernel.Total{Amount: usd(0)}},
			check: func(l *loans.Loan) bool { return l.TwoWeeks == nil && l.Facts.LastPayment == usd(8100_00) }},
		"paid off": {loan: with(carLoan(), func(a *domain.Account) { a.OpeningBalance = usd(0) }), want: loans.Answer{Case: loans.PaidOff, Loan: "Car loan"},
			check: func(l *loans.Loan) bool { return l.Owed.IsZero() && len(l.Years) == 0 }},
	} {
		t.Run(name, func(t *testing.T) {
			_, api := service(t, tc.loan)
			got := page(t, api, loans.View{Extra: tc.extra})
			if !reflect.DeepEqual(got.Answer, tc.want) || !tc.check(got.Loan) {
				t.Errorf("answer %+v\nwant   %+v\nloan %+v", got.Answer, tc.want, got.Loan)
			}
		})
	}
}

func TestTheNextPaymentOfALoanThatNeverEnds(t *testing.T) {
	for payment, left := range map[int64]int64{99_90: 16200_00, 90_00: 16209_90} {
		_, api := service(t, with(carLoan(), func(a *domain.Account) { a.MinPayment = usd(payment) }))
		got := page(t, api, loans.View{}).Loan
		want := loans.Month{Day: on(7, 5), Payment: usd(payment), Includes: usd(0), Interest: usd(99_90), Principal: usd(payment - 99_90), Left: usd(left)}
		if got.State != loans.NeverEnds || got.Next == nil || *got.Next != want {
			t.Errorf("%s: %+v, want %+v", got.State, got.Next, want)
		}
		if still := got.Stops[0]; still.Effect != loans.Still || len(still.Balances) != 0 {
			t.Errorf("nothing extra %+v", still)
		}
	}
	_, api := service(t, with(carLoan(), func(a *domain.Account) { a.InterestRateAPR = nil }))
	if got := page(t, api, loans.View{}).Loan; got.State != loans.NeedsRate || got.Next != nil {
		t.Errorf("without a rate %+v", got.Next)
	}
}

func TestTooMuchWasPaid(t *testing.T) {
	f, api := service(t, with(carLoan(), func(a *domain.Account) { a.OpeningBalance, a.InterestRateAPR = usd(-600_00), nil }))
	change(t, f, pays("p", "car", on(6, 5), 620_00))
	got := page(t, api, loans.View{})
	if got.Answer.Case != loans.InFavor || got.Answer.Favor != usd(20_00) || len(got.PaidOff) != 1 || len(got.Loans) != 0 || !got.Loan.Owed.IsZero() {
		t.Errorf("%+v", got)
	}
}

func TestAPartOfThePaymentIsTaxes(t *testing.T) {
	house := with(published(), func(a *domain.Account) { a.MinPayment, a.PaymentIncludes = usd(967_91), ptr(usd(206_13)) })
	_, api := service(t, house)
	got := page(t, api, loans.View{}).Loan
	if got.Next.ToPay() != usd(967_91) {
		t.Errorf("all of the next payment is %v, want $967.91", got.Next.ToPay())
	}
	if got.Payment != usd(967_91) || got.Stops[1].Pays.Amount != 967_91+got.Stops[1].Extra.Amount || got.Years[0].Months[0].Payment != usd(761_78) || *got.Facts.Includes != usd(206_13) || got.Facts.WorkedOut {
		t.Errorf("%+v", got)
	}
}

func TestTheList(t *testing.T) {
	mine := func(id, name string, change func(*domain.Account)) domain.Account {
		return with(carLoan(), func(a *domain.Account) {
			a.ID, a.Name, a.OwnerID, a.BalanceAsOf = id, name, "sam", on(6, 19)
			change(a)
		})
	}
	accounts := []domain.Account{
		mine("late", "Late", func(a *domain.Account) { a.MinPayment = usd(300_00) }),
		mine("euro", "Euro", func(a *domain.Account) {
			a.Currency, a.OpeningBalance, a.MinPayment = "EUR", money.New(-1000_00, "EUR"), money.New(500_00, "EUR")
		}),
		mine("yen", "Yen", func(a *domain.Account) {
			a.Currency, a.OpeningBalance, a.MinPayment = "JPY", money.New(-90000, "JPY"), money.New(50000, "JPY")
			a.OwnerID = domain.GroupOwnerID
		}),
		mine("zero", "Zero", func(a *domain.Account) { a.OpeningBalance = usd(0) }),
		mine("hidden", "Hidden", func(a *domain.Account) { a.ExcludeFromNetWorth = true }),
		mine("bare", "Bare", func(a *domain.Account) { a.InterestRateAPR = nil }),
		mine("old", "Archived", func(a *domain.Account) { a.Archived = true }),
		mine("card", "Card", func(a *domain.Account) { a.Type = domain.TypeCreditCard }),
	}
	f, api := service(t, accounts...)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "sam", Name: "Sam"})
	names := func(rows []loans.Row) (out []string) {
		for _, row := range rows {
			out = append(out, row.Name)
		}
		return out
	}
	got := page(t, api, loans.View{})
	if !slices.Equal(names(got.Loans), []string{"Bare", "Yen", "Euro", "Hidden", "Late"}) || !slices.Equal(names(got.PaidOff), []string{"Zero"}) || got.Loan != nil || got.Member != "" {
		t.Errorf("loans %q, paid off %q, %+v", names(got.Loans), names(got.PaidOff), got.Loan)
	}
	if got.Owed.Amount != usd(16200_00*2+2000_00) || !slices.Equal(got.Owed.Missing, []string{"JPY"}) {
		t.Errorf("owed %+v", got.Owed)
	}
	late, euro := got.Loans[4], got.Loans[2]
	want := loans.Answer{Case: loans.SomeEnd, Known: 3, Count: 4, Last: late.Ends, Interest: kernel.Total{Amount: usd(late.Interest.Amount + 2*euro.Interest.Amount), Missing: []string{"JPY"}}}
	if !reflect.DeepEqual(got.Answer, want) {
		t.Errorf("answer %+v, want %+v", got.Answer, want)
	}
	if got := page(t, api, loans.View{MemberID: "sam"}); got.Member != "Sam" || len(got.Loans) != 5 {
		t.Errorf("Sam's %q", names(got.Loans))
	}
	if got := page(t, api, loans.View{MemberID: "none"}); got.Member != "" || !slices.Equal(names(got.Loans), []string{"Yen"}) || got.Loan == nil {
		t.Errorf("shared %q", names(got.Loans))
	}
	if got := page(t, api, loans.View{MemberID: "none", AccountID: "late"}); got.Loan == nil || got.Loan.Name != "Late" || got.Gone {
		t.Errorf("a named loan is hidden: %+v", got.Loan)
	}
	for _, id := range []string{"old", "card", "checking", "nobody"} {
		if got := page(t, api, loans.View{AccountID: id}); !got.Gone || got.Loan != nil || len(got.Loans) != 5 || got.Answer.Case != loans.SomeEnd {
			t.Errorf("%s: %+v", id, got)
		}
	}
}

func TestAnswersAboutTheList(t *testing.T) {
	second := func(change func(*domain.Account)) domain.Account {
		return with(carLoan(), func(a *domain.Account) { a.ID, a.Name = "boat", "Boat"; change(a) })
	}
	bare := func(a *domain.Account) { a.InterestRateAPR = nil }
	paid := func(a *domain.Account) { a.OpeningBalance = usd(0) }
	hidden := func(a *domain.Account) { a.ExcludeFromNetWorth = true }
	for name, tc := range map[string]struct {
		accounts []domain.Account
		want     loans.Case
		count    int
	}{
		"no loans":     {nil, "", 0},
		"all end":      {[]domain.Account{carLoan(), second(func(*domain.Account) {})}, loans.AllEnd, 2},
		"none ends":    {[]domain.Account{with(carLoan(), bare), second(bare)}, loans.NoneEnd, 2},
		"all paid off": {[]domain.Account{with(carLoan(), paid), second(paid)}, loans.AllPaidOff, 0},
		"all left out": {[]domain.Account{with(carLoan(), hidden), second(hidden)}, "", 0},
	} {
		_, api := service(t, tc.accounts...)
		if got := page(t, api, loans.View{}).Answer; got.Case != tc.want || got.Count != tc.count {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestConcerns(t *testing.T) {
	base := func(id string, change func(*domain.Account)) domain.Account {
		return with(carLoan(), func(a *domain.Account) {
			a.ID, a.Name, a.BalanceAsOf = id, "The "+id, on(6, 19)
			change(a)
		})
	}
	_, api := service(t,
		base("old", func(a *domain.Account) { a.BalanceAsOf = on(1, 2) }),
		base("open", func(a *domain.Account) { a.MinPayment = usd(50_00) }),
		// $16,200 at 0% with $620 for ten more payments leaves $10,000.
		base("term", func(a *domain.Account) {
			a.InterestRateAPR, a.TermMonths, a.OriginationDate = ptr(0.0), 12, on(5, 5)
		}),
		// 27 payments instead of 60.
		base("early", func(a *domain.Account) {
			a.InterestRateAPR, a.Type, a.TermMonths, a.OriginationDate = ptr(0.0), domain.TypeMortgage, 60, on(7, 5)
		}),
		base("fine", func(a *domain.Account) {
			a.InterestRateAPR, a.Type, a.TermMonths, a.OriginationDate, a.PaymentIncludes = ptr(0.0), domain.TypeMortgage, 60, on(7, 5), ptr(usd(0))
		}))
	want := []loans.Concern{
		{Kind: loans.StaysOpen, AccountID: "open", Loan: "The open", Payment: usd(50_00)},
		{Kind: loans.LeftAtTerm, AccountID: "term", Loan: "The term", Amount: usd(16200_00 - 10*620_00), Day: time.Date(2027, 4, 5, 0, 0, 0, 0, time.UTC)},
		{Kind: loans.EndsEarly, AccountID: "early", Loan: "The early", Payment: usd(620_00), Early: loans.Span{Years: 2, Months: 9}},
		{Kind: loans.OldBalance, AccountID: "old", Loan: "The old", Day: on(1, 2)},
	}
	if got := page(t, api, loans.View{}); !reflect.DeepEqual(got.Concerns, want) {
		t.Errorf("got  %+v\nwant %+v", got.Concerns, want)
	}
	if got := page(t, api, loans.View{AccountID: "open"}); len(got.Concerns) != 0 {
		t.Errorf("the answer says it already: %+v", got.Concerns)
	}
	if got := page(t, api, loans.View{AccountID: "early"}); len(got.Concerns) != 1 || got.Concerns[0].Kind != loans.EndsEarly {
		t.Errorf("%+v", got.Concerns)
	}
}

// Payments that were saved before their interest was booked took off too much.
func TestABalanceThatIsTooLow(t *testing.T) {
	f := kerneltest.New(t) // no reactions, so nothing is booked, as it was
	f.Clock.Set(time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f, kernel.Accounts, carLoan(), domain.Account{ID: "checking", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: usd(90000_00)})
	change(t, f, pays("p1", "car", on(5, 5), 620_00))
	change(t, f, pays("p2", "car", on(6, 5), 620_00))
	change(t, f, pays("more", "car", on(6, 7), 10_00))
	change(t, f, pays("later", "car", on(6, 25), 10_00))
	api := loans.New(f.Kernel)
	// The same as TestAPaymentBooksItsInterest: $99.90 and $96.69.
	got := page(t, api, loans.View{})
	if len(got.Concerns) != 1 || got.Concerns[0] != (loans.Concern{Kind: loans.WrongBalance, AccountID: "car", Loan: "Car loan", Amount: usd(99_90 + 96_69)}) {
		t.Errorf("%+v", got.Concerns)
	}
	charge := domain.Transaction{ID: "fee", AccountID: "car", Date: on(5, 31), Desc: "Interest", Amount: usd(-99_90)}
	change(t, f, []domain.Transaction{charge})
	if got := page(t, api, loans.View{}); len(got.Concerns) != 1 || got.Concerns[0].Amount != usd(96_69) {
		t.Errorf("with the lender's charge: %+v", got.Concerns)
	}
	kerneltest.Seed(t, f, kernel.Accounts, with(carLoan(), func(a *domain.Account) { a.BalanceAsOf = on(6, 7) }))
	if got := page(t, api, loans.View{}); len(got.Concerns) != 0 {
		t.Errorf("after the balance was confirmed: %+v", got.Concerns)
	}
	// An extra payment later in the same month as an already-confirmed payment must not raise a
	// false WrongBalance concern on Loans, matching bookShares's once-per-month booking rule.
	f2, api2 := service(t, with(carLoan(), func(a *domain.Account) { a.BalanceAsOf = on(5, 15) }))
	f2.Clock.Set(time.Date(2026, 5, 25, 12, 0, 0, 0, time.UTC))
	kerneltest.Seed(t, f2, kernel.Transactions, pays("pMay1", "car", on(5, 5), 620_00)...)
	change(t, f2, pays("pMay2", "car", on(5, 20), 100_00))
	if got := page(t, api2, loans.View{}); len(got.Concerns) != 0 {
		t.Errorf("extra payment in an already-confirmed month raised false concern: %+v", got.Concerns)
	}
}

func TestABalanceThatIsNotKnown(t *testing.T) {
	f, api := service(t, carLoan())
	f.Broken("an amount in another currency than its account", integrity.CheckCurrencyMismatch)
	kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{ID: "x", AccountID: "car", Date: on(5, 1), Amount: money.New(-5, "EUR")})
	got := page(t, api, loans.View{})
	if !reflect.DeepEqual(got.Answer, loans.Answer{Case: loans.Unknown, Loan: "Car loan"}) || got.Loan.Owed != nil || got.Loan.State != loans.Unknown || !got.Owed.Amount.IsZero() || len(got.Loans) != 1 {
		t.Errorf("%+v", got)
	}
}

func TestTheForm(t *testing.T) {
	bank := domain.Institution{ID: "bank", Name: "My Bank"}
	full := with(published(), func(a *domain.Account) {
		a.MinPayment, a.PaymentIncludes, a.DueDayOfMonth, a.InstitutionID = usd(967_91), ptr(usd(206_13)), 1, "bank"
	})
	f, api := service(t, full, with(carLoan(), func(a *domain.Account) { a.Archived = true }))
	kerneltest.Seed(t, f, kernel.Institutions, bank)
	got, err := api.Form(t.Context(), "house")
	want := loans.Form{Name: "House", Currency: "USD", Today: on(6, 20), Mortgage: true, CanEdit: true, Edit: loans.Edit{Stamp: got.Stamp, Terms: loans.Terms{AccountID: "house",
		Rate: percent(t, 3.875), Payment: ptr(usd(967_91)), Includes: ptr(usd(206_13)), DueDay: ptr(1), First: on(7, 1), Count: ptr(360)}}}
	if err != nil || got.Stamp == "" || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, %v", got, err)
	}
	if lender := page(t, api, loans.View{}).Loan.Facts.Lender; lender != "My Bank" {
		t.Errorf("lender %q", lender)
	}
	for _, id := range []string{"car", "checking", "nobody"} {
		if _, err := api.Form(t.Context(), id); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: %v", id, err)
		}
		if _, err := api.SetTerms(t.Context(), loans.Edit{Terms: loans.Terms{AccountID: id}}); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestSetTerms(t *testing.T) {
	bare := with(carLoan(), func(a *domain.Account) {
		a.InterestRateAPR, a.MinPayment, a.DueDayOfMonth, a.Notes = nil, money.Money{}, 0, "keep"
	})
	f, api := service(t, bare)
	open, err := api.Form(t.Context(), "car")
	if err != nil || open.Rate != nil || open.Payment != nil || open.DueDay != nil || open.Count != nil || !open.First.IsZero() {
		t.Fatalf("%+v, %v", open, err)
	}
	before := f.Store.Dump()
	if receipt, err := api.SetTerms(t.Context(), open.Edit); err != nil || receipt.Changed() {
		t.Errorf("nothing was typed: %+v, %v", receipt, err)
	}
	edit := open.Edit
	edit.Terms = loans.Terms{AccountID: "car", Rate: percent(t, 7.4), Payment: ptr(usd(620_00)), Includes: ptr(usd(0)), DueDay: ptr(31), First: on(1, 31), Count: ptr(48)}
	receipt, err := api.SetTerms(t.Context(), edit)
	if err != nil || !receipt.Changed() {
		t.Fatal(receipt, err)
	}
	account := kerneltest.All(t, f, kernel.Accounts)[0]
	want := with(bare, func(a *domain.Account) {
		a.InterestRateAPR, a.MinPayment, a.PaymentIncludes, a.DueDayOfMonth, a.TermMonths, a.OriginationDate = ptr(7.4), usd(620_00), ptr(usd(0)), 31, 48, on(1, 31)
	})
	if !reflect.DeepEqual(account, want) {
		t.Errorf("got  %+v\nwant %+v", account, want)
	}
	after := f.Store.Dump()
	if again, err := api.SetTerms(t.Context(), edit); err != nil || again.Changed() {
		t.Errorf("the same again: %+v, %v", again, err)
	}
	outdated := edit
	outdated.Count = ptr(50)
	if _, err := api.SetTerms(t.Context(), outdated); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("outdated: %v", err)
	}
	fresh, _ := api.Form(t.Context(), "car")
	bad := fresh.Edit
	bad.Rate, bad.Payment, bad.Includes, bad.DueDay, bad.Count = percent(t, 100.5), ptr(usd(0)), ptr(money.New(1, "EUR")), ptr(32), ptr(1201)
	wantProblems := []kernel.Problem{{Field: "rate", Code: loans.ProblemRate}, {Field: "payment", Code: loans.ProblemPayment},
		{Field: "includes", Code: loans.ProblemCurrency, Args: []any{"USD"}}, {Field: "dueDay", Code: loans.ProblemDueDay}, {Field: "count", Code: loans.ProblemCount}}
	if got := problems(t, api, bad); !reflect.DeepEqual(got, wantProblems) {
		t.Errorf("problems %+v", got)
	}
	for name, change := range map[string]func(*loans.Edit){
		"below zero":        func(e *loans.Edit) { e.Includes = ptr(usd(-1)) },
		"all of it":         func(e *loans.Edit) { e.Includes = ptr(usd(620_00)) },
		"without a payment": func(e *loans.Edit) { e.Payment = nil },
	} {
		bad := fresh.Edit
		change(&bad)
		if got := problems(t, api, bad); len(got) != 1 || got[0].Code != loans.ProblemIncludes {
			t.Errorf("%s: %+v", name, got)
		}
	}
	// money.MaxMinor boundary on payment and includes.
	for name, tc := range map[string]struct {
		change func(*loans.Edit)
		want   []kernel.Problem
	}{
		"payment too large": {
			change: func(e *loans.Edit) { e.Payment = ptr(usd(money.MaxMinor + 1)) },
			want:   []kernel.Problem{{Field: "payment", Code: loans.ProblemTooLarge}},
		},
		"includes too large": {
			change: func(e *loans.Edit) { e.Includes = ptr(usd(money.MaxMinor + 1)) },
			want:   []kernel.Problem{{Field: "includes", Code: loans.ProblemTooLarge}},
		},
		"both too large": {
			change: func(e *loans.Edit) {
				e.Payment = ptr(usd(money.MaxMinor + 1))
				e.Includes = ptr(usd(money.MaxMinor + 1))
			},
			want: []kernel.Problem{
				{Field: "payment", Code: loans.ProblemTooLarge},
				{Field: "includes", Code: loans.ProblemTooLarge},
			},
		},
	} {
		bad := fresh.Edit
		tc.change(&bad)
		if got := problems(t, api, bad); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
	}
	// Exact MaxMinor is accepted (then undone so subsequent assertions keep their baseline).
	atMax := fresh.Edit
	atMax.Payment, atMax.Includes = ptr(usd(money.MaxMinor)), ptr(usd(money.MaxMinor-1))
	maxReceipt, err := api.SetTerms(t.Context(), atMax)
	if err != nil {
		t.Fatalf("at MaxMinor: %v", err)
	}
	if _, err := f.Undo(t.Context(), maxReceipt); err != nil {
		t.Fatal(err)
	}
	fresh, _ = api.Form(t.Context(), "car")
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.SetTerms(t.Context(), fresh.Edit); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer: %v", err)
	}
	if got := page(t, api, loans.View{}); got.CanEdit || got.CanPay || got.Loan == nil {
		t.Errorf("a viewer sees %+v", got)
	}
	f.Identity.Become(domain.RoleOwner)
	full := errors.New("disk full")
	f.Store.FailCommits(full)
	fresh.Count = ptr(50)
	if _, err := api.SetTerms(t.Context(), fresh.Edit); !errors.Is(err, full) {
		t.Errorf("a full disk: %v", err)
	}
	f.Store.FailCommits(nil)
	if !reflect.DeepEqual(after, f.Store.Dump()) {
		t.Error("a refused change left something behind")
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Errorf("undo: %v", err)
	}
}

func problems(t *testing.T, api loans.API, edit loans.Edit) []kernel.Problem {
	t.Helper()
	_, err := api.SetTerms(t.Context(), edit)
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("%v is no list of problems", err)
	}
	return invalid.Problems
}

func TestEmptyHousehold(t *testing.T) {
	f := kerneltest.New(t)
	f.Clock.Set(time.Date(2026, 6, 20, 12, 0, 0, 0, time.UTC))
	api := loans.New(f.Kernel)
	got := page(t, api, loans.View{})
	if !got.Today.Equal(on(6, 20)) || !got.CanEdit || got.CanPay || got.Answer.Case != "" || len(got.Loans) != 0 || len(got.PaidOff) != 0 || got.Loan != nil || got.Gone || got.Owed.Amount != usd(0) {
		t.Errorf("owner: %+v", got)
	}
	if _, err := api.Form(t.Context(), "any"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("form: %v", err)
	}
	if _, err := api.SetTerms(t.Context(), loans.Edit{Terms: loans.Terms{AccountID: "any"}}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("set terms: %v", err)
	}
	f.Identity.Become(domain.RoleViewer)
	if got := page(t, api, loans.View{}); got.CanEdit || got.CanPay {
		t.Errorf("viewer: %+v", got)
	}
	if _, err := api.SetTerms(t.Context(), loans.Edit{Terms: loans.Terms{AccountID: "any"}}); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("viewer set terms: %v", err)
	}
}
