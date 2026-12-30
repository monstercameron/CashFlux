// SPDX-License-Identifier: MIT

package recurring

import (
	"bytes"
	_ "embed"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/recurringreview"
	"github.com/monstercameron/CashFlux/internal/recurringview"
)

//go:embed testdata/page.txt
var recorded string

func spend(id, payee string, on time.Time, amount money.Money) domain.Transaction {
	return domain.Transaction{ID: id, Payee: payee, Desc: payee, Date: on, Amount: amount, AccountID: "chk"}
}

// yen is a savings account in a currency without an exchange rate.
func yen(balance money.Money) domain.Account {
	return domain.Account{ID: "yen", Name: "Yen", Currency: "JPY", Class: domain.ClassAsset, Type: domain.TypeSavings,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: balance}
}

// lived is a household with one item of every sort.
func lived(t *testing.T) (*kerneltest.Fixture, API) {
	t.Helper()
	item := func(id, label string, amount money.Money, cadence domain.RecurringCadence, due time.Time, change ...func(*domain.Recurring)) domain.Recurring {
		r := domain.Recurring{ID: id, Label: label, Amount: amount, Cadence: cadence, NextDue: due, AccountID: "chk"}
		for _, c := range change {
			c(&r)
		}
		return r
	}
	f, api := setup(t,
		item("pay", "Paycheck", usd(240000), domain.CadenceBiweekly, day(3, 27)),
		item("rent", "Rent", usd(-150000), domain.CadenceMonthly, day(4, 1), func(r *domain.Recurring) { r.Autopost = true }),
		item("car-pay", "Car payment", usd(-48000), domain.CadenceMonthly, day(3, 25)),
		item("gym", "Gym membership", usd(-3000), domain.CadenceMonthly, day(3, 10), func(r *domain.Recurring) { r.CategoryID = "fun" }),
		item("phone", "Phone", usd(-4550), domain.CadenceMonthly, day(3, 18)),
		item("water", "Water", usd(-8000), domain.CadenceQuarterly, day(3, 12), func(r *domain.Recurring) { r.Autopay = true }),
		item("tax", "Property tax", usd(-120001), domain.CadenceYearly, day(12, 31), func(r *domain.Recurring) { r.SmoothIntoBudgets = true }),
		item("end", "Month-end club", usd(-1099), domain.CadenceMonthly, day(3, 31), func(r *domain.Recurring) { r.DueDay = 31 }),
		item("news", "Le Journal", money.New(-999, "EUR"), domain.CadenceWeekly, day(3, 20)),
		item("yen", "Tokyo Cloud", money.New(-1200, "JPY"), domain.CadenceMonthly, day(3, 22)),
		item("old", "Magazine", usd(-700), domain.CadenceMonthly, day(3, 2), func(r *domain.Recurring) { r.Paused = true }),
	)
	card := domain.Account{ID: "card", Name: "Visa", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeCreditCard,
		OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: usd(-90000), MinPayment: usd(3500), DueDayOfMonth: 5}
	car := kerneltest.All(t, f, kernel.Accounts)[slices.IndexFunc(kerneltest.All(t, f, kernel.Accounts), func(a domain.Account) bool { return a.ID == "car" })]
	car.DueDayOfMonth = 25
	kerneltest.Seed(t, f, kernel.Accounts, card, car)
	kerneltest.Seed(t, f, kernel.Transactions,
		spend("opening", "Opening", day(1, 1), usd(210000)),
		spend("tv1", "NETFLIX.COM 0142", day(1, 7), usd(-1599)), spend("tv2", "NETFLIX.COM 0177", day(2, 7), usd(-1599)), spend("tv3", "NETFLIX.COM 0193", day(3, 7), usd(-1599)),
		spend("gym1", "Gym membership", day(2, 10), usd(-3000)),
		spend("later", "Later", day(3, 30), usd(-99999)))
	kerneltest.Seed(t, f, kernel.TxnLinks, matched("gym", day(2, 10), "gym1", day(2, 10)))
	return f, api
}

func write(out *bytes.Buffer, p Page, a Agenda) {
	total := func(name string, v kernel.Total) { fmt.Fprintf(out, "%-10s %v %v\n", name, v.Amount, v.Missing) }
	opt := func(m *money.Money) string {
		if m == nil {
			return "-"
		}
		return fmt.Sprint(*m)
	}
	dues := func(all []Due) {
		for _, d := range all {
			fmt.Fprintf(out, "  %s %-11s %-15s %v (%s) item %q debt %q by %q %s\n", d.Day.Format(time.DateOnly), d.State, d.Name, d.Amount, opt(d.Value), d.ItemID, d.DebtID, d.TransactionID, opt(d.Paid))
		}
	}
	for _, i := range p.Items {
		fmt.Fprintf(out, "%-15s %-12s %v %s next %s; month %s, year %s, %d%%; debt %q\n", i.Name, i.Kind, i.Amount, i.Cadence, i.NextDue.Format(time.DateOnly), opt(i.Month), opt(i.Year), i.Percent, i.Debt)
	}
	total("in, month", p.In.Month)
	total("in, year", p.In.Year)
	total("out, month", p.Out.Month)
	total("out, year", p.Out.Year)
	for _, k := range p.Kinds {
		fmt.Fprintf(out, "%d %s: %v a month, %v a year\n", k.Count, k.Kind, k.Month.Amount, k.Year.Amount)
	}
	o := p.Opening
	fmt.Fprintf(out, "%s until %s: %d late, lowest %v on %s after %q, keep %v, without %v\n", o.Case, o.Until.Format(time.DateOnly), o.Late, o.Low.Amount, o.Low.Day.Format(time.DateOnly), o.LowAfter, o.Keep, o.Missing)
	for _, n := range p.Needs {
		fmt.Fprintf(out, "%s: %s by %v on %s after %q\n", n.Kind, n.Name, n.Amount.Amount, n.Day.Format(time.DateOnly), n.Cause)
	}
	for _, s := range p.Ahead {
		fmt.Fprintf(out, "%s %s to %s %q: %d come to %v %v\n", s.Kind, s.From.Format(time.DateOnly), s.To.Format(time.DateOnly), s.Income, s.Count, s.ToPay.Amount, s.ToPay.Missing)
		for _, d := range s.Dues {
			fmt.Fprintf(out, "  %s %-15s way %q ask %t dearer %t left %s\n", d.Day.Format(time.DateOnly), d.Name, d.Way, d.Ask, d.Dearer, opt(d.Left))
		}
	}
	for _, g := range p.Groups {
		fmt.Fprintf(out, "%s: %v a month, %v a year\n", g.Kind, g.Month.Amount, g.Year.Amount)
		for _, i := range g.Items {
			fmt.Fprintf(out, "  %s\n", i.Name)
		}
	}
	out.WriteString("overdue\n")
	dues(p.Overdue)
	fmt.Fprintf(out, "%d to post\n", p.ToPost)
	f := p.Forecast
	fmt.Fprintf(out, "forecast to %s: %v - %v + %v - %v = %v, missing %v %v; low %v on %s, %s; income %s\n", f.To.Format(time.DateOnly), f.Start.Amount, f.Overdrawn.Amount,
		f.In.Amount, f.Out.Amount, f.End, f.In.Missing, f.Out.Missing, f.Low.Amount, f.Low.Day.Format(time.DateOnly), f.Tight, f.NextIncome.Format(time.DateOnly))
	dues(f.Events)
	fmt.Fprintf(out, "agenda %s to %s: to pay %v %v, to come %v\n", a.From.Format(time.DateOnly), a.To.Format(time.DateOnly), a.ToPay.Amount, a.ToPay.Missing, a.ToCome.Amount)
	dues(a.Dues)
	for i, d := range a.Days {
		if i == 0 || d.Amount != a.Days[i-1].Amount {
			fmt.Fprintf(out, "  %s %v\n", d.Day.Format(time.DateOnly), d.Amount)
		}
	}
}

func TestPageMatchesRecordedResults(t *testing.T) {
	_, api := lived(t)
	p, err := api.Page(t.Context(), View{From: day(3, 1), To: day(4, 30)})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	write(&out, p, p.Agenda)
	got, want := strings.Split(out.String(), "\n"), strings.Split(strings.ReplaceAll(recorded, "\r\n", "\n"), "\n")
	if !slices.Equal(got, want) {
		at := 0
		for at < min(len(got), len(want)) && got[at] == want[at] {
			at++
		}
		t.Fatalf("differs from testdata/page.txt from line %d on; all results:\n%s", at+1, out.String())
	}
}

// look returns what the app noticed.
func look(t *testing.T, api API) (Review, error) {
	t.Helper()
	page, err := api.Page(t.Context(), View{})
	return page.Review, err
}

func agendaOf(t *testing.T, api API, from, to time.Time) (Agenda, error) {
	t.Helper()
	page, err := api.Page(t.Context(), View{From: from, To: to})
	return page.Agenda, err
}

// adds checks what every forecast promises.
func adds(t *testing.T, f Forecast, today time.Time) {
	t.Helper()
	if got := f.Start.Amount.Amount - f.Overdrawn.Amount.Amount + f.In.Amount.Amount - f.Out.Amount.Amount; got != f.End.Amount {
		t.Fatalf("%v - %v + %v - %v is not %v", f.Start.Amount, f.Overdrawn.Amount, f.In.Amount, f.Out.Amount, f.End)
	}
	if want := int(f.To.Sub(today).Hours()/24) + 1; len(f.Days) != want || !f.Days[0].Day.Equal(today) || f.Days[want-1].Amount != f.End {
		t.Fatalf("%d days, want %d ending with %v", len(f.Days), want, f.End)
	}
	found := false
	for _, d := range f.Days {
		if d.Amount.Amount < f.Low.Amount.Amount || d == f.Low != (!found && d.Amount == f.Low.Amount) {
			t.Fatalf("low is %+v, but %+v", f.Low, d)
		}
		found = found || d == f.Low
	}
	sum := f.Start.Amount.Amount - f.Overdrawn.Amount.Amount
	for _, e := range f.Events {
		if e.State != Open && e.State != Overdue && e.State != Entered {
			t.Fatalf("%+v is counted", e)
		}
		if e.Value != nil {
			sum += e.Value.Amount
		}
	}
	if sum != f.End.Amount {
		t.Fatalf("the events lead to %d, not to %v", sum, f.End)
	}
}

func TestForecastsAndAgendasAgree(t *testing.T) {
	cadences := []domain.RecurringCadence{domain.CadenceDaily, domain.CadenceWeekly, domain.CadenceBiweekly, domain.CadenceSemimonthly, domain.CadenceMonthly, domain.CadenceQuarterly, domain.CadenceYearly}
	codes := []string{"USD", "USD", "EUR", "JPY"}
	for seed := range uint64(60) {
		r := rand.New(rand.NewPCG(seed, 0))
		var items []domain.Recurring
		for i := range 1 + r.IntN(8) {
			item := domain.Recurring{ID: fmt.Sprint("r", i), Label: fmt.Sprint("Item ", i), Cadence: cadences[r.IntN(len(cadences))],
				Amount: money.New(int64(r.IntN(200000)-150000), codes[r.IntN(4)]), NextDue: day(3, 18).AddDate(0, 0, r.IntN(90)-45),
				Autopay: r.IntN(4) == 0, Autopost: r.IntN(3) == 0, Paused: r.IntN(6) == 0, AccountID: "chk"}
			if item.Amount.IsZero() {
				item.Amount.Amount = -1
			}
			items = append(items, item)
		}
		f, api := setup(t, items...)
		kerneltest.Seed(t, f, kernel.Transactions, spend("start", "Start", day(1, 1), usd(int64(r.IntN(500000)-100000))))
		// Some due dates are paid, in one of the three ways.
		paid := map[string]bool{}
		for _, item := range items {
			for i, due := range item.DueDates(day(3, 1), day(4, 20)) {
				switch r.IntN(5) {
				case 0:
					if item.Paused {
						mustDo(t, f, func(tx *kernel.Tx) error { return mark(tx, bills.RecurringBill(item.ID), due, f.Clock.Now()) })
						break
					}
					if _, err := api.MarkPaid(t.Context(), bills.RecurringBill(item.ID), due); err != nil {
						t.Fatal(err)
					}
				case 1:
					id := fmt.Sprint("t", item.ID, i)
					kerneltest.Seed(t, f, kernel.Transactions, spend(id, "Whatever", due, usd(-int64(1+r.IntN(500)))))
					kerneltest.Seed(t, f, kernel.TxnLinks, matched(item.ID, due, id, due))
				default:
					continue
				}
				paid[billmatch.Key(item.ID, due)] = true
			}
		}
		page, err := api.Page(t.Context(), View{})
		if err != nil {
			t.Fatal(err)
		}
		if page, err = api.Page(t.Context(), View{From: day(3, 1), To: page.Forecast.To}); err != nil {
			t.Fatal(err)
		}
		adds(t, page.Forecast, page.Today)
		agenda := page.Agenda
		if !slices.Equal(agenda.Days, page.Forecast.Days) {
			t.Fatalf("seed %d: the agenda and the forecast have other balances", seed)
		}
		key := func(d Due) string { return d.TransactionID + d.Day.String() + d.Amount.String() }
		var ahead, counted []string
		for _, d := range agenda.Dues {
			if paid[billmatch.Key(d.ItemID, d.Day)] && d.State != Settled && d.State != Entered {
				t.Fatalf("seed %d: %+v was paid", seed, d)
			}
			if d.State == Open || d.State == Entered {
				ahead = append(ahead, key(d))
			}
		}
		for _, d := range page.Forecast.Events {
			if d.State == Open || d.State == Entered {
				counted = append(counted, key(d))
			}
		}
		slices.Sort(ahead)
		slices.Sort(counted)
		if !slices.Equal(ahead, counted) {
			t.Fatalf("seed %d: the agenda has %v ahead, the forecast counts %v", seed, ahead, counted)
		}
		totals(t, page)
	}
}

// totals checks that the yearly figures of the items add up to those of the page and that each
// monthly total is rounded once from its yearly total (docs/adr/0002-money.md, rule 3).
func totals(t *testing.T, p Page) {
	t.Helper()
	sum := map[bool]int64{}
	for _, item := range p.Items {
		if !item.InUse() || item.Year == nil {
			continue
		}
		sum[item.Kind == Income] += max(item.Year.Amount, -item.Year.Amount)
		if off := 12*item.Month.Amount - item.Year.Amount; off > 6 || off < -6 {
			t.Fatalf("%v a month is not %v a year", item.Month, item.Year)
		}
	}
	if sum[true] != p.In.Year.Amount.Amount || sum[false] != p.Out.Year.Amount.Amount {
		t.Fatalf("the items add up to %v and %v a year, the page says %v and %v", sum[true], sum[false], p.In.Year.Amount, p.Out.Year.Amount)
	}
	inMonth, err := recurringview.Monthly(p.In.Year.Amount)
	if err != nil {
		t.Fatal(err)
	}
	outMonth, err := recurringview.Monthly(p.Out.Year.Amount)
	if err != nil {
		t.Fatal(err)
	}
	if p.In.Month.Amount != inMonth || p.Out.Month.Amount != outMonth {
		t.Fatalf("monthly totals %v and %v do not match rounded yearly totals %v and %v", p.In.Month.Amount, p.Out.Month.Amount, inMonth, outMonth)
	}
	var kinds [2]int64
	for _, k := range p.Kinds {
		at := 1
		if k.Kind == Income {
			at = 0
		}
		kinds[at] += k.Year.Amount.Amount
	}
	if kinds != [2]int64{p.In.Year.Amount.Amount, p.Out.Year.Amount.Amount} {
		t.Fatalf("the kinds add up to %v, the page says %v and %v", kinds, p.In.Year.Amount, p.Out.Year.Amount)
	}
}

func TestAnOverdraftIsPartOfTheForecast(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 20)))
	savings := yen(money.New(5000, "JPY"))
	savings.ID, savings.Currency, savings.OpeningBalance = "sav", "USD", usd(100000)
	kerneltest.Seed(t, f, kernel.Accounts, savings, yen(money.New(5000, "JPY")))
	kerneltest.Seed(t, f, kernel.Transactions, spend("x", "Shop", day(3, 1), usd(-20000)))
	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	got := page.Forecast
	if got.Start.Amount != usd(100000) || !slices.Equal(got.Start.Missing, []string{"JPY"}) || got.Overdrawn.Amount != usd(20000) || got.End != usd(77000) {
		t.Errorf("start %+v, overdrawn %+v, end %v", got.Start, got.Overdrawn, got.End)
	}
	if !got.NextIncome.IsZero() || !got.To.Equal(day(4, 17)) || got.Tight != Calm {
		t.Errorf("income %v, to %v, %s", got.NextIncome, got.To, got.Tight)
	}
}

// Two overdrawn accounts that pay a bill are both named, and the one that lacks more comes first.
func TestTheLargerOverdraftIsNamedFirst(t *testing.T) {
	second := bill("phone", day(3, 21))
	second.AccountID = "sav"
	f, api := setup(t, bill("gym", day(3, 20)), second)
	savings := yen(usd(-500_00))
	savings.ID, savings.Currency = "sav", "USD"
	kerneltest.Seed(t, f, kernel.Accounts, savings)
	kerneltest.Seed(t, f, kernel.Transactions, spend("x", "Shop", day(3, 1), usd(-200_00)))
	page, err := api.Page(t.Context(), View{SkipReview: true})
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for _, need := range page.Needs {
		if need.Kind == AccountOverdrawn {
			named = append(named, need.ID)
		}
	}
	if !slices.Equal(named, []string{"sav", "chk"}) {
		t.Errorf("named %v", named)
	}
}

// ¥5,000 is a larger number than $40.00 and less money.
func TestAnOverdraftIsAsLargeAsItIsWorth(t *testing.T) {
	second := bill("phone", day(3, 21))
	second.AccountID, second.Amount = "yen", money.New(-900, "JPY")
	f, api := setup(t, bill("gym", day(3, 20)), second)
	mustDo(t, f, func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		household.FXRates = currency.Quotes(map[string]float64{"JPY": 0.0065})
		return kernel.PutSettings(tx, household)
	})
	kerneltest.Seed(t, f, kernel.Accounts, yen(money.New(-5000, "JPY")))
	kerneltest.Seed(t, f, kernel.Transactions, spend("x", "Shop", day(3, 1), usd(-40_00)))
	page, err := api.Page(t.Context(), View{SkipReview: true})
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for _, need := range page.Needs {
		if need.Kind == AccountOverdrawn {
			named = append(named, need.ID)
		}
	}
	if !slices.Equal(named, []string{"chk", "yen"}) {
		t.Errorf("named %v", named)
	}
}

// #574: what was cancelled still counted in the totals, the forecast and the list of what is late, and was
// still booked.
func TestWhatIsCancelledNoLongerCounts(t *testing.T) {
	tv, gym, rent := bill("tv", day(3, 10)), bill("gym", day(3, 25)), bill("rent", day(4, 1))
	tv.Autopost = true
	tv.Label, rent.Label = "Netflix", "Rent"
	f, api := setup(t, tv, gym, rent)
	before, err := api.Page(t.Context(), View{})
	if err != nil || before.ToPost != 1 {
		t.Fatalf("%d to post, %v", before.ToPost, err)
	}
	mustDo(t, f, func(tx *kernel.Tx) error {
		return kernel.Create(tx, kernel.Cancellations, domain.SubscriptionCancellation{ID: "c", SubName: tv.Label, CancelledOn: day(3, 1)})
	})
	if _, err := api.Cancel(t.Context(), gym.Label); err != nil {
		t.Fatal(err)
	}
	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	if posted, err := api.PostDue(t.Context()); err != nil || posted.Count != 0 || page.ToPost != 0 {
		t.Errorf("%d to post, %d booked, %v", page.ToPost, posted.Count, err)
	}
	if len(page.Overdue) != 0 || len(page.Forecast.Events) != 1 || page.Forecast.Events[0].ItemID != "rent" {
		t.Errorf("%v is late, %v ahead", page.Overdue, page.Forecast.Events)
	}
	if want := page.Items[0]; want.ID != "rent" || page.Out.Year.Amount != want.Year.Abs() || want.Percent != 100 {
		t.Errorf("%v goes out a year, %+v", page.Out.Year.Amount, want)
	}
	for _, item := range page.Items[1:] {
		if item.InUse() || !item.NextDue.IsZero() || item.Percent != 0 {
			t.Errorf("%+v was cancelled", item)
		}
	}
	totals(t, page)
	if _, err := api.Uncancel(t.Context(), gym.Label); err != nil {
		t.Fatal(err)
	}
	if page, err = api.Page(t.Context(), View{}); err != nil || len(page.Forecast.Events) != 2 {
		t.Errorf("%v ahead after taking it back, %v", page.Forecast.Events, err)
	}
}

// What is entered for a due date ahead of time is one line of the agenda, on the day the money moves.
func TestAPaymentEnteredAheadIsListedOnce(t *testing.T) {
	f, api := setup(t, bill("rent", day(4, 1)))
	kerneltest.Seed(t, f, kernel.Transactions, spend("april", "Landlord", day(3, 30), usd(-3100)))
	kerneltest.Seed(t, f, kernel.TxnLinks, matched("rent", day(4, 1), "april", day(4, 1)))
	agenda, err := agendaOf(t, api, day(3, 1), day(4, 30))
	if err != nil {
		t.Fatal(err)
	}
	var ahead []Due
	for _, d := range agenda.Dues {
		if !d.Day.Before(day(3, 18)) {
			ahead = append(ahead, d)
		}
	}
	if len(ahead) != 1 || ahead[0].State != Entered || ahead[0].ItemID != "rent" || !ahead[0].Day.Equal(day(3, 30)) || agenda.ToPay.Amount != usd(3100) {
		t.Errorf("%+v, to pay %v", ahead, agenda.ToPay.Amount)
	}
}

func TestTheAmountToKeepIsReadFromTheSettings(t *testing.T) {
	f, api := lived(t)
	mustDo(t, f, func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, bills.PlanKey, `{"minKeepMinor":99999999}`)
	})
	if page, err := api.Page(t.Context(), View{}); err != nil || page.Forecast.Tight != BelowKeep {
		t.Errorf("%s, %v", page.Forecast.Tight, err)
	}
}

func TestAgendaRange(t *testing.T) {
	_, api := lived(t)
	for name, r := range map[string][2]time.Time{
		"backwards": {day(3, 2), day(3, 1)}, "too long": {day(3, 1).AddDate(-3, 0, 0), day(3, 1)}, "too far": {day(3, 1).AddDate(3, 0, 0), day(3, 2).AddDate(3, 0, 0)},
	} {
		_, err := agendaOf(t, api, r[0], r[1])
		t.Log(name)
		refused(t, err, ProblemRange)
	}
	past, err := agendaOf(t, api, day(1, 1), day(2, 28))
	if err != nil || len(past.Days) != 0 || len(past.Dues) == 0 {
		t.Errorf("in the past: %d dues, %d balances, %v", len(past.Dues), len(past.Days), err)
	}
	later, err := agendaOf(t, api, day(5, 1), day(5, 31))
	if err != nil || len(later.Days) != 31 || !later.Days[0].Day.Equal(day(5, 1)) {
		t.Fatalf("May has %d balances, %v", len(later.Days), err)
	}
	for _, d := range later.Dues {
		if d.State != Open {
			t.Errorf("%s is %s", d.Name, d.State)
		}
	}
	// Looking further ahead shows every due date, however often one comes.
	f, api := setup(t, domain.Recurring{ID: "d", Label: "Daily", Amount: usd(-100), Cadence: domain.CadenceDaily, NextDue: day(3, 18), AccountID: "chk"})
	_ = f
	if long, err := agendaOf(t, api, day(3, 18), day(3, 18).AddDate(0, 0, 799)); err != nil || len(long.Dues) != 800 || len(long.Days) != 800 {
		t.Errorf("%d daily due dates, %v", len(long.Dues), err)
	}
}

func TestReview(t *testing.T) {
	f, api := lived(t)
	review, err := look(t, api)
	if err != nil {
		t.Fatal(err)
	}
	all := append(slices.Clone(review.Found), review.Weak...)
	at := slices.IndexFunc(all, func(f Found) bool { return strings.Contains(strings.ToLower(f.Name), "netflix") })
	if at < 0 {
		t.Fatalf("found %+v", all)
	}
	tv := all[at]
	if tv.Amount != usd(-1599) || tv.Rhythm != Rhythm(domain.CadenceMonthly) || tv.Count != 3 || tv.Day != 7 || len(tv.Charges) != 3 || tv.Charges[0].TransactionID != "tv1" || tv.Account != "Checking" || tv.Changed {
		t.Errorf("found %+v", tv)
	}
	receipt, err := api.Dismiss(t.Context(), tv.Signature, tv.Name)
	if err != nil {
		t.Fatal(err)
	}
	has := func() bool {
		review, err := look(t, api)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(append(review.Found, review.Weak...), func(f Found) bool { return f.Signature == tv.Signature })
	}
	if review, err := look(t, api); err != nil || has() || !reflect.DeepEqual(review.Dismissed, []recurringreview.Dismissed{{Signature: tv.Signature, Name: tv.Name}}) {
		t.Errorf("after dismissing: %+v, %v", review.Dismissed, err)
	}
	if _, err := f.Undo(t.Context(), receipt); err != nil || !has() {
		t.Error("undo did not bring it back")
	}
	if _, err := api.Dismiss(t.Context(), tv.Signature, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Restore(t.Context(), tv.Signature); err != nil || !has() {
		t.Errorf("not restored: %v", err)
	}
	if _, err := api.Track(t.Context(), tv.Charge("tv")); err != nil || has() {
		t.Errorf("found again after tracking it: %v", err)
	}
	_, err = api.Dismiss(t.Context(), "", "x")
	refused(t, err, ProblemName)
}

func TestConfirmASubscription(t *testing.T) {
	_, api := setup(t, bill("x", day(3, 25)))
	kind := func() Kind {
		page, err := api.Page(t.Context(), View{})
		if err != nil {
			t.Fatal(err)
		}
		return page.Items[0].Kind
	}
	odd := Draft{ID: "odd", Name: "Quux", Amount: usd(-900), Cadence: domain.CadenceMonthly, NextDue: day(3, 19), AccountID: "chk"}
	if _, err := api.Add(t.Context(), odd); err != nil || kind() != Commitment {
		t.Fatalf("%s, %v", kind(), err)
	}
	for range 2 {
		if _, err := api.Confirm(t.Context(), " QUUX "); err != nil || kind() != Subscription {
			t.Fatalf("confirmed, but %s, %v", kind(), err)
		}
	}
	_, err := api.Confirm(t.Context(), " ")
	refused(t, err, ProblemName)
}

func TestReviewNoticesPrices(t *testing.T) {
	// The price is in euros; the page used to show the household's dollars as if they were euros.
	web := domain.Recurring{ID: "web", Label: "Hetzner", Amount: money.New(-2000, "EUR"), Cadence: domain.CadenceMonthly, NextDue: day(4, 3), AccountID: "eur", CategoryID: "fun"}
	f, api := setup(t, web)
	kerneltest.Seed(t, f, kernel.Budgets, domain.Budget{ID: "fun-budget", Name: "Fun", CategoryID: "fun", Period: domain.PeriodMonthly, Limit: usd(10000), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared})
	kerneltest.Seed(t, f, kernel.Accounts, yen(money.New(0, "JPY")))
	for i, on := range []time.Time{day(1, 4), day(2, 4), day(3, 4)} {
		charge := spend(fmt.Sprint("w", i), "HETZNER", on, money.New(-2600, "EUR"))
		charge.AccountID = "eur"
		other := spend(fmt.Sprint("y", i), "Hetzner", on, money.New(-1, "JPY"))
		other.AccountID = "yen"
		kerneltest.Seed(t, f, kernel.Transactions, charge, other)
	}
	review, err := look(t, api)
	if err != nil {
		t.Fatal(err)
	}
	if len(review.Prices) != 1 || !slices.Equal(review.Missing, []string{"JPY"}) {
		t.Fatalf("prices %+v, missing %v", review.Prices, review.Missing)
	}
	if web, err := api.Item(t.Context(), "web"); err != nil || web.Price == nil || web.Price.New != money.New(2600, "EUR") {
		t.Errorf("the item does not name its new price: %+v, %v", web.Price, err)
	}
	got := review.Prices[0]
	if got.Old != money.New(2000, "EUR") || got.New != money.New(2600, "EUR") || got.Times < 2 || got.BudgetID != "fun-budget" || got.Now != usd(10000) || got.After != usd(10750) {
		t.Fatalf("got %+v", got)
	}
	if _, err := api.AcceptPrice(t.Context(), PriceChange{ID: got.ItemID, Price: got.New, BudgetID: got.BudgetID}); err != nil {
		t.Fatal(err)
	}
	if review, err = look(t, api); err != nil || len(review.Prices) != 0 {
		t.Errorf("after accepting it: %+v, %v", review.Prices, err)
	}
	if after := kerneltest.All(t, f, kernel.Budgets)[0]; after.Limit != usd(10750) {
		t.Errorf("the budget is %+v", after)
	}
}

// The price went up by 10% in February. A higher one entered for a later day has not been charged yet.
func TestAPriceIsWhatWasCharged(t *testing.T) {
	f, api := setup(t, bill("gym", day(4, 15)))
	for i, minor := range []int64{-3000, -3000, -3300, -3300, -9900} {
		kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprint("g", i), "Gym", day(time.Month(i), 1), usd(minor)))
	}
	page, err := api.Page(t.Context(), View{})
	if err != nil {
		t.Fatal(err)
	}
	if at := slices.IndexFunc(page.Items, func(i Item) bool { return i.ID == "gym" }); at < 0 || page.Items[at].Risen != 10 {
		t.Errorf("%+v", page.Items)
	}
}

// A price that was raised on March 1, 2025 is marked up to the last day of February 2026.
func TestAPriceIsNotNewForGood(t *testing.T) {
	for today, want := range map[time.Time]int{day(2, 28): 10, day(3, 1): 0} {
		f, api := setup(t, bill("gym", day(4, 15)))
		f.Clock.Set(today)
		for i := range 14 {
			minor := int64(-3300)
			if i < 2 {
				minor = -3000
			}
			kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprint("g", i), "Gym", time.Date(2025, time.Month(1+i), 1, 0, 0, 0, 0, time.UTC), usd(minor)))
		}
		page, err := api.Page(t.Context(), View{})
		if err != nil {
			t.Fatal(err)
		}
		if at := slices.IndexFunc(page.Items, func(i Item) bool { return i.ID == "gym" }); at < 0 || page.Items[at].Risen != want {
			t.Errorf("on %s: %+v, want %d%%", today.Format(time.DateOnly), page.Items, want)
		}
	}
}

func TestReviewWatchesWhatEnded(t *testing.T) {
	gone := bill("gone", day(3, 15))
	gone.Label = "Storage unit"
	f, api := setup(t, gone)
	for i, on := range []time.Time{day(1, 15).AddDate(0, -4, 0), day(1, 15).AddDate(0, -3, 0), day(1, 15).AddDate(0, -2, 0), day(1, 15).AddDate(0, -1, 0)} {
		kerneltest.Seed(t, f, kernel.Transactions, spend(fmt.Sprint("s", i), "Storage unit", on, usd(-3000)))
	}
	kerneltest.Seed(t, f, kernel.Accounts, yen(money.New(0, "JPY")))
	for i, account := range []domain.Account{{ID: "chk", Currency: "USD"}, {ID: "eur", Currency: "EUR"}, {ID: "yen", Currency: "JPY"}} {
		charge := spend(fmt.Sprint("a", i), "Hulu", day(3, 16+i), money.New(-1000, account.Currency))
		charge.AccountID = account.ID
		kerneltest.Seed(t, f, kernel.Transactions, charge)
	}
	mustDo(t, f, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Cancellations, domain.SubscriptionCancellation{ID: "c", SubName: "Hulu", CancelledOn: day(1, 10)})
	})
	review, err := look(t, api)
	if err != nil {
		t.Fatal(err)
	}
	if len(review.Stopped) != 1 || review.Stopped[0].ItemID != "gone" || review.Stopped[0].Missed != 2 || !review.Stopped[0].Last.Equal(day(1, 15).AddDate(0, -1, 0)) {
		t.Errorf("stopped %+v", review.Stopped)
	}
	if unit, err := api.Item(t.Context(), "gone"); err != nil || unit.Stopped == nil || unit.Stopped.Missed != 2 {
		t.Errorf("the item does not say that it stopped: %+v, %v", unit.Stopped, err)
	}
	if len(review.Charging) != 1 {
		t.Fatalf("charging %+v", review.Charging)
	}
	if got := review.Charging[0]; got.Name != "Hulu" || got.Count != 3 || got.Total.Amount != usd(2250) || !slices.Equal(got.Total.Missing, []string{"JPY"}) || !got.Last.Equal(day(3, 18)) {
		t.Errorf("charging %+v", got)
	}
	if _, err := api.Cancel(t.Context(), "storage unit"); err != nil {
		t.Fatal(err)
	}
	if review, err = look(t, api); err != nil || len(review.Stopped) != 0 {
		t.Errorf("a cancelled item is reported as stopped: %+v, %v", review.Stopped, err)
	}
}

// answers asks everything there is to ask, and returns the questions that were answered.
func answers(t *testing.T, api API) (answered []string) {
	t.Helper()
	ctx := t.Context()
	for name, ask := range map[string]func() error{
		"page":    func() error { _, err := api.Page(ctx, View{}); return err },
		"month":   func() error { _, err := api.Page(ctx, View{From: day(3, 1), To: day(3, 31)}); return err },
		"review":  func() error { _, err := api.Review(ctx); return err },
		"item":    func() error { _, err := api.Item(ctx, "gym"); return err },
		"later":   func() error { _, err := api.Later(ctx); return err },
		"export":  func() error { _, err := api.Export(ctx, View{}); return err },
		"choices": func() error { _, err := api.Choices(ctx); return err },
	} {
		if ask() == nil {
			answered = append(answered, name)
		}
	}
	slices.Sort(answered)
	return answered
}

func TestQueriesReportBrokenRecords(t *testing.T) {
	// Paying later needs no budgets, and only one item looks at goals. What a debt asks for needs the names of the
	// categories, which can say that something on a card is interest.
	for table, fine := range map[string][]string{
		"recurring": nil, "accounts": nil, "transactions": nil, "categories": nil, "budgets": {"later"},
		"goals": {"choices", "export", "later", "month", "page", "review"},
	} {
		f, api := lived(t)
		f.Unreadable("a page names what it cannot read")
		f.Store.Write(t, table, "broken", "not a record")
		if got := answers(t, api); !slices.Equal(got, fine) {
			t.Errorf("%s: answered %v", table, got)
		}
		if _, err := api.AcceptPrice(t.Context(), PriceChange{ID: "gym", Price: usd(1), BudgetID: "none"}); err == nil {
			t.Errorf("%s: a budget that does not exist was raised", table)
		}
	}
	for _, table := range []string{"recurring", "accounts", "transactions", "categories", "budgets", "txnlinks", "payeealiases", "subcancellations"} {
		f, api := lived(t)
		f.Unreadable("a page names what it cannot read")
		f.Store.Write(t, table, "broken", "not a record")
		if _, err := api.Page(t.Context(), View{}); err == nil {
			t.Errorf("%s: nothing was reported", table)
		}
	}
	for key, space := range map[string]kernel.Keyspace{confirmedKey: kernel.Values, bills.CardDeclinedKey: kernel.Values, bills.PlanKey: kernel.Values, bills.PaidKey: kernel.Values, bills.KeepKey: kernel.Values, recurringreview.DecisionsKey: kernel.SettingValues} {
		f, api := lived(t)
		f.Unreadable("a page names what it cannot read")
		mustDo(t, f, func(tx *kernel.Tx) error { return kernel.SetValue(tx, space, key, "[") })
		if _, err := api.Page(t.Context(), View{}); err != nil {
			t.Errorf("%s: one saved value closes the page: %v", key, err)
		}
	}
}

func TestDecisionsLeaveWhatTheyCannotReadAlone(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	mustDo(t, f, func(tx *kernel.Tx) error {
		if err := kernel.SetValue(tx, kernel.SettingValues, recurringreview.DecisionsKey, "["); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, confirmedKey, "[")
	})
	before := f.Store.Dump()
	if _, err := api.Dismiss(t.Context(), "x", "X"); err == nil {
		t.Error("the decisions were replaced")
	}
	if _, err := api.Confirm(t.Context(), "x"); err == nil {
		t.Error("the confirmed names were replaced")
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("something was saved")
	}
}

// A total that no longer fits is an error, never a wrong figure.
func TestTotalsNeverWrapAround(t *testing.T) {
	const most = 1<<63 - 1
	for name, amounts := range map[string][]int64{
		"a year": {-most / 2}, "all items": {-most / 13, -most / 13}, "the smallest": {-most - 1},
	} {
		var items []domain.Recurring
		for i, amount := range amounts {
			item := bill(fmt.Sprint("b", i), day(3, 20))
			item.Amount = usd(amount)
			items = append(items, item)
		}
		_, api := setup(t, items...)
		if page, err := api.Page(t.Context(), View{}); err == nil {
			t.Errorf("%s: %+v", name, page.Out)
		}
	}
	f, api := setup(t, bill("gym", day(3, 20)))
	full := yen(money.Money{})
	full.Currency, full.OpeningBalance = "USD", usd(most)
	other := full
	other.ID = "other"
	kerneltest.Seed(t, f, kernel.Accounts, full, other)
	f.Broken("two accounts hold more than an amount can", integrity.CheckNetWorth)
	if page, err := api.Page(t.Context(), View{}); err == nil {
		t.Errorf("cash: %+v", page.Forecast.Start)
	}
}
