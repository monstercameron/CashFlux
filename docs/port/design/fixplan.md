# Fix my finances

Baseline: [pages/fixplan.md](../pages/fixplan.md). Issues: #401 (page), #402 (phone). Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind
**What should we do first, and how?** A **story**: the first step in a sentence, what it rests on with the button that does it, then the whole plan in order. On an ordinary day a person looks whether the step has changed. On a bad day, with a full card and nothing saved, they want one thing to do and no list of worries.

**The border with Health: Health judges, this page acts.** There is no score, no grade and no "good" here. Where a figure is Health's, this page links to `/health?open=<word>`. The steps themselves happen on Debt, Accounts and Goals; this page opens them at the right place, filled in. It saves only what nobody can read from the records: the answers, and which plan.

**It stays a page of its own** (asked in #401). Home answers "can I spend today", and this answer changes a few times a year. It needs evidence and sometimes a question, and Home has room for neither.

**Records decide what they can, a person decides the rest.** Debts and savings are judged from the records, and nobody can tick them. Pay, insurance and retirement plans are asked about, one question at a time and only when the plan gets there. The savings rate no longer stands in for retirement savings (#616). Every step but the last Baby Step can become done, and nothing is asked twice.

## 2. The answer
From `Page.Steps[Page.Now]`. Bold is `design.Figure`, in ink; the amount of an overdrawn account is `Bad`.

| The step | Sentences |
|---|---|
| Expensive debt; every debt but the house | Pay off **Visa** first. You owe **$2,140** on it, at 26.9% a year. (no rate entered: You owe **$2,140** on it.) |
| One of them is overdrawn | Bring **Everyday Checking** back above zero first. It is **$86** overdrawn. |
| Three months | Save **$5,100** more first. Your cash and savings would then last 3 months. |
| The first $1,000 | Save **$580** more first. That gives you $1,000 for surprises. |
| Cheap debt; the house | Next, pay more than you have to on **Mortgage**. You owe **$212,400** on it, at 3.1% a year. |
| Answered "No" or "Not yet" | One sentence for each step, section 8: Get all of your employer's money first. It is part of your pay. |
| Answered "Not sure" | First find out **what your insurance deductibles are**. |
| A question, nothing done yet | Answer **2 questions** to see what comes first. |
| A question later on | **4 of 9** steps are done. Answer **1 question** to see what comes next. |
| Something is missing | Add the interest rate of **Visa** to see what comes next. You owe $2,140 on it. / Add an exchange rate for **CHF** to see what comes next. / The next step needs one whole month of your spending. You can see it from **Jan 1**. |
| The last Baby Step; everything done | **6 of 7** steps are done. What is left has no end: keep investing, and give. / All **9** steps are done. Look again when your pay, your debts or your family change. |
| No account | No answer. The empty view (section 5). |

**Links** under it (`Opening.Links`): **How you are doing** → `/health`, always. **Visa was last checked Nov 17** → `/accounts?confirm=<id>`, when a balance the step rests on is old (`Page.Old`); not for view-only members. **No attention entries**: the page has one thing to say, and it is the answer.

## 3. Wireframes
360 px. A question; a step from the records; the drawers of a later step and of the plan.

```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ CashFlux                    🔔 │ │ CashFlux                    🔔 │ │ Save three months of     Close │
│ Fix my finances         More ▾ │ │ Fix my finances         More ▾ │ │ spending                       │
│                                │ │                                │ │                                │
│ Answer 2 questions to see      │ │ Pay off Visa first. You owe    │ │ Your cash and savings last 1.4 │
│ what comes first.              │ │ $2,140 on it, at 26.9% a year. │ │ months. $5,100 more makes it 3.│
│ How you are doing              │ │ How you are doing              │ │ [Save with a goal] [Move money]│
│ ┌────────────────────────────┐ │ │ ┌ Pay off expensive debt ────┐ │ │ Why later                      │
│ │ Could you pay your insur-  │ │ │ │ Every dollar you pay off   │ │ │ With three months in reserve … │
│ │ ance deductibles from      │ │ │ │ saves its interest, …      │ │ │ How it is worked out           │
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
From 48 rem the answers of a question stand on one line. From 56.25 rem: the step left, the plan right, tracks 3:2; the drawer comes from the right.
```
│ Fix my finances                                                                      More ▾ │
│ Pay off Visa first. You owe $2,140 on it, at 26.9% a year.                                  │
│ How you are doing                                                                           │
│ ┌ Pay off expensive debt ───────────────────────────┐ ┌ 2 of 9 steps are done ────────────┐ │
│ │ Every dollar you pay off saves its interest, …    │ │ 1. Cover your insurance      Done │ │
│ │ Visa                       $2,140.00       Pay  ⋯ │ │ deductibles   You said so Dec 3   │ │
│ │ 26.9% a year                                      │ │ 2. Get all of your           Done │ │
│ │ Store card                   $640.00       Pay  ⋯ │ │ employer's money                  │ │
│ │ 22.9% a year                                      │ │ 3. Pay off expensive debt     Now │ │
│ │ [Plan the payoff]                                 │ │ 2 debts                           │ │
```

## 4. Parts
`Page(area fixplan.API, do Commands) router.PageFunc`; `Commands` is in section 9. One `design.Read` of `area.Page`; the page and the drawer read it.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame | `design.Page`: `Title`, `ViewOnly`, `Opening`, `MoreFn` "Which plan" (view-only members may look). No `Main`: the one primary button belongs to the step | `CanEdit`, `Steps`, `Now` | `?open=plan` |
| The step | `widgets.Panel` (`HeadingLevel: 2`), keyed by step and state. In this order: why, in one sentence; evidence; note; buttons (`Actions`), below 48 rem as wide as the panel. Absent when all steps are done | `Steps[Now]` | table below |
| A question | The same panel. `Title` is the question, then its help, `ask.cash` for `deductibles`, and a `kit.Outline` button for each of `Step.Answers`. No radio group: a press is the answer, and the next step appears | `Step.Answers`, `Savings.Cash` | `Answer`, "Answer saved" with Undo |
| Something is missing | The same panel with the evidence there is and one button, "Add rate" | `Step.Lacks` | `/accounts?edit=<id>` for interest, `/settings?view=currencies` for exchange |
| Debts | `design.Rows` `Plain`. `Title` → `/debt?open=<id>`, an overdrawn account → `/accounts?open=<id>`; `Total`; `Detail` "26.9% a year", "Interest rate missing" or "Overdrawn". `Actions` "Pay", or "Add rate" without one. `Menu` on cards "I pay this off every month". Five rows, then `Group.More` | `Step.Debts`, in the order of the kernel | `/accounts?open=transfer&to=<id>`; `do.SetInPlan(id, false)`, "Visa left out of the plan" with Undo |
| Savings | `widgets.Descriptions` `Inline`, four lines as above; `kit.Meter` with `Value` `Percent` and `TargetText` | `Step.Savings` | |
| Limits of this year | `widgets.Descriptions` `Inline`, four lines, then `limits.year`. Only when `Step.Limits` is there | `Step.Limits` | |
| The plan | `design.Rows`, `Title` "2 of 9 steps are done", or "All 9 steps" when none is. A row: `Title` "3. Pay off expensive debt", `Href` `?open=<word>`, `Detail` the short evidence, `Reading` the state; Done is `Good`, "Cannot tell yet" is `Watch` | `Steps`, `Done` | |
| A step, `?open=<word>` | `design.Drawer` with `design.Record`. `Answer`: where it stands. The same buttons as in the panel. Sections: **Why now**, or **Why later** after `Now`; the evidence; for a step that is asked **Your answer**: "Yes, since Dec 3", then the other answers and "Take it back". An answer closes the drawer | the step | `Answer` |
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
| "Your roadmap", introduction, "Your next move" | The answer, and the panel of the step. Of the facts, progress is the title of the list, framework and method are in "Which plan", a drawer from More |
| "Use this playbook", which opened Debt, Accounts or Investments | The step's own buttons, which say what they do. Steps about saving lead to a goal; every step has a button now |
| Two quick questions, always there | Asked one at a time when the plan gets there, changed in the step's drawer. "On this device" goes: it is not true |
| The full ladder: number, title, status, sentence, detail | The list, with evidence in place of explanations. Why is in the drawer. "Confirm" is now Question, Find out, Cannot tell yet or No end |
| Savings rate of 10, 15 or 25% as proof of retirement savings | **Dropped** (#616). It stands beside two steps as a fact |
| Free credit reports: four links | **Moved** to Credit habits (`/debt?view=credit`, "What lenders look at"), where people ask for their real score. Until Credit has them this page keeps them, in a closed `kit.Disclosure` (`Quiet`) at its end with four `kit.Link` (`External`) |
| Accounts taken out of the payoff on Debt still counted here | They do not count. "I pay this off every month" sets the same thing |
| `Stepper` (proposed in #401) | Not used: it is for forms with pages. The plan is a list like every other list |

## 7. Addresses and keys
`/plan`, and one drawer: `open=plan`, or `open=` and a word of section 4. Opening adds to the history; Back and Escape close. No main action, so `n` does nothing.
Focus: after an answer it goes to the title of the panel (`tabindex="-1"`), which is then the next question or step, so somebody with a keyboard or a screen reader goes straight on. After leaving out a card it goes to the next row. A drawer starts at its title and gives the focus back to the row.

## 8. Copy
Keys start with `web.fixplan.`; plural forms are one / other and follow `{count}`. `{day}` is `design.Day`. Amounts to save or to pay are `design.AmountText`, so that the sentence and the list agree; the others are `design.Whole`.

| About | Key and text |
|---|---|
| page | `title` Fix my finances<br>`plan` Which plan<br>`health` How you are doing<br>`old` {account} was last checked {day}<br>`old.never` The balance of {account} was never checked<br>`empty.title` Find out what to do first<br>`empty.text` Add what you have and what you owe. CashFlux tells you the one thing to do first, and why.<br>`empty.add` Add account |
| answer: records | `answer.debt` Pay off {account} first. You owe {amount} on it, at {rate} a year.<br>`answer.debt.noRate` Pay off {account} first. You owe {amount} on it.<br>`answer.overdrawn` Bring {account} back above zero first. It is {amount} overdrawn.<br>`answer.reserve` Save {amount} more first. Your cash and savings would then last 3 months.<br>`answer.starter` Save {amount} more first. That gives you {target} for surprises.<br>`answer.cheap` Next, pay more than you have to on {account}. You owe {amount} on it, at {rate} a year.<br>`answer.cheap.noRate` Next, pay more than you have to on {account}. You owe {amount} on it. |
| answer: No, Not yet, Not sure | `answer.deductibles` Set money aside for your insurance deductibles first.<br>`answer.match` Get all of your employer's money first. It is part of your pay.<br>`answer.roth` Next, pay into a Roth IRA or a health savings account.<br>`answer.limits` Next, pay more into your retirement accounts, up to this year's limits.<br>`answer.quarter` Next, save a quarter of what you earn for later.<br>`answer.fifteen` Next, invest 15% of your pay for retirement.<br>`answer.ahead` Next, save for the big things you can see coming.<br>`answer.college` Next, save for your children's education.<br>`answer.find.deductibles` First find out {what}.<br>`answer.find.deductibles.what` what your insurance deductibles are<br>`answer.find.match` First find out {what}.<br>`answer.find.match.what` what your employer adds to your retirement savings |
| answer: questions, missing, end | `answer.ask` Answer {count} question to see what comes first. / Answer {count} questions to see what comes first.<br>`answer.done` {count} of {steps} steps is done. / {count} of {steps} steps are done.<br>`answer.askNext` Answer {count} question to see what comes next. / Answer {count} questions to see what comes next.<br>`answer.askOthers` The next step depends on a question nobody has answered yet. / The next step depends on {count} questions nobody has answered yet.<br>`answer.needsRate` Add the interest rate of {account} to see what comes next. You owe {amount} on it.<br>`answer.needsExchange` Add an exchange rate for {currencies} to see what comes next.<br>`answer.needsMonth` The next step needs one whole month of your spending. You can see it from {day}.<br>`answer.needsSpending` Add what you spend to see what comes next.<br>`answer.noEnd` What is left has no end: keep investing, and give.<br>`answer.all` All {steps} steps are done. Look again when your pay, your debts or your family change. |
| questions | `ask.deductibles` Could you pay your insurance deductibles from savings today?<br>`ask.deductibles.help` A deductible is what you pay of a bill before your insurance does. Take the highest one of your health, car and home insurance.<br>`ask.deductibles.find` It is in your insurance papers, or your insurer can tell you.<br>`ask.match` Do you get all the money your employer adds to your retirement savings?<br>`ask.match.help` Many employers add money when you pay in yourself, up to a limit. You get all of it when you pay in enough.<br>`ask.match.find` Ask whoever does your pay how much they add, and how much you have to pay in to get all of it.<br>`ask.roth` Do you pay into a Roth IRA or a health savings account?<br>`ask.limits` Do you pay as much into your retirement accounts as this year's limits allow?<br>`ask.quarter` Do you save a quarter of what you earn for later?<br>`ask.quarter.help` Compare what goes into retirement and investment accounts with your pay before tax.<br>`ask.fifteen` Do you invest 15% of your pay for retirement?<br>`ask.fifteen.help` Count what comes off your pay for retirement and what you invest yourself.<br>`ask.ahead` Are you saving for the big things you can see coming?<br>`ask.college` Are you saving for your children's education?<br>`ask.cash` You have {amount} in cash and savings.<br>`ask.kept` You keep {percent} of what comes in. That is not the same as investing it. |
| answers | `yes` Yes<br>`no` No<br>`notYet` Not yet<br>`unsure` Not sure<br>`none` Does not apply<br>`open` Take it back<br>`done` Mark as done<br>`answered` Answer saved<br>`your` Your answer<br>`your.since` {answer}, since {day} |
| steps | `step.number` {number}. {step}<br>`step.deductibles` Cover your insurance deductibles<br>`step.match` Get all of your employer's money<br>`step.debt` Pay off expensive debt<br>`step.starter` Save a first {amount}<br>`step.debts` Pay off every debt but the house<br>`step.reserve` Save three months of spending<br>`step.roth` Use a Roth IRA or a health savings account<br>`step.limits` Fill your retirement accounts<br>`step.quarter` Save a quarter of what you earn<br>`step.fifteen` Invest 15% of your pay<br>`step.ahead` Save for big things ahead<br>`step.college` Save for your children's education<br>`step.cheap` Pay off cheap debt<br>`step.home` Pay off your home early<br>`step.give` Keep investing, and give |
| why | `why.now` Why now<br>`why.later` Why later<br>`why.deductibles` When something breaks, your part of the bill then comes from savings and not from a card.<br>`why.match` It is money on top of your pay, and you only get it if you pay in yourself.<br>`why.debt` Every dollar you pay off saves its interest, and that is more than most savings earn. From 6% a year this plan calls a debt expensive.<br>`why.starter` It keeps a small surprise from going on a card while you pay off your debts.<br>`why.debts` The smallest goes first. Each debt that is gone frees its payment for the next one.<br>`why.reserve` With three months in reserve, losing a job or a big repair does not put you in debt. Six are better when your income goes up and down.<br>`why.roth` What grows in a Roth IRA is usually not taxed when you retire. A health savings account comes with some health plans, and what you spend from it on health is not taxed.<br>`why.limits` What grows in these accounts is taxed later or not at all.<br>`why.quarter` With the accounts above in use, this plan aims for a quarter of your pay before tax.<br>`why.fifteen` With debts gone and a reserve in place, there is room in your pay to invest.<br>`why.ahead` A car, a roof or college costs less when you do not have to borrow for it.<br>`why.college` Your own retirement comes first, because nobody lends money for that.<br>`why.cheap` These debts cost little, so everything else comes before them.<br>`why.home` What you pay on top of the payment saves interest until the end of the loan.<br>`why.give` With the steps above done, this is what the money is for. |
| debts | `debts.rate` {rate} a year<br>`debts.noRate` Interest rate missing<br>`debts.overdrawn` Overdrawn<br>`debts.pay` Pay<br>`debts.addRate` Add rate<br>`debts.out` I pay this off every month<br>`debts.outDone` {account} left out of the plan<br>`debts.hint` Do you pay a card off every month? Leave it out, in the menu beside it.<br>`debts.more` Show {count} more<br>`debts.owe` You owe {amount} on {account}, and that comes first here.<br>`debts.none` You owe nothing here. |
| savings | `how` How it is worked out<br>`cash` Cash and savings<br>`month` A month costs<br>`target.reserve` Three months<br>`target.starter` To start with<br>`short` Still to save<br>`three` 3 months<br>`reserve.says` Your cash and savings last {months}. {amount} more makes it 3.<br>`reserve.good` Your cash and savings last {months}.<br>`starter.says` You have {cash} in cash and savings. {amount} more makes it {target}.<br>`starter.good` You have {cash} in cash and savings.<br>`more` More on Health |
| limits | `limits` This year's limits<br>`limits.work` Workplace plan, such as a 401(k)<br>`limits.ira` All IRAs together<br>`limits.health` Health savings account, for yourself<br>`limits.family` Health savings account, for a family<br>`limits.year` Limits of {year} in the United States. From {age} on you may pay in more, for health savings from {healthAge}. |
| buttons | `do.payoff` Plan the payoff<br>`do.goal` Save with a goal<br>`do.aside` Set aside<br>`do.move` Move money<br>`do.todo` Add a to-do<br>`do.invest` Investments<br>`do.goals` Goals<br>`do.rate` Add rate |
| what a button fills in | `goal.deductibles` Insurance deductibles<br>`goal.reserve` Emergency fund (also for `starter`)<br>`goal.ahead` Big things ahead<br>`goal.college` Education<br>`todo.deductibles` Look up our insurance deductibles<br>`todo.match` Ask what my employer adds for retirement<br>`todo.limits` Pay more into my retirement accounts (also for `quarter` and `fifteen`) |
| the list | `list.done` {count} of {steps} steps is done / {count} of {steps} steps are done<br>`list.all` All {count} steps<br>`is.done` Done<br>`is.now` Now<br>`is.ask` Question<br>`is.todo` To do<br>`is.find` Find out<br>`is.unknown` Cannot tell yet<br>`is.noEnd` No end<br>`said` You said so {day}<br>`said.once` You said so<br>`said.none` Does not apply<br>`count` {count} debt / {count} debts<br>`lasts` Lasts {months}<br>`have` {cash} of {target} |
| plans | `plans.foo` Best return first<br>`plans.foo.what` Money from your employer and expensive debt first, then a reserve, then investing. Cheap debt comes last.<br>`plans.foo.who` The Financial Order of Operations of The Money Guy, 9 steps. The usual choice.<br>`plans.ramsey` All debts first<br>`plans.ramsey.what` A first $1,000, then every debt but the house, the smallest first. Investing starts when they are gone.<br>`plans.ramsey.who` The Baby Steps of Dave Ramsey, 7 steps. It can cost more interest, but the first debts are gone sooner.<br>`plans.first` First: {step}<br>`plans.use` Use this plan<br>`plans.used` Plan changed |
| free credit reports, until Credit has them | `credit` See your credit reports for free<br>`credit.annual` AnnualCreditReport.com<br>`credit.annual.text` The site US law provides for the free reports of all three bureaus. Check them for mistakes.<br>`credit.karma` Credit Karma<br>`credit.experian` Experian<br>`credit.chase` Chase Credit Journey<br>`credit.score` Shows a score, after you sign up.<br>`credit.note` CashFlux has nothing to do with these sites and earns nothing from them. |

## 9. Missing
**`internal/kernel/fixplan`** (#399), one query and two commands. The rules follow #616 and #557.
```go
type API interface {
	Page(ctx context.Context) (Page, error)
	// Answer keeps what a person says about a step that is asked. Open takes an answer back. Other
	// steps, and answers the step does not offer, are refused.
	Answer(ctx context.Context, step StepKind, answer Answer) (kernel.Receipt, error)
	Choose(ctx context.Context, plan PlanKind) (kernel.Receipt, error)
}
type Page struct {
	Today time.Time; CanEdit, Empty bool
	Plan PlanKind; Plans []PlanChoice // OrderOfOperations, BabySteps. PlanChoice{Plan PlanKind; First Step}
	Steps []Step; Now, Done int       // Now: index of the first step that is not done, len(Steps) when all are. Done: how many are
	Questions int                     // how many are asked from Now on, before the first step that is not a question
	Old *OldBalance                   // the oldest balance the step at Now rests on, nil when none is old. OldBalance{AccountID, Name string; Checked time.Time}
}
type Step struct {
	Kind StepKind; Number int; State State // Done, ToDo, Ask, FindOut, Unknown, NoEnd
	Answers []Answer; Answer Answer; Answered time.Time // of a step that is asked: Yes, No, Unsure, NotMine. Open without an answer. Answered is zero for old answers
	Lacks Lack; Missing []string; From time.Time // why Unknown: InterestRate (of the first of Debts), ExchangeRate (Missing), Month (whole on From), Spending
	Debts []Debt                      // what the step still has to pay off, in the order to do it
	Savings *Savings; Kept *int; Limits *Limits // Kept: hundredths of a percent, as on Health
}
type Debt struct { AccountID, Name string; Owed money.Money; Rate *money.Rate; Overdrawn, Card bool }
type Savings struct { Cash, Month, Target, Short money.Money; Tenths int64; Percent int; GoalID string } // Month and Tenths only for reserve, only Cash for deductibles
type Limits struct { Year int; Workplace, IRA, Health, HealthFamily money.Money; CatchUpAge, HealthCatchUpAge int } // from taxref; nil without this year or with another base currency than USD
```
- **A debt** is money owed today by balance (`balancesheet.SideOf`), overdrawn accounts included. `TypeUtilities` is a bill, not a debt. `IncludeInPayoff` set to false leaves it out, and so does being left out of the household's totals; a mortgage without a choice counts in `cheap` and `home`. Expensive is 6% or more. A rate nobody entered makes `debt` Unknown only when no expensive one is known; `cheap` and `debts` need no rate.
- **Order**: overdrawn first, then the highest rate, or the smallest balance under Baby Steps. If the household has picked an order on Debt, that one, from the function Debt uses, with its rule for ties: two pages must not name two first debts.
- **Savings**: `accountkind.Spendable`, balances up to today, and the one function for months covered that Health and Net worth use. `Target` of `starter` is $1,000 in the household's currency; without a rate for USD the step is Unknown. `GoalID` is the goal whose target came from a month of spending (`EssentialBasisMinor`), nil otherwise.
- **Missing rates** never decide silently (section 5). Spending in a currency without a rate makes `reserve` Unknown, because the target would be too low.
- **Yes to `deductibles` with nothing in cash and savings** is asked again. No other answer runs out.
- `plan.framework`, `plan.q.match` and `plan.q.deductible` keep their meaning; new answers join them, with the day. Commands need `EditRecords`: the plan is the household's. The assistant's assessment reads this area, and `finplan` goes with it.

**Commands** is what the page borrows from Debt, so that leaving out a card is one rule: `type Commands interface { SetInPlan(ctx context.Context, accountID string, in bool) (kernel.Receipt, error) }`, as designed in [debt.md](debt.md).

**Shared parts**, all but `Beside` as others asked for them: `RateText` (Loans), `Months` and `Percent` (Health), and two panels beside each other from 56.25 rem (Net worth, Health): `func Beside(ctx context.Context, main, side h.Node) h.Node`, main first in the markup, tracks 3:2.

**Other pages.** Goals: `/goals?open=new` has to read `title` and `amount`. Credit: take the four free sources into "What lenders look at", with the keys `credit…` above. Debt, Accounts and To-do: all designed. Home may later show the answer as a tile; nothing here waits for it. **Widgets, Werks**: nothing.
