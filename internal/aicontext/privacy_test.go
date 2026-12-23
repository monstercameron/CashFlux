// SPDX-License-Identifier: MIT

package aicontext

import (
	"strings"
	"testing"
)

func privacyInputs() Inputs {
	return Inputs{
		PeriodLabel: "July 2026",
		NetWorth:    "$100,000",
		Income:      "$5,000",
		Expense:     "$3,000",
		Accounts:    []Account{{Name: "Private Checking", Type: "checking", Balance: "$2,000"}},
		Budgets:     []Budget{{Name: "Dining Budget", Spent: "$250", Limit: "$400", State: "on track"}},
		Goals:       []Goal{{Name: "House Down Payment", Percent: 50, Target: "$50,000", TargetDate: "2028-01-01"}},
		Formulas:    []Formula{{Name: "savings_rate", Value: "40%"}},
		TopCategories: []Bucket{
			{Label: "Groceries", Amount: "$400"},
			{Label: "Rent", Amount: "$1,500"},
		},
		TopPayees: []Bucket{
			{Label: "Whole Foods", Amount: "$400"},
			{Label: "Landlord LLC", Amount: "$1,500"},
		},
		RecentTxns: []Txn{
			{Date: "Jul 3", Desc: "Whole Foods Market", Amount: "-$88.20", Category: "Groceries"},
		},
	}
}

func TestParseConversationTier(t *testing.T) {
	cases := map[string]ConversationTier{
		"aggregates-only":   TierAggregatesOnly,
		"AGGREGATES-ONLY":   TierAggregatesOnly,
		" aggregates-only ": TierAggregatesOnly,
		"full":              TierFull,
		"":                  TierFull,
		"nonsense":          TierFull,
	}
	for in, want := range cases {
		if got := ParseConversationTier(in); got != want {
			t.Errorf("ParseConversationTier(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestRedactFullIsPassthrough(t *testing.T) {
	in := privacyInputs()
	out := Redact(in, TierFull)
	if len(out.RecentTxns) != 1 || len(out.TopPayees) != 2 || len(out.Accounts) != 1 || len(out.Budgets) != 1 || len(out.Goals) != 1 {
		t.Fatalf("TierFull must pass inputs through unchanged, got %+v", out)
	}
}

// TestRedactAggregatesOnlyExcludesIndividualRecords verifies that after
// redaction, the serialized prompt contains no individual account, budget,
// goal, payee, or transaction detail while keeping totals, account count, KPIs,
// and category totals.
func TestRedactAggregatesOnlyExcludesIndividualRecords(t *testing.T) {
	in := privacyInputs()
	out := Redact(in, TierAggregatesOnly)

	if len(out.Accounts) != 0 || len(out.Budgets) != 0 || len(out.Goals) != 0 || len(out.RecentTxns) != 0 || len(out.TopPayees) != 0 {
		t.Errorf("aggregates-only must drop Accounts, Budgets, Goals, RecentTxns, TopPayees; got %+v", out)
	}
	if out.AccountCount != 1 {
		t.Errorf("AccountCount = %d, want 1", out.AccountCount)
	}

	// Build the richest context and render it; no individual record string may survive.
	prompt := Build(out, Opts{Tier: TierTransactions}).Prompt()
	forbidden := []string{
		"Private Checking", "$2,000",
		"Dining Budget", "$250",
		"House Down Payment", "$50,000",
		"Whole Foods", "Landlord LLC", "Whole Foods Market", "-$88.20",
	}
	for _, s := range forbidden {
		if strings.Contains(prompt, s) {
			t.Errorf("aggregates-only prompt leaked %q:\n%s", s, prompt)
		}
	}

	// The aggregate signal must survive: totals, account count, KPIs, and category totals remain.
	for _, s := range []string{"across 1 accounts", "savings_rate", "Groceries", "$100,000"} {
		if !strings.Contains(prompt, s) {
			t.Errorf("aggregates-only prompt dropped aggregate %q:\n%s", s, prompt)
		}
	}
}

func TestToolAllowedUsesStrictAllowlist(t *testing.T) {
	for name := range AggregateToolNames {
		if !ToolAllowed(name, TierFull) {
			t.Errorf("TierFull should allow %q", name)
		}
		if !ToolAllowed(name, TierAggregatesOnly) {
			t.Errorf("TierAggregatesOnly should allow allowlisted tool %q", name)
		}
	}
	// Newly added or unlisted tools default to unavailable in Aggregates-only mode.
	for _, unknown := range []string{"brand_new_tool", "future_export_tool", ""} {
		if ToolAllowed(unknown, TierAggregatesOnly) {
			t.Errorf("unlisted tool %q allowed in Aggregates-only mode", unknown)
		}
	}
}

func TestAggregatesOnlyWithholdsDetailAndExternalTools(t *testing.T) {
	for _, name := range []string{
		"list_transactions", "list_uncategorized_transactions", "find_duplicate_transactions",
		"trace_report_row", "find_transactions", "data_manifest", "query_data", "read_record",
		"gather_tax_records", "search_documents", "list_recurring", "project_account",
		"get_account_details", "list_goal_reservations", "goal_funding_plan",
		"assess_financial_plan", "account_balances", "list_budgets", "list_goals",
		"check_goal_pace", "run_audit", "list_tasks", "list_members",
		"list_remembered_facts", "prepare_subscription_call", "run_what_if",
		"add_task", "web_search", "fetch_webpage",
	} {
		if ToolAllowed(name, TierAggregatesOnly) {
			t.Errorf("aggregates-only must withhold %q", name)
		}
		if !ToolAllowed(name, TierFull) {
			t.Errorf("full tier should allow %q", name)
		}
	}
	for _, name := range []string{
		"financial_summary", "spending_by_category", "spending_breakdown",
		"check_affordability", "list_categories", "list_report_sections",
		"report_section", "build_diagnostic", "route_image", "create_category",
	} {
		if !ToolAllowed(name, TierAggregatesOnly) {
			t.Errorf("aggregates-only should allow aggregate tool %q", name)
		}
	}
}

func TestConversationTierLabel(t *testing.T) {
	if TierFull.Label() == "" || TierAggregatesOnly.Label() == "" {
		t.Fatal("tiers must have non-empty labels")
	}
	if TierFull.Label() == TierAggregatesOnly.Label() {
		t.Error("tier labels must be distinct")
	}
}
