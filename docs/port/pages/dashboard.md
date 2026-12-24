# Dashboard: what the page does today

Route `/`. Code: `internal/screens/dashboard*.go`, `monthly_recap_widget.go`, `internal/ui/widget.go`
(the tile frame), `internal/uistate/{layout,widgetcfg,widgetvis,dashpreset,visitstamp,freshness}.go`.
Logic: `internal/kernel/dashboard`.

## What it is for

The first page. In one look it answers: what am I worth, how is this month going, and what needs me
today. Below that it is a board of tiles that people arrange for themselves.

## What decides the figures

- **Period**: the date control in the top bar. Tiles about activity follow it and carry its name:
  income, spending, cash flow, breakdown, savings rate, budgets, monthly recap. Tiles about the present
  always show today and say so: net worth, assets, debts, accounts, bills, goals, to-dos, forecast.
- **Viewing as** (top bar): limits accounts by member, institution, account type or single accounts. Net
  worth then also shows the household's total. Archived accounts are never included. Budgets, goals,
  to-dos and bills are not limited by it.
- Each tile has its own settings, listed below.

## From top to bottom

1. **Banner**: a decorative strip, only if one is chosen in settings.
2. **Header**: greeting by time of day (before 12, before 17, later), today's date, the **Focus** picker,
   **Widgets** (opens `/widget-manager`), **Edit layout** (a toggle), **Add account** (only while there
   are none), **Add transaction**.
3. **Net worth**: the figure, the change this month in money and percent, a line of the last six months,
   and a note when accounts are left out (no exchange rate, or left out on purpose). Opens `/accounts`.
4. **This period**: income, spending, what is left, savings rate. Each opens `/transactions` filtered to
   the period and the direction of the money.
5. **Budget strip**, only with monthly budgets: how many are on pace, and the three that need most
   attention with spent, limit and percent. Opens `/budgets`.
6. **Quote of the day**: optional, uses the AI key.
7. **Getting started**: four steps (add an account, record a transaction, set a budget, set a goal), each a
   link; **Take the tour** opens `/help`; **Dismiss** is for good. Gone once all four are done.
8. **What changed since your last visit**: up to three findings, net worth first, then for example the
   account that moved most, the category with most spending, income, one large expense, or a new payee.
   Each says why and lists up to three transactions. **View** opens the account or the transactions.
   **Got it** clears it. A visit is new when the app has been closed for 45 minutes.
9. **While you were away**: number of new notifications, with a link to `/notifications`. Dismissed until
   the next reload.
10. **Continue where you left off**: saved reconciliations, an unfinished import, the review inbox, and
    more budgeted than earned. Up to four rows, dismissed until the next reload.
11. **Tiles.**

## Tiles

| Tile | Shows | Opens | Settings |
| --- | --- | --- | --- |
| Needs attention | bills due soon, budgets near or over, balances to confirm, overdue or important to-dos, the biggest jump in spending; most urgent first, money apart from household chores | the item | which kinds; bills within 1 to 60 days (7); how many, 1 to 12 (5); everything, warnings, or critical only |
| Monthly recap | spending against the same days last month, top category, largest expense, biggest change, against a typical month, net worth change, days without spending | `/reports` | |
| Net worth, Assets, Debts, Income, Spending, Safe to spend | one figure with a line of context | `/accounts` or `/transactions` | formula, format |
| Savings rate | percent of income kept, with a bar | `/transactions` | target (20%), show bar |
| Goals at a glance | how many are current, missed, completed | `/goals` | |
| Goals | one goal's progress | `/goals` | the nearest to done, or the first; show date |
| Health | score and its factors | `/health` | |
| Net worth trend | chart, change and range | `/accounts` | 3 to 120 months (6); time labels |
| Budgets | percent used per budget | the budget | 3 to 20 (6); only near or over; cap or scroll |
| Cash flow | income and spending of the last four months, and one sentence | `/transactions` | |
| Upcoming bills | the next three unpaid bills; red-amber within a week | the account, or `/recurring` | cap or scroll |
| Accounts | balances; debts are negative | the account | 3 to 12 (6); cleared only; cap or scroll |
| Recent transactions | date, description, amount | the transaction | rows 3 to 20 (6); pages, scroll or cap |
| Spending breakdown | share per main category, the rest as Other | the transactions behind a slice | 2 to 6 categories (3) |
| Forecast | available cash in 30, 60 and 90 days | `/recurring` | |
| To-do | open to-dos with a checkbox, overdue first | the to-do | 1 to 10 (3); order; show done |
| Balances to confirm | how many balances are recent, and those that are not; **Update balances**, **Remind me**, **Dismiss** | the account | |
| Top highlight | the biggest unusual change in a category | `/insights` | |
| Smart digest, Anomaly hub | findings of the smart engine | `/smart` | |
| Spotlight | an example of a composed tile | | |
| Pinned saved view | name, total and number of transactions of a saved view | `/transactions` with that view | |
| Tiles from Studio | whatever the person built | | their own |

Every tile also has a title that links to its page, an accent colour, an importance (0 to 100), a menu
to hide or remove it, and shows "could not be loaded" on its own when it fails.

## Arranging

- **Edit layout** shows grips and resize handles. Drag a tile, or use its buttons, to move it. Width is 1
  to 4 columns, height 1 to 4 rows. Phones do not show the handles.
- **Order** (Settings): my own order, the standard order, or by importance. Moving a tile while an
  automatic order is on keeps what is on screen and switches to my own order. **Reset** restores the
  standard arrangement.
- **Focus** picks a ready-made set: Everything, Daily check-in, Payday, Month end, Debt, Goals. It
  replaces the current arrangement, and all but Everything also make the header smaller.
- `/widget-manager` hides, shows and adds tiles.

## States

- **Loading**: the header comes first, the tiles about 0.3 seconds later behind grey blocks.
- **Empty** (no accounts and no transactions): a welcome with **Load sample** and **Add your first
  account**, the getting-started steps, and no tiles. Each tile also has its own empty state, most with a
  button that adds the missing thing.
- **Exchange rate missing**: net worth shows the total of the rest and names the currency.
- **Read-only member**: sees everything. Arranging tiles, Focus and dismissing notes are personal and
  stay available; adding records is refused.

## Addresses, keys, memory

- No route parameters. Notifications and search open a tile's page, never a tile.
- No shortcuts of its own; the app-wide ones apply. Everything can be reached by keyboard, moving tiles
  included.
- Kept with the dataset: arrangement, order, chosen Focus, hidden tiles, tile settings, dismissed balance
  reminders, time of the last visits, getting-started dismissed, composed tiles.

## Defects and confusing behaviour

Fixed with the move to the kernel (#514):

1. "What changed" compared the exact time of the last visit with transaction dates. West of Greenwich an
   evening visit hid the whole next day, and evenings counted tomorrow's transactions.
2. A missing exchange rate showed cash flow as $0 and "even", blanked the net worth trend, and left
   spending out of the breakdown, all without saying so.
3. The breakdown ignored splits, refunds and transactions left out of reports, so it disagreed with
   Reports.
4. Refunds counted as income here but not in Reports.
5. Account balances and the forecast included transactions dated in the future, so they disagreed with net
   worth and the Accounts page. Recent transactions listed future ones first.
6. Weekly, quarterly and yearly budgets were measured against the period on screen instead of their own,
   and a budget that could not be calculated disappeared.
7. Upcoming bills counted paid bills in "View all", and could be empty although a bill was due.
8. The standard figures were calculated with floating point.
9. **Remind me** added another copy of the same to-do on every click.
10. Opening the dashboard wrote records to the dataset, also for members who may only look.
11. Moving or resizing a tile forgot the place and size of every hidden tile.
12. The importance choices used another scale than the built-in order, so "Highest" sent a tile to the end.

Still open, for the new page:

- "Everything" is not everything: it is a selected set, and choosing it discards the person's own
  arrangement without a warning or an undo.
- Up to five cards can stand between the header and the first tile.
- The same facts appear several times: net worth in the header, a tile and the trend; budgets in the
  header, a tile and Needs attention; anomalies in three tiles.
- "Other" in the breakdown opens its categories without the spending that has no category, because the
  transaction filter cannot combine the two.
- Net worth opens Accounts although there is a Net worth page.
