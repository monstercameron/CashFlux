// SPDX-License-Identifier: MIT

package saving

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// Copy is the wording of the messages about saving.
var Copy = i18n.Catalog{
	Messages: map[string]string{
		"web.saving.try":  "Try again",
		"web.saving.copy": "Download a copy",

		"web.saving.failing":           "Your latest changes are not saved",
		"web.saving.failing.room":      "This device has no room left. Free some space and try again. Until then your changes are only in this window, so keep it open or download a copy.",
		"web.saving.failing.refused":   "The browser does not let CashFlux save anything. Your changes are only in this window. Download a copy before you close it, and check whether your browser blocks storage for this site.",
		"web.saving.failing.locked":    "CashFlux was locked before it could save. Your changes are only in this window until you unlock it.",
		"web.saving.failing.pending":   "Changing the passcode is not finished. CashFlux keeps trying. Until it works, your latest changes are only in this window, so keep it open. If it closes, either the old or the new passcode opens CashFlux.",
		"web.saving.failing.unread":    "Another window has saved something that this one cannot read right now. CashFlux keeps trying and does not write over it.",
		"web.saving.failing.unsaved":   "Something went wrong while saving. CashFlux keeps trying. Until it works, your changes are only in this window, so keep it open or download a copy.",
		"web.saving.stopped":           "CashFlux is also open in another window, and that one has saved",
		"web.saving.stopped.copied":    "You have a copy of this window. You can open what the other window saved now.",
		"web.saving.stopped.copy":      "Download a copy of this window",
		"web.saving.stopped.open":      "Open what is saved",
		"web.saving.give":              "Give up the changes in this window?",
		"web.saving.give.keep":         "Keep them",
		"web.saving.give.up":           "Give them up",
		"web.saving.copied":            "Copy downloaded. You can bring it back under Settings, Your data.",
		"web.saving.copied.left":       "Copy downloaded, but without these files: {files}",
		"web.saving.copy.failed":       "The copy could not be made. Keep this window open and try again.",
		"web.saving.try.failed":        "That did not work yet.",
		"web.saving.open.failed":       "That did not work. Nothing was changed.",
		"web.saving.alone":             "CashFlux",
		"web.saving.held":              "This window has changes that are nowhere else",
		"web.saving.unopened":          "Your household could not be opened",
		"web.saving.unopened.kept":     "Nothing was deleted or changed, and CashFlux saves nothing until you decide what to do.",
		"web.saving.unopened.damaged":  "What is saved on this device is damaged, and so is its backup.",
		"web.saving.unopened.locked":   "It is locked with a passcode.",
		"web.saving.unopened.pending":  "A change of the passcode has begun and could not be finished yet.",
		"web.saving.unopened.unread":   "This device did not hand it out. That often passes. Close other CashFlux windows, or restart the browser.",
		"web.saving.unopened.file":     "Download the damaged data",
		"web.saving.unopened.new":      "Start a new household",
		"web.saving.unopened.unusable": "This device handed everything out, but CashFlux could not open it. Download what is saved before you try anything else.",
		"web.saving.unopened.owner":    "CashFlux cannot read whether this household belongs to a server account. If it does, open it from that account on another device. Otherwise download what is saved here before you try anything else.",
		"web.saving.reload":            "Reload",
		"web.saving.newer":             "A newer CashFlux has saved this household",
		"web.saving.newer.text":        "Reload this page to open it with the newer version. Nothing was deleted or changed.",
		"web.saving.newer.file":        "Download what is saved",
		"web.saving.earlier":           "The earlier CashFlux is in use again",
		"web.saving.earlier.text":      "Somebody went back to it in another window. So that nothing changes there, this window does not save any more. You can close it.",
		"web.saving.gone":              "What was saved on this device is gone",
		"web.saving.gone.text":         "Your browser cleared what was saved here, or another window erased it. This window still has your household, and nothing is written by itself. Save it here again, or download a copy before you close this window.",
		"web.saving.gone.copied":       "You have a copy of this window. You can still save this household here again, or close this window.",
		"web.saving.gone.save":         "Save it here again",
		"web.saving.lasting":           "Ask your browser to keep your household?",
		"web.saving.lasting.text":      "It is stored in this browser. When the device runs low on space, a browser may delete what websites store. You can ask yours not to.",
		"web.saving.lasting.ask":       "Ask the browser",
		"web.saving.lasting.later":     "Not now",
		"web.saving.lasting.yes":       "Your browser keeps your household now.",
		"web.saving.lasting.no":        "Your browser did not agree. Make a backup from time to time under Settings, Your data. You can ask again there.",
		"web.saving.lasting.failed":    "That did not work. You can ask your browser under Settings, Your data.",
		"web.saving.server":            "This household is kept on a server",
		"web.saving.server.text":       "This version of CashFlux cannot save there yet. Open the household in the CashFlux you used until now. Nothing was deleted or changed.",
		"web.saving.new":               "Start a new household?",
		"web.saving.new.text":          "CashFlux starts empty. The damaged data stays on this device as it is, so that it can still be repaired. If you have a backup, you can open it afterwards under Settings, Your data.",
		"web.saving.new.do":            "Start new",
	},
	Plurals: map[string]i18n.PluralForms{
		"web.saving.held.text": {
			One:   "{count} change would be lost when the household opens. Download a copy of this window, then try again.",
			Other: "{count} changes would be lost when the household opens. Download a copy of this window, then try again.",
		},
		"web.saving.newer.unsaved": {
			One:   "{count} change in this window is not saved, because this version is too old to add it. Download a copy of this window first, then reload this page.",
			Other: "{count} changes in this window are not saved, because this version is too old to add them. Download a copy of this window first, then reload this page.",
		},
		"web.saving.earlier.unsaved": {
			One:   "Somebody went back to it in another window, so {count} change in this window is not saved. Download a copy of this window if you want to keep it. Only the new CashFlux can open that copy.",
			Other: "Somebody went back to it in another window, so {count} changes in this window are not saved. Download a copy of this window if you want to keep them. Only the new CashFlux can open that copy.",
		},
		"web.saving.server.unsaved": {
			One:   "{count} change in this window is not saved, because this version of CashFlux cannot save on a server yet. Download a copy of this window, and open the household in the CashFlux you used until now.",
			Other: "{count} changes in this window are not saved, because this version of CashFlux cannot save on a server yet. Download a copy of this window, and open the household in the CashFlux you used until now.",
		},
		"web.saving.stopped.text": {
			One:   "{count} change in this window is not saved, because it would replace what the other window saved. Download a copy of this window first, then open what is saved.",
			Other: "{count} changes in this window are not saved, because they would replace what the other window saved. Download a copy of this window first, then open what is saved.",
		},
		"web.saving.give.text": {
			One:   "{count} change is only in this window and in no copy. It will be gone.",
			Other: "{count} changes are only in this window and in no copy. They will be gone.",
		},
	},
}
