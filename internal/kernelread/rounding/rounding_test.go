// SPDX-License-Identifier: MIT

package rounding_test

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/rounding"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/roundups"
)

func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

// change saves the rule on Goals, as text when raw is given, and the switch of the workflow.
func change(t *testing.T, f *kerneltest.Fixture, rule roundups.Rule, raw string, monthly bool) {
	t.Helper()
	_, err := f.Kernel.Do(t.Context(), kernel.Command{Name: "rounding.test", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: money.New(1000_00, "USD"), CurrentAmount: money.New(0, "USD")}); err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.Accounts, domain.Account{ID: "card", Name: "Card", Type: domain.TypeCreditCard, Currency: "USD"}); err != nil {
			return err
		}
		if err := rounding.Save(tx, rule); err != nil {
			return err
		}
		if raw != "" {
			if err := kernel.SetValue(tx, kernel.Values, roundups.RuleKey, raw); err != nil {
				return err
			}
		}
		prefs := "{}"
		if monthly {
			prefs = `{"roundUpEnabled":true}`
		}
		return kernel.SetValue(tx, kernel.SettingValues, "cashflux:prefs", prefs)
	}})
	if err != nil {
		t.Fatal(err)
	}
}

func query[T any](t *testing.T, f *kerneltest.Fixture, ask func(kernel.Reader) (T, error)) T {
	t.Helper()
	got, err := kernel.Query(t.Context(), f.Kernel, ask)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestWhereRoundingUpIsOn(t *testing.T) {
	trip := roundups.Rule{Enabled: true, TargetGoalID: "trip"}.Starting(day(4, 1))
	for name, test := range map[string]struct {
		rule    roundups.Rule
		raw     string
		monthly bool
		want    rounding.Places
		rests   bool
	}{
		"nowhere":                 {},
		"in Goals":                {rule: trip, want: rounding.Places{Goals: true}},
		"in Workflows":            {monthly: true, want: rounding.Places{Monthly: true}},
		"both, from old books":    {rule: trip, monthly: true, want: rounding.Places{Goals: true, Monthly: true}, rests: true},
		"for a goal that is gone": {rule: roundups.Rule{Enabled: true, TargetGoalID: "gone"}, monthly: true, want: rounding.Places{Monthly: true}},
		"a rule nobody can read":  {raw: "{", monthly: true, want: rounding.Places{Monthly: true}},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			change(t, f, test.rule, test.raw, test.monthly)
			if got := query(t, f, rounding.On); got != test.want || got.Rests() != test.rests {
				t.Errorf("got %+v, rests %v", got, got.Rests())
			}
		})
	}
}

// Whatever way the second one is turned on, it is refused. Books that have both on, and preferences that
// nobody can read, stop nothing.
func TestNoCommandTurnsTheSecondOneOn(t *testing.T) {
	const both = `{"enabled":true,"targetGoalId":"trip"}`
	set := func(prefs, rule string) kernel.Command {
		return kernel.Command{Name: "rounding.set", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
			if err := kernel.SetValue(tx, kernel.SettingValues, "cashflux:prefs", prefs); err != nil {
				return err
			}
			return kernel.SetValue(tx, kernel.Values, roundups.RuleKey, rule)
		}}
	}
	for name, test := range map[string]struct {
		before, prefs, rule string
		refused             bool
	}{
		"both at once":         {before: "{}", prefs: `{"roundUpEnabled":true}`, rule: both, refused: true},
		"only Goals":           {before: "{}", prefs: "{}", rule: both},
		"both on already":      {before: `{"roundUpEnabled":true}`, prefs: `{"roundUpEnabled":true,"theme":"dark"}`, rule: both},
		"nobody can read them": {before: "{}", prefs: "{broken", rule: both},
		"another kind of data": {before: "{}", prefs: `{"roundUpEnabled":"yes"}`, rule: both},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t, func(c *kernel.Config) { c.Invariants = []kernel.Hook{rounding.Once()} })
			kerneltest.Seed(t, f, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: money.New(1000_00, "USD"), CurrentAmount: money.New(0, "USD")})
			if test.before != "{}" {
				seedBoth(t, f, test.before, both)
			}
			_, err := f.Do(t.Context(), set(test.prefs, test.rule))
			var invalid *kernel.InvalidError
			if refused := errors.As(err, &invalid) && invalid.Problems[0].Code == rounding.RuleOnce; refused != test.refused || !refused && err != nil {
				t.Errorf("got %v", err)
			}
		})
	}
}

// seedBoth puts both rules there as an earlier version left them.
func seedBoth(t *testing.T, f *kerneltest.Fixture, prefs, rule string) {
	t.Helper()
	_, err := f.Do(t.Context(), kernel.Command{Name: "rounding.old", Needs: kernel.EditRecords, Whole: true, Plan: func(tx *kernel.Tx) error {
		if err := kernel.SetValue(tx, kernel.SettingValues, "cashflux:prefs", prefs); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, roundups.RuleKey, rule)
	}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheWorkflowLeavesOutWhatGoalsHadItsTurnWith(t *testing.T) {
	bought := func(id string, d int, minor int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "checking", Date: day(4, d), Amount: money.New(-minor, "USD")}
	}
	all := []domain.Transaction{bought("early", 2, 4_30), bought("counted", 15, 9_90), bought("same day", 15, 1_60), bought("late", 20, 7_95)}
	counted := roundups.Rule{TargetGoalID: "trip"}.Starting(day(4, 15), "counted")
	elsewhere := counted
	elsewhere.AccountIDs = []string{"card"}
	on := counted
	on.Enabled = true
	for name, test := range map[string]struct {
		rule roundups.Rule
		want int64
	}{
		"Goals never rounded up":           {want: 70 + 10 + 40 + 5},
		"Goals counted until the 15th":     {rule: counted, want: 40 + 5},
		"Goals counted another account":    {rule: elsewhere, want: 70 + 10 + 40 + 5},
		"Goals rounds up now, so it rests": {rule: on},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			change(t, f, test.rule, "", true)
			got := query(t, f, func(r kernel.Reader) (int64, error) { return rounding.Monthly(r, all, "checking", 100, day(5, 1)) })
			if got != test.want {
				t.Errorf("moves %d, want %d", got, test.want)
			}
		})
	}
}

func TestTheMonthsThatAreLeftOut(t *testing.T) {
	bought := func(id string, month time.Month, minor int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "checking", Date: day(month, 28), Amount: money.New(-minor, "USD")}
	}
	// February has no change.
	all := []domain.Transaction{bought("jan", 1, 4_30), bought("feb", 2, 5_00), bought("mar", 3, 9_90), bought("apr", 4, 1_60), bought("may", 5, 2_50)}
	for name, test := range map[string]struct {
		last, wrote string
		off         bool
		rule        roundups.Rule
		want        string
	}{
		"just turned on":                         {},
		"it ran last month":                      {last: "2026-04"},
		"it missed a month":                      {last: "2026-03", want: "2026-03"},
		"it missed several":                      {last: "2026-01", want: "2026-01 2026-03"},
		"it ran this month and wrote it down":    {last: "2026-05", wrote: "2026-01 2026-03", want: "2026-01 2026-03"},
		"an earlier version ran this month":      {last: "2026-05"},
		"what it wrote down is of another month": {last: "2026-04", wrote: "2026-01"},
		"it is off":                              {last: "2026-01", off: true},
		"Goals rounds up now":                    {last: "2026-01", rule: roundups.Rule{Enabled: true, TargetGoalID: "trip"}},
	} {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			change(t, f, test.rule, "", true)
			p := prefs.Prefs{RoundUpEnabled: !test.off, RoundUpFromAccountID: "checking", RoundUpLastPeriod: test.last, RoundUpLeftOut: test.wrote}
			got := query(t, f, func(r kernel.Reader) ([]time.Time, error) { return rounding.LeftOut(r, all, p, 100, day(5, 9)) })
			if rounding.Written(got) != test.want {
				t.Errorf("left out %q, want %q", rounding.Written(got), test.want)
			}
		})
	}
	if got := rounding.Months("2026-01 nonsense 2026-03"); len(got) != 2 || !got[1].Equal(day(3, 1)) {
		t.Errorf("read %v", got)
	}
}
