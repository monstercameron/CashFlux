// SPDX-License-Identifier: MIT

package allocation

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/standing"
)

const (
	rulesKey = "cashflux:allocate:rules"
	// outKey and sharedKey are followed by the id of a place and of a Share. Each has its own value, so
	// that two devices can write different ones.
	outKey    = "cashflux:allocate:out:"
	sharedKey = "cashflux:allocate:shared:"
	// beforeKey has what the page of older versions kept. It counts until rules are saved.
	beforeKey = "cashflux:allocate:config"
	// standingKey has the accounts that no page may take money from.
	standingKey = "cashflux:standing-instructions"
)

// savedRules are Rules as they are stored. Weights are those of the mix, so that they still count when
// somebody deletes it.
type savedRules struct {
	Mix     string       `json:"mix"`
	Weights Weights      `json:"weights"`
	Split   Split        `json:"split"`
	Most    *money.Money `json:"most,omitempty"`
	Points  []Points     `json:"points"`
}

// stored is what people chose.
type stored struct {
	raw, before, instructions string

	rules savedRules
	book  standing.Book
	own   []domain.AllocationProfile
}

func readStored(r kernel.Reader, base string) (stored, error) {
	var s stored
	for _, v := range []struct {
		space kernel.Keyspace
		name  string
		to    *string
	}{{kernel.Values, rulesKey, &s.raw}, {kernel.Values, beforeKey, &s.before}, {kernel.SettingValues, standingKey, &s.instructions}} {
		var err error
		if *v.to, _, err = kernel.Value(r, v.space, v.name); err != nil {
			return s, err
		}
	}
	var err error
	if s.own, err = kernel.List(r, kernel.AllocProfiles); err != nil {
		return s, err
	}
	slices.SortFunc(s.own, func(a, b domain.AllocationProfile) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	s.book = standing.Load(s.instructions)
	s.rules = savedRules{Mix: MixPlan, Split: Each}
	if json.Unmarshal([]byte(s.raw), &s.rules) != nil || s.raw == "" {
		s.rules = s.earlier(base)
	}
	if s.rules.Split != Order {
		s.rules.Split = Each
	}
	if s.rules.Most != nil && !s.rules.Most.IsPositive() {
		s.rules.Most = nil
	}
	s.rules.Points = completed(s.rules.Points)
	s.choose()
	return s, nil
}

// earlier reads what the page of older versions kept. Its first choice was "balanced", so that says
// nothing about what somebody wants.
func (s *stored) earlier(base string) savedRules {
	out := savedRules{Mix: MixPlan, Split: Each}
	var old struct {
		MaxPerMinor   int64
		Profile, Mode string
	}
	if json.Unmarshal([]byte(s.before), &old) != nil {
		return out
	}
	if old.Mode == "fill" {
		out.Split = Order
	}
	if old.MaxPerMinor > 0 {
		most := money.New(old.MaxPerMinor, base)
		out.Most = &most
	}
	for _, p := range s.own {
		if old.Profile == "saved:"+p.ID {
			out.Mix = p.ID
		}
	}
	if _, ok := builtIn(old.Profile); ok && old.Profile != MixBalanced {
		out.Mix = old.Profile
	}
	return out
}

// choose sets the weights of the chosen mix. The ones that were stored count when it is gone.
func (s *stored) choose() {
	weights, ok := s.mix(s.rules.Mix)
	switch {
	case ok:
		s.rules.Weights = weights
	case s.rules.Weights.usable():
		s.rules.Mix = ""
	default:
		s.rules.Mix = MixPlan
		s.rules.Weights, _ = builtIn(MixPlan)
	}
}

func (s *stored) mix(id string) (Weights, bool) {
	if weights, ok := builtIn(id); ok {
		return weights, true
	}
	for _, p := range s.own {
		if weights := weightsOf(p); p.ID == id && weights.usable() {
			return weights, true
		}
	}
	return Weights{}, false
}

// never returns the accounts that no money may be taken from.
func (s *stored) never() []string {
	var out []string
	for _, i := range s.book.Instructions {
		if i.Kind == standing.NeverDrawFrom {
			out = append(out, i.Subject)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (s *stored) stamp() kernel.Stamp { return stampOf(s.raw, s.before, s.never()) }

// stampOf returns a stamp of whatever a person was shown.
func stampOf(seen ...any) kernel.Stamp {
	raw, err := json.Marshal(seen)
	if err != nil { // Nothing that is passed here can fail; a stamp that never fits is safe.
		return kernel.Stamp(kernel.NewID())
	}
	sum := sha256.Sum256(raw)
	return kernel.Stamp(hex.EncodeToString(sum[:12]))
}

// mixes are the built-in ones, in the order they are shown.
var mixes = []Mix{
	{ID: MixPlan, Weights: Weights{10, 10, 10, 10, 10}},
	{ID: MixBalanced, Weights: Weights{10, 10, 10, 10, 10}},
	{ID: MixReturns, Weights: Weights{30, 10, 10, 10, 0}},
	{ID: MixSafety, Weights: Weights{10, 30, 20, 10, 0}},
	{ID: MixDebt, Weights: Weights{10, 10, 10, 40, 0}},
	{ID: MixGoals, Weights: Weights{10, 10, 10, 10, 40}},
}

func builtIn(id string) (Weights, bool) {
	for _, m := range mixes {
		if m.ID == id {
			return m.Weights, true
		}
	}
	return Weights{}, false
}

func (w Weights) list() [5]int { return [5]int{w.Interest, w.Safe, w.Access, w.Debt, w.Goal} }

// usable reports whether all weights are from 0 to 100 and one of them counts.
func (w Weights) usable() bool {
	some := false
	for _, tenths := range w.list() {
		if tenths < 0 || tenths > 100 {
			return false
		}
		some = some || tenths > 0
	}
	return some
}

// weightsOf reads a stored mix, which has 2.5 for two and a half times.
func weightsOf(p domain.AllocationProfile) Weights {
	tenths := func(times float64) int { // float: weights are stored as numbers, and are no money
		if !(times > 0) { // also what is not a number
			return 0
		}
		return int(min(times, 10)*10 + 0.5)
	}
	return Weights{Interest: tenths(p.Returns), Safe: tenths(p.Stability), Access: tenths(p.Liquidity), Debt: tenths(p.DebtReduction), Goal: tenths(p.GoalProgress)}
}

func profileOf(m Mix) domain.AllocationProfile {
	times := func(tenths int) float64 { return float64(tenths) / 10 } // float: weights are stored as numbers, and are no money
	return domain.AllocationProfile{ID: m.ID, Name: m.Name, Returns: times(m.Weights.Interest), Stability: times(m.Weights.Safe),
		Liquidity: times(m.Weights.Access), DebtReduction: times(m.Weights.Debt), GoalProgress: times(m.Weights.Goal)}
}

// atFirst are the points until somebody changes them.
var atFirst = []Points{{Cash, 100, 100}, {Investment, 40, 70}, {Debt, 100, 0}, {Goal, 80, 60}}

// completed returns points for every kind, in one order, and takes those that are missing or cannot be
// from atFirst.
func completed(points []Points) []Points {
	out := slices.Clone(atFirst)
	for i := range out {
		for _, p := range points {
			if p.Kind == out[i].Kind && p.fits() {
				out[i] = p
			}
		}
	}
	return out
}

func (p Points) fits() bool { return p.Safe >= 0 && p.Safe <= 100 && p.Access >= 0 && p.Access <= 100 }
