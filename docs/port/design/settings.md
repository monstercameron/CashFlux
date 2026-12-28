# Settings
Baseline: [pages/settings.md](../pages/settings.md). Issues: #443 (page), #444 (phone). Shared parts: [KIT.md](../KIT.md), and `Topics` in section 9.

## 1. Question and kind
**Is CashFlux set up the way we want, and is our data safe?** The **settings** kind: an index beside sections. On an ordinary day somebody comes from another page to change one thing (a rate, an alert) and leaves. On a bad day a phone is lost or a figure looks wrong, and they need the backup, the sync or the rate, fast and without breaking anything. Rates and backups come up every month, the rest once a year. So the head has no main button, each section has one at most, and what replaces or erases data stands apart.

**Three rules.** A setting lives on the page it is about when it has one (section 6). Each change saves by itself, and one that is refused goes back and says why. Whatever replaces data keeps a copy first and can be taken back; only two things here cannot, and they ask for the name of the household.

## 2. The answer
From `Device.Sync` and `Page.Backup`; the page only chooses the message.

- **Synced:** Your data is synced. Your last backup is from **Dec 14**. **Only here:** Your data is only on this device. Your last backup is from **Dec 14**.
- **No backup:** Your data is synced, but there is **no backup** yet. / Your data is only on this device, and there is **no backup** yet.
- **Sample:** You are looking at the sample household. Nothing here is yours yet.

**Attention**, three at most, in this order:

| When | Sentence | Action |
|---|---|---|
| Sync needs a decision or a passcode, or failed | the title of its state, section 4 | Open sync: `?view=cloud` |
| `Page.Missing` | There is no exchange rate for CHF, so 2 accounts are not counted. | Add rate: `?view=currencies&open=CHF` |
| `Page.BackupDue`, amber | Your last backup is 41 days old. | Back up now: `?view=data&open=backup` |
| `Page.OldRates`, amber | 2 exchange rates are older than 30 days. | Check rates: `?view=currencies` |

## 3. Wireframes (Monday, Dec 21)
```
/settings                             ?view=currencies                      ?open=base, from the bottom           ?open=restore, a file chosen
┌──────────────────────────────────┐  ┌──────────────────────────────────┐  ┌──────────────────────────────────┐  ┌──────────────────────────────────┐
│ CashFlux                      🔔 │  │ ‹ Settings                       │  │ Change the main currency         │  │ Bring in a file                  │
│ Settings                         │  │ Currencies                       │  │ New main currency       [Euro ▾] │  │ cashflux-backup.cfbak, Dec 14    │
│ Your data is only on this device.│  │ For everyone in the household.   │  │ 1 EUR is worth        [1.08] USD │  │ It replaces Home and Business.   │
│ Your last backup is from Dec 14. │  │ Main currency   US dollar Change │  │ What changes                     │  │ Home                Now    After │
│ ▌There is no exchange rate for   │  │                                  │  │ 1 GBP      1.27 USD → 1.1759 EUR │  │ Transactions      4,112    3,980 │
│ ▌CHF, so 2 accounts are not      │  │ Exchange rates        [Add rate] │  │ 1 USD             – → 0.9259 EUR │  │   132 fewer. The newest is from  │
│ ▌counted.             [Add rate] │  │ CHF                      No rate │  │ Income        $4,000 → €3,703.70 │  │   Dec 13 instead of Dec 21.      │
│                                  │  │   2 accounts are not counted Add │  │ Alert: large transaction         │  │ Accounts              9        9 │
│ How we count                     │  │ EUR                     1.08 USD │  │                   $500 → €462.96 │  │ A copy of today is kept first,   │
│ Currencies  US dollar, 2 rates › │  │   From Dec 19                    │  │ Totals on every page are shown   │  │ so you can go back.              │
│ Calendar     Weeks from Sunday › │  │ GBP                     1.27 USD │  │ in euros. Accounts and           │  │                                  │
│ Own fields                   3 › │  │   From Nov 2, older than 30 days │  │ transactions stay as they are.   │  │         Cancel [Replace my data] │
│ For you                          │  │ Look up today's rates            │  │          Cancel [Change to euro] │  └──────────────────────────────────┘
│ Look             As the device › │  └──────────────────────────────────┘  └──────────────────────────────────┘
│ Alerts          9 of 10 are on › │
│ AI                         Off › │  WIDE, from 48 rem: /settings
│ Your data                        │  ┌────────┬────────────────────────┬────────────────────────────────────────────────────────────────────────┐
│ Backup and files        Dec 14 › │  │ rail   │ Settings   Your data is only on this device. Your last backup is from Dec 14.                   │
│ Sync                       Off › │  │        │▐Currencies             │ Currencies                                                             │
│ Lock and sign-ins  No passcode › │  │        │ Calendar               │ For everyone in the household.                                         │
│ Workspaces                   2 › │  │        │ Own fields             │ Main currency   US dollar                              Change          │
│ Start over or erase            › │  │        │ Look                   │ Exchange rates                                     [Add rate]          │
│                                  │  │        │ Alerts, AI, …          │ CHF   No rate   2 accounts are not counted           Add rate          │
│ Home  Transactions  Add  Budgets │  └────────┴────────────────────────┴────────────────────────────────────────────────────────────────────────┘
└──────────────────────────────────┘
```
From 48 rem index and section stand side by side (tracks 1:3, the section at most 48 rem wide), and `/settings` alone shows Currencies. Below 48 rem the list and the section are two screens.

## 4. Parts
`Page(area settings.API, on settings.Device) router.PageFunc`: `design.Page` with `Topics`. Lists are `design.Rows` `Plain`; single settings are `design.Setting` in `design.SettingList` and save through `design.Saved`.

| `view`, title, for whom | Parts | Data and commands |
|---|---|---|
| `currencies` Currencies, everyone | **Main currency**, Change → `?open=base`. **Exchange rates**: a row for each currency in use or with a rate, those without one first; `Reading` the rate, `Detail` its day, amber when old; the title opens it. Add rate → `?open=new`. Look up today's rates → `?open=lookup`, only when AI is on | `Page.Base`, `Rates` |
| `calendar` Calendar and dates, everyone | Week starts on: `kit.RadioGroup` Sunday, Monday, Saturday. A payday: `kit.DateField`, help "Budgets of two weeks count from it". Dates: `kit.Select`, each option as today's date. Add a translation, Save the texts | `Calendar`; `SetWeekStart`, `SetPayday`, `SetDateStyle`, `SetLanguage` |
| `fields` Own fields, everyone | `Rows` in groups by kind of record; `Detail` "Number, required"; Add field → `?open=new` | `Fields` |
| `appearance` Look, everyone | Light or dark: `kit.RadioGroup` As the device, Light, Dark, High contrast (only this device, the shell's `ModeToggle.Set`). **Language**: `kit.Select`, each in its own words. **Theme**: a gallery of six, each drawn in its light and its dark colours; the standard one is Ledger. **Colour of buttons and links**: as the theme, or one of six named ones. Text size: `kit.Select` 90 to 200%. Room between lines: `kit.Segmented` Normal, Less. Corners: `kit.Segmented` Square, Soft, Round. Typeface: `kit.Select` CashFlux, The device's, Serif. Movement: `kit.Switch`. More: Own colours → `?open=colours`; Pages in the menu → `?open=menu`, a `kit.Switch` for each page but Home, Settings and Help; Save this look, Use a saved look; Back to the standard look (Undo) | `Look`; `SetLook`, `SetHiddenPages` |
| `alerts` Alerts, everyone | A row for each kind: `Detail` its limit and whose it is, `Reading` On or Off, opens `?open=<kind>`. Missing exchange rate reads "Always on". Quiet hours: two `kit.DateField` `DateClock`, with Clear. Show alerts outside CashFlux (this device): `kit.Switch`. When balances get old → `?open=ages`, for each kind of account in use a `kit.Select` of Never, 7, 14, 30, 60, 90, 180, 365 days | `Alerts`; `SetQuietHours`, `SetAge`; `Device.AllowNotifications` |
| `ai` AI, this device | **OpenAI** (or the address of an own service), a `design.SettingList`: `kit.Switch` Answer questions and read files; `kit.Switch` Send through the CashFlux server (only for OpenAI; off means straight from this browser); Model, a `kit.Select` that works before there is a key. **Jev by TypeSafe**: `kit.Switch` Suggest categories, always through the server, because TypeSafe takes nothing from a web page. A switch without a key opens its form (`?open=keyStart`, `?open=jevStart`), which tests the key and turns the service on. **Keys on this device**: a row each ("Saved, ends in 4f2a", Change → `?open=key`, `?open=jevKey`, Remove), and the model of an own service that names none (`?open=ownModel`). **For everyone**: Most it may cost a month, Instructions, Facts to remember. **What is sent**: one sentence and a link to About | `Device.Service`; `SetAIMode`, `SetRelay`, `SetModel`, `SetKey`, `SetJev`, `SetJevKey`; `SetAILimit`, `SetAIText` |
| `data` Backup and files | **Backup**: "Last one from Dec 14, encrypted." Main button **Back up now** → `?open=backup`; Bring in a file → `?open=restore`; Reminder → `?view=alerts&open=backup`. **Copies on this device**, newest first, also those of a sync conflict: "Before importing 214 transactions", its moment, Go back, menu Save as a file, Delete. **For other programs**, each with Save: Transactions (CSV), This workspace (SQLite), This workspace (JSON), Emergency pack. **This app**: Check for updates, Save the log, Check the records → `?open=check`, "3 things to look at", `Checks` as `Rows` with links to the records | `Backup`, `Checks`; `Device.Files` |
| `cloud` Sync | Below the tables | `Device.Sync`, `Plan` |
| `vault` Lock and sign-ins, this device | **Lock**: off, one sentence and Set a passcode → `?open=lock`. On: Lock after (`kit.Select`: only when I close it, 1, 5, 15, 30, 60 minutes), Unlock with this device (`kit.Switch`, when it can), Change passcode, Hint, Turn off the lock. **Saved sign-ins**: a row for each account that has one, opens `?account=<id>` | `Device.Lock`, `Device.Vault` |
| `workspaces` Workspaces, this device | "Separate books, such as a business beside the home." A row each, the open one first, then by name: Open, menu Rename, Save as a file, Remove (keeps a copy). Add workspace → `?open=new`. Start with: `kit.Select` the last one, or one of them, from two on | `Device.Workspaces` |
| `erase` Start over or erase | **Start with the sample household**: "Replaces Home. A copy is kept." → `?open=sample`; while the sample is loaded, **Start with an empty household** (`setup.StartOwn`). **Erase this device**: the red button → `?open=erase` | `Files.Sample`, `Device.Erase` |

**Drawers**, one `design.Drawer`; forms are `design.Editor`:

| `open` | Contents |
|---|---|
| `new`, `EUR` in currencies | Currency (`PickInput`, only for `new`; the ones in use first). "1 EUR is worth" (`kit.TextField` `InputMode` decimal, suffix USD, read by `ReadRate`), "Rate of" (`DayInput`, today). Below, live: "1 USD is worth 0.9259 EUR. Your accounts in EUR hold €1,200, that is $1,296." `SetRates`, `RemoveRate` (Undo) |
| `base` | Currency, and its rate when there is none: required, so that no other rate is lost. `PreviewBase` as `widgets.Descriptions`. `SetBase` with what was shown; Undo |
| `lookup` | Says what is sent (currency codes, nothing else) and asks after a tap. A row each: "1 EUR = 1.09 USD", `Detail` "Now 1.08. From Dec 20.", ticked with `Tick`; one more than a tenth away from the present rate is not ticked and says so. Save rates: `SetRates`, one commit |
| `new`, `<id>` in fields | For (kind of record), Name, Kind, Choices (one a line), Required. Name in formulas is made from the name and can be changed until a formula uses it. Kind and For are fixed once saved. `AddField`, `EditField`, `RemoveField` (Undo brings the values back) |
| `colours` | `kit.Segmented` Light, Dark. For it page, panel, text, quiet text, buttons and links, money in, wrong (`kit.ColorField` `Editable`), each with its contrast: "7.9, easy to read" or "3.1, too faint", and Make it readable. The page behind shows it. Save is refused while a text is below 4.5 or a button below 3 |
| an alert's kind | On; the limit (`AmountInput` in the main currency, above zero, or `NumberInput` days); Weekly or Monthly for the summary and the backup; Whose (two members or more); **What it finds today**: `Rows` of `Notifications.Preview` |
| `key` | Service (`ChoiceInput`: OpenAI, An own address), address (https, or this device), key (`KindPassword`, `Revealable`). Test it and Save: "OpenAI does not accept this key". A new address needs the key again |
| `backup` | "All 2 workspaces with their files." Switch **Protect it with a passphrase**, on: two fields (`KindPassword`), 12 characters or more. Without it, in amber: "Anybody who has the file can read it." Missing files are named. Save backup |
| `restore` | `widgets.FileDrop` for every file CashFlux writes. An encrypted one asks for its passphrase. Then what it is, what it replaces or adds, and the numbers, losses in red with the words. A workspace file is added beside the others; a CSV leads to `/documents`. Replace my data, or Add workspace. Afterwards the message has **Go back** |
| `account=<id>` | "Sign-in for Everyday Checking". Notice: "Saved sign-ins have not been checked by outside experts yet." User name, password (empty; "Saved. Type to replace it."), Address, Note. Copy password asks for the passcode. Without a lock: one sentence and Set a passcode |
| `lock`, `passcode`, `unlock` | Set: passcode twice, hint. Change and turn off ask for the present passcode first; minutes and hint stay. Turning off names what goes with it: "4 saved sign-ins are deleted and sync stops." |
| `erase` | `ConfirmName`: "This removes 2 workspaces, 9 accounts and 4,112 transactions from this device. The copy on the server stays." Save a backup first (closes, opens `backup`). Then `erase-device.html` |

**Sync** has one state at a time: a title, a sentence, one button. The area works it out from what the engine says; an unknown one is "failed", never "synced".

| State | Title; sentence (button) |
|---|---|
| Off; set-up open; sample | Sync is off. Your changes stay on this device. (Set up sync → `?open=connect`) / Finish setting up sync. (Continue) / The sample household is never sent. |
| Synced; syncing; offline | Everything is synced. Last time 4 minutes ago. (Sync now, ghost) / Syncing 12 changes. / Waiting for a connection. You can go on working. |
| Conflict; locked; other passcode | This device and the server have different changes. (Choose → `?open=conflict`) / Enter your passcode to go on. (Unlock) / The server uses another passcode. (Unlock) |
| Other household; signed out; failed | This household belongs to another account. (Choose household) / Sign in again. (Sign in) / Sync did not work. Your changes are safe on this device. {reason} (Try again) |

Below it, once connected: Account (name, server, Change password, Sign out), Devices (`Rows`; "This device", others Sign out), Subscription (`Plan`, link to `/plans`, only CashFlux Cloud), Turn off sync (both copies stay), Delete the copy on the server (`ConfirmName`). `connect` is one step at a time, "Step 2 of 4: Sign in", with Back: where (this site, an own server; https or this device only), sign in, protect with a passcode (skipped when there is one), check and start: "Home, 9 accounts and 4,112 transactions will be sent, encrypted, to sync.example.org." Nothing is sent before Start sync. `conflict`: up to six differences, "Groceries: $400 here, $450 on the server", then **Combine both** (main), Keep the server's, Keep this device's, Later. Each keeps both copies first.

## 5. States
- **Loading**: the index at once, a section three lines. **Failed**: `design.Load` for each section; the others go on working.
- **Refused or not saved**: the control goes back to what is saved and a message says why; busy while saving. No "saved" for a switch: it stays where it was put. Undo for all but the lock and sync.
- **View-only member**: words instead of controls where a section is for everyone; what belongs to this device stays. The kernel refuses too: replacing data, rates, main currency and all settings for everyone.
- **Conflict**: a single setting is written on top of the newest record; forms use `EditorOpts.Reload`. **Partial**: without a server, Sync and Through our server say so. Everything else works offline and without an account.

## 6. What moved, merged or went away
| Today | Now |
|---|---|
| People; default account; budget method, monthly income | `/household`; Accounts; Budgets (they own them already) |
| Return on idle cash; options of a dashboard tile | Studio, beside the one figure that uses it; Home |
| Version, changelog, privacy; reporting a problem | About; Help. Updates and the log stay here, under "This app" |
| Eight tabs with hero cards, saved counts and chips | Eleven sections in three groups. The cards repeated the controls below them |
| Fetch live rates | Look up today's rates; keeps the day of the rate |
| Accent, density and text size twice; Midnight, Paper, Forest | Once. Six themes take the place of the sets. Each keeps the colours for money, warnings and errors apart, and passes the contrast rules light and dark; a saved look is carried over |
| Motion in three levels; corner radius 0 to 48; icon thickness; uploaded fonts | On or off; three shapes; one thickness; three typefaces. Any radius or font can break the layout; an uploaded one falls back to CashFlux |
| Banner; greeting and quote on the lock screen | Dropped, as on Home: decoration, and the quote needs an AI key |
| Background music | Dropped: the new shell has no player. **Needs the coordinator's word** |
| Suggest a category after so many corrections; workspace colour and order; pausing the lock | Dropped: three for everybody; few enough to sort by name; the minutes do the same |
| Four imports and restores; two backups and a recovery export; load and reset sample | Bring in a file; one backup, encrypted unless switched off; one, with a copy first. The recovery export goes: every file says what is missing and saves the rest |

## 7. Addresses and keys
`/settings`, `?view=` and `?open=` as above, `?account=<id>`. Choosing a section adds to the history: on a phone Back returns to the list, with the focus on that row. Opening one puts the focus on its heading. `Esc` closes a drawer; `/` and `n` do nothing.

| Old | New |
|---|---|
| `/settings/household`, any unknown tab or `view` | `/settings` |
| `/settings/prefs`; `/settings/advanced`; `/fields`; `/settings/appearance`, `/appearance` | `?view=calendar`; `vault`; `fields`; `appearance` |
| `/settings/cloud`, `/sync`; `/settings/alerts`; `/settings/ai`; `/settings/data` | `?view=cloud`; `alerts`; `ai`; `data` |

## 8. Copy
Keys start with `web.settings.`. The words of sections 2 to 4 are the text; a key that is not here is `<view>.<open or part>` with `.title`, `.text`, `.save` or `.done`.

| Part | Messages |
|---|---|
| page, answer | `title` Settings<br>`group.count` How we count<br>`group.you` For you<br>`group.data` Your data<br>`for.all` For everyone in the household.<br>`for.device` Only on this device.<br>`answer.synced` Your data is synced. Your last backup is from {day}.<br>`answer.local` Your data is only on this device. Your last backup is from {day}.<br>`answer.synced.none` Your data is synced, but there is {none} yet.<br>`answer.local.none` Your data is only on this device, and there is {none} yet.<br>`answer.none` no backup<br>`answer.sample` You are looking at the sample household. Nothing here is yours yet. |
| attention | `alert.rate` One: There is no exchange rate for {currency}, so {count} account is not counted. Other: … {count} accounts are not counted.<br>`alert.backup` One: Your last backup is {count} day old. Other: … {count} days old.<br>`alert.rates` One: {count} exchange rate is older than 30 days. Other: {count} exchange rates are older than 30 days. |
| currencies | `rate.add` Add rate<br>`rate.none` No rate<br>`rate.worth` 1 {code} is worth<br>`rate.in` In {base}, such as {worth} (what fits the two, from `currency.About`: 150 for a dollar in yen); `.new` In {base}. For example, 1 {code} is worth about {worth}. (the currency is still to be picked); `.plain` In {base} (no example is known)<br>`rate.inverse` 1 {base} is worth {rate} {code}.<br>`rate.effect` Your accounts in {code} hold {amount}, that is {total}.<br>`rate.day` Rate of<br>`rate.old` From {day}, older than 30 days<br>`rate.saved` Rate saved<br>`rate.removed` Rate deleted. Amounts in {code} are not counted now.<br>`base.title` Change the main currency<br>`base.note` Totals on every page are shown in {currency}. Accounts and transactions stay as they are.<br>`base.save` Change to {currency}<br>`base.saved` The main currency is now {currency}<br>`lookup.far` Far from the present rate. Check it first. |
| fields, look, alerts | `field.saved` Field saved<br>`field.removed` One: Field deleted, with its value in {count} record. Other: Field deleted, with its values in {count} records.<br>`look.easy` {ratio}, easy to read<br>`look.faint` {ratio}, too faint<br>`look.fix` Make it readable<br>`look.refused` Some text would be hard to read. Fix the marked colours first.<br>`on` On<br>`off` Off<br>`always` Always on<br>`from` From {amount}<br>`below` Below {amount}<br>`before` One: {count} day before. Other: {count} days before.<br>`today` What it finds today<br>`today.none` Nothing today |
| files | `backup.now` Back up now<br>`backup.open` Anybody who has the file can read it.<br>`backup.saved` Backup saved. Keep the passphrase somewhere else than the file.<br>`backup.missing` One: {count} file is not on this device and is left out: {names} Other: {count} files are not on this device and are left out: {names}<br>`restore.title` Bring in a file<br>`restore.replaces` It replaces {names}.<br>`restore.adds` It is added beside your other workspaces.<br>`restore.fewer` One: {count} fewer. Other: {count} fewer.<br>`restore.newest` The newest is from {after} instead of {now}.<br>`restore.copy` A copy of today is kept first, so you can go back.<br>`restore.save` Replace my data<br>`restore.saved` Your data is as it was on {day}<br>`restore.back` Go back<br>`restore.passphrase` The passphrase is wrong, or the file is damaged. Nothing was changed.<br>`restore.unknown` This is not a file from CashFlux. Nothing was changed.<br>`restore.newer` This file is from a newer version of CashFlux. Update first.<br>`restore.nocopy` There is no room for a copy, so nothing was replaced. |
| lock, erase | `lock.set` Set a passcode<br>`lock.text` Your data on this device is encrypted with it. Nobody can recover it for you, so keep it somewhere safe.<br>`lock.goes` One: {count} saved sign-in is deleted. Other: {count} saved sign-ins are deleted.<br>`lock.sync` Sync stops.<br>`erase.title` Erase this device<br>`erase.name` Type {name} to go on<br>`erase.do` Erase this device<br>`erase.server` The copy on the server stays.<br>`sample.do` Start with the sample household |

## 9. Missing
**9a. The index beside sections.** Settings and Help need it. About, Household, Plans, Admin and Setup were designed without one and do not wait for it.
```go
// Topics makes a page of the settings kind; PageOpts.Topics *TopicsOpts takes the place of Body. The open topic is ?view=<id>.
// From 48 rem the index stands beside the topic, and no view is the first topic. Below it, no view is the index, so its links name
// the first topic too; a view is that topic alone: a link back, its title as the h1, no answer. An unknown view is as none.
type TopicsOpts struct { Label kit.Text; Groups []TopicGroup; Instead rx.Getter[bool]; Other func(context.Context) h.Node }
// While Instead is true, Other takes the place of the topic and the index marks none: the search in Help.
type TopicGroup struct { Title kit.Text; Topics []Topic } // a group without a title is fine
type Topic struct {
	ID       string
	Title, For kit.Text                   // For: whom it is for, one quiet line under the heading
	Summary  rx.Getter[string]            // what is set, in the index of a phone; nil shows none
	Tone     rx.Getter[Tone]              // marks a topic that needs a look, with a word for screen readers
	Unlisted rx.Getter[bool]              // true: not in the index, its address still works. nil: listed
	Body     func(context.Context) h.Node // built when it is opened
}
// Setting is one line: name and help at the left, at the right the control, or a reading with a link; on a phone below it.
type Setting struct { ID string; Label, Help kit.Text; Reading rx.Getter[string]; Action *widgets.Action; Control func(context.Context) h.Node; When rx.Getter[bool] }
func SettingList(ctx context.Context, title kit.Text, settings ...Setting) h.Node
// Saved ties a control to one saved value: it follows the value, saves a change at once, goes back and says why when that fails.
type SavedOpts[T comparable] struct { Value rx.Getter[T]; Save func(context.Context, T) (kernel.Receipt, error); Done kit.Text }
func NewSaved[T comparable](ctx context.Context, o SavedOpts[T]) *Saved[T] // Signal() *rx.Signal[T]; Change(T); Busy, ReadOnly rx.Getter[bool]
// ConfirmName is the dialog for what cannot be taken back: the button works once the name is typed.
func ConfirmName(ctx context.Context, o ConfirmNameOpts) h.Node // {Open *rx.Signal[bool]; Title, Text, Button kit.Text; Name rx.Getter[string]; Other *widgets.Action; Do func()}
```
The index is a `nav` of links with `aria-current="page"` and stays in sight while the topic scrolls. Choosing puts the focus on the topic's title.
**9b. Kernel, `internal/kernel/settings`** (#441), most needed first. Every query also returns an `error`, every command `(kernel.Receipt, error)`; `Plan` is in the design of Plans.
```go
Page(ctx) Page // CanEdit, Sample bool; Household, Base string; Rates []Rate; Missing []Unrated; OldRates int; Calendar; Look; Alerts []Alert; Quiet; Ages []Age; Fields []Field; AI; Backup time.Time; BackupDue bool
ReadRate(typed string) (money.Rate, error) // "1.08" and "1,08"; never 0 for what it cannot read
SetRates(ctx, rates ...RateChange); RemoveRate(ctx, code string, stamp kernel.Stamp) // RateChange{Code string; Rate money.Rate; Day time.Time; Stamp kernel.Stamp}
PreviewRate(ctx, change RateChange) RateEffect           // Inverse money.Rate; Held, Counts kernel.Total
PreviewBase(ctx, to string, rate *money.Rate) BaseChange // Rates []RateMove; Amounts []AmountMove; Stamp; refuses without a rate
SetBase(ctx, change BaseChange)                          // rates, income, limits, flexible budget, sweep and round-up amounts in one commit (#619)
ReadLookup(ctx, reply string) []Proposal                 // refuses an answer for another base; Far: more than a tenth away
SetWeekStart; SetPayday; SetDateStyle; SetLanguage; SetHiddenPages(ctx, []string); SetLook(ctx, Look); CheckLook(Look) []Contrast; Readable(l Look, field string) string
SetAlert(ctx, Alert) // Kind; On, Fixed bool; Limit *money.Money; Days int; Every Cadence; MemberID string
SetQuietHours; SetAge(ctx, kind domain.AccountType, days int) // 0 is refused; Never is its own value
AddField; EditField; RemoveField(ctx, …) // removes the values in the same commit
SetAILimit(ctx, *money.Money); SetAIText(ctx, instructions string, facts []string); Checks(ctx) []Finding // after #539
```
- **A rate that is worked out** (127/108) has no end as a decimal. `Settings.FXRates` holds `float64`; it has to hold the fraction, or going to euros and back does not give 1.08 again. "Back restores every rate" is for Lean, "no commit in between" for TLA+. `SetBase` converts amounts once, half away from zero. Accounts, transactions, budgets and goals are never touched. Limits need standard values for currencies without cents (#649).
**9c. `settings.Device`**, an interface of the area for what is outside the household's records; `apphost` implements it, `cmd/cashflux-web` pretends. `Sync` is best written by whoever moves the engine.
```go
type Files interface {
	Backup(ctx, passphrase string) (File, error)  // all workspaces; File{Name, Type string; Data []byte; Left []string}
	Export(ctx, kind FileKind) (File, error); Handed(ctx, file File) error // CSV, SQLite, JSON, EmergencyPack, Log; Handed: the browser took it, only now it counts as the last backup
	Read(ctx, name string, data []byte, passphrase string) (Incoming, error) // Kind, Made, Replaces or Adds, []Compare by the workspace ids in the file
	Replace(ctx, in Incoming) (Copy, error)       // keeps copies, then writes everything or nothing, and saving always goes on
	Sample(ctx) (Copy, error); Copies(ctx) ([]Copy, error); GoBack(ctx, id string) (Copy, error); RemoveCopy(ctx, id string) error
}
// Sync{Status, Changed(func()), …}; Lock{Status, Set, Change, TurnOff, SetMinutes, AddPasskey}; Vault{List, Get without the password, Save, Remove, CopyPassword}
// Workspaces{List, Open, Add, Rename, Remove, StartWith}; LookUpRates(ctx, base string, codes []string) (string, error), through the one door the Assistant asks for
```
**9d. The coordinator**: `Replace` in one step for several workspaces; the shell reads `Look` through `ds.Bind`, hides pages and shows the lock screen; `moved` gets the table of section 7 (`/sync` and the eight tabs are missing today); `notify`'s missing rate leads to `?view=currencies`; `Bytes` and `Moment`, as Admin asks.
**9e. Other pages**: Files links to `?view=backup`, which is `?view=data`; Help's `erase` should link to `?view=erase`; Budgets to `?view=calendar`; Studio takes the return on idle cash. **Werks**: [#222](https://github.com/monstercameron/GoWebFrameWerks/issues/222), a passkey cannot unlock encrypted data; until then "Unlock with this device" uses the code of today in `apphost`. Widgets: nothing.
