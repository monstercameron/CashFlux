// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package goals_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/goals"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// fake is the example whose commands also commit something real, so that a test can undo them. It
// remembers what it was asked to do.
type fake struct {
	goals.API
	events events.API

	mu       sync.Mutex
	calls    []string
	last     any                   // what the last command was given
	refuse   error                 // what the next command answers
	edit     func(*goals.Page)     // changes what Page returns
	editGoal func(*goals.Goal)     // changes what Goal returns
	propose  func(*goals.Proposal) // changes what Proposal returns
	outcome  func(*goals.Outcome)  // changes what Outcome returns
	choose   func(*goals.Choices)  // changes what Choices returns
	asked    []goals.ProposalAsk   // what Proposal was asked
	photos   page.ReadPhoto        // the files of the household, or nil without them
}

func (f *fake) Page(ctx context.Context, view goals.View) (goals.Page, error) {
	out, err := f.API.Page(ctx, view)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.edit != nil {
		f.edit(&out)
	}
	return out, err
}

func (f *fake) Goal(ctx context.Context, id string) (goals.Goal, error) {
	out, err := f.API.Goal(ctx, id)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.editGoal != nil && err == nil {
		f.editGoal(&out)
	}
	return out, err
}

func (f *fake) Choices(ctx context.Context) (goals.Choices, error) {
	out, err := f.API.Choices(ctx)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.choose != nil {
		f.choose(&out)
	}
	return out, err
}

func (f *fake) Proposal(ctx context.Context, ask goals.ProposalAsk) (goals.Proposal, error) {
	out, err := f.API.Proposal(ctx, ask)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, ask)
	if f.propose != nil {
		f.propose(&out)
	}
	return out, err
}

func (f *fake) Outcome(ctx context.Context, ask goals.OutcomeAsk) (goals.Outcome, error) {
	out, err := f.API.Outcome(ctx, ask)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.outcome != nil {
		f.outcome(&out)
	}
	return out, err
}

// command notes a call and answers with a receipt that the kernel can undo.
func (f *fake) command(ctx context.Context, call string, given any, do func() error) (kernel.Receipt, error) {
	f.mu.Lock()
	refuse := f.refuse
	f.calls, f.last, f.refuse = append(f.calls, call), given, nil
	f.mu.Unlock()
	if refuse != nil {
		return kernel.Receipt{}, refuse
	}
	if err := do(); err != nil {
		return kernel.Receipt{}, err
	}
	added, err := f.events.Add(ctx, events.Draft{ID: kernel.NewID(), Name: call, FirstDay: day(2025, 1, 1)})
	return added.Receipt, err
}

// done drops the empty receipt of the example.
func done(_ kernel.Receipt, err error) error { return err }

func (f *fake) SetAsideAll(ctx context.Context, plan goals.Plan) (kernel.Receipt, error) {
	return f.command(ctx, "all", plan, func() error { return done(f.API.SetAsideAll(ctx, plan)) })
}

func (f *fake) SetAside(ctx context.Context, a goals.SetAside) (goals.Aside, error) {
	receipt, err := f.command(ctx, "aside "+a.GoalID, a, func() error { _, err := f.API.SetAside(ctx, a); return err })
	return goals.Aside{Receipt: receipt}, err
}

func (f *fake) TakeOut(ctx context.Context, out goals.TakeOut) (kernel.Receipt, error) {
	return f.command(ctx, "take "+out.GoalID, out, func() error { return done(f.API.TakeOut(ctx, out)) })
}

func (f *fake) Locate(ctx context.Context, l goals.Locate) (kernel.Receipt, error) {
	return f.command(ctx, "locate "+l.GoalID, l, func() error { return done(f.API.Locate(ctx, l)) })
}

func (f *fake) TakeBack(ctx context.Context, id, entry string) (kernel.Receipt, error) {
	return f.command(ctx, "back "+entry, id, func() error { return done(f.API.TakeBack(ctx, id, entry)) })
}

func (f *fake) Add(ctx context.Context, d goals.Draft) (kernel.Receipt, error) {
	return f.command(ctx, "add", d, func() error { return done(f.API.Add(ctx, d)) })
}

func (f *fake) Edit(ctx context.Context, e goals.Edit) (kernel.Receipt, error) {
	return f.command(ctx, "edit "+e.ID, e, func() error { return done(f.API.Edit(ctx, e)) })
}

func (f *fake) Remove(ctx context.Context, id string) (goals.Freed, error) {
	return f.freed(ctx, "remove "+id, func() (goals.Freed, error) { return f.API.Remove(ctx, id) })
}

func (f *fake) Finish(ctx context.Context, id string) (goals.Freed, error) {
	return f.freed(ctx, "finish "+id, func() (goals.Freed, error) { return f.API.Finish(ctx, id) })
}

func (f *fake) AnswerDebt(ctx context.Context, goalID, accountID string, yes bool) (goals.Freed, error) {
	out, err := f.freed(ctx, "debt "+goalID, func() (goals.Freed, error) { return f.API.AnswerDebt(ctx, goalID, accountID, yes) })
	f.mu.Lock()
	defer f.mu.Unlock()
	f.last = []any{accountID, yes}
	if yes && err == nil {
		out.Amount = pointer(total(20_00))
	}
	return out, err
}

func (f *fake) freed(ctx context.Context, call string, do func() (goals.Freed, error)) (out goals.Freed, err error) {
	out.Receipt, err = f.command(ctx, call, nil, func() error {
		freed, err := do()
		out.Amount = freed.Amount
		return err
	})
	return out, err
}

func (f *fake) SetPlan(ctx context.Context, id string, monthly *money.Money) (kernel.Receipt, error) {
	return f.command(ctx, "plan "+id, monthly, func() error { return done(f.API.SetPlan(ctx, id, monthly)) })
}

func (f *fake) SetDay(ctx context.Context, id string, to time.Time) (kernel.Receipt, error) {
	return f.command(ctx, "day "+id, to, func() error { return done(f.API.SetDay(ctx, id, to)) })
}

func (f *fake) Pause(ctx context.Context, id string, until time.Time) (kernel.Receipt, error) {
	return f.command(ctx, "pause "+id, until, func() error { return done(f.API.Pause(ctx, id, until)) })
}

func (f *fake) Resume(ctx context.Context, id string) (kernel.Receipt, error) {
	return f.command(ctx, "resume "+id, nil, func() error { return done(f.API.Resume(ctx, id)) })
}

func (f *fake) Reopen(ctx context.Context, id string) (kernel.Receipt, error) {
	return f.command(ctx, "reopen "+id, nil, func() error { return done(f.API.Reopen(ctx, id)) })
}

func (f *fake) SetDone(ctx context.Context, id string, isDone bool) (kernel.Receipt, error) {
	return f.command(ctx, "done "+id, isDone, func() error { return done(f.API.SetDone(ctx, id, isDone)) })
}

func (f *fake) CheckIn(ctx context.Context, id string) (kernel.Receipt, error) {
	return f.command(ctx, "check "+id, nil, func() error { return done(f.API.CheckIn(ctx, id)) })
}

func (f *fake) SetOrder(ctx context.Context, ids []string) (kernel.Receipt, error) {
	return f.command(ctx, "order", ids, func() error { return done(f.API.SetOrder(ctx, ids)) })
}

func (f *fake) SetRoundUps(ctx context.Context, rule goals.RoundUpRule) (kernel.Receipt, error) {
	return f.command(ctx, "roundups", rule, func() error { return done(f.API.SetRoundUps(ctx, rule)) })
}

func (f *fake) AddPhoto(ctx context.Context, id string, photo goals.Photo) (kernel.Receipt, error) {
	return f.command(ctx, "photo "+id, photo, func() error { return done(f.API.AddPhoto(ctx, id, photo)) })
}

func (f *fake) SetPhoto(ctx context.Context, id, fileID string) (kernel.Receipt, error) {
	return f.command(ctx, "show "+id, fileID, func() error { return done(f.API.SetPhoto(ctx, id, fileID)) })
}

func (f *fake) SetPhotoText(ctx context.Context, id, text string) (kernel.Receipt, error) {
	return f.command(ctx, "words "+id, text, func() error { return done(f.API.SetPhotoText(ctx, id, text)) })
}

func (f *fake) refuseNext(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.refuse = err
}

func (f *fake) called(call string) func() bool {
	return func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return slices.Contains(f.calls, call)
	}
}

// given is what the last command got.
func given[T any](t *testing.T, f *fake) T {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	out, ok := f.last.(T)
	if !ok {
		t.Fatalf("the last command got %#v", f.last)
	}
	return out
}

// screen is the page with the fake behind it.
type screen struct {
	*webuitest.Screen
	api *fake
}

func open(t *testing.T, address string, change ...func(*fake)) screen {
	t.Helper()
	app := webuitest.New(t)
	api := &fake{API: page.Example(), events: events.New(app.Kernel)}
	for _, f := range change {
		f(api)
	}
	return screen{app.Open(t, "/goals", address, page.WithPhotos(api.photos)(api), page.Copy), api}
}

func (s screen) sees(texts ...string) {
	for _, text := range texts {
		s.WaitFor("the text "+text, func() bool { return strings.Contains(s.Text(), text) })
	}
}

func (s screen) lacks(text string) {
	s.WaitFor("no "+text, func() bool { return !strings.Contains(s.Text(), text) })
}

func (s screen) closes() {
	s.WaitFor("the drawer to close", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
}

// drawer is the text of the open drawer.
func (s screen) drawer() string {
	var out string
	for _, el := range s.QueryAll(`[role="dialog"]`) {
		out += el.Text()
	}
	return webuitest.PlainText(out)
}

func (s screen) drawerSays(texts ...string) {
	for _, text := range texts {
		s.WaitFor("a drawer with "+text, func() bool { return strings.Contains(s.drawer(), text) })
	}
}

// inDrawer presses a button of the open drawer. The page behind it can have one of the same name.
func (s screen) inDrawer(name string) { s.pressIn(`[role="dialog"]`, name) }

func (s screen) pressIn(area, name string) {
	find := func() *testkit.TestEl {
		for _, button := range s.QueryAll(area + " button") {
			if strings.TrimSpace(strings.TrimSuffix(button.Text(), "▾")) == name {
				return button
			}
		}
		return nil
	}
	s.WaitFor("the button "+name, func() bool { return find() != nil })
	s.User.Click(find())
}

// more presses an entry of the menu of the open drawer.
func (s screen) more(entry string) {
	s.inDrawer("More")
	s.Press("menuitem", entry)
}

// enter puts text into a field at once. What the kernel says about it arrives while a person types,
// and in a native build in between two keys.
func (s screen) enter(label, text string) { s.Field(label).Input(text) }

// names types the name of a new goal. The field is drawn anew when its ideas arrive and as fewer of
// them match, so each letter goes to the one that is there.
func (s screen) names(name string) {
	const field = "What is it for?"
	s.WaitFor("the ideas", func() bool {
		if len(s.QueryAll(`[role="option"]`)) > 0 {
			return true
		}
		s.User.Press(s.Field(field), "ArrowDown") // again when the field was drawn anew meanwhile
		return false
	})
	for _, letter := range name {
		s.User.Type(s.Field(field), string(letter))
	}
	s.User.Press(s.Field(field), "Enter")
}

// saves waits for the message of a change, takes it back and waits for that.
func (s screen) saves(call, message string) {
	s.WaitFor("the command "+call, s.api.called(call))
	s.sees(message)
	s.Press("button", "Undo")
	s.lacks(message)
}

func day(year int, month time.Month, of int) time.Time {
	return time.Date(year, month, of, 0, 0, 0, 0, time.UTC)
}

func usd(cents int64) money.Money { return money.New(cents, "USD") }

func total(cents int64, missing ...string) kernel.Total {
	return kernel.Total{Amount: usd(cents), Missing: missing}
}

func pointer[T any](v T) *T { return &v }

// pressSubmit saves the form of the open drawer.
func (s screen) pressSubmit() {
	const button = `[role="dialog"] button[type="submit"]`
	s.WaitFor("a form", func() bool { return len(s.QueryAll(button)) > 0 })
	s.User.Click(s.QueryAll(button)[0])
}
