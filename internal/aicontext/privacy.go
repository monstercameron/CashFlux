// SPDX-License-Identifier: MIT

package aicontext

import "strings"

// ConversationTier is the per-conversation privacy choice for what the assistant
// is allowed to see (AG17). It is deliberately coarser and more legible than the
// graded Tier above: the user picks between sharing everything or sharing only
// aggregates, and a visible chip states which is active. Enforcement lives here,
// in one pure choke point, rather than in prompt wording the model might ignore.
type ConversationTier string

const (
	// TierFull shares the complete bounded context: aggregates, KPIs, breakdowns,
	// and recent transactions — the default, richest experience.
	TierFull ConversationTier = "full"
	// TierAggregatesOnly shares engine variables (KPIs) and category totals but
	// ZERO transaction- or payee-level detail — right-sized for questions like
	// "am I saving enough?" that never need a specific merchant.
	TierAggregatesOnly ConversationTier = "aggregates-only"
)

// ParseConversationTier maps a stored/UI string to a ConversationTier, defaulting
// to TierFull for anything unrecognized so a bad value fails open to the normal
// experience rather than silently blanking the context.
func ParseConversationTier(s string) ConversationTier {
	if strings.TrimSpace(strings.ToLower(s)) == string(TierAggregatesOnly) {
		return TierAggregatesOnly
	}
	return TierFull
}

// Label is a short, human-readable name for the tier, for the chip that states the
// active privacy level in the chat.
func (t ConversationTier) Label() string {
	if t == TierAggregatesOnly {
		return "Aggregates only"
	}
	return "Full detail"
}

// Redact returns a copy of in with all individual-record detail removed when
// the tier is aggregates-only: individual Accounts, Budgets, Goals, TopPayees,
// and RecentTxns are dropped (preserving AccountCount so totals still state
// how many accounts they cover). Engine variables (Formulas) and category
// totals (TopCategories) — the aggregate signal — are preserved. For TierFull
// the inputs pass through unchanged.
//
// This is the single enforcement point AG17 relies on: filtering the DATA, not
// hoping the prompt holds.
func Redact(in Inputs, tier ConversationTier) Inputs {
	if tier != TierAggregatesOnly {
		return in
	}
	out := in
	if out.AccountCount <= 0 {
		out.AccountCount = len(in.Accounts)
	}
	out.Accounts = nil
	out.Budgets = nil
	out.Goals = nil
	out.RecentTxns = nil
	out.TopPayees = nil
	return out
}

// AggregateToolNames is the strict allowlist of tools permitted under
// TierAggregatesOnly. Every tool not listed here — including any newly added
// tool — is withheld by default in Aggregates-only mode.
// Note: add_task stays withheld because its duplicate check reads open tasks
// and echoes an existing task title in its error response.
var AggregateToolNames = map[string]bool{
	"financial_summary":    true,
	"spending_by_category": true,
	"spending_breakdown":   true,
	"check_affordability":  true,
	"list_categories":      true,
	"list_formula_metrics": true,
	"evaluate_formula":     true,
	"list_report_sections": true,
	"report_section":       true,
	"compare_to_range":     true,
	"tax_limits":           true,
	"show_me":              true,
	"build_diagnostic":     true,
	"route_image":          true,
	"create_category":      true,
}

// ToolAllowed reports whether a tool may be offered to the model at the given
// tier. Every tool is allowed at TierFull; under TierAggregatesOnly only tools
// explicitly allowlisted in AggregateToolNames are permitted.
func ToolAllowed(name string, tier ConversationTier) bool {
	if tier != TierAggregatesOnly {
		return true
	}
	return AggregateToolNames[name]
}
