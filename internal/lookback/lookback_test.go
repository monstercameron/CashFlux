// SPDX-License-Identifier: MIT

package lookback

import (
	"fmt"
	"math"
	"math/rand"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func on(text string) time.Time {
	day, err := time.Parse(time.DateOnly, text)
	if err != nil {
		panic(err)
	}
	return day
}

func span(from, to string) Period { return Period{From: on(from), To: on(to)} }

func usd(amount int64) money.Money { return money.New(amount, "USD") }

func payment(id, day string, amount int64, category string) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "checking", Date: on(day), Amount: usd(amount), CategoryID: category}
}

var rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}

func book(t *testing.T, asked Asked, links []domain.TxnLink, all ...domain.Transaction) *Book {
	t.Helper()
	b, err := New(all, links, rates, on("2026-12-22"), asked)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func must[T any](t *testing.T) func(T, error) T {
	return func(value T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

var own = ByCategory(func(id string) string { return id })

func TestThePeriodBefore(t *testing.T) {
	for _, c := range []struct {
		name      string
		got, want Period
	}{
		{"a month that runs", Month(on("2026-12-22")).Until(on("2026-12-22")).MonthsBack(1, false), span("2026-11-01", "2026-11-22")},
		{"the last day of a month that runs", span("2026-12-01", "2026-12-31").MonthsBack(1, false), span("2026-11-01", "2026-11-30")},
		{"February that runs is not all of January", span("2026-02-01", "2026-02-28").MonthsBack(1, false), span("2026-01-01", "2026-01-28")},
		{"February that is over is", span("2026-02-01", "2026-02-28").MonthsBack(1, true), span("2026-01-01", "2026-01-31")},
		{"a leap day", span("2028-02-01", "2028-02-29").MonthsBack(12, true), span("2027-02-01", "2027-02-28")},
		{"the year before a leap year", span("2029-02-01", "2029-02-28").MonthsBack(12, true), span("2028-02-01", "2028-02-29")},
		{"twelve months", LastMonths(on("2026-12-22"), 12).Until(on("2026-12-22")).MonthsBack(12, false), span("2025-01-01", "2025-12-22")},
		{"the days before", span("2026-12-01", "2026-12-07").DaysBefore(), span("2026-11-24", "2026-11-30")},
		{"a year", Year(2026).MonthsBack(12, true), Year(2025)},
	} {
		if c.got != c.want {
			t.Errorf("%s: %v, want %v", c.name, c.got, c.want)
		}
	}
}

// The one rule for what a time is compared with, on every page.
func TestWhatATimeIsComparedWith(t *testing.T) {
	for _, c := range []struct {
		name, today string
		of, want    Period
	}{
		{"a month that is over", "2026-12-22", span("2026-06-01", "2026-06-30"), span("2026-05-01", "2026-05-31")},
		{"a quarter that is over", "2026-12-22", span("2026-04-01", "2026-06-30"), span("2026-01-01", "2026-03-31")},
		{"a year that is over", "2026-12-22", Year(2025), Year(2024)},
		{"a month that runs", "2026-12-28", Month(on("2026-12-28")), span("2026-11-01", "2026-11-28")},
		{"its days up to today", "2026-12-28", span("2026-12-01", "2026-12-28"), span("2026-11-01", "2026-11-28")},
		{"the first day of a month", "2026-12-01", Month(on("2026-12-01")), span("2026-11-01", "2026-11-01")},
		{"a day that February does not have", "2026-03-31", Month(on("2026-03-31")), span("2026-02-01", "2026-02-28")},
		{"the last day of February", "2026-02-28", Month(on("2026-02-28")), span("2026-01-01", "2026-01-28")},
		{"February when it is over", "2026-03-01", Month(on("2026-02-28")), span("2026-01-01", "2026-01-31")},
		{"February 29", "2028-02-29", Month(on("2028-02-29")), span("2028-01-01", "2028-01-29")},
		{"the year of February 29", "2028-02-29", Year(2028), span("2027-01-01", "2027-02-28")},
		{"a quarter that runs", "2026-05-31", span("2026-04-01", "2026-06-30"), span("2026-01-01", "2026-02-28")},
		{"a year that runs", "2026-03-10", Year(2026), span("2025-01-01", "2025-03-10")},
		{"a month that is still to come", "2026-12-22", span("2027-02-01", "2027-02-28"), span("2027-01-01", "2027-01-31")},
		{"other days", "2026-12-22", span("2026-12-01", "2026-12-07"), span("2026-11-24", "2026-11-30")},
		{"days that end today", "2026-12-22", span("2026-12-16", "2026-12-22"), span("2026-12-09", "2026-12-15")},
	} {
		if got := c.of.Before(on(c.today)); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestStepsCoverEveryDayOnce(t *testing.T) {
	random := rand.New(rand.NewSource(1))
	for range 2000 {
		from := on("2020-01-01").AddDate(0, 0, random.Intn(3000))
		p := Period{From: from, To: from.AddDate(0, 0, random.Intn(1500))}
		for _, unit := range []Unit{ByDay, ByMonth, ByYear} {
			next := p.From
			for _, step := range p.Steps(unit) {
				if step.From != next || step.To.Before(step.From) {
					t.Fatalf("%v by %v: step %v does not start on %v", p, unit, step, next)
				}
				next = step.To.AddDate(0, 0, 1)
			}
			if next != p.To.AddDate(0, 0, 1) {
				t.Fatalf("%v by %v ends on %v", p, unit, next)
			}
		}
	}
}

func TestUnits(t *testing.T) {
	for _, c := range []struct {
		p    Period
		want Unit
	}{
		{Month(on("2026-12-01")), ByDay},
		{span("2026-11-20", "2026-12-20"), ByDay},
		{span("2026-11-20", "2026-12-21"), ByMonth},
		{LastMonths(on("2026-12-22"), 24), ByMonth},
		{LastMonths(on("2026-12-22"), 25), ByYear},
	} {
		if got := UnitFor(c.p); got != c.want {
			t.Errorf("%v: unit %v, want %v", c.p, got, c.want)
		}
	}
}

func TestFinishedSteps(t *testing.T) {
	steps := span("2026-08-10", "2026-12-31").Steps(ByMonth)
	var got []string
	for _, step := range steps {
		if step.Finished(on("2026-12-22"), on("2026-10-01")) {
			got = append(got, step.From.Format("2006-01"))
		}
	}
	if want := []string{"2026-10", "2026-11"}; !slices.Equal(got, want) {
		t.Errorf("finished %v, want %v", got, want)
	}
	if steps[0].Whole || steps[2].Finished(on("2026-12-22"), on("2026-10-02")) || steps[2].Finished(on("2026-12-22"), time.Time{}) {
		t.Error("a step counts that is cut off or begins before the records")
	}
}

func TestFlowCountsWhatWasSpentAndEarned(t *testing.T) {
	transfer := payment("move", "2026-12-05", -50000, "")
	transfer.TransferAccountID = "savings"
	back := transfer
	back.ID, back.AccountID, back.TransferAccountID, back.Amount = "move-in", "savings", "checking", usd(50000)
	leftOut := payment("left", "2026-12-06", -31000, "food")
	leftOut.ExcludeFromReports = true
	euro := payment("euro", "2026-12-07", 0, "food")
	euro.Amount = money.New(-1000, "EUR")
	franc := payment("franc", "2026-12-08", 0, "food")
	franc.Amount = money.New(-700, "CHF")
	links := []domain.TxnLink{{ID: "l", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"shoes", "refund"}}}
	b := book(t, Asked{}, links,
		payment("pay", "2026-12-01", 300000, "salary"), payment("shoes", "2026-12-02", -10000, "clothes"),
		payment("refund", "2026-12-20", 4000, "clothes"), payment("later", "2026-12-23", -999, "food"),
		payment("before", "2026-11-30", -5555, "food"), transfer, back, leftOut, euro, franc)
	december := Month(on("2026-12-22"))
	flow := must[Flow](t)(b.Flow(december))
	if flow.In.Amount != usd(300000) || flow.Out.Amount != usd(6000+1100) || flow.Kept.Amount != usd(292900) {
		t.Errorf("flow %+v", flow)
	}
	if flow.In.Count != 1 || flow.Out.Count != 3 || flow.Kept.Count != 4 {
		t.Errorf("counts %+v", flow)
	}
	if !slices.Equal(flow.Out.NoRate, []string{"CHF"}) || len(flow.In.NoRate) != 0 || !slices.Equal(flow.Kept.NoRate, []string{"CHF"}) {
		t.Errorf("missing rates %+v", flow)
	}
	scope := must[Scope](t)(b.Scope(december))
	want := Scope{Counted: 5, Accounts: 1, Transfers: 1, LeftOut: 1, LeftOutSum: Sum{Amount: usd(31000), Count: 1, Entries: 1}, CorrectedSum: Sum{Amount: usd(0)}, Later: 1, Converted: []string{"EUR"}}
	if !reflect.DeepEqual(scope, want) {
		t.Errorf("scope %+v, want %+v", scope, want)
	}
	if first, ok := b.First(); !ok || first != on("2026-11-30") {
		t.Errorf("first %v %v", first, ok)
	}
}

func TestEntriesAreInTheOrderOfTheirDays(t *testing.T) {
	late := payment("late", "2026-03-02", -100, "food")
	late.Date = late.Date.Add(20 * time.Hour)
	all := []domain.Transaction{late, payment("c", "2026-03-03", -100, "food"), payment("early", "2026-03-02", -100, "food"), payment("a", "2026-03-01", -100, "food")}
	all[2].AccountID = "card"
	before := slices.Clone(all)
	for _, test := range []struct {
		name  string
		asked Asked
		want  []string
	}{
		{"all", Asked{}, []string{"a", "late", "early", "c"}},
		{"one account", Asked{Account: func(id string) bool { return id == "checking" }}, []string{"a", "late", "c"}},
		{"some lines", Asked{Line: func(t domain.Transaction, _ counted.Line) bool { return t.ID != "a" }}, []string{"late", "early", "c"}},
	} {
		var got []string
		for _, entry := range book(t, test.asked, nil, all...).Entries(span("2026-03-01", "2026-03-03"), Out) {
			got = append(got, entry.Transaction.ID)
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: got %v, want %v", test.name, got, test.want)
		}
	}
	if !reflect.DeepEqual(all, before) {
		t.Error("the transactions it was given are in another order")
	}
}

func TestTransfersAreCountedOnce(t *testing.T) {
	leg := func(id, account, other, group string, amount int64) domain.Transaction {
		t := payment(id, "2026-12-05", amount, "")
		t.AccountID, t.TransferAccountID, t.TransferGroupID = account, other, group
		return t
	}
	all := []domain.Transaction{leg("a", "one", "two", "g", -5), leg("b", "two", "one", "g", 5), leg("c", "one", "two", "", -7), leg("d", "two", "one", "", 7)}
	for _, asked := range []Asked{{}, {Account: func(id string) bool { return id == "one" }}, {Account: func(id string) bool { return id == "two" }}} {
		if scope := must[Scope](t)(book(t, asked, nil, all...).Scope(Month(on("2026-12-01")))); scope.Transfers != 2 {
			t.Errorf("%d transfers, want 2", scope.Transfers)
		}
	}
}

func TestOnlyTheLinesAskedFor(t *testing.T) {
	shop := payment("shop", "2026-12-02", -21040, "")
	shop.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: usd(-15000)}, {CategoryID: "toys", Amount: usd(-6040), MemberID: "sam"}}
	b := book(t, Asked{
		Account: func(id string) bool { return id == "checking" },
		Line: func(t domain.Transaction, line counted.Line) bool {
			return t.LineBelongsTo(line.Split, domain.Account{}, "sam")
		},
	}, nil, shop, payment("other", "2026-12-03", -100, "food"))
	december := Month(on("2026-12-22"))
	if flow := must[Flow](t)(b.Flow(december)); flow.Out.Amount != usd(6040) {
		t.Errorf("out %v", flow.Out)
	}
	if rows := must[[]Row](t)(b.Rows(december, Out, own)); len(rows) != 1 || rows[0].Key != "toys" {
		t.Errorf("rows %+v", rows)
	}
}

func TestTags(t *testing.T) {
	for want, tags := range map[string][]string{"": {" "}, "trip": {"trip", "Trip", ""}, SeveralTags: {"trip", "gift"}} {
		if got := ByTag()(domain.Transaction{Tags: tags}, counted.Line{}); got[0].Key != want {
			t.Errorf("%q: %q, want %q", tags, got[0].Key, want)
		}
	}
}

func TestPeople(t *testing.T) {
	accts := map[string]domain.Account{
		"solo":     {ID: "solo", OwnerID: "sam", Scope: domain.ScopeIndividual},
		"archived": {ID: "archived", OwnerID: "sam", Scope: domain.ScopeIndividual, Archived: true},
		"shared":   {ID: "shared", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared},
		"coowned":  {ID: "coowned", OwnerID: "sam", OwnershipShares: map[string]int{"sam": 60, "alex": 40}},
	}
	both := domain.Transaction{MemberIDs: []string{"sam", "alex"}}
	agreed := func(domain.Transaction) map[string]int64 { return map[string]int64{"alex": 70, "sam": 30} }
	for _, c := range []struct {
		name    string
		t       domain.Transaction
		line    counted.Line
		weights func(domain.Transaction) map[string]int64
		want    []Part
	}{
		{"nobody", domain.Transaction{AccountID: "shared"}, counted.Line{}, agreed, []Part{{Key: "", Weight: 1}}},
		{"co-owned unassigned", domain.Transaction{AccountID: "coowned"}, counted.Line{}, agreed, []Part{{Key: "", Weight: 1}}},
		{"solo account", domain.Transaction{AccountID: "solo"}, counted.Line{}, agreed, []Part{{Key: "sam", Weight: 1}}},
		{"archived solo account", domain.Transaction{AccountID: "archived"}, counted.Line{}, agreed, []Part{{Key: "sam", Weight: 1}}},
		{"explicit overrides solo", domain.Transaction{AccountID: "solo", MemberIDs: []string{"alex"}}, counted.Line{}, agreed, []Part{{Key: "alex", Weight: 1}}},
		{"equal", both, counted.Line{}, nil, []Part{{Key: "alex", Weight: 1}, {Key: "sam", Weight: 1}}},
		{"agreed", both, counted.Line{}, agreed, []Part{{Key: "alex", Weight: 70}, {Key: "sam", Weight: 30}}},
		{"nothing agreed", both, counted.Line{}, func(domain.Transaction) map[string]int64 { return nil }, []Part{{Key: "alex", Weight: 1}, {Key: "sam", Weight: 1}}},
		{"named on the line", both, counted.Line{Split: domain.CategorySplit{MemberID: "kim"}}, agreed, []Part{{Key: "kim", Weight: 1}}},
	} {
		if got := ByPerson(accts, c.weights)(c.t, c.line); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// TestRowsAddUp checks the rule of the package with random households: whatever the split, the rows
// come to the total, and shares and hundreds to the whole.
func TestRowsAddUp(t *testing.T) {
	random := rand.New(rand.NewSource(7))
	currencies := []string{"USD", "EUR", "CHF"}
	for round := range 400 {
		var all []domain.Transaction
		var links []domain.TxnLink
		for i := range 40 {
			amount := random.Int63n(100000) - 70000
			row := payment(fmt.Sprint(i), "2026-12-01", amount, fmt.Sprint("c", random.Intn(4)))
			row.Date = row.Date.AddDate(0, 0, random.Intn(25)-5)
			row.Amount.Currency = currencies[random.Intn(3)]
			row.Tags = []string{"a", "b", "c"}[:random.Intn(3)]
			row.MemberIDs = []string{"x", "y", "z"}[:random.Intn(4)]
			if random.Intn(3) == 0 {
				part := amount / 3
				row.Splits = []domain.CategorySplit{{CategoryID: "s1", Amount: money.New(part, row.Amount.Currency)}, {CategoryID: "s2", Amount: money.New(amount-part, row.Amount.Currency)}}
			}
			if i > 0 && amount > 0 && random.Intn(2) == 0 {
				links = append(links, domain.TxnLink{ID: row.ID, Kind: domain.TxnLinkRefundPair, TxnIDs: []string{fmt.Sprint(i - 1), row.ID}})
			}
			all = append(all, row)
		}
		b := book(t, Asked{}, links, all...)
		p := Month(on("2026-12-01"))
		flow := must[Flow](t)(b.Flow(p))
		for _, side := range []Side{Out, In} {
			total := flow.Out
			if side == In {
				total = flow.In
			}
			for name, by := range map[string]By{"category": own, "transaction": ByTransaction(), "tag": ByTag(), "person": ByPerson(nil, nil)} {
				rows := must[[]Row](t)(b.Rows(p, side, by))
				if !slices.Equal(Currencies(rows), total.NoRate) && len(total.NoRate) > 0 {
					t.Fatalf("round %d, %s: without a rate %v, want %v", round, name, Currencies(rows), total.NoRate)
				}
				sum := int64(0)
				for _, row := range rows {
					if row.NoRate == "" {
						sum += row.Amount.Amount
					}
				}
				if sum != total.Amount.Amount {
					t.Fatalf("round %d, %s: rows come to %d, total %d", round, name, sum, total.Amount.Amount)
				}
				checkShares(t, rows)
			}
		}
		checkHundred(t, b, p)
	}
}

// What nobody asked for is in no row, with an exchange rate or without, and Share is what the rows of
// an entry come to.
func TestOnlyWhatIsAskedForIsInARow(t *testing.T) {
	split := payment("split", "2026-12-03", -900, "")
	split.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: usd(-600)}, {CategoryID: "toys", Amount: usd(-300)}}
	francs := payment("francs", "2026-12-04", -701, "")
	francs.MemberIDs = []string{"alex", "sam"}
	francs.Amount.Currency = "CHF"
	francs.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: money.New(-501, "CHF")}, {CategoryID: "toys", Amount: money.New(-200, "CHF")}}
	b := book(t, Asked{}, nil, split, francs, payment("toys", "2026-12-05", -50, "toys"))
	food := func(t domain.Transaction, line counted.Line) []Part {
		return []Part{{Key: t.ID, Weight: 1, Out: line.CategoryID != "food"}}
	}
	rows := must[[]Row](t)(b.Rows(Month(on("2026-12-22")), Out, food))
	if want := []Row{{Key: "split", Amount: usd(600), Count: 1}, {NoRate: "CHF", Amount: money.New(501, "CHF"), Count: 1}}; !slices.Equal(rows, want) {
		t.Errorf("food: %+v", rows)
	}
	alex := func(t domain.Transaction, line counted.Line) []Part {
		parts := ByPerson(nil, nil)(t, line)
		for i, part := range parts {
			parts[i].Out = part.Key != "alex"
		}
		return parts
	}
	for i, want := range []struct {
		food, alex money.Money
		has        [2]bool
	}{
		{usd(600), money.Money{}, [2]bool{true, false}},
		{money.New(501, "CHF"), money.New(351, "CHF"), [2]bool{true, true}},
		{money.Money{}, money.Money{}, [2]bool{false, false}},
	} {
		entry := b.Entries(Month(on("2026-12-22")), Out)[i]
		for j, ask := range []struct {
			by   By
			want money.Money
		}{{food, want.food}, {alex, want.alex}} {
			if got, some, err := entry.Share(ask.by); err != nil || got != ask.want || some != want.has[j] {
				t.Errorf("%s: %v, %v, %v, want %v", entry.Transaction.ID, got, some, err, ask.want)
			}
		}
	}
}

func checkShares(t *testing.T, rows []Row) {
	t.Helper()
	shares := must[[]int64](t)(Shares(rows, 100))
	if shares == nil {
		return
	}
	if sum, err := money.SumMinor(shares...); err != nil || sum != 100 {
		t.Fatalf("shares come to %d, %v", sum, err)
	}
}

// checkHundred divides a hundred among what went out and what was kept.
func checkHundred(t *testing.T, b *Book, p Period) {
	t.Helper()
	flow := must[Flow](t)(b.Flow(p))
	if !flow.In.Amount.IsPositive() {
		return
	}
	parts := []int64{flow.Kept.Amount.Amount}
	for _, row := range must[[]Row](t)(b.Rows(p, Out, own)) {
		if row.NoRate == "" {
			parts = append(parts, row.Amount.Amount)
		}
	}
	shares := must[[]int64](t)(OutOf(10000, flow.In.Amount.Amount, parts))
	if sum, err := money.SumMinor(shares...); err != nil || sum != 10000 {
		t.Fatalf("a hundred comes to %d, %v: %v", sum, err, shares)
	}
}

func row(key string, amount int64) Row { return Row{Key: key, Amount: usd(amount), Count: 1} }

func TestOutOf(t *testing.T) {
	for _, c := range []struct {
		total       int64
		parts, want []int64
	}{
		{1000, []int64{500, 300, 200}, []int64{5000, 3000, 2000}},
		{600, []int64{800, -200}, []int64{13333, -3333}},
		{3, []int64{1, 1, 1}, []int64{3333, 3334, 3333}},
	} {
		if got := must[[]int64](t)(OutOf(10000, c.total, c.parts)); !slices.Equal(got, c.want) {
			t.Errorf("%v of %d: %v, want %v", c.parts, c.total, got, c.want)
		}
	}
	if _, err := OutOf(100, 0, []int64{1}); err == nil {
		t.Error("a part of nothing is not an error")
	}
	if _, err := OutOf(100, 1, []int64{math.MaxInt64, 1}); err == nil {
		t.Error("an amount too large is not an error")
	}
}

func TestChanges(t *testing.T) {
	now := []Row{row("food", 900), row("new", 50), row("same", 10)}
	before := []Row{row("gone", 700), row("food", 600), row("same", 10)}
	changes := must[[]Change](t)(Changes(now, before))
	if grew, ok := MostChanged(changes, false); !ok || grew.Key != "food" || grew.Change != usd(300) || grew.New {
		t.Errorf("grew %+v", grew)
	}
	if fell, ok := MostChanged(changes, true); !ok || fell.Key != "gone" || fell.Change != usd(-700) || fell.Amount != usd(0) {
		t.Errorf("fell %+v", fell)
	}
	if moved, ok := Moved(changes); !ok || moved.Key != "gone" {
		t.Errorf("moved %+v", moved)
	}
	if moved, ok := Moved([]Change{{Row: Row{Key: "yen", NoRate: "JPY"}, Change: usd(900)}, {Row: Row{Key: "same"}, Change: usd(0)}}); ok {
		t.Errorf("a row that cannot be compared, or did not change, moved: %+v", moved)
	}
	SortByChange(changes)
	var keys []string
	for _, change := range changes {
		keys = append(keys, change.Key)
		if change.New != (change.Key == "new") {
			t.Errorf("%s new: %v", change.Key, change.New)
		}
	}
	if !slices.Equal(keys, []string{"gone", "food", "new", "same"}) {
		t.Errorf("order %v", keys)
	}
	if _, ok := MostChanged(nil, false); ok {
		t.Error("nothing changed most")
	}
}

func TestACorrectedBalanceIsNotLeftOutBySomebody(t *testing.T) {
	correction := func(id, day string, amount money.Money) domain.Transaction {
		t := payment(id, day, 0, "")
		t.Amount, t.BalanceCheckpointAt, t.ExcludeFromReports = amount, on(day), true
		return t
	}
	marked := payment("marked", "2026-12-06", -900, "food")
	marked.ExcludeFromReports = true
	b := book(t, Asked{}, nil, marked, correction("up", "2026-12-05", usd(5000)), correction("down", "2026-12-07", usd(-12000)),
		correction("same", "2026-12-08", usd(0)), correction("franc", "2026-12-09", money.New(700, "CHF")),
		correction("before", "2026-11-30", usd(100)), correction("later", "2026-12-23", usd(100)))
	december := Month(on("2026-12-22"))
	scope := must[Scope](t)(b.Scope(december))
	want := Scope{LeftOut: 1, LeftOutSum: Sum{Amount: usd(900), Count: 1, Entries: 1}, Later: 1,
		Corrected: 3, CorrectedSum: Sum{Amount: usd(-7000), Count: 3, Entries: 3, NoRate: []string{"CHF"}}}
	if !reflect.DeepEqual(scope, want) {
		t.Errorf("scope %+v, want %+v", scope, want)
	}
	if flow := must[Flow](t)(b.Flow(december)); flow.Kept.Count != 0 || !flow.In.Amount.IsZero() || !flow.Out.Amount.IsZero() {
		t.Errorf("a correction counts: %+v", flow)
	}
}

func TestShares(t *testing.T) {
	franc := Row{NoRate: "CHF", Amount: money.New(9, "CHF")}
	if got := must[[]int64](t)(Shares([]Row{row("a", 2), row("b", 1), franc}, 100)); !slices.Equal(got, []int64{67, 33, 0}) {
		t.Errorf("shares %v", got)
	}
	for _, rows := range [][]Row{{row("a", 2), row("back", -1)}, {franc}, nil} {
		if got := must[[]int64](t)(Shares(rows, 100)); got != nil {
			t.Errorf("%v has shares %v", rows, got)
		}
	}
	if _, err := Shares([]Row{row("a", math.MaxInt64), row("b", 1)}, 100); err == nil {
		t.Error("an amount too large is not an error")
	}
}

func TestHabits(t *testing.T) {
	franc := payment("franc", "2026-12-04", 0, "food")
	franc.Amount = money.New(-700, "CHF")
	b := book(t, Asked{}, nil, payment("a", "2026-12-01", -100, ""), payment("b", "2026-12-01", -201, ""), payment("c", "2026-12-08", -1000, ""), payment("d", "2026-12-09", -300, ""), franc)
	got := must[Habits](t)(b.Habits(Month(on("2026-12-01")), on("2026-11-30")))
	if got.Free != 18 || got.Count != 4 || got.Average != usd(400) || got.Middle != usd(201) || got.Weekdays[time.Tuesday] != usd(1301) || !slices.Equal(got.NoRate, []string{"CHF"}) {
		t.Errorf("habits %+v", got)
	}
	if got := must[Habits](t)(b.Habits(Month(on("2026-12-01")), on("2026-12-08"))); got.Free < 0 {
		t.Errorf("%d free days", got.Free)
	}
	if none := must[Habits](t)(b.Habits(Month(on("2026-10-01")), on("2026-12-01"))); none.Free != 0 || none.Count != 0 || none.Middle != usd(0) {
		t.Errorf("before the records %+v", none)
	}
}

func TestAnAmountTooLargeIsAnError(t *testing.T) {
	b := book(t, Asked{}, nil, payment("a", "2026-12-01", -math.MaxInt64, "x"), payment("b", "2026-12-02", -math.MaxInt64, "x"))
	p := Month(on("2026-12-01"))
	if _, err := b.Flow(p); err == nil {
		t.Error("flow")
	}
	if _, err := b.Rows(p, Out, own); err == nil {
		t.Error("rows")
	}
	if _, err := b.Habits(p, p.From); err == nil {
		t.Error("habits")
	}
	if _, err := Changes([]Row{row("a", math.MaxInt64)}, []Row{row("a", -1)}); err == nil {
		t.Error("changes")
	}
	if _, _, err := Largest([]Row{row("a", 1), row("b", math.MaxInt64), row("c", 1)}, 1); err == nil {
		t.Error("the rest")
	}
}
