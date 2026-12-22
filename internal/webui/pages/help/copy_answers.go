// SPDX-License-Identifier: MIT

package help

// copyAnswers are the questions, their answers, and further words people may search for. An answer has
// at most three sentences. It puts the name of a button in quotes and spells it as the page with the
// button does, which TestHelpNamesWhatIsThere compares.
var copyAnswers = map[string]string{
	"web.help.begin.q":     "Where do I begin?",
	"web.help.begin.a":     "Add the account you pay from, with today's balance. Then add what you spend, or bring in a file from your bank. A budget and a goal can wait until you have seen a month.",
	"web.help.begin.words": "start, first, new, setup",

	"web.help.spend.q":     "How does CashFlux know what I can spend?",
	"web.help.spend.a":     "It takes the money in your checking, savings and cash accounts, and subtracts the bills still to come and what your goals ask for. Home shows the sum.",
	"web.help.spend.words": "safe, left, available, how much",

	"web.help.pages.q":     "Which page shows what?",
	"web.help.pages.a":     "Home is about today. Budgets is about this month, Reports about where the money went, Net worth about what you own and owe, and Planning about what comes next.",
	"web.help.pages.words": "where, find, overview",

	"web.help.sample.q":     "How do I get rid of the sample data?",
	"web.help.sample.a":     "Choose \"Start with your own\". The sample household goes away, with anything you added to it.",
	"web.help.sample.words": "demo, example, test data, remove",

	"web.help.import.q":     "How do I bring in transactions from my bank?",
	"web.help.import.a":     "On your bank's website, look for \"Download\" or \"Export\" and take OFX or QFX if you can, else CSV. Then choose \"Import a file\" here. What is already here is not added again, and you are asked about lines that are not clear.",
	"web.help.import.words": "csv, bank, statement, upload, download, file",

	"web.help.balance.q":     "An account shows the wrong balance. What now?",
	"web.help.balance.a":     "Open Accounts, choose \"Update balances\" and type what your bank says. If you want to find the difference, open the account and choose \"Match with a statement\".",
	"web.help.balance.words": "wrong, correct, reconcile",

	"web.help.move.q":     "How do I record a card payment, or money moved between my accounts?",
	"web.help.move.a":     "Choose \"Move money\" for both, so that neither counts as spending. Otherwise a card payment counts twice: once when you bought something and once when you paid the card.",
	"web.help.move.words": "transfer, credit card",

	"web.help.twice.q":     "The same payment is there twice.",
	"web.help.twice.a":     "Open it under Duplicates. You see where each entry came from and what merging does to your balance. Then choose \"Merge into one\", or \"Keep both\" if you really paid twice.",
	"web.help.twice.words": "duplicate, double",

	"web.help.currency.q":     "Why does a total leave something out?",
	"web.help.currency.a":     "An amount in another currency needs an exchange rate before it can be added up. The page names what it left out. Add the rate once and it counts everywhere.",
	"web.help.currency.words": "exchange rate, foreign, missing",

	"web.help.budget.q":     "How do I set a budget?",
	"web.help.budget.a":     "Choose \"Add budget\", then the categories it covers and an amount. Budgets shows what is left, and a mark on the bar shows where you should be by now.",
	"web.help.budget.words": "limit, plan, category, create",

	"web.help.over.q":     "I am over a budget. What can I do?",
	"web.help.over.a":     "Choose \"Move money\" on that budget and take the amount from another one. This changes your plan only. No money moves at your bank.",
	"web.help.over.words": "overspent, exceeded",

	"web.help.bill.q":     "Does CashFlux pay my bills?",
	"web.help.bill.a":     "No. It reminds you and keeps track, but it cannot move money at your bank. Pay there, then choose \"Mark as paid\" here.",
	"web.help.bill.words": "pay, due, subscription",

	"web.help.goal.q":     "How do I save for something?",
	"web.help.goal.a":     "Choose \"Add goal\", then an amount and, if you like, a day. Goals tells you what to set aside each month. Money you set aside can stay in its account, but no longer counts as free to spend.",
	"web.help.goal.words": "saving, target, emergency fund",

	"web.help.someone.q":     "How do I add somebody to the household?",
	"web.help.someone.a":     "Choose \"Add person\" under Household, and say whether they can edit or only look. You can then split costs and see what each person has.",
	"web.help.someone.words": "partner, family, member, share",

	"web.help.whose.q":     "What does it change whose account it is?",
	"web.help.whose.a":     "An account belongs to one person, to several in shares, or to everyone. Household and Net worth use this to show what each person has. It hides nothing: everybody in the household sees every account.",
	"web.help.whose.words": "owner, joint, shared",

	"web.help.role.q":     "Why can I look but not change anything?",
	"web.help.role.a":     "You are set to \"Can look\". Only an owner of the household can change that.",
	"web.help.role.words": "read-only, permission, viewer",

	"web.help.device.q":     "Can I use CashFlux on my phone and my computer?",
	"web.help.device.a":     "Yes, with sync. It needs a passcode and a server you run yourself, because CashFlux Cloud is not available yet. Your records are encrypted before they are sent.",
	"web.help.device.words": "sync, cloud, phone, tablet",

	"web.help.where.q":     "Where is my data?",
	"web.help.where.a":     "In this browser, on this device. It leaves the device only if you turn on sync or let an AI service answer.",
	"web.help.where.words": "privacy, private, storage, server, upload",

	"web.help.backup.q":     "How do I make a backup?",
	"web.help.backup.a":     "Choose \"Back up now\" in Settings, and keep the file somewhere else than on this device. Clearing the browser's data deletes your household, and a backup is the way back.",
	"web.help.backup.words": "export, save, restore",

	"web.help.undo.q":     "I did something by mistake. Can I take it back?",
	"web.help.undo.a":     "Choose \"Undo\" in the message right after it. Later, find the change under Activity, which shows what will go back before you undo it.",
	"web.help.undo.words": "delete, restore, mistake, history",

	"web.help.passcode.q":     "What if I forget my passcode?",
	"web.help.passcode.a":     "Nobody can recover it, because it is what your data is locked with. You can only start again and bring back a backup, so keep a recent one.",
	"web.help.passcode.words": "password, lock, forgot, pin",

	"web.help.assistant.q":     "What does the assistant get to see?",
	"web.help.assistant.a":     "Nothing leaves this device until you agree. If a question cannot be answered here, you see first what would be sent, to whom, and the most it can cost. You agree for one conversation, to totals only or to payments and shops too.",
	"web.help.assistant.words": "ai, openai, key, privacy",

	"web.help.changes.q":     "What can the assistant change?",
	"web.help.changes.a":     "It can suggest to add a transaction, a to-do or a rule, set categories, merge duplicates, record money moved between your accounts, update a balance or set money aside for a goal. Nothing changes until you say yes, and you can undo it.",
	"web.help.changes.words": "ai, approve",

	"web.help.offline.q":     "Does it work without the internet?",
	"web.help.offline.a":     "Yes, once it has loaded on this device. Sync, the assistant with a key and links to other websites need a connection.",
	"web.help.offline.words": "internet, connection, airplane",

	"web.help.erase.q":     "How do I delete everything?",
	"web.help.erase.a":     "Choose \"Erase\" in Settings. This cannot be undone. What you synced stays on the server until you delete it there.",
	"web.help.erase.words": "wipe, reset, start over, delete",

	"web.help.bug.q":     "Something is broken, or I have an idea.",
	"web.help.bug.a":     "Tell us on GitHub. You need an account there, a connection, and everybody can read it, so leave out names and amounts.",
	"web.help.bug.words": "contact, support, feedback, feature",

	"web.help.security.q":     "I found a security problem.",
	"web.help.security.a":     "Report it privately, so that it can be fixed before others know of it. This needs a GitHub account and a connection.",
	"web.help.security.words": "vulnerability, leak, exploit",

	"web.help.keys.q":     "Which keys can I use?",
	"web.help.keys.a":     "There are keys to search, to add something and to move through a list.",
	"web.help.keys.words": "keyboard, shortcut, hotkey",
}
