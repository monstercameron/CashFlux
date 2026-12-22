# Planning: what the page does today

Route `/planning`, in the menu as "Planning", subtitle "Scenarios and projections". Baseline for the port
(#344): everything here must still be possible afterwards, or be listed as dropped in the design.

Code: `internal/screens/planning.go`, `planning_prepared.go`, `planning_realdollars.go`,
`planning_retirement.go`, `plan_add_modal.go`. Logic: `internal/planningmodel` on top of `runway`, `cashflow`,
`safespend`, `afford`, `forecast`, `planning`, `inflation`, `retirement`, `montecarlo`. Nothing is in the kernel
yet. Numbers after a file name are lines.

## What it is for

Five tools under one another: whether cash lasts for 60 days, whether a purchase fits, net worth in 12 months,
saved what-if plans, and retirement.

## What decides the figures

All amounts are in the household's currency (USD when none is set) and about the whole household; "Viewing
as" and the period of the top bar change nothing.

| Figure | How it is worked out |
| --- | --- |
| Starting balance | checking, debit, savings and cash accounts in use, all transactions of any date (`ledger/liquid.go`) |
| Daily balances | that, and every recurring item on its days, for today and the 59 days after it. An item that is late moves on to its next day (`runway.go:52`). Low is the first lowest day, never above the start |
| Safe to spend | starting balance less bills due before the end of the month, less what goals with a day ask for this month (`planningmodel.go:243`). The same as on Home |
| A day until next income | safe to spend divided by the days to the next recurring income, rest dropped (`planning.go:494`); only when above zero |
| Balance on payday | the balance on the next day of the month that the pay day in Settings has, whatever the pay cycle is (`planning.go:400`). Hidden without a pay day |
| Warning level | "Warn me below", remembered; empty and negative are 0 |
| Average monthly net | income less spending of the last three whole months, divided by 3, transfers left out (`planningmodel.go:358`) |
| Net worth in 12 months | net worth, plus 12 times that. Twelve month ends; today is not on the chart |
| In today's money | that divided by one year of inflation; hidden when it is the same (`planning_realdollars.go`) |
| Affordability | safe to spend + months × (income less spending of **this month so far**) − reserve, against the price (`planningmodel.go:281`, `afford.go`) |
| A plan | month by month: the return on a balance above zero, then the monthly amount, then one-time amounts of that month. The monthly amount grows on each anniversary (`internal/planning/planning.go:81`) |
| Retirement savings | accounts of the kind retirement in use, all or nothing: one without a rate and there is no figure |
| Retirement projection | each year: the return, then the yearly amount, rounded once. In today's money, divided by inflation (`retirement.go`, proved in `formal/lean/CashFlux/Retirement.lean`) |
| How long it lasts | spending at the start of each year, rising with inflation from today on, for at most 40 years |
| Simulated futures | 2,000 runs with returns around the expected one and a fixed seed (`internal/montecarlo`) |
| Needed to stop working | a year's spending / 4%, and the first year in which the projection reaches what that costs then |

## From top to bottom

1. **Toolbar**: "Plan metrics" shows a formula builder at the end of the page, with `runway_buffer`,
   `runway_days`, `forecast_horizon` and `plan_<name>_end`, `_monthly`, `_runway` for every plan. "Manage
   recurring" leads to `/recurring`, "Net worth" to `/networth`.
2. **Cash runway**: safe to spend as the main figure, about how much a day; starting balance, projected low
   (red below zero), balance on payday; a verdict; a line of 60 days, with the warning level as a second
   line; the field "Warn me below". The verdict is "Your balance holds for the next 60 days." or "Dips below
   your buffer on Jan 2 — short $300.00." with a proposal: move an amount from the fullest account, all or
   part of it, with a link to `/transactions`; or "consider delaying a bill or adding income".
3. **Can I afford it?**: purchase amount, in how many months (0 or empty is now), a buffer to keep (optional,
   remembered). Answers while one types: projected balance, what is safe to spend then, and "Yes — this fits
   your projected cash.", or "Short by …" with "Affordable in about 4 months at this pace." or "Your cash
   flow won't cover this without more income."
4. **Net worth in 12 months**: the figure, the average monthly net, "goes negative around May 2027" when a
   month end is below zero, the figure in today's money, the sentence it is based on, a line by month.
   "Trim monthly spending" adds a second line and "— $2,400 more". "Compare with plan", shown when there are
   plans, adds a line for one and the difference.
5. **Savings & spending plans**: "Add plan" and a row for each: name, months, start, amount a month, final
   balance, "Starts $19,000 → ends … by Jul 2029", a small chart with a line at zero, and "Money lasts ~4.3
   months" with a warning sign, or "Stays positive through 36 months". Red only when the money runs out. The
   menu of a row has "Delete plan".
6. **Retirement**: "Projected from 2 retirement account(s), $50,000 today"; five fields that save by
   themselves: years until you retire, added each year, spending each year (in today's money), expected
   return, expected inflation. Then: savings in today's money and in that of the year, their parts (now,
   added, growth), how many years they last or what is left after 40, in how many of the simulated futures
   the money lasted (amber below 80%), the first year that could not be paid in full, how that was
   simulated, what one needs to stop working and when, where the 4% come from, and the assumptions again.

Above the page the app shows the **Smart** findings of this page, when they are switched on
(`smartengine/planning.go`): repeating charges that are no items yet (P1), a buffer the size of a usual
month (P4), what goals take of the monthly net (P5), how much months differ (P6), an extra payment on debt (P8),
the spending at which nothing is left (P9), and a large yearly or quarterly bill within 75 days (P10, with
"Add a to-do"). An "i" at the projected net worth explains it.

## Actions

| Action | Rules |
| --- | --- |
| Add a plan | A dialog that stays open: name, months (standard 12), start, taken from an account if one likes, amount a month (+ in, − out), one one-time amount and its month, yearly growth, yearly return. Name and months are required, a one-time month must lie within the plan. Rates count from above −100 to 100. It says "Added … ✓" and empties the fields. |
| Delete a plan | Asks first. |
| Retirement fields, warning level, reserve | Save as one types or leaves the field, without a message. Text that is no number is ignored. |

A plan cannot be changed. The form knows one monthly and one one-time amount, but the sample household has plans
with two one-time amounts, and the store takes any number with names.

## States

- **Loading**: none; the page appears when it is worked out.
- **Empty**: without recurring items the runway asks for them, with a button to add one. No plans: "No plans yet.
  Add one to see where you'd land." No retirement account: "Mark an account as Retirement and this will project it
  forward." No year: "Set how many years until you retire to see a projection."
- **Not enough history**: none. Months without records count as $0 (#600).
- **Missing rate**: an account without one is left out of net worth and named. An item, a transaction of the last
  three months, or a retirement account without one takes its tool away.
- **Cannot be worked out**: each tool alone, with the technical English text of the error, or a sentence in
  English that cannot be translated.
- **View-only member**: sees all buttons. Adding a plan is refused with a technical text, deleting without a word.
  Retirement, inflation, warning level and reserve can be changed.

## Links, addresses, memory

- No route parameters and no shortcuts of its own.
- Leads to `/recurring`, `/networth`, `/transactions`. Debt, the Smart cards and nine findings, three of them of other pages, lead here.
- With the dataset: warning level and reserve (`cashflux:planning:config`), plans.
- Kept when the dataset is emptied: retirement (`cashflux:retirement-plan`, `{years, contribution, spend,
  returnPct}`) and inflation (`cashflux:inflation-pct`, standard 3%), which is one setting for the whole app.
- Purchase, trim and comparison are forgotten when one leaves.
- The assistant reads plans and assumptions; its own forecasts by account are `internal/assistantdata`.

## Expected results

Worked out by hand from the rules above, for a fixed day, so that the kernel's tests can start from them. "Right"
is what the new page must show.

| Case | Today | Right |
| --- | --- | --- |
| Net worth $50,000, three whole months of +$900 | $60,800; in today's money at 3% $59,029 | the same |
| The same with 0% inflation | no line for today's money | the same |
| Net worth $2,000, −$500 a month | below zero for the first time in month 5 | the same |
| One whole month of +$900 and nothing before it | $300 a month | $900, "from 1 month" |
| No whole month | $0 a month, a flat line | no forecast |
| Plan: $19,000, +$400 a month, +$1,500 in month 6, −$60,000 in month 36 | ends at −$25,100 | the same |
| Plan: $4,800, −$3,700 a month, 6 months | lasts 1.3 months | the same |
| Retirement: $200,000, $10,000 a year, 30 years, 7%, 3%, spending $60,000 | $1,016,396 in today's money, 26 years | the same (#538) |

## Defects and confusing behaviour

Wrong figures, filed with examples: **#598** cash runway, **#599** affordability, **#600** forecast and
comparison, **#602** plans, **#604** retirement. #537 (safe to spend) and #534 (three forecasts of cash) apply
here too. Fixed before: #538.

Left for the new page:

- Three amounts to keep: the warning level, the reserve, and the "minimum to keep" of the pay schedule in Bills.
- "Safe to spend" names two figures in one view: today's, and what is left after the purchase months from now.
- The page answers near questions with cash and far ones with net worth, and does not say when it changes over.
- The low point has no day, although it is worked out (`planning.go:489`).
- Plans are balances of their own; the page compares them with the household as if they were changes to it.
- Mostly one figure after another. Method, seed and 4% rule take as much room as the answer.
- Amounts too large to add make a plan's row show a wrong balance: the row uses the unchecked calculation
  (`planning.go:754`), the comparison the checked one.
