// SPDX-License-Identifier: MIT

package notify

import (
	"math"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// defaultBillLeadDays is how many days before a bill's due date the default
// bill-due rule starts notifying. C158: 7 days was too short to act before a pay
// cycle on a large bill (rent/mortgage/insurance) — two weeks gives time to move
// money or adjust. Still user-tunable per rule (Threshold).
const defaultBillLeadDays = 14

// defaultLargeTxnMinor is the default "large transaction" threshold in base-
// currency minor units (e.g. 50000 = $500.00). Users tune it per their budget.
const defaultLargeTxnMinor = 50000

// defaultLowBalanceMinor is the default "low balance" floor in base-currency
// minor units (e.g. 10000 = $100.00). A zero Threshold disables the alert,
// so a user can silence it without deleting the rule.
const defaultLowBalanceMinor = 10000

// defaultPaycheckMinor is the minimum income amount (minor units) that counts
// as a paycheck landing (e.g. 50000 = $500.00). Amounts below this are treated
// as incidental income rather than a paycheck. A zero Threshold disables the alert.
const defaultPaycheckMinor = 50000

// defaultUnusualFloorMinor is the minimum charge magnitude (minor units) an
// "unusual charge" alert considers — below this, an above-normal charge is too
// small to be worth flagging (e.g. 5000 = $50.00). The ratio test (a charge much
// larger than the payee's own typical amount) is the real trigger; this floor
// just suppresses noise on trivial amounts. A zero Threshold disables the alert.
const defaultUnusualFloorMinor = 5000

// unitsPerDollar is a round number of units of a currency that is worth roughly a US dollar. The ones
// that are not here have one of the same size, or a hundred when they have no decimals.
var unitsPerDollar = map[string]int64{"JPY": 100, "INR": 100, "MXN": 20, "CNY": 10}

// StandardLimit returns a rule's default threshold of money in the smallest units of a main currency,
// or zero for a rule without one. It is worth about as much as the dollars above, as a round amount:
// ¥50,000 and not 50,000 cents (#649). units are the decimals that the household counts it in.
func StandardLimit(ruleID, code string, units currency.Units) int64 {
	var cents int64
	switch ruleID {
	case RuleLarge:
		cents = defaultLargeTxnMinor
	case RuleLowBalance:
		cents = defaultLowBalanceMinor
	case RulePaycheck:
		cents = defaultPaycheckMinor
	case RuleUnusual:
		cents = defaultUnusualFloorMinor
	}
	whole, known := unitsPerDollar[code]
	decimals := units.Decimals(code)
	if !known {
		whole = 1
		if decimals == 0 {
			whole = 100
		}
	}
	limit := cents / 100 * whole
	for range decimals {
		limit *= 10
	}
	return limit
}

// LegacyLimitDoubt returns what a saved money threshold was likely meant to be when an earlier
// version stored it without recording its currency and treated every currency as having cents. It
// returns nil when the currency is recorded, when the household counts the currency with two
// decimals, or when the scaled amount cannot be represented.
func LegacyLimitDoubt(ruleID string, cfg RuleConfig, base string, units currency.Units) *money.Money {
	saved := cfg.Thresholds[ruleID]
	if saved <= 0 || strings.EqualFold(strings.TrimSpace(cfg.LimitIn[ruleID]), strings.TrimSpace(base)) {
		return nil
	}
	whole := units.Whole(base)
	if whole == 100 || saved > math.MaxInt64/whole {
		return nil
	}
	meant := money.New(saved*whole/100, strings.ToUpper(strings.TrimSpace(base)))
	if meant.Amount <= 0 {
		return nil
	}
	return &meant
}

// AlertLimitDisplay returns the exact editable text for a money alert rule in the
// household's base currency, the raw saved minor-unit override (0 when using the
// standard default), and any legacy doubt when an earlier version saved the limit
// without recording its currency.
func AlertLimitDisplay(ruleID, base string, units currency.Units, cfg RuleConfig) (text string, savedMinor int64, doubt *money.Money) {
	savedMinor = cfg.Thresholds[ruleID]
	amount := StandardLimit(ruleID, base, units)
	if savedMinor > 0 {
		amount = savedMinor
	}
	text = money.FormatMinor(amount, units.Decimals(base))
	if savedMinor > 0 {
		doubt = LegacyLimitDoubt(ruleID, cfg, base, units)
	}
	return text, savedMinor, doubt
}

// ParseAlertLimit parses a money alert threshold in the household's base currency.
// Only positive numbers matching the currency's decimal precision are accepted;
// zero is refused with an i18n key prompting the person to use the rule's switch.
func ParseAlertLimit(raw, base string, units currency.Units) (amt int64, errKey string) {
	amt, err := money.ParseMinor(strings.TrimSpace(raw), units.Decimals(base))
	if err != nil || amt < 0 {
		return 0, "alerts1.limitInvalid"
	}
	if amt == 0 {
		return 0, "alerts1.limitZero"
	}
	return amt, ""
}

// DefaultRules returns the recommended Phase-A notification rules — one per
// supported event — all enabled and delivered in-app, with no quiet hours and no
// frequency cap (the per-event occurrence keys already bound how often each can
// fire). They're the sensible out-of-the-box set the UI seeds for a new user and
// later lets them tweak (channels, thresholds, quiet hours) in Settings.
//
// Only the bill-due rule uses Threshold (its lead time in days); the other
// events take their cue from existing logic (freshness windows, budgeting's
// near/over classification, the digest period), so their Threshold stays 0.
func DefaultRules() []Rule {
	inApp := []Channel{ChannelInApp}
	return []Rule{
		{ID: RuleBillDue, Event: EventBillDue, Enabled: true, Channels: inApp, Threshold: defaultBillLeadDays},
		{ID: RuleBudget, Event: EventBudgetThreshold, Enabled: true, Channels: inApp},
		{ID: RuleStale, Event: EventStaleBalance, Enabled: true, Channels: inApp},
		{ID: RuleDigest, Event: EventDigest, Enabled: true, Channels: inApp},
		{ID: RuleBackup, Event: EventBackupDue, Enabled: true, Channels: inApp},
		{ID: RuleLarge, Event: EventLargeTransaction, Enabled: true, Channels: inApp, Threshold: defaultLargeTxnMinor},
		{ID: RuleLowBalance, Event: EventLowBalance, Enabled: true, Channels: inApp, Threshold: defaultLowBalanceMinor},
		{ID: RuleRunsShort, Event: EventRunsShort, Enabled: true, Channels: inApp},
		{ID: RuleOverLimit, Event: EventOverLimit, Enabled: true, Channels: inApp},
		{ID: RulePaycheck, Event: EventPaycheckLanded, Enabled: true, Channels: inApp, Threshold: defaultPaycheckMinor},
		{ID: RulePayAbsent, Event: EventPayAbsent, Enabled: true, Channels: inApp},
		{ID: RuleUnusual, Event: EventUnusualCharge, Enabled: true, Channels: inApp, Threshold: defaultUnusualFloorMinor},
		// C403: a to-do's own reminder offset had no delivery channel — it fed the
		// attention digest and nothing else, so a task set to remind three days
		// early reminded nobody. No threshold: the lead time is per-task, which is
		// the whole point of the feature.
		{ID: RuleTaskReminder, Event: EventTaskReminder, Enabled: true, Channels: inApp},
	}
}
