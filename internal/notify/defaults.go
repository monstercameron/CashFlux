// SPDX-License-Identifier: MIT

package notify

import "github.com/monstercameron/CashFlux/internal/currency"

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
		{ID: RulePaycheck, Event: EventPaycheckLanded, Enabled: true, Channels: inApp, Threshold: defaultPaycheckMinor},
		{ID: RuleUnusual, Event: EventUnusualCharge, Enabled: true, Channels: inApp, Threshold: defaultUnusualFloorMinor},
		// C403: a to-do's own reminder offset had no delivery channel — it fed the
		// attention digest and nothing else, so a task set to remind three days
		// early reminded nobody. No threshold: the lead time is per-task, which is
		// the whole point of the feature.
		{ID: RuleTaskReminder, Event: EventTaskReminder, Enabled: true, Channels: inApp},
	}
}
