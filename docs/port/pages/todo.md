# To-do: what the page does today

Routes `/todo/list`, `/todo/board`, `/todo/calendar`. `/todo` alone opens the list. This is the baseline for the port: everything here must still be possible afterwards, or be listed as dropped in the design. Kernel area: `internal/kernel/tasks`.

## Purpose

The household's list of money chores: what needs doing, by when, by whom, and which account, budget, goal or payment it is about. Some to-dos come back by themselves, and some close by themselves once the thing they are about is settled.

## Sections, top to bottom

1. **Summary**: one sentence about how the list stands. It is the first of these that applies: nothing yet, some overdue, all done, some due today, some open. With to-dos it adds the share that is done and three figures: open, overdue, done.
2. **Tabs**: list, board, calendar.
3. **Toolbar**: all / today / overdue with counts, search in titles and notes, filters (priority, what it is about, hide done, sort, and on the board what the columns mean) with a chip for each active one, saved views, and a menu of ready-made checklists with a link to Workflows.
4. **The to-dos** in the chosen layout.
5. **Suggested for you**, folded: at most three accounts with an old balance, the review inbox once five payments wait in it, and at most three overspent budgets. Add or dismiss. A dismissed one stays away for 30 days.

**List**: a to-do with its steps below it, which can be folded. Shows a check circle in the colour of the priority, title, notes (folded when long), due day, how often it repeats, the reminder, who does it, what it is about (opens that record), and "2 of 5 done" for a to-do with steps. 20 top-level to-dos per page (10, 20, 50, 100).

**Board**: two columns by status or three by priority, the soonest due first. Cards move by dragging, or to done with one button.

**Calendar**: a month, up to three to-dos per day and "+2" for more, highest priority first. A plus on each day adds a to-do for that day. Previous and next month.

## Actions

| Action | Rules |
| --- | --- |
| Add | Title is required. Notes, due day (with today, in a week, none), priority (medium unless chosen), who, and one record it is about. With a due day also: repeat (weekly, monthly, quarterly, yearly) and remind (on the day, 1, 3 or 7 days before). Other pages open the form filled in. When a search finds nothing, its text can become a to-do. |
| Add a step | The same form, below a chosen to-do. Steps can have steps. |
| Edit | The same fields, in a dialog. Mark done, reopen and delete are there too. |
| Mark done, reopen | A repeating to-do gets its next one when it is marked done. The next one is due one step after the last due day, even when it was done late, and does not copy the steps. Marking a to-do done leaves its steps as they are. |
| Delete | Asks first. Steps go with it. |
| Own order | In the sort "custom order", drag a to-do onto another one of the same level to take its place. |
| Select several | Assign, move the due day (today, tomorrow, next week, next month, push a week, none), mark done, delete. Shift-click selects a range. One click takes the last of these back. |
| Checklists | Month-end close, tax preparation, quarterly review, subscription check, debt check-in: a to-do with four or five dated steps. |
| Saved views | Save the current layout, filters, search and sort under a name (up to 12). Choose one, or delete the one in use. |

**To-dos that close by themselves.** One can wait for a payment (a refund of about this amount from this shop) or for a condition ("the review inbox is empty"). When it holds, the to-do is marked done and a message says "Done for you: ...".

## States

- **No to-dos**: a sentence and a button to add the first one.
- **Nothing matches**: says so. With a search, offers to add its text as a to-do.
- **Everything done and hidden**: says all is done, and how many are hidden.
- **Look only** (viewer): everything is visible, every change is refused with a message. Views can still be saved.
- **Changed meanwhile**: a form refuses to save over a change it has not seen, and says to open it again.
- There is no loading state: the data is already in memory.

## Links

- `/todo/list#<id>` scrolls to one to-do and marks it.
- Goals, budgets and payments open the page filtered to one record. Notifications, the dashboard, subscriptions and the assistant open the form filled in.
- A to-do opens the account, budget, goal or payment it is about, or the review inbox.

## Remembered

Saved views and dismissed suggestions are kept with the household's data. Layout, filters, sort, search, page and folded to-dos last until the app is closed. There are no keyboard shortcuts of its own; the app-wide "add" shortcut offers a to-do.

## Worth knowing before the redesign

- A repeating to-do done very late creates a next one that is already overdue.
- "Custom order" can be chosen but only then does dragging work, and nothing says so elsewhere.
- The two filters "today" and "overdue" leave out to-dos without a due day without saying so.
- The dashboard shows and completes to-dos with its own code (issue linked from the port tracker).

## Fixed while moving to the kernel

Repeating to-dos that close by themselves now close and continue. A series on the 31st returns to the 31st after a short month. Completing, reopening and completing again no longer creates two next to-dos. Reminders and due days follow the household's calendar day. "Next month" on the 31st lands on the last day of the next month. Dragging down works, and the last place can be reached. Changes to several to-dos, checklists and deletions happen completely or not at all, and undo no longer overwrites later changes. Steps of a checklist never start out overdue. Conditions are checked on every change, not only when a payment is added. Payments to choose from show day and amount. The board and the calendar show titles in the reader's language. Deleting an account, budget, goal, payment or member no longer leaves to-dos pointing at it.
