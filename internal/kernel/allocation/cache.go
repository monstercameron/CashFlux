// SPDX-License-Identifier: MIT

package allocation

import (
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/fixstep"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

var baseCacheDeps = []string{
	kernel.SettingsTable,
	kernel.SettingValues.Table(),
	kernel.Values.Table(),
	kernel.Accounts.Table(),
	kernel.BalanceSnapshots.Table(),
	kernel.Transactions.Table(),
	kernel.TxnLinks.Table(),
	kernel.Categories.Table(), // what is interest on a card
	kernel.Recurring.Table(),
	kernel.Cancellations.Table(),
	kernel.Goals.Table(),
	kernel.Earmarks.Table(),
	kernel.Workflows.Table(), // what they move by themselves
	kernel.WorkflowRuns.Table(),
	kernel.AllocProfiles.Table(),
	kernel.Members.Table(),
	kernel.History.Table(),
}

type allocBase struct {
	today         time.Time
	rates         currency.Rates
	keep          money.Money
	accounts      []domain.Account
	accountByID   map[string]domain.Account
	goals         []goalplan.Goal
	goalByID      map[string]goalplan.Goal
	holders       map[string]saving.Account
	owed          map[string]money.Money
	owedErr       map[string]error
	debtOf        map[string]domain.Account
	asksFor       map[string]domain.Account
	waiting       []domain.Earmark
	waitingStamps map[string]kernel.Stamp
	members       []Choice
	spend         saving.ToSpend
	month         cashflow.TypicalMonth
	cash, left    int64
	missing       []string
	stored        stored
	leftOut       map[string]bool
	step          *fixstep.Step
	openQuestion  string
	stepErr       error
}

func cachedBook(r kernel.Reader, now time.Time) (*book, error) {
	base, err := kernel.Cached(r, "allocation.base", dateutil.DayZoneKey(now), baseCacheDeps, cloneBase, func() (allocBase, error) {
		return buildBase(r, now)
	})
	if err != nil {
		return nil, err
	}
	return bookFromBase(r, base), nil
}

func buildBase(r kernel.Reader, now time.Time) (allocBase, error) {
	b, err := readRecords(r, now)
	if err != nil {
		return allocBase{}, err
	}
	if err := kernel.Turn(r); err != nil {
		return allocBase{}, err
	}
	out := allocBase{
		today:         b.Today,
		rates:         b.Rates,
		keep:          b.Keep,
		accounts:      b.Accounts,
		accountByID:   make(map[string]domain.Account, len(b.Accounts)),
		goals:         b.Goals,
		goalByID:      make(map[string]goalplan.Goal, len(b.Goals)),
		holders:       make(map[string]saving.Account, len(b.Accounts)),
		owed:          map[string]money.Money{},
		debtOf:        map[string]domain.Account{},
		asksFor:       map[string]domain.Account{},
		waiting:       b.waiting,
		waitingStamps: make(map[string]kernel.Stamp, len(b.waiting)),
		spend:         b.spend,
		month:         b.Month,
		cash:          b.cash,
		left:          b.left,
		missing:       b.missing,
		stored:        b.stored,
		leftOut:       map[string]bool{},
	}
	if err := fillBaseAccounts(r, b, &out); err != nil {
		return allocBase{}, err
	}
	if err := fillBaseGoalsAndMeta(r, b, &out); err != nil {
		return allocBase{}, err
	}
	if err := kernel.Turn(r); err != nil {
		return allocBase{}, err
	}
	if b.stored.rules.Mix == MixPlan {
		out.step, out.openQuestion, out.stepErr = b.next(now)
	}
	return out, nil
}

func fillBaseAccounts(r kernel.Reader, b *book, out *allocBase) error {
	for _, a := range b.Accounts {
		out.accountByID[a.ID] = a
		if h, ok := b.Book.Holder(a.ID); ok {
			out.holders[a.ID] = h
		}
		if a.Archived {
			continue
		}
		if kept, err := b.stored.leftOut(r, "account:"+a.ID); err != nil {
			return err
		} else if kept {
			out.leftOut["account:"+a.ID] = true
		}
		if a.Type != domain.TypeUtilities {
			amt, oErr := b.Book.Owed(a)
			if oErr != nil {
				if out.owedErr == nil {
					out.owedErr = map[string]error{}
				}
				out.owedErr[a.ID] = oErr
			} else {
				out.owed[a.ID] = amt
			}
		}
	}
	return nil
}

func fillBaseGoalsAndMeta(r kernel.Reader, b *book, out *allocBase) error {
	for _, g := range b.Goals {
		out.goalByID[g.ID] = g
		if d, ok := b.Book.Debt(g.Goal); ok {
			out.debtOf[g.ID] = d
		}
		if d, ok := b.Book.AsksFor(g.Goal); ok {
			out.asksFor[g.ID] = d
		}
		if g.Active() {
			if kept, err := b.stored.leftOut(r, "goal:"+g.ID); err != nil {
				return err
			} else if kept {
				out.leftOut["goal:"+g.ID] = true
			}
		}
	}
	for _, e := range b.waiting {
		st, err := kernel.StampOf(r, kernel.Earmarks, e.ID)
		if err != nil {
			return err
		}
		out.waitingStamps[e.ID] = st
	}
	members, err := kernel.List(r, kernel.Members)
	if err != nil {
		return err
	}
	for _, m := range members {
		out.members = append(out.members, Choice{ID: m.ID, Name: m.Name})
	}
	slices.SortFunc(out.members, byName)
	return nil
}

func bookFromBase(r kernel.Reader, base allocBase) *book {
	return &book{
		Book: saving.Book{
			Book:  dues.Book{Today: base.today, Rates: base.rates, Keep: base.keep, Accounts: base.accounts},
			Goals: base.goals,
			Month: base.month,
		},
		r:       r,
		waiting: base.waiting,
		spend:   base.spend,
		cash:    base.cash,
		left:    base.left,
		missing: base.missing,
		stored:  base.stored,
		cached:  &base,
	}
}

func cloneBase(in allocBase) allocBase {
	out := in
	out.rates.Rates = maps.Clone(in.rates.Rates)
	out.accounts = slices.Clone(in.accounts)
	out.accountByID = maps.Clone(in.accountByID)
	out.goals = slices.Clone(in.goals)
	out.goalByID = maps.Clone(in.goalByID)
	out.holders = maps.Clone(in.holders)
	out.owed = maps.Clone(in.owed)
	out.owedErr = maps.Clone(in.owedErr)
	out.debtOf = maps.Clone(in.debtOf)
	out.asksFor = maps.Clone(in.asksFor)
	out.waiting = slices.Clone(in.waiting)
	out.waitingStamps = maps.Clone(in.waitingStamps)
	out.members = slices.Clone(in.members)
	out.spend = cloneToSpend(in.spend)
	out.month = in.month
	out.month.Flows = slices.Clone(in.month.Flows)
	out.month.Missing = slices.Clone(in.month.Missing)
	out.missing = slices.Clone(in.missing)
	out.stored = cloneStored(in.stored)
	out.leftOut = maps.Clone(in.leftOut)
	out.step = cloneStep(in.step)
	return out
}

func cloneTotal(in kernel.Total) kernel.Total {
	in.Missing = slices.Clone(in.Missing)
	return in
}

func cloneToSpend(in saving.ToSpend) saving.ToSpend {
	out := in
	out.Cash = cloneTotal(in.Cash)
	out.Overdrawn = cloneTotal(in.Overdrawn)
	out.Late = cloneTotal(in.Late)
	out.Bills = cloneTotal(in.Bills)
	out.Aside = cloneTotal(in.Aside)
	out.Goals = cloneTotal(in.Goals)
	if in.GoalsFlat != nil {
		flat := *in.GoalsFlat
		out.GoalsFlat = &flat
	}
	out.Planned = cloneTotal(in.Planned)
	out.Left = cloneTotal(in.Left)
	out.Accounts = slices.Clone(in.Accounts)
	out.OverdrawnAccounts = slices.Clone(in.OverdrawnAccounts)
	out.Owed.Late = slices.Clone(in.Owed.Late)
	out.Owed.Open = slices.Clone(in.Owed.Open)
	out.Owed.Each = maps.Clone(in.Owed.Each)
	out.Loose = cloneTotal(in.Loose)
	return out
}

func cloneStored(in stored) stored {
	out := in
	if in.rules.Most != nil {
		m := *in.rules.Most
		out.rules.Most = &m
	}
	out.rules.Points = slices.Clone(in.rules.Points)
	out.book.Instructions = slices.Clone(in.book.Instructions)
	out.own = slices.Clone(in.own)
	return out
}

func cloneStep(in *fixstep.Step) *fixstep.Step {
	if in == nil {
		return nil
	}
	out := *in
	out.Debts = slices.Clone(in.Debts)
	out.Answers = slices.Clone(in.Answers)
	if in.Savings != nil {
		s := *in.Savings
		s.Cash.Missing = slices.Clone(in.Savings.Cash.Missing)
		out.Savings = &s
	}
	return &out
}
