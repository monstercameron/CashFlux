// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

// today is whoever knows the day: the kernel, or a change that is being made.
type today interface{ Today() time.Time }

func (s service) Proposal(ctx context.Context, asked ProposalAsk) (Proposal, error) {
	return ask(ctx, s, func(in look) (Proposal, error) { return in.proposal(asked, s.k) })
}

// sharing is a proposal while it is made.
type sharing struct {
	in    look
	out   Proposal
	left  map[string]int64 // what each account can still give
	free  int64            // what all of them together can, in the household's currency
	given []money.Money
}

func (in look) proposal(asked ProposalAsk, k today) (Proposal, error) {
	p := &sharing{in: in, left: map[string]int64{}, out: Proposal{Plan: Plan{ID: asked.ID, Stamps: map[string]kernel.Stamp{}}}}
	whose := in.money(asked.MemberID)
	accounts := within(in.Holders(), whose)
	for _, a := range accounts {
		p.left[a.ID] = a.Free.Amount
	}
	var err error
	if p.out.Free, _, err = in.FreeForGoals(whose); err != nil {
		return p.out, err
	}
	p.free = p.out.Free.Amount.Amount
	var rows []goalplan.Goal
	view := View{MemberID: asked.MemberID}
	for _, g := range in.Goals {
		if g.Active() && g.Known() && view.shows(g.Goal) {
			rows = append(rows, g)
		}
	}
	places := make([]*saving.Account, len(rows))
	for i, g := range rows {
		if _, pays := in.Debt(g.Goal); pays {
			continue
		}
		if places[i], err = in.placeFor(g, whose); err != nil {
			return p.out, err
		}
		// What a person typed stays as it is, so the others get what is left after it.
		if typed := asked.Amounts[g.ID]; typed != nil && places[i] != nil && typed.IsPositive() {
			p.left[places[i].ID] -= min(typed.Amount, max(p.left[places[i].ID], 0))
			if _, err := p.within(*typed); err != nil {
				return p.out, err
			}
		}
	}
	short, wanting := false, false
	var needs, debts []money.Money
	for i, g := range rows {
		needs = append(needs, g.Needs)
		if in.forDebt(g.Goal) {
			debts = append(debts, g.Needs)
		}
		if row, aside, err := p.debt(g, asked); err != nil {
			return p.out, err
		} else if aside {
			p.out.Rows = append(p.out.Rows, row)
			continue
		}
		wanting = wanting || g.Needs.IsPositive()
		if places[i] == nil {
			continue
		}
		row, err := p.row(g, *places[i], asked)
		if err != nil {
			return p.out, err
		}
		short = short || row.Less
		p.out.Rows = append(p.out.Rows, row)
	}
	if err := p.roundUp(rows, asked, k); err != nil {
		return p.out, err
	}
	if p.out.Debts, err = in.sum(debts...); err != nil {
		return p.out, err
	}
	return p.finish(needs, short, wanting, len(accounts))
}

// debt returns the row of a goal that nothing is proposed for, because it pays off a debt or may do so. A
// person can still type an amount for one that only looks like it. What it needs this month is kept back,
// so the goals after it do not get what the debt has to have.
func (p *sharing) debt(g goalplan.Goal, asked ProposalAsk) (Proposed, bool, error) {
	pays, asks, err := p.in.debts(g.Goal)
	if err != nil || pays == nil && (asks == nil || asked.Amounts[g.ID] != nil) {
		return Proposed{}, false, err
	}
	if _, err := p.within(g.Needs); err != nil {
		return Proposed{}, false, err
	}
	return Proposed{GoalID: g.ID, Goal: g.Name, Currency: g.TargetAmount.Currency, ToGo: ptr(g.ToGo), Pays: pays, Asks: asks}, true, nil
}

// within keeps the accounts of a view.
func within(accounts []saving.Account, view saving.View) []saving.Account {
	return slices.DeleteFunc(accounts, func(a saving.Account) bool { return view.Account != nil && !view.Account(a.ID) })
}

// placeFor picks the account of a view for a goal, or nil when there is none: nobody sets the money of another
// person aside from the view of one.
func (in look) placeFor(g goalplan.Goal, view saving.View) (*saving.Account, error) {
	accounts, err := in.likeliest(g)
	if accounts = within(accounts, view); err != nil || len(accounts) == 0 {
		return nil, err
	}
	return &accounts[0], nil
}

func (p *sharing) row(g goalplan.Goal, a saving.Account, asked ProposalAsk) (Proposed, error) {
	row := Proposed{GoalID: g.ID, Goal: g.Name, AccountID: a.ID, Account: a.Name, Currency: a.Currency, ToGo: ptr(g.ToGo)}
	typed, touched := asked.Amounts[g.ID]
	if touched {
		if typed == nil {
			return row, nil
		}
		row.Amount = typed
		p.check(g.ID, a, *typed)
		if typed.IsPositive() && typed.Currency == a.Currency {
			return row, p.give(g.ID, a.ID, *typed)
		}
		return row, nil
	}
	need, err := convertDown(g.Needs, a.Currency, p.in.Rates)
	if err != nil {
		return row, nil // without a rate nothing can be proposed there
	}
	gets, err := p.within(money.New(min(need.Amount, max(p.left[a.ID], 0)), a.Currency))
	if err != nil {
		return row, err
	}
	row.Less = gets.Amount < need.Amount
	if gets.IsZero() {
		return row, nil
	}
	p.left[a.ID] -= gets.Amount
	row.Amount = &gets
	return row, p.give(g.ID, a.ID, gets)
}

// within lowers an amount to what is free in all accounts together, and takes it off that. An amount
// without a rate is in no sum, so it stays as it is.
func (p *sharing) within(amount money.Money) (money.Money, error) {
	value, err := p.in.Value(amount)
	if err != nil || value == nil {
		return amount, err
	}
	if p.free <= 0 {
		return money.Zero(amount.Currency), nil
	}
	if value.Amount > p.free {
		value.Amount = p.free
		if amount, err = convertDown(*value, amount.Currency, p.in.Rates); err != nil {
			return amount, err
		}
		if amount.IsZero() {
			return amount, nil
		}
		if value, err = p.in.Value(amount); err != nil || value == nil {
			return amount, err
		}
	}
	p.free -= value.Amount
	return amount, nil
}

// convertDown converts an amount so that it is never worth more than before: a goal must not get
// more than it lacks because of rounding.
func convertDown(amount money.Money, code string, rates currency.Rates) (money.Money, error) {
	there, err := rates.Convert(amount, code)
	if err != nil || !there.IsPositive() || code == amount.Currency {
		return there, err
	}
	back, err := rates.Convert(there, amount.Currency)
	if err == nil && back.Amount > amount.Amount {
		there.Amount--
	}
	return there, err
}

// check says why an amount that was typed would be refused.
func (p *sharing) check(goalID string, a saving.Account, typed money.Money) {
	add := func(code string, args ...any) {
		p.out.Problems = append(p.out.Problems, kernel.Problem{Field: goalID, Code: code, Args: args})
	}
	if !typed.IsPositive() {
		add(ProblemEmpty)
		return
	}
	if typed.Currency != a.Currency {
		add(ProblemCurrency)
		return
	}
	most, err := a.Unclaimed()
	if err != nil || len(a.Missing) > 0 {
		add(ProblemRate, append(slices.Clone(a.Missing), a.Currency)[0])
		return
	}
	for _, part := range p.out.Plan.Parts {
		if part.AccountID == a.ID {
			most.Amount -= part.Amount.Amount
		}
	}
	if typed.Amount > most.Amount {
		most.Amount = max(most.Amount, 0)
		add(ProblemTooMuch, a.Name, most)
	}
}

func (p *sharing) give(goalID, accountID string, amount money.Money) error {
	p.out.Plan.Parts = append(p.out.Plan.Parts, PlanPart{GoalID: goalID, AccountID: accountID, Amount: amount})
	p.given = append(p.given, amount)
	return p.stamp(goalID, accountID)
}

// stamp notes the state of the goal and the account the plan counts on.
func (p *sharing) stamp(goalID, accountID string) error {
	var err error
	if p.out.Plan.Stamps[goalID], err = kernel.StampOf(p.in.r, kernel.Goals, goalID); err != nil {
		return err
	}
	p.out.Plan.Stamps[accountID], err = kernel.StampOf(p.in.r, kernel.Accounts, accountID)
	return err
}

// roundUp adds what came together by rounding up, when it is still free after everything else. It is the household's,
// so it goes to the account that SetAsideAll picks, whoever looks.
func (p *sharing) roundUp(rows []goalplan.Goal, asked ProposalAsk, k today) error {
	rule, amount, _, missing, err := p.in.roundUpFor(k)
	if err != nil || amount == nil {
		return err
	}
	i := slices.IndexFunc(rows, func(g goalplan.Goal) bool { return g.ID == rule.TargetGoalID })
	if i < 0 {
		return nil
	}
	place, err := p.in.placeFor(rows[i], saving.View{})
	if err != nil || place == nil {
		return err
	}
	there, err := p.in.Rates.Convert(*amount, place.Currency)
	if err != nil || !there.IsPositive() || there.Amount > p.left[place.ID] {
		return nil
	}
	if value, err := p.in.Value(there); err != nil || value != nil && value.Amount > p.free {
		return err
	}
	p.out.RoundUp = &RoundUp{GoalID: rows[i].ID, Goal: rows[i].Name, Amount: *amount, Missing: missing, Included: !asked.WithoutRoundUps}
	if asked.WithoutRoundUps {
		return nil
	}
	p.out.Plan.RoundUp = amount
	p.given = append(p.given, *amount)
	return p.stamp(rows[i].ID, place.ID)
}

func (p *sharing) finish(needs []money.Money, short, wanting bool, accounts int) (Proposal, error) {
	need, err := p.in.sum(needs...)
	if err != nil {
		return p.out, err
	}
	if p.out.Total, err = p.in.sum(p.given...); err != nil {
		return p.out, err
	}
	p.out.Lacking = kernel.Total{Amount: money.Zero(need.Amount.Currency), Missing: need.Missing}
	if left, err := need.Amount.Sub(p.out.Free.Amount); err != nil {
		return p.out, err
	} else if left.IsPositive() {
		p.out.Lacking.Amount = left
	}
	switch {
	case accounts == 0:
		p.out.Case = ProposalNoAccount
	case !wanting || need.Amount.IsZero():
		p.out.Case = ProposalNothing
	case !p.out.Free.Amount.IsPositive():
		p.out.Case = ProposalNoneFree
	case short:
		p.out.Case = ProposalLacking
	default:
		p.out.Case = ProposalFree
	}
	return p.out, nil
}

func (s service) SetAsideAll(ctx context.Context, plan Plan) (kernel.Receipt, error) {
	return s.do(ctx, "goals.set-aside-all", func(tx *kernel.Tx) error {
		if plan.ID == "" {
			return problem("id", ProblemEmpty)
		}
		if plan.RoundUp == nil && len(plan.Parts) == 0 {
			return problem("amount", ProblemEmpty)
		}
		if again, err := repeated(tx, plan.ID); err != nil || again {
			return err
		}
		if err := unchanged(tx, plan.Stamps); err != nil {
			return err
		}
		// The place for the round-ups is chosen before anything moves, as in the proposal.
		up, rule, ofToday, err := s.roundUpOf(tx, plan)
		if err != nil {
			return err
		}
		var problems kernel.Problems
		for _, part := range plan.Parts {
			amount := part.Amount
			err := setAsidePart(tx, SetAside{ID: plan.ID + "/" + part.GoalID, GoalID: part.GoalID, AccountID: part.AccountID, Amount: &amount}, false)
			if err := collect(&problems, part.GoalID, err); err != nil {
				return err
			}
		}
		if up != nil {
			if err := collect(&problems, up.GoalID, setAsidePart(tx, *up, true)); err != nil {
				return err
			}
			if err := rule.counted(tx, ofToday); err != nil {
				return err
			}
		}
		return problems.Err()
	})
}

func setAsidePart(tx *kernel.Tx, aside SetAside, roundUp bool) error {
	if aside.AccountID == "" {
		return problem("account", ProblemEmpty)
	}
	_, _, _, err := setAside(tx, aside, roundUp)
	return err
}

// collect puts the problems of one goal under its id. Any other error is returned.
func collect(problems *kernel.Problems, goalID string, err error) error {
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		return err
	}
	for _, p := range invalid.Problems {
		problems.Add(goalID, p.Code, p.Args...)
	}
	return nil
}

// repeated reports whether a plan was carried out already. All of it was, because it is all or
// nothing; what a person took back since stays taken back only while another part is left.
func repeated(r kernel.Reader, planID string) (bool, error) {
	all, err := kernel.List(r, kernel.Goals)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(all, func(g domain.Goal) bool {
		return slices.ContainsFunc(g.Contributions, func(c domain.GoalContribution) bool { return c.ID == planID+"/"+g.ID || c.ID == planID+roundUpEntry })
	}), nil
}

const roundUpEntry = "/round-ups"

// unchanged fails when a goal or an account is not as it was when the plan was made.
func unchanged(r kernel.Reader, stamps map[string]kernel.Stamp) error {
	for _, id := range slices.Sorted(maps.Keys(stamps)) {
		if _, exists, err := kernel.Get(r, kernel.Goals, id); err != nil {
			return err
		} else if exists {
			if _, err := kernel.RequireStamp(r, kernel.Goals, id, stamps[id]); err != nil {
				return err
			}
			continue
		}
		if _, err := kernel.RequireStamp(r, kernel.Accounts, id, stamps[id]); err != nil {
			return err
		}
	}
	return nil
}

// roundUpOf returns what to do with the round-ups of a plan. It fails when they changed since.
func (s service) roundUpOf(tx *kernel.Tx, plan Plan) (*SetAside, storedRule, []string, error) {
	if plan.RoundUp == nil {
		return nil, storedRule{}, nil, nil
	}
	in, err := s.read(tx)
	if err != nil {
		return nil, storedRule{}, nil, err
	}
	rule, amount, ofToday, _, err := in.roundUpFor(tx)
	if err != nil {
		return nil, rule, nil, err
	}
	if amount == nil || *amount != *plan.RoundUp {
		return nil, rule, nil, fmt.Errorf("%w (the round-ups)", kernel.ErrConflict)
	}
	g, _ := in.Goal(rule.TargetGoalID)
	place, err := in.placeFor(g, saving.View{})
	if err != nil {
		return nil, rule, nil, err
	}
	if place == nil {
		return nil, rule, nil, fmt.Errorf("%w (an account for the round-ups)", kernel.ErrConflict)
	}
	there, err := convert(*amount, place.Currency, in.Rates)
	if err != nil {
		return nil, rule, nil, err
	}
	return &SetAside{ID: plan.ID + roundUpEntry, GoalID: g.ID, AccountID: place.ID, Amount: &there}, rule, ofToday, nil
}
