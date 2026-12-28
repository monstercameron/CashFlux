// SPDX-License-Identifier: MIT

// Package milestones detects positive financial milestones worth celebrating —
// the counterweight to a notification feed that is otherwise all warnings. It is
// pure Go (no syscall/js), deterministic, and table-tested; the UI layer supplies
// the already-computed primitives (reached goals, net worth, a no-spend streak,
// budgets kept last month) and renders the localized copy. Detection stays here so
// the thresholds and dedupe keys are proven once.
package milestones

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// Kind classifies a milestone so the UI can pick its icon and copy.
type Kind string

const (
	KindGoalReached   Kind = "goal"     // a savings goal fully funded
	KindNetWorth      Kind = "networth" // net worth crossed a round-number rung
	KindNoSpendStreak Kind = "nospend"  // a run of days with no spending
	KindKeptBudgets   Kind = "kept"     // budgets finished last month within limit
)

// Milestone is one thing going right. Key is a stable identity used by the UI to
// remember which wins it has already celebrated (so the confetti fires once, not
// on every visit). It is made of the id, the currency, the day or the month that the
// win is about and never of a name, which two goals can have and which can change.
type Milestone struct {
	Key   string
	Kind  Kind
	ID    string // the goal's id (goal milestones); empty otherwise
	Name  string // goal name (goal milestones); empty otherwise
	Value int64  // net-worth rung (minor units), streak days, or kept-budget count
}

// Goal is a goal of the household.
type Goal struct{ ID, Name string }

// The beginnings of the keys. Those of earlier versions went by the name of the goal, by the step
// alone and by the length of the streak alone: see Renew.
const (
	goalKey, oldGoalKey       = "reached:", "goal:"
	netWorthKey, oldWorthKey  = "worth:", "networth:"
	stretchKey, oldStretchKey = "unspent:", "nospend:"
	keptKey                   = "kept:"
)

// Input is the pre-computed snapshot Detect reasons over.
type Input struct {
	ReachedGoals  []Goal    // goals whose target is fully covered
	NetWorthMinor int64     // current net worth, base-currency minor units
	BaseCurrency  string    // the main currency of the household
	NoSpendDays   int       // current consecutive days with no expense
	NoSpendSince  time.Time // the first of them
	KeptBudgets   int       // budgets kept at/under limit for the last completed period
	KeptPeriodKey string    // e.g. "2026-06" — dedupes the kept-budgets win per period
	Now           time.Time // reserved for future time-based milestones
}

// noSpendRungs are the no-spend-streak lengths (days) worth celebrating. Keying the
// milestone on the first day of the streak and the RUNG reached — not the exact day
// count — is what makes the win fire once per threshold crossed, rather than a fresh
// "new" key (and fresh confetti) every single day a streak lengthens.
var noSpendRungs = []int{3, 7, 14, 30, 60, 90}

// highestNoSpendRung returns the largest rung at or below days, or 0 when the streak
// hasn't reached the first rung.
func highestNoSpendRung(days int) int {
	best := 0
	for _, r := range noSpendRungs {
		if days >= r {
			best = r
		}
	}
	return best
}

// netWorthLadder are the round-number net-worth rungs worth a nod, in base-currency
// minor units ($10k, $25k, $50k, $100k, $250k, $500k, $1M, $2M, $5M). Ascending.
var netWorthLadder = []int64{
	1_000_000,   // $10,000
	2_500_000,   // $25,000
	5_000_000,   // $50,000
	10_000_000,  // $100,000
	25_000_000,  // $250,000
	50_000_000,  // $500,000
	100_000_000, // $1,000,000
	200_000_000, // $2,000,000
	500_000_000, // $5,000,000
}

// highestRungBelow returns the largest ladder rung at or below netWorth, or 0 when
// net worth hasn't reached the first rung (nothing to celebrate yet).
func highestRungBelow(netWorth int64) int64 {
	var best int64
	for _, rung := range netWorthLadder {
		if netWorth >= rung {
			best = rung
		}
	}
	return best
}

// Detect returns the milestones present in the snapshot, in a stable order (goals,
// then net worth, then no-spend streak, then kept budgets). It reports the current
// state — the UI decides which are newly reached (via Key) and worth a celebration
// versus a calm listing.
func Detect(in Input) []Milestone {
	var out []Milestone
	for _, goal := range in.ReachedGoals {
		if goal.Name == "" {
			continue
		}
		out = append(out, Milestone{Key: goalKey + goal.ID, Kind: KindGoalReached, ID: goal.ID, Name: goal.Name})
	}
	if rung := highestRungBelow(in.NetWorthMinor); rung > 0 {
		out = append(out, Milestone{Key: worthStep(in.BaseCurrency, strconv.FormatInt(rung, 10)), Kind: KindNetWorth, Value: rung})
	}
	if rung := highestNoSpendRung(in.NoSpendDays); rung > 0 {
		// Key on the rung so the confetti fires once per threshold crossed; carry the
		// actual day count as Value so the copy stays truthful ("11 days, no spending").
		out = append(out, Milestone{Key: stretchStep(in.NoSpendSince, strconv.Itoa(rung)), Kind: KindNoSpendStreak, Value: int64(in.NoSpendDays)})
	}
	if in.KeptBudgets > 0 && in.KeptPeriodKey != "" {
		out = append(out, Milestone{Key: keptKey + in.KeptPeriodKey, Kind: KindKeptBudgets, Value: int64(in.KeptBudgets)})
	}
	return out
}

func worthStep(currency, rung string) string { return netWorthKey + currency + ":" + rung }

func stretchStep(since time.Time, rung string) string {
	return stretchKey + since.Format(time.DateOnly) + ":" + rung
}

// Renew returns the keys of the wins somebody has seen with those of earlier versions as Detect writes them today, so
// that nothing is said again after an update. all are the goals of the household. What an old key can no longer be about
// is dropped: a goal that is gone, or a streak that is over.
func Renew(seen []string, in Input, all []Goal) []string {
	out := make([]string, 0, len(seen))
	for _, key := range seen {
		keys := []string{key}
		if _, old := strings.CutPrefix(key, oldGoalKey); old {
			if keys = goalsCalled(key, in.ReachedGoals); len(keys) == 0 {
				keys = goalsCalled(key, all) // One that was reached once and is open again.
			}
		} else if rung, old := strings.CutPrefix(key, oldWorthKey); old {
			keys = []string{worthStep(in.BaseCurrency, rung)}
		} else if rung, old := strings.CutPrefix(key, oldStretchKey); old {
			if keys = nil; in.NoSpendDays > 0 {
				keys = []string{stretchStep(in.NoSpendSince, rung)}
			}
		}
		for _, key := range keys {
			if !slices.Contains(out, key) {
				out = append(out, key)
			}
		}
	}
	return out
}

// HasOld reports whether Renew would change keys.
func HasOld(seen []string) bool {
	return slices.ContainsFunc(seen, func(key string) bool {
		return strings.HasPrefix(key, oldGoalKey) || strings.HasPrefix(key, oldWorthKey) || strings.HasPrefix(key, oldStretchKey)
	})
}

// goalsCalled returns the keys of the goals with the name of an old key.
func goalsCalled(old string, goals []Goal) []string {
	var out []string
	for _, goal := range goals {
		if strings.TrimSpace(oldGoalKey+goal.Name) == old {
			out = append(out, goalKey+goal.ID)
		}
	}
	return out
}
