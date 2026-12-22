// SPDX-License-Identifier: MIT

package i18n

func init() {
	english["tax.netIncomeUnavailable"] = "Tax net income is unavailable: %s. No estimate was produced from incomplete records."
	english["tax.netIncomeHousehold"] = "Household tax records for the calendar year, whatever months the report covers: all report-eligible income, wages included, less user-marked deductible spending. This section does not follow the report account filter or establish business-only income or legal deductibility."
	english["tax.secTitleYear"] = "Business and tax in %d"
	english["tax.priorIncomeLabel"] = "Your income last year (%s)"
	english["tax.estFrom"] = "From %s of income in %d so far, wages included, less deductions. That comes to %s of tax for the year; aiming at %s."
	english["tax.estExceptions"] = "Two cases differ. Married and filing separately: count on 110% of last year's tax from $75,000 of income, not from $150,000. Last year's return covered less than 12 months: only 90% of this year's tax is safe."
	english["tax.schedNoRate"] = "Missing here: spending in %s, because there is no exchange rate for it."
	english["tax.schedFailed"] = "An amount is too large to add up, so this table is not shown."
	english["tax.gainsNoRate"] = "Not in the sums: sales in %s, because there is no exchange rate for it."
	english["tax.gainsNoCost"] = "Not in the sums, because nobody has entered what the shares cost: %s."
	english["tax.gainsUnclear"] = "Not in the sums, because nobody has said in which currency they are: %s. Investments asks for it."
	english["tax.gainsUnknown"] = "not known"
	english["tax.estNoRules"] = "The app does not know the tax rules for %d, so it shows no estimate."
}
