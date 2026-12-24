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
| `Unsigned`, when nobody has said who they are | **3** changes today. The page never guesses who it was. |
| `Quiet` | Nothing has changed since Friday. With a member: Alex has changed nothing since Dec 18. |
| `Never`, with a member who has changed nothing | Alex has not changed anything yet. |
| One record (`?budget=<id>` and the like) | Groceries has changed **3** times. The last time was today. Link: "Show all changes" |
| No history at all | No answer; the empty view speaks. |

No attention entries: nothing here waits for a decision.

## 3. Wireframes (Monday, Dec 21; the reader is Priya)

```
PHONE, 360 px                          A CHANGE  ?open=<id>                   UNDO  ?undo=<id>
┌────────────────────────────────────┐ ┌────────────────────────────────────┐ ┌────────────────────────────────────┐
│ Activity                   More ▾  │ │ Groceries                          │ │ Undo: Groceries                    │
│ [Everyone ▾]                       │ │ Alex did this today at 2:05 PM.    │ │ Groceries goes back to how it was. │
│ 6 changes were made today,         │ │ [Undo]  Open the budget            │ │ 1 later change depends on it and   │
│ 4 of them by you.                  │ │ ────────────────────────────────── │ │ will be undone too.                │
│                                    │ │ What changed                       │ │ [Undo 2 changes]                   │
│ Changes in the last four weeks     │ │ Amount    $600.00, was $550.00     │ │ ────────────────────────────────── │
│ Mon, Dec 21   6 changes   4 by you │ │ Note      Holidays, was empty      │ │ What goes back                     │
│  ▁   ▃     ▁    ▂      ▁           │ │ ────────────────────────────────── │ │ Amount    $550.00, now $600.00     │
│ 24 25 26 27 28 29 30 Dec 2 3 4 …   │ │ Later changes                      │ │ Note      empty, now Holidays      │
│  ▂      ▁     ▅      ▁  ▁ ▂ █      │ │ Budget changed: Groceries          │ │ ────────────────────────────────── │
│ 8 9 10 11 12 13 14 15 16 … 21      │ │   You   today at 2:40 PM           │ │ Also undone                        │
│ Show only this day                 │ │                              Close │ │ Budget changed: Groceries          │
│ [Search and filter]                │ └────────────────────────────────────┘ │   You   today at 2:40 PM           │
│ Today  6                           │                                        │                              Close │
│ Budget changed: Groceries          │  UNDO OF A TRANSACTION                 └────────────────────────────────────┘
│   Amount: $600.00, was $550.00     │  Whole Foods will be removed.
│   Alex   2:05 PM              Undo │  [Undo this change]
│ To-do done: Cancel the gym trial   │  Balances after this
│   Undone by Alex  You  9:02 AM     │  Everyday checking         $1,288.70
│                           Put back │    Now $1,204.50
│ Yesterday  2                       │
│ …  [Show older changes]            │
└────────────────────────────────────┘
```

From 40 rem the 28 days stand in one line. A wide window adds the search field on the page, buttons beside the title and drawers from the right. There is no second column: the time line and the list are the page.

## 4. Parts

| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Head | `design.Page` without `Main`. `Scope`: `design.MemberFilter`. `ViewOnly`. `MoreFn`: "Restore points" → `/settings?view=data` | `Members`, `CanEdit` | `?member` |
| Answer | `design.Opening`, `Say`, `SayCount`; `Links` "Show all changes" when one record is shown | `Opening` | clears the record |
| **Showpiece**: the time line | `design.Showpiece` with `design.StripPicture`: the last 28 days, ink for how many changes each had, today last. Moving over it, a finger or the arrow keys read out a day: "Fri, Dec 18, 6 changes, 4 by you". A press lists only that day, another press all of them. Pointing at a row lights up its day, and at a day its rows. The numbers are below as a table. It follows the member, the search and the filters, but not When. No changes on any of the days: no time line | `Lately` | `?day=2026-12-18`, taking `days` and `show` away |
| Search, filter | `design.Filters`: `Search`; About (`kind`); How (`source`: By hand, Rules and workflows, Assistant, Import, By itself); When (Any time, Today, Last 7 days, Last 30 days); `Matches` | `Matching` | address |
| List | `design.Rows` with one `Group` per day, `Count`, no folding, no `Selection`. Title Today, Yesterday, else `design.Day` | `Days` | |
| Row | `Row.Brief`, two lines at most. `Title` what happened and to which record: "Transaction added: Whole Foods", "Transactions changed: Costco and 11 more"; `Href` `?open=<id>`. `Detail` the first field, "Amount: $600.00, was $550.00", and when there are more, "and 2 more". `Facts`: "Undone by Alex", who, time. **What is not known is left out**: no "Somebody", and no time when only the day is recorded. No `Total`: an amount at the right edge is money in or out elsewhere, and these do not add up | `Change` | |
| Undo | `Row.Actions`, one button: "Undo" when `Change.State` is `Possible`, "Put back" when it is `Undone`. Otherwise none | `Change.State` | `?undo=<id>` |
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
- **View-only**: everything can be read; no "Undo" or "Put back". `?undo=<id>` says that this member may not undo it.
- **Not possible any more**, in the drawer, one sentence each: `UndoneForGood` and `TooOld`, the values are no longer kept; `Fixed`, such as a restored backup, with the reason and what to do instead when the command gives one (`Change.Final`); `EarlierVersion`, text only; `NotAllowed` for this member; `Reversal`, which leads to the change it reversed. A plan can be `Blocked` too: something that stays still uses the record (`InUse`), it changed since (`ChangedSince`), or the books would no longer add up (`Books`).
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

`/activity` with `member=<id>`, `q`, `kind=transaction|account|bill|budget|goal|todo|category|file|household|other`, `source=hand|rule|assistant|import|app`, `days=1|7|30`, `day=2026-12-18` for the day chosen in the time line, `show=<n>`, and for the history of one record `transaction`, `account`, `budget`, `goal`, `event` or `category` with its id. One drawer: `open=<change id>` or `undo=<change id>`. Closing `undo` goes back to `open` when that was there. After an undo the drawer closes. Ctrl+Z is not bound outside text fields ([DECISIONS](../DECISIONS.md)).

`/` goes to the search. In the list the arrow keys, Home and End move between titles, Enter opens, Tab reaches the button. `Esc` closes the drawer. The buttons of a row are a group named after its record, as in every list. The group heading is a heading, so a screen reader can jump by day.

## 8. Copy

`internal/webui/pages/activity/copy.go` and `copy_changes.go`. Keys start with `web.activity.`. Plural forms are written one / other.

The wording is in the code: `copy.go` has the page and the undo, `copy_changes.go` who, what details and their values, `copy_kinds.go` what happened. A command with a button of its own says what happened in the words of that button (`did.<command>`); the rest say "Transaction added", with a form for several. The design language rules all of it.

## 9. Missing

**9a. The kernel** is described in [`internal/kernel/activity/api.go`](../../../internal/kernel/activity/api.go). The page works out nothing: counts, days, who may undo and what goes with it all come from there. Kept are 12 months of entries and 90 days of values ([DECISIONS](../DECISIONS.md)); entries of earlier versions stay as text.

**9b. Not there**: a mark for changes that came from another device. The kernel does not know it, so the page does not claim it. Such a change shows who made it and when.

*Later*: a run of the same command by the same person within five minutes as one row. Matching a statement ticks sixty transactions, and each tick is a command.

**9c. Widgets and Werks**: no gap found. `widgets.Timeline`, named in #437, has no place for a button, a link or days that load more, and all lists are to look alike, so the page uses `design.Rows`.
