# Debt payoff: what the page does today

Route `/debt`, label "Debt payoff", subtitle "Snowball vs. avalanche payoff plan" (`screens.go:110`). The baseline for
the port (#332): everything here must still be possible afterwards, or be listed as dropped in the design. Read from
the code; nothing was run.

Code, in `internal/screens`: `debt_widget.go`, `debt_tiles.go`, `debt_row.go`, `debt_coach.go`, `debt.go`,
`debt_accelerate.go`, `payoffcalc.go`. Logic: `internal/debtview`, `internal/payoff`, `internal/debtcoach`,
`internal/debtplan`. Nothing is in the kernel yet.

## What it is for

In what order to pay debts off, when that is done, what it costs in interest, and what paying more would change.

## What decides the figures

- **Debts**: accounts of the liability class that are not archived, of the whole household. "Viewing as" and the period
  of the top bar change nothing. An overdrawn checking account is not a debt here.
- **Owed**: the size of the balance without its sign (`debtview/prepare.go:140`), with entries of later days
  (`:101`), converted to the base currency at the saved rate.
- **In the plan**: every debt except mortgages, until somebody chooses otherwise (`Account.IncludeInPayoff`,
  `domain/account_payoff.go`).
- **Rate and minimum payment** of the account. A missing one counts as 0 (`prepare.go:208`).
- **Settings**, on this device (`cashflux:debt:config`, `uistate/financial_policy.go:24`): order, "avalanche" at first;
  extra a month, 0 at first, in cents of the base currency; card use to warn about, 30% and 75%, which no screen can
  change; "leave mortgages out", which nothing reads.
- **The clock of the device**, not the household's day.

### How the plan is worked out (`payoff/strategy.go`)

1. The money of a month is all minimum payments plus the extra, and stays the same until the end. When a debt is gone, its
   minimum goes to the others.
2. Each month: interest on each debt (balance × rate / 12, rounded to the cent), then the minimums, then everything
   left to one debt after the other: the highest rate first ("avalanche") or the smallest balance first ("snowball").
3. It stops as "never" when the total did not fall in some month, or after 1,200 months.
4. The first payment is in the current month (`payoff/date.go`), so one payment means "this month".

"Only the minimums" is the same with an extra of 0, so freed minimums still go to the next debt. The page does not say so.

| Example | Months | Interest |
| --- | --- | --- |
| $5,000.00 at 22%, $150.00 a month | 52 | $2,798.09 |
| the same at 0%, or without a rate | 34 | $0.00 |
| Mix: card $9,000.00 at 24.99%, minimum $250.00; student loan $18,400.00 at 5.5%, $210.00; store card $640.00 at 29.99%, $35.00. Avalanche | 81: store card after 25, card 60, loan 81 | $11,741.59 |
| the mix with $200.00 extra | 49: 3, 26, 49 | $5,761.44 |
| $2,900.00 at 24.99%, $60.00 a month: the interest is $60.39 | never | |
| Card $10,000.00 at 30%, loan $60,000.00 at 5%, minimum $200.00 each, $95.00 extra | today "never", right is 265 | $60,833.15 |
| No debts | page without a plan | |

They were worked out by a script with the same rounding, not by the Go code. Tests of the packages cover the same rules
with fixed data.

## From top to bottom (`debt_widget.go:73`)

1. **Summary** (`debt_tiles.go:259`), only with debts: "Total owed" of all debts; "Debt-free by January 2031." or "Plan
   clears $28,040 by January 2031" with "Excludes $213,480 not in the plan — see the ladder below."; link to Net worth;
   four chips: card limits used, all minimums a month, debts compared with assets, number of debts.
2. **Toolbar** (`:339`): jumps to nine sections; Formulas; Manage accounts; **Add debt**, which opens the form of an account.
3. **Plan bar** that stays in sight (`debt_coach.go:223`): method, extra, in the plan, debt-free date.
4. **Watch-outs** (`debt_coach.go:33`, rules in `debtcoach`), worst first, with a link each, or "Nothing to worry about":

   | Rule | When |
   | --- | --- |
   | over the limit; no minimum payment; minimum below the interest | critical |
   | card use high, card use to watch | from 75%, from 30% of the limit |
   | debts above assets | owed is more than owned |
   | high rate | 25% or more |
   | interest is most of the payments | half of the minimums or more |
   | slow | 120 months or more at the minimum |

5. **Payoff ladder** (`debt_tiles.go:421`, `debt_row.go`): debts in the plan by place, then the others by amount. Each:
   place, "Pay first" on the first, name, kind, "24.99% APR" when known, lender or bank, a bar "42% used · $2,900 available",
   "Min $250/mo · Due the 5th · carrying cost $187.42", "Bill $250/mo · 26 payments →", own fields, what is owed.
   Actions: Transactions, Edit, **In plan / Add to plan**. No debts: "No debts — nice."
6. **Tune your plan** (`debt_coach.go:302`): order; extra a month with − and + of $25, a field, "Suggest an amount" (a
   quarter of the minimums, or 1% of what is owed; `payoff/extra.go`), "Clear". Then debt-free date, time, interest and
   "That's 2 yr 8 mo sooner and saves $5,980.15 in interest versus paying only the minimums." Every change is saved at once.
7. **Strategy** (`debt.go`): snowball and avalanche side by side with months, interest and date, "Recommended" on the
   cheaper one, "Avalanche pays … less in interest", "$200 clears your debt 32 months sooner.", or "match here"; the
   order of completion with dates; a chart of both; **progress** "Paid off $3,160 of $28,040 (11%) since Mar 1, 2026" with
   Start tracking and Reset (`appstate/payoff_progress.go`, saved with the household).
8. **Two ways to pay this off faster** (`debt_accelerate.go`), with one debt or more:
   - *Every two weeks*: a debt and a term, 60 months at first. Half the payment 26 times a year: time and interest saved.
   - *Combine*: all debts, new rate (9%), term (48 months), fee (0%). The average rate today, the new payment, whether it
     saves interest, a warning when it only looks cheaper because it takes longer, and what the figures leave out.
9. **Credit**, only with a card, and **Loans**, only with a loan: short forms of [Credit habits](credit.md) and [Loans](loans.md).
10. **Payoff calculator** (`payoffcalc.go`) for a debt that need not be in the app: balance, rate, monthly payment, extra. Time,
    date, interest, all paid, what the extra saves; for a payment that is too small, the smallest one that works.
    Nothing is kept. Link to Planning.
11. **Learn** (`debt_coach.go:472`): five questions with answers. **Formula builder**, when opened from the toolbar.

## States

- **No debts**: ladder with its empty text, calculator, "ways to pay faster" and Learn; the rest is absent.
- **All debts out of the plan**: the ladder shows them; plan and strategy say that nothing is in the plan.
- **Exchange rate missing**: "—" and which currency; no plan, no places. The rows in other currencies keep their amounts.
- **Never**: "Your minimum payments don't cover the interest…" instead of a date.
- **Rate missing on a debt**: the row leaves the rate out; the plan goes on with 0%.
- **Read-only member**: changing an account is refused with a message. Order and extra are saved, because these settings are
  written without asking who may.
- Some errors of the calculation reach the screen as they are in the code (`debt.go:168`).

## Addresses, keys, memory

No parameters, no shortcuts. Remembered: order, extra, start of tracking, open questions. Accounts, Net worth, Health,
Allocate and Reports link to `/debt`.

## Defects

**Wrong figures, not to be copied**

- **#642** Overpaid cards count as debt; a missing rate as 0%; later entries count today; some plans "never" end; two debts
  with the same name share a place; the extra has no currency; the chart ends a month late; the interest warning mixes two
  sets of debts; the interest of a row is cut off.
- **#644** Combining ignores the fee, adds up currencies, skips debts and compares with the minimums instead of the plan.
- **#645** Taking a debt out of the plan counts as paying it off.
- **#559, #560, #541, #561** for the parts shared with Loans and Credit, and for payments that lower a loan by their
  interest too.

**Confusing**

- The date is said in up to six places and the order in three. The choice of the order is there twice.
- Snowball, avalanche, APR, carrying cost, ladder, viable: words of advisers.
- "Pay first" names a debt, and the page never says how much to pay on it or by when.
- "Decades at the minimum" is the title from ten years on.
- The extra is saved while trying, so a look at "what if" changes the plan of the household.
- The suggested amount does not say where it comes from, and does not know what the household can spare.
- Jumping by nine names shows that this is several pages. "Two ways to pay faster" is missing from the jumps.
