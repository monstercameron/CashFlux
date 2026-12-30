// SPDX-License-Identifier: MIT

package loans

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/payoff"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// loan is one loan with its terms and either a lightweight summary (list view) or full schedule (detail view).
type loan struct {
	Row
	account domain.Account
	terms   repay.Terms
	summary payoff.Summary
	plan    payoff.Schedule
	hasPlan bool
	// bill is the bill that Payment comes from, when that is not the saved payment.
	bill string
}

func (b *books) loan(account domain.Account) (loan, error) {
	return b.readLoan(account, true)
}

func (b *books) loanSummary(account domain.Account) (loan, error) {
	return b.readLoan(account, false)
}

func (b *books) readLoan(account domain.Account, keepRows bool) (loan, error) {
	out := loan{account: account, hasPlan: keepRows}
	out.AccountID, out.Name, out.LeftOut = account.ID, account.Name, account.ExcludeFromNetWorth
	out.Checked, out.Old = b.Checked(account)
	out.Late = kernelread.LateOn(b.late, account.ID)
	amount := func(minor int64) money.Money { return money.New(minor, account.Currency) }
	each, bill := b.PaidEachMonth(account)
	out.Interest, out.Favor, out.Payment, out.bill = amount(0), amount(0), amount(max(0, each.Amount)), bill
	if _, known := b.Stated(account); !known {
		out.State = Unknown
		return out, nil
	}
	var err error
	if keepRows {
		out.terms, out.plan, err = b.TermsPlan(account)
	} else {
		out.terms, out.summary, err = b.TermsSummary(account)
	}
	if err != nil {
		return loan{}, err
	}
	owed := amount(out.terms.Owed)
	out.Owed, out.Favor = &owed, amount(out.terms.Favor)
	if out.terms.WorkedOut {
		out.Payment.Amount = out.terms.Payment + kernelread.Includes(account)
	}
	switch out.terms.Standing {
	case repay.PaidOff:
		if repay.StartsLater(account, b.Today) && len(b.Rows(account.ID)) == 0 {
			out.State = NotStarted
			out.Old = false
		} else {
			out.State = PaidOff
		}
	case repay.NotStarted:
		out.State = NotStarted
		out.Old = false
	case repay.InFavor:
		out.State = InFavor
	case repay.NeedsRate:
		out.State = NeedsRate
	case repay.NeedsPayment:
		out.State = NeedsPayment
	case repay.Never:
		out.State = NeverEnds
	default:
		out.State = Ends
		if keepRows {
			out.Ends, out.Interest.Amount = last(out.plan), out.plan.Interest
		} else {
			if out.summary.Clears && out.summary.Months > 0 {
				out.Ends = out.summary.LastDate
			}
			out.Interest.Amount = out.summary.Interest
		}
	}
	return out, nil
}

// last is the day of the last payment of a schedule, or zero when it does not end.
func last(plan payoff.Schedule) time.Time {
	if !plan.Clears || len(plan.Rows) == 0 {
		return time.Time{}
	}
	return plan.Rows[len(plan.Rows)-1].Date
}

func (l loan) amount(minor int64) money.Money { return money.New(minor, l.account.Currency) }

func (l loan) owes() bool { return l.State != PaidOff && l.State != InFavor && l.State != NotStarted }

func (b *books) page(view View) (Page, error) {
	out := Page{Today: b.Today, CanEdit: b.canEdit, SharedOnly: view.MemberID == sharedOnly}
	if view.MemberID != "" && view.MemberID != sharedOnly {
		at := slices.IndexFunc(b.members, func(m domain.Member) bool { return m.ID == view.MemberID })
		if at < 0 {
			return Page{}, kernel.ErrNotFound
		}
		out.Member = b.members[at].Name
	}
	var err error
	if b.late, err = b.Late(); err != nil {
		return Page{}, err
	}
	var listed []loan
	for _, account := range b.InUse {
		out.CanPay = out.CanPay || b.canEdit && !account.IsLiability() && transfer.CanReceive(account)
		if !account.IsInstallment() || !shows(view.MemberID, account) {
			continue
		}
		l, err := b.loanSummary(account)
		if err != nil {
			return Page{}, err
		}
		if err := b.yield(); err != nil {
			return Page{}, err
		}
		listed = append(listed, l)
	}
	// They come by name, and those without an end have no day.
	slices.SortStableFunc(listed, func(x, y loan) int { return x.Ends.Compare(y.Ends) })
	var owing []loan
	for _, l := range listed {
		if l.owes() {
			owing, out.Loans = append(owing, l), append(out.Loans, l.Row)
		} else if l.State == NotStarted {
			out.Loans = append(out.Loans, l.Row)
		} else {
			out.PaidOff = append(out.PaidOff, l.Row)
		}
	}
	if out.Owed, err = b.owed(owing); err != nil {
		return Page{}, err
	}
	var one *loan
	if view.AccountID != "" {
		account, found := b.find(view.AccountID)
		if out.Gone = !found; found {
			l, err := b.loan(account)
			if err != nil {
				return Page{}, err
			}
			one = &l
		}
	} else if len(listed) == 1 {
		l, err := b.loan(listed[0].account)
		if err != nil {
			return Page{}, err
		}
		one = &l
	}
	out.Late = b.lateOn(owing, one)
	if one == nil {
		if out.Concerns, err = b.concerns(owing, false); err != nil {
			return Page{}, err
		}
		out.Answer, err = b.answer(listed)
		return out, err
	}
	if out.Concerns, err = b.concerns([]loan{*one}, true); err != nil {
		return Page{}, err
	}
	if out.Answer, err = one.answer(); err != nil {
		return Page{}, err
	}
	if out.Loan, err = b.full(*one, view.Extra); err == nil && (one.State == Ends || one.State == NeverEnds) {
		out.Answer.Next = out.Loan.Facts.Next
	}
	return out, err
}

// lateOn are the late payments of one loan, or else of some.
func (b *books) lateOn(loans []loan, one *loan) []Late {
	if one != nil {
		return one.Late
	}
	var out []Late
	for _, late := range b.late {
		if slices.ContainsFunc(loans, func(l loan) bool { return l.AccountID == late.DebtID }) {
			out = append(out, late)
		}
	}
	return out
}

func (b *books) owed(loans []loan) (kernel.Total, error) {
	out := kernel.Total{Amount: money.Zero(b.Rates.Base)}
	for _, l := range loans {
		if l.LeftOut || l.State == Unknown {
			continue
		}
		if err := b.AddTo(&out, *l.Owed); err != nil {
			return kernel.Total{}, err
		}
	}
	return out, nil
}

// answer is what to say about several loans.
func (b *books) answer(loans []loan) (Answer, error) {
	counted, notStarted := 0, 0
	var earliest time.Time
	out := Answer{Interest: kernel.Total{Amount: money.Zero(b.Rates.Base)}}
	for _, l := range loans {
		if l.LeftOut {
			continue
		}
		counted++
		if l.State == NotStarted {
			notStarted++
			if start := dateutil.CalendarDayUTC(l.account.OriginationDate); !start.IsZero() && (earliest.IsZero() || start.Before(earliest)) {
				earliest = start
			}
			continue
		}
		if !l.owes() {
			continue
		}
		out.Count++
		if l.State != Ends {
			continue
		}
		out.Known++
		if l.Ends.After(out.Last) {
			out.Last = l.Ends
		}
		if err := b.AddTo(&out.Interest, l.Interest); err != nil {
			return Answer{}, err
		}
	}
	switch {
	case counted == 0:
		return Answer{}, nil
	case out.Count == 0:
		if notStarted > 0 {
			return Answer{Case: NotStarted, Last: earliest}, nil
		}
		return Answer{Case: AllPaidOff}, nil
	case out.Known == 0:
		return Answer{Case: NoneEnd, Count: out.Count}, nil
	case out.Known < out.Count:
		out.Case = SomeEnd
	default:
		out.Case = AllEnd
	}
	return out, nil
}

// answer is what to say about one loan.
func (l loan) answer() (Answer, error) {
	out := Answer{Case: l.State, Loan: l.Name}
	switch l.State {
	case Ends:
		out.Last, out.Interest.Amount = l.Ends, l.Interest
	case NeverEnds:
		interest, err := repay.Interest(l.terms.Owed, l.terms.APR, 1)
		if err != nil {
			return Answer{}, err
		}
		if short := l.plan.Short; short.Payment > 1 && l.terms.Payment > interest {
			interest, out.Short = short.Interest, payoff.PaymentDate(l.terms.First, l.terms.Day, short.Payment-1)
		}
		out.Payment, out.MonthInterest = l.Payment, l.amount(interest)
	case InFavor:
		out.Favor = l.Favor
	case NotStarted:
		out.Last = dateutil.CalendarDayUTC(l.account.OriginationDate)
	}
	return out, nil
}

// concerns are what needs a decision about loans, worst first. About one loan the answer already says
// that it stays open.
func (b *books) concerns(loans []loan, one bool) ([]Concern, error) {
	var open, wrong, term, early, old []Concern
	for _, l := range loans {
		c := Concern{AccountID: l.AccountID, Loan: l.Name}
		if l.State == NeverEnds && !one {
			c := c
			c.Kind, c.Payment = StaysOpen, l.Payment
			open = append(open, c)
		}
		missing := int64(0)
		if l.State != Unknown {
			var err error
			if missing, err = b.Unbooked(l.account); err != nil {
				return nil, err
			}
		}
		switch {
		case missing > 0:
			c := c
			c.Kind, c.Amount = WrongBalance, l.amount(missing)
			wrong = append(wrong, c)
		case l.Old && l.owes():
			c := c
			c.Kind, c.Day = OldBalance, l.Checked
			old = append(old, c)
		}
		if l.State != Ends || l.terms.WorkedOut || l.terms.TermEnds.IsZero() {
			continue
		}
		var left int64
		if l.hasPlan {
			left = l.terms.LeftAtTerm(l.plan)
		} else {
			left = l.summary.AtBalance
		}
		if left > 0 {
			c.Kind, c.Day, c.Amount = LeftAtTerm, l.terms.TermEnds, l.amount(left)
			term = append(term, c)
		} else if months := repay.Months(l.Ends, l.terms.TermEnds); months > 12 && l.account.Type == domain.TypeMortgage && l.account.PaymentIncludes == nil {
			c.Kind, c.Payment, c.Early = EndsEarly, l.Payment, Span(repay.SpanOf(months))
			early = append(early, c)
		}
	}
	return slices.Concat(open, wrong, term, early, old), nil
}

func rateOf(account domain.Account, today time.Time) (*money.Rate, error) {
	apr, known := account.RateAPROn(today)
	if !known {
		return nil, nil
	}
	rate, err := money.Percent(apr)
	return &rate, err
}

// nextRate is a rate of an account that begins after today.
func nextRate(account domain.Account, today time.Time) (*NextRate, error) {
	change, found := account.NextRateAfter(today)
	if !found {
		return nil, nil
	}
	rate, err := money.Percent(change.APR)
	return &NextRate{Rate: rate, From: change.From}, err
}

// nextRate is nextRate with the payment that is worked out again when that rate begins.
func (l loan) nextRate(today time.Time) (*NextRate, error) {
	out, err := nextRate(l.account, today)
	if err != nil || out == nil || !l.terms.WorkedOut || len(l.terms.Later) == 0 {
		return out, err
	}
	if at := l.terms.Later[0].Payment; at < len(l.plan.Rows) {
		payment, err := money.Add(l.plan.Rows[at-1].PaymentMinor, kernelread.Includes(l.account))
		if err != nil {
			return nil, err
		}
		if amount := l.amount(payment); amount != l.Payment {
			out.Payment = &amount
		}
	}
	return out, nil
}

func (b *books) facts(l loan) (Facts, error) {
	a := l.account
	out := Facts{
		Type: a.Type, Lender: b.lender(a), WorkedOut: l.terms.WorkedOut, Bill: l.bill, DueDay: a.DueDayOfMonth, Left: l.payments(),
		LastPayment: l.amount(0), Total: l.amount(l.plan.Paid), First: day(a.OriginationDate), TermCount: a.TermMonths, TermEnds: l.terms.TermEnds,
	}
	var err error
	if out.Rate, err = rateOf(a, b.Today); err != nil {
		return Facts{}, err
	}
	if out.Next, err = l.nextRate(b.Today); err != nil {
		return Facts{}, err
	}
	if l.Payment.IsPositive() {
		payment := l.Payment
		out.Payment = &payment
	}
	if a.PaymentIncludes != nil && a.PaymentIncludes.Amount >= 0 && a.PaymentIncludes.Currency == a.Currency {
		part := *a.PaymentIncludes
		out.Includes = &part
	}
	if out.Left > 0 {
		out.LastPayment.Amount = l.plan.Rows[len(l.plan.Rows)-1].PaymentMinor
	}
	why, err := l.terms.Last(l.plan)
	out.LastWhy = LastReason(why)
	return out, err
}

// day is a day as transactions store one, or zero for no day.
func day(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return dateutil.CalendarDayUTC(t)
}

// full is one loan with everything there is to say about it.
func (b *books) full(l loan, asked string) (*Loan, error) {
	out := &Loan{Row: l.Row}
	var err error
	if out.Facts, err = b.facts(l); err != nil {
		return nil, err
	}
	if l.State != Ends && l.State != NeverEnds {
		return out, nil
	}
	if out.Next, err = l.next(); err != nil {
		return nil, err
	}
	decimals := b.Rates.TwoDecimals.Decimals(l.account.Currency)
	for _, extra := range repay.Stops(l.terms.Payment, decimals) {
		if err := b.yield(); err != nil {
			return nil, err
		}
		stop, with, err := l.stop(extra)
		if err != nil {
			return nil, err
		}
		stop.Balances = l.balances(b.Today, with)
		out.Stops = append(out.Stops, stop)
	}
	plan := l.plan
	if extra, err := money.ParseMinor(asked, decimals); err == nil && extra > 0 {
		chosen, faster, err := l.stop(min(extra, l.terms.Owed))
		if err != nil {
			return nil, err
		}
		chosen.Balances = l.balances(b.Today, faster)
		out.Chosen, plan = &chosen, faster
		for i, stop := range out.Stops {
			if stop.Extra.Amount <= chosen.Extra.Amount {
				out.Place = i
			}
		}
	}
	out.Balances = l.balances(b.Today, l.plan)
	if plan.Clears {
		out.Years = l.years(plan)
	}
	if l.State == Ends {
		out.TwoWeeks, err = l.twoWeeks()
	}
	return out, err
}

// next is the next payment without anything extra.
func (l loan) next() (*Month, error) {
	if l.State == Ends {
		row := l.plan.Rows[0]
		parts := l.terms.Opened(row.PaymentMinor, row.InterestMinor, row.BalanceMinor)
		return l.opened(parts[0]), nil
	}
	interest, err := repay.Interest(l.terms.Owed, l.terms.APR, 1+l.terms.MoreMonths)
	if err != nil {
		return nil, err
	}
	if interest, err = money.Add(interest, l.terms.Restated); err != nil {
		return nil, err
	}
	pays, err := money.Sub(l.terms.Payment, l.terms.Ahead)
	if err != nil {
		return nil, err
	}
	left, err := money.Sub(l.terms.Owed, pays-interest)
	if err != nil {
		return nil, err
	}
	return l.opened(l.terms.Opened(pays, interest, left)[0]), nil
}

// opened is the first payment that is still to be made, with the taxes and insurance that are booked with it.
func (l loan) opened(part repay.DuePart) *Month {
	includes := l.terms.Includes
	if len(l.terms.Lines) > 0 {
		includes = l.terms.Lines[0].Includes
	}
	return &Month{Day: part.Day, Payment: l.amount(part.Paid), Includes: l.amount(includes), Interest: l.amount(part.Interest),
		Principal: l.amount(part.Paid - part.Interest), Left: l.amount(part.Left)}
}

func (l loan) month(row payoff.AmortRow) Month {
	return Month{Day: row.Date, Payment: l.amount(row.PaymentMinor), Includes: l.amount(0), Interest: l.amount(row.InterestMinor),
		Principal: l.amount(row.PrincipalMinor), Left: l.amount(row.BalanceMinor)}
}

// stop is what an extra amount does, with its schedule.
func (l loan) stop(extra int64) (Stop, payoff.Schedule, error) {
	plan, err := l.terms.With(extra)
	if err != nil {
		return Stop{}, payoff.Schedule{}, err
	}
	pays, err := money.Add(l.Payment.Amount, extra)
	if err != nil {
		return Stop{}, payoff.Schedule{}, err
	}
	out := Stop{Extra: l.amount(extra), Pays: l.amount(pays), Interest: l.amount(0), Saves: l.amount(0)}
	effect, sooner, saves, err := repay.Compare(repay.Outcome{Last: l.Ends, Interest: l.plan.Interest}, repay.Outcome{Last: last(plan), Interest: plan.Interest})
	if err != nil {
		return Stop{}, payoff.Schedule{}, err
	}
	out.Ends, out.Sooner, out.Saves.Amount = last(plan), Span(sooner), max(0, saves)
	switch effect {
	case repay.Sooner:
		out.Effect = Sooner
	case repay.EndsNow:
		out.Effect = EndsNow
	case repay.Still:
		out.Effect = Still
		return out, plan, nil
	default:
		out.Effect = Cheaper
	}
	out.Interest.Amount = plan.Interest
	return out, plan, nil
}

func (l loan) twoWeeks() (*TwoWeeks, error) {
	halves, err := repay.EveryTwoWeeks(l.terms.Payment)
	if err != nil {
		return nil, err
	}
	stop, _, err := l.stop(halves.Extra)
	if err != nil || !stop.Saves.IsPositive() {
		return nil, err
	}
	return &TwoWeeks{Half: l.amount(halves.Half), MoreAYear: l.amount(halves.MoreAYear), Extra: stop.Extra, Sooner: stop.Sooner, Saves: stop.Saves}, nil
}

// balances are what is owed today and after each payment, or after every twelfth of a long schedule.
func (l loan) balances(today time.Time, plan payoff.Schedule) []DayAmount {
	if !plan.Clears {
		return nil
	}
	const most, every = 120, 12
	out := []DayAmount{{Day: today, Amount: *l.Owed}}
	for i, row := range plan.Rows {
		if !row.Date.After(today) {
			continue
		}
		if len(plan.Rows) <= most || (i+1)%every == 0 || i == len(plan.Rows)-1 {
			out = append(out, DayAmount{Day: row.Date, Amount: l.amount(row.BalanceMinor)})
		}
	}
	return out
}

// rows are the payments of a schedule. The due dates that are open now have each their own.
func (l loan) rows(plan payoff.Schedule) []payoff.AmortRow {
	if len(plan.Rows) == 0 || len(l.terms.Lines) < 2 {
		return plan.Rows
	}
	first := plan.Rows[0]
	var out []payoff.AmortRow
	for _, part := range l.terms.Opened(first.PaymentMinor, first.InterestMinor, first.BalanceMinor) {
		out = append(out, payoff.AmortRow{Date: part.Day, PaymentMinor: part.Paid, PrincipalMinor: part.Paid - part.Interest, InterestMinor: part.Interest, BalanceMinor: part.Left})
	}
	return append(out, plan.Rows[1:]...)
}

// payments is how many payments are left.
func (l loan) payments() int { return len(l.rows(l.plan)) }

// years are the payments by calendar year. Their interest is part of the schedule's, so it fits.
func (l loan) years(plan payoff.Schedule) []Year {
	var out []Year
	for _, row := range l.rows(plan) {
		if len(out) == 0 || out[len(out)-1].Year != row.Date.Year() {
			out = append(out, Year{Year: row.Date.Year(), Interest: l.amount(0)})
		}
		year := &out[len(out)-1]
		year.Interest.Amount += row.InterestMinor
		year.Left = l.amount(row.BalanceMinor)
		year.Months = append(year.Months, l.month(row))
	}
	return slices.Clip(out)
}
