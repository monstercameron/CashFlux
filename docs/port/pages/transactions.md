# Transactions: what the page does today

Route `/transactions`. Issue #302. Code: `internal/screens/transactions_*.go`, `txn_*.go`, `review_*.go`,
`savedviews.go`, `split_editor.go`, `transfer_review.go`, `internal/app/quickadd.go`. Logic: the pure
packages `txnfilter`, `txnview`, `txntable`, `txntoolbar`, `txnform`, `txncalendar`, `reviewqueue`,
`savedtxnview`, `splitdraft`, `txnlink`, `txnlinks`, `txnclassify`. The kernel area is still empty.
Paths below are under `internal/`, `screens/` unless another folder is named. Read from the code; the app
was not run.

## What it is for

Every movement of money: find it, correct it, file it under a category, add a new one, and see what a chosen
set of them adds up to. Two layouts, **Ledger** and **Calendar**. It is the page other pages lead to when
somebody asks "which payments are behind this figure?".

## What decides the figures

- **The set.** All transactions that pass the filters and the "Viewing as" member, over all pages of the
  list, not only the page shown (`txntoolbar/derive.go:61-83`).
- **Spent**: the sum of amounts below zero. **Income**: the sum of amounts above zero, so an unlinked or
  linked refund is income. **Net** = Income − Spent. **Moved**: each transfer once, however many of its two
  sides are in the set (`txnview/txnview.go:72-205`). Transfers are in neither Spent nor Income.
- **Left out of reports** (a mark on the transaction): counted in the number of rows, in no amount. The page
  says "includes 2 left out of budgets and reports".
- **Currencies**: each row is converted to the household's currency and rounded by itself. A row without an
  exchange rate is counted in the rows, is in no amount, and is named: "3 not included (no exchange rate)".
- **Splits**: with a category or member filter only the lines that match count. The hint under Spent then
  gives the full amount: "From $120.00 across split transactions".
- **Income** and **Net** are hidden while a category filter is on. Net says "38% of income kept", "Outflows
  exceeded income" or "Income minus spending". Moved adds "2 unpaired" for transfers whose other side is not
  among the listed rows (`txn_countline.go:229`).
- **Categories**: spending by category of the same set, but ignoring the category filter and money in or
  out. Top five and "other" in a bar; a popover lists all with amounts and shares
  (`txn_countline.go:325-446`, `txntoolbar/derive.go:44-58`).
- There is **no total of transactions that have not cleared**. #302 asks for one; the page has only the filter.
- **Running balance**: only in the register view (one account, oldest first), from
  `ledger.RegisterBalances`; left out when it cannot be worked out.
- **Months**: calendar months; both days of a range count.

## From top to bottom

1. **Hero** (`txn_summary.go:26`): "Cash flow at a glance" with a label (Net positive, Spending ahead of
   income, Needs review, Ledger overview, Search results), the net, "net for December 2026", then Spent,
   Income, Net, Moved and the category bar. Spent and Income are buttons that filter to money out or in. On a
   phone the details are folded behind "Details". In a search it counts matches instead.
2. **Review** button with the number waiting (hidden at 0) and **Add**: expense, income, transfer, import.
3. **Search**, waits for a pause in typing. Looks in payee, description, the learned merchant name, the start
   of a tag (with or without `#`) and the exact amount. It does **not** look in notes, although a row can say
   "matched in note" (`compiledCriteria.matchesText` in `internal/txnfilter`, `txntable/row.go`).
4. **Period**: ‹ select ›. This month, last month, last 3 months, this year, all dates, custom (two dates, Apply
   and Cancel, refuses an end before the start). The arrows step by a month, by 3 months or by a year,
   whichever is shown; from a day or a custom range they jump to a whole month. Forward stops at the
   current month. Named periods follow the calendar: "This month" saved in September is December's in December
   (`transactions_scopebar.go`, `txnscope/txnscope.go`, `Criteria.ResolvePeriod` in `internal/txnfilter`).
5. **Filters** with the number that are on: quick ones **Uncategorized**, **Needs review**, **Large** (100 or
   more in the household's currency), each with its count; accounts, categories, members with "Unassigned",
   sources, tags (each with its own search, 8 shown, then "show all"); dates; amount from and to; cleared or
   not; money in or out; one field of the household's own (`transactions_tiles.go:978`).
6. **Hide adjustments**, **Hide transfers**, **Hide excluded**: three checkboxes that also change the totals
   (`:732`). "Hide transfers" hides a category whose name contains "transfer" too.
7. **Chips**, one for each value that is on, each removable; **Clear all** keeps the period, the three
   checkboxes and the order. Arriving from a budget shows a chip with its name; "Viewing as" is a chip as well.
8. **Save filter** and **Saved filters**, next to the chips.
9. **More**: saved views, review, shortcuts, rules (with count), register view (one account only, not in the
   calendar), import, duplicates (count), transfer review (count), smart categorize, select all that match,
   export, columns (`:866`).
10. **Ledger / Calendar**.
11. **Reading a question** such as "coffee last month over $5": a row says what was understood and applies it
    (feature SMART-T3F, `:1055`).
12. **Scheduled**: one line "4 scheduled this month, $1,420 still expected", only when the period includes
    today and neither a search nor a category filter is on. Opens to three bills, "+1 more scheduled" and a
    link to `/recurring`. A bill counts as paid when a payment is linked, money was moved into its account this
    month, or a payment looks like it: 5% or 1.00, 4 days, same name or category
    (`txn_upcoming_strip.go`, `billmatch/`).
13. **Search all dates (12)**: when a search inside a named period would find more outside it.
14. The **list** or the **calendar**, then pages.

### The list

- **Columns**: date, description, and by choice amount, account, category, source, who. "Who" appears from two
  members. Widths can be dragged. A column that is hidden gives up sorting; the list goes back to date.
- **Order**: date, newest first. Also amount, payee, category, account, source; empty values last; ties by
  id. **Pages** of 25 (standard), 50, 100 or all; above 100 rows only what is on screen is drawn.
- **A row**: checkbox (shift for a range), date, merchant, where the search matched, tags (press one to
  filter), one badge (possible duplicate, before needs review, before unusually high with the reasons),
  cleared mark, note, saving state, category (press to change; a split shows "3 categories"; a transfer shows
  "Checking to Savings"), suggested category for a row without one, account, who, amount, menu. An "i" opens
  open to-dos, receipts, why the category is what it is, reconciled, event, splits, group and refund.
- A **transfer** is one row, unless the list shows one account.
- **Row menu** (`transactions_widget.go:1629`): Edit; Confirm category; Suggest a category; Split; Link to a
  bill, a subscription, its refund; undo each of those; leave out of reports or count again; Delete.
- **Amounts**: spending −$42.10, income +$2,150.00, transfers without a sign.

### The calendar

A month built from the filtered rows: each day's net, what was moved, dots for how many, totals by week, and
scheduled bills in grey, marked when their day has passed without a payment. Hover, `p` or a button previews a
day (6 rows). Pressing a day filters to it and goes to the ledger; clearing the dates returns to the calendar.
With all dates on, arrows go to the previous or next month that has matches. It says which amounts have no
exchange rate (`transactions_calendar.go`, `txncalendar/txncalendar.go`).

## Actions

**Add** (`app/quickadd.go`, `txnform/quick.go`), a panel used across the app: a sentence ("40 at Whole Foods
yesterday", with an optional AI reading), amount (reads sums), Expense, Income or Transfer, payee with the last
50, category limited to the direction with "New category", its suggestion and effect on the budget, date
(today), account, description, needs review, tags, who (the active member), note, cleared, leave out of reports;
templates to pick, save and delete. **Save**, **Save and add another**, **Cancel** (asks when something was
typed). Needs an account, an amount that is not zero, and a payee or description. An empty date means today. A
minus means an expense. The account is, in order: the one asked for, the filtered one, the member's or household's
default. Rules file it on saving.

**Edit** (`transaction_edit_form.go`, `txnform/txnform.go`): the same fields, and: moving to another account
(says which other side moves along and whether a checked balance is disturbed; refuses another currency),
"this went to my account …" to make it a transfer (offers the other side), "this paid <debt>", splits,
receipts (images), what this merchant usually costs, and tools: history, suggest a category, clean the
payee's name, make a rule, follow-up to-do, split, attach. Turning a transfer back into a payment asks whether
the other side goes. After saving it may offer "always show X as Y", then the same category for similar
transactions, once or always.

**Split** (`split_editor.go`): lines by amount or by percent, each with a category and, with several members, a
person. Lines must add up. Suggested from the merchant's earlier splits, or by AI. **From a receipt**: reads a
picture with AI and proposes lines (`receipt_split_flow.go`); says first that the picture leaves the device.

**Review** (`review_surface.go`, `reviewqueue`): what needs a decision: no category, marked "needs review", or a
split that does not add up. Not transfers; left-out rows only when marked. Covers this view or everything.
**One at a time**: reason, date, payee as shown and as booked, amount, account, category with suggestion and
its evidence, this charge or all of the merchant (asks first), Confirm, Skip (comes back in a week), Dismiss.
**By merchant**: groups Ready, Take a look, No suggestion; tick groups or a whole tier, apply, make rules, ask
AI for the rest. Payments that look like loan instalments are offered as transfers. Suggestions come from
rules, earlier choices, and a list of known merchants, on the device.

**Several at once** (`transactions_tiles.go:1322-1700`, `txntoolbar/bulk.go`): category (with new; skips transfers
and rows of the other direction and says how many; replaces splits; marks reviewed), who, reviewed, tag, cleared,
not cleared, no category (asks), left out or counted again, one purchase (two or more, no transfers), export,
delete (asks, counts the other sides). The other side of a transfer goes along. The selection survives changing
the page and the order, ends when a filter changes or a command succeeds, and stays when it fails. Escape
clears it. Every change can be undone.

**Transfers to check** (`transfer_review.go`): rows that look like transfers and are not linked, grouped by the
probable other account, with the evidence. Nothing is ticked beforehand. **Delete** one: asks, names the other
side and open to-dos; Undo. **History**: every recorded change with before and after, for all time, 90, 30 or 7
days. **Export**: the filtered rows as `transactions.csv`, a selection as `transactions-selected.csv`.
**Saved views** (`savedviews.go`): name, number and total, apply, pin to Home, alert at an amount, difference from
the usual month, delete; name required and unique; needs a filter. **Statement check**: a sheet after importing
a statement; belongs to Documents.

## States

- **None at all**: "No transactions yet.", with add and import.
- **No match**: "Nothing matches “coffee”." with Clear search, and "Clearing the search keeps your other
  filters."; without a search only "No matching transactions."
- **A period in the future**: "No posted transactions. Scheduled items are listed below." with the scheduled
  items as grey rows and their total marked "due".
- **Saving**: "Saving", then nothing, or "Not saved", on the row. **Amount or dates the wrong way round**: an
  error in the filters. **Receipt gone**: says so in the preview.
- **Loading and failure** of the page itself have no state of their own. **View-only members** see all controls.

## Addresses, keys, memory

- The address holds nothing: filters, period, layout and open record are lost to a link. Other pages set the
  filter in memory and then go to `/transactions`: accounts, a debt's payments, a subscription, a tag, a source,
  a member, categories of a budget or report with their period, uncategorized, not cleared, money in or out.
- **Keys**, when no field has the focus: `/` search, `j` and `k` next and previous row (around the ends), `x`
  select, `e` or Enter edit, `c` category, `r` reviewed, `?` this list. In review: next, previous, confirm, skip,
  dismiss, switch layout (`review_keys.go`).
- **Remembered** on the device or with the dataset: filters, order and page size, columns and widths, layout,
  register view, saved views, templates, whether the scheduled line is open, the time shown in history, review
  layout, snoozed and dismissed reviews, dismissed loan suggestions.
- Leaving to another page and coming back returns to the row and says "Back to Transactions, filtered to …".

## What it links to

`/recurring`, `/rules` (with the merchant and category filled in), `/duplicates`, `/documents`, `/categories`,
`/todo` (payments), `/settings/ai`, `/activity`.

## Cases to compare with the new page

| Case | Rule |
|---|---|
| $1,000 income, $300 spent, $500 moved to savings, all in view | Spent 300, Income 1,000, Net 700, Moved 500, one row for the transfer |
| The same, one account in view | the transfer is one side; still Moved 500. Today it wrongly adds "1 unpaired", although the other side exists (#641) |
| $120 split 80 and 40, filter on the first category | 1 row, Spent $80, hint $120 |
| $200 bought, $200 back, linked | today Spent 200, Income 200. Budgets and Reports: 0 and 0 (#554) |
| CHF 50 without a rate, $20 | 2 rows, Spent $20, "1 not included (no exchange rate)" |
| Left out of reports $90, counted $10 | 2 rows, Spent $10, "includes 1 left out" |
| Bulk category on 5 rows, one of them a transfer, one income | 3 change, says that 2 did not; Undo restores all 3, splits included |
| Step back from "last 3 months" | the 3 months before; from this year, last year; from a custom range, the month before its first day |

The figures of the sample household were not recorded, because this step runs nothing. The kernel's tests should
take the cases above.

## Defects and confusing behaviour

Wrong figures and statements, filed:

- #554 spent and income differ from budgets and reports for tags, refunds and splits.
- #555 the total of scheduled bills leaves out other currencies, and bills paid in small part.
- #556 saved views count transfers and whole split receipts, compare with the wrong months, and stay in an
  old month on Home.
- #558 sums are rounded to two decimals in every currency; amounts are sorted without their currency; the
  amount filter shows "$" everywhere.
- #641 a transfer is called unpaired when a filter only hides its other side.
- #530 the sign of purchases on some cards, fixed on this branch.

Confusing, for the new page to end:

- Six ways to narrow the list (search, quick filters, filters, three checkboxes, period, the figures), and two
  places for saved views.
- "Hide transfers" goes by a category's name; the filter "money in or out" also leaves transfers out.
- Nothing says that the list is narrowed by "Viewing as" and the filters at once, beyond a chip.
- A category for several rows silently replaces splits. Clearing the category too.
- A refund cannot be given the category of the purchase in bulk: the row is skipped for its direction.
- Filters of last week are still on when the page is opened from the menu.
- A search finds nothing in notes, although the row claims it can.
- Some words are fixed in English: "Search results", "Details", "Previous 3 months", "Unpin from dashboard".
- The arrows go to no future month, but custom dates do, and only then are scheduled items listed.
