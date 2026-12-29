// SPDX-License-Identifier: MIT

package kerneltext

// assistant is what internal/kernel/assistant says.
var assistant = texts{
	"assistant.problem.question":     "Type a question first.",
	"assistant.problem.long":         "This is too long to read at once. Use at most %d characters.",
	"assistant.problem.title":        "Enter a name for the conversation.",
	"assistant.problem.titleTooLong": "Use at most 120 characters.",
	"assistant.problem.setup":        "AI is switched off, or no AI service is set up. Nothing was sent. Look at AI in Settings.",
	"assistant.problem.offline":      "You are offline. Your question is kept. Try again when you have a connection.",
	"assistant.problem.key":          "The AI service did not accept your key. Check it in Settings.",
	"assistant.problem.credit":       "Your account with the AI service has no credit left. Your question is kept. Add credit there, then try again.",
	"assistant.problem.answer":       "The AI service did not answer. Your question is kept. Try again in a moment.",
	"assistant.problem.share":        "Choose first what the AI service may see.",
	// %s = the monthly limit.
	"assistant.problem.limit": "You have used the %s you allow for AI this month. Nothing was sent. You can raise the limit in Settings.",
	// %s = the most it can cost, %s = what is left of the limit.
	"assistant.problem.cost":         "This could cost %s, more than the %s left this month. Nothing was sent. Ask something shorter, or raise the limit in Settings.",
	"assistant.problem.price":        "Nobody knows what this model costs, so your monthly limit cannot hold. Choose another model or remove the limit.",
	"assistant.problem.choice":       "Choose at least one change.",
	"assistant.problem.gone":         "It was deleted meanwhile.",
	"assistant.problem.changed":      "It was changed meanwhile.",
	"assistant.problem.done":         "It is so already.",
	"assistant.final.removed":        "A deleted conversation cannot be brought back.",
	"assistant.promise.whom.title":   "Who gets it",
	"assistant.promise.whom":         "This is about the assistant only. What it sends goes to the address set in Settings, or to your own CashFlux server if you chose that. It never goes to another address instead, and the assistant does not search the web.",
	"assistant.promise.when.title":   "When",
	"assistant.promise.when":         "Only after you saw what goes along and pressed Send. You choose in the assistant, for each conversation, what may go along. Once you allowed it there, the next questions of that conversation go without asking again. A helper you switched on runs by itself, with what you allowed it.",
	"assistant.promise.always.title": "What always goes along",
	// %d = messages, %d = months.
	"assistant.promise.always":       "Your question and up to %d earlier messages of the conversation. Income and spending by category for up to %d months. The names of your categories, your budgets and your goals. Totals such as cash, open bills and net worth. Your own instructions.",
	"assistant.promise.detail.title": "What goes along only with “Payments and shops too”",
	// %d = payments.
	"assistant.promise.detail":      "Up to %d payments with shop, day, amount, category and account. A payment without a shop goes with its description. Bills until the end of the month, and your accounts with name and balance. What you asked it to remember, and earlier answers that were made from these. If you ask about them: credit limits, rules, or what looks unusual.",
	"assistant.promise.never.title": "What never goes along",
	// %d = digits.
	"assistant.promise.never":       "Notes, files, and the internal names of your records. A number of %d or more digits in a name is taken out, so that account numbers stay here.",
	"assistant.promise.typed.title": "Two things to know",
	// %d = digits.
	"assistant.promise.typed": "What you type yourself is sent as you typed it: questions, instructions and things to remember, with every number in them. Numbers of fewer than %d digits in names go along too, such as the last four of a card. And your key goes to the service with each request, because it is what signs you in there.",
}
