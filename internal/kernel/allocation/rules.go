// SPDX-License-Identifier: MIT

package allocation

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/standing"
)

// What makes a mix fit; see Fit.
const (
	dearPercent = 10
	safeMonths  = 3
	nearPercent = 80
)

// rulesOf returns the rules as people see them. Accounts from which no cash could be taken anyway are
// not among the protected ones.
func (s *stored) rulesOf(b *book) Rules {
	out := Rules{Stamp: s.stamp(), MixID: s.rules.Mix, Weights: s.rules.Weights, Split: s.rules.Split, Most: s.rules.Most, Points: s.rules.Points}
	for _, id := range s.never() {
		if a, ok := b.Account(id); ok && b.holds(a) {
			out.NeverFromIDs = append(out.NeverFromIDs, id)
		}
	}
	return out
}

func (s service) Rules(ctx context.Context) (RulesForm, error) {
	return query(ctx, s, func(b *book) (RulesForm, error) {
		out := RulesForm{Rules: b.stored.rulesOf(b), CanEdit: s.k.Allows(kernel.EditRecords), Mixes: slices.Clone(mixes), Currency: b.Rates.Base}
		if b.Keep.IsPositive() {
			keep := b.Keep
			out.Keep = &keep
		}
		for _, p := range b.stored.own {
			stamp, err := kernel.StampOf(b.r, kernel.AllocProfiles, p.ID)
			if err != nil {
				return out, err
			}
			out.Mixes = append(out.Mixes, Mix{ID: p.ID, Name: p.Name, Stamp: stamp, Weights: weightsOf(p)})
		}
		for _, a := range b.Accounts {
			if b.holds(a) {
				out.Accounts = append(out.Accounts, Choice{ID: a.ID, Name: a.Name})
			}
		}
		var err error
		out.Fits, err = b.fits()
		return out, err
	})
}

func (b *book) fits() (*Fit, error) {
	dear, err := money.Percent(dearPercent)
	if err != nil {
		return nil, err
	}
	var highest *money.Rate
	for _, a := range b.Accounts {
		if a.Archived || !a.IsLiability() {
			continue
		}
		c, _, ok, err := b.account(a, b.Rates.Base)
		if err != nil {
			return nil, err
		}
		if ok && c.Rate != nil && c.Rate.Cmp(dear) >= 0 && (highest == nil || c.Rate.Cmp(*highest) > 0) {
			highest = c.Rate
		}
	}
	if highest != nil {
		return &Fit{MixID: MixDebt, Rate: highest}, nil
	}
	if b.Month.Known() {
		tenths, known, err := cashflow.MonthsCovered(money.New(b.cash, b.Rates.Base), b.Month.Cost)
		if err != nil {
			return nil, err
		}
		if known && tenths < 10*safeMonths {
			return &Fit{MixID: MixSafety, Count: safeMonths}, nil
		}
	}
	near := 0
	for _, g := range b.Goals {
		if c, why := b.goal(g, b.Rates.Base); g.Active() && why.Why == "" && c.percent >= nearPercent {
			near++
		}
	}
	if near > 0 {
		return &Fit{MixID: MixGoals, Count: near}, nil
	}
	return nil, nil
}

func (s service) SetRules(ctx context.Context, rules Rules) (kernel.Receipt, error) {
	return s.do(ctx, "allocation.set-rules", func(tx *kernel.Tx) error {
		b, err := readChoices(tx)
		if err != nil {
			return err
		}
		if rules.Stamp != b.stored.stamp() {
			return kernel.ErrConflict
		}
		if err := b.check(rules); err != nil {
			return err
		}
		if err := saveProtected(tx, b, rules.NeverFromIDs); err != nil {
			return err
		}
		return saveRules(tx, savedRules{Mix: rules.MixID, Weights: rules.Weights, Split: rules.Split, Most: rules.Most, Points: rules.Points}, &b.stored)
	})
}

// choices are the parts of a book that rules are checked with.
type choices struct {
	base     string
	stored   stored
	accounts map[string]domain.Account
	today    time.Time
}

func readChoices(tx *kernel.Tx) (*choices, error) {
	household, err := kernel.Settings(tx)
	if err != nil {
		return nil, err
	}
	c := &choices{base: kernelread.Rates(household).Base, today: tx.Today()}
	if c.stored, err = readStored(tx, c.base); err != nil {
		return nil, err
	}
	c.accounts, err = kernel.ByID(tx, kernel.Accounts)
	return c, err
}

func (c *choices) check(rules Rules) error {
	var problems kernel.Problems
	if _, ok := c.stored.mix(rules.MixID); rules.MixID != "" && !ok {
		problems.Add("mix", ProblemMix)
	}
	if rules.MixID == "" && !rules.Weights.usable() {
		problems.Add("weights", ProblemWeights)
	}
	if rules.Split != Each && rules.Split != Order {
		problems.Add("split", ProblemMix)
	}
	if rules.Most != nil && (!rules.Most.IsPositive() || rules.Most.ExceedsMax() || rules.Most.Currency != c.base) {
		problems.Add("most", ProblemMost)
	}
	for _, kind := range atFirst {
		times := 0
		for _, p := range rules.Points {
			if p.Kind == kind.Kind && p.fits() {
				times++
			}
		}
		if times != 1 || len(rules.Points) != len(atFirst) {
			problems.Add("points", ProblemPoints)
			break
		}
	}
	for _, id := range rules.NeverFromIDs {
		if a, ok := c.accounts[id]; !ok || !holdsOn(a, c.today) && !slices.Contains(c.stored.never(), id) {
			problems.Add("never", ProblemFrom)
			break
		}
	}
	return problems.Err()
}

func saveRules(tx *kernel.Tx, rules savedRules, s *stored) error {
	if weights, ok := s.mix(rules.Mix); ok {
		rules.Weights = weights
	}
	rules.Points = completed(rules.Points)
	raw, err := json.Marshal(rules)
	if err != nil {
		return fmt.Errorf("allocation: write the rules: %w", err)
	}
	if string(raw) == s.raw {
		return nil
	}
	return kernel.SetValue(tx, kernel.Values, rulesKey, string(raw))
}

// saveProtected protects exactly these of the accounts that money could be taken from. What was said
// about other accounts, and what else the household wants kept, stays as it is.
func saveProtected(tx *kernel.Tx, c *choices, ids []string) error {
	book := c.stored.book
	kept := slices.DeleteFunc(slices.Clone(book.Instructions), func(i standing.Instruction) bool {
		a, ok := c.accounts[i.Subject]
		return i.Kind == standing.NeverDrawFrom && ok && holdsOn(a, tx.Today()) && !slices.Contains(ids, i.Subject)
	})
	changed := len(kept) != len(book.Instructions)
	book.Instructions = kept
	for _, id := range ids {
		if book.MayProposeDrawingFrom(id) {
			book, changed = book.Set(standing.Instruction{ID: "never_draw_from:" + id, Kind: standing.NeverDrawFrom, Subject: id, At: tx.Now()}), true
		}
	}
	if !changed {
		return nil
	}
	return kernel.SetValue(tx, kernel.SettingValues, standingKey, book.Marshal())
}

func (s service) AddMix(ctx context.Context, mix Mix) (kernel.Receipt, error) {
	return s.do(ctx, "allocation.add-mix", func(tx *kernel.Tx) error {
		c, err := readChoices(tx)
		if err != nil {
			return err
		}
		mix.Name = strings.TrimSpace(plainname.Clean(mix.Name))
		var problems kernel.Problems
		if !kernel.Seen(mix.Name) || slices.ContainsFunc(c.stored.own, func(p domain.AllocationProfile) bool {
			return p.ID != mix.ID && strings.EqualFold(strings.TrimSpace(p.Name), mix.Name)
		}) {
			problems.Add("name", ProblemMixName)
		}
		if !mix.Weights.usable() {
			problems.Add("weights", ProblemWeights)
		}
		if _, taken := builtIn(mix.ID); mix.ID == "" || taken {
			problems.Add("mix", ProblemMix)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		if err := kernel.Create(tx, kernel.AllocProfiles, profileOf(mix)); err != nil {
			return err
		}
		c.stored.own = append(c.stored.own, profileOf(mix))
		rules := c.stored.rules
		rules.Mix = mix.ID
		return saveRules(tx, rules, &c.stored)
	})
}

func (s service) RemoveMix(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error) {
	return s.do(ctx, "allocation.remove-mix", func(tx *kernel.Tx) error {
		if _, ok := builtIn(id); ok {
			var problems kernel.Problems
			problems.Add("mix", ProblemMix)
			return problems.Err()
		}
		c, err := readChoices(tx)
		if err != nil {
			return err
		}
		if _, err := kernel.RequireStamp(tx, kernel.AllocProfiles, id, stamp); err != nil {
			return err
		}
		if _, err := kernel.Delete(tx, kernel.AllocProfiles, id); err != nil {
			return err
		}
		rules := c.stored.rules
		if rules.Mix != id {
			return nil
		}
		rules.Mix = ""
		return saveRules(tx, rules, &c.stored)
	})
}

func (s service) LeaveOut(ctx context.Context, placeID string, out bool) (kernel.Receipt, error) {
	return s.do(ctx, "allocation.leave-out", func(tx *kernel.Tx) error {
		if err := requirePlace(tx, placeID); err != nil {
			return err
		}
		if out {
			return kernel.SetValue(tx, kernel.Values, outKey+placeID, "1")
		}
		return kernel.ClearValue(tx, kernel.Values, outKey+placeID)
	})
}

func requirePlace(r kernel.Reader, placeID string) error {
	kind, id, _ := strings.Cut(placeID, ":")
	var err error
	switch kind {
	case "account":
		_, err = kernel.Require(r, kernel.Accounts, id)
	case "goal":
		_, err = kernel.Require(r, kernel.Goals, id)
	default:
		err = fmt.Errorf("%w (place %q)", kernel.ErrNotFound, placeID)
	}
	return err
}

// leftOut reports whether somebody left a place out.
func (s *stored) leftOut(r kernel.Reader, placeID string) (bool, error) {
	_, ok, err := kernel.Value(r, kernel.Values, outKey+placeID)
	return ok, err
}
