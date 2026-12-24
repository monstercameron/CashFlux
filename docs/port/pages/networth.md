# Net worth: what the page does today

Route `/networth`. Code: `internal/screens/networth_*.go`. Logic: `internal/kernel/networth`.

## What it is for

What the household owns and owes, how that changed over a chosen time, and what caused the change. Two
views of the same report: **Glance**, the story on one screen, and **Detail**, a numbered document with
every account.

## What decides the figures

- **Period**, buttons on the page: This month, 6 months (standard), 12 months, 2 years, All time. All but
  the last are calendar months with the current one included. All time opens in the month of the first
  transaction. The period of the top bar and "Viewing as" do **not** apply here: the page is always about
  the whole household today.
- Balances are those at the end of today. Transactions dated later do not count.
- Archived accounts are not shown at all. Accounts left out of net worth on purpose, and accounts without
  an exchange rate, are part of no figure but are listed, with the reason.
- A card or loan that was paid too much is money owned, under Other.

## From top to bottom

1. **Headline**: "Your balance sheet as of <date>", net worth (red below zero), the change over the
   period with an arrow, a warning naming currencies without an exchange rate, a note on accounts left
   out on purpose, and the totals of what is owned and owed.
2. **What this figure rests on**: a button beside the date, "Based on 5 accounts · 2 need updating". Opens
   a panel with: number of accounts counted; a table of balances that need confirming (account, last
   confirmed, age), oldest first; the oldest value somebody typed in; a holding that is more than a third
   of everything owned; converted currencies; accounts left out and why. Actions: **Confirm all as
   current** (asks first, names the accounts, can be undone) and **Open accounts to edit a figure**.
3. **Glance / Detail** and the **period** buttons.
4. **Build a custom metric**: shows the formula builder with every `networth_*` figure. Closed on each
   visit.

### Glance

- **The bridge**: a waterfall from net worth at the start to net worth now. Steps: money kept, market
  movement, debt paid down, new debt, revaluation, unexplained. Steps of zero are left out, except
  "unexplained". Below it the floor of the scale in words. On narrow screens it becomes a list with bars.
  "?" explains how to read it.
- **What it means**: one sentence with the largest cause and its part of everything that moved; three
  ratios with a reading each (share in cash, months of spending covered by cash, debt against what is
  owned), each coloured by how good it is; buttons **View accounts** (`/accounts`) and **View debts**
  (`/debt`).
- **Two sides**: a chart of what is owned and owed, the gap between them being net worth, with round
  gridlines, the present amounts beside the lines, and marks where net worth passed something worth
  marking. Beneath it the **pace**: the round figures reached, the months between them, and, if the last
  12 months point upwards, when the next one would be reached; "?" shows how that is worked out. Then the
  start and end figures. Beside it two bars with the make-up of each side.

### Detail

An index of numbered buttons stays in view, marks the section being read, and has **Back to top** and
**Back to Glance**.

- **00 Where you stand**: owned, owed, net worth.
- **01 What changed**: the bridge, a table of its steps, and every account that moved, most first. Each row
  opens. A step shows what counts there and the accounts behind it with amounts. An account shows its
  kind, opening and closing amount, money moved, amounts stated by hand, currency, whether the balance is
  counted or stated, last confirmed, interest rate, and links to its transactions in the period
  (`/transactions`, filtered) and to `/accounts`.
- **02 What you own**, **03 What you owe**: make-up by kind with percentages, then every account with
  kind, share, amount and movement; rows open as above. Links to `/accounts` and `/debt`. Without debts
  it says so.
- **04 History**: the two-sides chart; milestones (first above zero, below zero, round figures passed up or
  down, highest point, falls of a tenth or more) behind a button with their number; the figures per month
  behind another. Histories of more than 36 months skip some months.
- **05 Ratios & health**: the three ratios with their definitions.

## States

- **Loading**: headline and bridge at once, the rest about 0.3 seconds later.
- **Empty**, no account in use: a sentence and **Add an account**.
- **Exchange rate missing**: every figure is shown without those accounts and says so; spending without a
  rate is named beside the months covered.
- **Cannot be worked out** (a damaged balance, or amounts too large to add): one message instead of the
  page.
- **Nothing recorded in a whole month**: months of spending covered is unknown and says why.
- **Read-only member**: sees everything and may change view and period; confirming balances is refused.

## Addresses, keys, memory

- No route parameters and no shortcuts of its own.
- Remembered with the dataset: period (`cashflux:networth:config`) and view (`cashflux:networth-view`).

## Defects and confusing behaviour

Fixed with the move to the kernel (#518): loan payments counted as new debt depending on the order of
transactions; an overpaid card or one missing exchange rate made most of the page unavailable; shares
above 100%; accounts counted that are not in the figure; future transactions in account amounts; months
of spending worked out without refunds and always over three months; next month's name on the last day of
a month; "set by hand" depending on order.

Left for the new page:

- The page ignores "Viewing as" while the dashboard's net worth follows it. Nothing says so.
- "Confirm all" covers every account with an old balance, also those not in the figure.
- In Glance the pace, its marks and the milestones in Detail tell the same thing three times.
