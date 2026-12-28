// SPDX-License-Identifier: MIT

package investments_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/attribution"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
)

const corrected = "Balance adjustment"

const one investments.Decimal = 100_000_000

func on(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

var today = on(2026, 3, 18)

func usd(amount int64) money.Money { return money.New(amount, "USD") }
func eur(amount int64) money.Money { return money.New(amount, "EUR") }

func ref[T any](v T) *T { return &v }

func price(units investments.Decimal, code string) *investments.Price {
	return &investments.Price{Units: units, Currency: code}
}

// empty is a household in dollars. A euro is two dollars, and yen have no rate.
func empty(t testing.TB) (*kerneltest.Fixture, investments.API) {
	f := kerneltest.New(t)
	setBase(t, f, "USD", map[string]float64{"EUR": 2})
	return f, investments.New(f.Kernel)
}

func setBase(t testing.TB, f *kerneltest.Fixture, base string, rates map[string]float64) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: base, FXRates: currency.Quotes(rates)})
	}}); err != nil {
		t.Fatal(err)
	}
}

func account(id string, kind domain.AccountType, opening money.Money, first time.Time) domain.Account {
	return domain.Account{
		ID: id, Name: "The " + id, OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: kind,
		Currency: opening.Currency, OpeningBalance: opening, BalanceAsOf: first,
	}
}

func entry(id, account string, day time.Time, amount money.Money) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: account, Date: day, Desc: id, Amount: amount, Source: domain.TxnSourceManual}
}

// move is a transfer between two accounts.
func move(id, from, to string, day time.Time, out, in money.Money) []domain.Transaction {
	sent, received := entry(id+"-out", from, day, out), entry(id+"-in", to, day, in)
	sent.TransferAccountID, received.TransferAccountID = to, from
	sent.TransferGroupID, received.TransferGroupID = id, id
	return []domain.Transaction{sent, received}
}

func holding(id, account string, shares float64, cost, cents int64) domain.Holding {
	return domain.Holding{
		ID: id, AccountID: account, Name: "Fund " + id, Ticker: "T" + id, Shares: shares, CostBasisMinor: cost,
		CurrentPriceMinorPerShare: cents, PriceAsOf: on(2026, 3, 1),
	}
}

func page(t testing.TB, api investments.API, view investments.View) investments.Page {
	t.Helper()
	out, err := api.Page(t.Context(), view)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// problems returns the fields and codes of a refused input.
func problems(t testing.TB, err error) []string {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		t.Fatalf("got %v, want problems", err)
	}
	var out []string
	for _, p := range invalid.Problems {
		out = append(out, p.Field+" "+p.Code[len("investments.problem."):])
	}
	return out
}

func refuses(t testing.TB, err error, want ...string) {
	t.Helper()
	if got := problems(t, err); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// invested has a brokerage account in dollars and a pension in euros that begins in August 2025.
func invested(t testing.TB) (*kerneltest.Fixture, investments.API) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		account("broker", domain.TypeInvestment, usd(100000), on(2025, 1, 10)),
		account("pension", domain.TypeRetirement, eur(50000), on(2025, 8, 1)),
		account("checking", domain.TypeChecking, usd(900000), on(2024, 1, 1)))
	stated := entry("stated", "broker", on(2026, 1, 5), usd(8000))
	stated.BalanceCheckpointAt = stated.Date
	old := entry("old-correction", "broker", on(2026, 2, 2), usd(-3000))
	old.Desc = corrected
	dividend := entry("dividend", "broker", on(2025, 9, 15), usd(1200))
	dividend.HoldingID = "a"
	kerneltest.Seed(t, f, kernel.Transactions, slices.Concat(
		move("before", "checking", "broker", on(2025, 2, 1), usd(-20000), usd(20000)),
		move("saved", "checking", "broker", on(2025, 6, 10), usd(-30000), usd(30000)),
		move("taken", "broker", "checking", on(2025, 11, 20), usd(-10000), usd(10000)),
		move("inside", "broker", "pension", on(2025, 12, 1), usd(-6000), eur(3000)),
		[]domain.Transaction{
			entry("employer", "broker", on(2025, 7, 1), usd(5000)), dividend, entry("fee", "broker", on(2025, 10, 1), usd(-500)),
			stated, old, entry("planned", "broker", on(2026, 3, 25), usd(99900)),
		})...)
	return f, api
}

// What was paid in is no gain, the parts add up to the cent, and what is left for prices is the step
// of Net worth over the same days (#626).
func TestResult(t *testing.T) {
	f, api := invested(t)
	got := page(t, api, investments.View{Months: 12, Adjustment: corrected})
	r := got.Result
	if r == nil {
		t.Fatal("no result")
	}
	want := investments.Result{
		Start: usd(120000), In: usd(135000), Out: usd(10000), Income: usd(1200), Prices: usd(5000), Fees: usd(500),
		Now: usd(250700), Earned: usd(5700), Days: 365, Yearly: true, Return: r.Return, Yours: r.Yours,
	}
	if !reflect.DeepEqual(*r, want) {
		t.Errorf("got  %+v\nwant %+v", *r, want)
	}
	if r.Return == nil || *r.Return <= 0 || r.Yours == nil || *r.Yours <= 0 {
		t.Errorf("returns %v and %v", r.Return, r.Yours)
	}
	if !got.From.Equal(on(2025, 3, 18)) || len(got.Points) != 14 || !got.Points[1].Day.Equal(on(2025, 3, 31)) {
		t.Errorf("from %v, %d points", got.From, len(got.Points))
	}
	if last := got.Points[13]; last.Worth != usd(250700) || last.PaidIn != usd(245000) || last.Gain != usd(5700) || !last.Day.Equal(today) {
		t.Errorf("last point %+v", last)
	}
	if got.Total.Amount != usd(250700) || got.Opening.Way != investments.NoHoldings || *got.Opening.LastYear != usd(5700) || got.Opening.Months != 12 {
		t.Errorf("total %v, opening %+v", got.Total, got.Opening)
	}
	accounts := slices.DeleteFunc(kerneltest.All(t, f, kernel.Accounts), func(a domain.Account) bool { return a.ID == "checking" })
	bridge, err := attribution.BuildBridge(attribution.Input{
		Accounts: accounts, Txns: kerneltest.All(t, f, kernel.Transactions), Rates: currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 2})},
		Since: on(2025, 3, 19), Until: on(2026, 3, 19), IsAdjustment: ledger.StatedBalances(corrected),
	})
	if err != nil || bridge.Leg(attribution.LegMarketMovement) != r.Prices.Amount {
		t.Errorf("net worth says %d, %v", bridge.Leg(attribution.LegMarketMovement), err)
	}
}

func TestWindows(t *testing.T) {
	_, api := invested(t)
	broker := page(t, api, investments.View{AccountID: "broker", Months: investments.AllTime, Adjustment: corrected})
	if !broker.From.Equal(on(2025, 1, 10)) || broker.Name != "The broker" || broker.Result.Start != usd(100000) || broker.Result.Out != usd(16000) {
		t.Errorf("%v %q %+v", broker.From, broker.Name, broker.Result)
	}
	month := page(t, api, investments.View{Months: 1})
	if !month.From.Equal(on(2026, 2, 18)) || len(month.Points) != 29 || month.Result.Yearly || month.Result.Days != 28 {
		t.Errorf("one month: from %v, %d points, %+v", month.From, len(month.Points), month.Result)
	}
	// The pension is younger than the window, so the window opens with its first record.
	young := page(t, api, investments.View{AccountID: "pension", Months: 24})
	if !young.From.Equal(on(2025, 8, 1)) || young.Result.Start != usd(100000) || young.Result.In != usd(6000) || young.Opening.Months != 8 {
		t.Errorf("a young account: from %v, %+v, %d months", young.From, young.Result, young.Opening.Months)
	}
	for view, want := range map[investments.View][]string{
		{Months: 7}: {"months view"},
		{AccountID: "broker", MemberID: "x", Months: 12}: {"view view"},
	} {
		_, err := api.Page(t.Context(), view)
		refuses(t, err, want...)
	}
	for _, view := range []investments.View{{AccountID: "checking"}, {AccountID: "none"}, {GroupID: "none"}, {MemberID: "nobody"}} {
		if _, err := api.Page(t.Context(), view); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%+v: %v", view, err)
		}
	}
}

func TestNothingToSay(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("checking", domain.TypeChecking, usd(5), today))
	if got := page(t, api, investments.View{}); !reflect.DeepEqual(got, investments.Page{Today: today, CanEdit: true, Empty: true}) {
		t.Errorf("%+v", got)
	}
	kerneltest.Seed(t, f, kernel.Accounts, account("broker", domain.TypeInvestment, usd(5000), today))
	f.Identity.Become(domain.RoleViewer)
	got := page(t, api, investments.View{Months: 12})
	if got.CanEdit || got.Result != nil || got.ResultMissing != nil || got.Points != nil || got.Opening.LastYear != nil || got.Opening.Way != investments.NoHoldings {
		t.Errorf("begun today: %+v", got)
	}
	// Yen have no rate, so nothing can be said about both together, and that is not hidden.
	kerneltest.Seed(t, f, kernel.Accounts, account("coins", domain.TypeCrypto, money.New(300, "JPY"), on(2026, 1, 1)))
	got = page(t, api, investments.View{Months: 12})
	if got.Result != nil || !slices.Equal(got.ResultMissing, []string{"JPY"}) || !slices.Equal(got.Total.Missing, []string{"JPY"}) || got.Total.Amount != usd(5000) {
		t.Errorf("without a rate: %+v", got)
	}
	if way := page(t, api, investments.View{AccountID: "coins"}).Opening.Way; way != investments.NoRates {
		t.Errorf("only yen: %s", way)
	}
	left := account("left", domain.TypeInvestment, usd(700), on(2026, 1, 1))
	left.ExcludeFromNetWorth = true
	kerneltest.Seed(t, f, kernel.Accounts, left)
	got = page(t, api, investments.View{AccountID: "left"})
	if got.Opening.Way != investments.NoneCounted || got.Result != nil || got.Accounts[0].Counted || !got.Total.Amount.IsZero() {
		t.Errorf("left out: %+v", got)
	}
}

// A balance that cannot be worked out is named and never counted as something else.
func TestBrokenBalance(t *testing.T) {
	f, api := empty(t)
	f.Broken("a transaction in another currency than its account", integrity.CheckCurrencyMismatch)
	kerneltest.Seed(t, f, kernel.Accounts, account("broker", domain.TypeInvestment, usd(5000), on(2026, 1, 1)))
	kerneltest.Seed(t, f, kernel.Transactions, entry("odd", "broker", on(2026, 2, 1), eur(5)))
	_, err := api.Page(t.Context(), investments.View{})
	refuses(t, err, "accounts balance")
	_, err = api.Prices(t.Context())
	refuses(t, err, "accounts balance")
}

func TestScopes(t *testing.T) {
	f, api := invested(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m2", Name: "Zed"}, domain.Member{ID: "m1", Name: "ada"}, domain.Member{ID: "m3", Name: "Bo"})
	mine := account("mine", domain.TypeCrypto, usd(1000), on(2026, 1, 1))
	mine.OwnerID = "m1"
	kerneltest.Seed(t, f, kernel.Accounts, mine)
	kerneltest.Seed(t, f, kernel.AccountGroups,
		domain.AccountGroup{ID: "g2", Name: "Later", Order: 2, AccountIDs: []string{"broker", "mine"}},
		domain.AccountGroup{ID: "g1", Name: "Spending", Order: 1, AccountIDs: []string{"checking"}})
	got := page(t, api, investments.View{GroupID: "g2"})
	want := investments.Scopes{
		Members:  []investments.Choice{{ID: "m1", Name: "ada"}, {ID: "m3", Name: "Bo"}, {ID: "m2", Name: "Zed"}, {ID: investments.Household}},
		Groups:   []investments.Choice{{ID: "g2", Name: "Later"}},
		Accounts: []investments.Choice{{ID: "broker", Name: "The broker"}, {ID: "mine", Name: "The mine"}, {ID: "pension", Name: "The pension"}},
	}
	if !reflect.DeepEqual(got.Scopes, want) || got.Name != "Later" || len(got.Accounts) != 2 {
		t.Errorf("%+v, %q, %d accounts", got.Scopes, got.Name, len(got.Accounts))
	}
	if ada := page(t, api, investments.View{MemberID: "m1"}); ada.Name != "ada" || len(ada.Accounts) != 1 || ada.Accounts[0].ID != "mine" {
		t.Errorf("of one member: %+v", ada.Accounts)
	}
	if ours := page(t, api, investments.View{MemberID: investments.Household}); ours.Name != "" || len(ours.Accounts) != 2 {
		t.Errorf("of the household: %+v", ours.Accounts)
	}
}

func TestAnAccountInPartsIsInTheViewOfEverybodyWithAPart(t *testing.T) {
	f, api := invested(t)
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "m1", Name: "Ada"}, domain.Member{ID: "m2", Name: "Bo"}, domain.Member{ID: "m3", Name: "Cy"})
	parts := account("parts", domain.TypeInvestment, usd(1000), on(2026, 1, 1))
	parts.OwnerID, parts.OwnershipShares = "m1", map[string]int{"m1": 60, "m2": 40}
	kerneltest.Seed(t, f, kernel.Accounts, parts)
	for member, want := range map[string]int{"m1": 1, "m2": 1, "m3": 0, investments.Household: 3} {
		got := page(t, api, investments.View{MemberID: member})
		if len(got.Accounts) != want {
			t.Errorf("in the view of %s there are %d accounts, want %d", member, len(got.Accounts), want)
		}
		if none := got.Opening.Way == investments.NoneOwned; none != (want == 0) {
			t.Errorf("in the view of %s the page says %s", member, got.Opening.Way)
		}
		if n := len(got.Scopes.Members); n != 4 {
			t.Errorf("%d members to choose from, want all three and the household: %+v", n, got.Scopes.Members)
		}
	}
}

// held has holdings of every sort. The euro ones say what they are in.
func held(t testing.TB) (*kerneltest.Fixture, investments.API) {
	f, api := invested(t)
	a := holding("a", "broker", 10, 80000, 10000) // $1,000, up $200
	a.AssetClass, a.Sector, a.ExpenseRatioBps = "Stocks", "Tech", 3
	b := holding("b", "broker", 4, 30000, 5000) // $200, down $100
	b.AssetClass, b.Sector = "Fixed income", " tech "
	c := holding("c", "broker", 1, 0, 0)          // no price, no cost
	d := holding("d", "pension", 10, 20000, 2500) // EUR 250, up EUR 50
	d.Currency, d.AssetClass, d.Ticker = "EUR", "stocks", "Ta"
	e := holding("e", "pension", 2, 0, 1000) // EUR 20, no cost, an old price
	e.Currency, e.PriceAsOf = "EUR", on(2026, 2, 15)
	kerneltest.Seed(t, f, kernel.Holdings, a, b, c, d, e)
	return f, api
}

func ids(rows []investments.Row) []string {
	var out []string
	for _, row := range rows {
		out = append(out, row.ID)
	}
	return out
}

func TestWhatIsHeld(t *testing.T) {
	_, api := held(t)
	got := page(t, api, investments.View{Months: 12, Adjustment: corrected})
	o := got.Opening
	if o.Way != investments.Up || o.Gain.Amount != usd(20000) || o.Unknown != 2 || o.Prices != 5 || o.OldPrices != 2 || o.Worth.Amount != usd(250700) {
		t.Errorf("opening %+v", o)
	}
	if order := ids(got.ByGain); !slices.Equal(order, []string{"a", "d", "b", "c", "e"}) {
		t.Errorf("by gain: %v", order)
	}
	broker, pension := got.Accounts[0], got.Accounts[1]
	if broker.ID != "broker" || broker.Balance != usd(144700) || *broker.Cash != usd(24700) || broker.InBase != nil || !slices.Equal(ids(broker.Rows), []string{"a", "b", "c"}) {
		t.Errorf("broker %+v", broker)
	}
	if pension.Balance != eur(53000) || *pension.InBase != usd(106000) || *pension.Cash != eur(26000) {
		t.Errorf("pension %+v", pension)
	}
	first, second := broker.Rows[0], broker.Rows[1]
	if *first.Value != usd(100000) || *first.Cost != usd(80000) || *first.Gain != usd(20000) || *first.Percent != 25 || first.Old {
		t.Errorf("%+v", first)
	}
	if *second.Gain != usd(-10000) || *second.Percent != 33 {
		t.Errorf("%+v", second)
	}
	if third := broker.Rows[2]; third.Value != nil || third.Cost != nil || third.Gain != nil || third.Price != nil || third.Old || !third.Priced.IsZero() {
		t.Errorf("nothing is known about it, and that is not zero: %+v", third)
	}
	if fees := got.Fees; fees.Unknown != 4 || fees.Yearly.Amount != usd(30) || len(fees.Rows) != 1 || fees.Rows[0].Percent != 3_000_000 {
		t.Errorf("fees %+v", fees)
	}
	// $500, $200, $40, and one without a price.
	without := []string{}
	for _, fee := range got.Fees.Missing {
		without = append(without, fee.HoldingID)
	}
	if !slices.Equal(without, []string{"d", "b", "e", "c"}) {
		t.Errorf("without a fee: %v", without)
	}
}

func TestMix(t *testing.T) {
	f, api := held(t)
	got := page(t, api, investments.View{Months: 12}).Mix
	if len(got.By) != 2 || got.By[1].Kind != investments.SplitIndustry || got.HasTargets || len(got.Targets) != 8 {
		t.Fatalf("%+v", got)
	}
	type part struct {
		kind    investments.PartKind
		id      string
		value   int64
		percent int64
	}
	parts := func(split investments.Split) (out []part) {
		for _, p := range split.Parts {
			out = append(out, part{p.Kind, p.ID, p.Value.Amount.Amount, p.Percent})
		}
		return out
	}
	// $1,000 and EUR 250 in stocks, $200 in bonds, EUR 20 not sorted, $247 and EUR 260 not invested.
	if want := []part{{"named", "stocks", 150000, 60}, {"named", "bonds", 20000, 8}, {"unnamed", "", 4000, 2}, {"uninvested", "", 76700, 30}}; !slices.Equal(parts(got.By[0]), want) {
		t.Errorf("by class: %v", parts(got.By[0]))
	}
	if want := []part{{"named", "Tech", 120000, 48}, {"unnamed", "", 54000, 21}, {"uninvested", "", 76700, 31}}; !slices.Equal(parts(got.By[1]), want) {
		t.Errorf("by industry: %v", parts(got.By[1]))
	}
	if _, err := api.SetTargets(t.Context(), []investments.Target{{Class: investments.Stocks, Percent: ref(7050)}, {Class: investments.Crypto, Percent: ref(2950)}, {Class: investments.Bonds}}); err != nil {
		t.Fatal(err)
	}
	got = page(t, api, investments.View{Months: 12}).Mix
	byID := map[string]investments.Part{}
	for _, p := range got.By[0].Parts {
		byID[string(p.Kind)+p.ID] = p
	}
	stocks, crypto := byID["namedstocks"], byID["namedcrypto"]
	if !got.HasTargets || *got.Targets[0].Percent != 7050 || *stocks.Move != usd(150000-176744) || *stocks.Off != -11 {
		t.Errorf("stocks: %+v, %v, %v", stocks, stocks.Move, stocks.Off)
	}
	if crypto.Percent != 0 || *crypto.Move != usd(-73956) || *crypto.Off != -30 {
		t.Errorf("a class nothing is in: %+v, %v, %v", crypto, crypto.Move, crypto.Off)
	}
	if byID["namedbonds"].Move != nil || byID["uninvested"].Off != nil || got.By[1].Parts[0].Off != nil {
		t.Error("a part without a target has a distance from it")
	}
	if _, err := api.SetTargets(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if page(t, api, investments.View{}).Mix.HasTargets {
		t.Error("the targets are still there")
	}
	for _, c := range []struct {
		targets []investments.Target
		want    []string
	}{
		{[]investments.Target{{Class: investments.Stocks, Percent: ref(9000)}}, []string{"targets targets"}},
		{[]investments.Target{{Class: investments.Stocks, Percent: ref(-1)}, {Class: investments.Cash, Percent: ref(10001)}}, []string{"targets negative", "targets range"}},
		{[]investments.Target{{Class: "socks"}, {Class: investments.Cash}, {Class: investments.Cash}}, []string{"targets range", "targets range"}},
	} {
		_, err := api.SetTargets(t.Context(), c.targets)
		refuses(t, err, c.want...)
	}
	// Targets of older versions have words of their own. Damaged ones do not keep anybody off the page.
	set := func(raw string) investments.Mix {
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.targets", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			return kernel.SetValue(tx, kernel.SettingValues, "cashflux:rebalance-targets", raw)
		}}); err != nil {
			t.Fatal(err)
		}
		return page(t, api, investments.View{}).Mix
	}
	if old := set(`[{"AssetClass":"US stocks","Pct":33.3},{"AssetClass":"Equity","Pct":33.3},{"AssetClass":"Real Estate","Pct":33.4}]`); *old.Targets[0].Percent != 6660 || *old.Targets[3].Percent != 3340 {
		t.Errorf("older targets: %+v", old.Targets)
	}
	for _, raw := range []string{"{", `[{"AssetClass":"","Pct":1}]`, `[{"AssetClass":"cash","Pct":-1}]`, `[{"AssetClass":"cash","Pct":0}]`} {
		if set(raw).HasTargets {
			t.Errorf("%s has targets", raw)
		}
	}
}

// Options are no part of the class they are on, and have no target.
func TestOptionsAreAPartOfTheirOwn(t *testing.T) {
	f, api := held(t)
	call := holding("call", "broker", 1, 5000, 10000)
	call.AssetClass, call.SecurityType, call.Expires = "Stocks", domain.SecurityOption, on(2027, 1, 15)
	kerneltest.Seed(t, f, kernel.Holdings, call)
	if _, err := api.SetTargets(t.Context(), []investments.Target{{Class: investments.Stocks, Percent: ref(10000)}}); err != nil {
		t.Fatal(err)
	}
	sum, found := int64(0), 0
	for _, part := range page(t, api, investments.View{}).Mix.By[0].Parts {
		sum += part.Percent
		switch {
		case part.Kind != investments.Named:
		case part.ID == investments.OptionsPart:
			found++
			if part.Value.Amount != usd(10000) || part.Off != nil || part.Move != nil {
				t.Errorf("options: %+v", part)
			}
		case part.ID == string(investments.Stocks):
			found++
			if part.Value.Amount != usd(150000) || part.Move == nil {
				t.Errorf("stocks: %+v", part)
			}
		}
	}
	if found != 2 || sum != 100 || slices.Contains(investments.Classes(), investments.Class(investments.OptionsPart)) {
		t.Errorf("%d parts, and all are %d%%", found, sum)
	}
}

// Holdings that are worth more than the balance are named. They count with their own worth in the mix,
// while the total stays the sum of the balances.
func TestBehind(t *testing.T) {
	f, api := empty(t)
	for i, id := range []string{"p", "q", "r", "s"} {
		kerneltest.Seed(t, f, kernel.Accounts, account(id, domain.TypeInvestment, usd(1000), on(2026, 1, 1)))
		kerneltest.Seed(t, f, kernel.Holdings, holding(id, id, 1, 500, 2000+int64(i)))
	}
	kerneltest.Seed(t, f, kernel.Accounts, account("yen", domain.TypeInvestment, money.New(10, "JPY"), on(2026, 1, 1)))
	coin := holding("y", "yen", 1, 5, 900)
	coin.Currency = "JPY"
	kerneltest.Seed(t, f, kernel.Holdings, coin)
	got := page(t, api, investments.View{})
	if len(got.Behind) != 3 || got.Behind[0].AccountID != "s" || got.Behind[0].Holdings != usd(2003) || got.Behind[0].Balance != usd(1000) {
		t.Errorf("%+v", got.Behind)
	}
	if got.Total.Amount != usd(4000) || got.Accounts[0].Cash != nil || got.Accounts[4].ID != "yen" {
		t.Errorf("total %v, %+v", got.Total, got.Accounts)
	}
	part := got.Mix.By[0].Parts[0]
	if part.Value.Amount != usd(8006) || part.Percent != 100 || !slices.Equal(part.Value.Missing, []string{"JPY"}) {
		t.Errorf("mix %+v", part)
	}
	all, err := api.Prices(t.Context())
	if err != nil || len(all.Behind) != 5 || all.Behind[4].AccountID != "yen" || !all.CanEdit {
		t.Errorf("%+v, %v", all.Behind, err)
	}
	if got.Opening.Way != investments.Up || !slices.Equal(got.Opening.Gain.Missing, []string{"JPY"}) {
		t.Errorf("%+v", got.Opening)
	}
}

func TestWays(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("broker", domain.TypeInvestment, usd(100000), on(2026, 1, 1)))
	for _, c := range []struct {
		cost, cents int64
		want        investments.Way
		gain        int64
	}{{0, 500, investments.NoCost, 0}, {500, 500, investments.Same, 0}, {700, 500, investments.Down, 200}, {100, 500, investments.Up, 400}} {
		kerneltest.Seed(t, f, kernel.Holdings, holding("a", "broker", 1, c.cost, c.cents))
		if o := page(t, api, investments.View{}).Opening; o.Way != c.want || o.Gain.Amount != usd(c.gain) {
			t.Errorf("%+v: %+v", c, o)
		}
	}
}

func TestIndex(t *testing.T) {
	_, api := invested(t)
	if got := page(t, api, investments.View{Months: 12}); got.Index != nil || got.IndexName != "" {
		t.Errorf("%+v", got.Index)
	}
	index := investments.Index{Name: " World ", Table: "day,value\n2025-03-14,100\n2025-06-10,120\nnonsense\n2025-08-01,120\n2025-12-01,150\n2026-03-13,150"}
	preview, err := api.ReadIndex(t.Context(), index)
	if err != nil || preview != (investments.IndexPreview{Days: 5, From: on(2025, 3, 14), To: on(2026, 3, 13), Unread: 1}) {
		t.Errorf("%+v, %v", preview, err)
	}
	if _, err := api.SetIndex(t.Context(), index); err != nil {
		t.Fatal(err)
	}
	broker := investments.View{AccountID: "broker", Months: 12, Adjustment: corrected}
	got := page(t, api, broker)
	c := got.Index
	// $1,200 at 100, $300 at 120, $50 at 120, less $100 at 120 and $60 at 150.
	if c == nil || got.IndexName != "World" || !c.Until.Equal(today) || c.Worth != usd(180000+37500+6250-12500-6000) || c.Gap != usd(205250-144700) {
		t.Fatalf("%+v", c)
	}
	if last := c.Points[len(c.Points)-1]; len(c.Points) != 14 || last.Worth != usd(144700) || last.PaidIn != c.Worth || last.Gain != usd(144700-205250) || c.Points[0].Gain != usd(0) || c.Ended {
		t.Errorf("%d points, last %+v", len(c.Points), last)
	}
	// An index that ends early ends the comparison.
	index.Table = "2025-03-14;100\n2025-12-01;150"
	if _, err := api.SetIndex(t.Context(), index); err != nil {
		t.Fatal(err)
	}
	if c = page(t, api, broker).Index; !c.Ended || !c.Until.Equal(on(2025, 12, 1)) || !c.Points[len(c.Points)-1].Day.Equal(c.Until) || len(c.Points) != 11 {
		t.Errorf("%+v", c)
	}
	// One that begins after the window says nothing about it.
	if c = page(t, api, investments.View{AccountID: "broker", Months: investments.AllTime}).Index; c != nil {
		t.Errorf("%+v", c)
	}
	if _, err := api.RemoveIndex(t.Context()); err != nil {
		t.Fatal(err)
	}
	if page(t, api, broker).IndexName != "" {
		t.Error("the index is still there")
	}
	_, err = api.SetIndex(t.Context(), investments.Index{Table: "2025-03-14;100"})
	refuses(t, err, "name missing", "table index")
	_, err = api.SetIndex(t.Context(), investments.Index{Name: "Future", Table: "2025-03-14;100\n2099-01-01;150"})
	refuses(t, err, "table future")
	if preview, err = api.ReadIndex(t.Context(), investments.Index{}); err != nil || preview != (investments.IndexPreview{}) {
		t.Errorf("nothing typed yet: %+v, %v", preview, err)
	}
}

func TestCashSurfacesUnratedAndUnpricedHoldings(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("broker", domain.TypeInvestment, usd(100000), on(2026, 1, 1)))
	rated := holding("a", "broker", 1, 500, 10000)
	unrated := holding("u", "broker", 1, 500, 20000)
	unrated.Currency = "JPY"
	unpriced := domain.Holding{ID: "p", AccountID: "broker", Name: "Unpriced", Shares: 1}
	kerneltest.Seed(t, f, kernel.Holdings, rated, unrated, unpriced)

	got := page(t, api, investments.View{})
	if len(got.Accounts) != 1 {
		t.Fatalf("accounts = %+v", got.Accounts)
	}
	acc := got.Accounts[0]
	if acc.Cash == nil || !slices.Equal(acc.CashMissing, []string{"JPY"}) || acc.CashNoValue != 1 {
		t.Errorf("cash = %v, CashMissing=%v, CashNoValue=%d; want non-nil, [JPY], 1", acc.Cash, acc.CashMissing, acc.CashNoValue)
	}
	if len(got.Mix.By) == 0 {
		t.Fatalf("expected Mix.By to be populated")
	}
	var uninvested investments.Part
	for _, p := range got.Mix.By[0].Parts {
		if p.Kind == investments.Uninvested {
			uninvested = p
		}
	}
	if !slices.Equal(uninvested.Value.Missing, []string{"JPY"}) {
		t.Errorf("uninvested.Value.Missing = %v, want [JPY]", uninvested.Value.Missing)
	}
}

func TestInvestmentGainsLossesAndFeesClassification(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("broker", domain.TypeInvestment, usd(100000), on(2025, 1, 1)))
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "gains", Name: "Investing gains", Kind: domain.KindIncome},
		domain.Category{ID: "losses", Name: "Investing losses", Kind: domain.KindExpense},
		domain.Category{ID: "fees", Name: "Brokerage fees", Kind: domain.KindExpense},
	)
	gain := entry("gain", "broker", on(2025, 6, 1), usd(25000))
	gain.CategoryID = "gains"
	loss := entry("loss", "broker", on(2025, 7, 1), usd(-10000))
	loss.CategoryID = "losses"
	catFee := entry("cat-fee", "broker", on(2025, 8, 1), usd(-2000))
	catFee.CategoryID = "fees"
	uncatFee := entry("uncat-fee", "broker", on(2025, 9, 1), usd(-500))
	contrib := entry("contrib", "broker", on(2025, 10, 1), usd(15000))
	div := entry("div", "broker", on(2025, 11, 1), usd(3000))
	div.HoldingID = "h1"
	kerneltest.Seed(t, f, kernel.Transactions, gain, loss, catFee, uncatFee, contrib, div)

	r := page(t, api, investments.View{Months: 12}).Result
	if r == nil {
		t.Fatal("no result")
	}
	if r.In != usd(15000) {
		t.Errorf("In = %v, want %v (gains must not count as Paid in)", r.In, usd(15000))
	}
	if r.Out != usd(0) {
		t.Errorf("Out = %v, want %v", r.Out, usd(0))
	}
	if r.Income != usd(3000) {
		t.Errorf("Income = %v, want %v", r.Income, usd(3000))
	}
	if r.Prices != usd(15000) {
		t.Errorf("Prices = %v, want %v (gains 250 - losses 100)", r.Prices, usd(15000))
	}
	if r.Fees != usd(2500) {
		t.Errorf("Fees = %v, want %v (catFee 20 + uncatFee 5)", r.Fees, usd(2500))
	}
	// Exact accounting identity: Start + In - Out + Income + Prices - Fees == Now.
	lhs := r.Start.Amount + r.In.Amount - r.Out.Amount + r.Income.Amount + r.Prices.Amount - r.Fees.Amount
	if lhs != r.Now.Amount {
		t.Errorf("identity failed: %d != Now %d", lhs, r.Now.Amount)
	}
}

// TestSalaryAndShoppingOnInvestmentAccount ensures ordinary income and spending booked directly in
// an investment account count as paid in/out, not as market gains/losses or fees (R2-S3-N1).
func TestSalaryAndShoppingOnInvestmentAccount(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Accounts, account("broker", domain.TypeInvestment, usd(100000), on(2025, 1, 1)))
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
		domain.Category{ID: "shopping", Name: "Shopping", Kind: domain.KindExpense},
		domain.Category{ID: "inv-gains", Name: "Investing gains", Kind: domain.KindIncome},
		domain.Category{ID: "inv-losses", Name: "Investing losses", Kind: domain.KindExpense},
		domain.Category{ID: "fees", Name: "Account fees", Kind: domain.KindExpense},
	)
	salary := entry("sal", "broker", on(2025, 6, 1), usd(50000))
	salary.CategoryID = "salary"
	shopping := entry("shop", "broker", on(2025, 7, 1), usd(-20000))
	shopping.CategoryID = "shopping"
	gain := entry("gain", "broker", on(2025, 8, 1), usd(12000))
	gain.CategoryID = "inv-gains"
	loss := entry("loss", "broker", on(2025, 9, 1), usd(-4000))
	loss.CategoryID = "inv-losses"
	fee := entry("fee", "broker", on(2025, 10, 1), usd(-1500))
	fee.CategoryID = "fees"
	kerneltest.Seed(t, f, kernel.Transactions, salary, shopping, gain, loss, fee)

	r := page(t, api, investments.View{Months: 12}).Result
	if r == nil {
		t.Fatal("no result")
	}
	if r.In != usd(50000) {
		t.Errorf("In = %v, want %v (Salary must count as Paid in)", r.In, usd(50000))
	}
	if r.Out != usd(20000) {
		t.Errorf("Out = %v, want %v (Shopping must count as Taken out)", r.Out, usd(20000))
	}
	if r.Prices != usd(8000) {
		t.Errorf("Prices = %v, want %v (Investing gains 120 - Investing losses 40)", r.Prices, usd(8000))
	}
	if r.Fees != usd(1500) {
		t.Errorf("Fees = %v, want %v", r.Fees, usd(1500))
	}
	lhs := r.Start.Amount + r.In.Amount - r.Out.Amount + r.Income.Amount + r.Prices.Amount - r.Fees.Amount
	if lhs != r.Now.Amount {
		t.Errorf("identity failed: %d != Now %d", lhs, r.Now.Amount)
	}
}

// TestIndexDuplicateDateProblem verifies duplicate dates return ProblemIndexDuplicate (R2-S3-N5).
func TestIndexDuplicateDateProblem(t *testing.T) {
	_, api := invested(t)
	_, err := api.ReadIndex(t.Context(), investments.Index{
		Name:  "Dup",
		Table: "2026-01-01,100\n2026-01-01,101",
	})
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) != 1 || invalid.Problems[0].Code != investments.ProblemIndexDuplicate {
		t.Fatalf("got %v, want %s", err, investments.ProblemIndexDuplicate)
	}
}

func TestArchivedAccountSalesStayInHouseholdMemberAndGroupViews(t *testing.T) {
	f, api := empty(t)
	kerneltest.Seed(t, f, kernel.Members,
		domain.Member{ID: "m-alice", Name: "Alice"},
		domain.Member{ID: "m-bob", Name: "Bob"},
	)
	active := account("active", domain.TypeInvestment, usd(5000_00), on(2025, 1, 1))
	active.OwnerID = "m-alice"
	oldAlice := account("old-alice", domain.TypeInvestment, usd(2000_00), on(2025, 1, 1))
	oldAlice.OwnerID = "m-alice"
	oldAlice.Archived = true
	oldBob := account("old-bob", domain.TypeInvestment, usd(3000_00), on(2025, 1, 1))
	oldBob.OwnerID = "m-bob"
	oldBob.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, active, oldAlice, oldBob)
	kerneltest.Seed(t, f, kernel.AccountGroups, domain.AccountGroup{
		ID: "g-alice", Name: "Alice Group", AccountIDs: []string{"active", "old-alice"},
	})
	kerneltest.Seed(t, f, kernel.RealizedSales,
		domain.RealizedSale{ID: "s-alice", AccountID: "old-alice", Name: "Apple", Date: on(2026, 2, 10), Shares: 10, ProceedsMinor: 1500_00, BasisMinor: 1000_00, GainMinor: 500_00, LongTermGainMinor: 500_00, SaleDetails: domain.SaleDetails{Currency: "USD"}},
		domain.RealizedSale{ID: "s-bob", AccountID: "old-bob", Name: "Bond", Date: on(2026, 2, 12), Shares: 5, ProceedsMinor: 700_00, BasisMinor: 500_00, GainMinor: 200_00, LongTermGainMinor: 200_00, SaleDetails: domain.SaleDetails{Currency: "USD"}},
	)

	// Unfiltered view holds sales of all archived accounts while Total/Accounts leave archived out.
	all := page(t, api, investments.View{})
	if all.Total.Amount != usd(5000_00) || len(all.Accounts) != 1 {
		t.Fatalf("unfiltered owned now = total %v, accounts %d, want $5000 / 1", all.Total.Amount, len(all.Accounts))
	}
	if len(all.Sales) != 1 || all.Sales[0].Gain.Amount != usd(700_00) || len(all.Sales[0].Rows) != 2 {
		t.Fatalf("unfiltered sales = %+v, want 2 sales totaling $700.00", all.Sales)
	}

	// Member view includes that member's archived sales (and excludes other members').
	bob := page(t, api, investments.View{MemberID: "m-bob"})
	if len(bob.Accounts) != 0 || len(bob.Sales) != 1 || bob.Sales[0].Gain.Amount != usd(200_00) {
		t.Fatalf("bob view = accounts %d, sales %+v, want 0 accounts and $200.00 gain", len(bob.Accounts), bob.Sales)
	}

	// Group view includes archived accounts in that group.
	grp := page(t, api, investments.View{GroupID: "g-alice"})
	if len(grp.Accounts) != 1 || len(grp.Sales) != 1 || grp.Sales[0].Gain.Amount != usd(500_00) {
		t.Fatalf("group view = accounts %d, sales %+v, want 1 account and $500.00 gain", len(grp.Accounts), grp.Sales)
	}

	// Choosing a single active account shows only that account's sales.
	one := page(t, api, investments.View{AccountID: "active"})
	if len(one.Sales) != 0 {
		t.Fatalf("single account view sales = %+v, want empty", one.Sales)
	}

	// Even when every investment account is archived, past sales keep the page non-empty.
	active.Archived = true
	kerneltest.Seed(t, f, kernel.Accounts, active)
	onlyArchived := page(t, api, investments.View{})
	if onlyArchived.Empty || len(onlyArchived.Accounts) != 0 || len(onlyArchived.Sales) != 1 || onlyArchived.Sales[0].Gain.Amount != usd(700_00) {
		t.Fatalf("all-archived view = empty:%v accounts:%d sales:%+v", onlyArchived.Empty, len(onlyArchived.Accounts), onlyArchived.Sales)
	}
}
