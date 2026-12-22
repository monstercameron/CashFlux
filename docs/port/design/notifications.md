# Notifications

Baseline: [pages/notifications.md](../pages/notifications.md). Issues: #389 (page), #390 (phone).

## 1. Question and kind

**What did the app notice, and must I do something about it now?** A **register**. On an ordinary day a person follows the bell, sees one line and leaves. On a bad day five alerts wait, and each has the button that settles it. So the list is grouped by how much an alert matters, and nothing here has to be tidied up: an alert goes by itself when its matter is settled.

Every week: settle an alert, or be reminded of it later. A few times a year: look for an old alert, change what raises them (in Settings).

**One inbox for everything (asked in #389)? No.** Each page keeps one meaning: *To-do* is what people decided to do, *Notifications* is what the app noticed, *Fix my finances* is a plan, the *review* belongs to Transactions. Home shows the worst of all of them. What is on Home is there because it is so today; hiding an alert here does not take it off Home.

## 2. The answer

From `Page.Groups` and `Page.Missing` (section 9). The member in the head rules it. Counts are of alerts, as in the headings of the list. The number is a `design.Figure`, `Bad` when urgent, otherwise `Plain`.

| State | Sentence |
| --- | --- |
| Urgent ones, several / one | **2** things need you now. / One thing needs you now: **Pay Electricity**. |
| … and others worth a look | … **6** more are worth a look. |
| Nothing urgent, several / one | Nothing is urgent. **3** things are worth a look. / Nothing is urgent. One thing is worth a look: **Everyday Checking is running low**. |
| Neither | Nothing needs you right now. |
| A rate is missing, after any of these | Some alerts may be missing, because CHF has no exchange rate. |
| History | No answer: it is a place to look something up. |

No attention entries: what needs a decision is the first group of the list, right below.

## 3. Wireframes (Monday, Dec 21)

```
PHONE, 360 px                          FURTHER DOWN                           AN ALERT (drawer from the bottom)
┌────────────────────────────────────┐ ┌────────────────────────────────────┐ ┌────────────────────────────────────┐
│ CashFlux                         🔔│ │ Good to know  2        Dismiss all │ │ Unusual charge at Comcast          │
│ Notifications [Everyone ▾]  More ▾ │ │ Your paycheck arrived  +$2,400.00 ⋯│ │ $189.99. Usually around $79.99.    │
│ 2 things need you now.             │ │   Noticed Friday                   │ │ [See transaction]  Dismiss  More ▾ │
│ 6 more are worth a look.           │ │                    See transaction │ │ Why you see this                   │
│ [ Now │ History ]                  │ │ Your week in review               ⋯│ │ A charge was far above what this   │
│ Urgent  2                          │ │   $2,400.00 came in, $612.40 out   │ │ merchant normally bills.           │
│ Pay Electricity          $96.00   ⋯│ │   Dec 14 to yesterday              │ │ Normally      Around $79.99        │
│   Due tomorrow   New               │ │                        Open report │ │ When noticed  This charge was      │
│                     Record payment │ │ Hidden for now  1  ▸               │ │               $189.99              │
│ Groceries is over budget $38 over ⋯│ │                                    │ │ Noticed       Friday               │
│   $438.00 of $400.00 spent         │ │ ┌ Going well ────────────────────┐ │ │ What raises alerts                 │
│                         Move money │ │ │ Emergency fund is fully saved  │ │ │                              Close │
│ Worth a look  6                    │ │ │ 5 budgets were kept in November│ │ └────────────────────────────────────┘
│ 4 balances are out of date        ⋯│ │ └────────────────────────────────┘ │ MENU ⋯
│                    Update balances │ │ Home Transactions Add Budgets More │ Remind me  Tomorrow
│ Everyday Checking is     $80.00   ⋯│ └────────────────────────────────────┘            In a week
│ running low                        │                                                   In a month
│   Below the $100.00 you set        │ HISTORY                                Mark as paid
│                         Move money │ [Search past alerts      ] [Filters]   Dismiss
│ Unusual charge at       $189.99   ⋯│ Pay Water              Dec 14
│ Comcast                            │ Large payment to IKEA  Dec 12
│   Usually around $79.99            │ …
│                    See transaction │ Show 20 more
└────────────────────────────────────┘

WIDE, from 56.25 rem
┌ rail ───┬──────────────────────────────────────────────────────────────────────────────────────────┐
│ …       │ Notifications                                                [Everyone ▾]    More ▾      │
│         │ 2 things need you now. 6 more are worth a look.                                          │
│         │ [ Now │ History ]                                                                        │
│         │ Urgent  2                                             ┌ Going well ─────────────────┐    │
│         │ Pay Electricity        $96.00  Record payment   ⋯     │ Emergency fund is fully     │    │
│         │   Due tomorrow   New                                  │ saved                       │    │
│         │ Groceries is over budget  $38 over  Move money  ⋯     │ 5 budgets were kept in      │    │
│         │   $438.00 of $400.00 spent                            │ November                    │    │
│         │ Worth a look  6                                       └─────────────────────────────┘    │
└─────────┴──────────────────────────────────────────────────────────────────────────────────────────┘
```

**48 to 56.25 rem**: one column, drawers from the right. **From 56.25 rem**: "Going well" stands beside the list (tracks 2:1; one column when there is none).

## 4. Parts

`Page(area notifications.API, do Commands) router.PageFunc`; `Commands` is in section 9.

| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Head | `design.Page` without `Main` and without `ViewOnly`. `Scope`: `design.MemberFilter`. `MoreFn`: Now has Dismiss all (when there are alerts), History has Clear history (when there is one); both have What raises alerts | `Members` | `Dismiss` with the ids of all groups shown, not of hidden ones; `ClearHistory`; `/settings?view=alerts` |
| View | `kit.Segmented`: Now, History | | `?view=history` |
| List | `design.Rows` with `Groups` Urgent, Worth a look, Good to know, Hidden for now; an empty one is left out. No `OnFold` for the first three | `Page.Groups`, `Page.Hidden` | |
| Good to know heading | `Group.Action` "Dismiss all", from two alerts on | the group's ids | `Dismiss` |
| Hidden for now | `Folded` until opened, until the page is left. Fact "Back tomorrow"; the button is "Show now" | `Alert.HiddenUntil` | `Wake` |
| A row | `Title` with `Href` `?open=<id>`; `Detail` the alert's `Body`, left out when it has a due day; `Facts`, in this order: due, days covered, noticed, For {name}, New | `Alert` | |
| Facts | "Due tomorrow"; late "Was due Dec 18" (`Bad`); a summary "Dec 14 to yesterday"; without either, "Noticed Friday"; "For Sam" from two members; "New" | `Due`, `Late`, `About.From`, `About.To`, `RaisedAt`, `MemberID`, `New` | |
| At the right edge | `Total` `Alert.Amount`: a bill, a charge, a balance, a paycheck (`Signed`, `Good`). A budget has `Reading` "$38 over" (`Bad`) or "$27 left" (`Watch`) | `Amount` | |
| The one button | the table below; always visible, on a phone below the text. A viewer who may not do it gets "Open", which leads to the record | `Kind`, `Page.CanEdit` | |
| Row menu ⋯ | heading Remind me: Tomorrow, In a week, In a month. Then Mark as paid (bills), Open to-do (to-dos), Dismiss | | `Snooze(1, 7 or 30)`, `do.MarkPaid`, `/todo?open=<id>`, `Dismiss` |
| Several of a kind | from three alerts of one kind on, but never among the urgent: one row "4 balances are out of date", without an amount. `Href` `?open=<kind>` opens a drawer with their rows (`Plain`), each with its own button and menu. The menu of the row acts on all: Remind me, Dismiss all {n} | `Entry` | |
| An alert | `design.Drawer`, `design.Record`. `Answer`: the amount and the body. `Main`: its button. `Actions`: Dismiss. `More`: the rest of the row menu. One section "Why you see this": `Why.Trigger`, then `widgets.Descriptions` `Inline` with Your setting, When noticed, Noticed, and the link What raises alerts | `Alert`, `Alert.Why` | |
| Going well | `design.Rows` in its own `design.Load`: three rows, `Group.More` "Show all"; absent when there are none | `Wins` | links |
| History | `design.Filters` with `Search`, `KeepSearch` and one filter "How much it mattered" (Any, Urgent, Worth a look, Good to know); `design.Rows`: title, the day as `Reading`; the title leads straight to the record, as there is nothing more to see here. `Group.More` "Show 20 more" raises `?show` | `History` | |

What the button says and where it leads:

| Kind | Button | Several of them |
| --- | --- | --- |
| `BillDue` | Record payment → `/recurring?pay=<bill id>&day=<due day>` | Open bills → `/recurring` |
| `BudgetOver` | Move money → `/budgets?cover=<id>` | always single, they are urgent |
| `BudgetNear` | Open budget → `/budgets?open=<id>` | Open budgets → `/budgets` |
| `BalanceOld` | Update balance → `/accounts?confirm=<id>` | Update balances → `/accounts?open=confirm` |
| `BalanceLow`, `Overdrawn` | Move money → `/accounts?open=transfer&to=<id>` | Open accounts → `/accounts` |
| `LargeCharge`, `UnusualCharge`, `Paycheck` | See transaction → `/transactions?open=<id>` | Show them → `?open=<kind>` |
| `TaskDue` | Mark as done: `do.CompleteTask`, message "To-do done" | Open to-dos → `/todo` |
| `Summary` | Open report → `/reports?from=<day>&to=<day>` | never several |
| `BackupDue` | Make a backup → `/settings?view=data` | never several |
| `RateMissing` | Add rate → `/settings?view=currencies` | Add rates → the same |
| `Posted` | none; the drawer shows the text | none |

**Seen or new.** While `Page.Unseen` is not 0 the page calls `Visit`, without a message. The first `LastVisit` it got goes along as `View.Since`, so "New" stays until the page is left. On the very first visit nothing is marked.

**Focus**: `design.Rows` moves it to the same control of the next row when a row goes, else to the row before, else to the heading. A closed drawer gives it back to the row. Settling or dismissing from the drawer closes it.

## 5. States

- **Loading**: eight lines. **Failed**: `design.Load`; what was loaded stays. Going well fails by itself.
- **Nothing now**: the answer says it. Below, a compact `EmptyState`: "No alerts", "You will read here when a bill is due, a budget runs out or a charge looks unusual.", with What raises alerts. Going well and Hidden for now still show. With a member chosen: "No alerts for Sam", "Show everyone".
- **Empty history** and **nothing matches**: a sentence each; the second offers "Clear filters".
- **View-only**: alerts are not records, so viewers remind, dismiss and clear like everyone. They get no Record payment, Move money, Update balance, Mark as paid, Mark as done, Make a backup or Add rate. The line "You can look at this page, but not change it" would be wrong here and is left out.
- **Conflict**: no forms, so none. Undo refuses when somebody changed the alerts since, and says so.
- **Gone**: an address whose alert was settled or dismissed (often from a phone's notification) opens a drawer with "This alert is settled", "Past alerts are in the history" and the button "Open history". Not `design.Gone`, which says that something was removed.
- **Partial**: the last sentence of section 2. It stays when the alert about the rate was dismissed.

## 6. What changed

| Before | Now |
| --- | --- |
| Tabs Needs you, Watching, History | One list in three groups, and History. Nobody has to guess which tab holds what |
| Critical, warning, info | Urgent, Worth a look, Good to know. As headings; no sign or badge on each row |
| Summary with three figures and a changing main action | The sentence, and the count in each heading |
| Filter by severity | The groups. Kept as a filter in History |
| Read and unread, one or all; new since the last visit | One mark, "New". Two marks for one question confused more than they told, and keeping an alert for later is what "Remind me" does. `SetRead` goes |
| Snooze; a snoozed alert could not be seen or woken | Remind me; "Hidden for now" shows them, with "Show now" |
| Dismiss; Undo in a banner | Dismiss, with Undo in the message |
| Clear all asks first, and takes snoozed ones too | Dismiss all, without a question, with Undo. It takes what the page shows for the chosen member and leaves hidden ones |
| Mark updated, on the spot | "Update balance" shows the balance and has "Still right" there. Confirming a figure one cannot see made old balances look checked |
| Mark paid | In ⋯, for a payment the bank has already made. The button is "Record payment", as on Home, because it books the money |
| Opening an alert marks it read and leaves the page | The title shows why; the button leads on. A charge opens itself, not a search for the shop |
| First 12, "show more" | All: there are at most 50, and equal ones share a row |
| "Why this fired" folded in every row | In the drawer |
| Recent wins above the alerts; new ones marked once | "Going well", after or beside the alerts, without praise. The mark goes: it vanished before most people saw it. Each win leads to its page |
| Search in titles; clear history | The same, in History, with Undo |
| Links a household could change in stored data | Dropped: there was never a screen for it, and each kind has one right place |
| Bell with a list of five and "mark seen" | A number on the bell; a press opens this page, which shows the same at once |
| Card on Home | Home's own attention entries, and the number on the bell |

Bulk selection, as in To-do, is left out on purpose: at most 50 alerts, equal ones in one row, and "Dismiss all" where the pile grows. Alert settings, quiet hours, "Test this rule" and the browser's permission stay with Settings.

## 7. Addresses and keys

`/notifications` with `member=<id>`, and for the history `view=history`, `q`, `level=critical|warning|info`, `show=<n>` (rows, from 20). Drawers: `open=<alert id>`, `open=<kind>`. Alert ids contain "@" and ":" and are escaped. `/notifications/needs`, `/notifications/watching` and `/notifications/live` lead to `/notifications`, `/notifications/history` to `?view=history`.

`/` goes to the search in History. In a list, arrows, Home and End move between titles, Enter opens. `Esc` closes the drawer. There is no `n`: nobody adds an alert.

## 8. Copy

Keys start with `web.notifications.`. Plural forms are written one / other.

| About | Key and text |
| --- | --- |
| page | `title` Notifications<br>`view` View<br>`view.now` Now<br>`view.history` History<br>`settings` What raises alerts<br>`all` Dismiss all<br>`clear` Clear history |
| answer | `answer.urgent` One thing needs you now: {alert}. / {count} things need you now.<br>`answer.also` {count} more is worth a look. / {count} more are worth a look.<br>`answer.look` Nothing is urgent. One thing is worth a look: {alert}. / Nothing is urgent. {count} things are worth a look.<br>`answer.none` Nothing needs you right now.<br>`answer.partial` Some alerts may be missing, because {currencies} has no exchange rate. / Some alerts may be missing, because {currencies} have no exchange rate. |
| groups | `group.critical` Urgent<br>`group.warning` Worth a look<br>`group.info` Good to know<br>`group.hidden` Hidden for now |
| facts | `fact.due` Due {day}<br>`fact.late` Was due {day}<br>`fact.range` {first} to {last}<br>`fact.noticed` Noticed {day}<br>`fact.for` For {name}<br>`fact.new` New<br>`fact.back` Back {day}<br>`over` {amount} over<br>`left` {amount} left |
| several of a kind | `many.bill` {count} bills are coming up<br>`many.near` {count} budgets are nearly used up<br>`many.old` {count} balances are out of date<br>`many.low` {count} accounts are running low<br>`many.large` {count} large payments<br>`many.unusual` {count} charges look unusual<br>`many.paycheck` {count} paychecks arrived<br>`many.task` {count} to-dos are coming up<br>`many.rate` {count} currencies have no exchange rate |
| buttons | `do.pay` Record payment<br>`do.bills` Open bills<br>`do.move` Move money<br>`do.budget` Open budget<br>`do.budgets` Open budgets<br>`do.balance` Update balance<br>`do.balances` Update balances<br>`do.accounts` Open accounts<br>`do.transaction` See transaction<br>`do.show` Show them<br>`do.done` Mark as done<br>`do.todo` Open to-do<br>`do.todos` Open to-dos<br>`do.report` Open report<br>`do.backup` Make a backup<br>`do.rate` Add rate<br>`do.rates` Add rates<br>`do.open` Open<br>`do.paid` Mark as paid<br>`do.wake` Show now<br>`do.dismiss` Dismiss<br>`do.dismissAll` Dismiss all {count} |
| remind me | `remind` Remind me<br>`remind.day` Tomorrow<br>`remind.week` In a week<br>`remind.month` In a month |
| messages | `did.hidden` Alert hidden until {day} / {count} alerts hidden until {day}<br>`did.woken` Alert is back in the list<br>`did.dismissed` Alert dismissed / {count} alerts dismissed<br>`did.paid` Marked as paid<br>`did.done` To-do done<br>`did.cleared` History cleared |
| an alert | `body` {text}<br>`body.amount` {amount}. {text}<br>`why` Why you see this<br>`why.setting` Your setting<br>`why.usual` Normally<br>`why.seen` When noticed<br>`why.noticed` Noticed<br>`gone.title` This alert is settled<br>`gone.text` Past alerts are in the history.<br>`gone.open` Open history |
| going well | `wins` Going well<br>`wins.all` Show all<br>`wins.goal` {goal} is fully saved<br>`wins.worth` Your net worth passed {amount}<br>`wins.days` {count} day without spending / {count} days without spending<br>`wins.kept` {count} budget was kept in {month} / {count} budgets were kept in {month} |
| history | `search` Search past alerts<br>`level` How much it mattered<br>`level.any` Any<br>`matches` Show {count} alert / Show {count} alerts<br>`more` Show 20 more |
| nothing there | `empty.title` No alerts<br>`empty.text` You will read here when a bill is due, a budget runs out or a charge looks unusual.<br>`empty.member` No alerts for {name}<br>`empty.everyone` Show everyone<br>`history.empty` No past alerts yet.<br>`none.title` No past alert matches<br>`none.clear` Clear filters |

Wins lead to `/goals?open=<id>`, `/networth` and `/budgets?month=2026-11`; days without spending lead nowhere. Titles, bodies and reasons of alerts are the kernel's, in `internal/i18n`, shown with `design.Wording`; an alert without a key shows its stored text.

## 9. Missing

**9a. `notifications.API`**, most important first. Before the list can be built:

```go
type Kind string // BillDue BudgetOver BudgetNear BalanceOld BalanceLow Overdrawn LargeCharge UnusualCharge Paycheck TaskDue Summary BackupDue RateMissing Posted
Page(ctx context.Context, view View) (Page, error)
type View struct { MemberID string; Since time.Time }
type Page struct {
	Groups []Group; Hidden []Alert // most severe first, empty ones left out; hidden ones by the day they come back
	Missing []string               // currencies without a rate that alerts need, also when that alert was dismissed
	Unseen int                     // alerts since the stored last visit, whatever Since says
	LastVisit, Today time.Time; Members []Member; CanEdit bool
}
type Group struct { Severity Severity; Count int; Entries []Entry } // Count is of alerts
type Entry struct { Kind Kind; Alerts []Alert }                     // several from three of a kind on, never in Critical
// Alert gains Kind Kind; Amount *money.Money (the bill, charge, pay or balance as of today, in its own currency; for a budget what it
// is over by or has left); Late, New bool; HiddenUntil time.Time.
type About struct { ID string; Day, From, To time.Time } // bill, budget, account, transaction or to-do; due day; days of a summary
Wake(ctx context.Context, ids ...string) (kernel.Receipt, error) // ends Snooze
// Search gains Limit int; History gains Found int; Past gains Kind and About. Win gains GoalID string and Month time.Time.
```

With the old screen go `Lens`, `Tab`, `Counts`, `Unread`, `RuleID`, `Link`, `Action`, `SetRead`, `DismissAll`, `Restore` and the stored routes.

- **Wrong today**: a late bill loses its alert the day after it was due (#544, money). A low balance and "last week" keep the figures of an earlier day (#545, money).
- An account below zero is critical, "{account} is overdrawn", as on Home and Accounts. A new summary replaces the one before.
- A budget or account that belongs to a member passes its owner on to the alert, as to-dos do. Today the filter shows it for everybody.
- **Wording**, `internal/i18n`: `notify.billTitle` "Pay %s" ("is due soon" is wrong once it is late); `notify.budgetOverBody` and `budgetNearBody` "%s of %s spent"; `notify.largeTitle` "Large payment to %s" with the body "More than the %s you set" (it is compared with a limit, not with what is usual); `notify.unusualBody` "Usually around %s"; `notify.lowBalTitle` "%s is running low", body "Below the %s you set"; `notify.staleTitle` "%s has an old balance"; `notify.paycheckTitle` "Your paycheck arrived"; `notify.digestBody` and `digestBodyMonthly` "%s came in, %s went out". Amounts below zero with a minus, not in parentheses.

**9b. The shell**

- *The number on the bell.* `func Frame(alerts notifications.API) router.LayoutFunc`; `bar` reads `design.Read(ctx, alerts.Bell)`, which loads again after every commit. Around the button `widgets.Badge` with `Anchor`, `Count` from `Bell.New`, `HideZero`, `Max: 9`, `BadgeSolid`, `ToneDanger` when `Bell.Critical` is not 0. `Bell.New` is the number of unread ones: alerts that need the person and came since the last visit to this page; good-to-know ones do not count. Opening the page calls `Visit`, and the number goes by itself. The name of the button is a plural message: `web.nav.notifications.new` "Notifications, {count} new one" / "Notifications, {count} new ones", or "Notifications" at 0. Not a live region: the message below already speaks. A failed query shows no number. The same count can go to `device.SetAppBadge`.
- *Who checks.* The kernel says `Check` "can run after every change and on a timer", and nobody runs it in the new interface; without it an alert stays after "Mark as done". Asked for beside `design.Commits`: `func WatchAlerts(ctx context.Context, area notifications.API)`, called once by `webui.New`. It runs `Check` at the start, after every commit that is not its own (one at a time, the last one wins), just after midnight and when the window becomes visible.
- *Saying so.* For `Raised.New`, one message: the title, or "{count} new alerts", with "Open" → `?open=<id>` or the page. None while a message with Undo is up, after an Undo, on `/notifications` itself, or when `Raised.Quiet`. The browser's own notifications use `web/device` and lead to `/notifications?open=<id>` (#390).

**9c. Wiring** in `pages.go`: `type Commands struct { CompleteTask func(context.Context, string) (kernel.Receipt, error); MarkPaid func(ctx context.Context, billID string, due time.Time) (kernel.Receipt, error) }`, from `host.Tasks.Complete` and `host.Recurring.MarkPaid`; and the four old addresses in `moved`.

**9d. Other pages**: `/recurring` reads `pay=<bill id>` with `day`; a bill id is `recurring:<item>` or the id of an account with a minimum payment. `/settings` has `view=alerts`, `view=data` with the backup, and `view=currencies`. `/reports` reads `from` and `to`. `/transactions` reads `open=<id>`.

**9e. Libraries**: Widgets has all parts. Werks: [#217](https://github.com/monstercameron/GoWebFrameWerks/issues/217) a notification shown through the service worker cannot open an address, so on Android it leads to Home until that is solved.
