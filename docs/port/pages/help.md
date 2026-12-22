# Help: what the page does today

Route `/help`, no parameters. Code: `internal/screens/help.go` (one file, 223 lines). Logic: none in the kernel yet. This is the baseline for the port: everything here must still be possible afterwards, or be listed as dropped in the design. Read from the code, not run.

## Purpose

Shows how far the first setup has come, what is new, and eight short texts on how CashFlux works.

## What the page depends on

`App.Settings().BaseCurrency` and the numbers of accounts, transactions, budgets, goals and members (`help.go:46-51`), and the version (`internal/version`). It follows changes of the data. No period, member, search or saved setting of its own. Everything else is fixed text. It changes nothing.

## Sections, top to bottom

Tiles: the first is as wide as the page, the others half (`help.go:204-222`).

1. **Help & getting started**: "CashFlux v1.19.162 · On this device"; "Setup steps done" with a large "4 of 6"; three chips: Shortcut list "?", Command palette "Ctrl+K", Works offline "Yes"; one sentence, see below.
2. **Getting set up**: six steps, each with ✓ or ○, and the button **Open the guided setup** (`/setup`).
3. **What's new**: two sentences on what CashFlux is and on privacy, four fixed bullets, and "See the full changelog" (GitHub, new tab).
4. **Eight topics**, all open, in this order: Getting started, Bringing in your data, Budgets, goals & reports, The Smart layer, Keyboard shortcuts, Your privacy, Support & feedback, Works offline.

There is no search and no index, and nothing on the page opens or closes.

## The checklist

| Step | Done when | Leads to |
| --- | --- | --- |
| Confirm your base currency and week start in Settings | a main currency is set | `/settings` |
| Add an account | there is at least one account, archived or not | nothing |
| Record a transaction | there is at least one transaction | nothing |
| Set a budget | there is at least one budget | nothing |
| Set a savings goal | there is at least one goal | nothing |
| Add household members (optional) | there are two members or more | `/members` |

Expected results, for a test with fixed data:

| Household | Figure | Sentence |
| --- | --- | --- |
| New (`store.EmptyDataset`: one member, main currency USD) | 1 of 6 | 5 setup steps left — the checklist below links straight to each one. |
| The same, no main currency | 0 of 6 | 6 setup steps left — … |
| One member; an account and a transaction | 3 of 6 | 3 setup steps left — … |
| One member; an account, a transaction, a budget and a goal | 5 of 6 | 1 setup steps left — … |
| The same with a second member | 6 of 6 | You're all set up — nice work. Everything below is reference when you need it. |
| Sample data (`store.SampleDataset`) | 6 of 6 | the same |

## The texts, and what they describe

The other pages are being redesigned, so most of these texts stop being true. "Changed" means that an accepted design already says something else; "open" means that the design of that page is not there yet.

| Topic | What it says | Describes | State |
| --- | --- | --- | --- |
| Getting started 1 | "Accounts → Add account", then record from "the + button or the dashboard's Add transaction" | Accounts, Home, the shell | Changed: the main button of Accounts is "Update balances", "Add account" is in More; "Add" is in the bar at the bottom of a phone |
| Getting started 2 | A budget per category; targets in Goals; "the dashboard rolls it all up" | Budgets, Goals, Home | Changed: a budget can count several categories; Home opens with what can be spent. Goals open |
| Bringing in your data 1 | "Documents → import" for a bank's CSV file; columns are matched and duplicates marked before anything is saved | Documents, Duplicates | Open |
| Bringing in your data 2 | Most banks have an Export or Download on their transactions or statements page | the bank | Stays true |
| Budgets, goals & reports 1 | Budgets: what is left; Goals: pace; Reports: by category, payee and member, with trends | Budgets, Goals, Reports | Budgets still true; Goals and Reports open |
| Budgets, goals & reports 2 | "Financial health (in Plan & analyze)" gives a score and a next step | Health, the menu | Changed: the group is called "Understand", the page "Health" |
| The Smart layer 1 | Findings are optional; free ones run on the device; AI needs the person's own key | Assistant, Settings | Open. `/smart` now leads to `/assistant` |
| The Smart layer 2 | On and off in "Smart → Manage", how much of it is shown in Appearance | Assistant, Settings | Open; there is no Smart page any more |
| Keyboard shortcuts 1 | "?" shows the list; Ctrl or ⌘ K opens the command palette | the shell | Open: the new shell has neither |
| Keyboard shortcuts 2 | Alt+1 to 9 and 0 open pinned pages, Alt+M the menu filter, Alt+N adds a transaction | the shell | Open: the new shell has no pinned pages, no filter and no Alt keys |
| Your privacy 1 | Data is "never uploaded or shared"; back up from Settings | About, Settings, sync, Assistant | False today, see #614 |
| Your privacy 2 | A passcode (Settings) locks the screens and can encrypt the data on the device | Settings | Open. Still right in substance |
| Support & feedback | An invitation; **Report a bug** (`github.com/monstercameron/CashFlux/issues/new`) and **Feature requests & feedback** (`…/issues`), both in a new tab | GitHub | Stays |
| Works offline | "Everything here works offline — CashFlux runs entirely in your browser" | the app | Partly: sync, the assistant and the links to GitHub need a connection |
| What's new | Health score, friendlier dates and contrast, installable app, privacy line in the sidebar | the version | Fixed text, not tied to the version |

The strings are in `internal/i18n`: `en_helpcorpus.go`, `en_settingssurface.go`, `en_ui_gaps.go`, `en_i18nsweep.go`, `en.go` (`help.*`, `onboard.*`). Two headings and the figure "4 of 6" are English in the code (`help.go:193, 208, 216`).

## The shortcut list

Not on the page: "?" opens it as a layer over any page, and so does the command palette (`internal/app/shortcuts.go:245-270`).

| Keys | Does |
| --- | --- |
| Alt+1 to 9, 0 | Opens a pinned page |
| Alt+↑, ↓ | Moves the pinned page that has the focus |
| Alt+M, Alt+N | Menu filter; adds a transaction |
| Ctrl or ⌘ + K | Command palette |
| Ctrl or ⌘ + Z, with Shift | Undo, redo |
| Enter, Esc | Saves the open settings panel; closes a panel or the list |
| Shift+arrows | Resizes a tile of the dashboard, once it is picked up |
| ? | Shows and hides the list |

Keys that work and are not in the list: `/`, `[` and `]` on Budgets (`internal/budgetview/shortcuts.go`); j, k, Space, Enter, s, d, b and 1 while reviewing transactions, and more in the ledger (`internal/screens/review_keys.go`).

## Questions and answers that nobody sees

`internal/help` holds 12 questions with answers and a search (`Items`, `Filter`), with tests. No page uses it. Several answers are wrong and must not be copied: sync runs through a company that has nothing to do with it; "Back up everything" is encrypted (it is plain, a separate command encrypts); the keys N, F and G S do not exist; roles are "Viewer, Editor, or Admin" (they are owner, admin and viewer); without a passcode the data is not protected by a secret only the person knows.

## Ways in

The ? button in the top bar (`shell.go:1681`), the menu, the command palette under words such as help, support, bug, contact and docs (`shortcuts.go:416`), "Take the tour" on Home, "You can finish the remaining steps any time from the setup checklist in Help" at the end of Setup, and the notice "CashFlux updated to v… — see what's new in Help", once per version (`whatsnew.go`).

## States

- **Loading, failed**: only "not ready" when the app itself has not started. The data is in memory.
- **Empty**: never; the checklist then shows open steps.
- **Offline**: the page works, its GitHub links do not, and it does not say so.
- **Read-only member**: sees the same page, with steps that member may not do.
- **Narrow windows**: the same tiles below each other, with the shortcuts too.

## Defects and confusing behaviour

- **#614** Help, About and the key form promise that transactions stay on the device. In "Full detail", the standard, the assistant can send them.
- **#615** One person can never finish the checklist, the currency step is done before anybody did it, Home, Help and Setup count different steps, sample data completes everything, only two steps are links, and "1 setup steps left" has no singular.
- "What's new" has not changed for many versions, and the notice after each update sends people to it.
- The version and the privacy promise are on Help and on About, in different words.
- The shortcut list is not announced as a dialog, does not take the focus, and its Close button is English in every language.
- A person with a question has to read the whole page: there is no search, although one was written.
- Nothing helps with what goes wrong: a wrong balance, a payment that is there twice, an amount left out of a total, a mistake to take back.
