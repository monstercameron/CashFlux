# About: what the page does today

Routes `/about` and `/privacy`. Code: `internal/screens/about.go` (one function, 101 lines); wording `internal/i18n/en_about.go` and seven texts in `en_settingssurface.go:26-32`; version `internal/version`. No kernel area. Read from the code, not run.

## Purpose

Says what CashFlux is, what happens to people's data (on the device, with sync, with AI), which version is running, and under which licence it is published.

## How to get there

- `/about`: "About" in the "Set up" group of the menu (`screens.go:137`), and "About & privacy" at the foot of the household menu, beside "Private — your data stays on this device." and the version (`wsswitcher.go:107-116`).
- `/privacy` shows the same page under its own address, without a redirect (`app.go:369-384`). Nothing in the app links to it.
- Settings, Advanced has a second "About CashFlux" with version, build, update status, "Check for updates" and the release notes (`settings.go:1562-1590`). Help shows the version and the privacy promise too, in other words.

## What the page depends on

The version, set when the app is built (`version.Label()`, today "v1.19.162"). Nothing else: no records, member, period, currency or saved setting. All other content is fixed text. There are no figures of money.

## Sections, top to bottom

Tiles: the first is as wide as the page, the others half (`about.go:53-100`). Title "About", subtitle "What CashFlux is, privacy commitment, and version".

| Tile | Content, word for word |
| --- | --- |
| **CashFlux** | "local-first budgeting · built in the open". "Version & changelog" as the label of a large "v1.19.162". Three chips: Your data lives **On this device** (green); Tracking **None**; Cloud sync **Off by default**. "A local-first, household-aware budgeting app. Track spending, set budgets and goals, and see where your money goes — entirely on your device." |
| **Privacy & your data** | P1 "CashFlux is local-first. Your financial data is stored on this device only — no account is required, and nothing is uploaded anywhere by default."<br>P2 "You can export a full backup of your data at any time from Settings → Data. The app works offline; nothing reaches the network unless you explicitly turn on a feature that does."<br>P3 "CashFlux collects no analytics, no crash reports, and has no ads. There is no user account and no server that sees your transactions." |
| **Cloud sync** | C1 "Cloud sync is off by default. When it is turned off, no financial data ever leaves your device."<br>C2 "When cloud sync is on (Settings → Cloud), CashFlux sends an encrypted copy of your budget over HTTPS to the server you set up. Your server and credentials are yours — CashFlux runs no shared sync server."<br>C3 "You can turn sync off at any time and delete data from your backend independently of the app." |
| **AI features** | A1 "AI features use OpenAI's API with your own API key (bring-your-own-key). CashFlux does not provide or proxy an API key."<br>A2 "Your key is stored only on this device (in the browser's local storage). It is never sent to a CashFlux server."<br>A3 "Your key and only the relevant summary (not raw transactions) are sent directly from your browser to OpenAI, and only when you trigger an AI feature."<br>Button "Add or remove your key in Settings → AI." |
| **Version & changelog** | "Version: v1.19.162" again. "See the full changelog →", "Source on GitHub →". "CashFlux is open source, released under the MIT License." "View license →" |

## Actions and links

| What | Leads to |
| --- | --- |
| Add or remove your key in Settings → AI. | Settings, tab AI |
| See the full changelog | `https://github.com/monstercameron/CashFlux/blob/main/CHANGELOG.md`, new tab |
| Source on GitHub | `https://github.com/monstercameron/CashFlux`, new tab |
| View license | `https://github.com/monstercameron/CashFlux/blob/main/LICENSE`, new tab |

"Settings → Data" and "Settings → Cloud" are only words. The page changes nothing.

Licence: MIT, "Copyright (c) 2026 Earl Cameron" (`LICENSE`). The README names "monstercameron" instead.

## States

- **Loading, empty, failed**: none. Everything is in the program.
- **Offline**: all text works. The three GitHub links do not, and nothing says so. The licence itself can only be read online.
- **Read-only member**: the same page.
- **Hosted server**: `/about` and `/privacy` are behind the sign-in screen like every other page (`app.go:383`, `hostedgate.go:125-130`).
- **Narrow windows**: the same tiles below each other. No shortcuts of its own.

## Claims the code does not bear out

The wording above is kept as it is until the owner decides. #614 tracks this. "P2" and so on name the paragraphs.

| Claim | What the code does |
| --- | --- |
| A3 "not raw transactions" | The assistant starts in full detail (`uistate/aiprivacy.go`, `aicontext/privacy.go`). Its tools then return single transactions, records and document text. Filing by AI sends lists of transactions (`review_surface.go:400`, `rules.go:158`), and reading a receipt sends the photo (`screens/smartai.go:483`) |
| A3 "only when you trigger an AI feature" | Smart features with a schedule run by themselves when due (`screens/smartai.go:348-372`). A question for the assistant can be scheduled (`app/agentrunner.go`). The quote on the lock screen is asked for once a day as soon as a key is there (`app/lockquote.go`); it sends no financial data |
| A1, A3 "OpenAI" | Seven providers can be chosen, and any address that speaks the same protocol (`aiprovider/registry.go`, `settings.aiBaseUrlHint`). The assistant's web tools also ask DuckDuckGo and Jina, which see the question or the page's address (`chat_agent.go:197,225`) |
| A1 "does not … proxy an API key" and A2 "stored only on this device", "never sent to a CashFlux server" | Settings can save the key on the connected server, which then makes the AI requests (`app/backend.go:165`, `cloud_extras.go`, `server/ai.go`). Settings says it plainly: "The server can read the key and AI requests" (`cloud1.aiHint`) |
| A2 "in the browser's local storage" | The key is in IndexedDB, encrypted once a passcode is set (`aicredential.go`, `browserstore.SetDurable`). A detail, but wrong |
| P3 "no user account and no server that sees your transactions" | Accounts exist for sync (`cloud_auth.go`). The server cannot read what is synced, but it can read AI requests that go through it |
| P1 "no account is required", "nothing is uploaded anywhere by default"; C1 "off by default" | True for a normal install (`prefs.go:250`). When a CashFlux server also serves the app, the app cannot be used without signing in, and its connection is switched on at every start (`hostedgate.go:59-69`) |
| C1 "no financial data ever leaves your device" with sync off | AI features send some whether sync is on or off |
| C2 "CashFlux runs no shared sync server" | Settings offers "CashFlux's own hosted, subscription-based service" (`sync.segmentCommercialHint`), and `docs/SELF_HOSTING.md` describes a public installation |
| C2 "an encrypted copy" | Records and household names are encrypted before they are sent, always. Files are not sent. Device ids, times and sizes are readable by the server (`docs/SYNC_PRIVACY_REVIEW.md`) |
| P2 "nothing reaches the network unless you explicitly turn on a feature" | The app asks its own site every five minutes whether there is a new version (`swupdate.go:34`), and the background music comes from there. No personal data is sent |

Borne out by the code: the backup in Settings; working offline; no analytics, crash reports or ads (none found in the app or its scripts, and fonts come from its own site); sync needs encryption; turning sync off, and deleting the server's copy; MIT licence.

## Other defects and confusing behaviour

- **#614** the claims above; Help and the key form repeat some of them in other words.
- **#643** On a hosted server nobody can read the privacy text before signing in (see the states above).
- The version is on the page twice, and once more in Settings and in Help. Only Settings can say whether it is the newest.
- `/privacy` and `/about` are two addresses for one page.
- "Tracking: None" and the privacy text are far from the household menu's "your data stays on this device", which is also shown while sync is on.
- The app contains work by others under their own licences (the fonts, D3, Mermaid, marked, DOMPurify and Go modules). No page names them.
