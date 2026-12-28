// SPDX-License-Identifier: MIT

package i18n

// settingsKernelKeys holds what the kernel's settings area says when it refuses something.
var settingsKernelKeys = Catalog{
	// The household's settings.
	"settings.problem.currency":       "Choose another currency from the list.",
	"settings.problem.answerCurrency": "Choose a currency from the list.",
	"settings.problem.answerThen":     "The amounts could mean two things in this currency. Choose the one with the right numbers.",
	"settings.problem.rate":           "Enter the rate as a number above zero, with a point before the decimals, such as 1.08.",
	"settings.problem.unread":         "The saved rate for %s cannot be read. Enter it again or remove it first.", // %s = the currency
	"settings.problem.day":            "Choose a day that is not in the future.",
	"settings.problem.language":       "Choose a language from the list.",
	"settings.problem.name":           "Enter a name that is not taken yet.",
	"settings.problem.key":            "Formulas need a name of small letters, digits and underscores that is not taken yet.",
	"settings.problem.keyUsed":        "Formulas or cards still use this field, so it has to stay as it is.",
	"settings.problem.choices":        "Enter at least one choice, and each of them once.",
	"settings.problem.choiceUsed":     "“%s” is still in use, so it has to stay in the list.", // %s = the choice
	"settings.problem.colour":         "Choose a colour, such as #2e8b57.",
	"settings.problem.faint":          "This colour is hard to see on its background. Choose a stronger one.",
	"settings.problem.scale":          "Choose a text size from the list.",
	"settings.problem.page":           "This page always stays in the menu.",
	"settings.problem.fixed":          "This alert cannot be changed.",
	"settings.problem.limit":          "Enter an amount above zero.",
	"settings.problem.days":           "Enter a number of days from the list.",
	"settings.problem.member":         "Choose somebody from the household.",
	"settings.problem.quiet":          "Quiet hours have to begin and end at different times.",
	"settings.problem.choice":         "Choose one from the list.",
	"settings.problem.tooLong":        "This is too long. %d characters is the most.",
	"settings.problem.tooMany":        "This is one too many. %d is the most.",

	// Files.
	"settings.problem.passphrase":      "Use at least %d characters. A short sentence is easy to remember.",
	"settings.problem.needsPassphrase": "This backup is encrypted. Enter its passphrase.",
	"settings.problem.wrongPassphrase": "The passphrase does not fit, or the file is damaged.",
	"settings.problem.unknown":         "CashFlux cannot use this file. Choose a backup, a household, a workspace, a look or texts.",
	"settings.problem.damaged":         "The file is damaged. Nothing was changed.",
	"settings.problem.newer":           "The file is from a newer version of CashFlux. Update CashFlux first.",
	"settings.problem.tooLarge":        "The file is too large. %d MB is the most.",
	"settings.problem.noRoom":          "There is not enough room on this device, so nothing was changed. Delete older copies or files first.",
	"settings.problem.otherName":       "This is not the name of the household.",
	"settings.problem.open":            "This workspace is open. Open another one first.",
	"settings.problem.fileMembers":     "This file changes who may do what in this household. Ask an owner to open it.",
	"settings.problem.copyMembers":     "This copy changes who may do what in this household. Only an owner can bring it back.",
	"settings.problem.sampleMembers":   "The sample replaces everybody in this household. Only an owner can start it.",

	// The AI service.
	"settings.problem.off":         "AI is off. Turn it on in the AI settings first.",
	"settings.problem.aiLimit":     "Your monthly limit for AI is reached, so nothing was sent.",
	"settings.problem.aiPrice":     "The cost of this AI request is not known, so nothing was sent while a monthly limit is set.",
	"settings.problem.answer":      "The answer could not be used. Try again, or enter the rates yourself.",
	"settings.problem.noKey":       "Add a key first.",
	"settings.problem.keyRefused":  "The service does not accept this key.",
	"settings.problem.noServer":    "Turn on sync first.",
	"settings.problem.address":     "Enter an address that begins with https://.",
	"settings.problem.noRelay":     "This copy of CashFlux runs without a server that can pass this on. Nothing was changed.",
	"settings.problem.ownAddress":  "Our server passes on only what goes to OpenAI, not to a service of your own.",
	"settings.problem.unreachable": "There was no answer. Check the connection and the address, then try again.",

	// Sync and the lock.
	"settings.problem.notServer":        "There is no CashFlux server at this address.",
	"settings.problem.signIn":           "The name or the password is wrong.",
	"settings.problem.taken":            "This name is taken. Choose another one.",
	"settings.problem.password":         "Use at least 12 characters.",
	"settings.problem.silentSignIn":     "The server has not answered yet. The sign-in may still have worked. Press Next to try again; it does no harm.",
	"settings.problem.silentAccount":    "The server has not answered yet. Your account may still have been made. Press Next to try again with the same name and password; you will not get a second account.",
	"settings.problem.silentPassword":   "The server has not answered yet. Your password may already be the new one. Press Save password to try again; it does no harm.",
	"settings.problem.silentStart":      "The server has not answered yet. It may already have your household. Press Start sync to try again; it will not be there twice.",
	"settings.problem.busy":             "There were too many tries. Wait a minute, then try again.",
	"settings.problem.suspended":        "Whoever runs this server has closed this account for now. Ask them about it.",
	"settings.problem.notKept":          "This device could not store the sign-in, so you are signed out again. Free up some space, then try again.",
	"settings.problem.otherWay":         "This server does not take names and passwords.",
	"settings.problem.signInAgain":      "The server has signed this device out. Sign in again. If your old password is refused, the new one already counts.",
	"settings.problem.noLock":           "Set a passcode first. It protects what is saved.",
	"settings.problem.sample":           "The sample household is not sent to a server. Start your own first.",
	"settings.problem.passcode":         "The passcode is wrong.",
	"settings.problem.weak":             "This passcode is easy to guess. Use at least 4 characters, and not one repeated or a row such as 1234.",
	"settings.problem.hint":             "The hint must not contain the passcode.",
	"settings.problem.deviceUnlock":     "This device could not be used to unlock CashFlux.",
	"settings.problem.notHere":          "This version of CashFlux cannot do this yet. Nothing was changed.",
	"settings.problem.workspaceDeleted": "This household was deleted on the server. Your copy on this device is safe.",
	"settings.rule.choice":              "“%s” in the field “%s” is in use, so it has to stay in the list.",
	"settings.rule.fieldFilled":         "Something was saved with the field “%s” since, and that would be lost.",
	"settings.rule.fieldUsed":           "A formula or a card uses the field “%s” by now. Take it out there first.",
	"settings.rule.field":               "The fields “%s” and “%s” would have the same name.",
}

func init() {
	for key, text := range settingsKernelKeys {
		english[key] = text
	}
}
