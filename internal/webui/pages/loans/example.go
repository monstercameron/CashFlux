// SPDX-License-Identifier: MIT

package loans

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Example answers with made-up loans, so that the view can be built and looked at before the kernel
// has the area. Only the preview shows it, and it goes away with the first real answer.
//
// ?member= shows other households: "maya" has four loans that all end, "jonas" a single one, "robin"
// loans that are paid off, and "sam" none.
func Example() loans.API {
	debt := func(id, member, name, lender string, kind string, owed int64, code string, percent float64, payment int64) sample {
		s := sample{name: name, members: member, lender: lender, kind: kind, code: code, owed: owed, checked: exampleDay.AddDate(0, 0, -4)}
		s.AccountID = id
		if percent >= 0 {
			s.Rate = new(exact(money.Percent(percent)))
		}
		if payment > 0 {
			s.Payment = new(money.New(payment, code))
		}
		return s
	}
	car := debt("car", "maya jonas", "Car loan", "Redwood Credit Union", loan, 16_200_00, "USD", 7.4, 620_00)
	car.DueDay = new(1)
	student := debt("student", "maya", "Student loan", "", loan, 31_150_00, "USD", 5.5, 420_00)
	student.First, student.Count = time.Date(2023, 2, 1, 0, 0, 0, 0, time.UTC), new(120)
	house := debt("house", "maya", "Mortgage", "First Harbor Bank", mortgage, 213_480_00, "USD", 4.1, 1_480_00)
	house.First, house.Count, house.checked = time.Date(2019, 9, 1, 0, 0, 0, 0, time.UTC), new(360), exampleDay.AddDate(0, 0, -50)
	lake := debt("lake", "", "Mortgage on the summer house by the lake, together with the neighbors", "Kantonalbank am See", mortgage, 1_250_000_00, "CHF", 1.85, 8_400_00)
	lake.Includes = new(money.New(650_00, "CHF"))
	boat := debt("boat", "", "Boat", "", personal, 4_350_000, "ISK", 9.25, 96_000)
	boat.leftOut = true
	roof := debt("roof", "", "New roof", "", personal, 9_400_00, "USD", 6.875, 0)
	roof.First, roof.Count = time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC), new(60)
	tools := debt("tools", "", "Workshop tools", "", loan, 3_100_00, "USD", 5, 150_00)
	tools.wrong = 84_10
	old := debt("old", "", "Loan from before the move", "", loan, 0, "USD", 4, 100_00)
	old.unknown = true
	kitchen := debt("kitchen", "robin", "Kitchen", "", personal, -50_00, "USD", 5, 210_00)
	return &example{loans: []sample{
		debt("store", "", "Furniture store", "", loan, 2_000_00, "USD", 29.9, 45_00),
		debt("aunt", "", "Loan from an aunt", "", loan, 7_500_00, "USD", -1, 250_00),
		debt("course", "", "Evening course", "", loan, 1_840_00, "USD", 3, 0), old, tools, roof,
		debt("family", "maya", "Family loan", "", loan, 5_600_00, "USD", 0, 200_00), car, student, house, lake, boat,
		debt("first", "robin", "First car", "", loan, 0, "USD", 6, 200_00), kitchen,
	}}
}

var exampleDay = time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)

// sample is one made-up loan. wrong is what its payments took off too much.
type sample struct {
	loans.Terms
	name, members, lender, code string
	kind                        string
	owed, wrong                 int64
	checked                     time.Time
	unknown, leftOut            bool
}

type example struct {
	mu    sync.Mutex
	loans []sample
}

// The kinds of loans.
const loan, personal, mortgage = "loan", "personal_loan", "mortgage"

// setKind gives a kind to a field of the kernel's own type.
func setKind[T ~string](field *T, kind string) { *field = T(kind) }

// exact leaves out the error of a figure that is known to fit, as all of the examples do.
func exact[T any](value T, _ error) T { return value }

func (e *example) Page(_ context.Context, view loans.View) (loans.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	page := loans.Page{Today: exampleDay, CanEdit: true, CanPay: true}
	page.Owed.Amount, page.Answer.Interest.Amount = money.New(0, "USD"), money.New(0, "USD")
	if view.MemberID != "" && view.MemberID != "none" {
		page.Member = strings.ToUpper(view.MemberID[:1]) + view.MemberID[1:]
	}
	var all []loans.Loan
	for _, s := range e.loans {
		if page.Member != "" && !slices.Contains(strings.Fields(s.members), view.MemberID) {
			continue
		}
		loan := s.loan("")
		all = append(all, loan)
		if loan.State == loans.PaidOff || loan.State == loans.InFavor {
			page.PaidOff = append(page.PaidOff, loan.Row)
			continue
		}
		page.Loans = append(page.Loans, loan.Row)
		count(&page, loan.Row)
		page.Concerns = append(page.Concerns, s.concerns(loan, true)...)
	}
	if len(page.Loans) == 0 && len(all) > 0 {
		page.Answer.Case = loans.AllPaidOff
	}
	if view.AccountID == "" && len(all) == 1 {
		view.AccountID = all[0].AccountID
	}
	if view.AccountID != "" {
		s := e.find(view.AccountID)
		if page.Gone = s == nil; !page.Gone {
			loan := s.loan(view.Extra)
			page.Loan, page.Concerns = &loan, s.concerns(loan, false)
			page.Answer = loans.Answer{Case: loan.State, Loan: loan.Name, Last: loan.Ends, Interest: kernel.Total{Amount: loan.Interest}, Payment: loan.Payment, Favor: loan.Favor}
			if loan.Owed != nil && s.Rate != nil {
				page.Answer.MonthInterest = s.interest(loan.Owed.Amount)
			}
		}
	}
	rank := []loans.ConcernKind{loans.StaysOpen, loans.WrongBalance, loans.LeftAtTerm, loans.EndsEarly, loans.OldBalance}
	slices.SortStableFunc(page.Concerns, func(a, b loans.Concern) int { return slices.Index(rank, a.Kind) - slices.Index(rank, b.Kind) })
	slices.SortStableFunc(page.Loans, func(a, b loans.Row) int { return a.Ends.Compare(b.Ends) })
	return page, nil
}

// count adds a loan to the answer about all of them. A franc is worth 1.10 dollars, and nobody said
// what a króna is worth.
func count(page *loans.Page, row loans.Row) {
	if row.LeftOut {
		return
	}
	a := &page.Answer
	dollars := map[string]money.Rate{"USD": exact(money.NewRate(1, 1)), "CHF": exact(money.NewRate(11, 10))}
	add := func(to *kernel.Total, m money.Money) {
		rate, known := dollars[m.Currency]
		if !known {
			to.Missing = []string{m.Currency}
			return
		}
		to.Amount.Amount += exact(rate.Of(m.Amount, money.RoundHalfAwayFromZero))
	}
	a.Count++
	if row.Owed != nil {
		add(&page.Owed, *row.Owed)
	}
	if row.State == loans.Ends {
		a.Known++
		add(&a.Interest, row.Interest)
		if row.Ends.After(a.Last) {
			a.Last = row.Ends
		}
	}
	switch a.Known {
	case 0:
		a.Case = loans.NoneEnd
	case a.Count:
		a.Case = loans.AllEnd
	default:
		a.Case = loans.SomeEnd
	}
}

func (e *example) find(id string) *sample {
	if i := slices.IndexFunc(e.loans, func(s sample) bool { return s.AccountID == id }); i >= 0 {
		return &e.loans[i]
	}
	return nil
}

func (e *example) Form(_ context.Context, id string) (loans.Form, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.find(id)
	if s == nil {
		return loans.Form{}, kernel.ErrNotFound
	}
	return loans.Form{Edit: loans.Edit{Terms: s.Terms}, Name: s.name, Currency: s.code, Today: exampleDay, Mortgage: s.kind == mortgage, CanEdit: true}, nil
}

func (e *example) PreviewTerms(_ context.Context, terms loans.Terms) (loans.TermsPreview, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.find(terms.AccountID)
	if s == nil {
		return loans.TermsPreview{}, kernel.ErrNotFound
	}
	return loans.TermsPreview{OwedChange: money.Zero(s.code)}, nil
}

func (e *example) SetTerms(_ context.Context, edit loans.Edit) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := e.find(edit.AccountID)
	if s == nil {
		return kernel.Receipt{}, kernel.ErrNotFound
	}
	var problems kernel.Problems
	if edit.Payment != nil && !edit.Payment.IsPositive() {
		problems.Add("payment", loans.ProblemPayment)
	}
	if edit.DueDay != nil && (*edit.DueDay < 1 || *edit.DueDay > 31) {
		problems.Add("dueDay", loans.ProblemDueDay)
	}
	if err := problems.Err(); err != nil {
		return kernel.Receipt{}, err
	}
	s.Terms = edit.Terms
	return kernel.Receipt{}, nil
}

func (e *example) UseEstimate(context.Context, string, time.Time) (kernel.Receipt, error) {
	return kernel.Receipt{}, nil
}
