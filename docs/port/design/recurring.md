# Bills & recurring

Baseline: [pages/recurring.md](../pages/recurring.md). Issues: #317 (page), #318 (phone). Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind
**What is about to leave our accounts, and will the money be there?** A **register**: the list of what is due, with the balance that each day leaves. On an ordinary day the first sentence is enough. After payday people go down the list and mark what they paid. On a bad day they want to know which day breaks, after which bill, and what could help.

Every week: read the answer, mark a bill as paid. Now and then: "what do our subscriptions cost?". A few times a year: add or change an item, look at what CashFlux noticed.

Home says what is *free to spend* and also takes off goals. This page says whether what is *due* can be paid, day by day. Accounts says which *single account* runs short; this page repeats that warning. Longer forecasts belong to Planning, whether a budget can carry its bills to Budgets.

## 2. The answer
`Opening.Case` picks the sentence. It is about the whole household, cash and savings together, from today to `Until`: the next income, but at least 31 days. Filters do not change it.

| `Case` | Sentences |
| --- | --- |
| `Enough` | You have enough for everything due until Jan 22. The lowest point is **$2,041.01** on Dec 28. |
| `Tight` | You have enough for everything due until Jan 22, but it gets tight. **$410** is left on Jan 2, after Rent. |
| `UnderKeep` | You can pay everything due until Jan 22, but **$410** is left on Jan 2. You want to keep $500. |
| `RunsOut`, red | You will be **$186** short on Jan 2, after Rent. By Jan 5 it is **$246**. (The second only when it gets worse.) |
| `NothingDue` | Nothing is due until Jan 21. |
| Something is late: it comes first and takes the place of the second sentence | **1** bill is late. You have enough for it and for everything due until Jan 22. / **1** bill is late, and you will be **$186** short on Jan 2, after Rent. |
| `NoCash` | Add a checking, savings or cash account to see whether there is enough. |
| Then, when a rate is missing | That leaves out amounts in CHF, which have no exchange rate. |
| No items and no bills | No answer. The empty view (section 5). |

**Links under it:** "How this adds up" (`?open=sum`). "4 things to check" (`?open=check`), while there are any. "What could help" (`?open=help`), in `Tight`, `UnderKeep` and `RunsOut`. "Add your pay" (`?open=new&kind=income`), while no income is known.

**Attention**, from `Page.Needs`, three at most, worst first. Late bills are not here: they are the first group of the list, right below, with their button.

| Kind | Text | Action |
| --- | --- | --- |
| `AccountShort`, red | Everyday Checking may be short by $140 on Jan 3, after Rent. (as on Accounts) | Move money: `/accounts?open=transfer&to=<id>` |
| `StillCharging`, amber | Gym Plus has charged $59.98 since you cancelled it on Nov 3. | Review: `?open=check` |

## 3. Wireframes (Tuesday, Dec 22)
360 px: the page, "All items", one bill, and below it `?pay=`.
```
┌──────────────────────────────────┐ ┌──────────────────────────────────┐ ┌──────────────────────────────────┐
│ Bills & recurring    [+]  More ▾ │ │ Bills & recurring    [+]  More ▾ │ │ Rent                       Close │
│ 1 bill is late. You have enough  │ │ …                                │ │ Rent is $1,400 every month.      │
│ for it and for everything due    │ │ [ Coming up │ Calendar │ All ]   │ │ It is due Jan 1.                 │
│ until Jan 22.                    │ │ [Search and filter]              │ │ [Mark as paid]  Edit  More ▾     │
│ How this adds up                 │ │ ┌ Each month ──────────────────┐ │ │ Coming up                        │
│ 4 things to check                │ │ │ $1,649 goes out and $4,658   │ │ │ Jan 1                −$1,400.00  │
│ [ Coming up │ Calendar │ All ]   │ │ │ comes in, in an average month│ │ │ Paid                             │
│ [Filters]                        │ │ │ ˅ Bills            $1,601.00 │ │ │ Dec 1                −$1,400.00  │
│ ┌──────────────────────────────┐ │ │ │   $19,212 a year             │ │ │ Paid Dec 1                     ⋯ │
│ │ Late  1               $96.00 │ │ │ │ Rent               $1,400.00 │ │ │ Details                          │
│ │ City Power           −$96.00 │ │ │ │ Every month    Next Jan 1    │ │ │ Paid from     Everyday Checking  │
│ │ Was due Dec 18               │ │ │ │ Car insurance         $60.00 │ │ │ How           You pay it         │
│ │       Mark as paid         ⋯ │ │ │ │ $180 every quarter           │ │ │ Budget        Housing            │
│ │ Until Paycheck, Dec 31       │ │ │ │ Next Dec 28                  │ │ │ A year        $16,800.00         │
│ │   3 to pay           $242.99 │ │ │ │ …                            │ │ ├──────────────────────────────────┤
│ │ Phone                −$45.00 │ │ │ │ ˅ Subscriptions       $47.98 │ │ │ City Power                 Close │
│ │ Thursday  They collect it  ⋯ │ │ │ │   $575.76 a year             │ │ │ Amount      [         96.40    ] │
│ │ …                            │ │ │ │ Gym Plus              $29.99 │ │ │ Paid on     [ Dec 22, 2026     ] │
│ │ Car insurance       −$180.00 │ │ │ │ …                            │ │ │ Paid from   [ Everyday Checking] │
│ │ Monday    $2,041.01 left   ⋯ │ │ │ │ ˅ Income           $4,658.33 │ │ │ ☑ Add it to your transactions    │
│ │ From Dec 31 to Jan 22        │ │ │ │ Paycheck           $4,658.33 │ │ │   Turn this off if it is already │
│ │   3 to pay         $1,464.99 │ │ │ │ $2,150 every two weeks       │ │ │   there or comes from your bank. │
│ │ Paycheck          +$2,150.00 │ │ │ │ › Paused  1                  │ │ │ [Record payment]                 │
│ │ Dec 31    $4,191.01 left     │ │ │ │ › Cancelled  2               │ │ └──────────────────────────────────┘
│ └──────────────────────────────┘ │ │ └──────────────────────────────┘ │   The bottom bar of the app stays
│ (then the line)                  │ └──────────────────────────────────┘   under the first two.
└──────────────────────────────────┘
```
From 56.25 rem the list takes two thirds, and the line and "Each month" stand beside it; "All items" takes the full width. From 48 to 56.25 rem: as on a phone, with the search field on the page and drawers from the right.
```
│ Bills & recurring                                                       More ▾   [Add bill] │
│ 1 bill is late. You have enough for it and for everything due until Jan 22.                 │
│ How this adds up     4 things to check                                                      │
│ [ Coming up │ Calendar │ All items ]                                              [Filters] │
│ ┌──────────────────────────────────────────────────────┐ ┌ Lowest point: $2,041.01 on Dec 28┐│
│ │ Late  1                                       $96.00 │ │ $5k                     ┌┈┈┈┈┈┈  ││
│ │ City Power                                   −$96.00 │ │ $2k ┈┈┈┈┈┈┈┈┐┈┈┈┈┐┈┈┈┈┈┘        ││
│ │ Was due Dec 18                    [Mark as paid]   ⋯ │ │     Dec 22    Dec 28   Jan 22    ││
│ │ Until Paycheck, Dec 31   3 to pay            $242.99 │ │                        Show data ││
│ │ Phone                                        −$45.00 │ └──────────────────────────────────┘│
│ │ Thursday   They collect it                         ⋯ │ ┌ Each month ────────── All items ┐ │
│ │ …                                                    │ │ Comes in              $4,658.33 │ │
│ │                                                      │ │ Goes out              $1,648.98 │ │
```

## 4. Parts
`Page(area recurring.API) router.PageFunc`. One `design.ReadBy` on the view and the filters for `Page`, one `design.Read` for `Review`, so that the search through all transactions never holds back the list.

| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Head | `design.Page`; `Main` "Add bill", below 48 rem an icon button with that name; `ViewOnly`; `MoreFn`: Things to check, What to keep, Book 2 due payments now (only when `ToPost` is above 0), Download as CSV | `CanEdit`, `ToPost` | `?open=new`, `check`, `keep`; `PostDue`; `Export`, then `device.SaveFile` of Werks |
| Answer | `design.Opening` with `Links` | `Opening`, `Needs`, `Review.Count` | section 2 |
| View | `kit.Segmented`: Coming up, Calendar, All items (below 48 rem "All") | | `?view=` |
| Filters | `design.Filters`: Kind, Account, Budget (with "No budget"); the search field only in All items and from ten items on (`CanSearch`) | `Choices` | `?kind=`, `account=`, `budget=`, `q=` |
| **Coming up** | `design.Rows` with `Groups`: Late; Until {income}, {day}; From {day} to {day}. Without income one group, Until {day}. `Group.Total` is what is still to pay, `Note` "3 to pay". A group shows 12 rows, then `More` | `Page.Ahead` | |
| A row there | `Title` → `?open=<bill id>`; `Total`, `Signed`: income green with a plus, bills in ink. `Facts` in this order: the day ("Was due Dec 18" is `Bad`), how it is paid unless by hand, "Pays off Sapphire Card", "Costs more now" and "2 more are open" (`Watch`), and on the last row of a day "$2,041.01 left", `Bad` below zero. `Note` on a late item that books itself: `fact.failed` | `Due` | below |
| Its button | Only when somebody has to act now (`Due.Ask`: late or due within a week, and paid by hand). `PayNow` "Mark as paid" books it at once, with Undo; `PayAsk`, without an account, "Record payment" opens `?pay=`; `PayTransfer`, a minimum payment, "Pay" → `/accounts?open=transfer&to=<debt>` | `Due.Way`, `.Ask` | `Pay` |
| Its ⋯ | Mark as paid (income: It has arrived), Record payment, Already paid (books nothing), Edit | | `Pay`, `?pay=`, `MarkPaid`, `?edit=` |
| Late heading | `Group.Action` "All of these are paid", from two rows on: books nothing, one Undo | | `MarkPaid` |
| **The line** | `design.Trend`, `Expected` only, in Coming up only. Title: "Lowest point: $2,041.01 on Dec 28", or "Below zero from Jan 2" | `Forecast.Days`, `Opening` | "Show data" |
| **Each month** | `widgets.Panel` with `widgets.Descriptions` `Inline`; only from 56.25 rem, because All items says the same | `In.Month`, `Out.Month` | "All items" |
| **Calendar** | `widgets.Calendar`: `Month`, `Today`, `Monday`, `Value`. Above it the month with two icon buttons, and "$338.99 still to pay and $2,150 to come in December." A day: below 56.25 rem the number of bills; else up to two names with amounts, "2 more", and what is left. Below or beside it the chosen day as a heading with `design.Rows`, paid ones too: "Paid Dec 2, $1.40 more than expected" | `Agenda` | `?month=`, `?day=` |
| **All items** | `widgets.Panel` "Each month" with one sentence, then `design.Rows` `Plain` with `Groups`: Bills, Subscriptions, Debt payments, Income; Paused and Cancelled start `Folded`. Largest first. `Group.Total` by month, `Note` by year. `Total` of a row is what it comes to by month. `Facts`: "Every month" or "$180 every quarter", "Next Dec 28", "8% more than before" (`Watch`), "Cancelled Nov 3". With `kind=subscription` the sentence is "2 subscriptions cost you **$47.98** a month, **$575.76** a year." | `Page.Groups` | `?open=<id>` |

**Drawers.** One at a time, `design.Drawer`.

| Address | Shows |
| --- | --- |
| `?open=<id>` of an item or a bill | `design.Record` on `Item(id)`. Answer: name, amount, how often, next day; "It is paused." or "You cancelled it on Nov 3. Nothing was charged since." `Attention`: costs more, seems to have stopped, still charging, each with its action. `Main`: as the row's button. `Actions`: Edit, Transactions (`/transactions?account=<id>&q=<name>`). `More`: Pause or Resume; I cancelled this, or I still have it; This is a subscription (`Confirm`, for bills); Add a to-do to call them (`/todo?open=new&title=…`); Delete. Sections: **Coming up**, the next three days; **Paid**, the last six, title → `/transactions?open=<id>`, ⋯ "Not this payment" (`Unmatch`); **Details**, `widgets.Descriptions`, only what is there: account, how, category, budget (→ `/budgets?open=<id>`), debt (→ `/debt?open=<id>`), company, goal that saves for it (→ `/goals?open=<id>`), by month and year, share, paying since, lowest price so far |
| … of a minimum payment | "At least **$35** is due on Sapphire Card by Jan 5." `Main` "Pay" → `/accounts?open=transfer&to=<id>`; "Already paid" (`MarkPaid`), "Open account"; section Coming up. `?pay=` shows the same |
| `?pay=<bill id>`, `&due=<day>` for another than the first open day | `design.Editor`: Amount, Paid on, Paid from, switch "Add it to your transactions" (on). On calls `Pay`, off `MarkPaid` |
| `?open=new` (with `kind`, `account`, `category`), `?edit=<id>` | `design.Editor` on `Draft`. Which way does it go? (`ChoiceInput`), Name, Amount in the account's currency, How often (`ChoiceInput`: week, two weeks, four weeks, twice a month, month, quarter, twice a year, year; day only when it has it), Next on (`DayInput`), Paid from or Goes to (`PickInput`), How is it paid? (`ChoiceInput`: I pay it myself; They collect it; CashFlux books it on the day). `Fold` "More choices": Category (`PickInput`), Company (`PickInput`, `Free`), Save up for it a little each month (quarterly and rarer). `Remove` for a saved one |
| `?price=<id>` | "Netflix costs **$17.99** instead of $15.49, 3 times in a row." Switch "Raise Entertainment from $40 to $42.50" when a budget can be raised, off at first. Main "Use the new price" (`AcceptPrice`), beside it "Add a to-do" (`QuestionPrice`) |
| `?open=check` | `design.Rows` `Plain`, `Groups`: **Still charging after you cancelled** (Add a to-do; I still have it); **Costs more now** (Review → `?price=`); **Seems to have stopped**, "No payment since Aug 3, 2 missed" (Pause; I cancelled this); **Repeats, but is not on your list**, title → `?found=`, "4 payments, every month around day 7, about $15.99. Last on Dec 7." (Add; Does not repeat); folded: **Less sure**; **Does not repeat** (Show again). Then what could not be looked at for want of a rate |
| `?found=<signature>` | The payments behind a finding, as booked, each → its transaction. Main "Add" (`Track`), beside it "Does not repeat" (`Dismiss`) |
| `?open=sum` | `widgets.Descriptions` `Inline`: In your accounts today $2,380, Overdrawn (if any), Still to come in +$4,300, Still to pay −$1,803.98, On Jan 22 **$4,876.02**. "This counts your cash and savings accounts together." "You want to keep at least $500." with "Change" → `?open=keep` |
| `?open=keep` | `design.Editor` with one `AmountInput`, "Keep at least", for the household (`SetKeep`) |
| `?open=help` | `design.Rows`: "Ask City Power for Jan 3 instead of Dec 28", "Your lowest point would be $140 higher.", Add a to-do. Then links: Subscriptions, $47.98 a month (`?view=all&kind=subscription`); Move money (`/accounts?open=transfer`); Make a plan (`/plan`) |

## 5. States
- **Loading:** head and view at once, two lines for the answer, eight for the list. "Things to check" comes later as a link and never moves the list by more than that line. Another month keeps the old one until the new one is in. **Failed:** `design.Load` for each of the two readings; when only the review fails, `?open=check` says so with "Try again".
- **Empty:** `widgets.EmptyState` "See what is due before it leaves your account", "Add bill", and when something was found "CashFlux found 6 payments that repeat" with "Look at them" (`?open=check`). Nothing matches a filter: "Nothing here matches", "Clear filters". A month without anything: "Nothing is due in March."
- **Partial:** an amount without a rate is shown in its own currency and counts in no total; totals name the currency (`design.Total`). From the day of such a bill on, no "left" is shown, because it would be too high.
- **View-only:** the line in the head; no main button, no row buttons or ⋯. "More" has Things to check, which then only reads, and Download. "Move money" is left out.
- **Conflict:** `design.Editor`. **Paid meanwhile** (`Paid.Already`): "Rent was already marked as paid", nothing booked, no Undo. **Gone:** `design.Gone`.

## 6. What moved, merged or went away
| Before | Now |
| --- | --- |
| Payday check-in, with "mark planned" | The group "Until Paycheck, Dec 31" with its total and "Mark as paid"; the lowest point is the answer; accounts that run thin are attention. Nothing to dismiss. "Planned" was forgotten on reload and is dropped |
| This month's rhythm; net, in and out by month | The answer, the line, and what is left after each day: on a phone the list is the timeline. "Each month". Net is dropped: beside a balance that moves by day it was read as what is left |
| Overdue; Up next as list or calendar; a second calendar | The group Late; one list; one calendar. "Show all" of 45 days becomes months in the calendar |
| Whether a bill fits its budget | Budgets, which says "$20 short for bills". Here an item names its budget and links to it, and the filter "No budget" lists what no budget counts |
| Waiting for your review, weak signals, hidden findings; worth a look | One drawer, "Things to check" |
| Also file these automatically | `/rules`, which suggests the same rule from the same evidence |
| Look deeper with AI | Dropped here: "Less sure" shows the unclear ones without sending them anywhere. The assistant can be asked |
| Lineup: all, bills, subscriptions, income; sort by size, date, name, trend; share bar | "All items" with a heading for each kind, so rent is a bill now. Largest first; by date is Coming up; a name is searched; a rise is a fact and in Things to check; the share is in the drawer |
| Detection: categories and kinds of accounts to leave out | Dropped: "Does not repeat" settles the one that is wrong, and the search in the kernel no longer reads these settings |
| Smart pay schedule | Dropped, but for its useful half. It showed bills on days when they were neither due nor paid, and by its own rules never raised the lowest balance. Asking a biller for another day does: "What could help". Paydays come from the income items, the amount to keep has its own drawer |
| Negotiate, with a script for the call | "Add a to-do to call them"; paying since, the lowest price and the cost by year are in Details. The script is dropped |
| Post due | In "More", only when something is waiting: the app does it when it opens |
| Delete asks first | Runs at once, with Undo |
| Formulas over these figures, copying a formula name | Studio, as for Accounts |
| CSV of what is up next | "Download as CSV": what the view shows, each amount in its own currency |
| Services on Accounts | Items here, with "Company". The service mark is kept in the data; nothing shows it any more |

New: a payment with another amount or day; bills that come twice a year or every four weeks; "All of these are paid".

## 7. Addresses and keys
`/recurring` with `view=calendar|all`, `kind=bill|subscription|debt|income`, `account`, `budget=<id>|none`, `q`, `month=2026-12`, `day=2026-12-24`, and one drawer: `open=<id>|new|check|sum|help|keep`, `edit=<id>`, `pay=<bill id>`, `price=<id>`, `found=<signature>`. A bill id is `Due.BillID`; `open` takes it as well as the id of an item. `/bills` leads to `/recurring`, `/subscriptions` to `/recurring?view=all&kind=subscription`.

`n` adds, `/` searches, `Esc` closes. ↑ ↓ walk from title to title. After "Mark as paid" the focus goes to the same button of the next row, else to its title. The calendar moves by day with the arrows and by month with Page Up and Page Down; the chosen day's heading is announced, and each day's name has its number of bills.

## 8. Copy
Keys start with `web.recurring.`; plural forms are written one / other.

| About | Key and text |
| --- | --- |
| page, links, attention | `title` Bills & recurring<br>`add` Add bill<br>`view` Show<br>`view.ahead` Coming up<br>`view.calendar` Calendar<br>`view.all` All items<br>`view.allShort` All<br>`more.check` Things to check<br>`more.keep` What to keep<br>`more.post` Book {count} due payment now / Book {count} due payments now<br>`more.csv` Download as CSV<br>`link.sum` How this adds up<br>`link.check` {count} thing to check / {count} things to check<br>`link.help` What could help<br>`link.pay` Add your pay<br>`need.short` {account} may be short by {amount} on {day}, after {cause}.<br>`need.charging` {name} has charged {amount} since you cancelled it on {day}.<br>`need.absent` {name} of {amount} was due {day} and has not come in yet.<br>`need.absentSum` {count} payment to you has not come in yet, {amount}. / {count} payments to you have not come in yet, {amount} together.<br>`need.absentCount` the same without a sum, when a rate is missing<br>`act.move` Move money<br>`act.review` Review |
| answer | `answer.enough` You have enough for everything due until {day}.<br>`answer.low` The lowest point is {amount} on {day}.<br>`answer.tight` You have enough for everything due until {day}, but it gets tight. {amount} is left on {low}, after {bill}.<br>`answer.keep` You can pay everything due until {day}, but {amount} is left on {low}. You want to keep {keep}.<br>`answer.short` You will be {amount} short on {day}, after {bill}.<br>`answer.shorter` By {day} it is {amount}.<br>`answer.none` Nothing is due until {day}.<br>`answer.late` {count} bill is late. / {count} bills are late.<br>`answer.lateEnough` You have enough for it and for everything due until {day}. / You have enough for them and for everything due until {day}.<br>`answer.lateShort` {count} bill is late, and you will be {amount} short on {day}, after {bill}. / {count} bills are late, and you will be {amount} short on {day}, after {bill}.<br>`answer.noCash` Add a checking, savings or cash account to see whether there is enough.<br>`answer.missing` That leaves out amounts in {currencies}, which have no exchange rate. |
| groups, facts | `group.late` Late<br>`group.until` Until {income}, {day}<br>`group.plain` Until {day}<br>`group.from` From {day} to {end}<br>`group.toPay` {count} to pay<br>`group.nothing` Nothing to pay before then<br>`group.more` Show {count} more<br>`group.allPaid` All of these are paid<br>`group.year` {amount} a year<br>`kind.commitment` Bills<br>`kind.subscription` Subscriptions<br>`kind.debt` Debt payments<br>`kind.income` Income<br>`kind.paused` Paused<br>`kind.cancelled` Cancelled<br>`fact.late` Was due {day}<br>`fact.debt` Pays off {debt}<br>`fact.left` {amount} left<br>`fact.dearer` Costs more now<br>`fact.missed` {count} more is open / {count} more are open<br>`fact.failed` CashFlux could not book this. Open it to choose an account.<br>`fact.next` Next {day}<br>`fact.often` {amount} {often}<br>`fact.rise` {percent}% more than before<br>`fact.cancelled` Cancelled {day}<br>`fact.paid` Paid {day}<br>`fact.paidMore` Paid {day}, {amount} more than expected<br>`fact.paidLess` Paid {day}, {amount} less than expected<br>`fact.unknown` No payment seen |
| how often, alone and `.in` a sentence | `every.daily` Every day / every day; and so on: `.weekly` Every week, `.biweekly` Every two weeks, `.every-4-weeks` Every four weeks, `.semimonthly` Twice a month, `.monthly` Every month, `.quarterly` Every quarter, `.twice-a-year` Twice a year, `.yearly` Every year |
| actions, messages | `do.paid` Mark as paid<br>`do.arrived` It has arrived<br>`do.absent` It did not come<br>`do.record` Record payment<br>`do.already` Already paid<br>`do.pay` Pay<br>`do.edit` Edit<br>`do.pause` Pause<br>`do.resume` Resume<br>`do.cancel` I cancelled this<br>`do.uncancel` I still have it<br>`do.subscription` This is a subscription<br>`do.call` Add a to-do to call them<br>`do.remove` Delete<br>`do.transactions` Transactions<br>`do.unmatch` Not this payment<br>`did.paid` {name} marked as paid, {amount} booked from {account}<br>`did.arrived` {name} booked to {account}<br>`did.already` {name} was already marked as paid<br>`did.marked` {name} marked as paid<br>`did.markedAll` {count} bill marked as paid / {count} bills marked as paid<br>`did.posted` {count} payment booked / {count} payments booked<br>`did.paused` {name} paused<br>`did.resumed` {name} resumed<br>`did.cancelled` Marked as cancelled. CashFlux watches for new charges.<br>`did.uncancelled` {name} is back on your list<br>`did.subscription` {name} is a subscription now<br>`did.unmatched` Payment taken off this bill<br>`did.removed` {name} deleted. Its transactions are still here. |
| the line, each month | `line.low` Lowest point: {amount} on {day}<br>`line.below` Below zero from {day}<br>`month.title` Each month<br>`month.in` Comes in<br>`month.out` Goes out<br>`month.says` {out} goes out and {in} comes in, in an average month.<br>`month.outOnly` {out} goes out in an average month.<br>`month.subscriptions` {count} subscription costs you {month} a month, {year} a year. / {count} subscriptions cost you {month} a month, {year} a year. |
| calendar, filters | `calendar.prev` Previous month<br>`calendar.next` Next month<br>`calendar.says` {pay} still to pay and {come} to come in {month}.<br>`calendar.paid` Nothing is left to pay in {month}.<br>`calendar.rest` {count} more<br>`calendar.count` {count} bill / {count} bills<br>`calendar.none` Nothing is due on this day.<br>`calendar.empty` Nothing is due in {month}.<br>`filter.kind` Kind<br>`filter.account` Account<br>`filter.budget` Budget<br>`filter.noBudget` No budget<br>`filter.any` Any<br>`filter.search` Search bills<br>`filter.matches` Show {count} item / Show {count} items<br>`none.title` Nothing here matches<br>`none.clear` Clear filters |
| one item | `item.says` {name} is {amount} {often}.<br>`item.due` It is due {day}.<br>`item.late` It was due {day}.<br>`item.paused` It is paused.<br>`item.cancelled` You cancelled it on {day}. Nothing was charged since.<br>`item.minimum` At least {amount} is due on {debt} by {day}.<br>`item.ahead` Coming up<br>`item.past` Paid<br>`item.details` Details<br>`item.account` Paid from<br>`item.into` Goes to<br>`item.how` How<br>`how.self` You pay it<br>`how.them` They collect it<br>`how.app` CashFlux books it<br>`item.category` Category<br>`item.budget` Budget<br>`item.debt` Pays off<br>`item.company` Company<br>`item.goal` Saved up in<br>`item.month` A month<br>`item.year` A year<br>`item.share` Share<br>`item.shareOf` {percent}% of what you pay regularly<br>`item.shareIn` {percent}% of what comes in regularly<br>`item.since` Paying since<br>`item.lowest` Lowest price so far<br>`item.openAccount` Open account |
| payment, form | `pay.amount` Amount<br>`pay.day` Paid on<br>`pay.from` Paid from<br>`pay.book` Add it to your transactions<br>`pay.bookHelp` Turn this off if it is already there or comes from your bank.<br>`pay.done` Payment recorded<br>`form.new` Add bill<br>`form.newIncome` Add income<br>`form.edit` Edit {name}<br>`form.way` Which way does it go?<br>`form.out` You pay it<br>`form.in` You get it<br>`form.name` Name<br>`form.amount` Amount<br>`form.often` How often<br>`form.next` Next on<br>`form.from` Paid from<br>`form.into` Goes to<br>`form.how` How is it paid?<br>`form.self` I pay it myself<br>`form.them` They collect it<br>`form.app` CashFlux books it on the day<br>`form.appHelp` Choose the account first.<br>`form.category` Category<br>`form.company` Company<br>`form.saveUp` Save up for it a little each month<br>`form.saveUpHelp` CashFlux keeps a goal for it.<br>`form.save` Save<br>`form.added` {name} added<br>`form.saved` {name} saved |
| check | `check.title` Things to check<br>`check.charging` Still charging after you cancelled<br>`check.charged` {amount} in {count} charge since {day} / {amount} in {count} charges since {day}<br>`check.absent` Has not come in yet (one row for each day, with "It has arrived" and "It did not come")<br>`check.prices` Costs more now<br>`check.price` {new} instead of {old}<br>`check.stopped` Seems to have stopped<br>`check.missed` No payment since {day}, {count} missed<br>`check.found` Repeats, but is not on your list<br>`check.weak` Less sure<br>`check.hidden` Does not repeat<br>`check.none` Nothing to check right now.<br>`check.missing` Payments in {currencies} were not looked at, because there is no exchange rate.<br>`check.add` Add<br>`check.no` Does not repeat<br>`check.again` Show again<br>`check.todo` Add a to-do<br>`check.added` {name} added<br>`check.dismissed` {name} will not be suggested again<br>`check.restored` {name} can be suggested again |
| evidence, price | `seen.monthDay` {count} payments, {often} around day {day}, about {amount}. Last on {last}.<br>`seen.weekDay` {count} payments, {often} on {weekday}, about {amount}. Last on {last}.<br>`seen.changed` {count} payments, {often}. The price went from {before} to {after}. Last on {last}.<br>`price.says` {name} costs {new} instead of {old}, {count} times in a row.<br>`price.budget` Raise {budget} from {now} to {after}<br>`price.use` Use the new price<br>`price.used` Price changed<br>`price.asked` To-do added |
| sums, help, empty | `sum.start` In your accounts today<br>`sum.overdrawn` Overdrawn<br>`sum.in` Still to come in<br>`sum.out` Still to pay<br>`sum.end` On {day}<br>`sum.counts` This counts your cash and savings accounts together.<br>`sum.keep` You want to keep at least {amount}.<br>`sum.change` Change<br>`keep.title` What to keep<br>`keep.amount` Keep at least<br>`keep.help` CashFlux tells you when your cash and savings would fall below this.<br>`keep.save` Save amount<br>`keep.saved` Amount saved<br>`help.ask` Ask {name} for {new} instead of {day}<br>`help.gain` Your lowest point would be {amount} higher.<br>`help.none` No other due date would make a difference.<br>`help.subscriptions` Subscriptions, {amount} a month<br>`help.plan` Make a plan<br>`todo.call` Call {name} about the price<br>`todo.charging` Ask {name} why it still charges<br>`todo.day` Ask {name} to collect on {day}<br>`empty.title` See what is due before it leaves your account<br>`empty.text` Add your rent, your subscriptions and your pay. CashFlux tells you whether there is enough, day by day.<br>`empty.found` CashFlux found {count} payment that repeats / CashFlux found {count} payments that repeat<br>`empty.look` Look at them |

## 9. Missing
**Money first.** Four wrong figures found while reading, which this page would show: [#574](https://github.com/monstercameron/CashFlux/issues/574) a cancelled subscription still counts everywhere; [#576](https://github.com/monstercameron/CashFlux/issues/576) twice a year is tracked as quarterly, every four weeks as monthly; [#578](https://github.com/monstercameron/CashFlux/issues/578) payments entered for a later day are missing from the forecast; [#581](https://github.com/monstercameron/CashFlux/issues/581) the warning on Accounts and this forecast use different lists of what is due. `AccountShort` waits for the last one.

**`internal/kernel/recurring`**, beyond today's `Page`, most needed first. Queries also take a `context.Context` and return an `error`.
```go
Review() Review // a query of its own instead of a part of Page: it reads through all transactions. Gains Count int, without Weak and Dismissed
// Page gains Opening Opening; Needs []Need; Ahead []Stretch; Groups []ItemGroup; WeekStart time.Weekday; Empty, CanSearch bool
type Opening struct { Case Case; Until time.Time; Late int; Low, Short Balance; LowAfter, ShortAfter string; Keep money.Money; Missing []string }
	// Low is the lowest day; Short the first one below zero, its amount above zero. After: the largest bill of that day.
type Need struct { Kind NeedKind; ID, Name, Cause string; Amount kernel.Total; Day time.Time } // AccountShort, StillCharging
type Stretch struct { Kind StretchKind; Income string; From, To time.Time; Count int; ToPay kernel.Total; Dues []Due } // Late, UntilIncome, AfterIncome, Plain
type ItemGroup struct { Kind Kind; Regular; Items []Item } // also Paused and Cancelled; largest first
// Due gains Way PayWay (PayNow, PayAsk, PayTransfer); Ask, Dearer bool; AccountID, Account string; Missed int (later due dates that are open
// too); Left *money.Money (the balance of its day, on the last row of the day; nil with a filter); PaidOn time.Time; Over *money.Money (paid beyond the expected)
// View gains AccountID, BudgetID, Search string; Kind Kind. BudgetID "none" is what no budget counts.
// Agenda gains ByDay []AgendaDay{Day time.Time; Dues []Due; Balance *money.Money}, instead of Dues and Days
Item(id string) Detail // the id of an item or of a bill
type Detail struct { Item; Bill *Due; Ahead, Past []Due; Price *PriceRise; Stopped *Stopped; Charging *StillCharging; Since time.Time; Lowest *money.Money; GoalID, Goal string }
Choices() Choices // Accounts, Categories, Budgets []Choice{ID, Name, Currency string}; Companies []string; Base string
Export(view View) []byte // CSV: day, name, amount, currency
Later() []LaterDay // {ItemID, Name string; Day, New time.Time; Gain money.Money}, from the suggestions of billsched
SetKeep(amount money.Money) kernel.Receipt // zero keeps nothing
```
- `Payment` gains `Amount money.Money` (zero: as expected), `On time.Time` (zero: today) and `AccountID string`. Electricity is never the same twice; today the app books the expected amount, and the balance is off until somebody corrects it.
- `Draft.Amount` above zero, with `ComesIn bool`, so that the page never turns a sign. `MarkPaid(ctx, bills ...Bill)` with `Bill{ID string; Due time.Time}`, several with one Undo.
- Minimum payments of debts belong among the items of `DebtPayment` and in `Out`: they are in the forecast, but today not in "goes out".
- An item that is several payments behind counts once in the forecast. The kernel decided that (most people have paid and not said so), so the row has to say it: `Due.Missed`.
- `Found.Amount` in the currency of its account. It is converted to the household's and back when tracked: at $0.00644, ¥990 becomes $6.38 and then ¥991 (added to #535).
- **Shared parts:** all in KIT.md; `Record` is waited for. New, and the page works without it: `TrendOpts.Floor rx.Getter[*money.Money]` with `FloorName kit.Text`, a line for the amount to keep.
- **`pages.go`:** `"/subscriptions": "/recurring?view=all&kind=subscription"` is missing in `moved`.
- **Other pages:** Home links rows to `?open=<BillID>` and "Record payment" to `?pay=<BillID>`, as designed. Transactions reads `account` with `q`, To-do `title` with `open=new`, Debt `?open=<account id>`.
- **Widgets:** nothing new. Open already: [#214](https://github.com/monstercameron/GoWebFrameWidgets/issues/214) day marks of `Calendar` that follow the data, [#215](https://github.com/monstercameron/GoWebFrameWidgets/issues/215) its plural forms and first day of the week. Werks: nothing.

## 10. Built so far

The page in `internal/webui/pages/recurring` has sections 1 to 8, on the interface of section 9 as the kernel gives it now. It calculates nothing itself. Changed while building:

- **"Not this payment"** is offered for a payment that was matched, not for one the page booked itself. That one is taken back by deleting its transaction, which makes the date due again.
- **"Record payment"** has a switch, "Add it to your transactions". Without it the date only counts as paid, for example because the bank's list brings the payment later.
- From the first amount without an exchange rate on, no row shows what is left. The rows before it still do.

- **The showpiece** stands above the list in every view: the cash of the coming weeks as one line, with every payment on it as a mark, larger for a larger amount. Income stands on it too, with a mark that points up. The arrow keys read it day by day. "Open this day" opens a drawer with what is due, what is left at the end of the day, and the buttons to record it (`?open=day&due=YYYY-MM-DD`). The line stops at the first amount without an exchange rate and says why. With a filter it still counts everything, and says so.
- **Late payments** are three at first, then "Show 2 more late payments". The other groups show six rows and never cut a day in two, because the last row of a day says what is left after all of it.
- **"Costs more than last time"** is a panel beside the list, with three prices and a link to the rest.
- **A row and its day** on the line light each other up.
- **A payment on another day.** "Try a payment on another day" at the picture, or "Try another day" in the menu of a bill, puts a slider above the line. The line and its mark follow it at once, the plan stays behind as a lighter line, and one sentence says how much higher or lower the lowest point is. Only that sentence stands above the slider on a phone, in two lines at most, and the title names the trial and stays, so that the slider stays still under the finger; what else there is to say stands below it. The page says before and after that nothing is changed yet. "Move it" moves the payment; for one that cannot be moved, a to-do can be made of it. The three buttons have short names, so that they share one line on a phone and the picture stays in sight below the slider. The address keeps it: `?try=<bill id>&was=<due day>&on=<day tried>`.
- **Move, put back, leave out once.** They stand in the menu of a bill and of its next payment. "Move payment" asks for the day in a small form that names the first and last day allowed (`?move=<item id>`). A moved payment says from which day, one that is left out stays in the list and says so. Only the next payment can be moved, and the ones after it stay where they are. For a bill that is collected, the form adds that the biller has to be asked too.

Not in it yet:

- **The line of the amount to keep** as a line of its own in the picture. The answer says it in words.
