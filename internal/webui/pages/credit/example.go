// SPDX-License-Identifier: MIT

package credit

import (
	"context"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Example answers with made-up records, so that the view can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
//
// ?member= shows other answers: "robin" has one card above 30%, "kim" all within it, "alex" a card
// above its limit and one whose balance is damaged, and "sam" no cards.
func Example() credit.API { return example{} }

type example struct{}

func (example) Page(_ context.Context, view credit.View) (credit.Page, error) {
	switch view.MemberID {
	case "":
		return everybody(), nil
	case "robin":
		return robin(), nil
	case "kim":
		return kim(), nil
	case "alex":
		return alex(), nil
	case "sam":
		return page("Sam", credit.Answer{}, nil), nil
	}
	return credit.Page{}, kernel.ErrNotFound
}

func on(month time.Month, day int) time.Time {
	year := 2025
	if month < time.February {
		year = 2026
	}
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func page(member string, answer credit.Answer, cards []credit.Card) credit.Page {
	return credit.Page{Today: on(time.December, 22), CanEdit: true, CanPay: true, Member: member, Answer: answer, Cards: cards}
}

// unpaid is the payment that is late on the everyday card.
var unpaid = credit.Late{BillID: "everyday", ToDebt: true, DebtID: "everyday", Name: "Everyday Card", Amount: usd(140_00), Day: on(time.December, 5)}

// The cards. Their figures agree with the answers below.
var (
	sapphire = credit.Card{AccountID: "sapphire", Name: "Sapphire Card", State: credit.Over, Percent: 102, Target: 30,
		Owed: usd(5_120_00), Limit: usd(5_000_00), Excess: usd(120_00), Pay: usd(3_620_00), Closes: on(time.January, 14), Due: on(time.January, 8), DueLeast: new(usd(154_00))}
	everyday = credit.Card{AccountID: "everyday", Name: "Everyday Card", State: credit.Above, Percent: 58, Target: 30,
		Owed: usd(6_960_00), Limit: usd(12_000_00), Pay: usd(3_360_00), Closes: on(time.December, 26), Due: on(time.January, 5), Late: []credit.Late{unpaid}}
	travel = credit.Card{AccountID: "travel", Name: "Travel Card", State: credit.Within, Percent: 25, Target: 30,
		Owed: money.New(1_000_00, "EUR"), Limit: money.New(4_000_00, "EUR")}
	cascade = credit.Card{AccountID: "cascade", Name: "Cascade Community Credit Union Platinum Rewards Card", State: credit.Within, Percent: 2, Target: 30,
		Owed: usd(2_012_40), Limit: usd(125_000_00), Due: on(time.December, 24), DuePaid: true, PaidOn: on(time.December, 12)}
	grocery = credit.Card{AccountID: "grocery", Name: "Grocery Card", State: credit.InFavor, Target: 30,
		Limit: usd(3_000_00), Favor: usd(38_15)}
	alpine = credit.Card{AccountID: "alpine", Name: "Alpine Card", State: credit.NoRate, Target: 30,
		Owed: usd(240_00), Limit: money.New(6_000_00, "CHF"), Missing: []string{"CHF"}}
	store = credit.Card{AccountID: "store", Name: "Store Card", State: credit.NoLimit, Target: 30, Owed: usd(85_00)}
	old   = credit.Card{AccountID: "old", Name: "Old Card", State: credit.Unbalanced, Target: 30}
)

func overLimit() credit.Concern {
	return credit.Concern{Kind: credit.OverLimit, AccountID: sapphire.AccountID, Name: sapphire.Name, Amount: sapphire.Excess, Limit: sapphire.Limit, Pay: sapphire.Pay}
}

func paid(card credit.Card, judged int, missed ...credit.Missed) credit.CardPayments {
	return credit.CardPayments{AccountID: card.AccountID, Name: card.Name, HasDay: true, Judged: judged, Paid: judged - len(missed), Missed: missed}
}

// late is a payment that was booked some days after its due date.
func late(line credit.CardPayments, month time.Month, day, days int) credit.CardPayments {
	due := on(month, day)
	line.After = append(line.After, credit.After{Due: due, Booked: due.AddDate(0, 0, days), Days: days})
	return line
}

// doubtful is money that may be the payment for a due date, and may be a refund.
func doubtful(line credit.CardPayments, month time.Month, day int, name string, cents int64) credit.CardPayments {
	due := on(month, day)
	line.Unsure = append(line.Unsure, credit.Unsure{Due: due, From: due.AddDate(0, 0, -20), To: due.AddDate(0, 0, 5),
		Credits: []credit.Credit{{TransactionID: "credit-" + line.AccountID, Name: name, Day: due.AddDate(0, 0, -5), Amount: usd(cents)}}})
	return line
}

func noDay(card credit.Card) credit.CardPayments {
	return credit.CardPayments{AccountID: card.AccountID, Name: card.Name}
}

func missed(month time.Month, day int) credit.Missed {
	due := on(month, day)
	return credit.Missed{Due: due, From: due.AddDate(0, 0, -20), To: due.AddDate(0, 0, 5)}
}

// history ends today with the last amount, and has the end of a month for each one before.
func history(way credit.Way, change, target int64, leftOut int, owed ...int64) credit.History {
	out := credit.History{Way: way, Change: usd(change), LeftOut: leftOut}
	for i, amount := range owed {
		day := on(time.December, 22)
		if back := len(owed) - 1 - i; back > 0 {
			day = time.Date(2025, time.December+1-time.Month(back), 0, 0, 0, 0, 0, time.UTC)
		}
		out.Points = append(out.Points, credit.Point{Day: day, Owed: usd(amount), Target: usd(target)})
	}
	out.Since = out.Points[0].Day
	return out
}

func everybody() credit.Page {
	p := page("", credit.Answer{Case: credit.High, Percent: 10,
		Owed: kernel.Total{Amount: usd(15_497_40)}, Pay: kernel.Total{Amount: usd(6_980_00)}, Above: 2,
		NoLimit: 1, NoLimitCard: store.Name, Missing: []string{"CHF"}},
		[]credit.Card{sapphire, everyday, travel, cascade, grocery, alpine, store})
	p.Late, p.Concerns = []credit.Late{unpaid}, []credit.Concern{overLimit()}
	p.Payments = credit.Payments{Months: 12, Paid: 42, Judged: 45, Unsure: 1, Cards: []credit.CardPayments{
		doubtful(paid(sapphire, 11), time.November, 8, "Corner Shop", 50_00), paid(everyday, 12, missed(time.December, 5), missed(time.July, 5)),
		late(paid(travel, 12), time.December, 2, 3),
		paid(cascade, 10, missed(time.November, 18)), paid(grocery, 0), noDay(alpine), noDay(store)}}
	p.History = history(credit.Less, 2_427_60, 44_796_00, 2, 17_600_00, 18_240_00, 18_010_00, 17_350_00, 16_900_00, 17_120_00, 16_480_00, 15_900_00, 15_640_00, 15_210_00, 14_980_00, 14_870_00, 15_172_40)
	return p
}

func robin() credit.Page {
	p := page("Robin", credit.Answer{Case: credit.High, Percent: 49,
		Owed: kernel.Total{Amount: usd(8_040_00)}, Pay: kernel.Total{Amount: usd(3_360_00)}, PayExact: usd(3_360_00),
		Above: 1, AboveCard: everyday.Name},
		[]credit.Card{everyday, travel})
	p.Late = []credit.Late{unpaid}
	p.Payments = credit.Payments{Months: 12, Paid: 22, Judged: 24, Cards: []credit.CardPayments{
		paid(everyday, 12, missed(time.December, 5), missed(time.July, 5)), paid(travel, 12)}}
	p.History = history(credit.More, 1_860_00, 4_896_00, 0, 6_180_00, 5_400_00, 4_700_00, 4_350_00, 5_100_00, 6_900_00, 8_040_00)
	return p
}

func kim() credit.Page {
	p := page("Kim", credit.Answer{Case: credit.Low, Percent: 2, Owed: kernel.Total{Amount: usd(2_012_40)}},
		[]credit.Card{cascade, grocery})
	p.Payments = credit.Payments{Months: 10, Paid: 9, Judged: 10, Cards: []credit.CardPayments{paid(cascade, 10, missed(time.November, 18)), paid(grocery, 0)}}
	return p
}

func alex() credit.Page {
	p := page("Alex", credit.Answer{Case: credit.Unknown, Card: old.Name}, []credit.Card{sapphire, old})
	p.Concerns = []credit.Concern{overLimit()}
	p.Payments = credit.Payments{Cards: []credit.CardPayments{paid(sapphire, 0), noDay(old)}}
	return p
}
