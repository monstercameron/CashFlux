// SPDX-License-Identifier: MIT

package about

import "github.com/monstercameron/GoWebFrameWerks/i18n"

// Copy is the wording of the page. What it says about people's data is a promise: change a sentence
// only together with the code that keeps it. Other pages link here instead of wording it again.
var Copy = i18n.Catalog{Messages: map[string]string{
	"web.about.title":        "About",
	"web.about.answer":       "CashFlux is a budgeting app that keeps your data on {place}.",
	"web.about.answer.sync":  "Cloud sync is off by default.",
	"web.about.answer.place": "this device",

	"web.about.privacy":          "Privacy and your data",
	"web.about.privacy.local":    "Your financial data is stored on this device. You need no account, and nothing is uploaded by default. Some servers that offer CashFlux ask you to sign in first.",
	"web.about.privacy.export":   "You can export a full backup of your data at any time from Settings, under Backup and files. The app works offline. It asks its own site for new versions. Nothing about you or your money is sent unless you turn on a feature that does.",
	"web.about.privacy.tracking": "CashFlux collects no analytics and no crash reports, and has no ads.",
	"web.about.privacy.link":     "Back up your data",

	"web.about.sync":         "Cloud sync",
	"web.about.sync.off":     "While cloud sync is off, only AI features can send financial data.",
	"web.about.sync.on":      "When cloud sync is on (Settings, under Sync), CashFlux sends an encrypted copy of your budget over HTTPS to the server you chose. The server cannot read your records. It does see the names of your households, your devices and when you sync. Files you add are not sent. The rows of a table file are, because tiles show them.",
	"web.about.sync.control": "You can turn sync off at any time and delete the copy on your server without the app.",
	"web.about.sync.link":    "Set up or turn off sync",

	"web.about.ai":         "AI features",
	"web.about.ai.key":     "AI features use the provider you choose, such as OpenAI, with your own API key.",
	"web.about.ai.storage": "Your key is stored on this device. If you save it on your server instead, the server sends the requests for you and can read them.",
	"web.about.ai.usage":   "An AI request carries what it needs for the answer. That can include single transactions, documents, and the photo of a receipt you want read. Looking up exchange rates sends your currency codes to the AI service.",
	"web.about.ai.limits":  "In the assistant, “Totals only” keeps single payments and shops on this device. Helpers you let run by themselves send without asking each time.",
	"web.about.ai.link":    "Add or remove your key",

	"web.about.app":           "This app",
	"web.about.app.tagline":   "Track spending, set budgets and goals, and see where your money goes, by yourself or as a household.",
	"web.about.app.version":   "Version",
	"web.about.app.changes":   "Changes",
	"web.about.app.changelog": "See the full changelog",
	"web.about.app.source":    "Source code",
	"web.about.app.github":    "Source on GitHub",
	"web.about.license":       "CashFlux is open source, released under the MIT License.",
	"web.about.license.read":  "Read the license",
}}
