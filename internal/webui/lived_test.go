// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"fmt"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/routines"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"html"
	"io"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// atNoon is the household of the check on Wednesday, March 18, 2026.
func atNoon(t *testing.T) *lived {
	return newLived(t, livedBooks(), dayOf(2026, 3, 18).Add(12*time.Hour))
}

func (c *lived) says(t *testing.T, address string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(oneLine(c.saysNow(t, address, "en")), " | ", " ")), " ")
}

func mustSay(t *testing.T, where, text, want string) {
	t.Helper()
	if !strings.Contains(text, want) {
		t.Errorf("%s does not say %q", where, want)
	}
}

func mustNotSay(t *testing.T, where, text, wrong string) {
	t.Helper()
	if i := strings.Index(text, wrong); i >= 0 {
		t.Errorf("%s says %q", where, text[max(0, i-60):min(len(text), i+len(wrong)+60)])
	}
}

// start lets the app do its own work, with a timer that the test turns.
func (c *lived) start() *handTimer {
	timer := &handTimer{}
	c.own = routines.New(routines.Options{Saving: neverSaves{}, After: timer.after, NewDay: c.commits.NewDay,
		Translate: kerneltext.Say})
	c.own.Start(c.host)
	for range 5 {
		timer.turn()
	}
	return timer
}

// lived is a whole app on the household of the check.
type lived struct {
	own     *routines.Routines
	tb      testing.TB
	state   *appstate.App
	host    *apphost.Host
	device  *device.Device
	ai      device.AIService // nil is a device without one
	commits *design.Commits
	now     time.Time
}

func dayOf(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
func usd(minor int64) money.Money                { return money.New(minor, "USD") }

func livedRate(s string) money.Rate {
	r, err := money.ParseRate(s)
	if err != nil {
		panic(err)
	}
	return r
}

// livedBooks is a household in which no two figures are the same: two people, dollars, yen, euros and francs
// (without a rate), refunds, split payments, overdrawn accounts, and something dated ahead.
func livedBooks() store.Dataset {
	g := domain.GroupOwnerID
	apr := func(v float64) *float64 { return &v }
	since := dayOf(2026, 3, 10)
	acct := func(id, name, owner string, class domain.AccountClass, kind domain.AccountType, cur string, open int64) domain.Account {
		scope := domain.ScopeIndividual
		if owner == g {
			scope = domain.ScopeShared
		}
		return domain.Account{ID: id, Name: name, OwnerID: owner, Scope: scope, Class: class, Type: kind, Currency: cur, OpeningBalance: money.New(open, cur), BalanceAsOf: since}
	}
	asset, debt := domain.ClassAsset, domain.ClassLiability
	visa := acct("visa", "Ana Visa", "ana", debt, domain.TypeCreditCard, "USD", -61244)
	visa.CreditLimit, visa.InterestRateAPR, visa.MinPayment, visa.DueDayOfMonth, visa.StatementDay = usd(500000), apr(21.99), usd(3500), 25, 3
	mc := acct("mc", "Ben Mastercard", "ben", debt, domain.TypeCreditCard, "USD", -159317)
	mc.CreditLimit, mc.InterestRateAPR, mc.MinPayment, mc.DueDayOfMonth, mc.StatementDay = usd(150000), apr(27.49), usd(4700), 21, 1
	car := acct("car", "Car Loan", g, debt, domain.TypeLoan, "USD", -1432119)
	car.InterestRateAPR, car.MinPayment, car.DueDayOfMonth = apr(6.9), usd(31245), 22
	sav := acct("sav", "Rainy Savings", g, asset, domain.TypeSavings, "USD", 987106)
	sav.APY = 4.1
	arch := acct("arch", "Old Checking", "ana", asset, domain.TypeChecking, "USD", 7777)
	arch.Archived = true
	chk := acct("chk", "Ana Checking", "ana", asset, domain.TypeChecking, "USD", 413729)
	chk.BalanceAsOf = dayOf(2026, 1, 5)
	accounts := []domain.Account{
		chk,
		acct("joint", "Joint Checking", g, asset, domain.TypeChecking, "USD", 621843),
		sav,
		acct("over", "Ben Debit", "ben", asset, domain.TypeChecking, "USD", 2119),
		acct("jpy", "Tokyo Cash", "ben", asset, domain.TypeSavings, "JPY", 345678),
		acct("chf", "Swiss Account", "ana", asset, domain.TypeChecking, "CHF", 123456),
		acct("eur", "Berlin Account", g, asset, domain.TypeChecking, "EUR", 234567),
		visa, mc, car,
		acct("brk", "Brokerage", "ana", asset, domain.TypeInvestment, "USD", 53318),
		acct("roth", "Roth", "ben", asset, domain.TypeRetirement, "USD", 0),
		acct("house", "House", g, asset, domain.TypeProperty, "USD", 21230000),
		arch,
	}
	cat := func(id, name string, kind domain.CategoryKind, parent string) domain.Category {
		return domain.Category{ID: id, Name: name, Kind: kind, ParentID: parent}
	}
	exp, inc := domain.KindExpense, domain.KindIncome
	cats := []domain.Category{
		cat("pay", "Salary", inc, ""), cat("side", "Side work", inc, ""), cat("interest", "Interest earned", inc, ""),
		cat("food", "Food", exp, ""), cat("groc", "Groceries", exp, "food"), cat("dine", "Dining", exp, "food"),
		cat("rent", "Rent", exp, ""), cat("util", "Utilities", exp, ""), cat("fun", "Fun", exp, ""),
		cat("shop", "Shopping", exp, ""), cat("travel", "Travel", exp, ""), cat("med", "Medical", exp, ""), cat("carcat", "Car", exp, ""),
	}
	cats[11].Deductible = true
	var txns []domain.Transaction
	add := func(id, account, category, payee string, day time.Time, minor int64, change ...func(*domain.Transaction)) {
		cur := "USD"
		for _, a := range accounts {
			if a.ID == account {
				cur = a.Currency
			}
		}
		t := domain.Transaction{ID: id, AccountID: account, CategoryID: category, Payee: payee, Desc: payee, Date: day, Amount: money.New(minor, cur), Source: domain.TxnSourceManual, Reviewed: true, Cleared: day.Before(dayOf(2026, 3, 1))}
		for _, c := range change {
			c(&t)
		}
		txns = append(txns, t)
	}
	move := func(id, from, to string, day time.Time, out, in int64) {
		add(id+"-out", from, "", "Transfer", day, -out, func(t *domain.Transaction) { t.TransferAccountID, t.TransferGroupID = to, id })
		add(id+"-in", to, "", "Transfer", day, in, func(t *domain.Transaction) { t.TransferAccountID, t.TransferGroupID = from, id })
	}
	for i := range 7 { // Sep 2025 - Mar 2026
		m := dayOf(2025, 9, 1).AddDate(0, i, 0)
		n := int64(i)
		at := func(d int) time.Time { return m.AddDate(0, 0, d-1) }
		tag := m.Format("0601")
		add("pay-a-"+tag, "chk", "pay", "Acme Payroll", at(2), 318200+n*1301)
		add("rent-"+tag, "joint", "rent", "Oak Street Rentals", at(1), -164300)
		add("util-"+tag, "joint", "util", "City Power", at(12), -(8917 + n*613))
		add("groc1-"+tag, "joint", "groc", "Fresh Market", at(5), -(21387 + n*977))
		add("groc2-"+tag, "visa", "groc", "Corner Shop", at(14), -(7319 + n*431))
		add("dine1-"+tag, "visa", "dine", "Blue Bistro", at(8), -(5843 + n*389))
		add("dine2-"+tag, "over", "dine", "Noodle Bar", at(9), -(2311 + n*127))
		add("fun-"+tag, "mc", "fun", "Cinema City", at(7), -(3329 + n*211))
		add("jp-"+tag, "jpy", "travel", "Tokyo Metro", at(6), -(4321 + n*307))
		add("eu-"+tag, "eur", "shop", "Berlin Kaufhaus", at(10), -(6733 + n*503))
		add("ch-"+tag, "chf", "shop", "Zurich Markt", at(11), -(1913 + n*101))
		move("tosav-"+tag, "joint", "sav", at(3), 23700+n*100, 23700+n*100)
		move("tojoint-"+tag, "chk", "joint", at(4), 214900, 214900)
		if i < 6 {
			add("gym-"+tag, "over", "fun", "Gym", at(23), -3719)
			add("phone-"+tag, "joint", "util", "Mobile Plan", at(16), -5839)
			add("stream-"+tag, "visa", "fun", "Streamly", at(24), -1799)
			add("jpstore-"+tag, "jpy", "travel", "Tokyo Storage", at(27), -8800)
			add("pay-b-"+tag, "over", "pay", "Beta Wages", at(16), 13771+n*331)
			move("card-"+tag, "chk", "visa", at(20), 11800+n*700, 11800+n*700)
			move("mccard-"+tag, "over", "mc", at(18), 5100+n*50, 5100+n*50)
			move("carpay-"+tag, "joint", "car", at(22), 31245, 31245)
		}
	}
	mar := func(d int) time.Time { return dayOf(2026, 3, d) }
	add("side-mar", "eur", "side", "Studio Nord", mar(13), 41719)
	add("shoes", "visa", "shop", "Shoe Barn", mar(4), -13457)
	add("shoes-back", "visa", "shop", "Shoe Barn", mar(11), 4129)
	add("back-free", "joint", "groc", "Fresh Market", mar(12), 1873, func(t *domain.Transaction) { t.MoneyBack = true })
	add("split", "joint", "", "Warehouse Club", mar(15), -28891, func(t *domain.Transaction) {
		t.Splits = []domain.CategorySplit{{CategoryID: "groc", Amount: usd(-16343), MemberID: "ana"}, {CategoryID: "shop", Amount: usd(-9317), MemberID: "ben"}, {CategoryID: "med", Amount: usd(-3231)}}
		t.Tags = []string{"bulk"}
	})
	add("med", "chk", "med", "Dr Weiss", mar(16), -18741, func(t *domain.Transaction) { t.Reviewed = false })
	add("nocat", "joint", "", "Mystery Store", mar(17), -4657, func(t *domain.Transaction) { t.Reviewed = false })
	add("ben-debit", "over", "shop", "Game Hut", mar(17), -9613)
	add("ahead", "joint", "travel", "Sky Airlines", mar(27), -48329)
	add("ahead-apr", "visa", "fun", "Concert Hall", dayOf(2026, 4, 9), -11213)
	add("ahead-in", "chk", "side", "Weekend Gig", mar(29), 27541)
	add("hidden", "joint", "shop", "Shared Gift", mar(9), -7207, func(t *domain.Transaction) { t.ExcludeFromReports = true })
	bill := func(id, label, account, category string, minor int64, cadence domain.RecurringCadence, next time.Time) domain.Recurring {
		cur := "USD"
		for _, a := range accounts {
			if a.ID == account {
				cur = a.Currency
			}
		}
		return domain.Recurring{ID: id, Label: label, Amount: money.New(minor, cur), Cadence: cadence, NextDue: next, AccountID: account, CategoryID: category, CreatedAt: dayOf(2025, 9, 1)}
	}
	stream := bill("stream", "Streamly", "visa", "fun", -1799, domain.CadenceMonthly, mar(24))
	stream.Service = true
	swiss := bill("swissbill", "Swiss Locker", "chf", "shop", -4400, domain.CadenceMonthly, mar(26))
	insurance := bill("ins", "Car Insurance", "joint", "carcat", -73800, domain.CadenceYearly, dayOf(2026, 8, 14))
	insurance.SmoothIntoBudgets = true
	recurring := []domain.Recurring{
		bill("rentbill", "Oak Street Rentals", "joint", "rent", -164300, domain.CadenceMonthly, dayOf(2026, 4, 1)),
		bill("phone", "Mobile Plan", "joint", "util", -5839, domain.CadenceMonthly, mar(16)),
		bill("gym", "Gym", "over", "fun", -3719, domain.CadenceMonthly, mar(23)),
		bill("jpbill", "Tokyo Storage", "jpy", "travel", -8800, domain.CadenceMonthly, mar(28)),
		stream, swiss, insurance,
		bill("payin", "Acme Payroll", "chk", "pay", 327307, domain.CadenceMonthly, dayOf(2026, 4, 2)),
	}
	budget := func(id, name, owner string, limit int64, cats ...string) domain.Budget {
		scope := domain.ScopeShared
		if owner != g {
			scope = domain.ScopeIndividual
		}
		return domain.Budget{ID: id, Name: name, Scope: scope, OwnerID: owner, CategoryID: cats[0], CategoryIDs: cats, Period: domain.PeriodMonthly, Limit: usd(limit), EffectiveFrom: dayOf(2025, 9, 1)}
	}
	shopB := budget("b-shop", "Shopping", g, 31100, "shop")
	shopB.Rollover, shopB.RolloverStart = true, dayOf(2026, 1, 1)
	week := budget("b-dine", "Dining", g, 4900, "dine")
	week.Period, week.EffectiveFrom = domain.PeriodWeekly, dayOf(2025, 9, 1)
	budgets := []domain.Budget{
		budget("b-groc", "Groceries", g, 47300, "groc"), week, shopB,
		budget("b-util", "Utilities", g, 21900, "util"), budget("b-fun", "Ben Fun", "ben", 9700, "fun"),
		budget("b-rent", "Rent", g, 170000, "rent"), budget("b-travel", "Travel", g, 16100, "travel"),
	}
	goals := []domain.Goal{
		{ID: "g-trip", Name: "Japan Trip", Scope: domain.ScopeShared, OwnerID: g, TargetAmount: usd(420000), CurrentAmount: usd(0), TargetDate: dayOf(2026, 11, 30), CreatedAt: dayOf(2025, 10, 1), AccountID: "", Allocations: []domain.GoalAllocation{{AccountID: "sav", Amount: usd(113700)}}, FundingOrder: 1},
		{ID: "g-bike", Name: "Ana Bike", Scope: domain.ScopeIndividual, OwnerID: "ana", TargetAmount: usd(89000), TargetDate: dayOf(2026, 6, 30), CreatedAt: dayOf(2026, 1, 1), Allocations: []domain.GoalAllocation{{AccountID: "chk", Amount: usd(21300)}}, FundingOrder: 2},
		{ID: "g-swiss", Name: "Alps Week", Scope: domain.ScopeShared, OwnerID: g, TargetAmount: money.New(97000, "CHF"), CreatedAt: dayOf(2026, 1, 1), Allocations: []domain.GoalAllocation{{AccountID: "chf", Amount: money.New(12300, "CHF")}}, FundingOrder: 3},
		{ID: "g-car", Name: "Car Repairs", Scope: domain.ScopeShared, OwnerID: g, TargetAmount: usd(67000), IsSinkingFund: true, CategoryID: "carcat", CreatedAt: dayOf(2026, 1, 1), Allocations: []domain.GoalAllocation{{AccountID: "joint", Amount: usd(9100)}}, FundingOrder: 4},
	}
	holdings := []domain.Holding{
		{ID: "h-vti", AccountID: "brk", Ticker: "VTI", Name: "Total Market", Shares: 12.5, CostBasisMinor: 231217, CurrentPriceMinorPerShare: 26143, SecurityType: domain.SecurityETF, AssetClass: "us_equity", PriceAsOf: mar(12),
			Lots: []domain.Lot{{ID: "l1", Date: dayOf(2024, 5, 3), Shares: 7.5, CostBasisMinor: 128111}, {ID: "l2", Date: dayOf(2025, 11, 6), Shares: 5, CostBasisMinor: 103106}}},
		{ID: "h-dog", AccountID: "brk", Ticker: "DOG", Name: "Loser Inc", Shares: 31, CostBasisMinor: 77539, CurrentPriceMinorPerShare: 1917, SecurityType: domain.SecurityStock, PriceAsOf: mar(12),
			Lots: []domain.Lot{{ID: "l3", Date: dayOf(2025, 6, 9), Shares: 31, CostBasisMinor: 77539}}},
		{ID: "h-bnd", AccountID: "roth", Ticker: "BND", Name: "Bond Fund", Shares: 44, CostBasisMinor: 319913, CurrentPriceMinorPerShare: 7381, SecurityType: domain.SecurityBond, PriceAsOf: mar(12),
			Lots: []domain.Lot{{ID: "l4", Date: dayOf(2024, 2, 2), Shares: 44, CostBasisMinor: 319913}}},
	}
	created := dayOf(2026, 3, 11)
	links := []domain.TxnLink{{ID: "link-shoes", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"shoes", "shoes-back"}, CreatedAt: created}}
	for i := range 7 {
		m := dayOf(2025, 9, 1).AddDate(0, i, 0)
		for _, one := range []struct {
			txn, bill string
			day       int
		}{{"rent", "rentbill", 1}, {"gym", "gym", 23}, {"phone", "phone", 16}, {"stream", "stream", 24}, {"jpstore", "jpbill", 28}} {
			if i == 6 && one.txn != "rent" {
				continue
			}
			id := one.txn + "-" + m.Format("0601")
			links = append(links, domain.TxnLink{ID: "bill-" + id, Kind: domain.TxnLinkBillMatch, TxnIDs: []string{id}, RecurringID: one.bill, OccurrenceDate: m.AddDate(0, 0, one.day-1), CreatedAt: created})
		}
	}
	return store.Dataset{
		Settings:       store.Settings{BaseCurrency: "USD", FXRates: map[string]money.Rate{"EUR": livedRate("1.0837"), "JPY": livedRate("0.00671")}},
		Members:        []domain.Member{{ID: "ana", Name: "Ana", IsDefault: true, Role: domain.RoleOwner}, {ID: "ben", Name: "Ben", Role: domain.RoleAdmin}},
		Accounts:       accounts,
		Categories:     cats,
		Transactions:   txns,
		Recurring:      recurring,
		Budgets:        budgets,
		Goals:          goals,
		Holdings:       holdings,
		TxnLinks:       links,
		RealizedSales:  []domain.RealizedSale{{ID: "s1", AccountID: "brk", HoldingID: "h-vti", Ticker: "VTI", Name: "Total Market", Date: dayOf(2026, 2, 10), Shares: 3, ProceedsMinor: 76119, BasisMinor: 51291, GainMinor: 24828, LongTermGainMinor: 24828}},
		SharedExpenses: []domain.SharedExpense{{ID: "se1", Desc: "Ski weekend", Date: mar(8), PayerID: "ana", Shares: []domain.SharedExpenseShare{{MemberID: "ana", Amount: usd(13117)}, {MemberID: "ben", Amount: usd(17843)}}, CreatedAt: created}},
		Settlements:    []domain.Settlement{{ID: "set1", FromID: "ben", ToID: "ana", Amount: usd(4219), Date: mar(14), CreatedAt: created}},
		Events:         []domain.Event{{ID: "ev1", Name: "Spring Fair", Start: mar(3), End: mar(16), Planned: ptr(usd(35500)), CreatedAt: created}},
		Tasks: []domain.Task{
			{ID: "k1", Title: "Call the insurer", Due: mar(16), Status: domain.StatusOpen, Priority: domain.PriorityHigh, MemberID: "ana", Source: domain.SourceManual},
			{ID: "k2", Title: "Buy paint", Due: mar(25), Status: domain.StatusOpen, Priority: domain.PriorityLow, MemberID: "ben", Source: domain.SourceManual},
			{ID: "k3", Title: "File papers", Status: domain.StatusDone, DoneAt: mar(15), Priority: domain.PriorityMedium, Source: domain.SourceManual},
		},
	}
}

func ptr[T any](v T) *T { return &v }

// The tests run in one time zone. It is set once, because a page of an earlier test may still be reading days.
func init() { time.Local = time.UTC }

func newLived(tb testing.TB, ds store.Dataset, now time.Time) *lived {
	tb.Helper()
	return newLivedWith(tb, ds, now, nil)
}

func newLivedWith(tb testing.TB, ds store.Dataset, now time.Time, ai device.AIService) *lived {
	tb.Helper()
	// One thread as in the browser, for the reasons that webuitest gives.
	threads := runtime.GOMAXPROCS(1)
	tb.Cleanup(func() { runtime.GOMAXPROCS(threads) })
	c := &lived{tb: tb, now: now, commits: design.NewCommits(), ai: ai}
	state, err := appstate.New(io.Discard, false)
	if err != nil {
		tb.Fatal(err)
	}
	c.state = state
	state.SetClock(func() time.Time { return c.now })
	if err := state.Store().Load(ds); err != nil {
		tb.Fatal(err)
	}
	observers := []kernel.Observer{c.commits, lateObserver{&c.own}}
	c.device = device.New(state, device.Options{Observers: observers, AI: c.ai})
	c.host, err = apphost.New(state, apphost.Options{Observers: observers, Settings: c.device})
	if err != nil {
		tb.Fatal(err)
	}
	return c
}

// livedScreen is the app open at an address.
type livedScreen struct {
	*testkit.TestDOM
	user *testkit.UserEvent
	env  *testkit.Env
	tb   testing.TB
	rest *rest
}

type quietTB struct{ testing.TB }

func (tb quietTB) Errorf(format string, args ...any) {
	if strings.HasPrefix(format, "testkit: %s %q uses a selector") {
		return
	}
	tb.TB.Errorf(format, args...)
}

// appTexts are the texts of the app in all languages. They never change and are some megabytes, so that all windows of
// all tests share them: one copy for each window took 18 GB in the end.
var appTexts struct {
	sync.Once
	*i18n.Bundle
}

func sameTexts(build func() *i18n.Bundle) *i18n.Bundle {
	appTexts.Do(func() { appTexts.Bundle = build() })
	return appTexts.Bundle
}

func (c *lived) open(tb testing.TB, address, tongue string) *livedScreen {
	tb.Helper()
	return c.openOn(tb, address, tongue, func(*testkit.Env) {})
}

// visit collects what has to be put away at its end, which comes before the end of the test.
type visit struct {
	testing.TB
	ends []func()
}

func (v *visit) Cleanup(end func()) { v.ends = append(v.ends, end) }

// briefly closes the windows that do opens as soon as it is done. One that stays open until the end of the test
// draws every later change as well: the windows that were only compared with once took 15 GB together.
func briefly(tb testing.TB, do func(testing.TB)) {
	tb.Helper()
	v := &visit{TB: tb}
	defer func() {
		for _, end := range slices.Backward(v.ends) {
			end()
		}
	}()
	do(v)
}

// saysNow is what a window says that is opened now.
func (c *lived) saysNow(tb testing.TB, address, tongue string) (said string) {
	tb.Helper()
	briefly(tb, func(tb testing.TB) { said = c.open(tb, address, tongue).said() })
	return said
}

// openOn is open on a device that set prepares.
func (c *lived) openOn(tb testing.TB, address, tongue string, set func(*testkit.Env)) *livedScreen {
	tb.Helper()
	// The app speaks the language of the household, whatever the device prefers.
	if tongue != "en" {
		if _, err := c.host.Settings.SetLanguage(tb.Context(), tongue); err != nil {
			tb.Fatal(err)
		}
	}
	design.SetLanguage(tongue)
	var waits *rest
	ui := New(c.host, c.commits, Options{
		Translate: kerneltext.Say,
		texts:     sameTexts,
		made:      func(ctx context.Context) { waits = newRest(ctx) },
	})
	env := testkit.New(quietTB{tb}, testkit.WithApp(ui), testkit.InitialURL(address), testkit.WithLocale(tongue))
	env.SetReducedMotion(true)
	set(env)
	dom := env.MountApp()
	s := &livedScreen{TestDOM: dom, env: env, user: testkit.NewUser(env), tb: tb, rest: waits}
	s.settle()
	return s
}

// settle waits until everything that the page loads is there and drawn.
func (s *livedScreen) settle() {
	s.tb.Helper()
	s.rest.wait(s.tb, s.TestDOM)
}

// settleAll waits until windows of one household are at rest at the same time. One that takes on a language tells the
// others to read again, also those that were at rest before.
func settleAll(open []*livedScreen) {
	for busy := true; busy; {
		for _, s := range open {
			s.tb.Helper()
			s.settle()
		}
		busy = slices.ContainsFunc(open, func(s *livedScreen) bool { return s.rest.running.ReadsPending() })
	}
}

var (
	noPicture  = regexp.MustCompile(`(?s)<(style|script|svg)[^>]*>.*?</(style|script|svg)>`)
	spokenOnly = regexp.MustCompile(`(?s)<[a-z0-9]+[^>]*\saria-label="([^"]*)"[^>]*>`)
	newLine    = regexp.MustCompile(`</?(div|p|li|ul|ol|tr|td|th|table|section|header|footer|main|nav|h[1-6]|dl|dt|dd|button|a|label|article|aside|form|fieldset|legend|option|summary|details|caption|figcaption|output)\b[^>]*>`)
	anyTag     = regexp.MustCompile(`<[^>]*>`)
	fieldValue = regexp.MustCompile(`<input[^>]*\svalue="([^"]*)"[^>]*>`)
)

// readable is what a page says, one part on each line; what is only for screen readers stands in ‹›.
func readable(source string) string {
	t := noPicture.ReplaceAllString(source, "")
	t = fieldValue.ReplaceAllString(t, "\n[$1]\n")
	t = spokenOnly.ReplaceAllString(t, "\n‹$1›\n")
	t = newLine.ReplaceAllString(t, "\n")
	t = anyTag.ReplaceAllString(t, "")
	t = strings.NewReplacer("\u2060", "", "\u00a0", " ", "\u202f", " ").Replace(html.UnescapeString(t))
	var out []string
	for _, line := range strings.Split(t, "\n") {
		if line = strings.Join(strings.Fields(line), " "); line != "" && (len(out) == 0 || out[len(out)-1] != line) {
			out = append(out, line)
		}
	}
	return strings.Join(out, "\n")
}

// said reads the page without the frame around it: main and what lies over it.
func (s *livedScreen) said() string { return saidBy(s.HTML()) }

func saidBy(source string) string {
	source, messages := apart(source)
	if messages = readable(messages); messages != "" {
		messages = "\n=====MESSAGES\n" + messages
	}
	drawer := ""
	if i := strings.Index(source, `role="dialog"`); i >= 0 {
		start := strings.LastIndex(source[:i], "<")
		end := len(source)
		if j := strings.Index(source, "<main"); j > start {
			end = j
		}
		drawer = "\n=====DRAWER\n" + readable(source[start:end])
	}
	if i := strings.Index(source, "<main"); i >= 0 {
		source = source[i:]
	}
	page := readable(source)
	page, _, _ = strings.Cut(strings.Replace(page, "\n‹Páginas›\n", "\n‹Pages›\n", 1), "\n‹Pages›\n")
	return page + drawer + messages
}

var (
	messageRegion = regexp.MustCompile(`<div[^>]*\sdata-toast-width="[^>]*>`)
	divEdge       = regexp.MustCompile(`<(/?)div\b[^>]*>`)
)

// apart takes the place where messages appear out of a page, and returns what is in it too. It is always there,
// mostly empty. It stands before a drawer whose answer came after the first drawing and behind one whose answer
// was quicker, and nobody sees which.
func apart(source string) (rest, messages string) {
	region := messageRegion.FindStringIndex(source)
	if region == nil {
		return source, ""
	}
	open := 1
	for _, edge := range divEdge.FindAllStringSubmatchIndex(source[region[1]:], -1) {
		if open++; edge[2] != edge[3] { // it closes one
			open -= 2
		}
		if open == 0 {
			from, to := region[1]+edge[0], region[1]+edge[1]
			return source[:region[0]] + source[to:], source[region[1]:from]
		}
	}
	return source, ""
}

// dumped writes a kernel answer with amounts as people read them and without what is empty.
func dumped(v any) string {
	var b strings.Builder
	var walk func(v reflect.Value, name, indent string)
	walk = func(v reflect.Value, name, indent string) {
		for v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface {
			if v.IsNil() {
				return
			}
			v = v.Elem()
		}
		if !v.IsValid() || v.IsZero() {
			return
		}
		if v.CanInterface() {
			switch x := v.Interface().(type) {
			case money.Money:
				fmt.Fprintf(&b, "%s%s: %d %s\n", indent, name, x.Amount, x.Currency)
				return
			case time.Time:
				fmt.Fprintf(&b, "%s%s: %s\n", indent, name, x.Format("2006-01-02 15:04"))
				return
			case money.Rate:
				fmt.Fprintf(&b, "%s%s: rate %v\n", indent, name, x)
				return
			}
		}
		switch v.Kind() {
		case reflect.Struct:
			fmt.Fprintf(&b, "%s%s:\n", indent, name)
			for i := range v.NumField() {
				if f := v.Type().Field(i); f.IsExported() && f.Name != "Stamp" {
					walk(v.Field(i), f.Name, indent+" ")
				}
			}
		case reflect.Slice, reflect.Array:
			if v.Len() > 40 {
				fmt.Fprintf(&b, "%s%s: (%d)\n", indent, name, v.Len())
			}
			for i := range min(v.Len(), 40) {
				walk(v.Index(i), fmt.Sprintf("%s[%d]", name, i), indent)
			}
		case reflect.Map:
			keys := v.MapKeys()
			slices.SortFunc(keys, func(a, b reflect.Value) int { return strings.Compare(fmt.Sprint(a), fmt.Sprint(b)) })
			for _, k := range keys {
				walk(v.MapIndex(k), fmt.Sprintf("%s{%v}", name, k), indent)
			}
		case reflect.Func, reflect.Chan:
		default:
			fmt.Fprintf(&b, "%s%s: %v\n", indent, name, v)
		}
	}
	walk(reflect.ValueOf(v), "answer", "")
	return b.String()
}

// press presses a control with this role and name, and waits until the page stands still.
func (s *livedScreen) press(role, name string) {
	s.tb.Helper()
	if !s.try(role, name) {
		s.tb.Fatalf("no %s %q; the page says:\n%s", role, name, drawerOf(s.said()))
	}
}

func (s *livedScreen) try(role, name string) bool {
	for range 400 {
		el, ok := s.user.TryFindByRole(role, name, time.Millisecond)
		if ok {
			_, disabled := el.Attr("disabled")
			busy, _ := el.Attr("aria-busy")
			if !disabled && busy != "true" {
				s.user.Click(el)
				s.settle()
				return true
			}
		}
		s.env.Flush()
		time.Sleep(2 * time.Millisecond)
	}
	return false
}

// field finds a field by its label, the last one of that name.
func (s *livedScreen) field(label string) *testkit.TestEl {
	var out *testkit.TestEl
	for _, l := range s.QueryAll("label") {
		if name, _, _ := strings.Cut(strings.Join(strings.Fields(strings.NewReplacer("\u2060", "", "\u00a0", " ").Replace(l.Text())), " "), " *"); strings.TrimSpace(name) != label {
			continue
		}
		id, _ := l.Attr("for")
		if found := s.QueryAll(`[id="` + id + `"]`); id != "" && len(found) > 0 {
			out = found[0]
		}
	}
	return out
}

func (s *livedScreen) fill(label, text string) {
	s.tb.Helper()
	el := s.field(label)
	if el == nil {
		s.tb.Fatalf("no field %q; the page says:\n%s", label, drawerOf(s.said()))
	}
	s.user.Clear(el)
	s.user.Type(el, text)
	s.settle()
}

// choose picks a value of a select, or presses a radio.
func (s *livedScreen) choose(label, value string) {
	s.tb.Helper()
	el := s.field(label)
	if el == nil {
		s.tb.Fatalf("no field %q; the page says:\n%s", label, drawerOf(s.said()))
	}
	el.Change(value)
	s.settle()
}

// books are all stored records without the history, as text for comparing.
func (c *lived) books() []string {
	ds, err := c.state.Store().Snapshot()
	if err != nil {
		c.tb.Fatal(err)
	}
	ds.AuditEntries = nil
	var out []string
	each := func(kind string, list any) {
		v := reflect.ValueOf(list)
		for i := range v.Len() {
			id := v.Index(i).FieldByName("ID").String()
			for _, line := range strings.Split(strings.TrimSpace(dumped(v.Index(i).Interface())), "\n") {
				out = append(out, kind+" "+id+" "+strings.TrimSpace(line))
			}
		}
	}
	v := reflect.ValueOf(ds)
	for i := range v.NumField() {
		f, name := v.Field(i), v.Type().Field(i).Name
		switch {
		case name == "TransferOperations":
		case f.Kind() == reflect.Slice && f.Type().Elem().Kind() == reflect.Struct:
			if _, ok := f.Type().Elem().FieldByName("ID"); ok {
				each(name, f.Interface())
			}
		case f.Kind() == reflect.Map || f.Kind() == reflect.Struct:
			for _, line := range strings.Split(strings.TrimSpace(dumped(f.Interface())), "\n") {
				out = append(out, name+" "+strings.TrimSpace(line))
			}
		}
	}
	return out
}

// changed says what one state of the books has that the other has not.
func changedIn(before, after []string) string {
	count := map[string]int{}
	for _, l := range before {
		count[l]++
	}
	var add []string
	for _, l := range after {
		if count[l] > 0 {
			count[l]--
		} else {
			add = append(add, "+ "+l)
		}
	}
	var out []string
	for _, l := range before {
		if count[l] > 0 {
			count[l]--
			out = append(out, "- "+l)
		}
	}
	return strings.Join(append(out, add...), "\n")
}

func (tb quietTB) Logf(string, ...any) {}

func drawerOf(said string) string {
	if _, d, ok := strings.Cut(said, "=====DRAWER"); ok {
		return d
	}
	return said[max(0, len(said)-600):]
}

func oneLine(said string) string {
	var out []string
	for _, l := range strings.Split(said, "\n") {
		if l = strings.TrimSpace(l); l != "" && l != "▾" && l != "×" && l != "‹Show options›" && l != "‹Close›" && l != "‹Notifications›" {
			out = append(out, l)
		}
	}
	return strings.Join(out, " | ")
}

type neverSaves struct{}

func (neverSaves) Status() settings.SavingStatus {
	return settings.SavingStatus{State: settings.SavingQuiet}
}
func (neverSaves) Elsewhere(context.Context) error { return nil }
func (neverSaves) Save(context.Context) error      { return nil }

// handTimer is the app's own work with a timer that the test turns.
type handTimer struct {
	mu   sync.Mutex
	jobs []func()
}

func (w *handTimer) after(_ time.Duration, f func()) {
	w.mu.Lock()
	w.jobs = append(w.jobs, f)
	w.mu.Unlock()
}
func (w *handTimer) turn() {
	w.mu.Lock()
	jobs := w.jobs
	w.jobs = nil
	w.mu.Unlock()
	for _, f := range jobs {
		f()
	}
}

type lateObserver struct{ of **routines.Routines }

func (l lateObserver) Committed(ctx context.Context, r kernel.Receipt) {
	if *l.of != nil {
		(*l.of).Committed(ctx, r)
	}
}
