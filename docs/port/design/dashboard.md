# Home (dashboard)

Baseline: [pages/dashboard.md](../pages/dashboard.md). Issues: #299 (page), #300 (phone). The board described here is also the board of custom pages (#499).

## 1. Question and kind
**Can I spend, and does anything need me?** A **board**. On an ordinary day the first sentence is enough and the person leaves. On a bad day the next lines say what is wrong and offer the button that fixes it. The tiles are for curiosity.

Home is about today. It has no period control: the old page mixed figures of the chosen period with figures of today, and nobody could tell which was which. Tiles about a month name the month. Past months are in Reports. Every week: read the answer, settle what needs attention, tick a to-do, add a transaction. Once a year: arrange tiles, which is in "More".

## 2. The answer
`Page.Spendable.State` (new, section 9) picks the sentence; the page compares nothing.

| `State` | Sentence |
|---|---|
| `Fine` | You can spend **$1,412** until Dec 31. |
| `Spent` | Everything you have is spoken for until Dec 31. |
| `GoalsShort`: bills are covered, goals are not | Your bills are covered until Dec 31, but your goals ask for **$186** more than you have. (amber) |
| `Short` | You are **$186** short until Dec 31. Bills come to $1,606 and you have $1,420. (red) |
| `Unknown`: no account with money to spend | Add a checking, savings or cash account to see what you can spend. |
| then, if a cash balance is old, or a rate is missing | Joint checking was last confirmed on Nov 17, so this may be off. / That leaves out amounts in CHF, which have no exchange rate. |
| no accounts and no transactions | No answer. The empty view (section 5). |

With a member chosen, "You can spend" becomes "Sam can spend" (own keys, section 8). Under the answer a quiet link, **How this adds up**, opens a drawer: in your accounts $2,380, 6 bills still to come −$620, set aside for goals −$348, left to spend $1,412.

**Attention** has only what must be decided now, at most three, worst first: an overdrawn account (red, "Move money" → `/accounts?open=transfer&to=<id>`); an account that will be short today or within the days in which a bill is worth a look (red, as on Bills and Accounts, "Move money"); a card over its limit (red, "Pay" → the same form); a budget that is over (red, "Move money" → `/budgets?cover=<id>`); a bill that is late (red) or due by tomorrow (amber, both "Record payment" → `/recurring?pay=<bill id>`); a late to-do (red, "Mark as done", a command with Undo). The texts are in section 8, "needs".

Everything else that deserves a look sits behind one link, **3 more things to look at**: bills due soon ("Record payment"), budgets nearly used up ("Open" → `/budgets?open=<id>`), old balances ("Update balances" → `/accounts?open=confirm`, and "Not now"), important to-dos ("Mark as done"), a missing exchange rate ("Add rate" → `/settings?view=currencies`), and unfinished work: a statement ("Continue" → `/accounts?match=<id>`), an import ("Continue" → `/documents`), transactions to review ("Review" → `/transactions?review=waiting`), budgets that give out too much ("Open budgets" → `/budgets`).

## 3. Wireframes
```
360 px                                1280 px
┌────────────────────────────────┐    ┌ rail ───┬──────────────────────────────────────────────────────────────────────┐
│ CashFlux                    🔔 │    │ Home    │ Home                        [Everyone ▾] [More ▾] [Add transaction]  │
│ Home       [Everyone ▾] More ▾ │    │ Trans…  │ You can spend $1,412 until Dec 31.                                   │
│ You can spend $1,412           │    │ Accounts│ ▌Groceries is $38 over, with 10 days left.             [Move money]  │
│ until Dec 31.                  │    │ …       │ ▌Electricity of $96 is due tomorrow.               [Record payment]  │
│ ▌Groceries is $38 over, with   │    │         │ How this adds up     3 more things to look at                        │
│ ▌10 days left.    [Move money] │    │         │ ┌ Since Tuesday ─────────────────────────────────────── Got it ┐     │
│ ▌Electricity of $96 is due     │    │         │ │ Your net worth is up $640.                                   │     │
│ ▌tomorrow.    [Record payment] │    │         │ └──────────────────────────────────────────────────────────────┘     │
│ How this adds up               │    │         │ ┌ Coming up ──────── All bills ┐ ┌ Budgets ────────── All budgets ┐  │
│ 3 more things to look at       │    │         │ │ 6 bills, $620 in all,        │ │ Groceries is $38 over. The     │  │
│ ┌ Since Tuesday ───── Got it ┐ │    │         │ │ until Dec 31.                │ │ other 11 are on track.         │  │
│ │ Your net worth is up $640. │ │    │         │ │ Electricity          $96.00  │ │ Groceries  ▓▓▓▓▓▓▓ $438 of $400│  │
│ │ Money came in     +$2,100  │ │    │         │ │ tomorrow                     │ │ Dining out ▓▓▓▓▓░░ $171 of $200│  │
│ └────────────────────────────┘ │    │         │ └──────────────────────────────┘ └────────────────────────────────┘  │
│ ┌ Coming up ────── All bills ┐ │    │         │ ┌ December so far ──── Reports ┐ ┌ Recent transactions ───────────┐  │
│ │ 6 bills, $620 in all, …    │ │    │         │ │ You have spent $2,140, $180  │ │ Trader Joe's           −$64.20 │  │
│ Budgets, December so far, …    │    │         │ │ less than by this day in …   │ │ Groceries, today               │  │
│ Home Transactions Add Budgets  │    │         │   To-do                            Net worth                         │
└────────────────────────────────┘    └─────────┴──────────────────────────────────────────────────────────────────────┘
Drawer "Tiles" (from the bottom on a phone, from the right on a wide window). ↑ and ↓ are always visible;
│ On this page:      Coming up  ↑ ↓ ⋯      ⋯ holds "Width on a large screen" (Half, Full), "Options" if there
│                    Budgets    ↑ ↓ ⋯      are any, and "Take off". Every press saves at once and offers Undo.
│ Not on this page:  Accounts   [Add]      At the end: [Use a ready-made set ▾]  [Build a tile]
```

## 4. Parts
The shared parts are described in [KIT.md](../KIT.md). Lists in tiles and drawers are `design.Rows` with `Plain`.
### The board, for every page of this kind
- **A tile is a `widgets.Panel`** (`HeadingLevel: 2`, the outlined variant) with five things in this order: the title; one link at the top right, named after the page behind it ("All bills"); one sentence that says what the tile means, with the figure in bold; the evidence (3, 5 or 10 rows, *or* one chart, *or* three facts); never a second panel, a scrolling area, a menu or a grip. Titles are fixed words, so Help and people talk about the same tile.
- **Three widths.** `Small` for one figure (Studio and pinned views only), `Half` for a list, `Full` for a wide chart. No heights: a tile is as tall as its content, and tiles in one row are stretched to the same height.
- **One order everywhere.** The place in the list is the place in the markup, on the phone, on the wide board and in the tab order. Nothing is packed into gaps and nothing has its own phone order. If tiles leave room at the end of a row, the last tile of that row fills it, so a board never has holes.
- **Columns.** Below 56.25 rem: one, for every width; a `Small` tile puts its figure beside its title. From 56.25 rem: two, `Small` and `Half` take one, `Full` both. When the board itself is at least 60 rem wide (container query), `Small` takes half a column. At 200% zoom this falls back to one column by itself.
- **Arranging is a list, not a mode.** One drawer moves, sizes, hides and adds tiles with ordinary buttons, so it is the same on a phone, with a keyboard, with a switch or with a mouse. The board changes behind it. No drag on the board and no handles; dragging in the list comes when Widgets#201 is solved.
- **Each tile fails alone** (Panel, "This tile could not be worked out", "Try again") and has its own empty view: one line and the button that adds the missing thing. A board without tiles shows an `EmptyState` with "Add tiles".

### This page
`Page(area dashboard.API, do Commands) router.PageFunc`; `Commands` is in section 9. Data: `design.ReadBy` on the member, `area.Page(ctx, dashboard.View{MemberID: member})`. On mount call `area.Visit` once, then read `area.WhatChanged`.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Whose money | `design.MemberFilter` in `Scope`, only with two members or more | `Page.Members` | `?member=<id>`; every figure then counts that member's and the shared records |
| Head | `design.Page`, title "Home", `ViewOnly`; `Main` "Add transaction" → `/transactions?open=new`; `MainWhen`: may edit, not empty, and not below 48 rem, where the bottom bar has it; `More` "Arrange tiles" | `Page.CanEdit`, `Page.Empty` | `?open=tiles` |
| Answer, attention | `design.Opening` with `Links` | `Page.Spendable`, `Page.Needs` | section 2; `do.CompleteTask`, `DismissUnconfirmed` |
| Drawer "How this adds up" | `design.Drawer`, `widgets.Descriptions` `Inline`, four lines, the last in bold; button "All bills" | `Spendable.Cash`, `.Bills`, `.BillCount`, `.Goals`, `.Left` | `?open=sum` |
| Drawer "Worth a look" | two groups of `design.Rows`: "Money" and "Around the house" (`Need.Household`), with everything from `Needs`, the first three included. Below, `kit.Disclosure` "What shows up here" with five `kit.Switch` (bills, budgets, old balances, to-dos, unfinished work) and `kit.Segmented` "Bills due within" 3 days, 1 week, 2 weeks | `Page.Needs`, `Arrangement.Settings["attention"]` | `?open=look`; `Configure("attention", …)` |
| Getting started | `widgets.Panel` above the board with `design.Rows`: four steps, a done one has `Reading` "Done", the others `Href`; header action "Hide" | `Page.Setup`, while not `Done()` and not `Dismissed` | `DismissSetup`, with Undo |
| Board | `design.Board` | `Arrangement.Tiles` without `Hidden` | |
| Drawer "Tiles" | `design.Arranger`; `?edit=<tile id>` shows a tile's options with "Back" | `Arrangement` | `Move(id, a.Place(<id of the neighbour>))`, `Resize(id, 1, 2 or 4, 1)`, `SetHidden`, `RemoveTile` for own tiles, `Focus`, `Configure` |

Standard tiles, in the standard order. Every list has the option "Rows": 3, 5 (standard) or 10.

| Tile | Sentence | Evidence | Link | Data |
|---|---|---|---|---|
| **Since Tuesday** `changes`, full; only there when something changed since the last visit | Your net worth is up **$640**. | `design.Rows`, up to 3: what, why, amount; the title leads to the account or the transactions; `Note` names up to three transactions | "Got it" (button, `CaughtUp`, Undo) | `WhatChanged` |
| **Coming up** `bills`, half | 6 bills, **$620** in all, until Dec 31. | `design.Rows`: name → `/recurring?open=<id>`, day, amount | All bills | `Tiles.Bills` |
| **Budgets** `budgets`, half; option: only near or over | Groceries is **$38 over**. The other 11 are on track. (Other cases in section 8.) | `design.Rows` with `Meter` and `Reading`, worst first, `Marker` from `Pace`; name → `/budgets?open=<id>` | All budgets | `Tiles.Budgets` |
| **December so far** `month`, half | You have spent **$2,140**, **$180 less** than by this day in November. | `widgets.Descriptions` `Inline`: came in, went out (both links to those transactions), kept "$2,060, 49%"; then "Dining out changed the most: $96 more than in November." | Reports | `Tiles.Month` |
| **Recent transactions** `recent`, half | none, the list says it | `design.Rows` `Signed`: payee → `/transactions?open=<id>`, category and day, amount | All transactions | `Tiles.Recent` |
| **To-do** `todo`, half | 1 late, 4 open. | `design.Rows` with `Tick`: title → `/todo?open=<id>`, day; ticking runs `do.CompleteTask` | All to-dos | `Tiles.Tasks` |
| **Net worth** `worth`, half; option: 6 months, 1 year, 5 years | Your net worth is **$182,400**, $640 more than on Dec 1. | `design.Trend`, `Past` only, title "Net worth over 6 months"; `Descriptions`: you own $246,000, you owe $63,600 | Net worth | `Tiles.Worth` |

Tiles one can add:

| Tile | Sentence | Evidence | Link |
|---|---|---|---|
| **Accounts** `accounts`, half; option: count only cleared transactions | none | `Rows`: name → `/accounts?open=<id>`, balance; a debt is negative, in ink | All accounts |
| **Where it went** `breakdown`, half | Housing took **42%** of what you spent in December. | `charts.ShareBar`, five categories and "Other", `Value` is `Slice.Percent`; `OnPick` → its transactions | Reports |
| **Goals** `goals`, half | 4 of 5 goals are on track. | `Rows` with `Meter`: name → `/goals?open=<id>`, "$3,200 of $5,000 by Jun 2027" | All goals |
| **Money in and out** `cashflow`, half | You kept **$2,060** in December. / You spent **$310** more than came in in December. | `charts.Bar`, last four months, series In and Out, `DataToggle` | Reports |
| **Cash ahead** `forecast`, half | You will have about **$4,900** in 30 days. | `Descriptions`: today, in 30, 60 and 90 days | Planning |
| **Money health** `health`, half | Your money health is **78** out of 100. | `Rows`, the three factors that cost the most | Health |
| **Worth checking** `findings`, half | 2 things look unusual. | `Rows` of findings: possible duplicates, unusual amounts, missing payments | Assistant |
| **Pinned views**, any width (`Page.Own` with `Pinned`; ids are `us:…`) | You spent **$412** in 9 transactions. The words follow `Answer.Case` | the days it is about; what the sum leaves out. From `do.Views.SavedAnswers`, read apart from the page. A view that is gone says so and offers "Delete tile" (`UnpinView`) | These transactions → `/transactions?saved=<view id>` |
| **Tiles from Studio**, the widths in `Page.Own` | theirs | theirs, inside the same frame, from `do.CustomTile` with the chosen member. When `OwnFailed` is set, each says that it could not be worked out | "Change in Studio" in the drawer "Tiles" |

Ready-made sets, in a `widgets.Menu`; picking one replaces the tiles at once, says so and offers Undo: **Standard** (the seven above), **Payday** (bills, budgets, goals, accounts, forecast), **Month end** (month, breakdown, budgets, cashflow, worth), **Paying off debt** (bills, accounts, month, forecast, worth), **Goals** (goals, forecast, todo, worth).

## 5. States
- **Loading:** head at once; after 150 ms two skeleton lines for the answer and one skeleton of four lines per tile, in the saved order and widths (`Arrangement` is read separately and is quick). Reloading keeps what is on screen. **Failed:** the page's `design.Load` alert under the head; the shell still works. One tile: `Tiles.Failed[id]`.
- **Empty** (`Page.Empty`): no answer, no board, no filter. `widgets.EmptyState` "See what you can spend" with the primary "Add your first account" (`/accounts?open=new`) and "Look around with sample data" (`do.LoadSample`), then Getting started. A read-only member sees the text without buttons.
- **Partial:** answer as in section 2; a tile whose total lacks a currency shows `design.Total`'s note; Net worth adds "Swiss savings is left out, because it has no exchange rate." Budgets that cannot be worked out: "Travel cannot be worked out without an exchange rate for CHF."
- **Read-only:** one line in the head. No main button, no "Record payment", "Move money" or `Tick` (to-dos become plain rows). The filter, arranging, "Got it", "Hide" and the switches stay, because they are personal (`EditOwn`).
- **Conflict:** none. Arranging has no form to lose; the newest order wins, and Undo refuses if somebody changed it since. An unknown `?edit=` shows `design.Gone`.

## 6. What moved, merged or went away
| Baseline | Now |
|---|---|
| Period control | Gone from Home (section 1), so #300 has no control to keep reachable. Custom pages may have one in the head |
| Viewing as | Member: "Whose money" in the head; bills, budgets, goals and to-dos now follow it too. Institution, account type, single accounts: filters on Accounts and Reports, because on Home they made the answer meaningless |
| Greeting, date, banner, quote of the day | Dropped: the page opens with an answer. The quote needed an AI key |
| Net worth header, tiles Net worth, Assets, Debts, Net worth trend | One tile, Net worth, which opens the Net worth page. Range, more than 5 years, accounts left out on purpose, time labels: that page |
| Income, Spending, Savings rate, monthly recap, top highlight | One tile, "December so far". Top category: Where it went. Largest expense, typical month, days without spending: Reports. The savings target of 20% goes: only this tile knew it |
| Budget strip; Safe to spend; Needs attention tile | Budgets tile; the answer; Attention and "Worth a look". "How many" and "only critical" go: three are shown, the rest is one press away. The spending jump is in "December so far" |
| Balances to confirm tile | A line in "Worth a look" with "Update balances" and "Not now" (`DismissUnconfirmed`). "Remind me" goes: the line stays until it is done. How many are recent: Accounts |
| What changed; While you were away; Continue where you left off | Tile "Since Tuesday"; the number on the bell (asked of the shell); "Worth a look": statement, import, review, budgets that give out too much |
| Getting started | Stays, above the tiles. "Take the tour" is the link "How CashFlux works" |
| Goals at a glance, Goals; Smart digest, Anomaly hub; Spotlight | One tile, a list instead of one featured goal; one tile, "Worth checking"; the sample is in Studio only |
| Formula, format, own title, content and accent of standard tiles | Dropped: standard tiles mean the same for everyone, and violet, green and red have a meaning. A changed formula lives on as a Studio tile |
| To-do order, "show done"; "cap, scroll or page" | Dropped: late first, then by day; a choice of rows; the rest is one link away |
| Drag, resize handles, Edit layout, `/widget-manager`; order "standard" and "by importance", importance 0 to 100 | The "Tiles" drawer; four widths and four heights become three widths. Automatic order is dropped: nobody could predict the result. What is on screen is kept as the person's own order |
| Focus, Reset | Ready-made sets, now with Undo. "Everything", "Daily check-in" and Reset become "Standard" |

## 7. Addresses and keys
`/`, `?member=<id>`, and one drawer at a time: `?open=sum`, `?open=look`, `?open=tiles`, `?edit=<tile id>`. `/widget-manager` leads to `/?open=tiles`. Home links to `/transactions?open=new`, to `?open=<id>` on transactions, accounts, budgets, goals, recurring and to-do, and to `/recurring?pay=<id>`, `/budgets?cover=<id>`, `/accounts?open=new`, `/accounts?open=transfer&to=<id>`, `/transactions?from=<day>&to=<day>&category=<id>` with several categories repeated and `&flow=in` or `&flow=out`, `/reports?month=2026-12`, and the addresses in section 2. The member goes along as `&member=<id>`. `open=transfer` and `flow` are asked of Accounts and Transactions; `update`, `match`, `section` and `review` follow the drafts of their pages.

`n` adds a transaction, `/` searches, `Esc` closes a drawer. Focus: a drawer starts at its heading and returns to the link that opened it. After ↑ or ↓ it stays on the button, or goes to the other one at the end of the list; after "Take off" and "Add" to the next row; after "Got it", "Hide" and "Mark as done" to the next control in the page. A move is announced: "Budgets is now 2 of 6."

## 8. Copy
Keys start with `web.dashboard.` unless the row says otherwise. Plural forms are written one / other. `reports`, `forecast.link` and the like are the links of tiles. Net worth and Cash ahead are empty with `accounts.none`, Where it went and Money in and out with `month.none`. Texts in `noCategory` stand in for a missing {category}.

| About | Key and text |
|---|---|
| page, options, sets | `title` Home<br>`add` Add transaction<br>`arrange` Arrange tiles<br>`reports` Reports<br>`noCategory` Without a category<br>`options.rows` Rows<br>`options.months` Time shown<br>`set.default` Standard<br>`set.payday` Payday<br>`set.monthend` Month end<br>`set.debt` Paying off debt<br>`set.goals` Goals |
| answer | `answer.fine` You can spend {amount} until {day}.<br>`answer.spent` Everything you have is spoken for until {day}.<br>`answer.goals` Your bills are covered until {day}, but your goals ask for {amount} more than you have.<br>`answer.short` You are {amount} short until {day}. Bills come to {bills} and you have {cash}.<br>`answer.unknown` Add a checking, savings or cash account to see what you can spend.<br>`answer.old` {account} was last confirmed on {day}, so this may be off. / {count} balances have not been confirmed for a while, so this may be off.<br>`answer.never` {account} was never confirmed, so this may be off.<br>`answer.missing` That leaves out amounts in {currencies}, which have no exchange rate.<br>`answer.fine.member` {member} can spend {amount} until {day}.<br>`answer.spent.member` Everything {member} has is spoken for until {day}.<br>`answer.goals.member` {member}'s bills are covered until {day}, but the goals ask for {amount} more than there is.<br>`answer.short.member` {member} is {amount} short until {day}. Bills come to {bills} and there is {cash}. |
| drawers | `sum` How this adds up<br>`sum.cash` In your accounts<br>`sum.bills` {count} bill still to come / {count} bills still to come<br>`sum.goals` Set aside for goals<br>`sum.left` Left to spend<br>`look.more` {count} more thing to look at / {count} more things to look at<br>`look.only` {count} thing to look at / {count} things to look at<br>`look.title` Worth a look<br>`look.money` Money<br>`look.house` Around the house<br>`look.none` Nothing right now<br>`look.choose` What shows up here<br>`look.bills` Bills<br>`look.budgets` Budgets nearly used up or over<br>`look.balances` Balances not confirmed for a while<br>`look.tasks` Late and important to-dos<br>`look.unfinished` Work you have not finished<br>`look.within` Bills due within<br>`look.3` 3 days<br>`look.7` 1 week<br>`look.14` 2 weeks<br>`look.saved` List changed |
| needs | `need.overdrawn` {account} is overdrawn by {amount}.<br>`need.short` {account} may be short by {amount} from {day}.<br>`need.overLimit` {card} is {amount} over its limit.<br>`need.over` {budget} is {amount} over, with {count} day left. / {budget} is {amount} over, with {count} days left.<br>`need.over.last` {budget} is {amount} over. Its last day is today.<br>`need.billLate` {bill} of {amount} was due {day}.<br>`need.bill` {bill} of {amount} is due {day}.<br>`need.income` {name} of {amount} was due {day} and has not come in yet.<br>`need.incomeMany` {count} payment to you has not come in yet, {amount}. / {count} payments to you have not come in yet, {amount} together.<br>`need.incomeCount` the same without a sum, when a rate is missing<br>`need.taskLate` "{task}" was due {day}.<br>`need.near` {budget} has {amount} left for {count} day. / {budget} has {amount} left for {count} days.<br>`need.taskDue` "{task}" is due {day}.<br>`need.task` "{task}" is marked as important.<br>`need.balances` {count} balance has not been confirmed for a while. / {count} balances have not been confirmed for a while.<br>`need.rate` {currency} has no exchange rate, so totals leave it out.<br>`need.statement` {account} is not fully checked against its statement.<br>`need.import` {count} imported transaction is waiting to be checked. / {count} imported transactions are waiting to be checked.<br>`need.review` {count} transaction is waiting for a review. / {count} transactions are waiting for a review.<br>`need.overassigned` Your budgets give out {amount} more than comes in. |
| actions, messages | `act.move` Move money<br>`act.pay` Record payment<br>`act.done` Mark as done<br>`act.balances` Update balances<br>`act.later` Not now<br>`act.rate` Add rate<br>`act.continue` Continue<br>`act.review` Review<br>`act.budgets` Open budgets<br>`act.open` Open<br>`done.task` To-do done<br>`done.later` Hidden until those balances are old again<br>`done.caught` Changes marked as seen<br>`done.setup` Steps hidden |
| first run | `empty.title` See what you can spend<br>`empty.text` Add the account you pay from. CashFlux takes off your bills and goals and tells you what is left.<br>`empty.add` Add your first account<br>`empty.sample` Look around with sample data<br>`setup.title` Getting started<br>`setup.account` Add an account<br>`setup.transaction` Add a transaction<br>`setup.budget` Set a budget<br>`setup.goal` Set a goal<br>`setup.done` Done<br>`setup.hide` Hide<br>`setup.help` How CashFlux works |
| changes | `changes.title` Since {day}<br>`changes.up` Your net worth is up {amount}.<br>`changes.down` Your net worth is down {amount}.<br>`changes.same` Your net worth is the same.<br>`changes.account` {account} moved the most<br>`changes.category` Most went to {category}<br>`changes.income` Money came in<br>`changes.large` Large payment to {payee}<br>`changes.payee` First payment to {payee}<br>`changes.why` {flow} from money in and out, {balances} from balance updates<br>`changes.gotIt` Got it |
| bills, budgets | `bills.title` Coming up<br>`bills.says` {count} bill, {amount}, until {day}. / {count} bills, {amount} in all, until {day}.<br>`bills.none` No bills until {day}.<br>`bills.add` Add bill<br>`bills.all` All bills<br>`budgets.title` Budgets<br>`budgets.one` {budget} is {amount} over. The other one is on track. / {budget} is {amount} over. The other {count} are on track.<br>`budgets.only` {budget} is {amount} over.<br>`budgets.oneNear` {budget} is {amount} over, and {count} more is nearly used up. / {budget} is {amount} over, and {count} more are nearly used up.<br>`budgets.over` {count} budget is over. / {count} budgets are over.<br>`budgets.near` {count} budget is nearly used up. / {count} budgets are nearly used up.<br>`budgets.fine` Your budget is on track. / All {count} budgets are on track.<br>`budgets.used` {spent} of {limit}<br>`budgets.pace` Where it should be by today<br>`budgets.lost` {budgets} cannot be worked out without an exchange rate for {currencies}.<br>`budgets.none` Decide what a month may cost, and see here how it goes.<br>`budgets.add` Add budget<br>`budgets.all` All budgets<br>`budgets.risk` Only budgets near or over their limit |
| month | `month.title` {month} so far<br>`month.less` You have spent {amount}, {difference} less than by this day in {month}.<br>`month.more` You have spent {amount}, {difference} more than by this day in {month}.<br>`month.same` You have spent {amount}, the same as by this day in {month}.<br>`month.only` You have spent {amount}.<br>`month.in` Came in<br>`month.out` Went out<br>`month.kept` Kept<br>`month.keptOf` {amount}, {percent}%<br>`month.moverUp` {category} changed the most: {amount} more than in {month}.<br>`month.moverDown` {category} changed the most: {amount} less than in {month}.<br>`month.none` Nothing has come in or gone out yet. |
| recent, to-do | `recent.title` Recent transactions<br>`recent.all` All transactions<br>`recent.line` {category}, {day}<br>`recent.none` No transactions yet.<br>`todo.title` To-do<br>`todo.late` {late} late, {open} open.<br>`todo.open` {count} is open. / {count} are open.<br>`todo.none` Nothing to do.<br>`todo.add` Add to-do<br>`todo.all` All to-dos |
| net worth | `worth.title` Net worth<br>`worth.up` Your net worth is {amount}, {change} more than on {day}.<br>`worth.down` Your net worth is {amount}, {change} less than on {day}.<br>`worth.same` Your net worth is {amount}, the same as on {day}.<br>`worth.own` You own<br>`worth.owe` You owe<br>`worth.household` The whole household has {amount}.<br>`worth.without` {accounts} is left out, because it has no exchange rate. / {accounts} are left out, because they have no exchange rate.<br>`worth.chart` Net worth over {count} months<br>`worth.6` 6 months<br>`worth.12` 1 year<br>`worth.60` 5 years |
| tiles to add | `accounts.title` Accounts<br>`accounts.all` All accounts<br>`accounts.cleared` Count only cleared transactions<br>`accounts.none` Add an account to see it here.<br>`breakdown.title` Where it went<br>`breakdown.other` Other<br>`breakdown.says` {category} took {percent}% of what you spent in {month}.<br>`goals.title` Goals<br>`goals.says` {good} of {count} goal is on track. / {good} of {count} goals are on track.<br>`goals.by` {saved} of {target} by {month}<br>`goals.none` Save for something, and see here how close you are.<br>`goals.add` Add goal<br>`goals.all` All goals<br>`cashflow.title` Money in and out<br>`cashflow.kept` You kept {amount} in {month}.<br>`cashflow.over` You spent {amount} more than came in in {month}.<br>`cashflow.in` In<br>`cashflow.out` Out<br>`forecast.title` Cash ahead<br>`forecast.says` You will have about {amount} in {count} days.<br>`forecast.today` Today<br>`forecast.in` In {count} days<br>`forecast.link` Planning<br>`health.title` Money health<br>`health.says` Your money health is {score} out of 100.<br>`health.none` This needs a month of transactions.<br>`health.link` Health<br>`findings.title` Worth checking<br>`findings.says` {count} thing looks unusual. / {count} things look unusual.<br>`findings.none` Nothing looks unusual.<br>`findings.link` Assistant<br>`view.says` {amount} in {count} transaction / {amount} in {count} transactions |
| shared: `web.board.` | `arrange` Tiles<br>`on` On this page<br>`off` Not on this page<br>`up` Move {tile} up<br>`down` Move {tile} down<br>`menu` More for {tile}<br>`width` Width on a large screen<br>`small` Small<br>`half` Half<br>`full` Full<br>`options` Options<br>`back` Back to all tiles<br>`remove` Take off<br>`delete` Delete tile<br>`add` Add<br>`sets` Use a ready-made set<br>`build` Build a tile (to `/studio`)<br>`place` {tile} is now {place} of {count}.<br>`moved` Tile moved<br>`sized` Width changed<br>`added` Tile added<br>`removed` Tile taken off<br>`deleted` Tile deleted<br>`replaced` Tiles replaced<br>`saved` Options saved<br>`failed` This tile could not be worked out<br>`empty` There are no tiles on this page<br>`fill` Add tiles<br>and `web.member` Whose money, `web.member.all` Everyone |

## 9. Missing
**Shared parts:** in [KIT.md](../KIT.md): `Board`, `Arranger`, `Rows`, `Opening.Links`, `MemberFilter`, `Trend`. What this page counts on beyond the signatures:
- `Board` is keyed by id: moving a tile keeps its state and the focus.
- `Arranger.Move(id, neighbourID)` takes the neighbour's place. `Own` tiles are deleted, the others only taken off; both offer Undo.
- Not in the kit yet: `func PlotValue(m money.Money) float64`, for charts only. `charts.Bar` in "Money in and out" needs it.

**Wiring** in `pages.go`: `type Commands struct { CompleteTask func(context.Context, string) (kernel.Receipt, error); LoadSample func(context.Context) error; Views Views; CustomTile func(ctx context.Context, memberID, tileID string) design.Tile }`, from `host.Tasks`, the setup area and Studio. The bell in the shell needs the number of unread notifications.

**`internal/kernel/dashboard`**, most important first. New kinds, states and levels are constants of this package:
```go
type Spendable struct { State SpendState; Until time.Time // Unknown, Fine, Spent, GoalsShort, Short; the last day that counts
	Cash, Bills, Goals, Left kernel.Total; Lacking money.Money; BillCount int
	Old []UnconfirmedRow } // Page.Spendable. Old: cash accounts with an old balance; the row gains Since time.Time
type Need struct { Kind NeedKind; Level NeedLevel // Wrong is red, Now amber, Soon only in the drawer
	RecordID, Name string; Amount money.Money; Day time.Time; DaysLeft, Count int; Household bool } // Page.Needs: all, worst first
type View struct { MemberID string; Tiles map[string]widgetcfg.Config } // month and preferences come from the kernel
type Month struct { Flow; Before time.Time; Compared Comparison; Difference money.Money; Mover string; MoverUp bool; MoverChange money.Money }
type RecentRow struct { ID, Name, Category, Account string; Day time.Time; Amount money.Money; Transfer bool }
// Tiles.Failed map[string]error: today one tile that fails takes the whole page down. Also Tiles.Month, Tiles.Worth (Worth and
// Trend), Page.Members, Bills.Due and Until, Budgets.Over, Near and Fine, BudgetRow.Spent, Limit, Lacking and Pace (worst
// first), Goals.OnTrack and rows with name, saved, target, percent and month, and constants for the kinds of Change.
```

- **`Until`** should be the day before the next pay day if one is set, otherwise the end of the month, but at least seven days ahead: on Dec 30 today's `safe_to_spend` ignores the rent of Jan 1. Planning, formulas and workflows use the same figure and must change with it.
- Needs that do not exist yet: overdrawn, late bills, statement, import, review, overassigned, rate. `health` and `findings` wait for a summary from their areas and are not offered before; the page does not wait for them.
- The new sets; `count` as the only list setting (3, 5 or 10, also for bills); widths 1, 2 and 4. Saved arrangements: `kpi-networth`, `kpi-assets`, `kpi-liabilities`, `trend` become `worth`; `kpi-income`, `kpi-spending`, `savings`, `monthly-recap`, `highlight` become `month`; `goal-states` becomes `goals`; `smart-digest`, `anomaly-hub` become `findings`; `kpi-safetospend`, `attention`, `freshness`, `spotlight` go. The first of several keeps its place.

**Widgets:** [#200](https://github.com/monstercameron/GoWebFrameWidgets/issues/200) `DashboardGrid` places by cell, so reading order and phones do not follow a move; until then `design.Board` is our own grid. [#201](https://github.com/monstercameron/GoWebFrameWidgets/issues/201) `SortableList` cannot move without dragging and loses the focus. [#202](https://github.com/monstercameron/GoWebFrameWidgets/issues/202) `RecordRow` titles cannot be links. Werks: nothing.

## 10. What building showed
Where this section and the ones above disagree, this one holds.

- **Amounts.** The answer and what needs attention are exact to the cent, because in whole dollars the answer would not match the lines of "How this adds up". Net worth, "Cash ahead" and `worth.household` are in whole amounts.
- **Rows instead of `Descriptions`.** This month, Net worth, Cash ahead and "How this adds up" use `design.Rows`: their lines can be links and their amounts line up with the other tiles. `recent.line` and `month.keptOf` go; category, day and "50% of what came in" are facts of the row.
- **Net worth** compares with "the start of {month}" instead of a day, so the sentence also works on the first of a month.
- **"Worth a look"** is in "More" too. With nothing to look at there is no link under the answer, and the switches would be out of reach. Its buttons are quiet (`kit.Ghost`): twenty outlined ones shouted louder than the sentences.
- **Members who may only look** get "Open" in place of a button that settles something, and no Getting started, because every step of it adds something.
- **On the last day** the answer says "until the end of today".
- **Refused changes.** A command that is refused says why, and the page is read again, so a switch goes back to what is saved.
- **Loading** is one skeleton of eight lines. One for each tile would need the arrangement before the rest of the page.
- **Options** show their name above the choices ("Rows", "Time shown"). `kit.Segmented` only has it for screen readers.
- **More copy:** `changes.name`, `changes.more`, `changes.less`, `month.name`, `goals.of`, `goals.reached`, `goals.unknown`, `cashflow.even`, `breakdown.none`, `answer.unchecked`, `endOfToday`, `options.3`, `options.5`, `options.10`, `options.saved`, `options.back`.
- **Asked of the kernel area besides section 9:** budgets for saving count as over while `Lacking` is zero, which would read "Holiday is $0 over"; constants for `BudgetRow.State`; `Changes.Since` as a day of the household.
- **Asked of the shared parts:** `func PlotText(currency string) func(float64) string`, the way back from `PlotValue` for the axis of a chart; a margin under row buttons that suits outlined ones, which a drawer now cuts off at the right.

### Second pass, December 2026
- **Order by weight:** the answer; the picture of the cash with the sum beside it; what needs somebody now; the first steps; the board. DESIGN_LANGUAGE.md has what needs attention before the showpiece. Here the picture explains the answer, so it stands right under it, and a link under the answer says how many things wait below.
- **The showpiece** is Page.Cash: the balance falls by each bill on its day, the lowest day is marked, and a day with a bill opens the calendar of Bills. Its title says when the money runs out, when less is left than people want to keep, or what is left on the last day. The days of the month before today lead up to it. A note says what it leaves out: goals and planned transfers, income that has not arrived, currencies without a rate.
- **"How this adds up"** is on the page and no longer a drawer: `design.KeyFigure` without the large amount, which the answer has just said. Money set aside for goals, what goals still ask for this month and planned transfers have rows of their own ([#584](https://github.com/monstercameron/CashFlux/issues/584)). `?open=sum` is gone.
- **Budgets of one member** say "Only what {member} spends", because the sentence about the month counts everybody.
- **The standard set** has no "Coming up", which the picture shows, and Net worth has the full width.
- **Late payments** are one list when there are several: three, then "3 more late payments", with what they come to in the heading.
- **Balances nobody confirmed** are a note under the answer, with a link that updates them.
- **Lists that leave something out** say so in their link: "All 12 budgets".
- **"Changed the most"** compares up to the same day of the month before, and says so.
- **What the household keeps back** has a line of its own in the sum, which leads to where it is set. When bills and goals are covered and less than that stays, the answer says how much is missing ([#537](https://github.com/monstercameron/CashFlux/issues/537)).
- **What needs somebody now** stands under the sum in a wide window, where there is room, and below the picture and the sum in a narrow one.
- **"Worth a look"** shows ten things of money and ten of the house, then says how many more there are.
- **An empty Home** leads to the setup page and not to the form for an account, because the setup page also asks for the currency. That is the only step there; the list of first steps follows with the first account.
- **When every account is archived** the answer says so and offers both ways: bring one back or add one ([#738](https://github.com/monstercameron/CashFlux/issues/738)). Tiles about accounts say the same and have no button.
