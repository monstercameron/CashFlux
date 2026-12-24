# Fix my finances: what the page does today

Route `/plan`. Page: `internal/screens/plan.go`. Logic: `internal/finplan`, with figures from
`internal/engineenv/healthvars.go`. Wording: `internal/i18n/en_plan.go`. Read from the code; nothing was run.

## What it is for

One next thing to do with money, from a known plan in a fixed order: the **Order of Operations** (The Money
Guy, nine steps, the standard) or the **Baby Steps** (Dave Ramsey, seven steps). Each step is judged from the
household's data or from two questions. The first step that is not done is the next move.

## What decides the figures

Always the whole household, today. "Viewing as" and the period of the top bar change nothing.

- **Savings rate** and **spending of a month**: the last three whole calendar months, always divided by three
  (`healthvars.go:94`). Refunds linked to a purchase are taken off; transfers do not count.
- **Cash**: checking, debit, savings and cash accounts in use, with all entries whatever their date, in the
  base currency (`assessment.go:88`).
- **Months covered**: cash ÷ spending of a month. Unknown without spending in those months.
- **Debts**: accounts of the liability class that are in use and not a mortgage, whatever their balance
  (`assessment.go:94`). High interest is a rate of **6%** or more (`finplan.go:33`).
- **$1,000** is in US dollars. Cash is converted to dollars for the comparison (`assessment.go:119`).

### The steps

Done, To do or Confirm, which means it cannot be judged.

| Order of Operations | Judged by |
| --- | --- |
| 1 Cover your deductibles | the second question: yes is done, no is to do, else Confirm |
| 2 Get the full employer match | the first question, in the same way |
| 3 Pay off high-interest debt | to do with a debt of 6% or more. Confirm when a rate is missing and no other debt is high, without accounts, or when the health factor "debt" fails |
| 4 Build 3–6 months of reserves | 3 months covered or more. Confirm without spending |
| 5 Fund a Roth IRA & HSA | a savings rate of 10% or more. Confirm without income, here and in 6 and 7 |
| 6 Max out retirement accounts | 15% or more |
| 7 Hyper-accumulate (25% of income) | 25% or more |
| 8 Prepay future expenses | always Confirm |
| 9 Pay off low-interest debt | done without a debt other than a mortgage. Confirm as in 3 |

| Baby Steps | Judged by |
| --- | --- |
| 1 $1,000 starter emergency fund | cash of $1,000 or more. Confirm without spending or a rate for USD |
| 2 Pay off all debt (except the house) | as step 9 above |
| 3 3–6 months of expenses saved | as step 4 above |
| 4 Invest 15% for retirement | a savings rate of 15% or more |
| 5 Save for kids' college, 6 Pay off your home early, 7 Build wealth and give | always Confirm |

## From top to bottom

1. **Hero** "Your roadmap", with an introduction for beginners. "Your next move", the title of the first step
   that is not done and one plain sentence about it. Three facts: the plan, "3 of 9 done", "Math-first" or
   "Debt-first". Below:
   - when that step is to do, a button **Use this playbook**. It opens Debt for a debt step (3; Baby 2),
     Accounts for a cash step (4; Baby 1 and 3), Investments for 5 to 7 (Baby 4 and 7). The other steps have no
     button (`plan.go:88`);
   - when it is Confirm, "Let's find your next move", "Answer 2 quick questions" and **Answer the questions**,
     which scrolls to them;
   - when all are done, "You've cleared every step". This cannot happen: both plans have steps that are always
     Confirm.
2. **Two quick questions**: "Do you get your employer's full retirement match?" and "Could you cover your
   insurance deductibles in cash today?", each with one line of help and Yes, No, Not sure. A press saves.
   "Your answers stay on this device".
3. **Which playbook?** Two buttons, the description of the chosen plan, and "Not sure? Leave it on Order of
   Operations". A press saves.
4. **The full ladder**: every step with number, title, status (the next one says "Do this now"), a plain
   sentence and a line on why. Not clickable. No amounts anywhere on the page.
5. **Know your credit, for free**: four links that open a new tab: AnnualCreditReport.com, Credit Karma,
   Experian, Chase Credit Journey, each with a description, and "CashFlux isn't affiliated with these
   services and earns nothing from them".

## States

- **Loading**: only "not ready" before the app has started; the rest is worked out while drawing.
- **Empty**, no accounts: the same page, asking for the two questions.
- **Exchange rate missing, amounts too large, a damaged balance**: the steps that need them say Confirm. No
  currency or account is named.
- **A stored choice nobody knows**: treated as not made.
- **Read-only member**: no difference; the choices can be changed.

## Addresses, keys, memory

- No parameters, no shortcuts. In the menu under Tools. No other page links here.
- `plan.framework` (`foo`, `ramsey`), `plan.q.match`, `plan.q.deductible` (`yes`, `no`, `unsure`), saved with
  the dataset. The assistant reads them and the assessment (`assess_financial_plan`, `financial_plan_config`).

## Defects and confusing behaviour

With examples in numbers in [#616](https://github.com/monstercameron/CashFlux/issues/616): a card at zero is
still high-interest debt, and nobody who owns one gets past step 3; a mortgage counts as paid off; money kept
in checking counts as retirement savings; an overdrawn account is no debt; the page asks for two answers it
already has and never gets further. In [#557](https://github.com/monstercameron/CashFlux/issues/557), cases 1
and 4: months covered up to three times too long in the first months, and planned entries counted as cash.

Confusing:

- A card that is paid in full every month is a debt whenever it has a balance.
- Every step is described twice, and the page names no debt, no amount and nothing that is missing.
- Under Baby Steps the two questions change nothing.
- Health and this page both say where to begin, from the same figures, and may name different things.
- Accounts taken out of the payoff plan on Debt still count here.
