# Financial health: what the page does today

Route `/health`. Page: `internal/screens/health.go`, `health_analysis.go`, `scorering.go`. Logic:
`internal/healthscore` (the score), `internal/engineenv/healthvars.go` (its inputs),
`internal/healthview` and `internal/resilience` ("what if"), `internal/moneyleaks`,
`internal/reports/annual.go` (`TrimTargets`), `internal/vitals/trend.go`, `internal/uistate/healthtrend.go`
(saved scores). Read from the code; nothing was run.

## What it is for

One score from 0 to 100 for the finances of the household, the six factors behind it, what would happen
if something went wrong, and where to look first.

## The score

A weighted average of the factors that apply. The weight of a factor that does not apply is spread over
the others in proportion. With fewer than two factors there is no score (`healthscore.go:216`).

| Factor (key) | Weight | Value | Points | Target |
| --- | --- | --- | --- | --- |
| Savings rate (`savings`) | 25 | share of income kept, cut to whole percent | 0 at 0%, straight to 100 at 20% | 20% or more |
| Emergency fund (`emergency`) | 25 | cash and savings ÷ spending of an average month | 0 at 0, 25 at 1 month, 60 at 3, 100 at 6 | 3 to 6 months |
| Debt payments (`debt`) | 20 | minimum payments ÷ average monthly income | 100 up to 15%, 50 at 36%, 0 from 43%; 100 without debts | under 36% |
| Budget adherence (`budget`) | 10 | share of budgets that are not over | the share itself | 100% |
| Credit utilization (`utilization`) | 10 | balances ÷ limits of all accounts with a limit | 100 up to 10%, 70 at 30%, 0 from 80% | under 30% |
| Net-worth trend (`nw-trend`) | 10 | change since the first day of the month six months ago | 0 at −10%, 40 at 2%, 80 at 5%, 100 at 10% | 5% or more |

- **Deduction**: 15 points when more was spent than came in (`healthscore.go:320`). Never below 0.
- **Bands**: 80 Excellent, 60 Good, 40 Fair, 25 Needs work, below that Critical.

### What the figures are taken from (`healthvars.go:82`)

- Income and spending: the last three whole calendar months, divided by three. Refunds linked to a purchase
  are taken off it. Transfers and transactions left out of reports do not count.
- Cash and savings: checking, debit, savings and cash accounts in use, with all entries whatever their date.
- Budgets: each over its own period, this one so far. When less than a tenth of the month has passed
  (about the first three days), the period that contains the end of last month.
- A factor applies when there is income (`savings`, `debt`), spending (`emergency`), a budget, a credit
  limit, or a net worth above zero six months ago.
- One amount without an exchange rate removes the factor it belongs to.
- Always the whole household, today. "Viewing as" and the period of the top bar do not apply.

## From top to bottom

1. **Hero.** A ring with the score, coloured from red to green; "out of 100"; the band; the change "since last
   month" (▲, ▼, none, or "First reading"); "Resilient for 4 mo with no income"; a warning when more is
   spent than earned. **Why this score**: a bar of the points each factor adds, with a legend.
   A fold **"How this number is made"** shows the formula `health_score` as it is saved.
   Button **Health metrics**: opens the formula builder at the end of the page and scrolls there.
2. **What if something goes wrong?** Not without a score. "Nothing here changes your data."
   - Without income: how long the cash covers everything, at most 120 months.
   - **Pay cut** of 10, 20 (standard), 30 or 50%: what is left each month, or how long the cash lasts.
   - **Surprise bill** of 500, 1,000 (standard), 2,500 or 5,000 in the base currency, and one of the whole cash
     plus a month of spending when that is above 5,000: the cash left, or what goes on a card and its interest.
   - **Card rate hike** of 3, 5 (standard) or 10 points: more interest a month and a year; or no card balances.
   - Each part says on its own when it cannot be worked out. The choices are forgotten on leaving.
3. **One tile for each factor**, in the order of the table: value, target or "✓ On target", the period it was
   measured over, a bar for the value with a mark at the target, one sentence on why it matters, and
   **Act on this**. A fold says how it is measured and scored, with the formula, the name of its engine
   variable, its points and share, and a worked example with invented figures. A factor that does not apply says "Not applicable to you".
4. **Where the money leaks.** Not without a score.
   - Recurring items: total a month and a year, how many, share of income, the three largest. Link to
     `/recurring`. Or "No recurring charges on file yet."
   - Spending creep: at most three categories whose average of the last three whole months is above their
     median over twelve, and at least 20 a month; largest difference first. A row opens
     `/transactions` with that category. Or "Nothing creeping".
5. **Where to focus next**: up to three factors with fewer than 90 points, lowest first, each with one fixed
   sentence and its target. A row opens the page of the factor. Then: "Calculated on your device from your
   own data, never uploaded or shared."
6. **Score history**, from two saved months on: a chart of up to twelve months and one sentence: recovering,
   up or down several months in a row, up or down overall, or steady.

**Act on this** and the steps lead to: savings `/transactions`, emergency `/goals`, debt `/debt`, budget
`/budgets`, utilization `/credit`, net worth `/networth` (`health.go:702`).

## Expected results

Worked out by hand from the code for Dec 22, 2026; the tests of `internal/healthscore`,
`internal/healthview`, `internal/resilience`, `internal/vitals` and `internal/engineenv` cover the same
rules with fixed data. "Right" is given where it differs. Amounts of income and spending are by month.

| Case | Shown today | Right |
| --- | --- | --- |
| $4,000 in, $3,520 out, $8,096 cash, $480 minimum payments, 5 of 6 budgets kept, $2,100 owed of $5,000, net worth up 3.1% | 12% (60 points), 2.3 months (48), 12% (100), 83% (83), 42% (53), 3.1% (55); score 66, Good | the same |
| Without the card | the other five, weights 28, 28, 22, 11, 11; 68, Good | the same |
| $3,000 in, $4,500 out, $9,000 cash, no debts, budgets kept, net worth down 40%, no cards | −50% (0), 2.0 months (43), no debt (100), 100% (100), −40.0% (0); 45 less 15 is 30, Needs work, with the warning | the same |
| The same household, nothing in, $3,000 out, $9,000 cash | 3.0 months (60), 100% (100), −40.0% (0), two factors "not applicable"; 56, Fair, no warning | the savings factor counts as 0 |
| Records since Nov 1 only: $4,000 in, $3,000 out, $6,000 cash | 6.0 months (100) | 2.0 months (43) |
| Dec 2, budgets of December untouched, November kept in 4 of 6 | 66%, "Last completed period" | the same |
| Cash and one card, nothing else | one factor: "Not enough data" | the same |
| "What if", first case: pay cut of 20% | "burn through the buffer in about 2 yr 1 mo" | the same |
| "What if", first case: bill of $1,000; card rates up 5 points | $7,096.00 left; $8.75 a month, $105.00 a year | the same |

## Also shown elsewhere

- **Dashboard tile**: the same score, the change, the weakest factor with target and period, a link here, and
  a chip that asks the assistant to explain the score. This tile, and only this tile, saves the score of the
  month (`health.go:281`).
- `/plan`, the reports, the assistant, widgets and formulas use the same inputs (`engineenv.HealthInputs`).

## States

- **Too little data**: the ring shows a dash, the band "Not enough data"; the six tiles are there; "what if",
  leaks and steps are not. On the dashboard: "Add income, accounts, or budgets to see your score".
- **Loading**: none; everything is worked out while drawing.
- **Failed**: a factor that fails looks like one that does not apply. "What if" says "This estimate is unavailable".
- **Read-only member**: no difference. The page changes nothing but the saved scores.

## Addresses, keys, memory

- No parameters and no shortcuts. Old names of the page: none.
- `cashflux:health:trend`: month, score and band of the last twelve months in which the dashboard was
  opened with the tile on it. The assistant can read it.

## Defects and confusing behaviour

Wrong figures, with examples in numbers, are in [#557](https://github.com/monstercameron/CashFlux/issues/557).
In short: with less than three months of records months covered is up to three times too long; losing all
income raises the score; an overpaid card is credit in use; planned entries are cash; loan payments booked as
transfers are left out of "covers everything"; bills are compared with the income of the month so far;
budgets that only track always count as kept; and the parts shown do not add up to the score.

Confusing:

- The same factor appears up to four times: in the bar, its tile, the steps, and months covered twice more.
- `/credit` has another score from 0 to 100, with the same bands.
- "How this number is made" shows the formula as somebody edited it, but the score shown is not worked out
  with it. The text in Studio says that editing it changes `/health`; the text here says it does not.
- The bar of a factor announces its place on a scale ("60"), not its value ("3.6 months").
- Months without a visit to the dashboard are missing from the history, and the chart does not say so.
- Cards without a limit are not part of credit in use, and nothing says so.
