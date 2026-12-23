// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/notify"
)

const (
	backupRhythmKey = "cashflux:backupCadence"
	lastBackupKey   = "cashflux:lastBackupAt"

	// mostDays is the longest time before a bill.
	mostDays = 60
	// The quiet hours to offer when nobody has set any, from ten in the evening to seven.
	usualQuietFrom, usualQuietUntil = 22 * 60, 7 * 60
	minutesOfDay                    = 24 * 60
)

// alertKinds are all kinds in the order of the section, with what each asks for.
var alertKinds = []struct {
	kind AlertKind
	asks Asks
}{
	{AlertBills, AsksDays}, {AlertBudgets, AsksNothing}, {AlertLow, AsksAmount}, {AlertLarge, AsksAmount},
	{AlertUnusual, AsksAmount}, {AlertPay, AsksAmount}, {AlertBalances, AsksNothing}, {AlertTasks, AsksNothing},
	{AlertSummary, AsksRhythm}, {AlertBackup, AsksRhythm}, {AlertMissing, AsksNothing},
}

func asksOf(kind AlertKind) (Asks, error) {
	for _, each := range alertKinds {
		if each.kind == kind {
			return each.asks, nil
		}
	}
	return AsksNothing, fmt.Errorf("%w (alert %q)", kernel.ErrNotFound, kind)
}

func ruleConfig(r kernel.Reader) (notify.RuleConfig, error) {
	raw, _, err := kernel.Value(r, kernel.SettingValues, notify.RuleConfigKey())
	return notify.UnmarshalRuleConfig(raw), err
}

func saveRuleConfig(tx *kernel.Tx, rules notify.RuleConfig) error {
	raw, err := json.Marshal(rules)
	if err != nil {
		return fmt.Errorf("store alerts: %w", err)
	}
	return kernel.SetValue(tx, kernel.SettingValues, notify.RuleConfigKey(), string(raw))
}

// with returns a copy of a map with one value changed. The zero value takes it out.
func with[V comparable](values map[string]V, name string, value V) map[string]V {
	out := maps.Clone(values)
	if out == nil {
		out = make(map[string]V)
	}
	var none V
	if value == none {
		delete(out, name)
	} else {
		out[name] = value
	}
	return out
}

// withLimit saves an amount together with the currency it is in.
func withLimit(rules notify.RuleConfig, rule string, limit money.Money) notify.RuleConfig {
	rules.Thresholds = with(rules.Thresholds, rule, limit.Amount)
	rules.LimitIn = with(rules.LimitIn, rule, limit.Currency)
	return rules
}

// alarm is everything the section about alerts is read from.
type alarm struct {
	rules    notify.RuleConfig
	reminder backup.Cadence
	base     string
	units    currency.Units
	members  []domain.Member
}

func openAlarm(r kernel.Reader) (alarm, error) {
	var a alarm
	stored, err := kernel.Settings(r)
	if err != nil {
		return a, err
	}
	a.base, a.units = normalCode(stored.BaseCurrency), stored.TwoDecimals
	if a.rules, err = ruleConfig(r); err != nil {
		return a, err
	}
	a.reminder = backup.DefaultCadence
	if rhythm, ok, err := kernel.Value(r, kernel.SettingValues, backupRhythmKey); err != nil {
		return a, err
	} else if ok && rhythm != "" {
		a.reminder = backup.ParseCadence(rhythm)
	}
	a.members, err = kernel.List(r, kernel.Members)
	slices.SortStableFunc(a.members, func(a, b domain.Member) int { return strings.Compare(a.Name, b.Name) })
	return a, err
}

// rule returns one kind as it is now.
func (a alarm) rule(kind AlertKind, asks Asks) AlertRule {
	id := string(kind)
	out := AlertRule{Kind: kind, Asks: asks, On: a.rules.IsEnabled(id), MemberID: a.rules.MemberFor(id)}
	if kind == AlertMissing {
		return AlertRule{Kind: kind, On: true, Fixed: true, Stamp: stampOf(id)}
	}
	for _, member := range a.members {
		if member.ID == out.MemberID {
			out.Member = member.Name
		}
	}
	if out.Member == "" {
		out.MemberID = "" // gone, so it is everybody's
	}
	switch asks {
	case AsksAmount:
		saved := a.rules.Thresholds[id]
		limit := money.New(notify.StandardLimit(id, a.base, a.units), a.base)
		if saved > 0 {
			limit.Amount = saved
		}
		out.Limit = &limit
		if saved > 0 && a.rules.LimitIn[id] != a.base {
			out.Doubt = doubt(limit, a.units)
		}
	case AsksDays:
		out.Days = int(notify.EffectiveThreshold(id, a.rules, standardDays(id)))
	case AsksRhythm:
		out.Rhythm = Rhythm(a.rules.EffectiveDigestCadence())
		if kind == AlertBackup {
			out.On = out.On && a.reminder.Schedules()
			out.Rhythm = Monthly
			if a.reminder == backup.Weekly {
				out.Rhythm = Weekly
			}
		}
	}
	out.Stamp = a.stamp(out)
	return out
}

func (a alarm) stamp(rule AlertRule) kernel.Stamp {
	parts := []string{string(rule.Kind), strconv.FormatBool(rule.On), strconv.Itoa(rule.Days), string(rule.Rhythm), rule.MemberID, a.base}
	if rule.Limit != nil {
		parts = append(parts, strconv.FormatInt(rule.Limit.Amount, 10), strconv.FormatBool(rule.Doubt != nil))
	}
	return stampOf(parts...)
}

// doubt returns what an amount was meant to be that was saved as if the currency had cents, or nil for
// one that has. An amount too large for that was not meant that way.
func doubt(limit money.Money, in currency.Units) *money.Money {
	units := in.Whole(limit.Currency)
	if units == 100 || limit.Amount > math.MaxInt64/units {
		return nil
	}
	meant := money.New(limit.Amount*units/100, limit.Currency)
	if meant.Amount <= 0 {
		return nil
	}
	return &meant
}

func standardDays(id string) int64 {
	for _, rule := range notify.DefaultRules() {
		if rule.ID == id {
			return int64(rule.Threshold)
		}
	}
	return 0
}

func (s service) Alerts(ctx context.Context) (Alerts, error) {
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Alerts, error) {
		a, err := openAlarm(r)
		if err != nil {
			return Alerts{}, err
		}
		out := Alerts{Base: a.base, Quiet: quietOf(a.rules)}
		for _, each := range alertKinds {
			out.Rules = append(out.Rules, a.rule(each.kind, each.asks))
		}
		if len(a.members) > 1 {
			for _, member := range a.members {
				out.Members = append(out.Members, Member{ID: member.ID, Name: member.Name})
			}
		}
		out.Ages, err = ages(r)
		return out, err
	})
	if err != nil {
		return Alerts{}, err
	}
	out.CanEdit = s.canEdit()
	if out.Outside, err = s.Outside(ctx); err != nil {
		return Alerts{}, err
	}
	return out, nil
}

func quietOf(rules notify.RuleConfig) Quiet {
	if rules.QuietStartMin == rules.QuietEndMin {
		return Quiet{From: usualQuietFrom, Until: usualQuietUntil}
	}
	return Quiet{On: rules.QuietHoursEnabled(), From: rules.QuietStartMin, Until: rules.QuietEndMin}
}

// ages returns the kinds of account in use, in the order of domain.AllAccountTypes.
func ages(r kernel.Reader) ([]Age, error) {
	stored, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	inUse, err := accountsInUse(r)
	if err != nil {
		return nil, err
	}
	kinds := make(map[domain.AccountType]bool)
	for _, accounts := range inUse {
		for _, account := range accounts {
			kinds[account.Type] = true
		}
	}
	windows := kernelread.FreshnessWindows(stored)
	var out []Age
	for _, kind := range domain.AllAccountTypes {
		if kinds[kind] {
			out = append(out, Age{AccountType: string(kind), Days: daysOf(windows[kind])})
		}
	}
	return out, nil
}

func daysOf(window int) int {
	if window <= 0 {
		return AgeNever
	}
	return window
}

func (s service) SwitchAlert(ctx context.Context, kind AlertKind, on bool) (kernel.Receipt, error) {
	return s.change(ctx, "switchAlert", func(tx *kernel.Tx) error {
		asks, err := asksOf(kind)
		if err != nil {
			return err
		}
		a, err := openAlarm(tx)
		if err != nil {
			return err
		}
		rule := a.rule(kind, asks)
		if rule.Fixed {
			return invalid("on", ProblemFixed)
		}
		if rule.On == on {
			return nil
		}
		return a.switchOn(tx, rule, on)
	})
}

// switchOn saves whether a rule is on, and leaves the rest of a.rules as it is.
func (a alarm) switchOn(tx *kernel.Tx, rule AlertRule, on bool) error {
	a.rules.Enabled = maps.Clone(a.rules.Enabled)
	if a.rules.Enabled == nil {
		a.rules.Enabled = make(map[string]bool)
	}
	a.rules.Enabled[string(rule.Kind)] = on
	if rule.Kind == AlertBackup && on && !a.reminder.Schedules() {
		if err := kernel.SetValue(tx, kernel.SettingValues, backupRhythmKey, string(rule.Rhythm)); err != nil {
			return err
		}
	}
	return saveRuleConfig(tx, a.rules)
}

func (s service) SetAlert(ctx context.Context, edit AlertEdit) (kernel.Receipt, error) {
	return s.change(ctx, "setAlert", func(tx *kernel.Tx) error {
		asks, err := asksOf(edit.Kind)
		if err != nil {
			return err
		}
		a, err := openAlarm(tx)
		if err != nil {
			return err
		}
		now := a.rule(edit.Kind, asks)
		if now.Fixed {
			return invalid("on", ProblemFixed)
		}
		if err := a.check(edit, asks); err != nil {
			return err
		}
		if same(now, edit) {
			return nil
		}
		if edit.Stamp != now.Stamp {
			return conflict("alert", string(edit.Kind))
		}
		id := string(edit.Kind)
		a.rules.Members = with(a.rules.Members, id, edit.MemberID)
		switch asks {
		case AsksAmount:
			a.rules = withLimit(a.rules, id, *edit.Limit)
		case AsksDays:
			a.rules.Thresholds = with(a.rules.Thresholds, id, int64(edit.Days))
		case AsksRhythm:
			if edit.Kind == AlertSummary {
				a.rules.DigestCadence = notify.DigestCadence(edit.Rhythm)
				break
			}
			now.Rhythm = edit.Rhythm
			if err := kernel.SetValue(tx, kernel.SettingValues, backupRhythmKey, string(edit.Rhythm)); err != nil {
				return err
			}
		}
		return a.switchOn(tx, now, edit.On)
	})
}

func (a alarm) check(edit AlertEdit, asks Asks) error {
	var problems kernel.Problems
	switch asks {
	case AsksAmount:
		if edit.Limit == nil || edit.Limit.Amount <= 0 || normalCode(edit.Limit.Currency) != a.base {
			problems.Add("limit", ProblemLimit)
		}
	case AsksDays:
		if edit.Days < 1 || edit.Days > mostDays {
			problems.Add("days", ProblemDays)
		}
	case AsksRhythm:
		if edit.Rhythm != Weekly && edit.Rhythm != Monthly {
			problems.Add("rhythm", ProblemChoice)
		}
	}
	if edit.MemberID != "" && !slices.ContainsFunc(a.members, func(m domain.Member) bool { return m.ID == edit.MemberID }) {
		problems.Add("memberID", ProblemMember)
	}
	return problems.Err()
}

// same reports whether an edit says what is saved already.
func same(now AlertRule, edit AlertEdit) bool {
	if now.On != edit.On || now.MemberID != edit.MemberID {
		return false
	}
	switch now.Asks {
	case AsksAmount:
		return now.Doubt == nil && now.Limit.Amount == edit.Limit.Amount
	case AsksDays:
		return now.Days == edit.Days
	case AsksRhythm:
		return now.Rhythm == edit.Rhythm
	}
	return true
}

func (s service) SetQuiet(ctx context.Context, quiet Quiet) (kernel.Receipt, error) {
	return s.change(ctx, "setQuiet", func(tx *kernel.Tx) error {
		var problems kernel.Problems
		if quiet.From < 0 || quiet.From >= minutesOfDay {
			problems.Add("from", ProblemQuiet)
		}
		if quiet.Until < 0 || quiet.Until >= minutesOfDay || quiet.Until == quiet.From {
			problems.Add("until", ProblemQuiet)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		rules, err := ruleConfig(tx)
		if err != nil || quietOf(rules) == quiet {
			return err
		}
		rules.QuietStartMin, rules.QuietEndMin, rules.QuietOff = quiet.From, quiet.Until, !quiet.On
		return saveRuleConfig(tx, rules)
	})
}

func (s service) SetAge(ctx context.Context, accountType string, days int) (kernel.Receipt, error) {
	return s.change(ctx, "setAge", func(tx *kernel.Tx) error {
		kind := domain.AccountType(accountType)
		if !slices.Contains(domain.AllAccountTypes, kind) {
			return fmt.Errorf("%w (kind of account)", kernel.ErrNotFound)
		}
		if days == 0 || days < AgeNever {
			return invalid("days", ProblemDays)
		}
		stored, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		if daysOf(kernelread.FreshnessWindows(stored)[kind]) == days {
			return nil
		}
		stored.FreshnessOverrides = with(stored.FreshnessOverrides, accountType, days)
		return kernel.PutSettings(tx, stored)
	})
}

// lastBackup returns when the browser last took a backup, or zero.
func lastBackup(r kernel.Reader) (time.Time, error) {
	raw, _, err := kernel.Value(r, kernel.SettingValues, lastBackupKey)
	if err != nil {
		return time.Time{}, err
	}
	at, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, nil // never, or nobody can tell
	}
	return at, nil
}
