# Activity

Baseline: [pages/activity.md](../pages/activity.md). Issues: #437 (page), #438 (phone).

## 1. Question and kind

**What changed, who did it, and can I take it back?** A **register**. On an ordinary day somebody looks at what the other members did. On a bad day a figure looks wrong, or something is gone, and they want to find the change and reverse it without breaking what came after. So every change says who and when, and undoing one first shows what it will do.

Every week: glance at today, undo one change. A few times a year: look something up by name, follow the history of one record.

**What this page adds to Undo.** Everywhere else Undo is a button in the message, for 8 seconds, for the last change only. Here:

- it still works after the message or a reload, on another device, and for changes of other members, rules, imports and the assistant;
- it reverses the change it stands on, and nothing else without saying so. If later changes depend on it, they are listed and go with it, after a press on "Undo 3 changes";
- it shows first what goes back and what the balances will be, and says why when it is not possible;
- an undo is a change of its own in the list. The one it reversed says "Undone by Alex" and can be put back.

## 2. The answer

From `Page.Opening`. The member in the head rules it, the filters do not. Counts are `design.Figure`, tone `Plain`: many changes are neither good nor bad.

| Case | Sentence |
| --- | --- |
| `OnlyYou` | You made **4** changes today. |
| `OnlyOne`, one other member | Alex made **2** changes today. |
| `Mixed`, `Others` | **6** changes were made today, **4** of them by you. / **6** changes were made today, none of them by you. |
| `Quiet` | Nothing has changed since Friday. With a member: Alex has changed nothing since Dec 18. |
| `Never`, with a member who has changed nothing | Alex has not changed anything yet. |
| One record (`?budget=<id>` and the like) | Groceries has changed **3** times. The last time was today. Link: "Show all changes" |
| No history at all | No answer; the empty view speaks. |

No attention entries: nothing here waits for a decision.

## 3. Wireframes (Monday, Dec 21; the reader is Priya)

```
PHONE, 360 px                          A CHANGE  ?open=<id>                   UNDO  ?undo=<id>
┌────────────────────────────────────┐ ┌────────────────────────────────────┐ ┌────────────────────────────────────┐
│ CashFlux                         🔔│ │ Groceries                          │ │ Undo: Groceries                    │
│ Activity     [Everyone ▾]  More ▾  │ │ Alex did this today at 2:05 PM.    │ │ Groceries goes back to how it was. │
│                                    │ │ [Undo]  Open the budget            │ │ 1 later change depends on it and   │
│ 6 changes were made today,         │ │ ────────────────────────────────── │ │ will be undone too.                │
│ 4 of them by you.                  │ │ What changed                       │ │ [Undo 2 changes]                   │
│ [Search and filter]                │ │ Amount    $600.00, was $550.00     │ │ ────────────────────────────────── │
│ Today  6                           │ │ Note      Holidays, was empty      │ │ What goes back                     │
│ Groceries                          │ │ ────────────────────────────────── │ │ Amount    $550.00, now $600.00     │
│   Budget changed                   │ │ Later changes                      │ │ Note      empty, now Holidays      │
│   Alex   2:05 PM                   │ │ Groceries                          │ │ ────────────────────────────────── │
│   Amount: $600.00, was $550.00     │ │   Money moved   You   2:40 PM      │ │ Also undone                        │
│                               Undo │ │                              Close │ │ Groceries                          │
│ Whole Foods                        │ └────────────────────────────────────┘ │   Money moved   You   2:40 PM      │
│   Transaction added                │                                        │                              Close │
│   You   1:12 PM                    │  UNDO OF A TRANSACTION                 └────────────────────────────────────┘
│   Amount: −$84.20                  │  Whole Foods will be removed.
│                               Undo │  [Undo this change]
│ Cancel the gym trial               │  Balances after this
│   To-do done                       │  Everyday checking         $1,288.70
│   You   9:02 AM   Undone by Alex   │    Now $1,204.50
│                           Put back │
│ Yesterday  2                       │
│ …  [Show older changes]            │
│ Home Transactions Add Budgets More │
└────────────────────────────────────┘

WIDE, from 56.25 rem
┌ rail ────┬────────────────────────────────────────────────────────────────────────────────────┐
│ …        │ Activity                                                   [Everyone ▾]   More ▾    │
│ Activity │ 6 changes were made today, 4 of them by you.                                       │
│          │ [Search by name          ] [Filters]                                               │
│          │ Today  6                                                                           │
│          │ 12 transactions                                                              Undo  │
│          │ Transactions changed                                                               │
│          │ By a rule   11:30 AM                                                               │
└──────────┴────────────────────────────────────────────────────────────────────────────────────┘
```

A wide window adds the search field on the page, buttons beside the title and drawers from the right. There is no second column: the list is the page.

## 4. Parts

| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Head | `design.Page` without `Main`. `Scope`: `design.MemberFilter`. `ViewOnly`. `MoreFn`: "Restore points" → `/settings?view=data` | `Members`, `CanEdit` | `?member` |
| Answer | `design.Opening`, `Say`, `SayCount`; `Links` "Show all changes" when one record is shown | `Opening` | clears the record |
| Search, filter | `design.Filters`: `Search`; About; How (By hand, Rules and workflows, Assistant, Import, By itself); When (Any time, Today, Last 7 days, Last 30 days); `Matches` | `Matching` | address |
| List | `design.Rows` with one `Group` per day, `Count`, no folding, no `Selection`. Title Today, Yesterday, else `design.Day` | `Days` | |
| Row | `Title` the name of the record, "Whole Foods and 2 more", or "12 transactions"; `Href` `?open=<id>`. `Detail` what happened. `Facts`: who, time, "Undone by Alex". `Note` the first field, "Amount: $600.00, was $550.00", and when there are more, "and 2 more". No `Total`: an amount at the right edge is money in or out elsewhere, and these do not add up | `Row` | |
| Undo | `Row.Actions`, one button: "Undo" when `Row.State` is `Possible`, "Put back" when it is `Undone` and `Row.PutBackID` is set. Otherwise none | `Row.State` | `?undo=<id>` |
| More days | `Group.More` on the last day: "Show older changes" | `HasOlder` | `?show=100`, 50 more each time, replacing the entry in the history |
| A change | `design.Drawer`, `design.Record`. `Answer`: who and when; then who undid it, or why it cannot be undone. `Main` "Undo" or "Put back". `Actions`: "Open the budget" and so on, left out when the record is gone. `Sections`: What changed (`widgets.Descriptions`), Also changed (records beyond the first, `design.Rows` `Plain`, 20 at most and a line with the rest), Later changes to the same record (`design.Rows` `Plain`, newest first, titles lead to `?open`) | `Change(id)` | `?undo=<id>` |
| Undo | `design.Drawer`, `design.Record`. `Answer`: what will happen, what else goes with it, statements that open again, balances typed in since. `Main` "Undo this change", "Undo 3 changes" or "Put it back"; red (`kit.Danger`) never, since it can be put back. `Sections`: What goes back (`widgets.Descriptions`), Also undone (`design.Rows` `Plain`), Balances after this (`design.Rows` `Plain`: account, "Now $1,204.50", `Total` after; for a debt `Reading` "You owe $540.20") | `Plan(id)` | `Undo(id, plan.Stamp)` through `design.Command`; the message has Undo as everywhere |

**Why a drawer and not at once.** The change may be days old and somebody else's. The drawer is the confirmation #438 asks for, as on Duplicates; there is no dialog on top of it. **Links out**: `/transactions?open=<id>`, `/accounts?open=<id>`, `/budgets?open=<id>`, `/goals?open=<id>`, `/todo?open=<id>`, `/events?open=<id>`, `/recurring?open=<id>`; other kinds lead to their page. **Links in**: a record's drawer may offer "History", `/activity?transaction=<id>` and the like. That replaces the History panel of a transaction. An import and the assistant's receipts link to `/activity?open=<id>`, the change they mean.

**Focus**: a closed drawer gives it back to the row. After an undo it goes to the same row's button, which now reads "Put back", or to the title when there is none.

## 5. States

- **Loading**: `design.Load`, `Lines` 8. Filters and older days keep the old rows until the new ones are there. Drawers wait (`DrawerOpts.Ready`).
- **Empty**: "Nothing has changed yet". Changes appear here as the household works. No button: there is nothing to start here.
- **Nothing matches**: "No change matches", with "Clear filters". It searches the whole history, not only what was shown.
- **Failed**: list and drawer fail on their own, with "Try again". A history that cannot be read never looks empty.
- **View-only**: everything can be read; no "Undo" or "Put back". `?undo=<id>` opens `?open=<id>`.
- **Not possible any more**, in the drawer, one sentence each: `Undone`; `TooOld`, the values are no longer kept; `Fixed`, such as a restored backup; `Older`, recorded by an earlier version, text only; `OwnerOnly`, changes to members; `Blocked`, a rule of the books forbids it, in the words of its problem code.
- **Conflict**: something changed between looking and pressing. Nothing is undone; the drawer reads the plan again and says "This changed meanwhile. Look at it again." (`RunOpts.Conflict`).
- **Gone**: an unknown id shows `design.Gone`.
- **Partial**: a balance that cannot be worked out is left out of the section, with "The balance of Travel fund cannot be worked out". There are no totals, so no exchange rates. **Offline** works; changes of another device appear when it syncs, at the time they were made.

## 6. What changed

| Before | Now |
| --- | --- |
| "Changes on record: 50", Shown, By you, By others | The answer, and the count of each day. The first was the limit of the page |
| "Most recently: …"; Undo available: Yes; Undo on the first row only | The first row; a button on every change that can be undone |
| "Can be rolled back to the snapshot …", "No snapshot …" on each row | **Dropped.** Undo reverses the one change, so nobody needs a snapshot for it. Restore points stay in Settings, linked under More |
| "Recalculated: net worth · safe to spend · …" | **Replaced** by "Balances after this" with real amounts. The old list was nearly the same for every payment |
| List made up from transactions and to-dos when the log is empty | **Dropped**, which answers the question of #437: every command records its own entry. The list also claimed what never happened (#597) |
| Filter by 7 types | About, with every kind of record. Tasks are To-dos; Members and settings are Household |
| Five fields and "+3 more changes"; entries without a date | One field in the row, all in the drawer; at the end, under "No date" |
| Actor at the right; "Updated · transaction", "Updated a transaction" | The member's name, or the rule, workflow, import or assistant in words ("System" is "By itself"); the record's name and "Transaction changed" |
| History of a transaction with 7, 30, 90 days and all time | `/activity?transaction=<id>`, with the filter When |

New: search by name, filters for who, how and when, the time of day, putting back, a link to a change. **Left out on purpose**: changes to a member's own view (tiles, folded groups, alerts read) are not changes to the household's records, and are not listed.

## 7. Addresses and keys

`/activity` with `member=<id>`, `q`, `about=payment|account|bill|budget|goal|todo|category|document|household|other`, `through=hand|rule|assistant|import|app`, `days=1|7|30`, `show=<n>`, and for the history of one record `transaction`, `account`, `budget`, `goal`, `event` or `category` with its id. `payment` is the word To-do uses for transactions. One drawer: `open=<change id>`, `undo=<change id>` or `undo=last`, the newest change of the person using the app that can be undone. After an undo the drawer closes. `undo=last` is what Ctrl+Z may open on every page, outside a text field, so that nothing is reversed unseen; that key belongs to the shell (section 9).

`/` goes to the search. In the list the arrow keys, Home and End move between titles, Enter opens, Tab reaches the button. `Esc` closes the drawer. Buttons are named with their record, "Undo: Groceries, Budget changed". The group heading is a heading, so a screen reader can jump by day.

## 8. Copy

`internal/webui/pages/activity/copy.go` and `copy_changes.go`. Keys start with `web.activity.`. Plural forms are written one / other.

| About | Key and text |
| --- | --- |
| page | `title` Activity<br>`list` Changes<br>`more.restore` Restore points<br>`older` Show older changes<br>`day.today` Today<br>`day.yesterday` Yesterday<br>`day.none` No date |
| answer | `answer.you` You made {count} change today. / You made {count} changes today.<br>`answer.one` {name} made {count} change today. / {name} made {count} changes today.<br>`answer.mixed` {count} change was made today, {mine} of them by you. / {count} changes were made today, {mine} of them by you.<br>`answer.others` {count} change was made today, not by you. / {count} changes were made today, none of them by you.<br>`answer.quiet` Nothing has changed since {day}.<br>`answer.quietOne` {name} has changed nothing since {day}.<br>`answer.never` {name} has not changed anything yet.<br>`answer.record` {name} has changed {count} time. That was {day}. / {name} has changed {count} times. The last time was {day}.<br>`answer.all` Show all changes |
| filters | `search` Search by name<br>`about` About<br>`about.all` Everything; `.payment` Transactions; `.account` Accounts; `.bill` Bills & recurring; `.budget` Budgets; `.goal` Goals; `.todo` To-dos; `.category` Categories and rules; `.document` Documents and files; `.household` Household and settings; `.other` Anything else<br>`through` How<br>`through.all` Any way; `.hand` By hand; `.rule` Rules and workflows; `.assistant` Assistant; `.import` Import; `.app` By itself<br>`when` When<br>`when.any` Any time; `.today` Today; `.days` Last {count} days<br>`matches` Show {count} change / Show {count} changes |
| row | `row.more` {name} and {count} more<br>`row.undo` Undo; `.back` Put back<br>`row.undoName` Undo: {name}, {what}; `.backName` Put back: {name}, {what}<br>`row.you` You<br>`row.gone` Somebody who left<br>`row.rule` By a rule; `.workflow` By a workflow; `.assistant` {name}, with the assistant; `.import` {name}, from a file; `.app` By itself<br>`row.undone` Undone by {name}; `.undoneYou` Undone by you<br>`row.set` {field}: {value}<br>`row.was` {field}: {value}, was {before}<br>`row.wasMore` {field}: {value}, was {before}, and {count} more |
| what happened | `added.<kind>`, `changed.<kind>`, `removed.<kind>`, each with a form for one and for several: "Transaction added / Transactions added", and so on for Account, Bill, Budget, Goal, To-do, Event, Category, Rule, Workflow, Document, File, Member, Setting, Page, Exchange rate, Record (`other`) |
| in words of their own | `did.<command>`, used instead when it is there, in the words the message of that page uses: `accounts.archive` Account archived; `accounts.restore` Account in use again; `accounts.set-balance` Balance updated; `accounts.confirm-balances` Balance confirmed; `accounts.transfer` Money moved; `accounts.set-cleared` Checked against the statement; `accounts.finish-reconciliation` Matched with the statement; `accounts.reopen-reconciliation` Match opened again; `accounts.adjust-to-statement` Adjusted to the statement; `budgets.cover` Money moved; `budgets.raise` Allowed to spend more; `budgets.release` Lowered to what was spent; `tasks.complete` To-do done; `tasks.reopen` To-do reopened; `tasks.reschedule` To-do moved; `tasks.assign` To-do handed over; `tasks.prioritize` Priority changed; `events.tag` Added to an event; `events.untag` Taken out of an event; `recurring.match` Matched with a payment<br>`did.undo` An earlier change undone; `did.redo` An undone change put back |
| fields | `field.amount` Amount; `.day` Day; `.name` Name; `.payee` Payee; `.category` Category; `.split` Split; `.account` Account; `.to` To; `.member` For; `.note` Note; `.tags` Tags; `.cleared` Checked; `.reports` In reports; `.limit` Amount; `.period` Starts again; `.target` Target; `.by` Reach it by; `.due` Due; `.repeats` Repeats; `.priority` Priority; `.done` Done; `.balance` Balance; `.opening` Opening balance; `.rate` Interest rate; `.exchange` Exchange rate; `.creditLimit` Credit limit; `.minimum` Minimum payment; `.archived` Archived; `.currency` Currency; `.role` Role<br>`value.none` empty; `.yes` yes; `.no` no |
| a change | `open.by` {name} did this {day} at {time}.<br>`open.you` You did this {day} at {time}.<br>`open.rule` A rule did this {day} at {time}.; `.workflow` A workflow did this {day} at {time}.; `.assistant` The assistant did this for {name} {day} at {time}.; `.import` {name} brought this in from a file {day} at {time}.; `.app` CashFlux did this by itself {day} at {time}.<br>`open.undone` {name} undid it {day} at {time}.; `.undoneYou` You undid it {day} at {time}.<br>`open.old` It is too old to undo. What it changed is still here.<br>`open.fixed` This cannot be undone.<br>`open.before` It was recorded by an earlier version of CashFlux, which kept no values to go back to.<br>`open.owner` Only the owner can undo this.<br>`open.fields` What changed; `.also` Also changed; `.rest` and {count} more; `.later` Later changes<br>`open.other` {count} other detail / {count} other details<br>`go.transaction` Open the transaction; `.account` Open the account; `.bill` Open the bill; `.budget` Open the budget; `.goal` Open the goal; `.todo` Open the to-do; `.event` Open the event; `.page` Go to its page |
| undo | `undo.title` Undo: {name}; `.titleBack` Put back: {name}<br>`undo.removes` {name} will be removed. / {count} records will be removed.<br>`undo.returns` {name} will be back. / {count} records will be back.<br>`undo.restores` {name} goes back to how it was. / {count} records go back to how they were.<br>`undo.also` {count} later change depends on it and will be undone too. / {count} later changes depend on it and will be undone too.<br>`undo.statement` The statement of {day} for {account} has to be matched again.<br>`undo.byHand` The balance of {account} was typed in after this. Check it afterwards.<br>`undo.changed` This changed meanwhile. Look at it again.<br>`undo.last` There is nothing of yours to undo.<br>`undo.do` Undo this change / Undo {count} changes; `.back` Put it back<br>`undo.fields` What goes back; `.field` {value}, now {now}<br>`undo.with` Also undone<br>`undo.balances` Balances after this; `.now` Now {amount}; `.owe` You owe {amount}; `.oweNow` You owe {amount} now; `.unknown` The balance of {account} cannot be worked out.<br>`undo.done` Change undone / {count} changes undone; `.doneBack` Change put back |
| nothing there | `empty.title` Nothing has changed yet<br>`empty.text` When somebody adds, changes or removes something, it appears here, and can be undone.<br>`none.title` No change matches<br>`none.clear` Clear filters |

## 9. Missing

**9a. The core of the kernel** (the coordinator's). The page stands on these; none exists yet.

```go
// Entry is written in the same commit as the changes it describes, by the core and not by an area.
type Entry struct { ID, Command string; At time.Time; MemberID, MemberName string; Cause Cause; Needs Access; Changes []Change; Undoes []string }
type Cause string // "" by hand, "rule", "workflow", "assistant", "import", "app"
func Through(ctx context.Context, cause Cause) context.Context // for rules, workflows, the assistant, imports and upkeep
// Receipt gains EntryID string. Kernel.Undo records an entry too, with Undoes, so the message's Undo is in the list.
```

- **Undo has to look at records that point to what it removes.** `Kernel.Undo` compares only the records of the change. Within 8 seconds that is enough. Undoing an account that was added last week would leave its transactions without an account. The plan adds later changes that refer to a removed record, or refuses.
- A change recorded by sync keeps the id, member and time of the device that made it. The core must not record it a second time. Never in an entry: keys, passcodes, sign-in data. The page only shows fields the area names, so an unknown one counts as "1 other detail".
- **How long**: proposed 12 months for the entries and 90 days for the values, oldest first. An import of 5,000 rows keeps its values once. The coordinator decides, and `TooOld` follows it. Entries of earlier versions stay, as `Older`, with their text as `Row.Name`. Amounts stored as raw data are read back as money (#593).

**9b. `activity.API`**

```go
Page(ctx context.Context, view View) (Page, error)
Change(ctx context.Context, id string) (Change, error)
Plan(ctx context.Context, id string) (Plan, error)      // id "last": the newest of the active member that can be undone, else ErrNotFound
Undo(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error) // also puts back: undoing an undo. ErrConflict when the plan is no longer the one shown

type View struct { MemberID, Search string; About About; Cause CauseGroup; Days int; Record *Ref; Count int } // whole days until Count rows are there; 0 is 50
type Page struct { Today time.Time; CanEdit bool; Members []Person; Opening Opening; Days []Day; Matching int; HasOlder bool }
type Opening struct { Case Case; Count, Mine int; Person Person; Since time.Time; Record string } // OnlyYou OnlyOne Mixed Others Quiet Never OneRecord Empty
type Day struct { Day time.Time; Rows []Row } // the household's day; the zero day is last
type Row struct { ID, Command string; At time.Time; By Person; Cause kernel.Cause; Action Action; Kind Kind; Name string; Records int; First *Field; Fields int; State State; UndoneBy *Person; PutBackID string }
type Person struct { ID, Name string; You bool }
type Ref struct { Kind Kind; ID string }
type Field struct { Key string; Now, Before any } // money.Money, money.Rate, time.Time for a day, int, bool or string; nil is empty
type Change struct { Row Row; Open *Ref; Fields []Field; OtherFields int; Records []Item; MoreRecords int; UndoneAt time.Time; Later []Row }
type Item struct { Action Action; Kind Kind; Name string; First *Field }
type Plan struct { Stamp kernel.Stamp; Row Row; Action Action; Fields []Field; Also []Row; Balances []Balance; Unknown []string; Statements []Statement; Problem *kernel.Problem }
type Balance struct { AccountID, Account string; Now, After money.Money; Owed, ByHand bool } // today's balance, by the function every page uses. Owed: the amounts are what is owed, not negative. ByHand: typed in after the change
type Statement struct { Account string; Day time.Time }
```

`Also` is every later change, not yet undone, that touched the same records or refers to a removed one, followed to the end. `Undo` reverses all of them in one commit, newest first, as one entry. `Row.Kind` and `Name` are those of the first record the command staged, `Records` counts that kind. Commands that need only `EditOwn` are not listed.

*Later*: a run of the same command by the same person within five minutes as one row. Matching a statement ticks sixty transactions, and each tick is a command.

**9c. Shared parts**

```go
func Clock(ctx context.Context, at time.Time) string     // "2:05 PM", in the person's way of writing it. Notifications needs it too
func ValueText(ctx context.Context, value any) string    // amounts, rates, days, yes and no, as Wording writes its arguments
```

The shell: Ctrl+Z outside a text field opens `/activity?undo=last`, once 9a is there.

**9d. Widgets and Werks**: no gap found. `widgets.Timeline`, named in #437, has no place for a button, a link or days that load more, and all lists are to look alike, so the page uses `design.Rows`.
