// SPDX-License-Identifier: MIT

package syncengine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

func inMay(day int) time.Time { return time.Date(2026, 5, day, 12, 0, 0, 0, time.UTC) }

// workDevice is a device on which goals and loans follow what somebody does, and which keeps its history.
type workDevice struct {
	t    *testing.T
	host *workHost
	k    *kernel.Kernel
	did  []auditlog.Entry
}

type workHost struct {
	upkeep
	last []kernel.Change
}

func (h *workHost) Now() time.Time { return h.at }

func (h *workHost) Commit(ctx context.Context, base kernel.Version, changes []kernel.Change) (kernel.Version, error) {
	h.last = changes
	return h.upkeep.Commit(ctx, base, changes)
}

func newWorkDevice(t *testing.T, ds store.Dataset) *workDevice {
	t.Helper()
	db, err := store.NewMemory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Load(ds); err != nil {
		t.Fatal(err)
	}
	host := &workHost{upkeep: upkeep{db: db}}
	k, err := kernel.New(kernel.Config{Storage: host, Clock: host, Identity: host, Reactions: slices.Concat(loans.Reactions(), goals.Reactions())})
	if err != nil {
		t.Fatal(err)
	}
	return &workDevice{t: t, host: host, k: k}
}

// workStep is something that somebody does on a day of May. It has to be possible on that device.
type workStep struct {
	id  string
	day int
	do  func(tx *kernel.Tx) error
}

func (d *workDevice) run(steps ...workStep) *workDevice {
	d.t.Helper()
	for _, s := range steps {
		d.host.at = inMay(s.day)
		if _, err := d.k.Do(context.Background(), kernel.Command{Name: "test." + s.id, Needs: kernel.ManageMembers, Plan: s.do}); err != nil {
			d.t.Fatalf("%s: %v", s.id, err)
		}
		d.did = append(d.did, auditlog.Entry{ID: s.id, At: d.host.at, Command: "test." + s.id, Changes: kernel.Describe(d.host.last)})
	}
	return d
}

func (d *workDevice) has() store.Dataset {
	d.t.Helper()
	ds, err := d.host.db.Snapshot()
	if err != nil {
		d.t.Fatal(err)
	}
	return ds
}

func buysFor(id string, dollars int64, day, date int) workStep {
	return workStep{id, day, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: id, AccountID: "sav", CategoryID: "c", Desc: id,
			Date: time.Date(2026, 5, date, 0, 0, 0, 0, time.UTC), Amount: money.New(-dollars*100, "USD")})
	}}
}

func deletesPurchase(id string, day int) workStep {
	return workStep{"delete " + id, day, func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, id)
		return err
	}}
}

// movesMoney sets dollars aside in the goal, or takes them out of it.
func movesMoney(id string, dollars int64, day int) workStep {
	return workStep{id, day, func(tx *kernel.Tx) error {
		g, err := goalbook.Require(tx, "g", tx.Today())
		if err != nil {
			return err
		}
		if err := addToGoal(&g, [2]string{"sav", "USD"}, dollars*100); err != nil {
			return err
		}
		if dollars > 0 {
			g.Contributions = append(slices.Clone(g.Contributions), domain.GoalContribution{ID: id, Amount: money.New(dollars*100, "USD")})
		} else {
			g.Moves = append(slices.Clone(g.Moves), domain.GoalMove{ID: id, Kind: domain.GoalMoveOut, AccountID: "sav", Amount: money.New(-dollars*100, "USD"), Day: tx.Today()})
		}
		return goalbook.Put(tx, g)
	}}
}

func namesGoal(name string, day int) workStep {
	return workStep{"name " + name, day, func(tx *kernel.Tx) error {
		g, err := goalbook.Require(tx, "g", tx.Today())
		if err != nil {
			return err
		}
		g.Name = name
		return goalbook.Put(tx, g)
	}}
}

// workHousehold has one goal for repairs with this much set aside.
func workHousehold(dollars int64) store.Dataset {
	return store.Dataset{Settings: store.Settings{BaseCurrency: "USD"},
		Accounts: []domain.Account{{ID: "sav", Name: "Savings", OwnerID: domain.GroupOwnerID, Class: domain.ClassAsset, Type: domain.TypeSavings,
			Currency: "USD", OpeningBalance: money.New(5000_00, "USD")}},
		Goals: []domain.Goal{workedGoal(dollars*100, nil)}}
}

// holdings says what the goal has, and what it paid for which purchase.
func holdings(ds store.Dataset) string {
	out := ""
	for _, g := range ds.Goals {
		if g.ID != "g" {
			continue
		}
		out += fmt.Sprint((g.CurrentAmount.Amount + g.AllocatedMinor()) / 100)
		var paid []string
		for _, e := range g.Spent {
			if e.Pending {
				paid = append(paid, e.TransactionID+" waits")
			} else if kept := e.Kept(); kept.Amount != 0 {
				paid = append(paid, fmt.Sprintf("%s %d", e.TransactionID, kept.Amount/100))
			}
		}
		slices.Sort(paid)
		for _, p := range paid {
			out += ", " + p
		}
	}
	return out
}

// TestTheWorkOfOneSideIsDoneAgain lets two devices work with one goal, puts their purchases together and holds what
// the goal has against one device on which the same is done in the order that is given.
func TestTheWorkOfOneSideIsDoneAgain(t *testing.T) {
	early := buysFor("early", 100, 1, 1)
	for name, c := range map[string]struct {
		before      []workStep // on both, and then a sync
		own, others []workStep
		left        []string // what a choice left out
		order       []workStep
		want        string
	}{
		"the others come first": {
			own: []workStep{buysFor("mine", 400, 5, 5)}, others: []workStep{buysFor("theirs", 300, 4, 4)},
			order: []workStep{buysFor("theirs", 300, 4, 4), buysFor("mine", 400, 5, 5)}, want: "0, mine 200, theirs 300",
		},
		// After their purchase the 500 are not there any more, so the money was taken out before it.
		"money that somebody took out": {
			own: []workStep{movesMoney("out", -500, 5)}, others: []workStep{buysFor("theirs", 300, 4, 4)},
			order: []workStep{movesMoney("out", -500, 5), buysFor("theirs", 300, 5, 4)}, want: "0",
		},
		"theirs is left out": {
			own: []workStep{buysFor("mine", 400, 5, 5)}, others: []workStep{buysFor("gone", 300, 4, 4), buysFor("theirs", 50, 4, 4)}, left: []string{"gone"},
			order: []workStep{buysFor("mine", 400, 5, 5), buysFor("theirs", 50, 5, 4)}, want: "50, mine 400, theirs 50",
		},
		"mine is left out": {
			own: []workStep{buysFor("gone", 400, 5, 5), buysFor("mine", 50, 6, 6)}, others: []workStep{buysFor("theirs", 300, 4, 4)}, left: []string{"gone"},
			order: []workStep{buysFor("theirs", 300, 4, 4), buysFor("mine", 50, 6, 6)}, want: "150, mine 50, theirs 300",
		},
		// What came after the one that is gone is done once more, for the goal had more then.
		"each side leaves one out": {
			own: []workStep{buysFor("gone", 400, 3, 3), buysFor("mine", 300, 5, 5)}, others: []workStep{buysFor("lost", 400, 3, 3), buysFor("theirs", 300, 4, 4)},
			left: []string{"gone", "lost"}, order: []workStep{buysFor("theirs", 300, 4, 4), buysFor("mine", 300, 5, 5)}, want: "0, mine 200, theirs 300",
		},
		// Of two bookings of the same bill one always goes, and yet nothing is lost.
		"both booked the same": {
			own:    []workStep{buysFor("bill", 100, 3, 3), buysFor("gone", 50, 4, 4), buysFor("mine", 400, 5, 5)},
			others: []workStep{{"their bill", 3, buysFor("bill", 100, 3, 3).do}, buysFor("theirs", 300, 4, 4)}, left: []string{"gone", "their bill"},
			order: []workStep{buysFor("bill", 100, 3, 3), buysFor("theirs", 300, 4, 4), buysFor("mine", 400, 5, 5)}, want: "0, bill 100, mine 100, theirs 300",
		},
		"a purchase from before goes": {
			before: []workStep{early}, own: []workStep{deletesPurchase("early", 5)}, others: []workStep{buysFor("theirs", 450, 4, 4)},
			order: []workStep{early, buysFor("theirs", 450, 4, 4), deletesPurchase("early", 5)}, want: "100, theirs 400",
		},
		"it was renamed meanwhile": {
			own: []workStep{buysFor("mine", 400, 5, 5)}, others: []workStep{namesGoal("House", 3), movesMoney("in", 100, 4)},
			order: []workStep{namesGoal("House", 3), movesMoney("in", 100, 4), buysFor("mine", 400, 5, 5)}, want: "200, mine 400",
		},
	} {
		t.Run(name, func(t *testing.T) {
			start := newWorkDevice(t, workHousehold(500)).run(c.before...).has()
			here, there := newWorkDevice(t, start).run(c.own...), newWorkDevice(t, start).run(c.others...)
			stays := func(id string) bool { return !slices.Contains(c.left, id) }
			// What they have together is what sync writes: the payments of both, and the goal of the server.
			ds := there.has()
			for _, e := range here.did {
				for _, change := range e.Changes {
					if change.Table == transactionTable && stays(e.ID) {
						raw, err := (&recordReader{ds: here.has()}).get(RecordKey{Table: transactionTable, ID: change.ID})
						if err == nil {
							err = putRecord(&ds, RecordKey{Table: transactionTable, ID: change.ID}, raw)
						}
						if err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			for _, id := range c.left {
				if err := putRecord(&ds, RecordKey{Table: transactionTable, ID: id}, nil); err != nil {
					t.Fatal(err)
				}
			}
			ds.AuditEntries = slices.Concat(here.did, there.did)
			_, sides, err := workOutAgain(&ds, here.has(), there.has(), here.did, there.did, stays, nil)
			if err != nil || len(sides) != 1 {
				t.Fatalf("it was not done again: %d sides, %v", len(sides), err)
			}
			one := holdings(newWorkDevice(t, workHousehold(500)).run(c.order...).has())
			if got := holdings(ds); got != c.want || one != c.want {
				t.Errorf("the goal has %q, on one device %q, want %q", got, one, c.want)
			}
		})
	}
}

// What the history says of a command has to fit the records, or nothing is done again by it.
func TestWhatTheHistorySaysOfACommand(t *testing.T) {
	all := func(string) bool { return true }
	t.Run("a payment that is another one now", func(t *testing.T) {
		d := newWorkDevice(t, workHousehold(500)).run(buysFor("a", 100, 5, 5))
		ds := d.has()
		if _, err := redoing(d.did, ds, all); err != nil {
			t.Fatal(err)
		}
		ds.Transactions[0].Amount = money.New(-70_00, "USD")
		if _, err := redoing(d.did, ds, all); !errors.Is(err, errNotRecorded) {
			t.Errorf("the history has 100 and the record 70: %v", err)
		}
	})
	// A command that is left out must not come in with the next one.
	t.Run("only what a command changed", func(t *testing.T) {
		d := newWorkDevice(t, workHousehold(500)).run(namesGoal("House", 3), movesMoney("in", 100, 4))
		commands, err := redoing(d.did, d.has(), func(id string) bool { return id == "in" })
		if err != nil || len(commands) != 1 {
			t.Fatalf("%d commands, %v", len(commands), err)
		}
		merged := workHousehold(500)
		done, err := redo(workHousehold(500), commands, &merged)
		if err != nil {
			t.Fatal(err)
		}
		if got := done.Goals[0].Name + " " + holdings(done); got != "Repairs 600" {
			t.Errorf("the goal is %q", got)
		}
	})
	t.Run("a new goal waits only for what is there", func(t *testing.T) {
		start := workHousehold(0)
		start.Goals = nil
		start = newWorkDevice(t, start).run(buysFor("ahead", 100, 1, 20), buysFor("removed", 100, 1, 20)).has()
		d := newWorkDevice(t, start).run(workStep{"goal", 3, func(tx *kernel.Tx) error { return goalbook.Create(tx, workedGoal(500_00, nil)) }})
		if got := holdings(d.has()); got != "500, ahead waits, removed waits" {
			t.Fatalf("on its own device it has %q", got)
		}
		commands, err := redoing(d.did, d.has(), all)
		if err != nil {
			t.Fatal(err)
		}
		there := newWorkDevice(t, start).run(deletesPurchase("removed", 2)).has()
		done, err := redo(there, commands, &there)
		if err != nil {
			t.Fatal(err)
		}
		if got := holdings(done); got != "500, ahead waits" {
			t.Errorf("the goal has %q", got)
		}
	})
	// 80 of the purchase come back on a later day. The goal was deleted, and here somebody took that back.
	t.Run("a goal that comes back still waits for money", func(t *testing.T) {
		refund := workStep{"refund", 2, func(tx *kernel.Tx) error {
			back := domain.Transaction{ID: "back", AccountID: "sav", Desc: "back", Date: time.Date(2026, 5, 20, 0, 0, 0, 0, time.UTC), Amount: money.New(80_00, "USD")}
			return errors.Join(kernel.Put(tx, kernel.Transactions, back),
				kernel.Put(tx, kernel.TxnLinks, domain.TxnLink{ID: "l", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"a", "back"}}))
		}}
		full := newWorkDevice(t, workHousehold(500)).run(buysFor("a", 200, 1, 1), refund).has()
		if got := holdings(full); got != "300, a 200, a waits" {
			t.Fatalf("before it was deleted the goal had %q", got)
		}
		start := newWorkDevice(t, full).run(workStep{"delete goal", 3, func(tx *kernel.Tx) error { _, err := goalbook.Delete(tx, "g"); return err }}).has()
		d := newWorkDevice(t, start).run(workStep{"undo", 4, func(tx *kernel.Tx) error { return goalbook.Create(tx, full.Goals[0]) }})
		commands, err := redoing(d.did, d.has(), all)
		if err != nil {
			t.Fatal(err)
		}
		done, err := redo(start, commands, &start)
		if err != nil {
			t.Fatal(err)
		}
		if got := holdings(newWorkDevice(t, done).run(buysFor("later", 1, 21, 21)).has()); got != "379, a 120, later 1" {
			t.Errorf("after the money came back the goal has %q", got)
		}
	})
	// The other side made the purchase dearer, and here somebody deleted it and took that back.
	t.Run("the payments are those of both", func(t *testing.T) {
		start := newWorkDevice(t, workHousehold(500)).run(buysFor("a", 100, 1, 1)).has()
		d := newWorkDevice(t, start).run(deletesPurchase("a", 3), buysFor("a", 100, 4, 1))
		there := newWorkDevice(t, start).run(buysFor("a", 250, 2, 1)).has()
		commands, err := redoing(d.did, d.has(), all)
		if err != nil {
			t.Fatal(err)
		}
		done, err := redo(there, commands, &there)
		if err != nil {
			t.Fatal(err)
		}
		if got := holdings(done); got != "250, a 250" {
			t.Errorf("the goal has %q", got)
		}
	})
}

func TestWhatGoalsAreComparedWith(t *testing.T) {
	purchase := []auditlog.Entry{{Command: "test", Changes: []auditlog.RecordChange{{Table: transactionTable, ID: "a"}}}}
	other := []auditlog.Entry{{Command: "test", Changes: []auditlog.RecordChange{{Table: "tasks", ID: "a"}}}}
	here, there := store.Dataset{Goals: []domain.Goal{{ID: "here"}}}, store.Dataset{Goals: []domain.Goal{{ID: "there"}}}
	for name, c := range map[string]struct {
		own, others []auditlog.Entry
		want        []string
	}{
		"both bought":    {purchase, purchase, []string{"here", "there"}},
		"nobody did":     {other, other, []string{"here", "there"}},
		"only this one":  {purchase, other, []string{"here"}},
		"only the other": {other, purchase, []string{"there"}},
	} {
		var got []string
		for _, side := range goalSides([]store.Dataset{here, there}, c.own, c.others) {
			got = append(got, side.Goals[0].ID)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// A purchase that is in no copy any more gives back what a goal paid for it.
func TestAGoalGetsBackWhatIsGone(t *testing.T) {
	start := workHousehold(500)
	here := newWorkDevice(t, start).run(buysFor("gone", 200, 4, 4)).has()
	ds := here
	ds.Transactions = nil
	if _, err := repairGoals(&ds, here, start); err != nil {
		t.Fatal(err)
	}
	if got := holdings(ds); got != "500" {
		t.Errorf("the goal has %q", got)
	}
}

// workLoan is a household with a loan of 20,000 dollars at 6 percent.
func workLoan() store.Dataset {
	ds := workHousehold(0)
	ds.Goals = nil
	apr := 6.0
	ds.Accounts = append(ds.Accounts, domain.Account{ID: "car", Name: "Car loan", OwnerID: domain.GroupOwnerID, Class: domain.ClassLiability, Type: domain.TypeLoan,
		Currency: "USD", OpeningBalance: money.New(-20_000_00, "USD"), BalanceAsOf: time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC),
		InterestRateAPR: &apr, MinPayment: money.New(400_00, "USD"),
		TermMonths: 60, OriginationDate: time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)})
	return ds
}

// paysLoan pays dollars in a month of 2026.
func paysLoan(id string, dollars int64, month time.Month, day int) workStep {
	return workStep{id, day, func(tx *kernel.Tx) error {
		at := time.Date(2026, month, 3, 0, 0, 0, 0, time.UTC)
		out := domain.Transaction{ID: id, AccountID: "sav", TransferAccountID: "car", TransferGroupID: id, Desc: id, Date: at, Amount: money.New(-dollars*100, "USD")}
		in := domain.Transaction{ID: id + "-in", AccountID: "car", TransferAccountID: "sav", TransferGroupID: id, Desc: id, Date: at, Amount: money.New(dollars*100, "USD")}
		return errors.Join(kernel.Put(tx, kernel.Transactions, out), kernel.Put(tx, kernel.Transactions, in))
	}}
}

func unpaysLoan(id string, day int) workStep {
	return workStep{"delete " + id, day, func(tx *kernel.Tx) error {
		_, errOut := kernel.Delete(tx, kernel.Transactions, id)
		_, errIn := kernel.Delete(tx, kernel.Transactions, id+"-in")
		return errors.Join(errOut, errIn)
	}}
}

// interestOf says what interest a household has booked, by month.
func interestOf(ds store.Dataset) string {
	var out []string
	for _, row := range ds.Transactions {
		if isLoanShare(row.ID) {
			out = append(out, fmt.Sprintf("%s %d", row.Date.Format("01"), row.Amount.Amount))
		}
	}
	slices.Sort(out)
	return fmt.Sprint(out)
}

// When the history does not say enough, the interest of the later months follows from the payments of both sides.
func TestInterestFollowsThePaymentsOfBothSides(t *testing.T) {
	before := []workStep{paysLoan("jan", 400, 1, 1), paysLoan("feb", 400, 2, 1)}
	start := newWorkDevice(t, workLoan()).run(before...).has()
	for name, step := range map[string]workStep{
		"an older payment comes": paysLoan("old", 5000, 1, 4),
		"an older payment goes":  unpaysLoan("jan", 4),
	} {
		later := paysLoan("mar", 400, 3, 5)
		here, there := newWorkDevice(t, start).run(step), newWorkDevice(t, start).run(later)
		want := interestOf(newWorkDevice(t, workLoan()).run(slices.Concat(before, []workStep{step, later})...).has())
		for _, sides := range [][2]*workDevice{{here, there}, {there, here}} {
			own, err := unlike(start, sides[0].has())
			if err != nil {
				t.Fatal(err)
			}
			ds := sides[1].has()
			for _, c := range own {
				if err := putRecord(&ds, RecordKey{Table: c.Table, ID: c.ID}, c.After); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := repairLoans(&ds, inMay(9), sides[0].has(), sides[1].has()); err != nil {
				t.Fatal(err)
			}
			if got := interestOf(ds); got != want || len(sharesOf(ds.Transactions)) == 0 {
				t.Errorf("%s: interest %s, on one device %s", name, got, want)
			}
		}
	}
}

// Interest that an Undo brings back does not stay in a month in which nothing is paid any more.
func TestInterestThatComesBackNeedsAPayment(t *testing.T) {
	ds := newWorkDevice(t, workLoan()).run(paysLoan("jan", 400, 1, 1), paysLoan("feb", 400, 2, 1), paysLoan("mar", 400, 3, 1)).has()
	want := newWorkDevice(t, ds).run(unpaysLoan("feb", 2)).has()
	ds.Transactions = slices.DeleteFunc(ds.Transactions, func(row domain.Transaction) bool { return row.ID == "feb" || row.ID == "feb-in" })
	if interestOf(ds) == interestOf(want) {
		t.Fatal("the interest of February is there without its payment")
	}
	if err := interestAnew(&ds, inMay(9), []string{"2026-02"}); err != nil {
		t.Fatal(err)
	}
	if got := interestOf(ds); got != interestOf(want) {
		t.Errorf("interest %s, want %s", got, interestOf(want))
	}
}

// Somebody deleted the interest of January. Another amount for its payment does not book it again.
func TestInterestThatSomebodyDeletedStaysAway(t *testing.T) {
	start := newWorkDevice(t, workLoan()).run(paysLoan("jan", 400, 1, 1), workStep{"no interest", 2, func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, "loan-interest-car-2026-01")
		return err
	}}).has()
	if got := interestOf(start); got != "[]" {
		t.Fatalf("interest %s", got)
	}
	here, there := newWorkDevice(t, start).run(paysLoan("jan", 500, 1, 4)).has(), newWorkDevice(t, start).run(paysLoan("feb", 400, 2, 5)).has()
	ds := newWorkDevice(t, start).run(paysLoan("jan", 500, 1, 4), paysLoan("feb", 400, 2, 5)).has()
	want := interestOf(ds)
	if _, err := repairLoans(&ds, inMay(9), here, there); err != nil {
		t.Fatal(err)
	}
	if got := interestOf(ds); got != want || want == "[]" {
		t.Errorf("interest %s, want %s", got, want)
	}
}

// Both devices had a payment of January without interest and without taxes and insurance, because somebody deleted them.
// Then one of them removed that payment and the other one paid again. When the history does not say enough to do it all
// again, both stay away by the same rule, and both are booked when somebody took the deletions back.
func TestWhatALoanBooksFollowsItsDeletion(t *testing.T) {
	household := workLoan()
	part := money.New(50_00, "USD")
	household.Accounts[1].PaymentIncludes = &part
	shares := []string{"loan-included-car-2026-01", "loan-interest-car-2026-01"}
	start := newWorkDevice(t, household).run(paysLoan("jan", 400, 1, 1), workStep{"deleted", 2, func(tx *kernel.Tx) error {
		_, errI := kernel.Delete(tx, kernel.Transactions, shares[0])
		_, errT := kernel.Delete(tx, kernel.Transactions, shares[1])
		return errors.Join(errI, errT)
	}}).has()
	here, there := newWorkDevice(t, start).run(unpaysLoan("jan", 4)).has(), newWorkDevice(t, start).run(paysLoan("again", 400, 1, 4)).has()
	deleted := auditlog.Entry{ID: "deleted", At: inMay(2), Command: "transactions.remove", Changes: []auditlog.RecordChange{
		{Table: transactionTable, ID: shares[0], Before: "x"}, {Table: transactionTable, ID: shares[1], Before: "x"}}}
	back := auditlog.Entry{ID: "back", At: inMay(3), Action: auditlog.ActionUndone, Undoes: []string{"deleted"}}
	for name, c := range map[string]struct {
		history []auditlog.Entry
		want    int
	}{"nobody knows why": {nil, 0}, "deleted": {[]auditlog.Entry{deleted}, 0}, "taken back": {[]auditlog.Entry{deleted, back}, 2}} {
		ds := there
		ds.Transactions = slices.DeleteFunc(slices.Clone(there.Transactions), func(row domain.Transaction) bool { return row.TransferGroupID == "jan" })
		ds.AuditEntries = c.history
		if _, err := repairLoans(&ds, inMay(9), here, there); err != nil {
			t.Fatal(err)
		}
		if got := len(sharesOf(ds.Transactions)); got != c.want {
			t.Errorf("%s: %d entries, want %d: %s", name, got, c.want, interestOf(ds))
		}
	}
}

// Somebody deletes interest, and an Undo puts back what was booked then. The other device entered an older payment
// meanwhile, and that counts.
func TestInterestThatAnUndoBringsBackCountsBothSides(t *testing.T) {
	before := []workStep{paysLoan("jan", 400, 1, 1), paysLoan("feb", 400, 2, 1)}
	older := paysLoan("old", 5000, 1, 2)
	start := newWorkDevice(t, workLoan()).run(before...).has()
	there := newWorkDevice(t, start).run(older).has()
	const share = "loan-interest-car-2026-02"
	d := newWorkDevice(t, start).run(workStep{"no interest", 3, func(tx *kernel.Tx) error {
		_, err := kernel.Delete(tx, kernel.Transactions, share)
		return err
	}}, workStep{"undo", 4, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, sharesOf(start.Transactions)[share])
	}})
	d.did[1].Undoes = []string{d.did[0].ID}
	commands, err := redoing(d.did, d.has(), func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	done, err := redo(there, commands, &there)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := interestOf(done), interestOf(there); got != want {
		t.Errorf("interest %s, want %s", got, want)
	}
}

// An earlier sync booked the interest of a payment, for that is only known with what both sides had. When a choice then
// takes away a command from before that, the interest is worked out again and does not go with it.
func TestWhatASyncBookedIsWorkedOutAgain(t *testing.T) {
	d := newWorkDevice(t, workLoan()).run(paysLoan("jan", 400, 1, 1), buysFor("lost", 10, 3, 3))
	paid, booked := d.did[0], auditlog.Entry{ID: "sync", At: inMay(4), Command: repairCommand}
	for _, c := range paid.Changes {
		if isLoanShare(c.ID) {
			booked.Changes = append(booked.Changes, c)
		}
	}
	paid.Changes = slices.DeleteFunc(slices.Clone(paid.Changes), func(c auditlog.RecordChange) bool { return isLoanShare(c.ID) })
	if len(booked.Changes) != 1 {
		t.Fatalf("the payment booked %d entries, want its interest", len(booked.Changes))
	}
	both := d.has()
	both.Transactions = slices.DeleteFunc(slices.Clone(both.Transactions), func(row domain.Transaction) bool { return row.ID == "lost" })
	stays := func(id string) bool { return id != "lost" }
	order := doneFirst{base: d.has(), last: workLoan(), first: []auditlog.Entry{paid, d.did[1], booked}}
	if err := order.findLost(&both, stays); err != nil {
		t.Fatal(err)
	}
	done, err := order.run(&both, stays)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := interestOf(done), interestOf(d.has()); got != want || want == "" {
		t.Errorf("interest %q, want %q", got, want)
	}
}
