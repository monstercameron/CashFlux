// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// keyTargets is where the household's targets have always been kept.
const keyTargets = "cashflux:rebalance-targets"

// whole is 100% in hundredths of a percent.
const whole = 10_000

// slice is what one holding is worth in the mix, in the base currency.
type slice struct {
	held
	worth int64
	// value is its worth in the currency of its account. missing is the currency without a rate.
	value   *money.Money
	missing string
}

// slices divides every account over its holdings and what is not invested. The whole is converted
// once for each account, so the parts add up to the balances that count.
func (s scene) slices() (parts []slice, uninvested kernel.Total, err error) {
	cash := s.base(0)
	missing := map[string]bool{}
	for _, account := range s.counted {
		heldWorth, err := s.worth(account, s.heldIn([]domain.Account{account}))
		if err != nil {
			return nil, uninvested, err
		}
		for _, code := range heldWorth.Missing {
			missing[code] = true
		}
		worth := heldWorth.Amount
		list, err := s.valued(account)
		if err != nil {
			return nil, uninvested, err
		}
		rest, err := s.balances[account.ID].Sub(worth)
		if err != nil {
			return nil, uninvested, err
		}
		if rest.IsNegative() {
			rest.Amount = 0
		}
		sum, err := worth.Add(rest)
		if err != nil {
			return nil, uninvested, err
		}
		converted, err := s.inBase(&sum)
		if err != nil {
			return nil, uninvested, err
		}
		weights := []int64{rest.Amount}
		for _, part := range list {
			weights = append(weights, part.value.Amount)
		}
		amounts := make([]int64, len(weights))
		if converted != nil && sum.Amount > 0 {
			if amounts, err = money.Allocate(converted.Amount, weights); err != nil {
				return nil, uninvested, err
			}
		}
		if cash.Amount, err = money.Add(cash.Amount, amounts[0]); err != nil {
			return nil, uninvested, err
		}
		if converted == nil && rest.Amount > 0 {
			missing[account.Currency] = true
		}
		for i, part := range list {
			if part.worth = amounts[i+1]; converted == nil && !part.value.IsZero() {
				part.missing = account.Currency
			}
			parts = append(parts, part)
		}
	}
	return parts, kernel.Total{Amount: cash, Missing: slices.Sorted(maps.Keys(missing))}, nil
}

// valued returns the holdings of an account that have a value in its currency.
func (s scene) valued(account domain.Account) ([]slice, error) {
	var out []slice
	for _, h := range s.heldIn([]domain.Account{account}) {
		value, err := s.inAccount(h)
		if err != nil {
			return nil, err
		}
		if value != nil {
			out = append(out, slice{held: h, value: value})
		}
	}
	return out, nil
}

// mix divides what is held in three ways.
func (s scene) mix(out *Page) error {
	targets, err := readTargets(s.r)
	if err != nil {
		return err
	}
	for _, class := range Classes() {
		target := Target{Class: class}
		if percent, ok := targets[class]; ok {
			target.Percent = &percent
			out.Mix.HasTargets = true
		}
		out.Mix.Targets = append(out.Mix.Targets, target)
	}
	held, uninvested, err := s.slices()
	if err != nil || !slices.ContainsFunc(held, func(p slice) bool { return !p.value.IsZero() }) {
		return err
	}
	for _, by := range []struct {
		kind SplitKind
		word func(slice) string
	}{
		{SplitClass, classPart},
		{SplitIndustry, func(p slice) string { return p.Sector }},
		{SplitRegion, func(p slice) string { return p.Region }},
	} {
		if by.kind != SplitClass && !slices.ContainsFunc(held, func(p slice) bool { return strings.TrimSpace(by.word(p)) != "" }) {
			continue
		}
		parts, err := gather(held, by.word, s.base(0))
		if err != nil {
			return err
		}
		if by.kind == SplitClass {
			parts = withWanted(parts, targets, s.base(0))
		} else {
			targets = nil
		}
		split := Split{Kind: by.kind}
		if split.Parts, err = divide(append(parts, Part{Kind: Uninvested, Value: uninvested}), targets); err != nil {
			return err
		}
		out.Mix.By = append(out.Mix.By, split)
	}
	return nil
}

// classPart is the part of SplitClass that a holding is in. An option is not a share of what it is on,
// because all of it can be lost by a day, so options are a part of their own.
func classPart(p slice) string {
	if p.option() {
		return OptionsPart
	}
	return string(p.class())
}

// gather adds the holdings up by a word. Words that differ only in case or in spaces around them are
// one part, written as in the largest holding.
func gather(list []slice, word func(slice) string, zero money.Money) ([]Part, error) {
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(x, y slice) int { return cmp.Compare(y.worth, x.worth) })
	var out []Part
	at := map[string]int{}
	for _, p := range list {
		name := strings.TrimSpace(word(p))
		key := strings.ToLower(name)
		i, ok := at[key]
		if !ok {
			i = len(out)
			at[key] = i
			part := Part{Kind: Named, ID: name, Value: kernel.Total{Amount: zero}}
			if name == "" {
				part.Kind = Unnamed
			}
			out = append(out, part)
		}
		total := &out[i].Value
		sum, err := money.Add(total.Amount.Amount, p.worth)
		if err != nil {
			return nil, err
		}
		total.Amount.Amount = sum
		if p.missing != "" && !slices.Contains(total.Missing, p.missing) {
			total.Missing = append(total.Missing, p.missing)
			slices.Sort(total.Missing)
		}
	}
	return out, nil
}

// withWanted adds the classes the household wants and has nothing of.
func withWanted(parts []Part, targets map[Class]int, zero money.Money) []Part {
	for _, class := range Classes() {
		has := slices.ContainsFunc(parts, func(p Part) bool { return p.Kind == Named && p.ID == string(class) })
		if targets[class] > 0 && !has {
			parts = append(parts, Part{Kind: Named, ID: string(class), Value: kernel.Total{Amount: zero}})
		}
	}
	return parts
}

// divide works out the percentages, and with targets how far each part is from its own.
func divide(parts []Part, targets map[Class]int) ([]Part, error) {
	amounts := make([]int64, len(parts))
	var wanted []int64
	for i, part := range parts {
		amounts[i] = part.Value.Amount.Amount
		if len(targets) == 0 {
			continue
		}
		target := 0
		if part.Kind == Named {
			target = targets[Class(part.ID)]
		}
		wanted = append(wanted, int64(target))
	}
	mix, ok, err := holdings.Mix(amounts, wanted)
	if err != nil {
		return nil, err
	}
	for i := range parts {
		if !ok {
			break // no amount could be converted
		}
		parts[i].Percent = mix[i].Percent
		if _, has := targets[Class(parts[i].ID)]; has && parts[i].Kind == Named {
			parts[i].Off = &mix[i].Off
			parts[i].Move = amountOf(mix[i].Move, parts[i].Value.Amount.Currency)
		}
	}
	slices.SortStableFunc(parts, func(x, y Part) int {
		return cmp.Or(cmp.Compare(rank(x.Kind == Uninvested), rank(y.Kind == Uninvested)), cmp.Compare(y.Value.Amount.Amount, x.Value.Amount.Amount))
	})
	return parts, nil
}

// storedTarget is the shape in which targets have always been stored. Its class is a word.
type storedTarget struct {
	AssetClass string
	Pct        quantity.Decimal
}

// readTargets returns the targets in hundredths of a percent. Targets that cannot be read count as
// none, so that the page works and somebody can enter others.
func readTargets(r kernel.Reader) (map[Class]int, error) {
	raw, _, err := kernel.Value(r, kernel.SettingValues, keyTargets)
	if err != nil {
		return nil, err
	}
	var stored []storedTarget
	if json.Unmarshal([]byte(raw), &stored) != nil {
		return nil, nil
	}
	out, sum := map[Class]int{}, 0
	for _, target := range stored {
		percent, err := target.Pct.Minor(2)
		class := classOf(target.AssetClass)
		if err != nil || percent < 0 || percent > whole || class == Unsorted {
			return nil, nil
		}
		out[class] += int(percent)
		sum += int(percent)
	}
	if sum == 0 {
		return nil, nil
	}
	return out, nil
}
