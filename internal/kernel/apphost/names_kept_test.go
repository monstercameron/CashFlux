// SPDX-License-Identifier: MIT

package apphost

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
)

// A saved formula belongs to the record it was made with (figures.Calls), and not to whatever is called like that later.

func (e *books) goal(id, name string, target int64) kernel.Receipt {
	e.t.Helper()
	amount := dollars(target)
	added, err := e.h.Goals.Add(e.ctx, goals.Draft{ID: id, Name: name, OwnerID: domain.GroupOwnerID, Measure: goals.Money, Currency: "USD", Target: &amount})
	e.ok(err)
	return added
}

func (e *books) event(id, name string, cost int64) {
	e.t.Helper()
	_, err := e.add("t-"+id, "a", "c-food", dollars(cost), false, e.day(10))
	e.ok(err)
	_, err = e.h.Events.Add(e.ctx, events.Draft{ID: id, Name: name, FirstDay: e.day(1), LastDay: e.day(2)})
	e.ok(err)
	_, err = e.h.Events.SetTagged(e.ctx, id, "t-"+id, true)
	e.ok(err)
}

func (e *books) bill(id, name string, amount int64) {
	e.t.Helper()
	_, err := e.h.Recurring.Add(e.ctx, recurring.Draft{ID: id, Name: name, Amount: dollars(-amount), Cadence: domain.CadenceMonthly, NextDue: e.day(28), AccountID: "a", CategoryID: "c-food"})
	e.ok(err)
}

// figure makes a tile with one figure.
func (e *books) figure(id, formula string) kernel.Receipt {
	e.t.Helper()
	made, err := e.h.Studio.AddTile(e.ctx, studio.Draft{ID: "tile:" + id, Title: id, Kind: studio.Figure, Time: studio.ThisMonth, Width: studio.Small, Lines: []studio.Line{{Formula: formula}}})
	e.ok(err)
	return made
}

// shows returns the amount of such a tile in cents, and what the tile says when it has none.
func (e *books) shows(id string) (int64, studio.TroubleKind) {
	e.t.Helper()
	shown, err := e.h.Studio.Tile(e.ctx, "tile:"+id, studio.View{})
	e.ok(err)
	if shown.Trouble != nil {
		return 0, shown.Trouble.Kind
	}
	return shown.Lines[0].Value.Money.Amount, ""
}

func (e *books) want(when, tile string, cents int64, trouble studio.TroubleKind) {
	e.t.Helper()
	if now, says := e.shows(tile); now != cents || says != trouble {
		e.t.Errorf("%s the tile about the %s shows %d %q, want %d %q", when, tile, now, says, cents, trouble)
	}
}

// rewrite saves a record without its form.
func rewrite[T any](e *books, c kernel.Collection[T], id string, with func(*T)) kernel.Receipt {
	e.t.Helper()
	done, err := e.h.Kernel.Do(e.ctx, kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		value, err := kernel.Require(tx, c, id)
		if err != nil {
			return err
		}
		if with == nil {
			_, err = kernel.Delete(tx, c, id)
			return err
		}
		with(&value)
		return kernel.Put(tx, c, value)
	}})
	e.ok(err)
	return done
}

func (e *books) undo(done kernel.Receipt) {
	e.t.Helper()
	_, err := e.h.Kernel.Undo(e.ctx, done)
	e.ok(err)
}

// trips are books with a goal of $1,000.00, an event that cost $80.00 and a bill of $30.00, a tile about each, and an
// account and a budget with one.
func trips(t *testing.T) *books {
	t.Helper()
	e := newBooks(t)
	e.account("a", "Checking", domain.TypeChecking, "USD", 5000_00)
	_, err := e.h.Budgets.Add(e.ctx, budgets.Draft{ID: "b", Name: "Food", CategoryIDs: []string{"c-food"}, OwnerID: domain.GroupOwnerID, Period: budgets.Monthly, Amount: dollars(500_00), Day: e.day(15)})
	e.ok(err)
	e.goal("m", "Trip", 1000_00)
	e.event("m", "Trip", 80_00)
	e.bill("m", "Trip", 30_00)
	for id, formula := range map[string]string{"goal": "goal_trip_target", "event": "event_trip_spend", "bill": "recurring_trip_amount", "budget": "budget_food_limit", "account": "account_checking_cleared + 1"} {
		e.figure(id, formula)
	}
	return e
}

// Each record gets another name, somebody else takes the old one, and the record goes. All of it can be undone.
func TestAFigureStaysWithItsRecord(t *testing.T) {
	e := trips(t)
	was := map[string]int64{"goal": 1000_00, "event": 80_00, "bill": -30_00, "budget": 500_00}
	was["account"], _ = e.shows("account")
	all := func(when string) {
		t.Helper()
		for id, cents := range was {
			e.want(when, id, cents, "")
		}
	}
	all("at first")
	renamed := []kernel.Receipt{
		rewrite(e, kernel.Goals, "m", func(g *domain.Goal) { g.Name = "Journey" }),
		rewrite(e, kernel.Events, "m", func(v *domain.Event) { v.Name = "Journey" }),
		rewrite(e, kernel.Recurring, "m", func(r *domain.Recurring) { r.Label = "Journey" }),
		rewrite(e, kernel.Budgets, "b", func(b *domain.Budget) { b.Name = "Groceries" }),
		rewrite(e, kernel.Accounts, "a", func(a *domain.Account) { a.Name = "Everyday" }),
	}
	all("with another name")
	form, err := e.h.Studio.Form(e.ctx, studio.Seed{TileID: "tile:goal"})
	e.ok(err)
	if formula := form.Draft.Lines[0].Formula; formula != "goal_journey_target" {
		t.Errorf("the form has the formula %q", formula)
	}
	same, err := e.h.Studio.EditTile(e.ctx, studio.Edit{Draft: form.Draft, Stamp: form.Stamp})
	e.ok(err)
	if same.Changed() {
		t.Error("saving the form as it was changes something")
	}
	e.goal("a", "Trip", 7777_00)
	e.event("a", "Trip", 9_00)
	e.bill("a", "Trip", 11_00)
	all("when others have its name")
	for i := range renamed {
		e.undo(renamed[len(renamed)-1-i])
	}
	all("with its own name again, and another one that has it too")

	_, kept, err := placement(e, "tile:goal")
	e.ok(err)
	freed, err := e.h.Goals.Remove(e.ctx, "m")
	e.ok(err)
	e.want("without its record", "goal", 0, studio.GoneFigure)
	e.undo(freed.Receipt)
	all("with its record back")
	if _, now, err := placement(e, "tile:goal"); err != nil || !bytes.Equal(now, kept) {
		t.Errorf("after the Undo the tile is %s, and it was %s (%v)", now, kept, err)
	}
}

func placement(e *books, tileID string) (domain.Placement, []byte, error) {
	for _, p := range e.app.Placements("studio") {
		if p.ID == tileID && len(p.Spec.Graph) > 0 {
			return p, p.Spec.Graph, nil
		}
	}
	return domain.Placement{}, nil, kernel.ErrNotFound
}

// A figure of the household's own, a sentence of a page and a workflow hold on to their goal as a tile does.
func TestEveryPlaceWithAFormulaStaysWithItsRecord(t *testing.T) {
	e := trips(t)
	_, err := e.h.Studio.AddFigure(e.ctx, studio.FigureDraft{Name: "half", Title: "Half", Formula: "goal_trip_target / 2", Shown: studio.Amount})
	e.ok(err)
	e.figure("own", "half")
	_, err = e.h.Pages.Add(e.ctx, pages.Draft{ID: "p", Name: "Trips", Opening: "We want {{goal_trip_target}}."})
	e.ok(err)
	flow := workflows.Draft{ID: "w", Name: "w", On: true, Start: workflows.Start{Kind: workflows.StartTxnAdded}, Formula: "goal_trip_target < 2000",
		Actions: []workflows.Action{write("Aim {{ goal_trip_target }}")}}
	e.flow(flow)
	e.flow(flow) // Once more is no other workflow.
	e.goal("a", "Trip", 7777_00)
	rewrite(e, kernel.Goals, "m", func(g *domain.Goal) { g.Name = "Journey" })

	e.want("when another goal has its name", "own", 500_00, "")
	list, err := e.h.Pages.List(e.ctx)
	e.ok(err)
	page, err := e.h.Pages.Page(e.ctx, list.Pages[0].Slug)
	e.ok(err)
	if opening := list.Pages[0].Opening; opening != "We want {{goal_journey_target}}." || page.Opening.Words[1].Value.Money != dollars(1000_00) {
		t.Errorf("the page has the sentence %q and says %+v", opening, page.Opening)
	}
	_, err = e.add("shop", "a", "c-food", dollars(5_00), false, e.day(14))
	e.ok(err)
	if todos := strings.Join(e.todos(), ", "); todos != "Aim $1,000" && todos != "Aim $1000" {
		t.Errorf("the workflow wrote %q", todos)
	}
	form, err := e.h.Workflows.Form(e.ctx, workflows.Seed{WorkflowID: "w"})
	e.ok(err)
	if form.Draft.Only == nil || form.Draft.Only.Name != "goal_journey_target" || form.Draft.Actions[0].Title != "Aim {{ goal_journey_target }}" {
		t.Errorf("the form has the workflow %+v %+v", form.Draft.Only, form.Draft.Actions)
	}
}

// So does a to-do that is done once its goal is large enough.
func TestAToDoThatEndsByItselfStaysWithItsGoal(t *testing.T) {
	e := trips(t)
	_, err := e.h.Tasks.Add(e.ctx, tasks.Draft{ID: "raise", Title: "Raise the goal"})
	e.ok(err)
	rewrite(e, kernel.Tasks, "raise", func(task *domain.Task) { task.Resolve = &domain.TaskResolve{Condition: "goal_trip_target > 5000"} })
	done := func() bool { return e.app.Tasks()[0].Status == domain.StatusDone }
	rewrite(e, kernel.Goals, "m", func(g *domain.Goal) { g.Name = "Journey" })
	e.goal("a", "Trip", 7777_00)
	_, err = e.add("shop", "a", "c-food", dollars(5_00), false, e.day(14))
	e.ok(err)
	if done() {
		t.Error("another goal with the name ended the to-do")
	}
	rewrite(e, kernel.Goals, "m", func(g *domain.Goal) { g.TargetAmount = dollars(6000_00) })
	_, err = e.add("more", "a", "c-food", dollars(5_00), false, e.day(14))
	e.ok(err)
	if !done() {
		t.Error("its own goal did not end the to-do")
	}
}

// Undoing the adding of a budget that a figure of the household's own uses leaves a figure that says so, also when another
// budget has its name by then.
func TestAFigureSaysThatItsBudgetIsGone(t *testing.T) {
	e := newBooks(t)
	budget := func(id, category string, limit int64) kernel.Receipt {
		added, err := e.h.Budgets.Add(e.ctx, budgets.Draft{ID: id, Name: "Food", CategoryIDs: []string{category}, OwnerID: domain.GroupOwnerID, Period: budgets.Monthly, Amount: dollars(limit), Day: e.day(15)})
		e.ok(err)
		return added.Receipt
	}
	e.category("c-more", "More", categories.Spending)
	first := budget("z", "c-food", 500_00)
	_, err := e.h.Studio.AddFigure(e.ctx, studio.FigureDraft{Name: "twice", Title: "Twice", Formula: "budget_food_limit * 2", Shown: studio.Amount})
	e.ok(err)
	e.figure("own", "twice")
	e.want("at first", "own", 1000_00, "")
	e.undo(first)
	e.want("without its budget", "own", 0, studio.GoneFigure)
	budget("a", "c-more", 70_00)
	e.want("with another budget", "own", 0, studio.GoneFigure)
	shown, err := e.h.Studio.Tile(e.ctx, "tile:own", studio.View{})
	e.ok(err)
	if args := shown.Trouble.Problem.Args; len(args) != 1 || args[0] != "budget_food_limit" {
		t.Errorf("what is gone is called %v", args)
	}
}

// mark is what stands between a name and its field in a saved formula.
var mark = regexp.MustCompile(`__[0-9a-f]{12}`)

// The formulas of an earlier version have no marks. Of two goals with one name the older one is meant, whatever their ids
// are, and the tile says which. It stays with that one, and an Undo puts back exactly what was there.
func TestAFormulaOfAnEarlierVersionStaysWithTheOlderRecord(t *testing.T) {
	e := trips(t)
	e.now = e.now.AddDate(0, 0, 3)
	e.goal("a", "Trip", 7777_00)
	e.open(mark.ReplaceAll(e.file(), nil))
	if _, raw, err := placement(e, "tile:goal"); err != nil || !bytes.Contains(raw, []byte(`"goal_trip_target"`)) {
		t.Fatalf("the tile is not from an earlier version: %s %v", raw, err)
	}
	e.want("of an earlier version", "goal", 1000_00, "")
	shown, err := e.h.Studio.Tile(e.ctx, "tile:goal", studio.View{})
	e.ok(err)
	if len(shown.Twins) != 1 || shown.Twins[0] != (studio.Twin{Name: "Trip", Made: e.day(15)}) {
		t.Errorf("the tile says that it is about %+v", shown.Twins)
	}
	before, _, err := placement(e, "tile:goal")
	e.ok(err)
	freed, err := e.h.Goals.Remove(e.ctx, "m")
	e.ok(err)
	e.want("without the older goal", "goal", 0, studio.GoneFigure)
	e.want("without the older goal", "event", 80_00, "")
	e.undo(freed.Receipt)
	e.want("with the older goal back", "goal", 1000_00, "")
	if after, _, err := placement(e, "tile:goal"); err != nil || !bytes.Equal(after.Spec.Graph, before.Spec.Graph) {
		t.Errorf("the Undo left the tile as %s, and it was %s (%v)", after.Spec.Graph, before.Spec.Graph, err)
	}
	freed, err = e.h.Goals.Remove(e.ctx, "a")
	e.ok(err)
	if shown, err = e.h.Studio.Tile(e.ctx, "tile:goal", studio.View{}); err != nil || len(shown.Twins) != 0 || shown.Lines[0].Value.Money != dollars(1000_00) {
		t.Errorf("without the newer goal the tile shows %+v (%v)", shown, err)
	}
}

// An Undo can take away the older of two goals as well.
func TestAnUndoDoesNotMoveAnOldFormulaToAnotherGoal(t *testing.T) {
	e := newBooks(t)
	first := e.goal("m", "Trip", 1000_00)
	e.figure("goal", "goal_trip_target")
	e.goal("n", "Trip", 7777_00)
	raw := e.file()
	e.open(mark.ReplaceAll(raw, nil))
	e.undo(first)
	e.want("after its goal was undone", "goal", 0, studio.GoneFigure)
}

// Two devices that save the same formula for the same goal write the same, and a file takes it along.
func TestTwoDevicesNameARecordAlike(t *testing.T) {
	e := newBooks(t)
	e.goal("z", "Trip", 1000_00)
	other := newBooks(t)
	other.open(e.file())
	other.now = other.now.AddDate(0, 0, 1)
	other.goal("a", "Trip", 7777_00)
	for _, one := range []*books{e, other} {
		one.figure("goal", "goal_trip_target")
	}
	_, here, err := placement(e, "tile:goal")
	e.ok(err)
	if _, there, err := placement(other, "tile:goal"); err != nil || !bytes.Equal(here, there) || !mark.Match(here) {
		t.Errorf("one device has %s and the other one %s (%v)", here, there, err)
	}
	third := newBooks(t)
	third.open(other.file())
	third.want("from a file", "goal", 1000_00, "")
}

// Two households with a goal, an event and a bill of one name, and of one id, keep every tile with its own.
func TestTilesStayWithTheirRecordsWhenHouseholdsJoin(t *testing.T) {
	amounts := func(e *books) map[string]int64 {
		out := map[string]int64{}
		for _, id := range []string{"goal", "event", "bill"} {
			cents, trouble := e.shows(id)
			if trouble != "" {
				t.Errorf("the tile about the %s has %q", id, trouble)
			}
			out[id] = cents
		}
		return out
	}
	for _, old := range []bool{false, true} {
		target := trips(t)
		source := newBooks(t)
		source.now = source.now.AddDate(0, 0, -5) // Its records are the older ones.
		source.account("a", "Checking", domain.TypeChecking, "USD", 5000_00)
		source.goal("m", "Trip", 7777_00)
		source.event("m", "Trip", 9_00)
		source.bill("m", "Trip", 11_00)
		for id, formula := range map[string]string{"goal": "goal_trip_target", "event": "event_trip_spend", "bill": "recurring_trip_amount"} {
			source.figure("their-"+id, formula)
		}
		into, from := target.file(), source.file()
		if old {
			into, from = mark.ReplaceAll(into, nil), mark.ReplaceAll(from, nil)
		}
		_, _, both := joined(t, into, from)
		target.open(both)
		if now := amounts(target); now["goal"] != 1000_00 || now["event"] != 80_00 || now["bill"] != -30_00 {
			t.Errorf("old formulas %v: the tiles of the target show %v", old, now)
		}
		for id, cents := range map[string]int64{"their-goal": 7777_00, "their-event": 9_00, "their-bill": -11_00} {
			target.want("after joining", id, cents, "")
		}
		_, report, again := joined(t, both, from)
		if report.TotalAdded+report.Conflicts > 0 || !bytes.Equal(again, both) {
			t.Errorf("old formulas %v: joined once more, something is added: %+v", old, report.Collections)
		}
	}
}
