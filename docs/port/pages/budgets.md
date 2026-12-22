# Budgets: what the page does today

Route `/budgets`. This is the baseline for the port: everything here must still be possible afterwards, or be listed as dropped in the design.

## Purpose

Shows, for one period, how much each budget allows, how much is spent, what is left, and whether the plan as a whole fits the income. Budgets are changed here too.

## What the page depends on

- **Period**: the shared period picker (a month by default, also other lengths). A budget with another cadence shows its own week, pay cycle, quarter or year that contains the viewed date.
- **Member**: with one member chosen, only that member's and shared budgets count.
- **Method** (household setting): simple, zero-based, envelope or flex. A budget can override it.
- **Preferences**: income basis (automatic from the past months, a fixed amount, chosen categories, a paycheck minimum), first day of the week, pay-cycle start, "roll leftover income forward".

There are no route parameters. Other pages open the page with a dialog already showing (add, edit, cover).

## Sections, top to bottom

1. **Toolbar**: settings (method, sort order), tools (build budgets from past spending, month close, sweep leftovers, adjust all), density, add.
2. **Sweep card**: at the start of a month, offers to move last month's leftovers to a goal. Sweep, review goals, or dismiss.
3. **Summary**: income (planned or received, with its basis explained in a dialog), budgeted, spent, left. A bar shows budgets, savings and unassigned money as parts of the income, or by how much the plan exceeds it. Method-specific lines: "to assign" for zero-based, envelope balances for envelope. A line of issues: over-assigned, not funded yet by money received, sinking funds not affordable, missing exchange rates.
4. **Needs attention**: over and nearly over budgets, with "cover all" and an explanation of what caused the overage.
5. **Budgets**: cards or a dense table. Each shows name, categories, owner, spent, limit, left, percentage, state, even-pace mark, projected overspend, money left per day, bills still due, amount carried over, top-ups, last month's spending (optional), target progress, linked goal, notes and open tasks. Savings budgets count towards an amount instead of against a limit.
6. **Spending without a budget**: categories nobody tracks; "track" adds them.
7. **Coming up**: bills due in later periods against the budgets that will pay them.
8. **Year**: twelve months by budget: limit, spent, and totals.
9. **Savings**: monthly amount per savings or investment account, with "match the goal" and "spread what is left over the accounts".
10. **Recurring items** that charge a budget, with links to the pages for bills and subscriptions.

With the flex method, sections 3 to 10 are replaced by one flexible amount for the month with fixed, non-monthly and flexible spending listed below it, and a sheet that assigns each category to one of the three.

## Actions

| Action | Rules |
| --- | --- |
| Add | Name, category (or a new one), further categories, tags, amount, currency, cadence, spending or saving, owner, method, carry-over, formula name, custom fields. Suggests an amount from six months of spending. Can start from a copy of another budget. |
| Start from 50/30/20 | Proposes a budget for every category without one; each can be left out or moved between needs, wants and savings. |
| Edit | As add, plus carry-over limit and target (fill up to, set aside each month, reach by a date, linked goal). An amount applies from the viewed period on; earlier periods keep theirs. The currency cannot change. |
| Change the amount in the row | Same rule. Enter saves, Escape cancels. |
| Use the suggested amount | Same rule. |
| Categories and tags | What the budget counts. A budget needs at least one. |
| Raise | For this period or for good, with new money or taken from other budgets. |
| Cover, cover all | Moves money from budgets with room, or borrows from the budget's own next period. Bills still due are kept back. All or nothing. |
| Release unused money | Lowers this period's amount to what is spent. |
| Standing cover | Older data may take money from other budgets every period, by amount or formula. It runs once per period when the app opens. It can only be removed. |
| Pause and resume target | For one month. |
| Notes | A note on the budget. Notes per period exist in older data but nothing shows them. |
| Set the first carry-over period | When it is only assumed. |
| Adjust all | A percentage from -90 to +500 for the period or for good, with a preview; larger or permanent changes must be confirmed. |
| Build from past spending | Proposals per category from recent months, a level from lean to generous, each adjustable; updates matching budgets and creates the rest. |
| Track untracked spending | New budget per category, or add it to an existing one and optionally raise that. |
| Plan next month | Every monthly amount side by side, lock rows, fit the rest to a ceiling, include categories without a budget. |
| Month close | Overspent budgets, leftovers, income against plan, over-assignment and how to solve it, copy last period's top-ups. Offered in the last five days of the period and after it. |
| Delete | Asks first; transactions stay. |
| Show transactions | Opens the ledger with the same categories, tags and dates. |
| Why is this over? | One sentence, the largest contributors; optionally asks the AI. |

Money-moving actions offer undo. Cover all and month close make a restore point first.

## States

- **Loading**: a skeleton until the data is open.
- **Empty**: an invitation to add a budget or build them from past spending. Search without results says so.
- **Error**: a budget that cannot be calculated shows "unavailable"; totals say they are incomplete.
- **Viewer**: sees everything; saving is refused with a message. The buttons are not hidden.
- **Future period**: planned amounts, no spending or pace. **Past period**: wording in the past tense.

## Keyboard

Focus the search, previous and next period, plan next month, explain the overage. They do nothing while a dialog is open. Enter and Escape work in the row's amount field.

## Links

`/transactions`, `/goals`, `/accounts`, `/allocate`, `/recurring`, `/subscriptions`, `/todo`, `/smart`, `/reports#rpta-04`, and the household settings for exchange rates.

## Remembered

- With the dataset: method, flex amount, category classes, preferences above, sweep goal and budgets, which months were swept or dismissed per member.
- On the device: sort order, density, table view, "last month" overlay. Compact density is the first choice above six budgets; search appears from six.

## Defects and confusing behaviour

Issue numbers are filled in as they are fixed.

- After planning a different amount for next month, setting this month's amount to that same figure says "saved" and changes nothing.
- An unreadable target amount or date is silently saved as zero or nothing.
- Saving a budget that was deleted meanwhile closes the form as if it had worked. Edits overwrite changes made elsewhere since the form was opened.
- A new budget with a new category is saved in two steps.
- "Bring the plan down to what has arrived" can leave the plan slightly above the money received, because the percentage is rounded the wrong way.
- Spreading leftover money over savings accounts drops the share of an account without an exchange rate and does not say so. A failed save of a savings amount says nothing.
- A sweep saves the money and the "done" mark separately, so an interruption can lead to sweeping twice. It always uses the calendar month of the device.
- Bills without an exchange rate disappear from "Coming up".
- Totals say "incomplete" but not which exchange rate is missing.
- Several texts in plan next month, the year grid and the 50/30/20 dialog are only in English.
- The same facts appear in many places (summary, attention list, cards, table, explain panel), and eight tools change amounts in slightly different ways.

Fixed while the logic moved into the kernel: #510 (amounts changed in the wrong month), #511 (forms that dropped input), #512 (leftover moved twice, currencies without a rate) and #515 (amount per day in a future month, bills in a past one).

What the kernel shows for a fixed household, for every method, in a past, the current and a future month, is recorded in `internal/kernel/budgets/testdata/page.txt`. Three results look odd and are meant:

- "Planned" leaves out one-time raises and carried money; each budget's own limit includes them.
- A savings budget counts as short until its amount is reached, also in a month that has not begun.
- Looking at one member's budgets, spending that only another member's budget counts shows as unbudgeted.
