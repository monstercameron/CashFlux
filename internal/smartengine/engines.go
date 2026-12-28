// SPDX-License-Identifier: MIT

package smartengine

import "github.com/monstercameron/CashFlux/internal/smart"

// engineFn is one Free feature's rule engine.
type engineFn func(Input) []smart.Insight

// engines maps the code of a feature to its rule engine, in the order of the catalog.
//
// It is a table and not a call in an init function of each file, so that a program that never asks for an
// engine can be built without them.
var engines = map[string]engineFn{
	"SMART-A1":   a1BalanceAnomaly,
	"SMART-A2":   a2DormantAccount,
	"SMART-A4":   a4CashPositioning,
	"SMART-A7":   a7RecurringCharges,
	"SMART-A8":   a8OverdraftForecast,
	"SMART-A9":   a9FeeBleed,
	"SMART-A14":  a14UtilCrossing,
	"SMART-A13":  a13EffectiveRate,
	"SMART-T2":   t2Duplicates,
	"SMART-T4":   t4BulkEdit,
	unusualCode:  u1Unusual,
	"SMART-T7":   t7MissingTxn,
	"SMART-T11":  t11Timeline,
	"SMART-T13":  t13RefundMatch,
	"SMART-T19":  t19NewMerchant,
	"SMART-T20":  t20NewSubscription,
	"SMART-B16":  b16CadenceMismatch,
	"SMART-T23":  t23StaleUncleared,
	"SMART-B7":   b7Seasonal,
	"SMART-B8":   b8SafeToSpend,
	"SMART-B9":   b9PacingNudge,
	"SMART-B10":  b10UncoveredSpending,
	"SMART-B13":  b13TrueUp,
	"SMART-G1":   g1SuggestedContribution,
	"SMART-G2":   g2Forecast,
	"SMART-G3":   g3AllocateSurplus,
	"SMART-G5":   g5GoalConflict,
	"SMART-G6":   g6MilestoneNudge,
	"SMART-G8":   g8GoalImpact,
	"SMART-G10":  g10WhatIf,
	"SMART-G11":  g11EmergencyFund,
	"SMART-G12":  g12SuggestGoals,
	"SMART-G13":  g13Windfall,
	"SMART-G14":  g14LinkAccount,
	"SMART-G15":  g15DebtStrategy,
	"SMART-G17":  g17AutoContribute,
	"SMART-G18":  g18Feasibility,
	"SMART-G19":  g19BorrowWarning,
	"SMART-G20":  g20Shared,
	"SMART-G21":  g21EmergencyResize,
	"SMART-D1":   d1AutoTodos,
	"SMART-P1":   p1DiscoverRecurring,
	"SMART-P4":   p4Affordability,
	"SMART-P5":   p5GoalOverlay,
	"SMART-P6":   p6ConfidenceBand,
	"SMART-P8":   p8ExtraDebt,
	"SMART-P9":   p9BreakEven,
	"SMART-P10":  p10BillShock,
	"SMART-AL1":  al1SuggestedProfile,
	"SMART-AL3":  al3SmartReserve,
	"SMART-AL5":  al5OutcomePreview,
	"SMART-SU1":  su1CancelCandidates,
	"SMART-SU3":  su3TrialConversion,
	"SMART-SU4":  su4AnnualSavings,
	"SMART-SU6":  su6CostCreep,
	"SMART-SU7":  su7UsageVsCost,
	"SMART-SU8":  su8Forgotten,
	"SMART-SU9":  su9RenewalReminders,
	"SMART-SU11": su11Zombie,
	"SMART-SU12": su12Attribution,
	"SMART-SU14": su14CancellationTally,
	"SMART-SU15": su15Pause,
	"SMART-BL1":  bl1PredictVariable,
	"SMART-BL2":  bl2CanCover,
	"SMART-BL3":  bl3MissedBill,
	"SMART-BL4":  bl4Autopay,
	"SMART-BL5":  bl5OptimalPayDate,
	"SMART-BL6":  bl6LateFeeRisk,
	"SMART-BL7":  bl7BillIncrease,
	"SMART-BL8":  bl8PaycheckGrouping,
	"SMART-BL9":  bl9SinkingFund,
	"SMART-BL10": bl10PayAllDue,
	"SMART-BL13": bl13StatementClarity,
	"SMART-BL14": bl14SeasonalBill,
	"SMART-BL15": bl15GracePeriod,
	"SMART-BL16": bl16PriceCreep,
}

// subsBacked are the engines that read the detected subscriptions (realSubs). A run that includes any
// of them detects those ONCE up front instead of once per engine, see Input.withDetectedSubs. The other
// subscription engines read the ledger itself.
var subsBacked = map[string]bool{
	"SMART-SU1":  true,
	"SMART-SU4":  true,
	"SMART-SU7":  true,
	"SMART-SU8":  true,
	"SMART-SU9":  true,
	"SMART-SU11": true,
	"SMART-SU12": true,
}
