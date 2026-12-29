// SPDX-License-Identifier: MIT

package apphost

// wantedDifference documents an intentional difference between today's app code and the new kernel.
// Every entry has a plain-English reason a person can follow and the GitHub issue that decided it.
// Never add an entry here to paper over a discrepancy: unknown differences fail TestOldAppVsKernelParity.
type wantedDifference struct {
	ID     string
	Domain string
	Figure string
	Reason string
	Issue  string
}

// wantedDifferences is the single table of intentional old-app vs. kernel differences verified by
// TestOldAppVsKernelParity.
var wantedDifferences = []wantedDifference{
	{
		ID:     "W1",
		Domain: "Balances & Debt",
		Figure: "Legacy positive-owed debt balance",
		Reason: "Old ledger.BalancesThrough returns the raw stored positive balance for legacy LiabilityPositiveOwed accounts; the kernel normalizes every debt to a negative stated balance (reconcile.Stated) so every page uses one sign convention.",
		Issue:  "#530",
	},
	{
		ID:     "W2",
		Domain: "Net Worth (Cash Reserve)",
		Figure: "Spendable cash reserve with excluded or overdrawn cash accounts",
		Reason: "Old ledger.LiquidFromBalances includes accounts marked ExcludeFromNetWorth and subtracts overdrawn cash accounts; the kernel (accountkind.Spendable) excludes ExcludeFromNetWorth accounts and treats overdrawn cash accounts as debts on the Owe side rather than negative spendable cash.",
		Issue:  "#529, #309",
	},
	{
		ID:     "W3",
		Domain: "Income & Spending",
		Figure: "Legacy periodview.BuildTotals on linked refunds",
		Reason: "Legacy periodview.BuildTotals (used by old Dashboard selectors) calls ledger.PeriodTotals without TxnLinks refund netting, counting linked refunds as raw income; the kernel (and old Reports netted path) nets linked refunds against their purchase on the purchase's day and counts only excess as income.",
		Issue:  "#549, #554",
	},
	{
		ID:     "W4",
		Domain: "Income & Spending",
		Figure: "Category spending for an expense split with a positive credit/deposit line",
		Reason: "Old ledger.CategorySpendSeries ignores positive split lines inside an expense transaction so category totals exceed total spending; the kernel (counted) nets credit split lines against their category so categories add up to Page.Out to the cent.",
		Issue:  "#549, #554, #658",
	},
	{
		ID:     "W5",
		Domain: "Income & Spending & Tax",
		Figure: "Multi-currency split transaction rounding (1 minor unit)",
		Reason: "Old ledger.CategorySpendSeries converts each split line independently, which can differ by 1 minor unit from the converted whole payment; the kernel (counted, also used by schedulec.Group) converts each payment once and distributes the rounded amount across its split lines so parts always sum to the whole.",
		Issue:  "#554, #650",
	},
	{
		ID:     "W6",
		Domain: "Goals",
		Figure: "Monthly amount needed for a loan-linked goal after a payment this month",
		Reason: "Old goals.MonthlyNeeded divides today's remaining debt balance (shrinking mid-month after a payment); the kernel computes the month's part from the debt owed at the start of the month and credits this month's payments against what is still needed.",
		Issue:  "#734, #780",
	},
	{
		ID:     "W7",
		Domain: "Goals",
		Figure: "Standing of an active goal on its exact target day",
		Reason: "Old goals.Classify marks a goal Missed on its own target day (!TargetDate.After(now)); the kernel treats a goal as On Track on its target day and Late only after the day has passed.",
		Issue:  "#854",
	},
	{
		ID:     "W8",
		Domain: "Debt Payoff",
		Figure: "Multi-debt avalanche/snowball total interest with ahead payments, months without a payment, loan term, or escrow",
		Reason: "Legacy payoff.BuildPlanChecked without repay terms omits payments already made toward the upcoming payment day (Ahead), the interest since the last payment (MoreMonths), remaining loan term, and escrow/tax stripping; the kernel (kernelread.PlannedDebts + repay.Household.Opening) includes them all to match lender amortization.",
		Issue:  "#561, #698, #736",
	},
	{
		ID:     "W9",
		Domain: "Bills Due",
		Figure: "Open upcoming liability bills when overpaid ($0 owed), already paid/matched, or paid by then with entered money",
		Reason: "Legacy bills.OccurrencesWithin emits a statement bill for every liability with MinPayment > 0 even when overpaid ($0 owed) or already paid by a matching transfer/payment this cycle; the kernel (kernelread/dues + repay.Household) omits $0-owed debts and marks matched payments Settled, and lists a bill that money entered for an earlier day pays as that money.",
		Issue:  "#555, #581, #616, #736",
	},
	{
		ID:     "W10",
		Domain: "Tax",
		Figure: "Estimated annual tax income scope",
		Reason: "Old taxgather.NetIncomeWithLinks taxes all household income (including unrelated over-refunds and W-2 categories); kernel Reports.Tax taxes only income in the user-selected untaxed TaxDraft.IncomeCategoryIDs.",
		Issue:  "#357, #554",
	},
	{
		ID:     "W11",
		Domain: "Budgets",
		Figure: "Spent in the year of a budget with bills paid by transfer",
		Reason: "The old year leaves out bills paid by an outgoing transfer, such as car payments, so a budget they pushed over looked nearly unused; the kernel counts them, as the page of the budget does.",
		Issue:  "R7b squad 2",
	},
	{
		ID:     "W12",
		Domain: "Debt Payoff",
		Figure: "Interest and months of a plan with a debt in another currency",
		Reason: "The old plan turned what is owed and paid on such a debt into the main currency first and rounded the payment there; the kernel plans each debt in its own currency (payoff.Debt.Worth), so that Debt shows what Loans shows. The difference is wanted only when the same debts converted first give the old figures.",
		Issue:  "R7 sixth check, fault 7",
	},
	{
		ID:     "W13",
		Domain: "Debt Payoff",
		Figure: "Interest and months of a plan whose debts have their next payments in different calendar months",
		Reason: "The old plan took the next payment of every debt for the same month, so the money of a debt that is gone reached another one up to a month before it was there; the kernel plans by calendar months (payoff.Debt.Starts). The difference is wanted only when the plan with those months gives exactly the figure of the kernel.",
		Issue:  "R8 fixer 12, point 3",
	},
}
