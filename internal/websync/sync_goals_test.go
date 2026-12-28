// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// What a goal holds follows from the purchases of its category, from their refunds, and from the days that
// pass without anybody doing anything. Two devices without a connection each work that out for themselves.
// After a sync a goal holds what it holds on one device where somebody did the same in some order: the work
// of every day in the order it was done on its device, and that of the two devices in any order.

// fundsParty is a household where goals are worked with: a device that syncs, or one that does it all alone.
type fundsParty struct {
	host *apphost.Host
	app  *appstate.App
	did  map[int]kernel.Receipt
}

// fundsStep is one thing that somebody did on a device on a day.
type fundsStep struct {
	at, device, day int
	what            string
	do              func(ctx context.Context, p *fundsParty) (kernel.Receipt, error)
	undoes          int    // the step this takes back, or -1
	about           string // the payment it is about, if any
	entry           string // in Activity of the device
}

func fundsRef(ctx context.Context, p *fundsParty, id string) (transactions.Ref, error) {
	refs, err := p.host.Transactions.Refs(ctx, []string{id})
	if err == nil && len(refs) == 0 {
		err = kernel.ErrNotFound
	}
	if err != nil {
		return transactions.Ref{}, err
	}
	return refs[0], nil
}

type fundsDo = func(ctx context.Context, p *fundsParty) (kernel.Receipt, error)

func fundsBuy(id, category string, cents int64, day time.Time) fundsDo {
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		return p.host.Transactions.Add(ctx, transactions.Draft{ID: id, Amount: booksUSD(cents), Payee: "Shop " + id, CategoryID: category, AccountID: "chk", Day: day})
	}
}

func fundsMoneyBack(id, category string, cents int64, day time.Time) fundsDo {
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		return p.host.Transactions.Add(ctx, transactions.Draft{ID: id, Amount: booksUSD(cents), Payee: "Back " + id, CategoryID: category, AccountID: "chk", Day: day, ComesIn: true, MoneyBack: true})
	}
}

func fundsRemove(id string) fundsDo {
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		ref, err := fundsRef(ctx, p, id)
		if err != nil {
			return kernel.Receipt{}, err
		}
		return p.host.Transactions.Remove(ctx, []transactions.Ref{ref})
	}
}

func fundsEdit(id string, change func(*transactions.Draft)) fundsDo {
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		form, err := p.host.Transactions.Form(ctx, id, transactions.Seed{})
		if err != nil {
			return kernel.Receipt{}, err
		}
		change(&form.Edit.Draft)
		return p.host.Transactions.Edit(ctx, form.Edit)
	}
}

// fundsLink links a refund to a purchase, or takes the link away. The app says how much of the purchase can still
// come back, and that is what the person saves. On one device the same is saved again.
func fundsLink(purchase, refund string, link bool) fundsDo {
	var saved *domain.TxnLink
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		if saved != nil {
			return p.host.Kernel.Do(ctx, kernel.Command{Name: "test.link", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
				for _, id := range saved.TxnIDs {
					if _, err := kernel.Require(tx, kernel.Transactions, id); err != nil {
						return err
					}
				}
				if _, there, err := kernel.Get(tx, kernel.TxnLinks, saved.ID); err != nil || there {
					return cmp.Or(err, kernel.ErrConflict)
				}
				return kernel.Put(tx, kernel.TxnLinks, *saved)
			}})
		}
		ref, err := fundsRef(ctx, p, purchase)
		if err != nil {
			return kernel.Receipt{}, err
		}
		what := transactions.Link{Transaction: ref, Kind: transactions.LinkRefund, RecordID: refund}
		if !link {
			return p.host.Transactions.Unlink(ctx, what)
		}
		receipt, err := p.host.Transactions.Link(ctx, what)
		for _, c := range receipt.Changes {
			if err == nil && c.Table == kernel.TxnLinks.Table() && c.After != nil {
				saved = new(domain.TxnLink)
				err = json.Unmarshal(c.After, saved)
			}
		}
		return receipt, err
	}
}

func fundsDeposit(id, goal string, cents int64, day time.Time) fundsDo {
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		aside, err := p.host.Goals.SetAside(ctx, goals.SetAside{ID: id, GoalID: goal, AccountID: "sav", Amount: booksUSD(cents), Day: day})
		return aside.Receipt, err
	}
}

func fundsTakeOut(id, goal string, cents int64) fundsDo {
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		return p.host.Goals.TakeOut(ctx, goals.TakeOut{ID: id, GoalID: goal, AccountID: "sav", Amount: booksUSD(cents)})
	}
}

func fundsRename(goal, name string) fundsDo {
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		form, err := p.host.Goals.Goal(ctx, goal)
		if err != nil {
			return kernel.Receipt{}, err
		}
		form.Form.Name = name
		return p.host.Goals.Edit(ctx, goals.Edit(form.Form))
	}
}

func fundsDelete(goal string) fundsDo {
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		freed, err := p.host.Goals.Remove(ctx, goal)
		return freed.Receipt, err
	}
}

// fundsUndo takes a step back, or puts it back when that step was an Undo itself.
func fundsUndo(at int) fundsDo {
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		was, ok := p.did[at]
		if !ok {
			return kernel.Receipt{}, kernel.ErrNotFound
		}
		return p.host.Kernel.Undo(ctx, was)
	}
}

// fundsAsBefore makes the payments and links that a command changed what they were, without its Undo. When it
// undid that somebody took money out of a goal or set some aside, that is done again, and when it did so, that is
// turned round.
func (r *fundsRun) fundsAsBefore(was fundsStep, receipt kernel.Receipt) fundsDo {
	if was.undoes >= 0 {
		if first := r.step(was.undoes); first.about == "" && first.undoes < 0 {
			return first.do
		}
	}
	var goal string
	var cents int64
	if n, _ := fmt.Sscanf(was.what, "set %d aside for %s", &cents, &goal); n == 2 {
		return fundsTakeOut(fmt.Sprintf("back-%d", was.at), goal, cents)
	}
	if n, _ := fmt.Sscanf(was.what, "take %d out of %s", &cents, &goal); n == 2 {
		return fundsDeposit(fmt.Sprintf("back-%d", was.at), goal, cents, r.first)
	}
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		return p.host.Kernel.Do(ctx, kernel.Command{Name: "test.asBefore", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			for _, c := range receipt.Changes {
				var err error
				switch c.Table {
				case kernel.Transactions.Table():
					err = fundsPut(tx, kernel.Transactions, c)
				case kernel.Accounts.Table():
					err = fundsPut(tx, kernel.Accounts, c)
				case kernel.TxnLinks.Table():
					err = fundsPut(tx, kernel.TxnLinks, c)
				}
				if err != nil {
					return err
				}
			}
			return nil
		}})
	}
}

func fundsPut[T any](tx *kernel.Tx, in kernel.Collection[T], c kernel.Change) error {
	if c.Before == nil {
		_, err := kernel.Delete(tx, in, c.ID)
		return err
	}
	var v T
	if err := json.Unmarshal(c.Before, &v); err != nil {
		return err
	}
	return kernel.Put(tx, in, v)
}

// fundsRun is a household with two devices whose clocks show the same day.
type fundsRun struct {
	t       *testing.T
	ctx     context.Context
	devs    []*reviewDevice
	parties []*fundsParty
	first   time.Time
	today   int
	since   []byte      // the household when both had the same
	from    int         // the day of since
	before  []fundsStep // what was done until then
	steps   []fundsStep // and after it
	did     map[int]kernel.Receipt
	next    int
	asked   int
	inAll   int // how often only the sums could be held against one device
	// held says what the two devices and one device have to have alike, see fundsHeld.
	held func(ctx context.Context, h *apphost.Host, today time.Time, together bool) (string, error)
}

func (r *fundsRun) date(day int) time.Time { return r.first.AddDate(0, 0, day) }

func (r *fundsRun) clock() time.Time {
	r.next++
	return r.date(r.today).Add(12*time.Hour + time.Duration(r.next)*time.Millisecond)
}

// newFundsRun starts with two goals that pay for c1, the first with 100 dollars and the second with 60, and one
// with 80 that pays for c2.
func newFundsRun(t *testing.T, ctx context.Context, name string) *fundsRun {
	ds, err := store.Import(seedReviewHousehold(t, 5, 0))
	if err != nil {
		t.Fatal(err)
	}
	ds.Goals = nil
	first := reviewDay(0)
	for i, g := range []struct {
		category string
		has      int64
	}{{"c1", 100_00}, {"c1", 60_00}, {"c2", 80_00}, {"", 10_00}} {
		goal := domain.Goal{ID: fmt.Sprintf("f%d", i), Name: fmt.Sprintf("Fund %d", i), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
			TargetAmount: usd(9000_00), CurrentAmount: usd(0), CategoryID: g.category, IsSinkingFund: g.category != "", Priority: i + 1,
			TargetDate: first.AddDate(0, 0, 400), Allocations: []domain.GoalAllocation{{AccountID: "sav", Amount: usd(g.has)}}}
		ds.Goals = append(ds.Goals, goal)
	}
	return newPairRun(t, ctx, name, first, ds, fundsHeld)
}

// newPairRun starts two devices with a household.
func newPairRun(t *testing.T, ctx context.Context, name string, first time.Time, ds store.Dataset, held func(context.Context, *apphost.Host, time.Time, bool) (string, error)) *fundsRun {
	r := &fundsRun{t: t, ctx: ctx, first: first, did: map[int]kernel.Receipt{}, held: held}
	raw, err := store.Export(ds)
	if err != nil {
		t.Fatal(err)
	}
	srv := newR2ServerWay(t, false)
	for i := range 2 {
		d := bootR2Device(t, ctx, srv, fmt.Sprintf("%s-%c", name, 'a'+i), r2BootOpts{setPasscode: true, now: r.clock})
		if i == 0 {
			if err := d.app.ImportJSON(raw); err != nil {
				t.Fatal(err)
			}
			d.signInAndStart(ctx, srv, name, true, "")
		} else {
			d.signInAndStart(ctx, srv, name, false, r2ServerWorkspaceID(t, ctx, r.devs[0].r2Device))
		}
		dev := wrapReviewDevice(t, d)
		r.devs = append(r.devs, dev)
		r.parties = append(r.parties, &fundsParty{host: dev.host, app: dev.app, did: r.did})
	}
	reviewSettleAll(ctx, r.devs...)
	r.begin()
	return r
}

// begin is a moment in which both devices have the same.
func (r *fundsRun) begin() {
	r.t.Helper()
	assertReviewSame(r.t, r.devs...)
	raw, err := r.devs[0].app.ExportJSON()
	r.devs[0].must("export", err)
	r.since, r.from = raw, r.today
	r.before, r.steps = append(r.before, r.steps...), nil
}

// on does something on a device and reports whether the app let it.
func (r *fundsRun) on(device int, what string, do fundsDo) (step int, ok bool) {
	r.t.Helper()
	receipt, err := do(r.ctx, r.parties[device])
	if err != nil || receipt.EntryID == "" {
		if err != nil && !fundsRefused(err) {
			r.t.Fatalf("%s: %v\n%s", what, err, r.story(nil))
		}
		return 0, false
	}
	at := len(r.before) + len(r.steps)
	r.did[at] = receipt
	r.steps = append(r.steps, fundsStep{at: at, device: device, day: r.today, what: what, do: do, undoes: -1, about: fundsAbout(what), entry: receipt.EntryID})
	return at, true
}

func (r *fundsRun) step(at int) fundsStep {
	return slices.Concat(r.before, r.steps)[at]
}

func (r *fundsRun) undo(device, at int) {
	r.t.Helper()
	if _, ok := r.on(device, fmt.Sprintf("undo %d", at), fundsUndo(at)); ok {
		r.steps[len(r.steps)-1].undoes = at
	}
}

func (r *fundsRun) story(kept map[int]bool) string {
	var out strings.Builder
	for _, s := range r.before {
		fmt.Fprintf(&out, "  %d: day %d, device %c: %s (before both met)\n", s.at, s.day, 'a'+s.device, s.what)
	}
	for _, s := range r.steps {
		gone := ""
		if kept != nil && !kept[s.at] {
			gone = " (given up)"
		}
		fmt.Fprintf(&out, "  %d: day %d, device %c: %s%s\n", s.at, s.day, 'a'+s.device, s.what, gone)
	}
	return out.String() + fmt.Sprintf("  today is day %d\n", r.today)
}

// fundsHeld is what the goals of a household hold on a day, and which purchase took what. With together, the
// goals of one category count as one.
func fundsHeld(ctx context.Context, h *apphost.Host, today time.Time, together bool) (string, error) {
	all, err := kernel.Query(ctx, h.Kernel, func(q kernel.Reader) ([]domain.Goal, error) { return goalbook.All(q, today) })
	if err != nil {
		return "", err
	}
	var out strings.Builder
	if together {
		has, paid, took := map[string]int64{}, map[string]int64{}, map[string]int64{}
		for _, g := range all {
			has[g.CategoryID] += g.CurrentAmount.Amount + g.AllocatedMinor()
			for _, e := range g.Spent {
				paid[g.CategoryID] += e.Kept().Amount
				took[e.TransactionID+" for "+g.CategoryID] += e.Kept().Amount
			}
		}
		fmt.Fprintf(&out, "    together %v, paid %v\n    of that %v\n", has, paid, took)
		return out.String(), nil
	}
	for _, g := range all {
		fmt.Fprintf(&out, "    %s for %q: %d", g.ID, g.CategoryID, g.CurrentAmount.Amount)
		aside := slices.Clone(g.Allocations)
		slices.SortFunc(aside, func(a, b domain.GoalAllocation) int { return strings.Compare(a.AccountID, b.AccountID) })
		for _, a := range aside {
			fmt.Fprintf(&out, ", %s %d", a.AccountID, a.Amount.Amount)
		}
		var spent []string
		for _, e := range g.Spent {
			text := fmt.Sprintf("%s took %d kept %d", e.TransactionID, e.Amount.Amount, e.Kept().Amount)
			if e.Pending {
				text = fmt.Sprintf("%s waits for %s, refund %v", e.TransactionID, e.Day.Format("01-02"), e.Refund)
			}
			spent = append(spent, text)
		}
		slices.Sort(spent)
		out.WriteString("; " + strings.Join(spent, ", ") + "\n")
	}
	return out.String(), nil
}

// fundsOrders gives orders of the steps in which each device keeps its own. With days, the days go by.
func fundsOrders(steps []fundsStep, days bool, most int) (out [][]fundsStep) {
	var a, b []fundsStep
	for _, s := range steps {
		if s.device == 0 {
			a = append(a, s)
		} else {
			b = append(b, s)
		}
	}
	var walk func(done, a, b []fundsStep)
	walk = func(done, a, b []fundsStep) {
		if len(out) >= most {
			return
		}
		if len(a)+len(b) == 0 {
			out = append(out, slices.Clone(done))
			return
		}
		if len(a) > 0 && (len(b) == 0 || !days || a[0].day <= b[0].day) {
			walk(append(slices.Clone(done), a[0]), a[1:], b)
		}
		if len(b) > 0 && (len(a) == 0 || !days || b[0].day <= a[0].day) {
			walk(append(slices.Clone(done), b[0]), a, b[1:])
		}
	}
	walk(nil, a, b)
	return out
}

// fundsShuffled gives orders of the steps in which only those keep theirs that are about the same payment, or about
// the same step.
func fundsShuffled(steps []fundsStep, most int) (out [][]fundsStep) {
	names := func(s fundsStep) (all []string) {
		all = append(all, fmt.Sprint(s.at), fmt.Sprint(max(s.undoes, s.at)))
		for _, word := range strings.Fields(strings.ReplaceAll(strings.ReplaceAll(s.what, ",", " "), ":", " ")) {
			if (word[0] == 'p' || word[0] == 'm') && strings.Contains(word, "-") {
				all = append(all, word)
			}
		}
		return all
	}
	about := map[int][]string{}
	for _, s := range steps {
		about[s.at] = names(s)
		if s.undoes >= 0 {
			about[s.at] = append(about[s.at], about[s.undoes]...)
		}
	}
	rng := rand.New(rand.NewPCG(1, 2))
	for range most {
		left, order := slices.Clone(steps), []fundsStep(nil)
		for len(left) > 0 {
			i := rng.IntN(len(left))
			for j := 0; j < i; j++ {
				if slices.ContainsFunc(about[left[j].at], func(n string) bool { return slices.Contains(about[left[i].at], n) }) {
					i, j = j, -1
				}
			}
			order, left = append(order, left[i]), slices.Delete(left, i, i+1)
		}
		out = append(out, order)
	}
	return out
}

// fundsAbout returns the first payment that a description names.
func fundsAbout(what string) string {
	for _, word := range strings.Fields(strings.ReplaceAll(what, ",", " ")) {
		if (word[0] == 'p' || word[0] == 'm') && strings.Contains(word, "-") {
			return word
		}
	}
	return ""
}

func withoutUndone(steps []fundsStep) []fundsStep {
	out := slices.Clone(steps)
	for i := len(out) - 1; i >= 0; i-- {
		if i >= len(out) || out[i].undoes < 0 {
			continue
		}
		if at := slices.IndexFunc(out, func(s fundsStep) bool { return s.at == out[i].undoes }); at >= 0 {
			out = slices.Delete(slices.Delete(out, i, i+1), at, at+1)
		}
	}
	return out
}

// fundsRefused reports that the app did not let somebody do something, and that nothing changed.
func fundsRefused(err error) bool {
	return errors.Is(err, kernel.ErrInvalid) || errors.Is(err, kernel.ErrNotFound) || errors.Is(err, kernel.ErrConflict)
}

// alone does steps on one device and says what the goals hold then. What cannot be done after a step of the
// other device, such as a link to a payment that is gone, is left out there; the sync takes it away. With again, a
// payment that an Undo brings back is one that is entered again, which goals pay with what they have by then. With
// early, a step that comes before older ones of the other device is done on their day, and not they on its day.
func (r *fundsRun) alone(steps []fundsStep, together, again, early bool) (string, error) {
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		return "", err
	}
	day, tick := r.from, 0
	app.SetClock(func() time.Time {
		tick++
		return r.date(day).Add(12*time.Hour + time.Duration(tick)*time.Millisecond)
	})
	if err := app.ImportJSON(r.since); err != nil {
		return "", err
	}
	host, err := apphost.New(app, apphost.Options{})
	if err != nil {
		return "", err
	}
	p := &fundsParty{host: host, app: app, did: maps.Clone(r.did)}
	for _, s := range r.steps {
		delete(p.did, s.at)
	}
	for i, s := range steps {
		at := s.day
		for _, later := range steps[i:] {
			if early {
				at = min(at, later.day)
			}
		}
		day = max(day, at)
		err := kernel.ErrConflict
		if !again || s.undoes < 0 {
			p.did[s.at], err = s.do(r.ctx, p)
		}
		if err != nil && s.undoes >= 0 && fundsRefused(err) {
			// An Undo is refused when something else changed or belongs to a payment by then. To delete the payment, or
			// to enter it again as it was, is not.
			if was, did := p.did[s.undoes]; did {
				p.did[s.at], err = r.fundsAsBefore(r.step(s.undoes), was)(r.ctx, p)
			}
		}
		if err != nil {
			if !fundsRefused(err) {
				return "", fmt.Errorf("%s: %w", s.what, err)
			}
			delete(p.did, s.at)
		}
	}
	day = r.today
	return r.held(r.ctx, host, r.date(r.today), together)
}

// meet syncs both devices, combines when sync asks, and holds the goals against those of one device that did
// what both still have in Activity.
func (r *fundsRun) meet(first int) {
	r.t.Helper()
	conflict := false
	for range 3 {
		for i := range r.devs {
			d := r.devs[(first+i)%2]
			if d.sync(r.ctx) != settings.SyncConflict {
				continue
			}
			conflict = true
			d.must("combine", d.combine(r.ctx))
		}
	}
	if conflict {
		r.asked++
	}
	assertReviewSame(r.t, r.devs...)
	ds := r.devs[0].data()
	inActivity := map[string]bool{}
	for _, e := range ds.AuditEntries {
		inActivity[e.ID] = true
	}
	kept, steps, same := map[int]bool{}, []fundsStep(nil), map[string]bool{}
	for _, s := range r.steps {
		if inActivity[s.entry] {
			kept[s.at], steps, same[s.what] = true, append(steps, s), true
		}
	}
	for _, s := range r.steps {
		// What both did is there once, and so is what one of them did to a payment that both removed.
		if !conflict && !kept[s.at] && !same[s.what] && (s.about == "" || hasPayment(ds, s.about)) {
			r.t.Errorf("step %d is gone and nobody was asked\n%s", s.at, r.story(kept))
		}
	}
	// What was bought after something that was given up took from the next goal, and stays there. When both
	// entered payments, those of one device are paid after all of the other one, without what was there between
	// them, so that two goals of one category can share them in another way.
	entered := map[int]bool{}
	for _, s := range steps {
		entered[s.device] = entered[s.device] || s.about != ""
	}
	together := len(steps) < len(r.steps) || entered[0] && entered[1]
	got, err := r.held(r.ctx, r.devs[0].host, r.date(r.today), together)
	r.devs[0].must("goals", err)
	var tried []string
	orders := fundsOrders(steps, true, 300)
	if slices.ContainsFunc(steps, func(s fundsStep) bool { return s.undoes >= 0 }) {
		// One device does not take back what was changed after it. There it is as if the other device had
		// done its work later, or as if what was taken back had never been done.
		orders = slices.Concat(orders, fundsOrders(withoutUndone(steps), true, 300))
	}
	// A purchase that one device corrected and the other one paid by itself is corrected after it.
	orders = slices.Concat(orders, fundsOrders(steps, false, 300))
	if entered[0] && entered[1] || len(steps) < len(r.steps) {
		// When goals cannot pay for everything, it counts who came first. What one device entered comes after
		// all of the other one then, and after what was given back.
		orders = slices.Concat(orders, fundsShuffled(steps, 400), fundsShuffled(withoutUndone(steps), 200))
	}
	for _, way := range [][2]bool{{false, false}, {true, false}, {false, true}} {
		for _, order := range orders {
			want, err := r.alone(order, together, way[0], way[1])
			if err != nil {
				want = "    " + err.Error() + "\n"
			}
			if want == got {
				r.begin()
				return
			}
			if !slices.Contains(tried, want) {
				tried = append(tried, want)
			}
		}
	}
	// When each device used the money that the other one took, neither can do the work of the other again. With a
	// command given up besides, only what the goals hold and paid in all is certain.
	sums, _, _ := strings.Cut(got, "\n")
	if strings.Contains(sums, ", paid ") && len(steps) < len(r.steps) && slices.ContainsFunc(tried, func(want string) bool { return strings.HasPrefix(want, sums+"\n") }) {
		r.inAll++
		r.begin()
		return
	}
	r.t.Fatalf("after the sync there is\n%sone device has\n%s%s", got, strings.Join(tried[:min(3, len(tried))], "  or\n"), r.story(kept))
}

// hasPayment reports whether a household has a payment, or one side of a transfer.
func hasPayment(ds store.Dataset, id string) bool {
	return slices.ContainsFunc(ds.Transactions, func(t domain.Transaction) bool { return t.ID == id || t.ID == transfer.RowID(id, "in") })
}

// holds checks what goals have on both devices, in dollars.
func (r *fundsRun) holds(want map[string]int64) {
	r.t.Helper()
	for i, d := range r.devs {
		all, err := kernel.Query(r.ctx, d.host.Kernel, func(q kernel.Reader) ([]domain.Goal, error) { return goalbook.All(q, r.date(r.today)) })
		d.must("goals", err)
		got := map[string]int64{}
		for _, g := range all {
			if _, asked := want[g.ID]; asked {
				got[g.ID] = (g.CurrentAmount.Amount + g.AllocatedMinor()) / 100
			}
		}
		if !maps.Equal(got, want) {
			r.t.Errorf("device %c: goals hold %v, want %v\n%s", 'a'+i, got, want, r.story(nil))
		}
	}
}

// TestWhatFallsDueOnBothDevicesIsPaidOnce lets a day pass on two devices without a connection, on which a goal
// pays for what both know, and lets both change the goal after it, which writes down what it paid.
func TestWhatFallsDueOnBothDevicesIsPaidOnce(t *testing.T) {
	type steps func(r *fundsRun)
	must := func(r *fundsRun, device int, what string, do fundsDo) int {
		at, ok := r.on(device, what, do)
		if !ok {
			r.t.Fatalf("%s was refused", what)
		}
		return at
	}
	buys := func(r *fundsRun, device int, id string, dollars int64, day int) int {
		return must(r, device, fmt.Sprintf("%s buys %d on day %d", id, dollars, day), fundsBuy(id, "c1", dollars*100, r.date(day)))
	}
	saves := func(r *fundsRun, device int, id, goal string, dollars int64) int {
		return must(r, device, fmt.Sprintf("set %d aside for %s with %s", dollars, goal, id), fundsDeposit(id, goal, dollars*100, r.date(r.today)))
	}
	for _, c := range []struct {
		name          string
		before, apart steps // apart begins on the day after
		want          map[string]int64
	}{
		{"nobody does anything", func(r *fundsRun) { buys(r, 0, "p-1", 30, 1) }, func(*fundsRun) {},
			map[string]int64{"f0": 70, "f1": 60}},
		{"both buy more", func(r *fundsRun) { buys(r, 0, "p-1", 30, 1) },
			func(r *fundsRun) { buys(r, 0, "p-2", 10, 2); buys(r, 1, "p-3", 5, 2) }, map[string]int64{"f0": 55, "f1": 60}},
		{"money comes back too", func(r *fundsRun) {
			buys(r, 0, "p-1", 30, 1)
			must(r, 0, "m-1 brings 20 back on day 2", fundsMoneyBack("m-1", "c1", 20_00, r.date(2)))
			must(r, 0, "link m-1 to p-1", fundsLink("p-1", "m-1", true))
		}, func(r *fundsRun) {
			must(r, 0, "rename f0", fundsRename("f0", "Repairs"))
		}, map[string]int64{"f0": 90, "f1": 60}},
		{"one saves and the other pays", func(r *fundsRun) { buys(r, 0, "p-1", 30, 1) },
			func(r *fundsRun) { saves(r, 0, "s-1", "f0", 50); buys(r, 1, "p-2", 10, 2) }, map[string]int64{"f0": 110, "f1": 60}},
		{"two purchases use the goal up", func(r *fundsRun) { buys(r, 0, "p-1", 70, 1); buys(r, 1, "p-2", 70, 2) },
			func(r *fundsRun) { buys(r, 0, "p-3", 10, 2) }, map[string]int64{"f0": 0, "f1": 10}},
		{"the purchase is undone", func(r *fundsRun) { buys(r, 0, "p-1", 30, 1) },
			func(r *fundsRun) { r.undo(0, 0); buys(r, 1, "p-2", 10, 2) }, map[string]int64{"f0": 90, "f1": 60}},
		{"one saves more and undoes it", func(r *fundsRun) { buys(r, 0, "p-1", 30, 1) },
			func(r *fundsRun) { r.undo(0, saves(r, 0, "s-1", "f0", 50)); buys(r, 1, "p-2", 10, 2) }, map[string]int64{"f0": 60, "f1": 60}},
	} {
		for first := range 2 {
			t.Run(fmt.Sprintf("%s, %c first", c.name, 'a'+first), func(t *testing.T) {
				t.Parallel()
				r2WithTimeout(t, time.Minute, func(ctx context.Context) {
					r := newFundsRun(t, ctx, "due")
					c.before(r)
					r.meet(0)
					r.holds(map[string]int64{"f0": 100, "f1": 60})
					r.today = 2
					c.apart(r)
					r.meet(first)
					r.holds(c.want)
				})
			})
		}
	}
}

// TestACorrectionMeetsThePurchaseThatWasPaid lets one device change a purchase before its day. The other one does
// not hear of it, and there the goal pays the old price when the day comes.
func TestACorrectionMeetsThePurchaseThatWasPaid(t *testing.T) {
	for first := range 2 {
		for name, c := range map[string]struct {
			do   func(r *fundsRun) fundsDo
			want int64
		}{
			"the price": {func(*fundsRun) fundsDo {
				return fundsEdit("p-1", func(d *transactions.Draft) { d.Amount = booksUSD(45_00) })
			}, 45},
			"the category": {func(*fundsRun) fundsDo {
				return fundsEdit("p-1", func(d *transactions.Draft) { d.CategoryID = "c3" })
			}, 90},
			"money back": {func(*fundsRun) fundsDo { return fundsLink("p-1", "m-1", true) }, 80},
		} {
			t.Run(fmt.Sprintf("%s, %c first", name, 'a'+first), func(t *testing.T) {
				t.Parallel()
				r2WithTimeout(t, time.Minute, func(ctx context.Context) {
					r := newFundsRun(t, ctx, "correction")
					r.on(0, "p-1 buys 30 on day 3", fundsBuy("p-1", "c1", 30_00, r.date(3)))
					r.on(0, "m-1 brings 20 back on day 0", fundsMoneyBack("m-1", "c1", 20_00, r.date(0)))
					r.meet(0)
					if _, ok := r.on(0, "correct p-1", c.do(r)); !ok {
						t.Fatal("the correction was refused")
					}
					r.today = 4
					r.on(1, "p-2 buys 10 on day 4", fundsBuy("p-2", "c1", 10_00, r.date(4)))
					r.meet(first)
					r.holds(map[string]int64{"f0": c.want})
				})
			})
		}
	}
}

// TestWorkOnTheSameGoalsIsDoneInOrder has what the two devices did to the same goals and purchases. meet holds them
// against one device each time.
func TestWorkOnTheSameGoalsIsDoneInOrder(t *testing.T) {
	type steps = func(r *fundsRun)
	did := func(device int, what string, do fundsDo) steps {
		return func(r *fundsRun) {
			if _, ok := r.on(device, what, do); !ok {
				r.t.Fatalf("%s was refused", what)
			}
		}
	}
	buys := func(device int, id, category string, dollars int64, day int) steps {
		return func(r *fundsRun) {
			did(device, fmt.Sprintf("%s buys %d of %s on day %d", id, dollars, category, day), fundsBuy(id, category, dollars*100, r.date(day)))(r)
		}
	}
	undoes := func(device int) steps {
		return func(r *fundsRun) {
			before := len(r.steps)
			if r.undo(device, r.steps[before-1].at); len(r.steps) == before {
				r.t.Fatal("the Undo was refused")
			}
		}
	}
	all := func(these ...steps) steps {
		return func(r *fundsRun) {
			for _, do := range these {
				do(r)
			}
		}
	}
	removesGoal := fundsDelete("f0")
	costs := func(dollars int64) fundsDo {
		return fundsEdit("p-1", func(d *transactions.Draft) { d.Amount = booksUSD(dollars * 100) })
	}
	for name, c := range map[string]struct {
		before, apart, after steps
		want                 map[string]int64
	}{
		"money goes out while as much comes back": {
			before: all(buys(0, "p-1", "c1", 10, 0), func(r *fundsRun) {
				did(0, "m-1 brings 10 back on day 2", fundsMoneyBack("m-1", "c1", 10_00, r.date(2)))(r)
			}, did(0, "link m-1 to p-1", fundsLink("p-1", "m-1", true))),
			apart: all(did(1, "take 1000 out of f0", fundsTakeOut("o-1", "f0", 10_00)), buys(0, "p-2", "c1", 5, 3)),
			want:  map[string]int64{"f0": 85, "f1": 60},
		},
		"the money of a purchase goes out": {
			apart: all(did(0, "take 1000 out of f2", fundsTakeOut("o-1", "f2", 10_00)), buys(1, "p-1", "c2", 80, 3)),
			want:  map[string]int64{"f2": 0},
		},
		"removed and brought back, and moved to another day": {
			before: buys(0, "p-1", "c2", 50, 2),
			apart: all(func(r *fundsRun) {
				did(0, "edit p-1 to be on day 9", fundsEdit("p-1", func(d *transactions.Draft) { d.Day = r.date(9) }))(r)
			}, did(1, "remove p-1", fundsRemove("p-1")), undoes(1)),
			want: map[string]int64{"f2": 80},
		},
		"the goal is deleted and brought back": {
			before: buys(0, "p-1", "c1", 30, 0),
			apart:  all(did(1, "delete f0", removesGoal), undoes(1), buys(0, "p-2", "c1", 5, 3)),
			after:  did(0, "remove p-1", fundsRemove("p-1")),
			want:   map[string]int64{"f0": 95, "f1": 60},
		},
		"the goal is deleted and brought back while it waits": {
			before: buys(0, "p-1", "c1", 30, 5),
			apart:  all(did(1, "delete f0", removesGoal), undoes(1), did(0, "remove p-1", fundsRemove("p-1"))),
			want:   map[string]int64{"f0": 100, "f1": 60},
		},
		"one price is given up": {
			before: buys(0, "p-1", "c1", 30, 0),
			apart:  all(did(0, "edit p-1 to cost 50", costs(50)), did(1, "edit p-1 to cost 70", costs(70)), buys(1, "p-2", "c1", 20, 3)),
		},
	} {
		for first := range 2 {
			t.Run(fmt.Sprintf("%s, %c first", name, 'a'+first), func(t *testing.T) {
				t.Parallel()
				r2WithTimeout(t, time.Minute, func(ctx context.Context) {
					r := newFundsRun(t, ctx, "order")
					if c.before != nil {
						c.before(r)
						r.meet(0)
					}
					r.today = 3
					c.apart(r)
					r.meet(first)
					if c.after != nil {
						c.after(r)
						r.meet(first)
					}
					if c.want != nil {
						r.holds(c.want)
					}
				})
			})
		}
	}
}

// random does one random thing on a device.
func (r *fundsRun) random(rng *rand.Rand, device int) {
	p := r.parties[device]
	var bought, back []string
	raw, err := p.app.ExportJSON()
	r.devs[device].must("export", err)
	var ds struct {
		Transactions []domain.Transaction `json:"transactions"`
	}
	r.devs[device].must("read", json.Unmarshal(raw, &ds))
	for _, x := range ds.Transactions {
		switch {
		case strings.HasPrefix(x.ID, "p"):
			bought = append(bought, x.ID)
		case strings.HasPrefix(x.ID, "m"):
			back = append(back, x.ID)
		}
	}
	id := fmt.Sprintf("%d-%d", r.asked, r.clock().UnixNano()%1_000_000_007)
	category := []string{"c1", "c1", "c1", "c2", "c3"}[rng.IntN(5)]
	day, cents := r.today+rng.IntN(7)-2, int64(1+rng.IntN(9))*10_00
	switch n := rng.IntN(20); {
	case n < 5 || len(bought) == 0:
		r.on(device, fmt.Sprintf("p%s buys %d of %s on day %d", id, cents, category, day), fundsBuy("p"+id, category, cents, r.date(day)))
	case n < 7:
		r.on(device, fmt.Sprintf("m%s brings %d back on day %d", id, cents, day), fundsMoneyBack("m"+id, category, cents, r.date(day)))
	case n < 10 && len(back) > 0:
		purchase, refund := pickOne(rng, bought), pickOne(rng, back)
		link := rng.IntN(4) > 0
		r.on(device, fmt.Sprintf("link %s to %s: %v", refund, purchase, link), fundsLink(purchase, refund, link))
	case n < 12:
		of := pickOne(rng, slices.Concat(bought, back))
		r.on(device, "remove "+of, fundsRemove(of))
	case n < 14:
		of, how := pickOne(rng, slices.Concat(bought, back)), rng.IntN(4)
		r.on(device, fmt.Sprintf("edit %s to %s", of, []string{fmt.Sprintf("cost %d", cents), fmt.Sprintf("be on day %d", day), "be for " + category, "have note " + id}[how]), fundsEdit(of, func(d *transactions.Draft) {
			switch how {
			case 0:
				d.Amount = booksUSD(cents)
			case 1:
				d.Day = r.date(day)
			case 2:
				d.CategoryID = category
			default:
				d.Note = "note " + id
			}
		}))
	case n < 16:
		goal := fmt.Sprintf("f%d", rng.IntN(4))
		r.on(device, fmt.Sprintf("set %d aside for %s", cents, goal), fundsDeposit("s"+id, goal, cents, r.date(r.today)))
	case n < 17:
		goal := fmt.Sprintf("f%d", rng.IntN(4))
		r.on(device, fmt.Sprintf("take 1000 out of %s", goal), fundsTakeOut("o"+id, goal, 10_00))
	case n < 18:
		goal := fmt.Sprintf("f%d", rng.IntN(4))
		if rng.IntN(3) == 0 {
			r.on(device, "delete "+goal, fundsDelete(goal))
			return
		}
		r.on(device, "rename "+goal, fundsRename(goal, "Fund "+id))
	default:
		for _, s := range slices.Backward(slices.Concat(r.before, r.steps)) {
			if s.device == device {
				r.undo(device, s.at)
				return
			}
		}
	}
}

func pickOne[T any](rng *rand.Rand, from []T) T { return from[rng.IntN(len(from))] }

// TestGoalsHoldTheSameAfterSyncAsOnOneDevice lets two devices buy, bring back, save and change their minds while
// days pass, and holds the goals after every sync against one device. Set SYNC_FUNDS_SEEDS and SYNC_FUNDS_FROM
// for other households.
func TestGoalsHoldTheSameAfterSyncAsOnOneDevice(t *testing.T) {
	seeds, from := envIntOr("SYNC_FUNDS_SEEDS", 12), envIntOr("SYNC_FUNDS_FROM", 0)
	for seed := from; seed < from+seeds; seed++ {
		t.Run(fmt.Sprintf("%04d", seed), func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 3*time.Minute, func(ctx context.Context) {
				rng := rand.New(rand.NewPCG(uint64(seed), 582))
				r := newFundsRun(t, ctx, fmt.Sprintf("funds-%d", seed))
				for range 8 {
					for range 1 + rng.IntN(5) {
						r.random(rng, rng.IntN(2))
						if rng.IntN(3) == 0 {
							r.today += 1 + rng.IntN(2)
						}
					}
					if t.Failed() {
						return
					}
					r.meet(rng.IntN(2))
				}
				if r.inAll > 0 {
					t.Logf("only the sums were compared %d times", r.inAll)
				}
			})
		})
	}
}
