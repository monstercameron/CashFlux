# Investments: what the page does today

Route `/investments`. Issue #362. Code: `internal/screens/investments*.go`, two dialogs in `internal/app/investaddhost.go`
and `investpooleedithost.go`. Logic: the pure packages `investview`, `portfolio`, `taxlot`, `investincome`,
`holdingimport`, `benchseries`, `ledger.AccountNetValueSeries`. The kernel area is still empty. Paths below are
under `internal/`. Read from the code; the app was not run.

## What it is for

What is held in investment, retirement and crypto accounts, what it is worth, what it gained since it was
bought, how the accounts developed, and what a sale brought. The app fetches no prices: every price is typed or
imported.

## What decides the figures

- **Which accounts**: kinds investment, retirement and crypto that are not archived (`investview/model.go:91`).
  Accounts left out of net worth count here all the same. "Viewing as" and the period of the top bar do
  **not** apply.
- **Holding**: shares (fractions allowed), total cost, price per share in whole cents, day of the price, kind of
  security, asset class, sector, region, yearly fee (`domain/entities.go:1829`). It has no currency; all pages take
  the household's.
- **Value** = shares × price, rounded. **Gain** = value − cost. **Return** = gain ÷ cost, and 0% when the cost is 0
  (`portfolio/portfolio.go:47-65`). **Weight** = value ÷ value of all holdings.
- **Portfolio value** = value of all holdings + balances of the accounts that have *no* holdings. Cash beside
  holdings is not in it (`investview/model.go:124-162`).
- **Reconciliation**: holdings + "cash & untracked" = balances of all investment accounts, which is the figure
  Net worth uses. When the holdings are worth more than the balances it says by how much the balances are
  behind, for the sum of all accounts (`portfolio/reconcile.go:77`).
- **Growth**: balances of the accounts before each cutoff: 5 points in 4 weeks for 1M, the first of each month
  for 6M and 1Y, and now (`screens/investments_tiles.go:154`). The change is last minus first point.
- **Returns** (`portfolio/performance.go`): time-weighted ("The investments returned"), money-weighted ("You
  returned") and the difference ("The timing of your contributions cost"), all per year, from the points of
  the chart. Under 30 days only the return of the window. Paid in or out is a transfer to or from an account that is
  not an investment. An account that starts within the window counts with its opening balance from the beginning.
- **Realized gain** (`taxlot/taxlot.go:136`): the proceeds are spread over the purchases that are used up, in the
  order chosen: oldest first (standard), most expensive first, newest first. The last part takes the cents that are
  left. Held for more than a year is long-term. The purchases must cover the whole holding, else no sale can
  be recorded. Shares and cost of the holding become what the remaining purchases say.
- **Paid out** (`investincome/investincome.go`): income of the last five years linked to the holding, and its part
  of what the shares cost; "a year" only from two payments that cover 90 days. Income without a holding is
  added up but never shown.
- **Fees**: value × yearly fee for the holdings that have one, and how much of the value they cover
  (`portfolio/fees.go:57`). **Drift**: share of each class minus its target, and the amounts that would close the gap
  (`portfolio/rebalance.go:90`).
- **Old price**: more than 30 days (`screens/investments_row.go:420`).

## From top to bottom

1. **Summary**: portfolio value; the reconciliation in one line, per account in a tooltip; "Net worth counts the
   investment-account balances, not the tracked-securities value."; link to `/networth`. With holdings also gain or
   loss, return and cost.
2. **Portfolio growth**: 1M, 6M, 1Y (standard); value now, change with arrow and percent, area chart, returns with the
   number of days, values and transfers behind them. **Compare against a benchmark**: name and a pasted
   table of dates and values; then "You are 4.2% ahead of S&P 500 over this window", both changes, the number of
   points, how many fell outside; **Replace**, **Remove the comparison**. One series at a time.
3. **Toolbar**: **Formula builder** (the shared one, closed on each visit), link to Accounts, **Add security**, **Paste
   positions from a brokerage**.
4. **Securities**, largest value first. Each card: kind, name, ticker, class; shares, price, cost, "priced 3 Jan 2026" or
   "price date not recorded", marked when old; weight as a bar; value; gain with percent. In the card:
   - **Purchase history (n)**: date, shares, cost, "held under / over a year", remove; add one; a warning when the
     purchases do not cover the shares. It changes neither shares nor cost of the holding.
   - **Record a dividend**: amount, day, note. Books an income transaction in the account, linked to the holding.
   - Menu: **Update price** (price and day), **Record a sale** (shares, received, day, which shares; shows gain and its
     split before saving), **Close position** and **Delete record**, which both delete the holding after a question.
5. **Asset-class allocation**: fees in one sentence; bars by kind and by class; by sector and region once one holding
   has them.
6. **Drift from your targets**: only when targets are stored. Nothing in the app can store any.
7. **Accounts & charts**: a card for every account with its growth and a link to its transactions; **custom charts**
   that add up chosen accounts, with New, Edit, Delete. Each gives formulas `pool_<name>_value`.

**Add a holding** (dialog): account, kind, ticker, name, shares, total cost, price, class. It stays open for the next
one. No day for the price. A holding cannot be edited; only its price can.

**Import** (in the toolbar): choose the account, paste a table separated by commas or tabs. The columns are recognized by
their titles and listed. A row with the ticker, else the name, of a holding in the account updates it; empty cells
change nothing. The preview says New, Update ("10 to 12"), Skipped with a reason. **Import n positions** saves them one by one.

## States

- **No investment account**: "Add an Investment, Retirement, or Crypto account to track your holdings here", **Add
  account**. **No holdings**: a sentence; summary without gain.
- **Loading**: summary, toolbar and securities at once, the rest about 0.3 seconds later.
- **A balance without an exchange rate, or damaged**: the total is "Unavailable"; growth and reconciliation as well.
- **Read-only member**: sees the forms; saving is refused.

## Addresses, keys, memory

No route parameters or shortcuts. Stored with the data: custom charts (`cashflux:invest:pools`). Stored and kept after
deleting all data: index (`cashflux:benchmark-series`), targets (`cashflux:rebalance-targets`). The length of the growth chart
is forgotten. Recorded sales are listed only in the tax section of Reports, for its period.

## Expected results

Checked by hand. The kernel's tests should give these figures.

| Case | Expected |
| --- | --- |
| Sample household: 412.6 at $41.20 (cost $13,100), 19.6 VTI at $293.50 ($4,420), 2 NVDA at $1,320 ($1,200), 6 TSLA at $251.50 ($1,800), 15 GME at $27.70 ($640), 12 PLTR at $67.90 ($500) | $16,999.12, $5,752.60, $2,640.00, $1,509.00, $415.50, $814.80; together $28,131.02, cost $21,660.00, gain $6,471.02, 29.9%. TSLA −$291.00, −16.2% |
| Bought 10 for $1,000 on Jan 10, 2024 and 5 for $800 on Nov 1, 2026; 12 sold for $1,800 on Dec 22, 2026, oldest first | Gain $480: long-term $500, short-term −$20. 3 shares left, cost $480 |
| The same, most expensive first | Gain $300: long-term $350, short-term −$50. 3 shares left, cost $300 |
| One free share sold for $50 | Gain $50, no return in percent |
| 0.145 shares at $1.00 | $0.15 (today $0.14, #626) |
| Balance $20,000, holdings $17,000 | Worth $20,000, of which $3,000 cash and other (today "$17,000", #628) |
| Holding without a cost, or without a price | Value or gain is unknown and says so (today: pure gain, total loss, #628) |
| Importing the same table twice | The second time changes nothing |

Tests that exist: `investview`, `portfolio`, `taxlot`, `investincome`, `holdingimport`, `benchseries`, `capgains`, all native.

## Defects

Wrong figures: import (#623), sales and purchases (#624), currencies (#625), cents and small prices (#626), returns and
the comparison (#627), portfolio value and unknown costs (#628), dividends (#629). Dead ends: fees, targets, editing (#630).

Confusing:

- Three figures compete for "what are my investments worth": portfolio value, the chart, and net worth.
- Kind of security and asset class say nearly the same, and "Stocks" and "stocks" are two classes.
- "Close position" and "Delete record" do the same and lose the gain; "Record a sale" is the right one for both.
- The words are those of brokers: securities, cost basis, realized, relieve, benchmark, drift, expense ratio.
- Typing 20 prices means opening 20 menus, and the same fund in two accounts needs its price twice.
