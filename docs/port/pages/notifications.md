# Notifications: what the page does today

Routes `/notifications/needs`, `/notifications/watching`, `/notifications/history`. `/notifications` alone, and the old `/notifications/live`, open "Needs you". This is the baseline for the port: everything here must still be possible afterwards, or be listed as dropped in the design. Kernel area: `internal/kernel/notifications`.

## Purpose

What the app noticed that a person may want to know: something to decide or do, something to keep an eye on, and what went well. Alerts come by themselves; nobody writes them.

## What raises an alert

| Alert | When | How much it matters |
| --- | --- | --- |
| Bill due | From 14 days before the due day (the household can choose), unless it is paid | Warning; critical from the day before |
| Budget | Close to its limit, or over it, as the Budgets page shows it. Savings budgets are left out | Warning; critical when over |
| Balance out of date | The balance was not confirmed for longer than that kind of account allows. Once a week | Warning |
| Low balance | An account that is not a debt holds less than the floor (100.00). Once a week | Warning |
| Large charge | A payment of the last 30 days of at least 500.00 | Warning |
| Unusual charge | A payment of the last 30 days far above what the same shop usually takes, from 50.00 | Warning |
| Paycheck | Income of the last 3 days of at least 500.00 | Info |
| To-do reminder | A to-do reached its reminder day, up to 30 days after it was due | Warning; critical from the due day |
| Summary | In and out of the week or the month that ended | Info |
| Backup | No backup for longer than the household chose | Info |
| Missing exchange rate | An amount in use cannot be converted, so other alerts may be missing. Cannot be switched off | Warning |

Amounts are in the household's main currency. Limits, on and off, whose alert it is, quiet hours and weekly or monthly summaries are set under Settings, Alerts. "Test this rule" there says what a rule would find today. The smart digest adds its own summary when it is on.

Each alert is raised once. It goes by itself when the matter is settled: the budget is back below its limit, the bill is paid, the to-do is done. Large and unusual charges, paychecks and summaries stay until they are dismissed or the payment is deleted.

## Sections, top to bottom

1. **Tabs**: Needs you (warnings and critical alerts), Watching (the rest), History. A line below says what the tab is for.
2. **Summary**: one sentence. In "Needs you" the first of these that applies: critical alerts, warnings, all clear. Then how many are unread, how many came since the last visit, and three figures. One main action: review critical, or mark all read, or alert settings.
3. **Bulk actions**: mark all read (what the tab shows), alert settings, clear all.
4. **Filter**: all, critical, warning, info with counts, and whose alerts, with two or more members. Alerts nobody is assigned to are shown for every member.
5. **The alerts**: the most severe first, then what is due soonest, then the newest. The first 12, then "show more". Three or more of the same kind, none of them critical, are one row that unfolds.
6. **Recent wins**: goals reached, the highest round net worth passed, days without spending (3, 7, 14, 30, 60, 90), budgets kept last month. New ones are marked once.

**One alert** shows its severity as a sign and a word, title, one sentence, when it was raised or how far away its due day is, whose it is, and "Why this fired": what set it off, the limit, the figure at that moment, and a link.

**History**: up to 500 past alerts, with those that were dismissed. Search in titles, filter by severity, the first 15 and "show more", clear.

**The bell** in the top bar counts the new alerts that need the person. It opens a list of the first five, "mark seen", and a button to this page.

## Actions

| Action | Rules |
| --- | --- |
| Open | Marks it read and goes to the page it is about. A charge opens the ledger searched for the shop; an account, budget or to-do is scrolled to and marked. |
| Mark paid, mark updated, mark done | For bills, balances and to-dos. Does it there and removes the alert. |
| Mark as read, unread | One, or all the tab shows. |
| Snooze | Until tomorrow, for a week, for a month. It comes back at the start of that day, or earlier when it becomes more severe. Next week's reminder about the same account stays away too. |
| Dismiss | One, or a whole group. "Undo dismiss" brings the last ones back. |
| Clear all | Asks first, then removes everything, snoozed ones too. Undo works here as well. |
| Clear history | Undo is offered. |

## States

- **Nothing in the tab**: the summary says all is clear.
- **The filter hides everything**: says so; the filter stays, so it can be taken back.
- **Empty history, or no match**: a sentence each.
- **Look only** (viewer): alerts are not records, so viewers can do all of this, apart from settling a bill, a balance or a to-do.
- There is no loading state: the data is already in memory.

## Also

- A message appears when a check finds something new: the title, or how many. With the browser's permission it shows them as well, but not in quiet hours.
- Remembered with the household's data: alerts, history, last visit, wins already seen. Filters last until the app is closed. No keyboard shortcuts of its own.
- The dashboard shows a card with how many alerts came since the last visit.

## Worth knowing before the redesign

- Alert settings are in the global settings, not on this page.
- A snoozed alert cannot be seen or woken anywhere; the page only knows how many there are.
- Opening the page counts as having seen everything in all tabs.
- The history searches the English titles, whatever the language.
- Paying a bill from here only marks it. It adds no transaction.

## Fixed while moving to the kernel

See #520, #521 and #522. In short: alerts go when the matter is settled and never stand twice; one missing exchange rate no longer silences other alerts, and is reported; amounts are compared in the main currency and shown in the account's; evidence shows amounts and days instead of raw numbers; due days follow the household's calendar; the bell counts what the page shows, in the reader's language; snoozing and undo hold; the history fills by itself; and a household without transactions is no longer praised for 90 days without spending.
