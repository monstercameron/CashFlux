// SPDX-License-Identifier: MIT

package apphost_test

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// newValue is what a correction of a balance is called here.
const newValue = "Balance update"

func (e *mcEnv) setBalance(id string, minor int64, entry string) (kernel.Receipt, error) {
	return e.host.Accounts.SetBalance(e.ctx, id, accounts.BalanceUpdate{EntryID: entry, Target: money.New(minor, "USD"), Description: newValue})
}

func (e *mcEnv) invested() investments.Page {
	e.Helper()
	page, err := e.host.Investments.Page(e.ctx, investments.View{Adjustment: newValue})
	e.must(err)
	return page
}

func (e *mcEnv) worth() networth.Page {
	e.Helper()
	page, err := e.host.NetWorth.Page(e.ctx, networth.View{Adjustment: newValue})
	e.must(err)
	return page
}

// past is what each page says about earlier days, by page. None of it depends on when a balance was last checked.
func (e *mcEnv) past(ids ...string) map[string]string {
	e.Helper()
	out := map[string]string{}
	say := func(page string, what ...any) {
		text, err := json.Marshal(what)
		e.must(err)
		out[page] = string(text)
	}
	owned := e.invested()
	say("Investments", owned.From, owned.Result, owned.Points)
	worth := e.worth()
	say("Net worth", worth.Window, worth.Start, worth.Points)
	home, err := e.host.Dashboard.Page(e.ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileWorth: nil}})
	e.must(err)
	say("Home", home.Tiles.Worth.Points, home.Tiles.Worth.Compared)
	year, err := e.host.Planning.Year(e.ctx, "")
	e.must(err)
	say("Planning", year.Past)
	well, err := e.host.Health.Page(e.ctx)
	e.must(err)
	say("Health", well.History)
	chart, err := e.host.Studio.Preview(e.ctx, studio.Draft{ID: "worth", Title: "Worth", Kind: studio.Chart, Chart: studio.ChartOf{Over: studio.NetWorth, Months: 24}}, studio.View{})
	e.must(err)
	say("Studio", chart.Points)
	for _, id := range ids {
		account, err := e.host.Accounts.Details(e.ctx, id, 90)
		e.must(err)
		say("Account "+id, account.Past, account.Change)
	}
	return out
}

func (e *mcEnv) samePast(what string, was, is map[string]string) {
	e.Helper()
	for page := range is {
		if was[page] != is[page] {
			e.Errorf("%s: %s said\n%s\nand now\n%s", what, page, was[page], is[page])
		}
	}
}

// An account of $10,000 whose new value of $11,000 is entered five months later has earned $1,000 since the day it was
// added.
func TestTheFirstNewValueOfAnAccountIsAGain(t *testing.T) {
	t.Parallel()
	first := mcDay(2026, 1, 1)
	e := newMC(t, first, false)
	e.account("fund", domain.TypeInvestment, "USD", 10_000_00, "")
	e.now = mcDay(2026, 6, 1)
	e.exact("new value", func() (kernel.Receipt, error) { return e.setBalance("fund", 11_000_00, "june") })
	e.now = mcDay(2026, 12, 20)
	owned, worth := e.invested(), e.worth()
	if owned.Result == nil || !owned.From.Equal(first) || owned.Result.Start.Amount != 10_000_00 || owned.Result.Earned.Amount != 1_000_00 {
		t.Errorf("Investments: since %v %+v", owned.From, owned.Result)
	}
	if !worth.Window.From.Equal(first) || worth.Start.Amount != 10_000_00 {
		t.Errorf("Net worth: since %v with %v", worth.Window.From, worth.Start)
	}
}

// "The balance is still right" changes no figure of the past, on no page, and can be undone and put back.
func TestConfirmingABalanceRewritesNoPast(t *testing.T) {
	t.Parallel()
	e := newMC(t, mcDay(2026, 1, 1), false)
	e.account("fund", domain.TypeInvestment, "USD", 1_000_00, "")
	e.account("quiet", domain.TypeInvestment, "USD", 10_000_00, "")
	e.account("house", domain.TypeProperty, "USD", 200_000_00, "")
	e.now = mcDay(2026, 6, 1)
	_, err := e.setBalance("fund", 1_100_00, "june")
	e.must(err)
	e.now = mcDay(2026, 12, 20)
	was := e.past("fund", "quiet", "house")
	for _, id := range []string{"quiet", "house", "quiet"} {
		e.now = e.now.Add(time.Hour)
		e.exact("confirm "+id, func() (kernel.Receipt, error) { return e.host.Accounts.ConfirmBalances(e.ctx, id) })
		e.samePast("confirmed "+id, was, e.past("fund", "quiet", "house"))
	}
	if owned := e.invested(); owned.Result.In.Amount != 0 || owned.Result.Earned.Amount != 100_00 {
		t.Errorf("Investments: %+v", owned.Result)
	}
}

// reload loads the household from what it exports, as another device or a backup does, after change.
func (e *mcEnv) reload(change func(*store.Dataset)) {
	e.Helper()
	ds, err := e.app.Store().Snapshot()
	e.must(err)
	change(&ds)
	raw, err := store.Export(ds)
	e.must(err)
	if ds, err = store.Import(raw); err != nil {
		e.Fatal(err)
	}
	e.must(e.app.Store().Load(ds))
}

// Earlier versions put the day of a confirmation in the place of the first one. The balance history still proves that
// day, and an old confirmation can still be undone: nothing was saved without a command.
func TestAHouseholdFromBeforeFindsItsFirstDay(t *testing.T) {
	t.Parallel()
	first := mcDay(2026, 1, 1)
	e := newMC(t, first, false)
	e.account("fund", domain.TypeInvestment, "USD", 10_000_00, "")
	e.account("quiet", domain.TypeProperty, "USD", 5_000_00, "")
	e.now = mcDay(2026, 6, 1)
	_, err := e.setBalance("fund", 11_000_00, "june")
	e.must(err)
	e.now = mcDay(2026, 12, 20)
	_, err = e.host.Accounts.ConfirmBalances(e.ctx, "quiet")
	e.must(err)
	is := e.past("fund", "quiet")
	e.reload(func(ds *store.Dataset) {
		for i := range ds.Accounts {
			ds.Accounts[i].KnownSince = time.Time{}
		}
	})
	e.samePast("without the day", is, e.past("fund", "quiet"))
	e.now = mcDay(2026, 12, 21)
	is = e.past("fund", "quiet")
	e.exact("confirm again", func() (kernel.Receipt, error) { return e.host.Accounts.ConfirmBalances(e.ctx, "fund", "quiet") })
	e.samePast("confirmed again", is, e.past("fund", "quiet"))
	e.reload(func(ds *store.Dataset) {
		for _, a := range ds.Accounts {
			if !dateutil.CalendarDayUTC(a.KnownSince).Equal(first) {
				t.Errorf("%s is known since %v", a.ID, a.KnownSince)
			}
		}
		ds.BalanceSnapshots = nil // the account says it by itself now
	})
	e.samePast("by itself", is, e.past("fund", "quiet"))
}

// Random households add accounts, enter new values, pay in, and confirm balances and statements in between. No page says
// anything else about the past afterwards, and Investments and Net worth are right by a sum made here.
func TestRandomConfirmationsRewriteNoPast(t *testing.T) {
	t.Parallel()
	for seed := range uint64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) { t.Parallel(); confirmAtRandom(t, seed) })
	}
}

// change is what happened to an account on a day, and gain that nobody paid it.
type change struct {
	day    time.Time
	id     string
	amount int64
	gain   bool
}

func confirmAtRandom(t *testing.T, seed uint64) {
	random := rand.New(rand.NewPCG(seed, 16))
	first := mcDay(2025, 10, 1).AddDate(0, 0, random.IntN(60))
	e := newMC(t, first, false)
	kinds := []domain.AccountType{domain.TypeInvestment, domain.TypeProperty, domain.TypeInvestment, domain.TypeRetirement, domain.TypeVehicle}
	var ids []string
	var changes []change
	holds := map[string]int64{}
	book := func(id string, amount int64, gain bool) {
		changes = append(changes, change{dateutil.CalendarDayUTC(e.now), id, amount, gain})
		holds[id] += amount
	}
	for step := range 24 {
		e.now = e.now.AddDate(0, 0, random.IntN(20))
		if len(ids) < len(kinds) && (len(ids) == 0 || random.IntN(4) == 0) {
			id := fmt.Sprint("a", len(ids))
			opening := int64(1+random.IntN(900)) * 10_00
			e.account(id, kinds[len(ids)], "USD", opening, "")
			ids = append(ids, id)
			book(id, opening, false)
			continue
		}
		id, was := ids[random.IntN(len(ids))], e.past(ids...)
		if random.IntN(3) == 0 {
			value := int64(1+random.IntN(900)) * 10_00
			changes = slices.DeleteFunc(changes, func(c change) bool { // a correction takes the place of one for the same day
				if c.id == id && c.gain && c.day.Equal(dateutil.CalendarDayUTC(e.now)) {
					holds[id] -= c.amount
					return true
				}
				return false
			})
			e.exact("new value", func() (kernel.Receipt, error) { return e.setBalance(id, value, fmt.Sprint("e", step)) })
			book(id, value-holds[id], true)
			continue
		}
		e.exact("confirm", func() (kernel.Receipt, error) { return e.host.Accounts.ConfirmBalances(e.ctx, id) })
		e.samePast(fmt.Sprintf("step %d, confirmed %s", step, id), was, e.past(ids...))
	}
	e.checkPast(changes, func(id string) bool { return id == "a0" || id == "a2" || id == "a3" })
}

// checkPast compares Investments and Net worth with the changes, of which those accounts that invested names are on
// Investments.
func (e *mcEnv) checkPast(changes []change, invested func(string) bool) {
	e.Helper()
	sum := func(until time.Time, counts func(change) bool) (total int64) {
		for _, c := range changes {
			if !c.day.After(until) && counts(c) {
				total += c.amount
			}
		}
		return total
	}
	page, worth := e.invested(), e.worth()
	if !page.From.Equal(changes[0].day) || page.Result == nil {
		e.Fatalf("Investments begin on %v and not on %v: %+v", page.From, changes[0].day, page.Result)
	}
	for _, p := range page.Points {
		if want := sum(p.Day, func(c change) bool { return invested(c.id) }); p.Worth.Amount != want {
			e.Errorf("Investments had %v on %v, not %d", p.Worth, p.Day, want)
		}
	}
	earned := sum(e.now, func(c change) bool { return invested(c.id) && c.gain && c.day.After(page.From) })
	if page.Result.Earned.Amount != earned {
		e.Errorf("Investments earned %v, not %d", page.Result.Earned, earned)
	}
	added := sum(e.now, func(c change) bool { return !c.gain }) // on Net worth an account was always there
	for _, p := range worth.Points[:len(worth.Points)-1] {      // each is the beginning of a day, and the last one is now
		if want := added + sum(p.Day.AddDate(0, 0, -1), func(c change) bool { return c.gain }); p.Net.Amount != want {
			e.Errorf("net worth was %v before %v, not %d", p.Net, p.Day, want)
		}
	}
}
