# Fix my finances

Baseline: [pages/fixplan.md](../pages/fixplan.md). Issues: #401 (page), #402 (phone). Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind
**What should we do first, and how?** A **story**: the first step in a sentence, what it rests on with the button that does it, then the whole plan in order. On an ordinary day a person looks whether the step has changed. On a bad day, with a full card and nothing saved, they want one thing to do and no list of worries. Only what cannot wait stands before it: an account below zero and a bill that is late.

**The border with Health: Health judges, this page acts.** There is no score, no grade and no "good" here. Where a figure is Health's, this page links to `/health?open=<word>`. The steps themselves happen on Debt, Accounts and Goals; this page opens them at the right place, filled in. It saves only what nobody can read from the records: the answers, and which plan.

**It stays a page of its own** (asked in #401). Home answers "can I spend today", and this answer changes a few times a year. It needs evidence and sometimes a question, and Home has room for neither.

**Records decide what they can, a person decides the rest.** Debts and savings are judged from the records, and nobody can tick them. Pay, insurance and retirement plans are asked about, one question at a time and only when the plan gets there. The savings rate no longer stands in for retirement savings (#616). Every step but the last Baby Step can become done, and nothing is asked twice.

## 2. The answer
From `Page.Steps[Page.Now]`. Bold amounts are `design.Figure`, in ink; the amount of an overdrawn account is `Bad`. Names are `design.Word`: a figure never wraps, and a long name has to.

| The step | Sentences |
|---|---|
| Expensive debt; every debt but the house | Pay off Visa first. You owe **$2,140** on it, at 26.9% a year. (no rate entered: You owe **$2,140** on it.) |
| One of them is overdrawn | Bring Everyday Checking back above zero first. It is overdrawn by **$86**. |
| Three months | Save **$5,100** more first. Your cash and savings would then last 3 months. |
| The first $1,000 | Save **$580** more first. That gives you $1,000 for surprises. |
| Cheap debt; the house | Next, pay more than you have to on Mortgage. You owe **$212,400** on it, at 3.1% a year. |
| Answered "No" or "Not yet" | One sentence for each step, section 8: Get all of your employer's money first. It is part of your pay. |
| Answered "Not sure" | First find out what your insurance deductibles are. |
| A question, nothing done yet | Answer 2 questions to see what comes first. |
| A question later on | Answer 1 question to see what comes next. |
| Something is missing | Add the interest rate of Visa to see what comes next. / Add an exchange rate for **CHF** to see what comes next. / The next step needs one whole month of your spending. You can see it from **Jan 1**. |
| The last Baby Step; everything done | What is left has no end: keep investing, and give. / All 9 steps are done. Look again when your pay, your debts or your family change. |
| An account is overdrawn or a bill is late, whatever the step is | First settle what cannot wait. After that, step 1 is next: Cover your insurance deductibles. (everything done: the first sentence only) |
| No account | No answer. The empty view (section 5). |

**Links** under it (`Opening.Links`): **Visa was last confirmed Nov 17** → `/accounts?confirm=<id>`, when a balance the step rests on is old (`Page.Old`); not for view-only members. 

**What cannot wait comes first** (decided in round 8): `Opening.Attention` names the overdrawn accounts, the one that lacks the most first, and the late bills (`Page.Overdrawn`, `Page.Late`), before the first step. They are the ones that Home and Bills name (`dues.Book.Troubles`, `dues.Book.Late`), with their amounts: "Joint Checking is overdrawn by $1,820." with "Move money", "Gym membership of $45 was due Dec 3." with "Record payment" or, for a debt, "Pay"; view-only members get "Open". When these are more than three lines, the late bills share one: "3 bills are late, $543 together: Gym membership, Streaming & apps, Car insurance." with "See bills". Accounts that still do not fit are behind "2 more accounts are overdrawn". Nothing else is an attention entry, and the order of the steps does not change.

## 3. Wireframes
360 px. A question; a step from the records; the drawers of a later step and of the plan. They were drawn before the path, which now stands above the step in place of the list.

```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ CashFlux                    🔔 │ │ CashFlux                    🔔 │ │ Save three months of     Close │
│ Fix my finances         More ▾ │ │ Fix my finances         More ▾ │ │ spending                       │
│                                │ │                                │ │                                │
│ Answer 2 questions to see      │ │ Pay off Visa first. You owe    │ │ Your cash and savings last 1.4 │
│ what comes first.              │ │ $2,140 on it, at 26.9% a year. │ │ months. $5,100 more makes it 3.│
│ How you are doing              │ │ How you are doing              │ │ [Save with a goal] [Move money]│
│ ┌────────────────────────────┐ │ │ ┌ Pay off expensive debt ────┐ │ │ Why this step                  │
│ │ Could you pay your insur-  │ │ │ │ Every dollar you pay off   │ │ │ With three months in reserve … │
│ │ ance deductibles from      │ │ │ │ saves its interest, …      │ │ │ How this is worked out         │
│ │ savings today?             │ │ │ │ Visa             $2,140.00 │ │ │ Cash and savings     $4,200.00 │
│ │ A deductible is what you   │ │ │ │ 26.9% a year        Pay  ⋯ │ │ │ A month costs        $3,100.00 │
│ │ pay of a bill before your  │ │ │ │ Store card         $640.00 │ │ │ Three months         $9,300.00 │
│ │ insurance does. …          │ │ │ │ 22.9% a year        Pay  ⋯ │ │ │ Still to save        $5,100.00 │
│ │ You have $4,200 in cash    │ │ │ │ Do you pay a card off every│ │ │ ▓▓▓▓▓▓▓▓▓░░░░░░░░░░░  3 months │
│ │ and savings.               │ │ │ │ month? Leave it out, in    │ │ │ More on Health                 │
│ │ [ Yes                    ] │ │ │ │ the menu beside it.        │ │ ├────────────────────────────────┤
│ │ [ No                     ] │ │ │ │ [ Plan the payoff        ] │ │ │ Which plan               Close │
│ │ [ Not sure               ] │ │ │ └────────────────────────────┘ │ │ (•) Best return first          │
│ │ [ Does not apply         ] │ │ │ ┌ 2 of 9 steps are done ─────┐ │ │     Money from your employer … │
│ └────────────────────────────┘ │ │ │ 1. Cover your insurance    │ │ │     First: Pay off Visa        │
│ ┌ All 9 steps ───────────────┐ │ │ │ deductibles           Done │ │ │ ( ) All debts first            │
│ │ 1. Cover your insurance    │ │ │ │ You said so Dec 3          │ │ │     A first $1,000, then …     │
│ │ deductibles       Question │ │ │ │ 3. Pay off expensive  Now  │ │ │     First: Pay off Store card  │
│ │ …                          │ │ │ │ debt   2 debts             │ │ │               [Use this plan]  │
└────────────────────────────────┘ └────────────────────────────────┘ └────────────────────────────────┘
```
From 48 rem the answers of a question stand on one line. From 56.25 rem the step has the whole width: what to do or to answer on the left, what it rests on at the right, tracks 3:2 (`design.Beside`). The drawer comes from the right.

**The showpiece is the plan as a path** (review of #401): `design.Showpiece` with `design.PathPicture`, seven or nine stops joined by a line, in ink up to the present step and dotted after it. A tick is done, also ahead of the present step, because some steps are done early; a question mark cannot be judged. On a phone only the marks stand in the row. The line of the Showpiece reads out the present step, or the one that is pointed at, and "Show the steps as a list" has all of them. An answer moves the ink and the ring to the next open step, and taking it back moves them back. The next step takes the focus, and the page scrolls no further than the path, so that one sees it move on a phone too. Choosing a step opens its drawer; the present one stands below the path already. The path took the place of the list of steps and stands above the step to do now.

**Words for a step.** The path says "Done", "Open" or "Cannot be judged yet". An open step says more: only the questions the answer at the top counts are "Question 1 of 2" and "Question 2 of 2", and the present step is "Now" or "Find out". That the others come later is what the path shows, so nothing says it. How many steps are done is said once, over the path.

**Debts without an interest rate** are counted apart: "4 debts, 1 without an interest rate". They stand in the expensive step because they may be expensive, and the page says that nobody can tell yet. Because the order depends on it, a link under the answer leads there: "Loan from my aunt has no interest rate" → `/accounts?edit=<id>`, `/debt?open=<id>` for view-only members, `/debt` when there are several. On the step itself the list has "Add rate" instead.

## 4. Parts
`Page(area fixplan.API, do Commands) router.PageFunc`; `Commands` is in section 9. One `design.Read` of `area.Page`; the page and the drawer read it. The menu of a debt and `Commands` come with Debt.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame | `design.Page`: `Title`, `ViewOnly`, `Opening`, `MoreFn` "Which plan" (view-only members may look) and "How you are doing" → `/health`. No `Main`: the one primary button belongs to the step | `CanEdit`, `Steps`, `Now` | `?open=plan` |
| The step | `widgets.Panel` (`HeadingLevel: 2`), keyed by step and state. In this order: why, in one sentence; evidence; note; buttons (`Actions`), below 48 rem as wide as the panel. Absent when all steps are done | `Steps[Now]` | table below |
| A question | The same panel. `Title` is the question, `Subtitle` "Question 1 of 2", then its help, `ask.cash` for `deductibles`, and a `kit.Outline` button for each of `Step.Answers`. No radio group: a press is the answer, and the next step appears | `Step.Answers`, `Savings.Cash` | `Answer`, then one quiet line at the end of the next card: "Answered: Yes." with Undo (`lately.go`). No floating message, it would cover the next answers |
| Something is missing | The same panel with the evidence there is and one button, "Add rate" | `Step.Lacks` | `/accounts?edit=<id>` for interest, `/settings?view=currencies` for exchange |
| Debts | `design.Rows` `Plain`. `Title` → `/debt?open=<id>`, an overdrawn account → `/accounts?open=<id>`; `Total`; `Detail` "26.9% a year", "Interest rate missing" or "Overdrawn". `Actions` "Pay", or "Add rate" without one. `Menu` on cards "I pay this off every month". Five rows, then `Group.More` | `Step.Debts`, in the order of the kernel | `/accounts?open=transfer&to=<id>`; `do.SetInPlan(id, false)`, "Visa left out of the plan" with Undo |
| Savings | `widgets.Descriptions` `Inline`, four lines as above; `kit.Meter` with `Value` `Percent` and `TargetText` | `Step.Savings` | |
| Limits of this year | `widgets.Descriptions` `Inline`, four lines, then `limits.year`. Only when `Step.Limits` is there | `Step.Limits` | |
| The path | `design.Showpiece`, `Title` "2 of 9 steps are done", or "9 steps, one at a time" when none is. A `design.PathStop` for each step: its name, its state, and as `Note` when it comes and the short evidence | `Steps`, `Now`, `Done` | `?open=<word>` |
| A step, `?open=<word>` | `design.Drawer` with `design.Record`. `Answer`: where it stands. The same buttons as in the panel. Sections: **Why this step**; the evidence; for a step that is asked **Your answer**: "Yes, since Dec 3", then the other answers and "Take it back". An answer closes the drawer | the step | `Answer` |
| Which plan, `?open=plan` | `design.Drawer` with `kit.RadioGroup`, stacked: name, what comes in which order, whose plan it is, "First: Pay off Visa". Button "Use this plan", which closes the drawer | `Plans`, `Plan` | `Choose`, "Plan changed" with Undo |

`Step.Kind` gives the word in the address, the texts and the buttons. OO is the Order of Operations, BS the Baby Steps.

| Word | OO / BS | Done when | First button | Second |
|---|---|---|---|---|
| `deductibles` | 1 / none | answered Yes | Save with a goal | Mark as done |
| `match` | 2 / none | answered Yes | Mark as done | Add a to-do |
| `debt` | 3 / none | nothing owed at 6% or more, nothing overdrawn | Plan the payoff | |
| `starter` | none / 1 | cash and savings of $1,000 | Save with a goal | Move money |
| `debts` | none / 2 | nothing owed but the mortgage | Plan the payoff | |
| `reserve` | 4 / 3 | cash and savings of three months | Save with a goal | Move money |
| `roth` | 5 / none | answered Yes | Mark as done | Investments |
| `limits` | 6 / none | answered Yes | Mark as done | Add a to-do |
| `quarter`, `fifteen` | 7 / 4 | answered Yes; `ask.kept` beside it, with a link to `/health?open=kept` | Mark as done | Add a to-do |
| `ahead`, `college` | 8 / 5 | answered Yes | Save with a goal | Mark as done |
| `cheap`, `home` | 9 / 6 | nothing owed any more / nothing owed on a mortgage | Plan the payoff | |
| `give` | none / 7 | never, and it is not asked | Goals | |

**Where the buttons lead**: Plan the payoff `/debt`. Save with a goal `/goals?open=new&title=<name>&amount=<amount>`, without an amount where the step has none; once the emergency fund is a goal (`Savings.GoalID`) it is "Set aside", `/goals?aside=<id>`. Move money `/accounts?open=transfer`. Investments `/investments`. Goals `/goals`. Add a to-do `/todo?open=new&title=<text>`. Mark as done is `Answer(kind, Yes)`. The first is `kit.Primary`, the second `kit.Outline`.

**Answers**: Yes, No, Not sure and Does not apply for `deductibles` and `match`; Yes, Not yet and Does not apply for the others. After "Not sure" the step stays the next one, as something to find out: the panel says where to look, "Add a to-do" is first, and the answers stay below it. "Does not apply" counts as done, and the list says so.

## 5. States
- **Loading**: head at once, two lines for the answer, six for the step, nine for the plan. A change elsewhere keeps the page until the new step is there; the answer is announced once. **Failed**: `design.Load`. A balance that cannot be worked out fails the page with the kernel's problem, which names the account.
- **Empty** (`Empty`, no account in use): `widgets.EmptyState` "Find out what to do first", "Add account" → `/accounts?open=new`; no plan, no More.
- **Partial**: a step is only done or to do when a missing rate could not change that. Cash of $9,500 against $9,300 is done whatever the CHF account holds; $9,000 is "Add an exchange rate for CHF". A debt in CHF is shown in CHF and needs no rate.
- **View-only**: only buttons that open something to look at (Plan the payoff, Investments, Goals). A question shows without its answers, and the sentence is `answer.askOthers`. The plans can be read, without "Use this plan".
- **Conflict**: an answer has no form; the last one wins, and Undo refuses if somebody changed it since. **Unknown word**, or a step of the other plan: `design.Gone`.

## 6. What moved, merged or went away
| Baseline | Now |
|---|---|
| "Your roadmap", introduction, "Your next move" | The answer, and the panel of the step. Of the facts, progress is the title of the steps, framework and method are in "Which plan", a drawer from More |
| "Use this playbook", which opened Debt, Accounts or Investments | The step's own buttons, which say what they do. Steps about saving lead to a goal; every step has a button now |
| Two quick questions, always there | Asked one at a time when the plan gets there, changed in the step's drawer. "On this device" goes: it is not true |
| The full ladder: number, title, status, sentence, detail | The path, with evidence in place of explanations. Why is in the drawer. "Confirm" is now Question, Find out, Cannot be judged yet or No end |
| Savings rate of 10, 15 or 25% as proof of retirement savings | **Dropped** (#616). It stands beside two steps as a fact |
| Free credit reports: four links | One is left, AnnualCreditReport.com, the site the FTC names as the only one for the reports US law gives. The other three show scores to people who sign up; what they offer could not be checked, and Credit has no score. It **moves** to Credit habits ("What lenders look at"); until then it is in a closed `kit.Disclosure` at the end of this page |
| Accounts taken out of the payoff on Debt still counted here | They do not count. "I pay this off every month" sets the same thing |
| `Stepper` (proposed in #401) | Not used: it calls every step before the present one done, and here a later step can be done already |

## 7. Addresses and keys
`/plan`, and one drawer: `open=plan`, or `open=` and a word of section 4. Opening adds to the history; Back and Escape close. No main action, so `n` does nothing.
Focus: after an answer it goes to the title of the panel (`tabindex="-1"`), which is then the next question or step, so somebody with a keyboard or a screen reader goes straight on. After leaving out a card it goes to the next row. A drawer starts at its title and gives the focus back to the row.

## 8. Copy
All texts are in [copy.go](../../../internal/webui/pages/fixplan/copy.go), with keys that start with `web.fixplan.`. `{day}` is `design.Day`, amounts are `design.AmountText`. What they say about tax, limits and credit reports was checked against irs.gov and consumer.ftc.gov on 22 December 2026.

## 9. Missing
**`internal/kernel/fixplan`** (#399): the interface is [api.go](../../../internal/kernel/fixplan/api.go), and its comments are the rules. Why some of them are as they are (#616, #557):
- **A debt** is money owed today by balance (`balancesheet.SideOf`), overdrawn accounts included. `TypeUtilities` is a bill, not a debt. `IncludeInPayoff` set to false leaves it out, and so does being left out of the household's totals; a mortgage without a choice counts in `cheap` and `home`. Expensive is 6% or more. A rate nobody entered makes `debt` Unknown only when no expensive one is known; `cheap` and `debts` need no rate.
- **Order**: overdrawn first, then the highest rate, or the smallest balance under Baby Steps. If the household has picked an order on Debt, that one, from the function Debt uses, with its rule for ties: two pages must not name two first debts.
- **Savings**: `accountkind.Spendable`, balances up to today, and the one function for months covered that Health and Net worth use. `Target` of `starter` is $1,000 in the household's currency; without a rate for USD the step is Unknown. `GoalID` is the goal whose target came from a month of spending (`EssentialBasisMinor`), nil otherwise.
- **Missing rates** never decide silently (section 5). Spending in a currency without a rate makes `reserve` Unknown, because the target would be too low.
- **Yes to `deductibles` with nothing in cash and savings** is asked again. No other answer runs out.
- `plan.framework`, `plan.q.match` and `plan.q.deductible` keep their meaning; new answers join them, with the day. Commands need `EditRecords`: the plan is the household's. The assistant's assessment reads this area, and `finplan` goes with it.

**Commands** is what the page borrows from Debt, so that leaving out a card is one rule: `SetInPlan` of `debt.API`. The menu "I pay this off every month" and its hint come when that area works.

**Other pages.** Goals: `/goals?open=new` has to read `title` and `amount`. Credit: take the free reports into "What lenders look at", with the keys `credit…` above. Debt, Accounts and To-do: all designed. Home may later show the answer as a tile; nothing here waits for it. **Widgets, Werks**: nothing.
