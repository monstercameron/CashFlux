// SPDX-License-Identifier: MIT

package credit

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/carduse"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
)

const (
	pastMonths = 12
	sharedOnly = "none" // the member of a view that shows only what is shared
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the credit area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		debts, err := kernelread.ReadDebts(r, s.k.Now())
		if err != nil {
			return Page{}, err
		}
		out := Page{Today: debts.Today, CanEdit: s.k.Allows(kernel.EditRecords)}
		out.CanPay = out.CanEdit
		if view.MemberID != "" && view.MemberID != sharedOnly {
			member, err := kernel.Require(r, kernel.Members, view.MemberID)
			if err != nil {
				return Page{}, err
			}
			out.Member = member.Name
		}
		cards, err := read(debts, view.MemberID)
		if err != nil || len(cards) == 0 {
			return out, err
		}
		for i := range cards {
			if err := cards[i].due(debts); err != nil {
				return Page{}, err
			}
			out.Cards = append(out.Cards, cards[i].Card)
		}
		if out.Answer, err = answer(debts, cards); err != nil {
			return Page{}, err
		}
		if err := payments(debts, cards, &out); err != nil {
			return Page{}, err
		}
		out.Concerns = slices.Concat(overLimit(cards), out.Concerns)
		if out.Answer.Case != Unknown {
			out.History, err = history(debts, cards)
		}
		return out, err
	})
}

// card is a card with what the totals need of it.
type card struct {
	Card
	account domain.Account
	// counted says that the card has a balance, a limit and an exchange rate. The amounts below are in
	// the base currency and only there then.
	counted            bool
	limit, pay, excess int64
}

// read returns the cards of a view in the order of the page.
func read(debts *kernelread.Debts, memberID string) ([]card, error) {
	var out []card
	for _, account := range debts.InUse {
		if account.Type != domain.TypeCreditCard || !account.InViewOf(memberID) {
			continue
		}
		c, err := one(debts, account)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	// They come by name, which decides between equals.
	slices.SortStableFunc(out, func(x, y card) int {
		switch {
		case x.counted && y.counted:
			return cmp.Compare(y.Percent, x.Percent)
		case x.counted:
			return -1
		case y.counted:
			return 1
		default:
			return 0
		}
	})
	return out, nil
}

func one(debts *kernelread.Debts, account domain.Account) (card, error) {
	c := card{Card: Card{AccountID: account.ID, Name: account.Name, Target: carduse.Target}, account: account}
	if account.StatementDay > 0 {
		c.Closes = bills.NextDue(account.StatementDay, debts.Today)
	}
	stated, known := debts.Stated(account)
	if !known {
		c.State = Unbalanced
		return c, nil
	}
	amount := func(minor int64) money.Money { return money.New(minor, account.Currency) }
	owed, err := money.Neg(min(0, stated))
	if err != nil {
		return card{}, err
	}
	c.Owed, c.Favor, c.Limit, c.Excess, c.Pay = amount(owed), amount(max(0, stated)), amount(0), amount(0), amount(0)
	if !account.CreditLimit.IsPositive() {
		c.State = NoLimit
		return c, nil
	}
	own := account.CreditLimit.Currency == account.Currency
	if !own {
		for _, code := range []string{account.Currency, account.CreditLimit.Currency} {
			if !debts.Rates.Has(code) {
				c.State, c.Missing = NoRate, append(c.Missing, code)
			}
		}
		slices.Sort(c.Missing)
	}
	if c.State == NoRate {
		return c, nil
	}
	if c.Limit, err = debts.Rates.Convert(account.CreditLimit, account.Currency); err != nil {
		return card{}, err
	}
	c.Limit.Amount = max(1, c.Limit.Amount) // converted, a small limit may round to nothing
	c.Excess.Amount, c.Pay.Amount = carduse.Excess(owed, c.Limit.Amount), carduse.Pay(owed, c.Limit.Amount)
	if c.Percent, _, err = carduse.Percent(owed, c.Limit.Amount); err != nil {
		return card{}, err
	}
	switch {
	case stated > 0:
		c.State = InFavor
	case c.Excess.IsPositive():
		c.State = Over
	case c.Pay.IsPositive():
		c.State = Above
	default:
		c.State = Within
	}
	if c.counted = debts.Rates.Has(account.Currency); !c.counted {
		return c, nil
	}
	for _, part := range []struct {
		from money.Money
		to   *int64
	}{{c.Limit, &c.limit}, {c.Pay, &c.pay}, {c.Excess, &c.excess}} {
		converted, err := debts.Rates.ToBase(part.from)
		if err != nil {
			return card{}, err
		}
		*part.to = converted.Amount
	}
	return c, nil
}

// movedOn is from how many months before this one a due date can have been moved to a day that is to come.
const movedOn = 3

// payment is one that a card asks for.
type payment struct {
	// due is the due date of the card, and day the one it has now: a bill can have been moved.
	due, day time.Time
	left     money.Money
	done     bool
}

// next returns the first payment that is still to come, or that a bill of this month has open. One of an
// earlier month can be to come as well, when somebody moved it.
func (c *card) next(debts *kernelread.Debts) (payment, error) {
	month := dateutil.MonthStart(debts.Today)
	due := bills.NextDue(c.account.DueDayOfMonth, dateutil.AddMonths(month, -movedOn))
	for {
		day, left, kept, err := debts.PaymentIn(c.account, due)
		if err != nil {
			return payment{}, err
		}
		done, err := debts.Done(c.account, due)
		if err != nil {
			return payment{}, err
		}
		done = done && !left.IsPositive() // a debt that is gone with the first of two bills has nothing left for the second
		toCome := !day.Before(debts.Today)
		stands := toCome || kept && !done
		if due.Before(month) {
			stands = toCome && !done
		}
		if stands {
			return payment{due: due, day: day, left: left, done: done}, nil
		}
		due = bills.NextDue(c.account.DueDayOfMonth, due.AddDate(0, 0, 1))
	}
}

// due fills in what is to be paid next. A balance that is not known may still be owed.
func (c *card) due(debts *kernelread.Debts) error {
	if c.account.DueDayOfMonth <= 0 {
		return nil
	}
	next, err := c.next(debts)
	if err != nil {
		return err
	}
	if next.done && c.State != Unbalanced && !c.Owed.IsPositive() {
		return nil
	}
	c.Due, c.DuePaid = next.day, next.done
	payments, err := debts.Payments(c.account)
	if err != nil {
		return err
	}
	if next.done {
		c.PaidOn, err = payments.PaidOn(next.due)
	} else {
		var found repay.Due
		found, err = payments.On(next.due)
		c.DueUnsure = credits(c.account, found.Unsure)
	}
	if err != nil || !c.account.MinPayment.IsPositive() {
		return err
	}
	least := next.left
	if next.done { // It says what was asked for.
		least = c.account.PaymentOn(next.due)
		if c.Owed.IsPositive() && c.Owed.Amount < least.Amount {
			least = c.Owed
		}
	}
	c.DueLeast = &least
	return nil
}

// sum adds up a part of the cards that are counted.
func sum(cards []card, part func(c card) int64) (int64, error) {
	total := int64(0)
	for _, c := range cards {
		if !c.counted {
			continue
		}
		var err error
		if total, err = money.Add(total, part(c)); err != nil {
			return 0, err
		}
	}
	return total, nil
}

func answer(debts *kernelread.Debts, cards []card) (Answer, error) {
	if i := slices.IndexFunc(cards, func(c card) bool { return c.State == Unbalanced }); i >= 0 {
		return Answer{Case: Unknown, Card: cards[i].Name}, nil
	}
	base := debts.Rates.Base
	out := Answer{Owed: kernel.Total{Amount: money.Zero(base)}, Pay: kernel.Total{Amount: money.Zero(base)}}
	counted, waiting, owing := 0, 0, false
	for _, c := range cards {
		if err := debts.AddTo(&out.Owed, c.Owed); err != nil {
			return Answer{}, err
		}
		owing = owing || c.Owed.IsPositive()
		missing := c.Missing
		if len(missing) == 0 && !debts.Rates.Has(c.account.Currency) && !(c.Owed.IsZero() && c.Limit.IsZero()) {
			missing = []string{c.account.Currency}
		}
		out.Missing = append(out.Missing, missing...)
		switch {
		case c.counted:
			counted++
		case c.State != NoLimit:
			waiting++
		default:
			out.NoLimit++
			out.NoLimitCard = c.Name
		}
		if c.counted && c.Pay.IsPositive() {
			out.Above++
			out.AboveCard, out.PayExact = c.Name, c.Pay
		}
	}
	slices.Sort(out.Missing)
	out.Missing = slices.Compact(out.Missing)
	if out.NoLimit != 1 {
		out.NoLimitCard = ""
	}
	if out.Above != 1 {
		out.AboveCard, out.PayExact = "", money.Money{}
	}
	switch {
	case counted == 0 && waiting > 0:
		out.Case = NeedsRate
		return out, nil
	case counted == 0 && owing:
		out.Case = NoLimits
		return out, nil
	case !owing:
		out.Case = Nothing
		return out, nil
	}
	var err error
	if out.Percent, err = exactPercent(debts.Rates, cards); err != nil {
		return Answer{}, err
	}
	if out.Above == 0 {
		// Above is about whole minor units of each card, so the exact share may be a hair more than the target.
		out.Case, out.Percent = Low, min(out.Percent, carduse.Target)
		return out, nil
	}
	out.Case = High
	out.Pay.Amount.Amount, err = sum(cards, func(c card) int64 { return c.pay })
	if err == nil && out.Pay.Amount.Amount == 0 {
		out.Pay.Amount.Amount, err = exactPay(debts.Rates, cards)
	}
	return out, err
}

var (
	oneRate, _    = money.NewRate(1, 1)
	targetRate, _ = money.NewRate(carduse.Target, 100)
)

// exactPay computes the exact base-currency paydown across counted cards above target, rounded up
// to the next base minor unit, when per-card rounded paydowns sum to zero.
func exactPay(rates currency.Rates, cards []card) (int64, error) {
	var total money.Rate
	for _, c := range cards {
		if !c.counted || !c.Pay.IsPositive() {
			continue
		}
		pay, err := inBase(rates, c.Pay)
		if err != nil {
			return 0, err
		}
		total = total.Add(pay)
	}
	return total.Of(rates.TwoDecimals.Whole(rates.Base), money.RoundCeiling)
}

// inBase is an amount in the household's currency, in whole units and without rounding.
func inBase(rates currency.Rates, amount money.Money) (money.Rate, error) {
	rate := oneRate
	if amount.Currency != rates.Base {
		rate = rates.Rates[amount.Currency]
	}
	units, err := money.NewRate(amount.Amount, rates.TwoDecimals.Whole(amount.Currency))
	return rate.Mul(units), err
}

// exactPercent is the share of all limits together that is used, by the rules of carduse.Percent. It
// adds up exact amounts: in a weak currency those of a card may round to nothing in the household's.
func exactPercent(rates currency.Rates, cards []card) (int, error) {
	var totalOwed, totalLimit money.Rate
	for _, c := range cards {
		if !c.counted {
			continue
		}
		owed, err := inBase(rates, c.Owed)
		if err != nil {
			return 0, err
		}
		limit, err := inBase(rates, c.Limit)
		if err != nil {
			return 0, err
		}
		totalOwed, totalLimit = totalOwed.Add(owed), totalLimit.Add(limit)
	}
	ratio, err := totalOwed.Div(totalLimit)
	if err != nil {
		return 0, err
	}
	pct, err := ratio.Of(100, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, err
	}
	switch {
	case pct == 0 && totalOwed.Sign() > 0, pct == carduse.Target && ratio.Cmp(targetRate) > 0, pct == 100 && ratio.Cmp(oneRate) > 0:
		pct++
	}
	return int(pct), nil
}

// overLimit are the cards above their limit, the furthest above first and those without an exchange
// rate last.
func overLimit(cards []card) []Concern {
	var over []card
	for _, c := range cards {
		if c.State == Over {
			over = append(over, c)
		}
	}
	slices.SortStableFunc(over, func(x, y card) int { return cmp.Compare(y.excess, x.excess) })
	var out []Concern
	for _, c := range over {
		out = append(out, Concern{Kind: OverLimit, AccountID: c.AccountID, Name: c.Name, Amount: c.Excess, Limit: c.Limit, Pay: c.Pay})
	}
	return out
}

// payments fills in how the cards were paid, and the concerns that follow from it.
func payments(debts *kernelread.Debts, cards []card, page *Page) error {
	out := &page.Payments
	for _, c := range cards {
		of, err := debts.Payments(c.account)
		if err != nil {
			return err
		}
		past, err := of.Past(pastMonths)
		if err != nil {
			return err
		}
		latest := slices.IndexFunc(past, func(due repay.Due) bool { return due.Verdict != repay.Unjudged })
		if latest >= 0 && (past[latest].Verdict == repay.Missed || past[latest].Verdict == repay.Waiting) && c.Owed.IsPositive() {
			page.Concerns = append(page.Concerns, Concern{Kind: Unpaid, AccountID: c.AccountID, Name: c.Name, Amount: c.Owed, Day: past[latest].Day})
		}
		line := CardPayments{AccountID: c.AccountID, Name: c.Name, HasDay: c.account.DueDayOfMonth > 0}
		for i, due := range past {
			if line.add(c.account, due) {
				out.Months = max(out.Months, i+1)
			}
		}
		out.Paid, out.Judged, out.Unsure = out.Paid+line.Paid, out.Judged+line.Judged, out.Unsure+len(line.Unsure)
		out.Cards = append(out.Cards, line)
	}
	slices.SortStableFunc(page.Concerns, func(x, y Concern) int {
		return cmp.Or(y.Day.Compare(x.Day), cmp.Compare(x.Name, y.Name))
	})
	return nil
}

// add takes in what the records say about a due date, and reports whether it was judged.
func (p *CardPayments) add(account domain.Account, due repay.Due) bool {
	switch due.Verdict {
	case repay.Paid:
		p.Paid++
		if days := due.DaysAfter(); days > 0 {
			p.After = append(p.After, After{Due: due.Day, Booked: due.Booked, Days: days})
		}
	case repay.Missed:
		p.Missed = append(p.Missed, Missed{Due: due.Day, From: due.From, To: due.To})
	case repay.Unsure:
		p.Unsure = append(p.Unsure, Unsure{Due: due.Day, From: due.From, To: due.To, Credits: credits(account, due.Unsure)})
		return false
	default:
		return false
	}
	p.Judged++
	return true
}

func credits(account domain.Account, found []repay.Credit) []Credit {
	var out []Credit
	for _, c := range found {
		out = append(out, Credit{TransactionID: c.ID, Name: c.Name, Day: c.Day, Amount: money.New(c.Amount, account.Currency)})
	}
	return out
}

func history(debts *kernelread.Debts, cards []card) (History, error) {
	out := History{Way: Same, Change: money.Zero(debts.Rates.Base)}
	var accounts []domain.Account
	for _, c := range cards {
		if c.counted {
			accounts = append(accounts, c.account)
		} else {
			out.LeftOut++
		}
	}
	limit, err := sum(cards, func(c card) int64 { return c.limit })
	if err != nil {
		return History{}, err
	}
	past, err := debts.Past(accounts, pastMonths)
	if err != nil {
		return History{}, err
	}
	owing := slices.IndexFunc(past, func(d kernelread.DayOwed) bool { return !d.Owed.IsZero() })
	if owing < 0 {
		return out, nil
	}
	target := money.New(limit-carduse.Pay(limit, limit), debts.Rates.Base)
	for _, d := range past[owing:] {
		out.Points = append(out.Points, Point{Day: d.Day, Owed: d.Owed, Target: target})
	}
	first, today := out.Points[0], out.Points[len(out.Points)-1]
	out.Since = first.Day
	if out.Change, err = today.Owed.Sub(first.Owed); err != nil {
		return History{}, err
	}
	switch {
	case out.Change.IsNegative():
		out.Way, out.Change = Less, out.Change.Neg()
	case out.Change.IsPositive():
		out.Way = More
	}
	return out, nil
}
