// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

// Devices of one household work apart and meet, and then the household is held against one device on which somebody
// did all of it, in the order of the times or first on one device and then on the other. That one never synced, so what
// it has is what the rules of the app give. Everything is compared: accounts, payments, goals with what they paid and
// their history, loans with interest and taxes, bills, budgets, people and preferences.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

type homeDo = func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error)

type homeStep struct {
	at, dev int
	when    time.Time
	what    string
	do      homeDo
	undoes  int
	entry   string
}

type homeRun struct {
	t       *testing.T
	ctx     context.Context
	first   time.Time
	day     int
	tick    int
	skew    []time.Duration
	devs    []*reviewDevice
	since   []byte
	steps   []homeStep
	did     map[int]kernel.Receipt
	n       int
	srv     *r2Server
	drops   []string
	choose  func() settings.Resolution
	hour    time.Duration
	missing []string
	older   []homeStep // what was done before the last sync
	breaks  *rand.Rand // when set, the line breaks at random and the app is closed there
	broken  int
	tried   int
	does    []int  // what random may do, or everything
	each    bool   // compare each goal and not the sums of a category
	unlike  string // why one device cannot tell the same story, see otherStory
	again   bool   // every device opens the app once more before the comparison, and so does the one device
}

func homeAmount(v int64, cur string) *money.Money { m := money.New(v, cur); return &m }

// homeHouse has accounts in four currencies, a loan in dollars and one in euros, goals, bills and budgets.
func homeHouse(t *testing.T, first time.Time) store.Dataset {
	t.Helper()
	ds, err := store.Import(seedReviewHousehold(t, 6, 0))
	if err != nil {
		t.Fatal(err)
	}
	ds.Settings.FXRates = currency.Quotes(map[string]float64{"EUR": 1.08, "JPY": 0.0066, "KWD": 3.25})
	acct := func(id, name, cur string, open int64) domain.Account {
		a := edgeAccount(id, name, open)
		a.Currency, a.OpeningBalance = cur, money.New(open, cur)
		return a
	}
	ds.Accounts = append(ds.Accounts, acct("eur", "Euro", "EUR", 9_000_00), acct("jpy", "Yen", "JPY", 900_000), acct("kwd", "Dinar", "KWD", 9_000_000), acct("spare", "Spare", "USD", 500_00))
	apr := 6.0
	part := money.New(50_00, "USD")
	ds.Accounts = append(ds.Accounts,
		domain.Account{ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD", OpeningBalance: money.New(-20_000_00, "USD"),
			InterestRateAPR: &apr, MinPayment: money.New(400_00, "USD"), TermMonths: 60, OriginationDate: first.AddDate(0, 0, -400), BalanceAsOf: first.AddDate(0, 0, -120), PaymentIncludes: &part},
		domain.Account{ID: "eloan", Name: "House loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "EUR", OpeningBalance: money.New(-50_000_00, "EUR"),
			InterestRateAPR: &apr, MinPayment: money.New(900_00, "EUR"), TermMonths: 120, OriginationDate: first.AddDate(0, 0, -400), BalanceAsOf: first.AddDate(0, 0, -120)})
	ds.Members = []domain.Member{{ID: "owner", Name: "Owner", Role: domain.RoleOwner, IsDefault: true}, {ID: "p1", Name: "Ann", Order: 1}, {ID: "p2", Name: "Bob", Order: 2}}
	ds.Categories = append(ds.Categories, domain.Category{ID: "inc", Name: "Pay", Kind: domain.KindIncome})
	ds.Goals = nil
	for i, g := range []struct {
		cat, acc, cur string
		has           int64
	}{{"c1", "sav", "USD", 100_00}, {"c1", "sav", "USD", 60_00}, {"c2", "eur", "EUR", 80_00}, {"", "sav", "USD", 10_00}} {
		ds.Goals = append(ds.Goals, domain.Goal{ID: fmt.Sprintf("f%d", i), Name: fmt.Sprintf("Fund %d", i), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			TargetAmount: money.New(9000_00, g.cur), CurrentAmount: money.New(0, g.cur), CategoryID: g.cat, IsSinkingFund: g.cat != "", Priority: i + 1,
			TargetDate: first.AddDate(0, 0, 400), Allocations: []domain.GoalAllocation{{AccountID: g.acc, Amount: money.New(g.has, g.cur)}}})
	}
	for i := range ds.Transactions {
		ds.Transactions[i].Date = first.AddDate(0, 0, -3-i)
	}
	for i := range ds.Recurring {
		ds.Recurring[i].Autopost = i < 2
		ds.Recurring[i].NextDue = first.AddDate(0, 0, 1+i)
	}
	ds.Recurring[3].AccountID, ds.Recurring[3].Amount = "eur", money.New(-45_00, "EUR")
	ds.Recurring = append(ds.Recurring, domain.Recurring{ID: "rl", Label: "Loan bill", AccountID: "chk", Amount: money.New(-400_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: first.AddDate(0, 0, 2), PaysAccountID: "loan"})
	if ds.SettingsKV == nil {
		ds.SettingsKV = map[string]string{}
	}
	last := first.AddDate(0, 0, 1-first.Day()).AddDate(0, -1, 0).Format("2006-01")
	ds.SettingsKV[prefs.StorageKey] = fmt.Sprintf(`{"sweepEnabled":true,"sweepFromAccountId":"bill","sweepToAccountId":"sav","sweepBufferMinor":8000000,"sweepLastPeriod":%q,"roundUpEnabled":true,"roundUpFromAccountId":"chk","roundUpToAccountId":"sav","roundUpGranularityMinor":100,"roundUpLastPeriod":%q}`, last, last)
	return ds
}

func homeNew(t *testing.T, ctx context.Context, name string, first time.Time, ds store.Dataset, skew ...time.Duration) *homeRun {
	t.Helper()
	return homeNewAt(t, ctx, name, first, 12*time.Hour, ds, skew...)
}

// homeNewAt starts at an hour of the first day.
func homeNewAt(t *testing.T, ctx context.Context, name string, first time.Time, hour time.Duration, ds store.Dataset, skew ...time.Duration) *homeRun {
	t.Helper()
	r := &homeRun{t: t, ctx: ctx, first: first, did: map[int]kernel.Receipt{}, skew: skew, hour: hour, srv: newR2ServerWay(t, false)}
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	for i := range skew {
		d := bootR2Device(t, ctx, r.srv, fmt.Sprintf("%s-%c", name, 'a'+i), r2BootOpts{setPasscode: true, now: r.clock(i)})
		if i == 0 {
			if err := d.app.ImportJSON(raw); err != nil {
				t.Fatal(err)
			}
			d.signInAndStart(ctx, r.srv, name, true, "")
		} else {
			d.signInAndStart(ctx, r.srv, name, false, r2ServerWorkspaceID(t, ctx, r.devs[0].r2Device))
		}
		r.devs = append(r.devs, wrapReviewDevice(t, d))
	}
	reviewSettleAll(ctx, r.devs...)
	assertReviewSame(t, r.devs...)
	r.mark()
	return r
}

func (r *homeRun) clock(i int) func() time.Time {
	return func() time.Time {
		r.tick++
		return r.first.AddDate(0, 0, r.day).Add(r.hour + r.skew[i] + time.Duration(r.tick)*time.Millisecond)
	}
}

func (r *homeRun) mark() {
	raw, err := r.devs[0].app.ExportJSON()
	r.devs[0].must("export", err)
	for _, s := range r.steps {
		if s.entry != "routine" && s.undoes < 0 {
			r.older = append(r.older, s)
		}
	}
	r.since, r.steps, r.did = raw, nil, map[int]kernel.Receipt{}
}

func homeRefused(err error) bool {
	var inv *kernel.InvalidError
	return errors.As(err, &inv) || errors.Is(err, kernel.ErrConflict) || errors.Is(err, kernel.ErrNotFound) || errors.Is(err, kernel.ErrStale) || errors.Is(err, errPaidAlready) || fundsRefused(err)
}

func (r *homeRun) on(dev int, what string, do homeDo) (int, bool) {
	r.t.Helper()
	r.tried++
	if slices.Contains(strings.Split(os.Getenv("SYNC_HOME_SKIP"), ","), fmt.Sprint(r.tried)) {
		return -1, false // to make a story that fails shorter
	}
	when := r.clock(dev)()
	rec, err := do(r.ctx, r.devs[dev].host)
	if err != nil {
		if !homeRefused(err) {
			r.t.Fatalf("%s: %v\n%s", what, err, r.story())
		}
		return -1, false
	}
	if rec.EntryID == "" {
		return -1, false
	}
	at := len(r.steps)
	r.did[at] = rec
	r.steps = append(r.steps, homeStep{at: at, dev: dev, when: when, what: what, do: do, undoes: -1, entry: rec.EntryID})
	if os.Getenv("SYNC_HOME_TRACE") != "" {
		r.t.Logf("try %d is step %d: %c %s", r.tried, at, 'a'+dev, what)
	}
	return at, true
}

// must is on for a directed story: the app has to let it.
func (r *homeRun) must(dev int, what string, do homeDo) int {
	r.t.Helper()
	rec, err := do(r.ctx, r.devs[dev].host)
	if err != nil {
		r.t.Fatalf("device %c, %s: %v\n%s", 'a'+dev, what, err, r.story())
	}
	at := len(r.steps)
	r.did[at] = rec
	r.steps = append(r.steps, homeStep{at: at, dev: dev, when: r.clock(dev)(), what: what, do: do, undoes: -1, entry: rec.EntryID})
	return at
}

func (r *homeRun) undo(dev, at int) bool {
	r.t.Helper()
	was := r.did[at]
	_, ok := r.on(dev, fmt.Sprintf("undo %d", at), func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) { return h.Kernel.Undo(ctx, was) })
	if ok {
		r.steps[len(r.steps)-1].undoes = at
	}
	return ok
}

func (r *homeRun) story() string {
	var b strings.Builder
	for _, s := range r.steps {
		fmt.Fprintf(&b, "  %d: %s device %c: %s\n", s.at, s.when.Format("01-02 15:04"), 'a'+s.dev, s.what)
	}
	return b.String()
}

// routine is what the app does by itself when it is opened, in the order of internal/routines.
func homeRoutine(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
	var errs []error
	note := func(err error) {
		if err != nil && !homeRefused(err) {
			errs = append(errs, err)
		}
	}
	_, err := h.Budgets.ApplyStandingCovers(ctx)
	note(err)
	_, err = h.Recurring.Match(ctx)
	note(err)
	_, err = h.Recurring.PostDue(ctx)
	note(err)
	_, err = h.Workflows.RunDue(ctx)
	note(err)
	_, err = h.Accounts.RunMonthlySweep(ctx, "Sweep")
	note(err)
	_, err = h.Accounts.RunMonthlyRoundUp(ctx, "Round up")
	note(err)
	return kernel.Receipt{EntryID: "routine"}, errors.Join(errs...)
}

func (r *homeRun) open(dev int) {
	r.t.Helper()
	r.on(dev, "opens the app", homeRoutine)
}

// meet syncs all devices until nothing changes, combining when asked. It reports whether somebody was asked.
func (r *homeRun) meet(order ...int) (asked bool) {
	r.t.Helper()
	if len(order) == 0 {
		for i := range r.devs {
			order = append(order, i)
		}
	}
	for range 3 {
		for _, i := range order {
			d := r.devs[i]
			for range 6 {
				if r.breaks != nil && r.breaks.IntN(3) == 0 {
					d = r.cut(i, func(d *reviewDevice) { d.sync(r.ctx) })
				}
				st := d.sync(r.ctx)
				if st != settings.SyncConflict {
					if st != settings.SyncDone {
						r.t.Errorf("device %c: sync says %s", 'a'+i, st)
					}
					break
				}
				asked = true
				c, err := d.syncer.Conflict(r.ctx)
				d.must("conflict", err)
				for _, x := range c.CombineDrops {
					r.drops = append(r.drops, fmt.Sprintf("%c is told: %+v", 'a'+i, x))
				}
				how := settings.ResolveCombine
				if r.choose != nil {
					how = r.choose()
				}
				if r.breaks != nil && r.breaks.IntN(2) == 0 {
					d = r.cut(i, func(d *reviewDevice) { _ = d.syncer.Resolve(r.ctx, c.ID, how) })
					if how != settings.ResolveCombine { // whoever chose this knows it, and the app was closed before it could say more
						r.drops = append(r.drops, fmt.Sprintf("%c chose %s", 'a'+i, how))
					}
					if c, err = d.syncer.Conflict(r.ctx); err != nil || c.ID == "" {
						r.heard(i, d, how)
						continue
					}
				}
				if err := d.syncer.Resolve(r.ctx, c.ID, how); err != nil {
					r.t.Logf("device %c: %s says %v", 'a'+i, how, err)
				}
				r.heard(i, d, how)
			}
		}
	}
	assertReviewSame(r.t, r.devs...)
	return asked
}

// heard notes what a device says after a choice.
func (r *homeRun) heard(i int, d *reviewDevice, how settings.Resolution) {
	if st, err := d.syncer.SyncStatus(r.ctx); err == nil && st.Settled != nil && how != settings.ResolveCombine {
		for _, x := range st.Settled.Dropped {
			r.drops = append(r.drops, fmt.Sprintf("%c chose %s and hears: %+v", 'a'+i, how, x))
		}
	}
}

// cut lets the line break in the middle of what a device does, closes the app there and opens it again.
func (r *homeRun) cut(i int, do func(d *reviewDevice)) *reviewDevice {
	r.t.Helper()
	d := r.devs[i]
	d.must("save", d.keeper.Save(r.ctx))
	left := r.breaks.IntN(6)
	d.caller.setHook(func(context.Context, string) error {
		if left--; left < 0 {
			return errors.New("offline")
		}
		return nil
	})
	do(d)
	d.caller.setHook(nil)
	r.broken++
	if n := r.breaks.IntN(3); n == 0 {
		return d // the line comes back while the app is open
	} else if n == 1 {
		d.must("save", d.keeper.Save(r.ctx))
	}
	return r.reopen(i)
}

// reopen closes the app of a device as it is, and opens it again.
func (r *homeRun) reopen(i int) *reviewDevice {
	r.t.Helper()
	d := r.devs[i]
	d.syncer.Close()
	next := wrapReviewDevice(r.t, bootR2Device(r.t, r.ctx, r.srv, d.devID, r2BootOpts{disk: d.disk, ck: d.ck, jar: d.jar, now: r.clock(i)}))
	next.must("unlock", next.syncer.Unlock(r.ctx, r2Passcode))
	r.devs[i] = next
	return next
}

var homePaidAt = regexp.MustCompile(`:\d{6,}`)

var homeTimes = regexp.MustCompile(`"([a-zA-Z]*At|updated|modified|at|added|begun|time)":"[^"]*"`)

// homeBooks is every record of a household that matters, without the moments at which it was written.
func homeBooks(ds store.Dataset) map[string]string {
	out := map[string]string{}
	raw, _ := json.Marshal(ds)
	var all map[string]json.RawMessage
	_ = json.Unmarshal(raw, &all)
	for table, v := range all {
		if table == "auditEntries" || table == "schemaVersion" || table == "documents" {
			continue
		}
		var rows []map[string]any
		var kv map[string]string
		switch {
		case json.Unmarshal(v, &kv) == nil:
			for k, x := range kv {
				if out[table+"/"+k] = homeTimes.ReplaceAllString(x, `"$1":""`); k == bills.PaidKey {
					out[table+"/"+k] = homePaidAt.ReplaceAllString(x, "")
				}
			}
		case json.Unmarshal(v, &rows) == nil:
			for _, x := range rows {
				id := fmt.Sprint(x["id"], x["Id"], x["ID"])
				one, _ := json.Marshal(x)
				out[table+"/"+strings.ReplaceAll(id, "<nil>", "")] = homeTimes.ReplaceAllString(string(one), `"$1":""`)
			}
		default:
			out[table] = string(v)
		}
	}
	return out
}

// held puts what goals hold on a day in the place of their records: a purchase whose day has come is paid when
// a goal is read, whether or not that was written down.
func (r *homeRun) held(books map[string]string, h *apphost.Host) map[string]string {
	day := dateutil.CalendarDayUTC(r.first.AddDate(0, 0, r.day).Add(r.hour + slices.Max(r.skew)))
	all, err := kernel.Query(r.ctx, h.Kernel, func(q kernel.Reader) ([]domain.Goal, error) { return goalbook.All(q, day) })
	if err != nil {
		r.t.Fatal(err)
	}
	for k := range books {
		if strings.HasPrefix(k, "goals/") {
			delete(books, k)
		}
	}
	sums := map[string]int64{}
	defer func() {
		for k, v := range sums {
			if v != 0 {
				books["goals of "+k] = fmt.Sprint(v)
			}
		}
	}()
	for _, g := range all {
		var parts []string
		for _, a := range g.Allocations {
			parts = append(parts, fmt.Sprintf("has %s %d %s", a.AccountID, a.Amount.Amount, a.Amount.Currency))
		}
		for _, e := range g.Spent {
			if e.Pending {
				parts = append(parts, fmt.Sprintf("waits for %s refund %v", e.TransactionID, e.Refund))
			} else {
				parts = append(parts, fmt.Sprintf("paid %s %d of it kept %d", e.TransactionID, e.Amount.Amount, e.Kept().Amount))
			}
		}
		for _, c := range g.Contributions {
			parts = append(parts, fmt.Sprintf("in %s %d", c.ID, c.Amount.Amount))
		}
		for _, m := range g.Moves {
			parts = append(parts, fmt.Sprintf("move %s %s %d", m.Kind, m.TransactionID, m.Amount.Amount))
		}
		slices.Sort(parts)
		if !r.each && g.CategoryID != "" {
			// Which goal of a category paid which purchase is a known limit when they cannot pay for everything.
			for _, a := range g.Allocations {
				sums[g.CategoryID+" has "+a.Amount.Currency] += a.Amount.Amount
			}
			for _, e := range g.Spent {
				if !e.Pending {
					sums[g.CategoryID+" paid "+e.Kept().Currency] += e.Kept().Amount
				}
			}
			books["goals/"+g.ID] = g.Name + " " + g.CategoryID + " " + g.OwnerID
			continue
		}
		books["goals/"+g.ID] = fmt.Sprintf("%s category %s owner %s current %d: %s", g.Name, g.CategoryID, g.OwnerID, g.CurrentAmount.Amount, strings.Join(parts, "; "))
	}
	return books
}

// homeSweepRow finds the monthly transfers. Their amounts depend on what was known by then.
var homeSweepRow = regexp.MustCompile(`"desc":"(Sweep|Round up)"`)

func homeQuiet(books map[string]string) map[string]string {
	for k, v := range books {
		switch {
		case v == "{}" || v == "[]" || v == "null":
			delete(books, k)
		case homeSweepRow.MatchString(v):
			books[k] = "a monthly transfer"
		}
	}
	return books
}

func homeDiff(got, want map[string]string) (out []string) {
	got, want = homeQuiet(got), homeQuiet(want)
	for k, g := range got {
		if w, there := want[k]; !there {
			out = append(out, "only after the sync: "+k+" "+g)
		} else if w != g {
			out = append(out, "differs: "+k+"\n      sync "+g+"\n      one  "+w)
		}
	}
	for k, w := range want {
		if _, there := got[k]; !there {
			out = append(out, "only on one device: "+k+" "+w)
		}
	}
	slices.Sort(out)
	return out
}

// alone lets one device do the steps in an order.
func (r *homeRun) alone(steps []homeStep) (map[string]string, []string) {
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		r.t.Fatal(err)
	}
	now, tick := r.first, 0
	app.SetClock(func() time.Time { tick++; return now.Add(time.Duration(tick) * time.Millisecond) })
	if err := app.ImportJSON(r.since); err != nil {
		r.t.Fatal(err)
	}
	h, err := apphost.New(app, apphost.Options{})
	if err != nil {
		r.t.Fatal(err)
	}
	did, refused := map[int]kernel.Receipt{}, []string(nil)
	for _, s := range steps {
		now = s.when
		var err error
		if s.undoes >= 0 {
			if was, ok := did[s.undoes]; ok {
				did[s.at], err = h.Kernel.Undo(r.ctx, was)
			} else {
				err = kernel.ErrNotFound
			}
		} else {
			did[s.at], err = s.do(r.ctx, h)
		}
		if err != nil {
			delete(did, s.at)
			refused = append(refused, fmt.Sprintf("%d %s: %v", s.at, s.what, err))
		}
	}
	raw, err := app.ExportJSON()
	if err != nil {
		r.t.Fatal(err)
	}
	ds, err := store.Import(raw)
	if err != nil {
		r.t.Fatal(err)
	}
	return r.held(homeBooks(ds), h), refused
}

// asOne holds the household against one device that did everything that is still in Activity.
func (r *homeRun) asOne() []string {
	ds := r.devs[0].data()
	here := map[string]bool{"routine": true}
	for _, e := range ds.AuditEntries {
		here[e.ID] = true
	}
	var kept []homeStep
	for _, s := range r.steps {
		if here[s.entry] {
			kept = append(kept, s)
		}
	}
	same := map[string]bool{}
	for _, s := range kept {
		same[s.what] = true
	}
	for _, s := range r.steps {
		if id, removed := strings.CutPrefix(s.what, "remove "); removed { // what its own device removes later is no loss
			for _, before := range r.steps[:s.at] {
				if before.dev == s.dev && strings.HasPrefix(before.what, "edit "+id+" ") {
					same[before.what] = true
				}
			}
		}
	}
	for _, s := range r.steps {
		if !here[s.entry] && !same[s.what] {
			r.missing = append(r.missing, s.what)
		}
	}
	defer func() { // the app may have booked it as well
		r.missing = slices.DeleteFunc(r.missing, func(what string) bool { return strings.HasPrefix(what, "pay bill r") })
	}()
	if r.again {
		for i := range r.devs {
			_, err := homeRoutine(r.ctx, r.devs[i].host)
			r.devs[i].must("open the app", err)
			r.meet()
		}
		ds = r.devs[0].data()
	}
	got := r.held(homeBooks(ds), r.devs[0].host)
	by := func(cmp func(a, b homeStep) int) []homeStep {
		out := slices.Clone(kept)
		slices.SortStableFunc(out, cmp)
		return out
	}
	if len(r.missing) > 0 {
		r.t.Logf("given up: %v", r.missing)
	}
	var best []string
	orders := [][]homeStep{kept, by(func(a, b homeStep) int { return a.when.Compare(b.when) })}
	for _, devs := range homeDevOrders(len(r.devs)) {
		orders = append(orders, by(func(a, b homeStep) int { return slices.Index(devs, a.dev) - slices.Index(devs, b.dev) }))
	}
	for i, order := range orders {
		if r.again {
			order = slices.Clone(order)
			for _, skew := range r.skew { // as the devices do, one after another and each with its clock
				order = append(order, homeStep{at: -1, undoes: -1, what: "opens the app at the end", do: homeRoutine, when: r.first.AddDate(0, 0, r.day).Add(r.hour + skew)})
			}
		}
		want, refused := r.alone(order)
		diff := r.allowed(homeDiff(got, want), refused)
		if len(diff) == 0 {
			return nil
		}
		r.otherStory(refused)
		for _, x := range refused {
			diff = append(diff, "refused on one device: "+x)
		}
		if os.Getenv("SYNC_HOME_TRACE") != "" {
			r.t.Logf("order %d of %d:\n    %s", i, len(orders), strings.Join(diff, "\n    "))
		}
		if i == 0 || len(diff) < len(best) {
			best = diff
		}
	}
	return best
}

// withoutAWord tells of the commands that were given up although nobody was told. One that makes no difference on its own
// device is no loss, such as money set aside for a goal that the same person deletes afterwards.
func (r *homeRun) withoutAWord() []string {
	if len(r.missing) == 0 || len(r.drops) > 0 {
		return nil
	}
	var lost []string
	for dev := range r.devs {
		does := slices.DeleteFunc(slices.Clone(r.steps), func(s homeStep) bool { return s.dev != dev })
		books, _ := r.alone(does)
		for _, s := range slices.Clone(does) {
			if !slices.Contains(r.missing, s.what) {
				continue
			}
			rest := slices.DeleteFunc(slices.Clone(does), func(x homeStep) bool { return x.at == s.at })
			if without, _ := r.alone(rest); len(homeDiff(books, without)) > 0 {
				lost = append(lost, s.what)
			} else {
				does = rest
			}
		}
	}
	if len(lost) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("gone without a word: %v", lost)}
}

var (
	homeDate    = regexp.MustCompile(`"date":"[^"]*"`)
	homePressed = regexp.MustCompile(` pay bill (\w+) due (\d\d-\d\d)`)
)

// allowed takes out of the differences what is right although one device does it in another way.
func (r *homeRun) allowed(diff, refused []string) (out []string) {
	sameButDate := func(x string) bool {
		sync, one, both := strings.Cut(x, "\n      one  ")
		_, sync, _ = strings.Cut(sync, "\n      sync ")
		return both && homeDate.ReplaceAllString(sync, "") == homeDate.ReplaceAllString(one, "")
	}
	told := true
	for i := range r.devs {
		told = told && strings.Contains(r.paidTwice(i), " "+string(settings.TwiceSpare))
	}
	var pays []string // the payments of bills that somebody pressed Pay for, when the app had booked them on one device
	for _, x := range refused {
		of := homePressed.FindStringSubmatch(x)
		if of == nil {
			continue
		}
		for year := r.first.Year(); year <= r.first.Year()+1; year++ {
			if due, err := time.Parse("2006-01-02", fmt.Sprintf("%d-%s", year, of[2])); err == nil {
				pays = append(pays, transfer.RowID(bills.BookingID(of[1], due), "transaction"))
			}
		}
	}
	for _, x := range diff {
		switch {
		case told && strings.HasPrefix(x, "only after the sync: ") && strings.HasSuffix(x, " a monthly transfer"):
			// It moved spare money that one device would have moved for the other month, and everybody was told.
		case sameButDate(x) && slices.ContainsFunc(pays, func(id string) bool { return strings.Contains(x, id) }):
			// Somebody pressed Pay before the day came: the payment has that day, in whatever order the devices are taken.
		default:
			out = append(out, x)
		}
	}
	return out
}

// otherStory notes why one device cannot do what the devices did apart. These are questions of meaning and not of money:
// what comes out has a test of its own, or is the same with one word more.
func (r *homeRun) otherStory(refused []string) {
	if r.undonePaymentStays() {
		r.unlike = "one paid a bill and took that back, and the other one paid it: TestAPaymentThatOneDeletedAndTheOtherMade"
	}
	merged := map[string]string{}
	for _, s := range r.steps {
		if strings.HasPrefix(s.what, "remove transfer-") && slices.ContainsFunc(r.steps[:s.at], func(x homeStep) bool {
			return x.dev == s.dev && strings.HasPrefix(x.what, "pay bill ")
		}) && slices.ContainsFunc(r.steps, func(x homeStep) bool {
			return x.dev != s.dev && (strings.HasPrefix(x.what, "pay bill ") || strings.Contains(x.what, " to the loan "))
		}) {
			r.unlike = "one paid a bill and deleted that, and the other one paid it: TestAPaymentThatOneDeletedAndTheOtherMade"
		}
	}
	for _, s := range r.steps {
		var from, into string
		if n, _ := fmt.Sscanf(s.what, "merge %s into %s", &from, &into); n == 2 {
			if was, twice := merged[from]; twice && was != into {
				r.unlike = "a category was merged into two others"
			}
			merged[from] = into
		}
	}
	if slices.ContainsFunc(r.missing, func(x string) bool { return strings.HasPrefix(x, "pay bill ") }) {
		r.unlike = "a payment made with Pay stays, and the history says that the app booked it"
	}
	for _, x := range refused {
		if strings.Contains(x, " comes back for ") {
			r.unlike = "money back was entered for a purchase that the other device removed or changed"
		}
		if strings.Contains(x, "transactions.problem.linkTaken") {
			r.unlike = "two devices linked money back to one purchase"
		} else if strings.Contains(x, "transactions.problem.category") && len(merged) > 0 {
			r.unlike = "a payment in a category that the other device had merged"
		}
	}
	for _, s := range r.steps {
		if _, of, links := strings.Cut(s.what, "link money back "); links && slices.ContainsFunc(r.steps, func(x homeStep) bool {
			return x.dev != s.dev && strings.HasPrefix(x.what, "edit "+of[strings.LastIndex(of, " ")+1:]+" to cost ")
		}) {
			r.unlike = "the price of a purchase changed while the other device linked money back to it"
		}
		_, of, back := strings.Cut(s.what, " comes back for ")
		if back && slices.ContainsFunc(r.steps, func(x homeStep) bool {
			return strings.HasPrefix(x.what, "edit "+of+" to be for ") || strings.HasPrefix(x.what, "merge ") && (x.dev != s.dev || slices.Contains(r.missing, x.what))
		}) {
			r.unlike = "money back was entered with the category that its purchase had on that device"
		}
	}
}

// undonePaymentStays reports whether a device took back the payment of a due date that is paid all the same, because
// another device had paid it too.
func (r *homeRun) undonePaymentStays() bool {
	ds := r.devs[0].data()
	by := map[string]int{}
	for _, s := range r.steps {
		by[s.entry] = s.dev
	}
	return slices.ContainsFunc(ds.AuditEntries, func(undo auditlog.Entry) bool {
		dev, known := by[undo.ID]
		return known && len(undo.Undoes) > 0 && slices.ContainsFunc(undo.Changes, func(c auditlog.RecordChange) bool {
			_, _, booked := bills.BookedOf(c.ID)
			return booked && c.Removed() && ds.KV[c.ID] != "" && slices.ContainsFunc(ds.AuditEntries, func(e auditlog.Entry) bool {
				maker, known := by[e.ID]
				return (!known || maker != dev) && slices.ContainsFunc(e.Changes, func(x auditlog.RecordChange) bool { return x.Table == c.Table && x.ID == c.ID && x.Added() })
			})
		})
	})
}

// homeDevOrders are all orders of n devices.
func homeDevOrders(n int) [][]int {
	if n == 0 {
		return [][]int{{}}
	}
	var out [][]int
	for _, less := range homeDevOrders(n - 1) {
		for at := range n {
			out = append(out, slices.Insert(slices.Clone(less), at, n-1))
		}
	}
	return out
}

// homeBalance is what an account holds, from its rows alone.
func homeBalance(ds store.Dataset, account string) int64 {
	var sum int64
	for _, a := range ds.Accounts {
		if a.ID == account {
			sum = a.OpeningBalance.Amount
		}
	}
	for _, x := range ds.Transactions {
		if x.AccountID == account {
			sum += x.Amount.Amount
		}
	}
	return sum
}

// homePaid lists the payments of an account since a day, by amount.
func homePaid(ds store.Dataset, account string, since time.Time) (out []string) {
	for _, x := range ds.Transactions {
		if x.AccountID == account && !x.Date.Before(since) {
			out = append(out, fmt.Sprintf("%s %d %q %s", x.Date.Format("01-02"), x.Amount.Amount, x.Desc+x.Payee, x.Source))
		}
	}
	slices.Sort(out)
	return out
}

func (r *homeRun) dupes(dev int) (out []string) {
	page, err := r.devs[dev].host.Duplicates.Page(r.ctx, duplicates.View{})
	r.devs[dev].must("duplicates", err)
	for _, g := range append(slices.Clone(page.Likely), page.Unclear...) {
		out = append(out, fmt.Sprintf("%s %d (%v)", g.Name, g.Amount.Amount, g.Why))
	}
	return out
}

func (r *homeRun) goalsOf(dev int) map[string]string {
	return r.held(map[string]string{}, r.devs[dev].host)
}

// homeLoan are the entries of a loan.
func (r *homeRun) loanRows(dev int) (out []string) {
	for _, x := range r.devs[dev].data().Transactions {
		if x.AccountID == "loan" {
			out = append(out, fmt.Sprintf("%s %d %s", x.Date.Format("01-02"), x.Amount.Amount, x.Desc))
		}
	}
	slices.Sort(out)
	return out
}

// likeOne fails when the household is not what one device has, or when something went without a word.
func (r *homeRun) likeOne(asked bool) {
	r.t.Helper()
	r.missing = nil
	diff := r.asOne()
	diff = append(diff, r.withoutAWord()...)
	if len(diff) > 0 {
		r.t.Errorf("asked %v %v\n%s    %s", asked, r.drops, r.story(), strings.Join(diff[:min(len(diff), 12)], "\n    "))
	}
}

// homeStory tells a story that every device begins at noon of 11 September 2026.
func homeStory(t *testing.T, name string, devices int, tell func(r *homeRun)) {
	homeStoryAt(t, name, make([]time.Duration, devices), tell)
}

// homeStoryAt is homeStory with clocks that are apart.
func homeStoryAt(t *testing.T, name string, skew []time.Duration, tell func(r *homeRun)) {
	t.Run(name, func(t *testing.T) {
		t.Parallel()
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			first := time.Date(2026, 9, 11, 0, 0, 0, 0, time.UTC)
			account := "home-" + strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(name), "-"), "-")
			tell(homeNew(t, ctx, account, first, homeHouse(t, first), skew...))
		})
	})
}

// undoOnActivity undoes a step on the page Activity.
func (r *homeRun) undoOnActivity(dev, at int) {
	r.t.Helper()
	r.must(dev, "undo on Activity "+r.steps[at].what, homeActivity(r.steps[at].entry))
}

func homeBuy(id, account, cur, category string, amount int64, day time.Time) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		return h.Transactions.Add(ctx, transactions.Draft{ID: id, Amount: homeAmount(amount, cur), Payee: "Shop " + id, CategoryID: category, AccountID: account, Day: day})
	}
}

func homeEdit(id string, change func(*transactions.Draft)) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		f, err := h.Transactions.Form(ctx, id, transactions.Seed{})
		if err != nil {
			return kernel.Receipt{}, err
		}
		change(&f.Edit.Draft)
		return h.Transactions.Edit(ctx, f.Edit)
	}
}

func homeRemove(id string) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		refs, err := h.Transactions.Refs(ctx, []string{id})
		if err != nil || len(refs) == 0 {
			return kernel.Receipt{}, errors.Join(err, kernel.ErrNotFound)
		}
		return h.Transactions.Remove(ctx, refs)
	}
}

func homeMove(id, from, cur, to string, amount int64, received *money.Money, day time.Time) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		out, err := h.Accounts.Transfer(ctx, accounts.Transfer{ID: id, FromAccountID: from, ToAccountID: to, Amount: money.New(amount, cur), Received: received, Day: day})
		return out.Receipt, err
	}
}

// errPaidAlready says that Pay did nothing. The page says it to the person as well.
var errPaidAlready = errors.New("the due date is paid already")

func homePay(bill string, due time.Time, amount money.Money, on time.Time) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		out, err := h.Recurring.Pay(ctx, recurring.Payment{ID: bill, Due: due, Amount: amount, On: on})
		if err == nil && out.Already {
			err = errPaidAlready
		}
		return out.Receipt, err
	}
}

func homeBudget(id string, day func(*apphost.Host) time.Time, change func(*budgets.Draft)) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		f, err := h.Budgets.Form(ctx, id, day(h))
		if err != nil {
			return kernel.Receipt{}, err
		}
		change(&f.Draft)
		return h.Budgets.Edit(ctx, budgets.Edit{Draft: f.Draft, Stamp: f.Stamp})
	}
}

func homeToday(h *apphost.Host) time.Time { return h.Kernel.Now() }

// activity is homeActivity, and notes when one device takes back more with it, or cannot: it knows of later changes that
// the other device did not have.
func (r *homeRun) activity(entry string) homeDo {
	also := -1
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		plan, err := h.Activity.Plan(ctx, entry)
		if err != nil {
			return kernel.Receipt{}, err
		}
		if also < 0 {
			also = len(plan.Also)
		} else if also != len(plan.Also) || plan.Blocked != activity.NotBlocked {
			r.unlike = "an undo on Activity takes back more on one device"
		}
		return h.Activity.Undo(ctx, entry, plan.Stamp)
	}
}

// homeActivity undoes an older change on the page Activity.
func homeActivity(entry string) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		plan, err := h.Activity.Plan(ctx, entry)
		if err != nil {
			return kernel.Receipt{}, err
		}
		return h.Activity.Undo(ctx, entry, plan.Stamp)
	}
}

func homeMerge(from, into string) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		stamp, err := kernel.Query(ctx, h.Kernel, func(q kernel.Reader) (kernel.Stamp, error) { return kernel.StampOf(q, kernel.Categories, from) })
		if err != nil {
			return kernel.Receipt{}, err
		}
		out, err := h.Categories.Merge(ctx, categories.Merge{FromID: from, Stamp: stamp, Into: categories.MergeTarget{ID: into}})
		return out.Receipt, err
	}
}

func homeLink(purchase, refund string) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		refs, err := h.Transactions.Refs(ctx, []string{purchase})
		if err != nil || len(refs) == 0 {
			return kernel.Receipt{}, errors.Join(err, kernel.ErrNotFound)
		}
		return h.Transactions.Link(ctx, transactions.Link{Transaction: refs[0], Kind: transactions.LinkRefund, RecordID: refund})
	}
}

func homeAside(id, goal, account, cur string, amount int64) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		out, err := h.Goals.SetAside(ctx, goals.SetAside{ID: id, GoalID: goal, AccountID: account, Amount: homeAmount(amount, cur), Day: h.Kernel.Now()})
		return out.Receipt, err
	}
}

func homeOut(id, goal, account, cur string, amount int64) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		return h.Goals.TakeOut(ctx, goals.TakeOut{ID: id, GoalID: goal, AccountID: account, Amount: homeAmount(amount, cur)})
	}
}

func homeBack(id, of string, amount int64, day time.Time) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		f, err := h.Transactions.Form(ctx, of, transactions.Seed{})
		if err != nil {
			return kernel.Receipt{}, err
		}
		d := f.Edit.Draft
		if d.Amount == nil {
			return kernel.Receipt{}, kernel.ErrNotFound
		}
		return h.Transactions.Add(ctx, transactions.Draft{ID: id, Amount: homeAmount(amount, d.Amount.Currency), Payee: "Back " + id, CategoryID: d.CategoryID, AccountID: d.AccountID, Day: day, ComesIn: true, MoneyBack: true})
	}
}

func homeSplit(id, second string) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		f, err := h.Transactions.SplitForm(ctx, id)
		if err != nil {
			return kernel.Receipt{}, err
		}
		cur := f.Amount.Currency
		if f.Amount.Amount <= 333 || f.IsSplit {
			return kernel.Receipt{}, kernel.ErrNotFound
		}
		f.Split.ByShare = false
		f.Split.Lines = []transactions.SplitLine{{ID: "l1", CategoryID: "c0", Amount: homeAmount(f.Amount.Amount-333, cur)}, {ID: "l2", CategoryID: second, Amount: homeAmount(333, cur)}}
		return h.Transactions.Split(ctx, f.Split)
	}
}

func homeCover(from, to string, cents int64) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		if from == to {
			return kernel.Receipt{}, kernel.ErrNotFound
		}
		stamp, err := kernel.Query(ctx, h.Kernel, func(q kernel.Reader) (kernel.Stamp, error) { return kernel.StampOf(q, kernel.Budgets, to) })
		if err != nil {
			return kernel.Receipt{}, err
		}
		return h.Budgets.Cover(ctx, budgets.Cover{Day: h.Kernel.Now(), Moves: []budgets.Move{{ToID: to, Stamp: stamp, From: map[string]money.Money{from: money.New(cents, "USD")}}}})
	}
}
