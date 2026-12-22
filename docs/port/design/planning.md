# Planning

Baseline: [pages/planning.md](../pages/planning.md). Issues: #347 (page), #348 (phone). Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind
**What happens if we do this?** People come here before they decide: buy the sofa, spend less, stop working. On an ordinary day they check that cash lasts. On a bad day they ask when it runs out, and by how much. A **story**: the answer, one chart, then the reasons as a ranked list.

One page with four views, one at a time: **Cash** (standard), **Purchase**, **Year ahead**, **Retirement**. Each answers one question. Trying something never saves it, so a view-only member can try too. Saving is a button.

**Every answer here is an estimate and reads like one**: "about", "would", a chart whose expected part is drawn lighter, and a link under the answer, "How this is estimated". Estimates never enter a figure of another page.

What belongs elsewhere: what is due and paying it is Bills & recurring; saving for something is Goals; paying debt faster is Debt; how things came to be is Net worth.

## 2. The answer
`State` of each query picks the sentences; the page compares nothing. Figures in sentences are `design.Whole`.

| View, `State` | Sentences |
|---|---|
| Cash, `Lasts` | Your cash lasts until Feb 20. The lowest it gets is about **$1,240**, on Jan 2. |
| `BelowKeep` (amber) | On Jan 2 you would be down to **$340**, less than the $500 you want to keep. |
| `RunsOut` (red) | On Jan 2 your bills would come to **$300** more than you have. |
| each of the three, then | That counts bills and income you entered, not everyday spending, which is about $1,150 a month. |
| `NothingDue` / `NoAccount` | Add your bills and income to see how long your cash lasts. / Add a checking, savings or cash account to see how long your cash lasts. |
| Purchase, no price | You can spend **$1,412** until Dec 31. You usually keep about $900 a month. |
| `Fits`, now | Yes. You would still have **$812** to spend until Dec 31. |
| `Fits`, later | Yes, at your usual pace. By March 2027 you would have about **$4,112** to spend. |
| `Later` (amber) | Not by March 2027. You would be about **$1,888** short, and there by June 2027. |
| `Never` (amber) | Not at your usual pace: you spend about **$150** more than comes in each month. |
| `NoPace`, also of Year ahead | A whole month of records is needed to look ahead. That is on Feb 1. In Purchase: Until then, choose "Now". |
| Year ahead, `Up` | At your usual pace your net worth would be about **$193,200** in December 2027, $10,800 more than today. |
| `Down` / `BelowZero` (amber) | …, $6,000 less than today. / At your usual pace you would owe more than you own from **May 2027**. |
| with an amount to try | Spending $200 less a month, your net worth would be about **$195,600** in December 2027, $2,400 more than at your usual pace. |
| Retirement (`NoAccount`: the empty view), `Short` (amber) / `Lasts` | If you stop working in 2056, you would have about **$1,016,396** in today's money. At $60,000 a year that lasts about 26 years. / … lasts more than 40 years. |
| `NoSpending` / `NoYear` | … in today's money. Add what you would spend each year to see how long it lasts. / You have **$200,000** saved for retirement. Say when you want to stop working to see what it becomes. |
| any, when a rate is missing | That leaves out amounts in CHF, which have no exchange rate. |

Links under the answer: **How this is estimated** (`?open=basis`); with a missing rate **Add rate for CHF** (`/settings?view=currencies`); in Purchase, when it does not fit, **Save up for it** (`/goals?open=new&amount=6000`).

**Attention**, in Cash only: `RunsOut` and `BelowKeep` offer **See what is due** (`/recurring`). There is no advice on moving money: all cash accounts are in the figure already (#598). A single account that runs thin is shown by Bills.

## 3. Wireframes
360 px: Cash, Purchase, Retirement. The figures are examples.

```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ Planning                       │ │ Planning                       │ │ Planning                       │
│ (Cash)(Purchase)(Year ahead)   │ │ (Cash)(Purchase)(Year ahead)   │ │ (Cash)(Purchase)(Year ahead)   │
│ (Retirement)                   │ │ (Retirement)                   │ │ (Retirement)                   │
│ Your cash lasts until Feb 20.  │ │ Not by March 2027. You would   │ │ If you stop working in 2056,   │
│ The lowest it gets is about    │ │ be about $1,888 short, and     │ │ you would have about           │
│ $1,240, on Jan 2. That counts  │ │ there by June 2027.            │ │ $1,016,396 in today's money.   │
│ bills and income you entered,  │ │ How this is estimated          │ │ At $60,000 a year that lasts   │
│ not everyday spending, which   │ │ Save up for it                 │ │ about 26 years.                │
│ is about $1,150 a month.       │ │ ┌ What would you buy? ───────┐ │ │ How this is estimated          │
│ How this is estimated          │ │ │ Price            [ $6,000 ]│ │ │ ┌ Try something ─────────────┐ │
│ ┌ Cash, estimated ───────────┐ │ │ │ When       [ March 2027 ▾ ]│ │ │ │ Stop working in     [ 2056 ]│ │
│ │ (30 days | 60 days | 90)   │ │ │ └────────────────────────────┘ │ │ │ Added each year  [ $10,000 ]│ │
│ │ ‾‾\____      ___/‾‾‾\___   │ │ │ ┌ How it adds up ────────────┐ │ │ │ Spent each year  [ $60,000 ]│ │
│ │        \____/              │ │ │ │ To spend now     $1,412.00 │ │ │ │ ▸ Growth and prices         │ │
│ │ ╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌    │ │ │ │ 3 usual months  +$2,700.00 │ │ │ │ [Save]  Back to saved       │ │
│ │ Keep at least $500  Change │ │ │ │ In March         $4,112.00 │ │ │ └────────────────────────────┘ │
│ └────────────────────────────┘ │ │ │ Price           −$6,000.00 │ │ │ ┌ Savings in today's money ──┐ │
│ ┌ What moves it ─ All bills ─┐ │ │ │ Missing          $1,888.00 │ │ │ │ ___/‾‾‾\___                │ │
│ │ Rent, Jan 2      −$1,500.00│ │ │ └────────────────────────────┘ │ │ └────────────────────────────┘ │
│ │ Today, comes in, goes out… │ │ │                                │ │ ┌ What it takes ─────────────┐ │
│ Home Transactions Add Budgets  │ │ Home Transactions Add Budgets  │ │ Home Transactions Add Budgets  │
└────────────────────────────────┘ └────────────────────────────────┘ └────────────────────────────────┘
```

From 56.25 rem, here the year ahead: the chart takes the full width, below it two columns. In Purchase and Retirement the fields stand at the left of the result. Drawers slide in from the right.

```
│ Planning            (Cash | Purchase | Year ahead | Retirement)                     [Add plan] │
│ At your usual pace your net worth would be about $193,200 in December 2027, $10,800 more       │
│ than today.                                                                                    │
│ How this is estimated                                                                          │
│ ┌ Net worth, estimated for a year ───────────────────────────────────────────────────────────┐ │
│ │ (12 months behind, solid; 12 ahead, lighter; with the amount to try, dashed)    Show data  │ │
│ │ In today's money that is about $187,573, with prices rising 3% a year.                     │ │
│ └────────────────────────────────────────────────────────────────────────────────────────────┘ │
│ ┌ Try something ─────────────────────┐ ┌ Plans ──────────────────────────────────────────────┐ │
│ │ Spend less each month     [ $200 ] │ │ House down payment        $25,100 short in Dec 2029 │ │
│ │ Save as a plan                     │ │ Until December 2029                                 │ │
│ └────────────────────────────────────┘ │ Spend $200 less                $195,600 in Dec 2027 │ │
│                                        └─────────────────────────────────────────────────────┘ │
```

## 4. Parts
`Page(area planning.API) router.PageFunc`. Each view has its own `design.ReadBy` and reads nothing of the others.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame | `design.Page`, `ViewOnly`; `Main` "Add plan" with `MainWhen`: Year ahead, may edit | `CanEdit` | `?open=new` |
| Views | `kit.Segmented` with `Wrap` in `Scope`, name "What to plan" | | `?view=`, replaces |
| Answer, links, attention | `design.Opening` | `State` and the figures | section 2 |
| Cash: chart | `widgets.Panel`, `kit.Segmented` 30, 60 (standard), 90 days; `design.Trend`: `Past` is today, `Expected` the days, `Floor` the amount to keep (asked for by Bills). Below it that amount with "Change", or "Set an amount to keep": the form is the one of Bills | `Cash.Days`, `Keep` | `?days=`, replaces; `/recurring?open=keep` |
| Cash: what moves it | `widgets.Panel`, link "All bills" (`/recurring`); `design.Rows` `Plain`, `Signed`: the five largest, title → `/recurring?open=<id>`, `Detail` the day; an overdue one "Overdue since Dec 19" in red. Then `widgets.Descriptions` `Inline`: today, comes in, goes out, on Feb 20 (these add up), on your next payday, a day until then | `Cash.Largest`, `Start`, `In`, `Out`, `End`, `Payday`, `PerDay` | |
| Purchase: fields | `design.Tryout` (section 9) without `Save`: `AmountInput` price; `ChoiceInput` when: "Now" and the next 24 months | `Purchase.Months` | `?amount=`, `?month=`, replaces |
| Purchase: how it adds up | `widgets.Panel`, `widgets.Descriptions` `Inline`, in the order of the kernel | `Purchase.Lines` | |
| Year: chart | `widgets.Panel`, `design.Trend` with `Past`, `Expected`, `Other`; below it the line in today's money, not at 0% | `Year.Past`, `Usual`, `Tried`, `Today` | |
| Year: try | `design.Tryout` without `Save`: `AmountInput` "Spend less each month"; link "Save as a plan" | | `?amount=`; `?open=new&amount=200` |
| Plans | `design.Rows`, title "Plans": name → `?open=<id>`, `Detail` "Until December 2029", `Reading` from `End`, `Short` or `RunsOut`; red only when the money runs out | `Year.Plans` | |
| Plan drawer | `design.Record`. Answer (section 8, `plan.*`); `Trend`, with the usual pace as `Other` for a plan that changes the household; section "What happens" with `Rows` of its amounts; section "What this assumes". Actions "Edit", More: "Delete plan" | `Plan(id)` | `?edit=<id>`, `RemovePlan` |
| Plan form | `design.Editor`: name; "Starts with" `PickInput`: What we have today, a cash account by name and balance, Another amount; that amount; first and last month as `DayInput`; "Each month" `ChoiceInput` Keep more, Spend more, with `AmountInput`; "Once" `design.EntriesInput` (section 9) with name, comes in or goes out, amount, day; `Fold` "Growth": yearly change of the monthly amount, yearly return, both `PercentInput` | `PlanForm(id)`, `Starts` | `AddPlan`, `EditPlan` |
| Retirement: fields | `design.Tryout` with `Save`: `NumberInput` the year; two `AmountInput`; `Fold` "Growth and prices" with two `PercentInput`, the second with a help text that Year ahead uses it too | `Retirement.Saved` | `SetRetirement` |
| Retirement: chart | `widgets.Panel`, `design.Trend`: `Past` is today, `Expected` every year until the money ends or 40 years of retirement have passed, in today's money | `Retirement.Years` | |
| Retirement: what it takes | `widgets.Panel`, `widgets.Descriptions`: what you need to stop working and when you get there; simulated futures; savings in the money of 2056 and its three parts, which add up | `Needed`, `Futures`, `Then` | |
| How this is estimated | `design.Drawer`, `design.Record`, one per view (`?open=basis`). Cash: what counts and what does not. Purchase, year: `Rows` of the months behind the pace with what was kept in each; goals. Retirement: growth, prices, that the yearly amount does not grow, the 4% rule and its source, how the futures were simulated | `Basis` | |

## 5. States
- **Loading**: head and views at once; two lines for the answer, a block for the chart, five lines. While one types, the old result stays until the new one is there; it is worked out 300 ms after the last key and announced once.
- **Empty**: Cash without items: the answer, and "Add a bill or income" (`/recurring?open=new`). Year without plans: "No plans yet. A plan shows where a change would take you." Retirement without an account: `widgets.EmptyState` "See if your savings last", "Add retirement account" → `/accounts?open=new`. Not one account: `EmptyState` for the whole page, "Add account".
- **Failed**: `design.Load` for the open view only. **Refused**: at the field, in the kernel's words. **Partial**: the last sentence of the answer, never a figure that looks complete.
- **View-only**: the line in the head; no "Add plan", "Change", "Save" or "Edit". Trying works.
- **Conflict**: the forms keep what was typed, `design.Editor` offers "Use mine" and "Use theirs". `Tryout` does the same on "Save".
- **Old plan without a first month**: attention in its drawer, "This plan does not say when it starts, so its end keeps moving." with "Set the first month". A plan that is gone: `design.Gone`.

## 6. What moved, merged or went away
| Baseline | Now |
|---|---|
| Five tools under one another | Four views, one at a time |
| Safe to spend as the main figure of the runway | The answer in Purchase without a price. Home has the same figure, from the same function |
| A day until next income, balance on payday | Under "What moves it", until the real next income; left out without one |
| "Warn me below", the reserve of a purchase, and the "minimum to keep" of Bills | **Merged** into one amount to keep, set on Bills |
| "Move $300 from Savings", link to Transactions | **Dropped**: it could not help (#598). "See what is due" |
| Net worth in 12 months, average, today's money, trim | "Year ahead"; the average is in "How this is estimated" |
| Plan rows with chart, start, arc and warning; compare with plan | Row with name, end and result; the rest in the drawer. Compared only when a plan changes the household (#600) |
| Add a plan, take the start from an account, delete with a question | The form; the kernel converts and keeps the sign (#602). Delete at once, with Undo. New: edit, first month, several one-time amounts, start from what the household has |
| Retirement: fields that save by themselves, all sentences | Trying and saving are two things. Method, 4% rule and assumptions are in "How this is estimated"; parts, target and futures in "What it takes" |
| Plan metrics with the formula builder | **Dropped** here. Studio has every `plan_*`, `runway_*` and `forecast_horizon` figure |
| Smart findings: usual month (P4), goals (P5), how months differ (P6), break-even (P9) | Facts in "How this is estimated" |
| Unknown charges (P1), a large bill (P10); extra debt payment (P8) | Bills & recurring; Debt |
| "In how many months"; horizons of 60 days and 12 months, stored but not offered | The month by name; 30, 60 and 90 days, a year is fixed, plans have an end of their own |

## 7. Addresses and keys
`/planning` with `view=purchase|year|retirement`, `days=30|90`, `amount=<decimal, in the household's currency>`, `month=2027-03`, `open=new` (with `amount`), `open=<plan id>`, `open=basis`, `edit=<plan id>`. `amount`, an amount to try or to start a form with, is not in the address table of the design language yet; Loans asks for it too. Changing the view drops `amount`, `month` and `days`. Fields and views replace the entry in the history; drawers add one. What is being tried in Retirement is not in the address.
`n` adds a plan in Year ahead. Focus stays in the field while results change; a drawer starts at its title, a form at its first field, and both return to what opened them. The chart reads its points with the arrow keys and has "Show data".

## 8. Copy
Keys start with `web.planning.`; plural forms are written one / other. Months are `design.Month`, days `design.Day`.

| About | Key and text |
|---|---|
| page | `title` Planning<br>`views` What to plan<br>`view.cash` Cash<br>`view.purchase` Purchase<br>`view.year` Year ahead<br>`view.retirement` Retirement<br>`basis` How this is estimated<br>`empty.title` Try a decision before you make it<br>`empty.text` Add an account, and CashFlux shows how long your cash lasts and what a change would do.<br>`empty.add` Add account<br>`partial` That leaves out amounts in {currencies}, which have no exchange rate.<br>`rate` Add rate for {currencies} |
| cash, answer | `cash.lasts` Your cash lasts until {day}. The lowest it gets is about {amount}, on {low}.<br>`cash.keep` On {day} you would be down to {amount}, less than the {keep} you want to keep.<br>`cash.out` On {day} your bills would come to {amount} more than you have.<br>`cash.everyday` That counts bills and income you entered, not everyday spending, which is about {amount} a month.<br>`cash.everydayUnknown` That counts bills and income you entered, not everyday spending.<br>`cash.nothing` Add your bills and income to see how long your cash lasts.<br>`cash.noAccount` Add a checking, savings or cash account to see how long your cash lasts.<br>`cash.add` Add a bill or income<br>`cash.due` See what is due |
| cash, evidence | `cash.chart` Cash, estimated<br>`cash.range` How far ahead<br>`cash.days` {count} day / {count} days<br>`cash.floor` Amount to keep<br>`cash.kept` Keep at least {amount}<br>`cash.change` Change<br>`cash.set` Set an amount to keep<br>`cash.moves` What moves it<br>`cash.bills` All bills<br>`cash.overdue` Overdue since {day}<br>`cash.today` Today<br>`cash.in` Comes in<br>`cash.outgo` Goes out<br>`cash.end` On {day}<br>`cash.payday` On your next payday, {day}<br>`cash.perDay` A day until then, about |
| purchase | `buy.none` You can spend {amount} until {day}. You usually keep about {kept} a month.<br>`buy.noneNew` You can spend {amount} until {day}.<br>`buy.noneLeft` You have nothing left to spend until {day}.<br>`buy.now` Yes. You would still have {amount} to spend until {day}.<br>`buy.fits` Yes, at your usual pace. By {month} you would have about {amount} to spend.<br>`buy.later` Not by {month}. You would be about {amount} short, and there by {then}.<br>`buy.laterNow` Not now. You are {amount} short, and at your usual pace there by {then}.<br>`buy.never` Not at your usual pace: you spend about {amount} more than comes in each month.<br>`buy.neverEven` Not at your usual pace: about as much goes out as comes in each month.<br>`noPace` A whole month of records is needed to look ahead. That is on {day}.<br>`noPace.now` A whole month of records is needed to look ahead. That is on {day}. Until then, choose "Now".<br>`buy.fields` What would you buy?<br>`buy.price` Price<br>`buy.when` When<br>`buy.whenNow` Now<br>`buy.goal` Save up for it<br>`sum` How it adds up<br>`sum.free` To spend now<br>`sum.usual` {count} usual month / {count} usual months<br>`sum.goals` Set aside for goals until then<br>`sum.keep` Amount you keep<br>`sum.have` In {month}<br>`sum.price` Price<br>`sum.left` Left<br>`sum.missing` Missing |
| year | `year.up` At your usual pace your net worth would be about {amount} in {month}, {change} more than today.<br>`year.down` At your usual pace your net worth would be about {amount} in {month}, {change} less than today.<br>`year.same` At your usual pace your net worth would stay at about {amount}.<br>`year.below` At your usual pace you would owe more than you own from {month}.<br>`year.tried` Spending {less} less a month, your net worth would be about {amount} in {month}, {change} more than at your usual pace.<br>`year.chart` Net worth, estimated for a year<br>`year.usual` Usual pace<br>`year.changed` With the change<br>`year.real` In today's money that is about {amount}, with prices rising {percent} a year.<br>`try` Try something<br>`year.less` Spend less each month<br>`year.save` Save as a plan |
| plans | `plans` Plans<br>`plans.none` No plans yet. A plan shows where a change would take you.<br>`plan.until` Until {month}<br>`plan.end` {amount} in {month}<br>`plan.short` {amount} short in {month}<br>`plan.out` Runs out in {month}<br>`plan.answer` You would have about {amount} in {month}.<br>`plan.answerOut` The money would run out in {month}, and be {amount} short in {end}.<br>`plan.household` Your net worth would be about {amount} in {month}, {change} more than at your usual pace.<br>`plan.householdLess` Your net worth would be about {amount} in {month}, {change} less than at your usual pace.<br>`plan.happens` What happens<br>`plan.start` Starts with, in {month}<br>`plan.monthly` Each month<br>`plan.assumes` What this assumes<br>`plan.growth` The monthly amount changes by {percent} once a year.<br>`plan.return` The money earns {percent} a year while there is some.<br>`plan.undated` This plan does not say when it starts, so its end keeps moving.<br>`plan.date` Set the first month<br>`plan.edit` Edit<br>`plan.delete` Delete plan<br>`plan.deleted` Plan deleted |
| plan form | `form.add` Add plan, for the main button, title and "Save"<br>`form.added` Plan added<br>`form.edit` Edit plan<br>`form.save` Save changes<br>`form.saved` Changes saved<br>`form.name` Name<br>`form.starts` Starts with<br>`form.household` What we have today<br>`form.account` {account}, {amount}<br>`form.other` Another amount<br>`form.amount` Amount<br>`form.from` First month<br>`form.to` Last month<br>`form.monthly` Each month<br>`form.more` Keep more<br>`form.less` Spend more<br>`form.by` By how much<br>`form.once` Once<br>`form.once.add` Add an amount<br>`form.once.name` What for<br>`form.once.in` Comes in<br>`form.once.out` Goes out<br>`form.once.day` When<br>`form.growth` Growth<br>`form.change` The monthly amount changes each year by<br>`form.return` The money earns each year |
| retirement | `old` If you stop working in {year}, you would have about {amount} in today's money.<br>`old.short` At {spending} a year that lasts about {count} year. / At {spending} a year that lasts about {count} years.<br>`old.lasts` At {spending} a year that lasts more than {count} years.<br>`old.noSpending` Add what you would spend each year to see how long it lasts.<br>`old.noYear` You have {amount} saved for retirement. Say when you want to stop working to see what it becomes.<br>`old.empty` See if your savings last<br>`old.emptyText` Add the account you save for retirement in. CashFlux estimates what it becomes and how long it lasts.<br>`old.add` Add retirement account<br>`old.year` Stop working in<br>`old.added` Added each year<br>`old.spent` Spent each year after that, in today's money<br>`old.rates` Growth and prices<br>`old.return` Savings grow each year by<br>`old.inflation` Prices rise each year by<br>`old.inflationHelp` Year ahead uses this too.<br>`old.save` Save<br>`old.saved` Retirement plan saved<br>`old.back` Back to saved<br>`old.chart` Savings in today's money, estimated<br>`takes` What it takes<br>`takes.need` You need, in today's money<br>`takes.there` You get there in<br>`takes.never` Not with these amounts<br>`takes.already` You are there<br>`takes.futures` Lasts {years} years in<br>`takes.futuresOf` {count} of 100 simulated futures<br>`takes.then` In the money of {year}<br>`takes.have` You have now<br>`takes.add` You add<br>`takes.growth` Growth |
| how this is estimated | `basis.cash` It starts with the cash and savings you have today. Every bill and income you entered counts on its day, and what is overdue counts today. Everyday spending does not.<br>`basis.pace` Your usual month is the last whole month. / Your usual month is the average of the last {count} whole months.<br>`basis.months` Kept in each month<br>`basis.breakEven` You usually have {amount} coming in a month. Nothing is left when you spend that much.<br>`basis.goals` Your goals ask for {amount} a month, which is part of what you keep.<br>`basis.flat` It assumes that every month stays like that and that prices and investments do not move.<br>`basis.return` Savings grow by {percent} a year and prices by {inflation}. Real years go up and down.<br>`basis.added` What you add stays the same each year. What you spend rises with prices.<br>`basis.need` What you need is a year's spending divided by 4%. That is a rule of thumb from studies of past US markets, not a promise.<br>`basis.futures` The futures are {count} simulations in which each year's growth is drawn at random around {percent}. Real markets have more extreme years. |

## 9. Missing
**`internal/kernel/planning`** has nothing yet. Every method takes a `context.Context` first and returns an `error` too; commands return a `kernel.Receipt`.

```go
Cash(days int) Cash; Purchase(try PurchaseTry) Purchase // days: 30, 60 or 90
Year(less *money.Money) Year; Retirement(try *Assumptions) Retirement // less spent each month; nil: nothing to try, and the saved assumptions
Plan(id string) Plan; PlanForm(id string) PlanForm // "" gives an empty form with Starts
AddPlan(PlanDraft); EditPlan(PlanForm); RemovePlan(id string); SetRetirement(Assumptions) // inflation goes to the household's one setting
type DayAmount struct { Day time.Time; Amount money.Money }; type Move struct { ItemID, Name string; Day time.Time; Amount money.Money; Overdue bool }
type Cash struct { State CashState; CanEdit bool; To time.Time // Lasts, BelowKeep, RunsOut, NothingDue, NoAccount
	Start, In, Out kernel.Total; End money.Money // Start + In - Out = End
	Days []DayAmount; Low, Trouble DayAmount // Trouble: first day in that state, with what is missing (RunsOut) or left (BelowKeep)
	Largest []Move; Payday *DayAmount; PerDay, Keep, Everyday *money.Money; Missing []string } // until the next real income; PerDay is after the bills until then and Keep
type PurchaseTry struct { Price *money.Money; Month time.Time }; type Line struct { Kind LineKind; Count int; Amount money.Money } // zero Month: now
type Purchase struct { State PurchaseState; Until time.Time; Free, Left, Short money.Money // NoPrice, Fits, Later, Never, NoPace
	By, Ready time.Time; Months []time.Time; Lines []Line; Basis Basis } // By: first month it fits; Ready: when there is a whole month
type Basis struct { Kept, Income money.Money; Months []DayAmount; Goals *money.Money; Missing []string } // at most three whole months
type Year struct { State YearState; CanEdit bool; End DayAmount; Change money.Money; BelowFrom, Ready time.Time // Up, Down, Same, BelowZero, NoPace
	Tried *Tried; Past, Usual []DayAmount; Today *money.Money; Inflation int; Plans []PlanRow; Basis Basis } // percentages in hundredths
type Tried struct { Less, End, More money.Money; Days []DayAmount }; type PlanRow struct { ID, Name string; End DayAmount; Short *money.Money; RunsOut time.Time }
type Plan struct { PlanRow; Household, Undated, CanEdit bool; Difference money.Money; Start DayAmount; Days, Usual []DayAmount; Monthly money.Money; Moves []Move; Growth, Return int; Missing []string }
type PlanDraft struct { ID, Name, StartsWith string; Amount *money.Money; From, To time.Time // StartsWith: Household, Own or an account id
	Monthly *money.Money; Once []Once; Growth, Return *int } // Monthly and Once are signed
type Once struct { ID, Name string; Amount *money.Money; Day time.Time }; type Start struct { AccountID, Name string; Balance money.Money }
type PlanForm struct { PlanDraft; Stamp kernel.Stamp; Starts []Start }; type Assumptions struct { Stamp kernel.Stamp; Year *int; Added, Spent *money.Money; Return, Inflation *int } // 0 is not nil
type Retirement struct { State RetirementState; CanEdit bool; Now kernel.Total; Saved Assumptions // NoAccount, NoYear, NoSpending, Short, Lasts
	End money.Money; LastsYears int; Years []DayAmount // today's money
	Needed *money.Money; NeededIn int; Futures *int; Then *Then } // Futures of 100. Then{Total, Now, Added, Growth money.Money}: the parts add up to Total
```
- **One forecast of cash** in a pure package for Home (`Tiles.Forecast`), Bills (`Page.Forecast`) and `Cash`. There are three today, with different accounts and bills. It counts what is entered for a later day (#578).
- **One usual month** for Home, Net worth and this page: at most three whole months, `cashflow.Typical` with income as well; Money health reads what a month costs from it. A first month that began in the middle is not whole. **One amount free to spend** (#537) for `Free` and Home. `Purchase` takes off what goals ask for in the months until then.
- **One amount to keep** in place of `runwayBufferMinor`, `affordReserveMinor` and `bills.Plan.MinKeepMinor`: start with the largest that is set and feed `runway_buffer` from it. The form and `SetKeep` are those of Bills. For the coordinator to decide, because it changes when Bills warns.
- `domain.Plan` needs a first day, and whether it starts from the household. Existing plans have neither: they are `Undated` and start from their own amount.
- Lean: `Start + In - Out = End`; `Lines` and `Then` add up; a larger price never fits earlier; a plan ends with its start and everything that moved.

**Shared parts**, for the coordinator, with `TrendOpts.Floor` that Bills asks for:
```go
// Tryout is a form on the page itself. draft is the last one without errors, 300 ms after typing stops. With Save it offers
// "Save" and "Back to saved" while the two differ. Debt, Loans and Goals try amounts too.
type TryoutOpts[T any] struct { Title kit.Text; Saved rx.Getter[T]; Fields func(*validate.TypedForm[T]) []widgets.FormField[T]
	Link *widgets.Action; CanSave rx.Getter[bool]; Save func(context.Context, T) (kernel.Receipt, error); SaveLabel, Done kit.Text }
func Tryout[T any](ctx context.Context, o TryoutOpts[T]) (node h.Node, draft rx.Getter[T])
// EntriesInput is a list of small records inside a form, with widgets.Repeater. A split transaction has the same.
func EntriesInput[T, E any](model *validate.TypedForm[T], field widgets.Field, get func(T) []E, set func(*T, []E), one func() E, fields func(*validate.TypedForm[E]) []widgets.FormField[E]) widgets.FormField[T]
```

**Other pages**: Bills reads `?open=new` and `?open=<item id>`; Goals reads `?open=new&amount=`; Home's "Cash ahead" keeps its link, because Cash is the standard view. **Widgets, Werks**: nothing filed. `charts.RangeBand`, named in #347, has no data yet: the simulation returns only how often the money lasts.
