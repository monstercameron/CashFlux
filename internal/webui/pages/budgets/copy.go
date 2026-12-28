// SPDX-License-Identifier: MIT

package budgets

import (
	"context"
	"maps"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
)

// Copy is the wording of the page.
var Copy = merged(pageCopy, answerCopy, budgetCopy, formCopy, monthCopy)

// joinWords joins items using the localized list separator.
func joinWords(ctx context.Context, items []string) string {
	return strings.Join(items, i18n.T(ctx, "web.budgets.sep"))
}

func merged(parts ...i18n.Catalog) i18n.Catalog {
	out := i18n.Catalog{Messages: map[string]string{}, Plurals: map[string]i18n.PluralForms{}}
	for _, part := range parts {
		maps.Copy(out.Messages, part.Messages)
		maps.Copy(out.Plurals, part.Plurals)
	}
	return out
}

var pageCopy = i18n.Catalog{
	Plurals: map[string]i18n.PluralForms{
		"web.budgets.picture.look":    {One: "{count} budget needs a look", Other: "{count} budgets need a look"},
		"web.budgets.apart.corrected": {One: "{count} corrected balance", Other: "{count} corrected balances"},
		"web.budgets.none.more":       {One: "Show {count} more", Other: "Show {count} more"},
	},
	Messages: map[string]string{
		"web.budgets.title":             "Budgets",
		"web.budgets.empty.title":       "Decide where your money goes",
		"web.budgets.empty.text":        "A budget says how much you want to spend, for example on groceries each month.",
		"web.budgets.empty.member":      "{name} has no budgets",
		"web.budgets.empty.openMonth":   "Open {month}",
		"web.budgets.empty.startNow":    "Start them now",
		"web.budgets.empty.started":     "Budgets started now",
		"web.budgets.empty.startsText":  "Open {month} to see them, or start them now.",
		"web.budgets.empty.startsTitle": "Your budgets start on {day}",
		"web.budgets.everyone":          "Show everyone",
		"web.budgets.add":               "Add budget",
		"web.budgets.budget":            "Budget",
		"web.budgets.sep":               ", ",

		"web.budgets.list":               "Budgets",
		"web.budgets.group.saving":       "Saving up",
		"web.budgets.group.unknown":      "No figures",
		"web.budgets.picture.fine":       "Every budget is on track",
		"web.budgets.picture.past":       "Where each budget ended",
		"web.budgets.picture.future":     "What each budget will allow",
		"web.budgets.picture.scale":      "Every bar has its own budget as its scale: the solid mark is the limit, and what is over runs past it.",
		"web.budgets.picture.dashes":     "The dashed line is today.",
		"web.budgets.picture.open":       "Open the budget",
		"web.budgets.row.over":           "{amount} over",
		"web.budgets.row.paidByTransfer": "{amount} of it paid by transfer",
		"web.budgets.row.setAside":       "{amount} set aside for later bills",
		"web.budgets.row.left":           "{amount} left",
		"web.budgets.row.used":           "All used",
		"web.budgets.row.bills":          "{amount} left for bills",
		"web.budgets.row.billsShort":     "{amount} short for bills",
		"web.budgets.row.toGo":           "{amount} to go",
		"web.budgets.row.reached":        "Reached",
		"web.budgets.row.ended":          "{amount} left over",
		"web.budgets.row.short":          "{amount} short",
		"web.budgets.row.planned":        "{amount} planned",
		"web.budgets.row.marker":         "Day {day} of {days}",
		"web.budgets.row.move":           "Move money",
		"web.budgets.row.rate":           "Needs an exchange rate for {currencies}",
		"web.budgets.row.of.weekly":      "{spent} of {limit} a week",
		"web.budgets.row.of.biweekly":    "{spent} of {limit} every two weeks",
		"web.budgets.row.of.semimonthly": "{spent} of {limit} twice a month",
		"web.budgets.row.of.monthly":     "{spent} of {limit}",
		"web.budgets.row.of.quarterly":   "{spent} of {limit} a quarter",
		"web.budgets.row.of.yearly":      "{spent} of {limit} a year",

		"web.budgets.whole.name":        "All budgets",
		"web.budgets.every.weekly":      "Each week",
		"web.budgets.every.biweekly":    "Every two weeks",
		"web.budgets.every.semimonthly": "Twice a month",
		"web.budgets.every.quarterly":   "Each quarter",
		"web.budgets.every.yearly":      "Each year",
		"web.budgets.limit.one":         "{base}, {first}",
		"web.budgets.limit.two":         "{base}, {first}, {second}",
		"web.budgets.limit.owner":       "Only {name}’s spending",
		"web.budgets.limit.monthMore":   "plus {amount} left from {month}",
		"web.budgets.limit.monthLess":   "less {amount} over in {month}",
		"web.budgets.limit.carriedMore": "plus {amount} from before",
		"web.budgets.limit.carriedLess": "less {amount} over before",
		"web.budgets.limit.raisedMore":  "plus {amount} added",
		"web.budgets.limit.raisedLess":  "less {amount} moved out",

		"web.budgets.apart":             "Not counted",
		"web.budgets.none.title":        "No budget counts this",
		"web.budgets.none.title.member": "What {member} spent that no budget counts",
		"web.budgets.none.category":     "Without a category",
		"web.budgets.none.sort":         "Sort them",
		"web.budgets.none.give":         "Make a budget",
		"web.budgets.none.for":          "{action}: {category}",
		"web.budgets.none.everyone":     "Count everyone’s spending",
		"web.budgets.none.counted":      "{budget} counts what everyone spends",
		"web.budgets.none.goals":        "{amount} of it was paid from goals",
		"web.budgets.none.owners-only":  "{budget} counts only what {owner} spends",
		"web.budgets.none.starts-later": "{budget} starts {day}",
		"web.budgets.none.saves-up":     "{budget} is for saving and counts no spending",

		"web.budgets.plan.title":           "Your plan",
		"web.budgets.plan.free":            "{amount} was not planned",
		"web.budgets.plan.full":            "All your income is planned",
		"web.budgets.plan.goals":           "Goals",
		"web.budgets.plan.goalsMore":       "Your goals ask for {amount} more",
		"web.budgets.plan.goalsWaiting":    "Your goals ask for {amount} more. {waiting} of this month’s saving has arrived and is not set aside for a goal yet.",
		"web.budgets.plan.over":            "The plan is {amount} more than your income",
		"web.budgets.plan.noIncome":        "Say what you earn to see if the plan fits",
		"web.budgets.plan.budgets":         "Budgets",
		"web.budgets.plan.saving":          "Saving",
		"web.budgets.plan.once":            "Changed this once",
		"web.budgets.plan.once.why":        "Budgets were raised or lowered for {month}. The plan stays as it is.",
		"web.budgets.plan.rest":            "Not planned",
		"web.budgets.plan.tooMuch":         "Over your income",
		"web.budgets.plan.income":          "Income you count on",
		"web.budgets.plan.received":        "Come in so far",
		"web.budgets.plan.received.member": "Come in for {member} so far",
		"web.budgets.plan.member":          "{member} and the household",
		"web.budgets.plan.whole":           "The plan for all income",
		"web.budgets.plan.whole.why":       "The budgets of everybody share out the income of the household.",
		"web.budgets.plan.carried":         "Left from last month",
		"web.budgets.plan.setIncome":       "Set your income",
		"web.budgets.plan.allocate":        "Decide what gets it",
		"web.budgets.plan.accounts":        "Saving accounts",

		"web.budgets.save.title":     "Saving each month",
		"web.budgets.save.account":   "{account} ({currency})",
		"web.budgets.save.unread":    "Type an amount, such as 250.00",
		"web.budgets.save.goal":      "For {goal}",
		"web.budgets.save.reached":   "{goal} is reached",
		"web.budgets.save.match":     "Use {amount} for the goal too",
		"web.budgets.save.matchAria": "Use {amount} for {goal} ({account})",
		"web.budgets.save.matched":   "Goal updated",
		"web.budgets.save.saved":     "{account} gets {amount} a month",
		"web.budgets.save.share":     "Share {amount} equally",
		"web.budgets.save.shared":    "{amount} shared",
		"web.budgets.save.accounts":  "Accounts",
		"web.budgets.save.goals":     "Goals",
		"web.budgets.save.empty":     "Add a savings account to plan what it gets",

		"web.budgets.flex.set":       "Set the amount",
		"web.budgets.flex.change":    "Change the amount",
		"web.budgets.flex.bills":     "Bills",
		"web.budgets.flex.paid":      "Paid",
		"web.budgets.flex.settled":   "Nothing left to pay",
		"web.budgets.flex.expected":  "{amount} expected",
		"web.budgets.flex.noBill":    "No bill expected",
		"web.budgets.flex.irregular": "Now and then",
		"web.budgets.flex.aside":     "{amount} a month set aside",
		"web.budgets.flex.noAside":   "Nothing set aside",
		"web.budgets.flex.title":     "Everyday spending",
		"web.budgets.flex.onlyNow":   "Only for {month}",
		"web.budgets.flex.usually":   "Only for {month}, usually {amount}",
		"web.budgets.flex.earlier":   "Earlier months keep theirs.",
		"web.budgets.flex.amount":    "Amount",
		"web.budgets.flex.help":      "Leave it empty to set no amount.",
		"web.budgets.flex.save":      "Save amount",
		"web.budgets.flex.saved":     "Everyday amount saved",
	},
}
