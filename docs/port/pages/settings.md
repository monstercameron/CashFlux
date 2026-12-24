# Settings: what the page does today

Routes `/settings/<tab>`; `/settings` alone opens Household, and so does an unknown tab (`settings.go:1611`). `/sync` leads to `/settings/cloud`. `/appearance` and `/fields` are pages of their own. This is the baseline for the port: everything here must still be possible afterwards, or be listed as dropped in the design. Issue: #440. Kernel area: `internal/kernel/settings`, which is still empty.

Files without a folder are in `internal/app`. Read in the code, nothing was run. Results come from tests that exist, and say so.

## What it is for

How the app counts, looks and warns, what it may send where, and how the data gets out, in and away. Eight tabs in this order: Household, Preferences, Appearance, Alerts, AI, Cloud, Data, Advanced (`settings_tabs.go:13`). Each opens with a card that sums it up and mostly repeats the controls below it. The settings also open as a window over any page (`settings.go:86-119`), as do the options of one dashboard tile (`:739-883`; they belong to Home).

## Household (`settings_section.go:55-314`, `household_model.go`)

| Setting | Standard | Rules |
| --- | --- | --- |
| People | | chips; "Manage members" → `/members` |
| Default account | none | an account in use (`appstate.go:3803`); `Accounts.SetHouseholdDefault` |
| Base currency | USD | AUD CAD CHF CNY EUR GBP INR JPY MXN USD (`currency.go:37`). JPY has no cents |
| Budgeting method | simple | simple, zero-based, envelope (`settings.go:1199`). The flexible one is only on Budgets |
| Screens | all shown | hides 14 pages from the menu (`settings.go:932`); the dashboard cannot be hidden. `cashflux:hidden-modules` |
| Exchange rates | none | one row for each other currency, "1 EUR = 1.08 USD", saved when the field is left. Empty, 0 or unreadable removes it. Below: the inverse with four decimals and "as of" |
| Fetch live rates with AI | | needs an OpenAI key (`settings.go:1744-1884`). Asks a fixed model for all other currencies, lists proposals beside the present rate, the day and the cost. Apply one or all |

A rate says what one unit is worth in the base currency. It is out of date after more than 30 days; without a day it never is (`currency/staleness.go`).

## Preferences (`settings_section.go:472-635`)

| Setting | Standard | Rules |
| --- | --- | --- |
| Week starts on | Sunday | Monday, Saturday. Moves weekly budgets (`settings_budget_rekey.go`); fails as a whole with a message |
| Dates | Jan 2, 2006 | also 2006-01-02, 01/02/2006, 02/01/2006 |
| A payday | none | a day; budgets of two weeks count from it |
| Monthly income | none | in the base currency; none means it is read from transactions. Budgets has it too |
| Return on idle cash | 0, off | percent a year, for one figure of the formulas |
| Suggest a category after | 3 equal corrections (`learntally/tally.go:15`) | at least 1 |

## Appearance (`internal/screens/appearance.go`, `theme_editor.go`, `internal/theme`)

- **Mode**: dark (standard), light, system. **Motion**: full (standard), subtle, off. **Accent**: four swatches, #2e8b57 first. **Density**: comfortable (standard), compact.
- **Theme editor**: three sets (Forest, Midnight, Paper), eight colours, corner radius 0 to 48, text size 70 to 200%, font for text and for headings (five built in, or uploaded: .woff2 .woff .ttf .otf, 1 MB), thickness of icons, a banner (gradients, or an image up to 2 MB: .png .jpg .webp .gif). Export `cashflux-theme.json`, import, reset.
- **Contrast check** while editing (`theme.go:171`): text on page, card and raised card, and quiet text on card, need 4.5:1; the accent on the page 3:1. A failure warns; it does not stop anybody.
- **Music**: off, volume.

| Set | Page, card | Text, quiet, accent | Result |
| --- | --- | --- | --- |
| Midnight, the standard | #0e1116, #161b22 | #e6edf3, #9aa4af, #7c83ff | no warnings |
| Paper | #f6f5f1, #ffffff | #1f2328, #5b6068, #3f51d6 | no warnings |
| Forest | #0f1714, #16211c | #e8f1ec, #93a89d, #4fae84 | no warnings |

`TestPresetsAreValid` says so.

## Alerts (`settings.go:140-534`, `alerts_model.go`, `internal/notify/defaults.go`)

- **In the browser too**: off; asks for permission. **Summary**: weekly (standard) or monthly. **Quiet hours**: from and until; the same time means off.
- **Rules**, each on or off, for everyone or one member (two members or more), and **Test this rule**, which lists what it would raise today:

| Rule | Limit | Standard |
| --- | --- | --- |
| Bill due | days before | 14 |
| Large transaction, paycheck | amount | 500.00 |
| Low balance | amount | 100.00 |
| Unusual charge | amount, not on screen | 50.00 |
| Budget, balance out of date, summary, backup, to-do | none | |

- **Balances go out of date** after a number of days for each of eight kinds of account; 0 is never (`settings.go:887`).

## AI (`settings_section.go:397-958`, `ai_model.go`, `settings_agentmemory.go`, `cloud_extras.go:488`)

- **AI**: off, with an own key, or through the server (needs a connection).
- Own key: saved on every keystroke and remembered on this device from then on; another address (an own or local service; empty is OpenAI); model from a list that can be loaded again, or typed.
- What the assistant remembers: add, change, forget. A key for searching the web.
- Through the server: put a key on the server, take it away.
- The monthly limit on cost is on the Assistant page.

## Cloud (`cloudtab.go`, `cloud_*.go`)

**Setting up** in four steps: choose where (this site, an own server, CashFlux Cloud), sign in (password, Google, GitHub, a code from another device, an access code), protect the data with a passcode, first sync. A hosted site skips the first two. Nothing is sent before the last step. Without a passcode there is no sync.

| State of the engine | Shown |
| --- | --- |
| off | Sync is off |
| a step is open | Finish setting up sync |
| synced, nothing waiting | Synced |
| synced with changes waiting; syncing | Syncing |
| offline | Sync is paused |
| conflict | Sync needs attention, and the choice below |
| locked, needs-data-protection | … Set up or unlock your passcode |
| locked-different-passcode | … The server copy uses a different passcode |
| needs-rebind, rebind | … This household is not connected to the signed-in account; pick a household of the server |
| identity-unknown | … Sign in again |
| sample-data | … The sample household is never uploaded |
| error, or anything unknown | … Your changes are still safe on this device |

`cloud_model_test.go` checks that no unknown state reads as success (`TestCloudStatusNeverInventsSuccess`).

- **Conflict** (`cloud_conflict.go`): up to six differences, then merge both, use the copy of the server, replace the copy of the server, or decide later. Copies of both sides can be downloaded under Data.
- **Then**: sync now, account and sign out, change the password, devices (sign out another one, not this one), passkeys, an encrypted backup, the subscription (only CashFlux Cloud: monthly or yearly, Stripe or PayPal).
- **Danger**: turn sync off here, and delete the copy on the server. Both ask for the name of the household.

## Data (`settings_section.go:982-1161`)

| File | Holds | Taking it in |
| --- | --- | --- |
| `cashflux-backup.json`, "Back up everything" | all workspaces, look, preferences | replaces everything on the device. Compares numbers first. **Only in the search for commands** |
| `cashflux-backup.cfbak` | the same, encrypted; 12 characters or more, asked twice | the same. Only in that search and under Cloud |
| `cashflux.json` | this workspace with its files | replaces the workspace; up to 50 MB; asks |
| `cashflux.sqlite`; `cashflux-recovery.sqlite` when files are missing | the same | the same, up to 100 MB, read in full before it asks |
| `transactions.csv` | transactions, 30 columns | on Documents. Amounts come back exactly (`TestTransactionsCSVV2RoundTripsEveryField`) |
| a workspace | one workspace | adds it and opens it |
| `cashflux-emergency-pack.html` | accounts, balances, banks, notes, documents, for somebody who has to step in | |

Recorded by tests that exist: JSON and SQLite come back the same (`TestExportImportRoundTrip`, `TestSQLiteFileRoundTrip`); files of a newer version, damaged ones and other databases are refused and nothing changes (`TestImportRejectsNewerSchema`, `TestImportSQLiteFileRejects…`, `TestImportSQLiteRejectsBadFilesWithoutTouchingData`); files without a version are read. The AI key is in no file and is kept when one is taken in (`artifact_ops.go:196`, `:270`).

- **Last backup**, and a reminder: monthly (standard), weekly, off.
- **Checks of the data** with links to the records, and what could be tidied up (`datahealth_section.go`).
- **Safety copies**: the last five, taken before imports of CSV and documents, rules and bulk changes. Go back (asks), delete.
- **Copies from a sync conflict**: download.
- **Workspaces**: which opens at the start, order, colour, name, export, delete (not the last), import.
- **Danger**: load the sample household (at once), start the sample again (asks), erase everything (asks; signs out, then `erase-device.html` removes databases, files and caches and works across tabs; the copy on the server stays).

## Advanced (`settings_section.go:1166-1216`, `applock*.go`, `webauthnlock.go`)

- **App lock**: off. A passcode of 4 characters or more, not too simple; a hint that must not contain it; lock after so many minutes (0: only on reload); pause; greeting and quote on the lock screen; change; remove. The data on the device is then encrypted with it. A forgotten one means erasing the device. Passkeys open the lock in a page that is still open.
- **Saved sign-ins** of accounts are reached from Accounts, not from here (`credentialhost.go`). They need the lock, are encrypted, stay on this device and are in no backup and no sync. User name, password, address, notes. The password is never shown, only copied after the passcode. A notice calls it experimental. Removing the lock deletes them, after asking.
- **Language**: a choice only when there are two. Export and import `cashflux-languages.json`.
- **Log**: the last 25 entries, copy a report. **About**: version, build, look for updates, what's new.

## Own fields, `/fields` (`internal/screens/customfields.go`, `internal/customfields`)

For accounts, transactions, budgets, planned cover, goals and members. A label, a key (letters, digits, underscore; eight words are taken), a kind (text, number, date, yes or no, a choice), required or not. Numbers can be used in formulas. Add and delete; a field cannot be changed. Deleting asks and takes the values with it.

## States

- **Nothing to load**: all is in memory. Cloud says "Checking the connection…".
- **View-only member**: sees every control. Household settings are refused, often without a word (#652). Preferences, look and alerts can be changed by everyone.
- **A save that fails** is mostly only in the log. Encrypted data from earlier versions is moved to the present form when it is unlocked (`legacy_migration.go`).
- **Signed out**: only Cloud changes. Every export and erasing work without an account.

## Where it is kept

With the household: `Settings` (currency, rates, method, freshness, model, address of the AI), and in the table `settingskv` the preferences, look, alerts, language and reminder. On the device only: the AI key, the lock, passkeys, saved sign-ins, session, workspaces, safety copies.

## Links and keys

To here: rates from Accounts, Budgets, Net worth and an alert; `/settings/ai` from the assistant, imports and Transactions (`review_surface.go:390`, `txn_smartcat.go:256`, `import_controller.go:870`); the lock from saved sign-ins; Cloud from the menu and Admin. From here: `/members`, `/accounts`, `/transactions` and others from the checks. No keys of its own.

## Defects

- **#619, money**: another base currency keeps the old rates and amounts. £100 become €127.00 instead of €117.59. Limits of alerts, the flexible budget and sweeps change their value too.
- **#649, money**: a yen income of ¥300,000 reads 3000.00, and an alert limit typed as 3000 works from ¥300,000. An income that cannot be read is saved as 0.
- **#650, money**: a rate that cannot be read is removed; rates against another currency are accepted; a rate gets today's day instead of its own.
- **#651**: load sample, import and restore keep no safety copy; the comparison before a restore can count another workspace; after a failed restore nothing is saved any more.
- **#652**: refused changes look saved; an empty number switches a reminder off; links miss their place; changing the passcode loses minutes and hint.

## Confusing

- Two exports, two backups, a pack and safety copies stand side by side, and the only way back from a backup is somewhere else.
- The same thing is set in two places: accent, density and text size; method and income (also on Budgets); the default account (also on Accounts).
- "Workspace", "household", "snapshot" and "dataset" mean nearly the same.
- The app lock is needed for sync and for saved sign-ins, but is found under Advanced.
