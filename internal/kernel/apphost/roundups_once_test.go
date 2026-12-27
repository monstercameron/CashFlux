// SPDX-License-Identifier: MIT

package apphost

import (
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/roundups"
)

// leftBooks is a household with a checking account, a card, savings and two goals that save there.
type leftBooks struct {
	t    *testing.T
	app  *appstate.App
	host *Host
	now  time.Time
}

func newLeftBooks(t *testing.T) *leftBooks {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	b := &leftBooks{t: t, app: app, now: time.Date(2026, time.April, 15, 18, 0, 0, 0, time.FixedZone("", -4*3600))}
	app.SetClock(func() time.Time { return b.now })
	dev := new(household.Memory)
	b.host, err = New(app, Options{Device: dev, Settings: device.New(app, device.Options{})})
	b.ok(kernel.Receipt{}, err)
	b.ok(b.host.Household.AddPerson(t.Context(), household.PersonDraft{ID: "m1", Name: "Alice", Role: domain.RoleOwner}))
	_ = dev.Choose("m1")
	b.ok(b.host.Categories.Add(t.Context(), categories.Draft{ID: "food", Name: "Food", Kind: categories.Spending}))
	for id, kind := range map[string]domain.AccountType{"checking": domain.TypeChecking, "card": domain.TypeCreditCard, "savings": domain.TypeSavings} {
		b.ok(b.host.Accounts.Add(t.Context(), accounts.Draft{ID: id, Start: &accounts.Start{Amount: money.New(3000_00, "USD")}, Details: accountedit.Details{Name: id, Type: kind, Currency: "USD", OwnerID: domain.GroupOwnerID}}))
	}
	target := money.New(1000_00, "USD")
	for _, id := range []string{"trip", "bike"} {
		b.ok(b.host.Goals.Add(t.Context(), goals.Draft{ID: id, Name: id, Measure: goals.Money, Currency: "USD", Target: &target, AccountID: "savings", OwnerID: domain.GroupOwnerID}))
	}
	return b
}

func (b *leftBooks) ok(receipt kernel.Receipt, err error) kernel.Receipt {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
	b.now = b.now.Add(time.Minute)
	return receipt
}

func (b *leftBooks) refused(err error, code string) {
	b.t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || !slices.ContainsFunc(invalid.Problems, func(p kernel.Problem) bool { return p.Code == code }) {
		b.t.Errorf("got %v, want it refused with %s", err, code)
	}
}

func (b *leftBooks) buys(id, account string, minor int64) kernel.Receipt {
	b.t.Helper()
	amount := money.New(minor, "USD")
	return b.ok(b.host.Transactions.Add(b.t.Context(), transactions.Draft{ID: id, AccountID: account, CategoryID: "food", Payee: id, Amount: &amount,
		Day: time.Date(b.now.Year(), b.now.Month(), b.now.Day(), 0, 0, 0, 0, time.UTC)}))
}

func (b *leftBooks) inGoals(on bool) (kernel.Receipt, error) {
	return b.host.Goals.SetRoundUps(b.t.Context(), goals.RoundUpRule{On: on, GoalID: "trip"})
}

func (b *leftBooks) jar() int64 {
	b.t.Helper()
	got, err := b.host.Goals.RoundUps(b.t.Context())
	b.ok(kernel.Receipt{}, err)
	return got.Amount.Amount.Amount
}

// ready is the ready workflow for rounding up, filled in.
func (b *leftBooks) ready(on bool) workflows.Draft {
	b.t.Helper()
	form, err := b.host.Workflows.Form(b.t.Context(), workflows.Seed{ReadyID: workflows.RoundUpID})
	b.ok(kernel.Receipt{}, err)
	form.Draft.On, form.Draft.Name = on, "Coins"
	form.Draft.Actions = []workflows.Action{{Kind: workflows.ActionRoundUp, FromAccountID: "checking", ToAccountID: "savings", Step: 1}}
	return form.Draft
}

func (b *leftBooks) monthly() int64 {
	b.t.Helper()
	moved, err := b.host.Accounts.RunMonthlyRoundUp(b.t.Context(), "Round-up savings")
	b.ok(moved.Receipt, err)
	return moved.Amount.Amount
}

func TestRoundingUpIsOnInOnePlaceOnly(t *testing.T) {
	b := newLeftBooks(t)
	ctx := t.Context()
	b.ok(b.inGoals(true))
	_, err := b.host.Workflows.Add(ctx, b.ready(true))
	b.refused(err, workflows.ProblemRoundUpTwice)
	b.ok(b.host.Workflows.Add(ctx, b.ready(false)))
	_, err = b.host.Workflows.SetOn(ctx, workflows.RoundUpID, true)
	b.refused(err, workflows.ProblemRoundUpTwice)
	form, err := b.host.Workflows.Form(ctx, workflows.Seed{WorkflowID: workflows.RoundUpID})
	b.ok(kernel.Receipt{}, err)
	form.Draft.On = true
	_, err = b.host.Workflows.Edit(ctx, workflows.Edit{Draft: form.Draft, Stamp: form.Stamp})
	b.refused(err, workflows.ProblemRoundUpTwice)

	b.ok(b.inGoals(false))
	b.ok(b.host.Workflows.SetOn(ctx, workflows.RoundUpID, true))
	_, err = b.inGoals(true)
	b.refused(err, goals.ProblemRoundUpTwice)
}

// An Undo of an older change does not turn the second one on, and says why. The Undo right after a change works.
func TestAnUndoTurnsRoundingUpOnInOnePlaceOnly(t *testing.T) {
	u := newUndoing(t)
	u.account("s", "Savings", domain.TypeSavings, 100_00)
	u.done(u.goal("g", "s"))
	inGoals := func(on bool) (kernel.Receipt, error) {
		return u.h.Goals.SetRoundUps(u.ctx, goals.RoundUpRule{On: on, GoalID: "g"})
	}
	form, err := u.h.Workflows.Form(u.ctx, workflows.Seed{ReadyID: workflows.RoundUpID})
	u.ok(err)
	form.Draft.On, form.Draft.Name = false, "Coins"
	form.Draft.Actions = []workflows.Action{{Kind: workflows.ActionRoundUp, FromAccountID: "a", ToAccountID: "s", Step: 1}}
	u.done(u.h.Workflows.Add(u.ctx, form.Draft))
	monthly := func(on bool) (kernel.Receipt, error) { return u.h.Workflows.SetOn(u.ctx, workflows.RoundUpID, on) }

	u.done(inGoals(true))
	u.thereAndBack(u.done(inGoals(false))) // which leaves it on
	off := u.done(inGoals(false))
	u.thereAndBack(u.done(monthly(true)))
	u.done(monthly(true))
	u.refused(off.EntryID, goals.RuleRoundUpOnce)

	off = u.done(monthly(false))
	u.done(inGoals(true))
	u.refused(off.EntryID, goals.RuleRoundUpOnce)

	freed, err := u.h.Goals.Remove(u.ctx, "g")
	removed := u.done(freed.Receipt, err)
	u.done(monthly(true))
	u.refused(removed.EntryID, goals.RuleRoundUpOnce)
	u.done(monthly(false))
	if got := u.undo(removed.EntryID); got != "" {
		t.Errorf("nothing stands in the way any more, and the goal does not come back: %s", got)
	}
}

// Preferences that nobody can read keep nobody from saving something else.
func TestDamagedPreferencesStopNoGoal(t *testing.T) {
	b := newLeftBooks(t)
	b.ok(kernel.Receipt{}, b.app.Store().SetSettingKV("cashflux:prefs", "{broken"))
	b.ok(b.host.Kernel.Do(t.Context(), kernel.Command{Name: "test.rename", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		goal, err := kernel.Require(tx, kernel.Goals, "trip")
		if err != nil {
			return err
		}
		goal.Name = "Holiday"
		return kernel.Put(tx, kernel.Goals, goal)
	}}))
}

// Going from one place to the other rounds no purchase up twice.
func TestThePlaceOfRoundingUpChangesInTheMiddleOfAMonth(t *testing.T) {
	b := newLeftBooks(t)
	b.ok(b.inGoals(true))
	b.buys("bakery", "checking", 4_30)
	proposal, err := b.host.Goals.Proposal(t.Context(), goals.ProposalAsk{})
	b.ok(kernel.Receipt{}, err)
	if proposal.RoundUp == nil || proposal.RoundUp.Amount.Amount != 70 {
		t.Fatalf("the plan has %+v", proposal.RoundUp)
	}
	proposal.Plan.ID = "april"
	b.ok(b.host.Goals.SetAsideAll(t.Context(), proposal.Plan))
	b.ok(b.inGoals(false))
	b.ok(b.host.Workflows.Add(t.Context(), b.ready(true)))
	b.monthly()
	b.now = b.now.AddDate(0, 0, 3)
	b.buys("cinema", "checking", 9_80)
	b.now = time.Date(2026, time.May, 2, 12, 0, 0, 0, time.UTC)
	if moved := b.monthly(); moved != 20 {
		t.Errorf("the workflow moved %d, want 20 for the cinema alone", moved)
	}
}

// Books of an earlier version can have both on. The rule on Goals counts, and the workflow says why it rests.
func TestOldBooksWithBothOnRoundUpOnce(t *testing.T) {
	b := newLeftBooks(t)
	raw, err := (roundups.Rule{Enabled: true, TargetGoalID: "trip"}).Starting(time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)).Encode()
	b.ok(kernel.Receipt{}, err)
	for _, err := range []error{b.app.SetKV(roundups.RuleKey, raw), b.app.Store().SetSettingKV("cashflux:prefs",
		`{"roundUpEnabled":true,"roundUpFromAccountId":"checking","roundUpToAccountId":"savings","roundUpLastPeriod":"2026-03"}`)} {
		b.ok(kernel.Receipt{}, err)
	}
	b.buys("bakery", "checking", 4_30)
	b.now = time.Date(2026, time.May, 2, 12, 0, 0, 0, time.UTC)
	if moved := b.monthly(); moved != 0 || b.jar() != 70 {
		t.Errorf("the workflow moved %d and %d wait for the goal, want 0 and 70", moved, b.jar())
	}
	page, err := b.host.Workflows.Page(t.Context())
	b.ok(kernel.Receipt{}, err)
	if len(page.Failed) != 1 || page.Failed[0].Reason != workflows.ProblemRoundUpTwice || page.On[0].CanRun {
		t.Errorf("Workflows says %+v", page.Failed)
	}
	b.buys("shop", "card", 1_50) // everything else can still be saved
	b.ok(b.host.Workflows.SetOn(t.Context(), workflows.RoundUpID, false))
}
