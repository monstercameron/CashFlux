# Planning

Baseline: [pages/planning.md](../pages/planning.md). Issues: #347 (page), #348 (phone). Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind
**What happens if we do this?** People come here before they decide: buy the sofa, spend less, stop working. On an ordinary day they check that cash lasts. On a bad day they ask when it runs out, and by how much. A **story**: the answer, one chart, then the reasons as a ranked list.

One page with four views, one at a time: **Cash** (standard), **Purchase**, **Year ahead**, **Retirement**. Each answers one question. Trying something never saves it, so a view-only member can try too. Saving is a button.

The wording below is the one in `copy.go`; the types are the ones in `internal/kernel/planning/api.go`. Both count where this page is behind.

**Every answer here is an estimate and reads like one**: "about", "would", a chart whose expected part is drawn lighter, and a link under the answer, "How this is estimated". Estimates never enter a figure of another page.

What belongs elsewhere: what is due and paying it is Bills & recurring; saving for something is Goals; paying debt faster is Debt; how things came to be is Net worth.

## 2. The answer
`State` of each query picks the sentences; the page compares nothing. Figures in sentences are `design.Whole`.

The first sentence is large and has one figure. The rest is text under it.

| View, `State` | Large | Under it |
|---|---|---|
| Cash, `Lasts` | Before everyday spending, your cash stays above about **$1,240** until Feb 20. | With your usual $1,150 a month, about $900 would be left on Feb 20. / … you would be about $300 short on Feb 20. |
| `BelowKeep` (amber) | You would be down to **$340** on Jan 2, less than you want to keep. | That counts bills and income you entered, not everyday spending. With your usual … as above. |
| `RunsOut` (red) | You would be **$300** short on Jan 2. | the same as `BelowKeep` |
| any of the three, `Daily`, only when it is `Tight` or not `DailyFree` | | Besides what is due, you can spend about $149 a day until your next income, Jan 5. / Nothing extra is left to spend before your next income, Jan 5: $740 is for your goals. / Nothing extra is left to spend before your next income, Jan 5. |
| `NothingDue`, `NoAccount` | the empty view | |
| Purchase, no price | You can spend **$1,412** until Dec 31. | You usually keep about $900 a month, and about $400 of debt payments go out of that. The second half only with such payments. |
| `Fits` | Yes. You would still have **$812** to spend until Dec 31. / Yes, at your usual pace. In March 2027 you would have about **$4,112** left to spend. | |
| `Fits`, `Ahead.Touches` (amber) | Yes, but on Apr 3 you would be **$120** short for Car insurance. / … the money for Car repair would be **$120** short. / … you would have **$120** less than the amount you keep. / Yes, but it costs **$120** more than you have today. With `Already`: Yes, but on Apr 3 you are short for Rent already, and would then be **$120** short. | |
| `Later`, `Never`, `NotNow` (amber) | Not now. You are **$1,888** short. | At your usual pace it fits in **June 2027**. / why it never does. With `Touches`, unless it is `Already` short without the purchase: If you buy it now, on Apr 3 the money for Car repair would be $400 short. |
| `NoPace`, also of Year ahead | A whole month of records is needed to look ahead. You have one on Feb 1. | in Purchase: Until then, choose "Now". |
| Year ahead, `Up`, `Down` | Your net worth would be about **$193,200** in December 2027. | That is $10,800 more than today, at your usual pace. |
| with an amount to try | the same sentence with the new figure | That is $2,400 more than at your usual pace, by spending $200 less a month. |
| `BelowZero` (amber) | At your usual pace you would owe more than you own from **May 2027**. | |
| Retirement, `Short`, `Lasts` | Your savings would last about **18** to **26** years after you stop working in 2056. / … from about **22** to more than **40** years … One number when both growths come to the same. | You would have about $640,000 to $1,016,000 then, in today's money, and spend $60,000 a year. |
| `NoSpending`, `NoYear` | If you stop working in 2056, you would have about **$640,000** to **$1,016,000** in today's money. The lower end is with 4% growth, the higher with the one that is assumed. / You have **$200,000** saved for retirement. Say when you want to stop working to see what it becomes. | Say under More what you would spend each year to see how long it lasts. |
| any, when a rate is missing | | That leaves out amounts in CHF, which have no exchange rate. |

Links under the answer: **How this is estimated** (`?open=basis`); with a missing rate **Add rate for CHF** (`/settings?view=currencies`); in Purchase, when it does not fit, **Save up for it** (`/goals?open=new&amount=6000`); in Retirement, while nothing is added, **Add $6,200 a year**, which fills the field and saves nothing. The answer says what it is made of: "In the last 12 months you kept about $6,200 after debt payments. The years ahead may differ."

In Cash also **See what is due** (`/recurring`) for `RunsOut` and `BelowKeep`, and **Change what you keep** or **Set an amount to keep** (`/recurring?open=keep`): the form is the one of Bills. There is no advice on moving money: all cash accounts are in the figure already (#598). A single account that runs thin is shown by Bills.

## 3. Wireframes
360 px: Cash, Purchase, Retirement. The figures are examples. **Changed since:** the four views are tabs in a line below the title; the picture of a view stands first, over the full width, with its message as the heading; the sum of Cash is a part of its own; Purchase and Retirement have their fields in their picture as well, which is an empty frame with one sentence until there is something to draw; Retirement asks only for the year at first, with the rest under "More".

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
│ │ ‾‾\____      ___/‾‾‾\___   │ │ │ ┌ How this adds up ──────────┐ │ │ │ Spent each year  [ $60,000 ]│ │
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

From 56.25 rem, here the year ahead: the chart takes the full width, below it two columns. Purchase and Retirement have the picture with its fields over the full width too, and how it adds up below. Drawers slide in from the right.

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
| Views | `PageOpts.Tabs`, name "What to plan", in a line below the title; `Opening` stands in the open one | | `?view=`, replaces |
| Answer, links, attention | `design.Opening` | `State` and the figures | section 2 |
| Cash: picture | `design.Showpiece` with `design.LinePicture`, a line of steps. `Start` is what there is now, `Line` the ends of the days, the first of them tonight. `Keep` shades what is below the amount to keep. `Mark` is the day of the answer: `Trouble`, or `Low` when the cash lasts. `Drops` are all that comes in and goes out, what is overdue today. `Other` is what is left with everyday spending. A day with one opens it in Bills. Above it 30, 60 (standard) and 90 days | `Cash.Start`, `Days`, `Keep`, `Trouble`, `Low`, `Moves`, `DaysWithEveryday` | `?days=`, replaces; `/recurring?view=calendar&day=` |
| Cash: what moves it most | `widgets.Panel`, link "All bills" (`/recurring`); `design.Rows` `Plain`, `Signed`: the five largest, one row for all payments of an item with the same amount, with their days; title → `/recurring?open=<id>`; an overdue one "Overdue since Dec 19" in red. Then what is not in the list, coming in and going out each on its own: "And 9 smaller payments" with their sum | `Cash.Grouped`, `Others` | |
| Cash: how it adds up | `design.KeyFigure`, `Said`: in your accounts now (and what is left tonight), comes in, goes out, and what is left on the last day, before everyday spending, in the same words as the picture | `Start`, `Tonight`, `In`, `Out`, `End` | |
| Purchase: fields | `design.Worksheet` without `Save`: `AmountInput` price; `ChoiceInput` when: "Now" and the next 24 months | `Purchase.Months` | `?amount=`, `?month=`, replaces |
| Purchase: picture | `design.Showpiece` with `design.LinePicture`, for "Now" with a price: the cash of the next 60 days with the purchase, lighter without it, `Mark` on the lowest day with it, `Drops` the purchase and all that comes in and goes out. The note says that everyday spending does not count | `Purchase.Ahead` | |
| Purchase: how it adds up | `design.KeyFigure`, `Said`, in the order of the kernel, without the subtotal | `Purchase.Lines` | |
| Year: picture | `design.Showpiece` with `design.LinePicture`: `Line` is the past, `Expected` the year ahead or what is tried, then with the usual pace as `Other`. `Mark` is the end. The message is what a usual month keeps. Below it the end in today's money, not at 0% | `Year.Past`, `Usual`, `Tried`, `Pace`, `Real` | |
| Year: try | in the picture, so that the line moves beside the field: `design.Worksheet` with `AmountInput` "Spend less each month"; link "Save as a plan" | | `?amount=`; `?open=new&amount=200` |
| Plans | `design.Rows`, title "Plans": name → `?open=<id>`, "Until December 2029", `Reading` "$11,800 left" or, in red, "$25,100 short", and "Runs out in May 2027" | `Year.Plans` | |
| Plan drawer | `design.Record`. Answer (`plan.*`); `Trend`, with the usual pace as `Other` for a plan that changes the household; section "What happens" with `Rows` of its amounts; section "What this assumes". Actions "Edit", More: "Delete plan" | `Plan(id)` | `?edit=<id>`, `RemovePlan` |
| Plan form | `design.Editor`: name; "Starts with" `PickInput`: What we have today, a cash account by name and balance, Another amount; that amount; first and last month as `DayInput`; "Each month" `ChoiceInput` Keep more, Spend more, with `AmountInput`; "Once" `design.EntriesInput` with name, comes in or goes out, amount, day; `Fold` "Growth": yearly change of the monthly amount, yearly return, both `PercentInput` | `PlanForm(id)`, `Starts` | `AddPlan`, `EditPlan` |
| Retirement: fields | `design.Worksheet` with `Save`: `NumberInput` the year; `FoldOpen` "More", closed at first, with two `AmountInput` and two `PercentInput`. The growth says that it is an assumption and no promise, the prices that Year ahead uses them too. An added amount of zero is an empty field | `Retirement.Saved` | `SetRetirement` |
| Retirement: picture | `design.Showpiece` with `design.LinePicture`: every year until the money ends or 30 years of retirement have passed, in today's money. `Mark` is the end of work. The message sets what it takes beside what there is when work ends, the amount that is marked. The year the savings reach it is below, because it may lie outside the drawing. `Other` is the same with 4% growth. Everything estimated is in thousands (`Step`, less for small savings), and the parts add up as shown. `Empty` without a year | `Retirement.Years`, `WorkEnds`, `Needed`, `Reach`, `Lower` | |
| Retirement: what it takes, and in the money of that year | two `design.KeyFigure`, `Said`: what you need, when you get there, simulated futures; the savings of now, what is added and the growth, which add up | `Needed`, `Futures`, `Then` | |
| How this is estimated | `design.Drawer`, `design.Record`, one per view (`?open=basis`). Cash: what counts and what does not. Purchase, year: `Rows` of the months behind the pace with what was kept in each; goals; debt payments, which go out of the usual month in Purchase and change nothing in Year ahead. Of a card, only what is paid beyond what was bought with it counts (DECISIONS.md, Months covered). Retirement: growth, prices, that the yearly amount does not grow, the 4% rule and its source, how the futures were simulated | `Basis` | |

## 5. States
- **Loading**: head and views at once; two lines for the answer, a block for the chart, five lines. While one types, the old result stays until the new one is there; it is worked out 300 ms after the last key and announced once.
- **Empty**: Cash without items: the answer, and "Add a bill or income" (`/recurring?open=new`). Year without plans: "No plans yet. A plan shows where a change would take you." Retirement without an account: `widgets.EmptyState` "See if your savings last", "Add retirement account" → `/accounts?open=new`. Not one account: `EmptyState` for the whole page, "Add account".
- **Failed**: `design.Load` for the open view only. **Refused**: at the field, in the kernel's words. **Partial**: the last sentence of the answer, never a figure that looks complete.
- **View-only**: the line in the head; no "Add plan", "Change", "Save" or "Edit". Trying works.
- **Conflict**: the forms keep what was typed, `design.Editor` offers "Use mine" and "Use theirs". `design.Worksheet` keeps them too.
- **Old plan without a first month**: attention in its drawer, "This plan does not say when it starts, so its end keeps moving." with "Set the first month". A plan whose amounts cannot be worked with (`PlanUnknown`): the row says "Cannot be worked out", the drawer offers only its form. A plan that is gone: `design.Gone`.

## 6. What moved, merged or went away
| Baseline | Now |
|---|---|
| Five tools under one another | Four views, one at a time |
| Safe to spend as the main figure of the runway | The answer in Purchase without a price. Home has the same figure, from the same function |
| A day until next income, balance on payday | `Cash.Daily` under the answer, until the real next income; it says so when a later day, the goals or nothing at all holds it back. Left out without an income |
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
All of it is in `internal/webui/pages/planning/copy.go`, with keys that start with `web.planning.`. Problems of the commands are worded in `internal/i18n/en_planningkernel.go`. Months are `design.Month`, days `design.Day`.

## 9. The kernel and other pages
`internal/kernel/planning/api.go` is the contract. The parts of section 9 of the first design are in it: one forecast of cash, one usual month, one amount to keep and one amount free to spend for every page, a first month for plans, and the proofs of the sums.

**Other pages**: Bills reads `?open=new`, `?open=keep`, `?open=<item id>` and `?view=calendar&day=`; Goals reads `?open=new&amount=`; Home's "Cash ahead" keeps its link, because Cash is the standard view. The likely range around the line, named in #347 and in the design language, has no data yet (#693). Until then the page shows no range and hints at none.
