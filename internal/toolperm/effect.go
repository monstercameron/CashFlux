// SPDX-License-Identifier: MIT

package toolperm

import "strings"

// Effect is the most a tool can do, and so whether running it needs the user's word.
//
// It used to be a "mutates" flag on each tool, and a tool that did not set it ran
// without asking. Forgetting was therefore silent, and the flag had no way to say
// "changes nothing, but sends something out". Here the zero value asks.
type Effect int

const (
	// EffectUndeclared is a tool nobody has classified. It asks, and is treated as a
	// change to the user's data.
	EffectUndeclared Effect = iota
	// EffectLocalRead looks at data on this device and tells only the model.
	EffectLocalRead
	// EffectSends passes model-chosen text to an outside service.
	EffectSends
	// EffectWrite changes the user's data.
	EffectWrite
)

// NeedsApproval reports whether the user must agree before the tool runs. Only a
// declared local read goes ahead without.
func (e Effect) NeedsApproval() bool { return e != EffectLocalRead }

// Declined is what the model is told when the user says no.
func (e Effect) Declined() string {
	if e == EffectSends {
		return "The user chose not to send this request, and nothing was sent. Continue without it, or ask what they would prefer."
	}
	return "The user declined this change."
}

// sends lists the tools that contact an outside service with text the model wrote.
var sends = map[string]bool{
	"web_search":    true,
	"fetch_webpage": true,
}

// localReads lists the tools that run without asking. Adding one is a statement that
// it changes nothing and that nothing it is given or finds leaves this device, other
// than in the reply to the model.
var localReads = map[string]bool{
	"account_balances":                true,
	"assess_financial_plan":           true,
	"build_diagnostic":                true,
	"check_affordability":             true,
	"check_goal_pace":                 true,
	"compare_to_range":                true,
	"data_manifest":                   true,
	"evaluate_formula":                true,
	"financial_summary":               true,
	"find_duplicate_transactions":     true,
	"find_transactions":               true,
	"gather_tax_records":              true,
	"get_account_details":             true,
	"goal_funding_plan":               true,
	"list_budgets":                    true,
	"list_categories":                 true,
	"list_formula_metrics":            true,
	"list_goal_reservations":          true,
	"list_goals":                      true,
	"list_members":                    true,
	"list_recurring":                  true,
	"list_remembered_facts":           true,
	"list_report_sections":            true,
	"list_tasks":                      true,
	"list_transactions":               true,
	"list_uncategorized_transactions": true,
	"parse_rapid_capture":             true,
	"prepare_subscription_call":       true,
	"project_account":                 true,
	"query_data":                      true,
	"read_record":                     true,
	"report_section":                  true,
	"route_image":                     true,
	"run_audit":                       true,
	"run_what_if":                     true,
	"search_documents":                true,
	"show_me":                         true,
	"spending_breakdown":              true,
	"spending_by_category":            true,
	"tax_limits":                      true,
	"trace_report_row":                true,
}

// EffectOf returns a tool's effect. A tool described in the table of changes is a
// write whatever else is said about it.
func EffectOf(tool string) Effect {
	tool = strings.TrimSpace(tool)
	if _, ok := rules[tool]; ok {
		return EffectWrite
	}
	switch {
	case sends[tool]:
		return EffectSends
	case localReads[tool]:
		return EffectLocalRead
	}
	return EffectUndeclared
}
