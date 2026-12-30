// SPDX-License-Identifier: MIT

package kerneltext

// documents is what internal/kernel/documents says about an import, and why it refused one. A page can have
// wording of its own for these.
var documents = texts{
	// %d = transactions.
	"documents.notice.takenBack":   "Transactions removed: %d.",
	"documents.notice.kept":        "Changed transactions kept as you left them: %d.",
	"documents.notice.passed":      "Transactions that stay, because another import has them too: %d.",
	"documents.notice.unlinked":    "Links between payments that could not come back, because something else has changed since: %d.",
	"documents.notice.takenOut":    "Payments taken out because the bank took them back: %d.",
	"documents.notice.broughtBack": "Payments that are in your books again: %d.",
	// The codes of the currency of the statement and of the account.
	"documents.notice.leftSheet":   "Not read: the sheet \u201c%s\u201d with %d lines. It shows no payments, or it is hidden.",
	"documents.notice.leftPages":   "Pages that show only a picture and were not read: %d. Add them as photos, or type the payments in.",
	"documents.notice.leftUndated": "Lines with an amount but no day that were not read: %d. The first one is \u201c%s\u201d. Sums and balances are fine to leave out.",
	"documents.notice.leftAbove":   "Lines above the names of the columns that were not read: %d. The first one is \u201c%s\u201d.",
	"documents.notice.leftTrades":  "Purchases, sales and dividends that were not read: %d, in the investment account %s. Add them on Investments.",
	"documents.notice.notCompared": "The balances were not compared: the statement is in %s and the account in %s.",

	// %.0[1]s = the name of the file. It is left out, because pasted text has none.
	"documents.problem.kind":     "This is neither a statement nor a receipt that can be read. Choose another file.%.0[1]s",
	"documents.problem.damaged":  "This file is damaged and can't be read. Download it again, or choose another one.%.0[1]s",
	"documents.problem.long":     "%s has more in it than one answer can hold. Import a shorter period, or a file with a table from your bank.",
	"documents.problem.locked":   "This file needs a password. Save a copy without one and import that.%.0[1]s",
	"documents.problem.size":     "This file is too large to import. Choose a smaller one, such as a shorter period.%.0[1]s",
	"documents.problem.empty":    "There are no payments in this file. Choose another one.%.0[1]s",
	"documents.problem.holdings": "This is a list of holdings. Import it in Investments.%.0[1]s",
	"documents.problem.backup":   "This is a backup of CashFlux. Restore it in Settings.%.0[1]s",
	// %[2]d = the most lines.
	"documents.problem.lines": "This file has too many lines. At most %[2]d can be imported at once. Import a shorter period.",

	"documents.problem.agreed":    "Nothing was sent. Look at what would be sent, and agree to that.",
	"documents.problem.meanwhile": "%s was changed while the AI service was reading it. Nothing was replaced. Have it read again if you still want to.",
	"documents.problem.offline":   "There is no connection to the AI service. The file waits here.%.0[1]s",
	"documents.problem.key":       "The AI service refused your key. Check it in Settings.%.0[1]s",
	"documents.problem.limit":     "This month's limit for the AI service is reached. You can raise it in Settings.%.0[1]s",
	"documents.problem.cost":      "This can cost more than is left of this month's limit for AI. Nothing was sent. You can raise the limit in Settings.%.0[1]s",
	"documents.problem.price":     "Nothing was sent. There is a monthly limit for AI, and what this model costs is not known. Choose another model or remove the limit.%.0[1]s",
	"documents.problem.answer":    "The AI service could not read this file. A sharper picture may help.%.0[1]s",
	"documents.problem.credit":    "Your account with the AI service has no credit left. Add credit there. The file waits here.%.0[1]s",
	"documents.problem.busy":      "The AI service is busy or has trouble. Try again in a few minutes. The file waits here.%.0[1]s",
	// Off, an address, a key or a model.
	"documents.problem.settings": "The AI service can't be used the way it is set up. Look at AI in Settings. The file waits here.%.0[1]s",
	"documents.problem.service":  "The AI service did not answer as it should. Try again later. The file waits here.%.0[1]s",

	"documents.problem.choice":   "That is not one of the choices any more.",
	"documents.problem.columns":  "Choose the columns for the day, the text and the amount.",
	"documents.problem.decision": "That answer does not fit this line any more. Look at it again.",
	// %d = lines and questions.
	"documents.problem.open":     "Some lines or questions still need an answer: %d.",
	"documents.problem.finished": "This import is finished already.",
	"documents.problem.old":      "This import is from an earlier version and can't be taken back.",
	// %d = transactions.
	"documents.problem.changed": "Transactions that were changed since: %d. Choose whether they stay.",
	"documents.problem.day":     "Choose a day.",
	"documents.problem.text":    "Say what it was for.",
	"documents.problem.amount":  "Enter an amount other than zero.",
	// %s = the code of a currency.
	"documents.problem.currency": "Enter the amount in %s, the currency of the account.",
	"documents.problem.category": "This category is gone. Choose another one.",
	"documents.problem.from":     "Choose another account that paid.",
}
