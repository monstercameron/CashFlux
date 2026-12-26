// SPDX-License-Identifier: MIT

package dues_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func account(id string, kind domain.AccountType, opening money.Money) domain.Account {
	class := domain.ClassAsset
	if kind == domain.TypeCreditCard || kind == domain.TypeLoan {
		class = domain.ClassLiability
	}
	return domain.Account{ID: id, Name: "The " + id, Currency: opening.Currency, Class: class, Type: kind,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: opening}
}

// home is a household with two cash accounts in dollars, a card, and a savings account that nobody
// counts. It is March 18.
func home(t *testing.T) *kerneltest.Fixture {
	t.Helper()
	f := kerneltest.New(t)
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.do", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		household.BaseCurrency, household.FXRates = "USD", currency.Quotes(map[string]float64{"EUR": 1.25})
		return kernel.PutSettings(tx, household)
	}}); err != nil {
		t.Fatal(err)
	}
	own := account("own", domain.TypeSavings, usd(900000))
	own.ExcludeFromNetWorth = true
	kerneltest.Seed(t, f, kernel.Accounts, account("chk", domain.TypeChecking, usd(200000)), account("sav", domain.TypeSavings, usd(50000)),
		account("card", domain.TypeCreditCard, usd(-30000)), own)
	return f
}

func item(id string, amount money.Money, cadence domain.RecurringCadence, due time.Time, on string) domain.Recurring {
	return domain.Recurring{ID: id, Label: "The " + id, Amount: amount, Cadence: cadence, NextDue: due, AccountID: on}
}

func spend(id, on string, when time.Time, amount money.Money) domain.Transaction {
	return domain.Transaction{ID: id, Desc: id, Date: when, Amount: amount, AccountID: on}
}

func with[T any](t *testing.T, f *kerneltest.Fixture, ask func(dues.Book) (T, error)) T {
	t.Helper()
	out, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (T, error) {
		b, err := dues.Read(r, f.Kernel.Now())
		if err != nil {
			var none T
			return none, err
		}
		return ask(b)
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func forecast(t *testing.T, f *kerneltest.Fixture, to time.Time) dues.Forecast {
	t.Helper()
	return with(t, f, func(b dues.Book) (dues.Forecast, error) { return b.Forecast(to) })
}

func names(list []dues.Due) []string {
	var out []string
	for _, d := range list {
		out = append(out, fmt.Sprint(d.Day.Format("01-02 "), d.Name, " ", d.State, " ", d.Amount.Amount))
	}
	return out
}

func same(t *testing.T, what string, got []dues.Due, want ...string) {
	t.Helper()
	if !slices.Equal(names(got), want) {
		t.Errorf("%s: %v, want %v", what, names(got), want)
	}
}

// #578: a payment that is entered for a later day was in neither the balance nor the forecast.
func TestWhatIsEnteredForLaterCounts(t *testing.T) {
	f := home(t)
	kerneltest.Seed(t, f, kernel.Recurring, item("rent", usd(-140000), domain.CadenceMonthly, day(4, 1), "chk"))
	out := domain.Transaction{ID: "out", Desc: "Move", Date: day(3, 25), Amount: usd(-10000), AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "move"}
	in := domain.Transaction{ID: "in", Desc: "Move", Date: day(3, 25), Amount: usd(10000), AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "move"}
	kerneltest.Seed(t, f, kernel.Transactions, spend("today", "chk", day(3, 18), usd(-1)), spend("repair", "chk", day(4, 5), usd(-80000)),
		spend("shoes", "card", day(4, 5), usd(-5000)), spend("far", "chk", day(4, 18), usd(-7)), out, in)
	got := forecast(t, f, day(4, 17))
	same(t, "counted", got.Events, "04-01 The rent open -140000", "04-05 repair entered -80000")
	same(t, "elsewhere", got.OutsideCash, "04-05 shoes entered -5000")
	if got.End != usd(249999-140000-80000) || got.Low.Day != day(4, 5) || got.Out.Amount != usd(220000) || got.Largest(day(4, 5)) != "repair" {
		t.Errorf("%+v", got)
	}

	// The rent is entered for its day and matched to it: it is gone once.
	kerneltest.Seed(t, f, kernel.Transactions, spend("april", "chk", day(4, 1), usd(-140000)))
	kerneltest.Seed(t, f, kernel.TxnLinks, domain.TxnLink{ID: "m", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"april"}, RecurringID: "rent", OccurrenceDate: day(4, 1)})
	if again := forecast(t, f, day(4, 17)); again.End != got.End {
		t.Errorf("paying the rent ahead of time changed the end from %v to %v", got.End, again.End)
	}
}

func TestATransferOnItsWay(t *testing.T) {
	f := home(t)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "out", Desc: "Move", Date: day(3, 17), Amount: usd(-10000), AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "move"},
		domain.Transaction{ID: "in", Desc: "Move", Date: day(3, 20), Amount: usd(10000), AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "move"})
	if got := forecast(t, f, day(3, 31)); got.Start.Amount != usd(240000) || got.End != usd(250000) {
		t.Errorf("from %v to %v", got.Start.Amount, got.End)
	}
}

// #574: what was cancelled counted on.
func TestCancelledItems(t *testing.T) {
	f := home(t)
	late := item("late", usd(-1599), domain.CadenceMonthly, day(2, 10), "chk")
	kerneltest.Seed(t, f, kernel.Recurring, item("tv", usd(-1599), domain.CadenceWeekly, day(3, 16), "chk"), late,
		item("side", usd(5000), domain.CadenceWeekly, day(3, 20), "chk"))
	kerneltest.Seed(t, f, kernel.Cancellations,
		domain.SubscriptionCancellation{ID: "a", SubName: "the TV ", CancelledOn: f.Kernel.Now().AddDate(0, 0, 5)}, // March 23
		domain.SubscriptionCancellation{ID: "b", SubName: "The late", CancelledOn: day(3, 12)},
		domain.SubscriptionCancellation{ID: "c", SubName: "The side", CancelledOn: day(3, 1)})
	got := forecast(t, f, day(4, 17))
	same(t, "counted", got.Events, "02-10 The late overdue -1599", "03-16 The tv overdue -1599", "03-23 The tv open -1599")
	if got.Events[0].Missed != 1 {
		t.Errorf("missed %d payments before it was cancelled", got.Events[0].Missed+1)
	}
	all := with(t, f, func(b dues.Book) ([]dues.Due, error) { return b.Between(day(3, 1), day(4, 17)) })
	same(t, "listed", all, "03-02 The tv unconfirmed -1599", "03-09 The tv unconfirmed -1599", "03-10 The late overdue -1599", "03-16 The tv overdue -1599", "03-23 The tv open -1599")
}

func TestItemsOnOtherAccounts(t *testing.T) {
	f := home(t)
	kerneltest.Seed(t, f, kernel.Recurring, item("tv", usd(-1599), domain.CadenceMonthly, day(3, 20), "card"), item("side", usd(-100), domain.CadenceMonthly, day(3, 21), "own"),
		item("gone", usd(-200), domain.CadenceMonthly, day(3, 22), "closed long ago"), item("news", money.New(-1000, "EUR"), domain.CadenceMonthly, day(3, 23), "chk"),
		item("sushi", money.New(-1000, "JPY"), domain.CadenceMonthly, day(3, 24), "chk"))
	got := forecast(t, f, day(3, 31))
	same(t, "counted", got.Events, "03-22 The gone open -200", "03-23 The news open -1000", "03-24 The sushi open -1000")
	same(t, "elsewhere", got.OutsideCash, "03-20 The tv open -1599", "03-21 The side open -100")
	if got.End != usd(250000-200-1250) || !slices.Equal(got.Out.Missing, []string{"JPY"}) || got.Events[0].AccountID != "" {
		t.Errorf("%+v", got)
	}
}

func TestRunsShort(t *testing.T) {
	f := home(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("empty", domain.TypeChecking, usd(-1)))
	kerneltest.Seed(t, f, kernel.Recurring, item("rent", usd(-190000), domain.CadenceMonthly, day(4, 1), "chk"), item("gym", usd(-3000), domain.CadenceMonthly, day(4, 3), "chk"),
		item("school", usd(-21000), domain.CadenceMonthly, day(4, 3), "chk"), item("fee", usd(-1), domain.CadenceMonthly, day(4, 1), "empty"))
	type answer struct {
		dues.Short
		short bool
	}
	ask := func(id string, to time.Time) answer {
		return with(t, f, func(b dues.Book) (answer, error) {
			s, short, err := b.RunsShort(id, to)
			return answer{s, short}, err
		})
	}
	if got := ask("chk", day(4, 17)); !got.short || got.Short != (dues.Short{AccountID: "chk", Account: "The chk", Day: day(4, 3), Amount: usd(14000), Cause: "The school"}) {
		t.Errorf("%+v", got)
	}
	for id, to := range map[string]time.Time{"chk": day(4, 2), "sav": day(4, 17), "empty": day(4, 17), "nobody": day(4, 17)} {
		if got := ask(id, to); got.short {
			t.Errorf("%s: %+v", id, got)
		}
	}
	if got := with(t, f, func(b dues.Book) (int, error) { return len(b.CashAccounts()), nil }); got != 3 {
		t.Errorf("%d cash accounts", got)
	}
}

func TestTheAmountToKeep(t *testing.T) {
	keep := func(f *kerneltest.Fixture) money.Money {
		return with(t, f, func(b dues.Book) (money.Money, error) { return b.Keep, nil })
	}
	f := home(t)
	if got := keep(f); got != usd(0) {
		t.Errorf("%v is kept when nobody has asked for it", got)
	}
	f.Store.Write(t, "appkv", bills.PlanKey, `{"minKeepMinor":30000}`)
	f.Store.Write(t, "appkv", bills.PlanningKey, `{"runwayBufferMinor":50000,"affordReserveMinor":20000}`)
	if got := keep(f); got != usd(50000) {
		t.Errorf("%v of the three amounts of before", got)
	}
	for stored, want := range map[string]money.Money{`{"Amount":1000,"Currency":"USD"}`: usd(1000), `{"Amount":1000,"Currency":"EUR"}`: usd(1250), `{"Amount":1000,"Currency":"CHF"}`: usd(0)} {
		f.Store.Write(t, "appkv", bills.KeepKey, stored)
		if got := keep(f); got != want {
			t.Errorf("%s is %v, want %v", stored, got, want)
		}
	}
}

// Whatever a household has entered and whatever is due: the end is what the accounts will hold when
// everything entered has happened, and everything due that moves cash. The accounts add up to the
// household on every day, apart from what names no account (#581).
func TestAccountsAddUpToTheHousehold(t *testing.T) {
	cash, places := []string{"chk", "sav"}, []string{"chk", "chk", "sav", "card", "own", ""}
	for seed := range uint64(80) {
		r := rand.New(rand.NewPCG(seed, 0))
		f := home(t)
		to := day(3, 18).AddDate(0, 0, 1+r.IntN(60))
		var items []domain.Recurring
		cadences := domain.Cadences()
		for i := range r.IntN(9) {
			one := item(fmt.Sprint("i", i), usd(int64(r.IntN(90000)-60001)), cadences[r.IntN(len(cadences))], day(3, 18).AddDate(0, 0, r.IntN(60)-30), places[r.IntN(len(places))])
			one.Autopay, one.Paused = r.IntN(4) == 0, r.IntN(6) == 0
			items = append(items, one)
			if r.IntN(5) == 0 {
				kerneltest.Seed(t, f, kernel.Cancellations, domain.SubscriptionCancellation{ID: one.ID, SubName: one.Label, CancelledOn: day(3, 18).AddDate(0, 0, r.IntN(40)-30)})
			}
		}
		kerneltest.Seed(t, f, kernel.Recurring, items...)
		later := map[string]int64{"chk": 200000, "sav": 50000}
		for i := range r.IntN(12) {
			id, on, when, amount := fmt.Sprint("t", i), places[r.IntN(5)], day(3, 18).AddDate(0, 0, r.IntN(90)-30), int64(r.IntN(80000)-60000)
			if amount == 0 {
				continue
			}
			rows := []domain.Transaction{spend(id, on, when, usd(amount))}
			if to := places[r.IntN(5)]; r.IntN(3) == 0 && to != on {
				back := spend(id+"back", to, when.AddDate(0, 0, r.IntN(2)*r.IntN(5)), usd(-amount))
				back.TransferAccountID, back.TransferGroupID, rows[0].TransferAccountID, rows[0].TransferGroupID = on, id, to, id
				rows = append(rows, back)
			}
			kerneltest.Seed(t, f, kernel.Transactions, rows...)
			for _, row := range rows {
				if !row.Date.After(to) {
					later[row.AccountID] += row.Amount.Amount
				}
			}
		}
		type view struct {
			whole    dues.Forecast
			accounts []dues.Forecast
		}
		got := with(t, f, func(b dues.Book) (v view, err error) {
			if v.whole, err = b.Forecast(to); err != nil {
				return v, err
			}
			for _, id := range cash {
				one, _, err := b.AccountForecast(id, to)
				if err != nil {
					return v, err
				}
				v.accounts = append(v.accounts, one)
			}
			return v, nil
		})
		end, loose := later["chk"]+later["sav"], map[time.Time]int64{}
		for _, e := range got.whole.Events {
			if e.OutsideCash {
				t.Fatalf("seed %d: %+v moves no cash", seed, e)
			}
			if e.State != dues.Entered {
				end += e.Amount.Amount
			}
			if e.AccountID == "" {
				when := e.Day
				if when.Before(day(3, 18)) {
					when = day(3, 18)
				}
				loose[when] += e.Amount.Amount
			}
		}
		if got.whole.End.Amount != end {
			t.Fatalf("seed %d: ends with %v, but what is booked and due comes to %d", seed, got.whole.End, end)
		}
		sum := int64(0)
		for i, d := range got.whole.Days {
			sum += loose[d.Day]
			if want := got.accounts[0].Days[i].Amount.Amount + got.accounts[1].Days[i].Amount.Amount + sum; d.Amount.Amount != want {
				t.Fatalf("seed %d: %s ends with %v, the accounts with %d", seed, d.Day.Format(time.DateOnly), d.Amount, want)
			}
		}
	}
}

// What goes out regularly has the minimum payments that the forecast counts, and nothing that is
// paused or was cancelled.
func TestRegular(t *testing.T) {
	f := home(t)
	card := account("visa", domain.TypeCreditCard, usd(-30000))
	card.MinPayment, card.DueDayOfMonth = usd(2500), 25
	loan := account("loan", domain.TypeLoan, usd(-900000))
	loan.MinPayment, loan.DueDayOfMonth = usd(30000), 22
	kerneltest.Seed(t, f, kernel.Accounts, card, loan)
	covers := item("loan", usd(-30000), domain.CadenceMonthly, day(3, 22), "chk")
	paused, gone := item("paused", usd(-1), domain.CadenceMonthly, day(3, 22), "chk"), item("gone", usd(-1), domain.CadenceMonthly, day(3, 22), "chk")
	paused.Paused = true
	kerneltest.Seed(t, f, kernel.Recurring, covers, paused, gone, item("news", money.New(-1000, "EUR"), domain.CadenceWeekly, day(3, 20), "chk"),
		item("cloud", money.New(-990, "JPY"), domain.CadenceMonthly, day(3, 20), "chk"), item("pay", usd(200000), domain.CadenceTwiceAYear, day(3, 27), "chk"))
	kerneltest.Seed(t, f, kernel.Cancellations, domain.SubscriptionCancellation{ID: "c", SubName: "the gone", CancelledOn: day(3, 1)})
	type sides struct{ in, out dues.Regular }
	got := with(t, f, func(b dues.Book) (sides, error) { in, out, err := b.Regular(); return sides{in, out}, err })
	if got.in.Month.Amount != usd(33333) || got.in.Year.Amount != usd(400000) || got.out.Year.Amount != usd(12*30000+12*2500+52*1250) ||
		got.out.Month.Amount != usd(30000+2500+5417) || !slices.Equal(got.out.Month.Missing, []string{"JPY"}) {
		t.Errorf("%+v", got)
	}
}

// Regular rounds each monthly total once from its summed yearly total (docs/adr/0002-money.md, rule 3).
func TestRegularRoundsOnceAtTheEnd(t *testing.T) {
	f := home(t)
	kerneltest.Seed(t, f, kernel.Recurring,
		item("out-a", usd(-1000), domain.CadenceYearly, day(4, 9), "chk"),
		item("out-b", usd(-1000), domain.CadenceYearly, day(4, 9), "chk"),
		item("out-c", usd(-1000), domain.CadenceYearly, day(4, 9), "chk"),
		item("in-a", usd(1000), domain.CadenceYearly, day(4, 9), "chk"),
		item("in-b", usd(1000), domain.CadenceYearly, day(4, 9), "chk"),
		item("in-c", usd(1000), domain.CadenceYearly, day(4, 9), "chk"),
	)
	type sides struct{ in, out dues.Regular }
	got := with(t, f, func(b dues.Book) (sides, error) { in, out, err := b.Regular(); return sides{in, out}, err })
	if got.in.Year.Amount != usd(3000) || got.in.Month.Amount != usd(250) {
		t.Errorf("in = %+v, want $2.50/mo and $30.00/yr", got.in)
	}
	if got.out.Year.Amount != usd(3000) || got.out.Month.Amount != usd(250) {
		t.Errorf("out = %+v, want $2.50/mo and $30.00/yr", got.out)
	}
}

// A payment that the app booked is found without a match.
func TestABookedPaymentIsKnown(t *testing.T) {
	f := home(t)
	kerneltest.Seed(t, f, kernel.Recurring, item("rent", usd(-100), domain.CadenceMonthly, day(3, 10), "chk"))
	booked := spend(transfer.RowID(bills.BookingID("rent", day(3, 10)), "transaction"), "chk", day(3, 12), usd(-120))
	kerneltest.Seed(t, f, kernel.Transactions, booked)
	paid, err := bills.MarkPaid("", bills.RecurringBill("rent"), day(3, 10), day(3, 12))
	if err != nil {
		t.Fatal(err)
	}
	f.Store.Write(t, "appkv", bills.PaidKey, paid)
	got := with(t, f, func(b dues.Book) ([]dues.Due, error) { return b.Between(day(3, 10), day(3, 10)) })
	if len(got) != 1 || got[0].State != dues.Settled || got[0].TransactionID != booked.ID || *got[0].Paid != usd(-120) || !got[0].PaidOn.Equal(day(3, 12)) {
		t.Errorf("%+v", got)
	}
}

// #765: the minimum payment of a debt was on no list from the day after it was due. The card asks for
// $25.00 on the 10th.
func TestAMinimumPaymentThatIsBehind(t *testing.T) {
	setUp := func(due int, paid ...domain.Transaction) *kerneltest.Fixture {
		f := home(t)
		card := account("card", domain.TypeCreditCard, usd(-30000))
		card.DueDayOfMonth, card.MinPayment = due, usd(2500)
		kerneltest.Seed(t, f, kernel.Accounts, card)
		for _, one := range append(paid, domain.Transaction{ID: "before", Date: day(2, 5), Amount: usd(2500)}) {
			one.AccountID, one.TransferAccountID, one.TransferGroupID = "card", "chk", one.ID
			back := one
			back.ID, back.AccountID, back.TransferAccountID, back.Amount = one.ID+" out", "chk", "card", usd(-one.Amount.Amount)
			kerneltest.Seed(t, f, kernel.Transactions, one, back)
		}
		return f
	}
	part := domain.Transaction{ID: "part", Date: day(3, 9), Amount: usd(1000)}
	for name, c := range map[string]struct {
		due         int
		paid        []domain.Transaction
		first, next string
		whole       *money.Money
		end         int64
	}{
		"missed":              {10, nil, "03-10 The card overdue -2500", "04-10 The card open -2500", nil, 250000 - 3*2500},
		"it can still arrive": {15, nil, "03-15 The card waiting -2500", "04-15 The card open -2500", nil, 250000 - 3*2500},
		"a part was paid":     {10, []domain.Transaction{part}, "03-10 The card waiting -1500", "04-10 The card open -2500", new(usd(2500)), 250000 - 3*2500},
	} {
		f := setUp(c.due, c.paid...)
		got := forecast(t, f, day(4, 17))
		same(t, name, got.Events, c.first, c.next)
		if got.End != usd(c.end) {
			t.Errorf("%s: %v are left at the end, want %d", name, got.End, c.end)
		}
		all := with(t, f, func(b dues.Book) ([]dues.Due, error) { return b.Between(day(3, 1), day(4, 17)) })
		same(t, name+", listed", all, c.first, c.next)
		for _, d := range []dues.Due{got.Events[0], all[0]} {
			if d.DebtID != "card" || (d.Whole == nil) != (c.whole == nil) || c.whole != nil && *d.Whole != *c.whole {
				t.Errorf("%s: %+v", name, d)
			}
		}
		// What is left of one month is not what the card costs by month.
		least := with(t, f, func(b dues.Book) ([]dues.Due, error) { return b.Minimums() })
		if len(least) != 1 || least[0].Amount != usd(-2500) || *least[0].Value != usd(-2500) {
			t.Errorf("%s: by month %+v", name, least)
		}
	}
	// Less is owed than the minimum. That is no part of it that came in.
	f := setUp(15)
	card := account("card", domain.TypeCreditCard, usd(-3500))
	card.DueDayOfMonth, card.MinPayment = 15, usd(2500)
	kerneltest.Seed(t, f, kernel.Accounts, card)
	if got := forecast(t, f, day(3, 31)).Events; len(got) != 1 || got[0].State != dues.Waiting || got[0].Amount != usd(-1000) || got[0].Whole != nil {
		t.Errorf("little is owed: %+v", got)
	}
	f = setUp(10, part, domain.Transaction{ID: "rest", Date: day(3, 17), Amount: usd(1500)})
	same(t, "paid late", forecast(t, f, day(4, 9)).Events)
	all := with(t, f, func(b dues.Book) ([]dues.Due, error) { return b.Between(day(3, 1), day(4, 9)) })
	same(t, "paid late, listed", all, "03-10 The card settled -2500")
}

// TestAheadPrefixMatchesFreshBook verifies that asking Ahead for a shorter horizon after a longer
// one returns the exact same dues as reading a fresh Book for that shorter horizon, including future
// entered transactions, transfers staying within cash, and overdue items.
func TestAheadPrefixMatchesFreshBook(t *testing.T) {
	f := home(t)
	kerneltest.Seed(t, f, kernel.Recurring,
		item("overdue", usd(-5000), domain.CadenceMonthly, day(3, 10), "chk"),
		item("rent", usd(-100000), domain.CadenceMonthly, day(3, 25), "chk"),
		item("pay", usd(200000), domain.CadenceBiweekly, day(3, 27), "chk"),
	)
	kerneltest.Seed(t, f, kernel.Accounts, account("eur", domain.TypeChecking, money.New(10000, "EUR")))
	// Future entered expense + future internal cash transfer (same day) + future transfer arriving next day.
	trOut := domain.Transaction{ID: "tr-out", Date: day(3, 28), Amount: usd(-20000), AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "tg1", Payee: "To Savings"}
	trIn := domain.Transaction{ID: "tr-in", Date: day(3, 28), Amount: usd(20000), AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "tg1", Payee: "From Checking"}
	trOne := domain.Transaction{ID: "tr-one", Date: day(4, 2), Amount: usd(-5000), AccountID: "chk", TransferAccountID: "sav", TransferGroupID: "tg2", Payee: "In Transit"}
	trOneIn := domain.Transaction{ID: "tr-one-in", Date: day(4, 3), Amount: usd(5000), AccountID: "sav", TransferAccountID: "chk", TransferGroupID: "tg2", Payee: "Arrived"}
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("future-exp", "chk", day(3, 26), usd(-3000)),
		spend("future-far", "chk", day(5, 10), usd(-4000)),
		spend("future-eur", "eur", day(3, 29), money.New(-1000, "EUR")),
		trOut, trIn, trOne, trOneIn,
	)

	horizons := []time.Time{day(3, 20), day(3, 31), day(4, 15)}
	// Fresh Book per horizon.
	wantListed := make([][]string, len(horizons))
	for i, h := range horizons {
		got := with(t, f, func(b dues.Book) ([]dues.Due, error) { return b.Listed(h) })
		wantListed[i] = names(got)
	}
	// Single Book warmed with Longest first, then queried for each shorter horizon.
	gotListed := with(t, f, func(b dues.Book) ([][]string, error) {
		if _, err := b.Ahead(b.Today.AddDate(0, 0, dues.Longest)); err != nil {
			return nil, err
		}
		out := make([][]string, len(horizons))
		for i, h := range horizons {
			list, err := b.Listed(h)
			if err != nil {
				return nil, err
			}
			out[i] = names(list)
		}
		return out, nil
	})
	for i, h := range horizons {
		if !slices.Equal(gotListed[i], wantListed[i]) {
			t.Errorf("horizon %s:\n got: %v\nwant: %v", h.Format(time.DateOnly), gotListed[i], wantListed[i])
		}
	}
}

func TestEnteredFutureParity(t *testing.T) {
	f := home(t)
	f.Broken("unknown intentionally references a missing account", integrity.CheckOrphanAccount)
	kerneltest.Seed(t, f, kernel.Accounts,
		account("eur", domain.TypeChecking, money.New(10000, "EUR")),
		account("jpy", domain.TypeChecking, money.New(5000, "JPY")),
	)
	txns := []domain.Transaction{
		spend("today", "chk", day(3, 18), usd(-100)),
		spend("past", "chk", day(3, 10), usd(-200)),
		spend("zero", "chk", day(3, 22), usd(0)),
		spend("unknown", "nope", day(3, 22), usd(-300)),
		spend("eq-a", "chk", day(3, 25), usd(-400)),
		spend("eq-b", "chk", day(3, 25), usd(250)), // refund on equal date
		spend("eur-fut", "eur", day(3, 26), money.New(-1000, "EUR")),
		spend("jpy-fut", "jpy", day(3, 27), money.New(-1000, "JPY")),
		{ID: "split-fut", AccountID: "chk", Date: day(3, 28), Amount: usd(-900), Payee: "SplitShop", Splits: []domain.CategorySplit{{CategoryID: "a", Amount: usd(-500)}, {CategoryID: "b", Amount: usd(-400)}}},
		spend("after-limit", "chk", day(4, 2), usd(-700)),
	}
	kerneltest.Seed(t, f, kernel.Transactions, txns...)
	got := forecast(t, f, day(3, 31))
	gotNames := names(got.Events)
	slices.Sort(gotNames)
	wantNames := []string{
		"03-25 eq-a entered -400",
		"03-25 eq-b entered 250",
		"03-26 eur-fut entered -1000",
		"03-27 jpy-fut entered -1000",
		"03-28 SplitShop entered -900",
	}
	slices.Sort(wantNames)
	if !slices.Equal(gotNames, wantNames) {
		t.Errorf("entered future: %v, want %v", gotNames, wantNames)
	}
	for _, e := range got.Events {
		if e.Paid == nil || *e.Paid != e.Amount || !e.PaidOn.Equal(e.Day) {
			t.Errorf("entered event mismatch: %+v", e)
		}
	}
}

func TestFutureBillHasNoFakePaidRows(t *testing.T) {
	f := home(t)
	monthly := item("far-mo", usd(-2100), domain.CadenceMonthly, time.Date(2027, time.April, 15, 0, 0, 0, 0, time.UTC), "chk")
	yearly := item("far-yr", usd(-9900), domain.CadenceYearly, time.Date(2028, time.February, 29, 0, 0, 0, 0, time.UTC), "chk")
	kerneltest.Seed(t, f, kernel.Recurring, monthly, yearly)

	got := with(t, f, func(b dues.Book) ([]dues.Due, error) {
		return b.Between(day(3, 18), time.Date(2028, time.March, 15, 0, 0, 0, 0, time.UTC))
	})
	for _, d := range got {
		if d.State == dues.Settled {
			t.Errorf("unexpected fake settled row: %+v", d)
		}
	}
	// An occurrence explicitly marked paid early still appears as Settled.
	paid, err := bills.MarkPaid("", bills.RecurringBill("far-mo"), time.Date(2027, time.March, 15, 0, 0, 0, 0, time.UTC), day(3, 18))
	if err != nil {
		t.Fatal(err)
	}
	f.Store.Write(t, "appkv", bills.PaidKey, paid)
	got = with(t, f, func(b dues.Book) ([]dues.Due, error) {
		return b.Between(time.Date(2027, time.March, 1, 0, 0, 0, 0, time.UTC), time.Date(2027, time.April, 30, 0, 0, 0, 0, time.UTC))
	})
	same(t, "marked early", got, "03-15 The far-mo settled -2100", "04-15 The far-mo open -2100")
}
