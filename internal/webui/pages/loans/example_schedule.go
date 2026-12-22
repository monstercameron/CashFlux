// SPDX-License-Identifier: MIT

package loans

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
)

// What a made-up loan comes to. The figures follow the rules in the kernel's contract, so that the
// slider, the years and the answer agree with each other. The proved calculation is the kernel's.

func (s sample) money(minor int64) money.Money { return money.New(minor, s.code) }

func (s sample) interest(owed int64) money.Money {
	month := s.Rate.Mul(exact(money.NewRate(1, 12)))
	return s.money(exact(month.Of(owed, money.RoundHalfAwayFromZero)))
}

// due returns the day of the payment after n others.
func (s sample) due(n int) time.Time {
	day := exampleDay.Day()
	if s.DueDay != nil {
		day = *s.DueDay
	} else if !s.First.IsZero() {
		day = s.First.Day()
	}
	if day > exampleDay.Day() {
		n--
	}
	month := time.Date(exampleDay.Year(), exampleDay.Month()+time.Month(n+1), 1, 0, 0, 0, 0, time.UTC)
	return month.AddDate(0, 0, min(day, month.AddDate(0, 1, -1).Day())-1)
}

// schedule returns the payments until nothing is owed, or none when that never happens. The last one of
// a term whose payment was worked out takes the rest.
func (s sample) schedule(payment int64) []loans.Month {
	var out []loans.Month
	term := 0
	if s.Payment == nil {
		term = s.termLeft()
	}
	for owed := s.owed; owed > 0; {
		interest := s.interest(owed).Amount
		if payment <= interest || len(out) == 1200 {
			return nil
		}
		principal := min(payment-interest, owed)
		if len(out)+1 == term {
			principal = owed
		}
		owed -= principal
		out = append(out, loans.Month{Day: s.due(len(out)), Payment: s.money(principal + interest), Interest: s.money(interest), Principal: s.money(principal), Left: s.money(owed)})
	}
	return out
}

func totalInterest(months []loans.Month) (sum int64) {
	for _, m := range months {
		sum += m.Interest.Amount
	}
	return sum
}

func between(earlier, later time.Time) loans.Span {
	months := max(0, 12*(later.Year()-earlier.Year())+int(later.Month()-earlier.Month()))
	return loans.Span{Years: months / 12, Months: months % 12}
}

// termLeft is how many of the agreed payments are to come.
func (s sample) termLeft() int {
	if s.Count == nil || s.First.IsZero() {
		return 0
	}
	past := 0
	for !s.First.AddDate(0, past, 0).After(exampleDay) {
		past++
	}
	return max(0, *s.Count-past)
}

// pays is what is paid each month, and whether it had to be worked out from the term.
func (s sample) pays() (payment int64, workedOut bool) {
	if s.Payment != nil {
		return s.Payment.Amount, false
	}
	left := s.termLeft()
	if left == 0 || s.Rate == nil {
		return 0, false
	}
	if s.Rate.Sign() == 0 {
		return exact(money.CeilDiv(s.owed, int64(left))), true
	}
	month := s.Rate.Mul(exact(money.NewRate(1, 12)))
	growth := exact(month.Add(exact(money.NewRate(1, 1))).Pow(left))
	share := exact(month.Mul(growth).Div(growth.Add(exact(money.NewRate(-1, 1)))))
	return max(exact(share.Of(s.owed, money.RoundHalfAwayFromZero)), s.interest(s.owed).Amount+1), true
}

func (s sample) state(payment int64) loans.Case {
	switch {
	case s.unknown:
		return loans.Unknown
	case s.owed < 0:
		return loans.InFavor
	case s.owed == 0:
		return loans.PaidOff
	case s.Rate == nil:
		return loans.NeedsRate
	case payment == 0:
		return loans.NeedsPayment
	case s.schedule(s.lowers(payment)) == nil:
		return loans.NeverEnds
	}
	return loans.Ends
}

// lowers is the part of a payment that pays interest and loan.
func (s sample) lowers(payment int64) int64 {
	if s.Includes != nil {
		return payment - s.Includes.Amount
	}
	return payment
}

func (s sample) loan(extra string) loans.Loan {
	payment, workedOut := s.pays()
	l := loans.Loan{Row: loans.Row{AccountID: s.AccountID, Name: s.name, State: s.state(payment), Payment: s.money(payment), Checked: s.checked, Old: s.checked.Before(exampleDay.AddDate(0, 0, -14)), LeftOut: s.leftOut}}
	l.Facts = loans.Facts{Lender: s.lender, Rate: s.Rate, Includes: s.Includes, First: s.First, WorkedOut: workedOut}
	setKind(&l.Facts.Type, s.kind)
	if s.DueDay != nil {
		l.Facts.DueDay = *s.DueDay
	}
	if payment > 0 {
		l.Facts.Payment = new(s.money(payment))
	}
	if s.Count != nil && !s.First.IsZero() {
		l.Facts.TermCount, l.Facts.TermEnds = *s.Count, s.First.AddDate(0, *s.Count-1, 0)
	}
	if !s.unknown {
		l.Owed = new(s.money(max(0, s.owed)))
	}
	if l.State == loans.InFavor {
		l.Favor = s.money(-s.owed)
	}
	if l.State != loans.Ends && l.State != loans.NeverEnds {
		return l
	}
	base := s.schedule(s.lowers(payment))
	if last := len(base) - 1; last >= 0 {
		l.Next = &base[0]
		l.Ends, l.Interest = base[last].Day, s.money(totalInterest(base))
		l.Facts.Left, l.Facts.LastPayment, l.Facts.Total = len(base), base[last].Payment, s.money(s.owed+totalInterest(base))
		if base[last].Payment.Amount != s.lowers(payment) {
			if l.Facts.LastWhy = loans.LastLeft; workedOut {
				l.Facts.LastWhy = loans.LastRounding
			}
		}
		l.TwoWeeks = s.twoWeeks(payment, base)
	}
	l.Balances, l.Years = s.balances(base), byYear(base)
	for _, amount := range s.stops(payment) {
		l.Stops = append(l.Stops, s.stop(payment, amount, base))
	}
	if amount, err := money.ParseMinor(extra, currency.Decimals(s.code)); err == nil && amount > 0 {
		amount = min(amount, s.owed)
		faster := s.schedule(s.lowers(payment) + amount)
		l.Chosen, l.Years = new(s.stop(payment, amount, base)), byYear(faster)
		for i, stop := range l.Stops {
			if stop.Extra.Amount <= amount {
				l.Place = i
			}
		}
	}
	return l
}

func (s sample) stops(payment int64) []int64 {
	unit := int64(1)
	for range currency.Decimals(s.code) {
		unit *= 10
	}
	for 2000*unit < payment {
		unit *= 10
	}
	if payment < 200*unit && unit >= 10 {
		unit /= 10
	}
	out := []int64{0}
	for _, round := range []int64{25, 50, 100, 150, 200, 300, 400, 500, 750, 1000, 1500} {
		if round*unit <= payment {
			out = append(out, round*unit)
		}
	}
	return out
}

func (s sample) stop(payment, extra int64, base []loans.Month) loans.Stop {
	out := loans.Stop{Extra: s.money(extra), Pays: s.money(payment + extra), Saves: s.money(0), Interest: s.money(0), Effect: loans.Still}
	months := s.schedule(s.lowers(payment) + extra)
	if len(months) == 0 {
		return out
	}
	out.Ends, out.Interest, out.Effect = months[len(months)-1].Day, s.money(totalInterest(months)), loans.EndsNow
	out.Balances = s.balances(months)
	if len(base) == 0 {
		return out
	}
	out.Saves, out.Sooner, out.Effect = s.money(totalInterest(base)-totalInterest(months)), between(out.Ends, base[len(base)-1].Day), loans.Sooner
	if out.Sooner == (loans.Span{}) {
		out.Effect = loans.Cheaper
	}
	return out
}

func (s sample) twoWeeks(payment int64, base []loans.Month) *loans.TwoWeeks {
	net := s.lowers(payment)
	half := (net + 1) / 2
	more := 26*half - 12*net
	stop := s.stop(payment, (more+6)/12, base)
	if !stop.Saves.IsPositive() {
		return nil
	}
	return &loans.TwoWeeks{Half: s.money(half), MoreAYear: s.money(more), Extra: stop.Extra, Saves: stop.Saves, Sooner: stop.Sooner}
}

func (s sample) balances(months []loans.Month) []loans.DayAmount {
	if len(months) == 0 {
		return nil
	}
	step := 1
	if len(months) > 120 {
		step = 12
	}
	out := []loans.DayAmount{{Day: exampleDay, Amount: s.money(s.owed)}}
	for i, m := range months {
		if (i+1)%step == 0 || i == len(months)-1 {
			out = append(out, loans.DayAmount{Day: m.Day, Amount: m.Left})
		}
	}
	return out
}

func byYear(months []loans.Month) []loans.Year {
	var out []loans.Year
	for _, m := range months {
		if n := len(out); n == 0 || out[n-1].Year != m.Day.Year() {
			out = append(out, loans.Year{Year: m.Day.Year(), Interest: money.New(0, m.Left.Currency)})
		}
		year := &out[len(out)-1]
		year.Months, year.Left = append(year.Months, m), m.Left
		year.Interest.Amount += m.Interest.Amount
	}
	return out
}

// concerns are what is worth a look about a loan. Only the list says that it stays open: about one
// loan the answer does.
func (s sample) concerns(l loans.Loan, list bool) []loans.Concern {
	var out []loans.Concern
	add := func(c loans.Concern) {
		c.AccountID, c.Loan = l.AccountID, l.Name
		out = append(out, c)
	}
	switch {
	case l.State == loans.NeverEnds && list:
		add(loans.Concern{Kind: loans.StaysOpen, Payment: l.Payment})
	case l.State != loans.Ends || l.Facts.TermEnds.IsZero() || l.Facts.WorkedOut:
	case l.Ends.After(l.Facts.TermEnds):
		left := s.schedule(s.lowers(l.Payment.Amount))[s.termLeft()-1].Left
		add(loans.Concern{Kind: loans.LeftAtTerm, Day: l.Facts.TermEnds, Amount: left})
	case s.kind == mortgage && s.Includes == nil && between(l.Ends, l.Facts.TermEnds).Years > 0:
		add(loans.Concern{Kind: loans.EndsEarly, Payment: l.Payment, Early: between(l.Ends, l.Facts.TermEnds)})
	}
	switch {
	case s.wrong > 0:
		add(loans.Concern{Kind: loans.WrongBalance, Amount: s.money(s.wrong)})
	case l.Old:
		add(loans.Concern{Kind: loans.OldBalance, Day: l.Checked})
	}
	return out
}
