// SPDX-License-Identifier: MIT

package reports

import (
	"maps"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page.
var Copy = i18n.Catalog{Messages: merged(copyPage, copyAnswers, copyLists, copyDrawers, copyTaxes, copyFiles, copyPaper), Plurals: copyPlurals}

func merged(parts ...map[string]string) map[string]string {
	all := map[string]string{}
	for _, part := range parts {
		maps.Copy(all, part)
	}
	return all
}

var copyPage = map[string]string{
	"web.reports.title":       "Reports",
	"web.reports.empty.title": "See where your money goes",
	"web.reports.empty.text":  "Add or import transactions. Then you see here what came in, what went out and what changed.",
	"web.reports.empty.add":   "Add transaction",

	"web.reports.time.days": "{from} to {to}",

	"web.reports.filter.member":  "Person",
	"web.reports.filter.bank":    "Bank",
	"web.reports.filter.kind":    "Kind of account",
	"web.reports.filter.account": "Account",
	"web.reports.filter.all":     "All",
	"web.reports.filter.shared":  "Shared",
	"web.reports.saved":          "Report saved",
	"web.reports.forgotten":      "Saved report deleted",

	"web.reports.kind.checking":       "Checking",
	"web.reports.kind.debit":          "Debit card",
	"web.reports.kind.savings":        "Savings",
	"web.reports.kind.cash":           "Cash",
	"web.reports.kind.credit_card":    "Credit card",
	"web.reports.kind.line_of_credit": "Line of credit",
	"web.reports.kind.loan":           "Loan",
	"web.reports.kind.personal_loan":  "Personal loan",
	"web.reports.kind.mortgage":       "Mortgage",
	"web.reports.kind.utilities":      "Bill",
	"web.reports.kind.investment":     "Investments",
	"web.reports.kind.retirement":     "Retirement",
	"web.reports.kind.crypto":         "Crypto",
	"web.reports.kind.property":       "Property",
	"web.reports.kind.vehicle":        "Vehicle",
	"web.reports.kind.other":          "Other",

	"web.reports.chart.one":        "{in} came in and {out} went out",
	"web.reports.chart.all":        "You kept {amount} in all.",
	"web.reports.chart.all.soFar":  "You kept {amount} in all, with {name} so far.",
	"web.reports.chart.over":       "In all, you spent {amount} more than came in.",
	"web.reports.chart.over.soFar": "In all, with {name} so far, you spent {amount} more than came in.",
	"web.reports.chart":            "In and out",
	"web.reports.view":             "What this shows",
	"web.reports.view.days":        "By day",
	"web.reports.view.months":      "By month",
	"web.reports.view.years":       "By year",
	"web.reports.view.table":       "Table",
	"web.reports.table":            "Category",
	"web.reports.flow.through":     "All the money",
	"web.reports.flow.kept":        "You kept {amount} of the {in} that came in",
	"web.reports.flow.over":        "You took {amount} from savings",
	"web.reports.flow.saved":       "Nothing came in, so all of it came from savings",
	"web.reports.flow.into":        "What the {amount} for {name} went to",
	"web.reports.partOfLine":       "All of {name}",
	"web.reports.flow.back":        "Back to all the money",
	"web.reports.flow.payments":    "Show the payments",
	"web.reports.flow.all":         "Everything by category",
	"web.reports.in":               "In",
	"web.reports.out":              "Out",
	"web.reports.kept":             "Kept",
	"web.reports.step.soFar":       "{name} so far",
}

var copyAnswers = map[string]string{
	"web.reports.answer.more":     "You spent {amount} {when}, {change} more than {than}.",
	"web.reports.answer.less":     "You spent {amount} {when}, {change} less than {than}.",
	"web.reports.answer.same":     "You spent {amount} {when}, about the same as {than}.",
	"web.reports.answer.new":      "You spent {amount} {when}, and nothing {than}.",
	"web.reports.answer.alone":    "You spent {amount} {when}.",
	"web.reports.answer.nothing":  "You spent nothing {when}.",
	"web.reports.answer.noRates":  "Add an exchange rate for {currencies} to see what you spent.",
	"web.reports.because.missing": "That leaves out amounts in {currencies}, which have no exchange rate.",

	"web.reports.because.noIncome": "Nothing came in.",
	"web.reports.because.over":     "That is {amount} more than came in.",
	"web.reports.because.grew":     "{name} grew the most: {amount} more.",
	"web.reports.because.fell":     "{name} fell the most: {amount} less.",
	"web.reports.because.largest":  "Most of it went to {name}: {amount}.",

	"web.reports.when.in":    "in {name}",
	"web.reports.when.soFar": "in {name} so far",
	"web.reports.when.since": "since {from}",
	"web.reports.when.day":   "on {from}",
	"web.reports.when.days":  "from {from} to {to}",
	"web.reports.than.in":    "in {name}",
	"web.reports.than.byDay": "by this day in {name}",
	"web.reports.than.year":  "a year before",
	"web.reports.than.dates": "in the days from {from} to {to}",

	"web.reports.basis":                  "How this is worked out",
	"web.reports.all":                    "Show all time",
	"web.reports.rate":                   "Add rate for {currencies}",
	"web.reports.check.transfers.do":     "Check them",
	"web.reports.check.uncategorized":    "{amount} has no category. That is {percent}% of what you spent.",
	"web.reports.check.uncategorized.do": "Choose categories",
}

var copyLists = map[string]string{
	"web.reports.went":          "Where it went",
	"web.reports.came":          "Where it came from",
	"web.reports.inAll":         "{amount} in all",
	"web.reports.inAll.missing": "{total}. {missing}",
	"web.reports.sep":           ", ",
	"web.reports.pair":          "{first}, {second}",
	"web.reports.by":            "Show by",
	"web.reports.by.category":   "Category",
	"web.reports.by.shop":       "Shop",
	"web.reports.by.member":     "Person",
	"web.reports.by.tag":        "Tag",
	"web.reports.by.class":      "Everyday or bill",
	"web.reports.by.payment":    "Biggest payments",
	"web.reports.sort":          "Order",
	"web.reports.sort.size":     "Largest",
	"web.reports.sort.change":   "Changed most",

	"web.reports.underOne":    "Under 1%",
	"web.reports.change.more": "{amount} more",
	"web.reports.change.less": "{amount} less",
	"web.reports.change.same": "No change",
	"web.reports.change.new":  "New",

	"web.reports.none.category": "Without a category",
	"web.reports.none.shop":     "Without a name",
	"web.reports.none.member":   "Nobody in particular",
	"web.reports.none.tag":      "Without a tag",
	"web.reports.none.class":    "Without a category",
	"web.reports.none.field":    "Not filled in",

	"web.reports.line.severalTags": "Several tags",
	"web.reports.line.noRate":      "In {currency}, no exchange rate",
	"web.reports.line.others":      "Everything else",
	"web.reports.line.flex":        "Everyday",
	"web.reports.line.fixed":       "Bills",
	"web.reports.line.non-monthly": "Now and then",
	"web.reports.line.yes":         "Yes",
	"web.reports.line.no":          "No",
	"web.reports.line.itself":      "{name}, not sorted further",
	"web.reports.line.toDebts":     "Paid off debts",
	"web.reports.line.toSavings":   "Saved and invested",
	"web.reports.line.toThings":    "Into property and other things",
	"web.reports.line.toAccounts":  "Left in your accounts",
	"web.reports.line.kept":        "Kept",
	"web.reports.line.savings":     "From your savings",

	"web.reports.know":                "Worth knowing",
	"web.reports.know.fees":           "Recorded as fees and interest",
	"web.reports.know.dearest.days":   "The day you spent most",
	"web.reports.know.dearest.months": "The month you spent most",
	"web.reports.know.dearest.years":  "The year you spent most",
	"web.reports.know.biggest":        "The biggest payment",
	"web.reports.know.bills":          "Bills take {percent}% of what you spent",
	"web.reports.know.deductible":     "You can deduct this in {year}",
}

var copyDrawers = map[string]string{
	"web.reports.row.more":    "You spent {amount} on this, {change} more than {than}.",
	"web.reports.row.less":    "You spent {amount} on this, {change} less than {than}.",
	"web.reports.row.same":    "You spent {amount} on this, about the same as {than}.",
	"web.reports.row.new":     "You spent {amount} on this {when}, and nothing {than}.",
	"web.reports.row.only":    "You spent {amount} on this {when}.",
	"web.reports.row.income":  "{amount} came in from this {when}.",
	"web.reports.row.noRates": "Add an exchange rate for {currencies} to see what this comes to.",
	"web.reports.nothing":     "Nothing in the time shown.",

	"web.reports.transactions":    "Transactions",
	"web.reports.budget":          "Open budget",
	"web.reports.over.days":       "Day by day",
	"web.reports.over.months":     "Month by month",
	"web.reports.over.years":      "Year by year",
	"web.reports.payments":        "Payments",
	"web.reports.morePayments":    "Show more payments",
	"web.reports.partOf":          "Part of {whole}",
	"web.reports.notInTotal":      "Not in the total, because {currency} has no exchange rate",
	"web.reports.returned":        "{amount} of {whole} came back",
	"web.reports.parts":           "What it is made of",
	"web.reports.parts.shops":     "Shops",
	"web.reports.inOut":           "In and out",
	"web.reports.largest":         "Largest categories",
	"web.reports.only.months":     "Show only this month",
	"web.reports.only.years":      "Show only this year",
	"web.reports.step.kept":       "You kept {amount}.",
	"web.reports.step.over":       "You spent {amount} more than came in.",
	"web.reports.camein":          "Came in",
	"web.reports.wentout":         "Went out",
	"web.reports.keptShare":       "Kept, {percent}% of it",
	"web.reports.days":            "When you spend",
	"web.reports.days.busiest":    "{weekday} is the day you spend most.",
	"web.reports.weekday.short.0": "Sun",
	"web.reports.weekday.short.1": "Mon",
	"web.reports.weekday.short.2": "Tue",
	"web.reports.weekday.short.3": "Wed",
	"web.reports.weekday.short.4": "Thu",
	"web.reports.weekday.short.5": "Fri",
	"web.reports.weekday.short.6": "Sat",
	"web.reports.days.week":       "Through the week",
	"web.reports.days.payments":   "Payments",
	"web.reports.days.count":      "Number of payments",
	"web.reports.days.average":    "Average payment",
	"web.reports.days.middle":     "Half of them are below",

	"web.reports.parts.subcategories": "Subcategories",
	"web.reports.parts.categories":    "Categories",

	"web.reports.basis.parts":          "Where what you kept is",
	"web.reports.basis.parts.debts":    "More owed on debts",
	"web.reports.basis.parts.saved":    "Taken from savings and investments",
	"web.reports.basis.parts.things":   "Taken out of property and other things",
	"web.reports.basis.parts.accounts": "Less in your accounts",

	"web.reports.basis.left":      "Not counted",
	"web.reports.basis.how":       "How it is counted",
	"web.reports.basis.from":      "The figures are from {days}.",
	"web.reports.basis.percent":   "Percentages are rounded so that each list comes to 100. The same amount can have a point more or less in another list.",
	"web.reports.basis.returned":  "Money back is taken off its purchase, on the day of the purchase.",
	"web.reports.basis.against":   "They are compared with {days}.",
	"web.reports.basis.converted": "Amounts in {currencies} are converted at the rates you saved.",
	"web.reports.basis.checked":   "The accounts were checked against statements through {day}.",
	"web.reports.basis.unchecked": "Not every account was checked against a statement yet.",
}

var copyPlurals = map[string]i18n.PluralForms{
	"web.reports.when.months":     {One: "in the last month", Other: "in the last {count} months"},
	"web.reports.than.days":       {One: "the day before", Other: "in the {count} days before"},
	"web.reports.filter.matches":  {One: "Show {count} transaction", Other: "Show {count} transactions"},
	"web.reports.missing":         {One: "Without {currencies}, which has no exchange rate", Other: "Without {currencies}, which have no exchange rate"},
	"web.reports.chart.kept":      {One: "You kept money in {kept} of {count} finished month", Other: "You kept money in {kept} of {count} finished months"},
	"web.reports.know.freeDays":   {One: "You spent nothing on {count} day", Other: "You spent nothing on {count} days"},
	"web.reports.days.free":       {One: "On {count} day you spent nothing.", Other: "On {count} days you spent nothing."},
	"web.reports.basis.unplaced":  {One: "Transfers in {currencies} are in none of these, because it has no exchange rate.", Other: "Transfers in {currencies} are in none of these, because they have no exchange rate."},
	"web.reports.basis.counted":   {One: "One transaction counts {when}.", Other: "{count} transactions count {when}."},
	"web.reports.basis.accounts":  {One: "It is from one account.", Other: "They are from {count} accounts."},
	"web.reports.basis.transfers": {One: "{count} transfer between accounts", Other: "{count} transfers between accounts"},
	"web.reports.basis.leftOut":   {One: "{count} you marked to leave out", Other: "{count} you marked to leave out"},
	"web.reports.basis.corrected": {One: "{count} corrected balance", Other: "{count} corrected balances"},
	"web.reports.basis.later":     {One: "{count} dated after today", Other: "{count} dated after today"},
	"web.reports.check.transfers": {
		One:   "{count} payment looks like a transfer between your own accounts. It adds {amount} to what you spent.",
		Other: "{count} payments look like transfers between your own accounts. They add {amount} to what you spent.",
	},
}
