# Reports: what the page does today

Routes `/reports`, `/reports/summary`, `/reports/full`. Code: `internal/screens/reports_*.go` (below without the folder; `annual` is `reports_annual.go`, `sections` is `reports_sections.go`) and `scopeselector.go`. Logic: `internal/reports`, `reportview`, `reportrange`, `savedreports`, `reportsnap`, `methodology`, `spendmix`, `schedulec`, `capgains`, `esttax`, `taxgather`, `provenance`, `provisional`, `vitals`. The kernel area `reports` is empty so far. Everything here was read in the code; nothing was run.

## What it is for

An "annual review" of the household's money: what came in, what went out, what was kept, where it went, and what to do about it. It grew into a report about everything: 14 numbered sections, of which about half repeat other pages.

## What decides the figures

- **Window** (`reportrange.go:28-54`, picker `reports_range.go:64`): Last 12 months (standard), Last calendar year, This year so far, Last 6 months, Last 3 months, or chosen months, first and last included, at most 120. Always whole calendar months, the current one included. The last month is that of the period in the top bar (`annual:174-179`). A bad choice falls back to 12 months. Remembered.
- **Compare with**: The same months last year (standard), The period just before, Nothing. Both windows are written out: "Showing Jan 2026 – Dec 2026, compared with Jan 2025 – Dec 2025."
- **Scope** (`scopeselector.go`): institutions, owners with "Shared", account types, single accounts. Works inside "Viewing as" of the top bar (`annual:151`). Remembered; the panel opens by itself while a scope is on. Sections that ignore it say so with the chip "Household-wide" (00, 06, 07, part of 09) or in a sentence (01, 12); 13 ignores it without saying so.
- **Counted**: transactions dated in the window, those later this month included, in the main currency. Transfers and transactions marked "exclude from budgets and reports" are not. Income is every positive amount, spending every negative one (`ledger.PeriodTotals`). Refunds linked to a purchase are taken off it (`reports/netting.go`), but not everywhere, see Defects.
- **Kept** is income less spending. **Savings rate** is kept divided by income, cut down to a whole percent.
- **Category** of a split purchase: that of each line. "Roll up subcategories" adds them to their parent; remembered (`annual:206`).
- **Payee** is the text of the transaction, upper and lower case alike (`reports/payees.go`); the payee field is not used. **Member**: shared equally between the owners of a transaction (`reports/members.go:45`).

## From top to bottom

1. **Tabs** Summary (standard) and Full, each with a sentence about itself.
2. **Masthead** (`annual:565-675`): "Annual review", the window, a verdict in a sentence and the health score "82/100 · Good" with a link to `/health`. Then **Income**, **Spending**, **Kept** with "49% of income kept", **Net worth** at the end of the window with its change, a small line and a link to `/networth`. Each figure opens "How is this number built?": transactions and accounts counted, window, transfers and marked transactions left out. A chip "December is in progress, 22 of 31 days".
3. **Window and comparison.**
4. **Notices**: not final (last statement reconciled through a day, or none; balance checkpoints left out with their amount, `provisional_notice.go`); rows that look like unlinked transfers, with the income and spending they add by currency and **Review them** (`transfer_leak.go`); some figures could not be calculated; the position is unavailable; goals without a state.

### Summary

**Top strengths** (first 3 of 01), **Top risks** (3 lowest health factors under 70), **Recommended actions** (first 3 of 10), **Core trends** (income, spending, kept, debt, net worth), a link to the full report (`annual:1139-1251`).

### Full

A bar (scope, metrics, saved views, "Turn into action", export, snapshot, life events) and an index of numbered buttons that marks the section being read. Each section has **Ask AI**, which opens the assistant with its figures (`annual:1564`), and 01 to 10 have **How this is computed**: formulas, what is left out, benchmarks with their source (`internal/methodology`).

| No. | Section | What it shows |
|---|---|---|
| 00 | Where you stand (`reports_vitals.go:30`) | Averages of the last 6 active months: in, out, kept, savings rate, free after debt minimums. A bare month, liquid cash, months covered, fund target, runway. Total debt, minimums, their share of income, blended rate, months to debt-free, card use |
| 01 | What's strong (`annual:692`) | Health factors of 70 and more. Wins: days without spending, best month, up to 3 categories cut by more than $50, goals reached, 3 or more months of runway |
| 02 | Money flow (`sections:124`) | Diagram: 5 income sources and the rest, 10 categories and the rest, savings or "from savings". Table "Where each $100 of income went". Drill to transactions |
| 03 | The year in motion (`sections:207`) | Table by month: income, spending, net, kept %; months without anything are left out; a month opens its transactions; "in progress". Heaviest and lightest month, without the current one. Number of purchases, average and middle one. Spending by weekday. Lines for cash flow, savings rate, net worth, credit score |
| 04 | Categories reviewed (`sections:502`) | A sentence with the largest category and the biggest change. Bars for 12 categories and the rest, with share and change. Up to 10 tags on the same scale, noting that tags overlap. Folded table: total, by month, trend, change, share; categories that fell to zero folded below. A category opens its transactions |
| 05 | Where it actually goes (`sections:630`) | 6 payees with a small line, each opening its transactions; 6 biggest expenses; 4 biggest deposits, equal ones counted together; income by source; spending by member, from 2 members on |
| 06 | Goal progress (`annual:755`) | Every goal: set aside of target, saved, by when, state. Link to `/goals` |
| 07 | Budget adherence (`annual:819`) | Monthly budgets: up to 12 cells, within, up to 10% over, over. Others: spending against the limit of a year. "x of y stayed within". Link to `/budgets` |
| 08 | Watch list (`annual:891`) | Categories at least 25% higher in the last month than in the first and at least $100 in all, 6 at most; 8 subscriptions with yearly cost; 5 price rises |
| 09 | Problem spots (`annual:948`) | Health factors under 70, months with more spending than income, negative cash flow, transfers entered twice, fees and interest with 8 charges (found by words such as "fee" and "interest", `reports/costs.go`), debts with interest a year, 5% or more without a category, missed goals |
| 10 | The plan (`annual:1069`) | 3 health steps, up to 3 categories to trim to their usual month, the most expensive debt, fees from $25, review of 3 or more subscriptions. Each with a link |
| 13 | Commitments and choices (`reports_spendmix.go`) | Fixed, irregular and chosen spending by the class of the category, share chosen, amount without a category. Table "How far budgets landed from plan" |
| 12 | Business and tax (`reports_tax.go`) | Deductible spending by line of Schedule C, with what has no line yet; sales: short and long term, proceeds, cost, how much of a loss counts, mixed methods, each sale; estimate for the quarter from three entries: rate, last year's tax, paid so far. Always the whole household |
| 11 | Appendix, folded (`sections:769`) | Deductible totals by category with drill; return of each investment account; spending by a field of one's own, with a choice of field |

"Unavailable" replaces a section whose figures fail.

## Actions

| Action | What it does |
|---|---|
| Report metrics (`sections:807`) | A window with the formula builder and every `report_*` figure |
| Save view (`reports_saved.go`) | Name for period, scope and window. The same name replaces; at most 20, the oldest goes without a word. Apply, delete, no undo |
| Saved scopes (`scopeselector.go:151`) | A second set of saved views, for the scope alone, in the household's data |
| Turn into action (`reports_actions.go`) | A to-do "Follow up on the … report" due in 7 days; open the review inbox; Budgets; add a goal |
| Snapshot (`reports_snapshots.go`) | Freezes income, spending, 6 categories, 6 payees, with window, scope and day. At most 24, the oldest goes without a word. Opens read-only; payees are saved but not shown; delete, no undo |
| Life events (`reports_events.go`) | Events of the time as labels, "Manage events" |
| Save as PDF / Print (`annual:1758`) | The browser's print window, with the tab as it is |

**Files** (CSV, amounts without a currency sign, texts guarded against formulas):

| File | Columns |
|---|---|
| Spending by category; income by source | Category, Amount, Prior, Change % (income: always without comparison) |
| Top payees (10); biggest expenses (10) | Payee, Amount; Description, Category, Date, Amount |
| Spending by member; by own field | Member or field, Amount |
| Month by month | Month, Income, Spending, Net, Savings rate % |
| Tax summary, of the calendar year in which the window starts | Tax year; Category, Income, Expense, Net; TOTAL |
| `schedule-c-<year>.csv` | Line, Description, Amount, Categories; Total; Not assigned to a line |
| Deductible totals; investment return | Category, Deductible Expense, TOTAL; Account, Invested, Current value, Gain, Return % |

File names carry the top-bar period and not the window (`reports/exportname.go:25`).

## States

- **Empty**, no income and no spending in the window and no scope: "No spending in this period yet." with **Add transactions** (`/transactions`), in place of everything, also the choice of window (`annual:1275`).
- **Not ready**, a general message. No loading state: the page is worked out before it is drawn.
- **View-only members** are not treated differently.

## Addresses, keys, memory

- `/reports` shows Summary. The names `evidence`, `annual`, `details` and `detail` mean Full (`reportview/tab_route.go:39`). `#rpta-04` and the other section names switch to Full and scroll there; Budgets and Categories link so (`budgets_tiles.go:1510`). Window, comparison and scope are not in the address.
- No shortcuts of its own.
- Linked from: navigation, digest notification (`notify/routes.go:31`), assistant, Insights, Home tiles, Budgets, Categories.
- Remembered: `cashflux:report-range`, `cashflux:report-scope`, `cashflux:tax-plan`, roll-up, `cashflux:report-snapshots`, saved views.

## Known wrong results. Do not copy them

| Issue | What is wrong |
|---|---|
| [#546](https://github.com/monstercameron/CashFlux/issues/546) | The tax estimate takes the last 12 months for this year so far: $22,196 asked for where $4,500 is right. 110% is never used; wages count as business income |
| [#547](https://github.com/monstercameron/CashFlux/issues/547) | A monthly limit next to a year of spending, and a year's limit next to 3 months |
| [#548](https://github.com/monstercameron/CashFlux/issues/548) | One missing exchange rate gives "No spending in this period yet", $0.00, or amounts missing without a word |
| [#549](https://github.com/monstercameron/CashFlux/issues/549) | Refunds and splits: payees, members, categories, tax and snapshots do not add up to Spending |
| [#551](https://github.com/monstercameron/CashFlux/issues/551) | Tax figures of the last 12 months under the name of one year; two tax files that disagree |
| [#552](https://github.com/monstercameron/CashFlux/issues/552) | An unfinished month against a whole one; averages and no-spend days over months without records; 0% kept without income |
| [#553](https://github.com/monstercameron/CashFlux/issues/553) | A category opens its transactions of all time; only the first of several accounts; dollar signs for everybody |

Confusing, not wrong:

- Sections are numbered 10, 13, 12, 11, and the index leaves the last three out.
- "How this is computed" of 08 explains credit use and the emergency fund, that of 09 unusual spending; neither shows those (`methodology.go`).
- Two kinds of saved views, a remembered scope and "Viewing as" can all narrow the same figures.
- "Annual review" and "a year of income" stay when the window is 3 months.
- A budget up to 10% over counts as "near" and its months as within.
- The page has to be on Full for export, scope, saved views and snapshots.
