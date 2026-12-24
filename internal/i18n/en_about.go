// SPDX-License-Identifier: MIT

package i18n

// aboutKeys holds English strings for the dedicated /about screen (C290 / C293).
// Kept in a separate file from en.go (concurrent WIP) and merged at init time
// using the same pattern as en_home.go.
var aboutKeys = Catalog{
	// Section headings.
	"about.headingIdentity":  "CashFlux",
	"about.headingPrivacy":   "Privacy & your data",
	"about.headingCloudSync": "Cloud sync",
	"about.headingAI":        "AI features",
	"about.headingVersion":   "Version & changelog",

	// App identity.
	"about.tagline": "A local-first, household-aware budgeting app. Track spending, set budgets and goals, and see where your money goes — your data stays on this device by default.",

	// Privacy / local-first statement (C290, C293).
	"about.privacyLocalFirst": "CashFlux is local-first. Your financial data is stored on this device. You need no account, and nothing is uploaded by default. It leaves the device only when you turn on Cloud sync or use an AI feature, and then only what that feature needs.",
	"about.privacyExport":     "You can export a full backup of your data at any time from Settings → Data. The app works offline. It asks its own site for new versions, and when you enter a server or AI address in Settings it checks that address for availability or models. Nothing about your money is sent unless you turn on Cloud sync or use an AI feature.",
	"about.privacyNoTracking": "CashFlux collects no analytics and no crash reports, and has no ads.",

	// Cloud-sync disclosure (C291).
	"about.cloudSyncOff":     "Cloud sync is off by default. While cloud sync is off, only AI features can send financial data.",
	"about.cloudSyncOn":      "When cloud sync is on (Settings → Cloud), CashFlux encrypts your records and attached files on this device before sending them over HTTPS to the server you chose. The server cannot read encrypted records or files; copies synced from older versions without a passcode stay readable until replaced or deleted. The server does see your sign-in account, the names of your households, your devices, and when you sync. Optional Cloud billing uses Stripe or PayPal, and optional Cloud sign-in uses Google or GitHub.",
	"about.cloudSyncControl": "You can turn sync off at any time and delete data from your backend independently of the app.",

	// AI-key disclosure (C292).
	"about.aiKeyOwnKey":   "AI features use the provider you choose, such as OpenAI, with your own API key (bring-your-own-key), or through your sync server's AI proxy.",
	"about.aiKeyStorage":  "Your key is stored on this device. If you save it on your server instead, the server sends AI requests for you and can read both the requests and answers.",
	"about.aiKeyUsage":    "An AI request carries what it needs for the answer. That can include single transactions, documents, and the photo of a receipt you want read. Looking up exchange rates sends your currency codes to the AI service. When the assistant looks up public web pages, search words go to DuckDuckGo and page addresses go to r.jina.ai. In the assistant, “Aggregates only” keeps individual records on this device.",
	"about.aiKeySettings": "Add or remove your key in Settings → AI.",

	// Version card.
	"about.versionLabel":  "Version",
	"about.changelogLink": "See the full changelog →",
	"about.changelogHref": "https://github.com/monstercameron/CashFlux/blob/main/CHANGELOG.md",
	"about.licenseNote":   "CashFlux is open source, released under the MIT License.",
	"about.licenseHref":   "https://github.com/monstercameron/CashFlux/blob/main/LICENSE",
	"about.licenseLink":   "View license →",
	"about.sourceHref":    "https://github.com/monstercameron/CashFlux",
	"about.sourceLink":    "Source on GitHub →",
}

func init() {
	for k, v := range aboutKeys {
		english[k] = v
	}
}
