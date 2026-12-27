# Reports

Baseline: [pages/reports.md](../pages/reports.md). Issues: #359 (page), #360 (phone). Shared parts: [KIT.md](../KIT.md). Settled since: [DECISIONS.md](../DECISIONS.md), which wins over this page. The interface is `internal/kernel/reports/api.go`, which wins over section 9.

## 1. Question and kind
**Where did the money go, and is that more than before?** A **story**: the answer, the money on its way as one picture, then the reasons as one ranked list, and the months as a chart. On an ordinary day, at the end of a month, two sentences are enough. On a bad day the person asks "why so much?" and follows a figure down: category → shop → payment.
Once or twice a month people read the answer and open one or two rows. Once a year they need taxes, a printed report or a file; those are in "More".
**Reading only**, so there is no main button. Home is about today, Budgets about the plan, Net worth about what you have, Health about how good that is. This page alone looks back over any stretch of time. Everything on it obeys the same time and the same filters; what could not do that has moved to its own page. **What stays on screen, what goes on paper** (#359 asks): the screen has the short story. The **full report** (`?view=full`) is the same report with everything open, in one column, made to print or save as PDF.

## 2. The answer
From `Page.Answer`. First sentence: spending and the comparison. Second: the first of these that applies, so that a partial total never looks complete.

| State | Sentences |
|---|---|
| More | You spent **$41,200** in the last 12 months, **$1,900 more** than a year before. Dining out grew the most: $1,150 more. |
| Less / the same | … **$640 less** than by this day in November. Groceries fell the most: $310 less. / … about the same as in October. |
| A time that still runs | You spent **$2,140** in December so far, **$180 less** than by this day in November. (the words and the figure of Home) |
| Nothing to compare with, or comparison off | … in the last 12 months. Most of it went to Housing: $14,400. |
| More out than in, nothing came in (both before the biggest change) | … That is $2,300 more than came in. / … Nothing came in. |
| A rate is missing (before all others) | … That leaves out amounts in CHF, which have no exchange rate. / Add an exchange rate for CHF to see what you spent. |
| Nothing spent, or all of it came back | You spent nothing in March 2026. |

Figures are in ink in every state. Spending more is not an error, and the page neither praises nor blames.

**Links under it:** "How this is worked out" (`?open=sum`) always; "Add rate for CHF" (`/settings?view=currencies`) when one is missing and the person may edit.
**Attention**, amber, both only for people who may edit, because both put the answer in doubt: "3 payments look like transfers between your own accounts. They add $2,400 to what you spent." → **Check them**, `/transactions?review=transfers`. And "$2,060 has no category. That is 5% of what you spent." (from 5%) → **Choose categories**, `/transactions?category=none&from=&to=`.

## 3. Wireframes
360 px. Left the page, in the middle `?open=<Dining out>`, right `?open=time` and `?open=sum`.
```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ CashFlux                    🔔 │ │ Dining out               Close │ │ Time shown               Close │
│ Reports   [Last 12 months ▾] ⋯ │ │ You spent $4,980 on this,      │ │ ◉ Last 12 months               │
│                                │ │ $1,150 more than in the same   │ │ ○ This month   ○ Last month    │
│ You spent $41,200 in the last  │ │ time a year before.            │ │ ○ This year    ○ Last year     │
│ 12 months, $1,900 more than in │ │ [Transactions]  [Open budget]  │ │ ○ One month    ○ Other days    │
│ the same time a year before.   │ │ Month by month                 │ │ Compare with                   │
│ Dining out grew the most:      │ │  ▂▃▂▄▃▅▄▆▅▇▆▅        Show data │ │ [The same time a year before▾] │
│ $1,150 more.                   │ │ Shops                          │ │ Jan 1 to Dec 22, 2026, against │
│ How this is worked out         │ │ Luigi's              $1,240.00 │ │ Jan 1 to Dec 22, 2025.  [Show] │
│ [Filters]                      │ │ Corner Café            $890.00 │ ├────────────────────────────────┤
│ ┌ You kept money in 10 of 11 ┐ │ │ Show 9 more                    │ │ How this is worked out   Close │
│ │ finished months.           │ │ │ Payments                       │ │ Came in             $68,400.00 │
│ │ (By month | Table | Flow)  │ │ │ Luigi's                 $64.20 │ │ Went out            $41,200.00 │
│ │ ▌▖▌▖▌▖▌▖▌▖▌▖▌▖▌▖▌▖▌▖▌▖▌▖   │ │ │   Dec 19, Everyday Checking    │ │ Kept, 40% of it     $27,200.00 │
│ │ ■ In  ■ Out      Show data │ │ │ Corner Café             $24.00 │ │ 812 transactions, 9 accounts   │
│ └────────────────────────────┘ │ │   Dec 12, Travel Card           │ │ Not counted                    │
│ ┌ Where it went  $41,200.00 ─┐ │ │ Show 50 more                   │ │ 46 transfers between accounts  │
│ │ [Category ▾]               │ │ └────────────────────────────────┘ │ 2 marked to leave out  $310.00 │
│ │ (Largest | Changed most)   │ │                                    │ Money back is taken off its    │
│ │ Housing        $14,400.00  │ │                                    │ purchase, on that day.         │
│ │ ▓▓▓▓▓▓▓░░░  35%, $240 more │ │                                    │ Checked against statements     │
│ │ (seven more) Show 4 more   │ │                                    │ through Nov 30.                │
│ └────────────────────────────┘ │                                    └────────────────────────────────┘
│ Where it came from             │
│ Worth knowing                  │
└────────────────────────────────┘
```
Since these were drawn, the flow (section 4) stands between the answer and the reasons, and the chart by month has moved below them.
From 56.25 rem the flow and the chart keep the full width and the list takes two thirds; the drawer slides in from the right.
```
│ Reports                                                              [Last 12 months ▾]   More ▾ │
│ You spent $41,200 in the last 12 months, $1,900 more than in the same time a year before. …      │
│ [Person ▾] [Bank ▾] [Kind of account ▾] [Account ▾]                            [Saved reports ▾] │
│ ┌ You kept money in 10 of 11 finished months. ──────────────────── (By month | Table | Flow) ┐   │
│ └─ (in in green, out in ink, twelve pairs) ──────────────────────────────────── Show data ───┘   │
│ ┌ Where it went  [Category ▾]  (Largest | Changed most) ─ total ┐ ┌ Where it came from ─ total ┐ │
│ │ Housing            ▓▓▓▓▓▓▓░░░░░░░  35%  $240 more  $14,400.00 │ │ Salary          $64,200.00 │ │
│ │ Groceries          ▓▓▓▓░░░░░░░░░░  19%  $90 less    $7,920.00 │ │ Tax refund       $2,160.00 │ │
│ │ Dining out         ▓▓░░░░░░░░░░░░  12%  $1,150 more $4,980.00 │ └────────────────────────────┘ │
│ │ (Car, Health, Travel, …)                          Show 4 more │ ┌ Worth knowing ─────────────┐ │
│ └───────────────────────────────────────────────────────────────┘ └────────────────────────────┘ │
```
## 4. Parts
`Page(area reports.API) router.PageFunc`. One `design.ReadBy` on the `View` made from the address; all parts read this one `reports.Page`. The table, the full report, a drawer and the tax view have their own query, which works with the same `View`.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame | `design.Page`, `ViewOnly`; `MoreFn` | `Page.CanEdit`, `Page.Copies` | More: Full report (`?view=full`), Download (`?open=files`), Taxes (`?view=tax`), Ask the assistant (`/assistant?about=report`), Older copies (`?open=copies`, only while there are any) |
| Time shown | `design.TimeShown` in `Scope` (section 9) with `Against` | `Page.Time`, `Page.Against` | `?month=`, `year=`, `months=` or `from=&to=`, with `against=`; `area.Choose`, without a message |
| Answer, links, attention | `design.Opening` | `Page.Answer`, `Page.Out.Missing`, `Checks` | section 2 |
| Filters | `design.Filters` without a search: Person (from two members on), Bank, Kind of account, Account; `Views` are the **saved reports** | `Page.Choices`, `Saved`, `ActiveSaved` | `?member=`, `bank=`, `kind=`, `account=`; `area.Save`, `area.Forget`, both with Undo |
| Chart | `widgets.Panel` (`HeadingLevel: 2`), its title is the takeaway; `kit.Segmented` By month, Table | `Page.Steps`, `Page.StepKind` | `?view=table` |
| By month | `charts.Bar`, two series: In (`--fw-chart-1`, green) and Out (ink), `DataToggle`, `FormatValue`. Up to a month: days. Up to 24 months: months. Longer: years. A step that still runs is named "Dec so far" | `Page.Steps` | `OnActivate` → `?open=<step>`, `2026-11` |
| Table | On paper, in the full report, plain `widgets.Table`s of six months each, because a page cannot be scrolled. On the page `widgets.MatrixTable` in its own scrolling box, first column fixed; below 48 rem `ActivePeriod` shows one step at a time under a `kit.Select`. Rows: came in, went out, kept, then the categories. At most twelve columns: more than 12 months go by year | `area.Table` | `OnActivate` → `?open=<category>` |
| Flow, the showpiece | `design.Showpiece` with `design.FlowPicture`, right under the answer: at most five sources and the rest on the left, everything that passes in the middle, ten categories and the rest and what was kept on the right, each ribbon as thick as its amount. Its title is the takeaway: "You kept $2,750 of the $5,700 that came in". Pointing at an end inks it and reads out the amount and the change. On a phone the ends stand below each other, each with its share of the whole: the five largest categories and Everything else (`Flow.Few`), and the two lists below are closed to their headings. When a category is followed, the focus goes to the first end, and on the way back to the one that was followed (`FlowOpts.Moved`). | `Page.Flow`, `Detail.Parts` | a category → `?into=dining`: the picture shows what it is made of, "Back to all the money", "Show the payments"; a part, a source → its drawer; Everything else → `?open=all-out`, `all-in`: every category or source; Kept → `?open=sum` |
| **Where it went** | `design.Rows` with `Title`, `Total`; `Meter` for the share, `Facts` share and change; eight rows, then "Show more". Head: `kit.Select` By (Category, Shop, Person, Tag, Everyday or bill, Biggest payments, a field of your own) and `kit.Segmented` Largest, Changed most | `Page.Went`, `Page.Ways` | `?by=`, `?sort=change`; a title opens its drawer |
| Where it came from; Worth knowing | the same, by source, five rows, no switches; `design.Rows` `Plain` in a panel, at most six facts, worst first, left out when there are none | `Page.Came`; `Page.Findings` | the same; below |

"Went" always adds up to its total. Subcategories count under their parent; the drawer shows them. "Without a category" is a row of its own. By tag, a payment with two tags would count twice: it stands under "Several tags". By person, what belongs to several people is shared by the household's rule. By "Changed most", things that fell to zero are in the list, and one that is new says "New". By payment, the 50 largest are followed by one row for all others.
**Worth knowing** can say: fees and interest, $214 (`?open=fees`, the charges); the month you spent most, August (`?open=2026-08`); the biggest payment (`/transactions?open=<id>`); "You spent nothing on 74 days" (`?open=days`: spending by weekday in `charts.Bar`, number of payments, the average and the middle one); "Bills take 58% of what you spent" (`?by=class`); "You can deduct this in 2026", $8,420 (`?view=tax`); at most two events of this time (`/events?open=<id>`).
**Drawer**, one `design.Drawer` with `design.Record`; its key is `open`.
| `open` | Content |
|---|---|
| a row's id: a category bare, others with their kind, `shop:`, `member:`, `tag:`, `class:`, `field:`, `in:` for income | Answer "You spent $4,980 on this, $1,150 more than …". Main "Transactions" (`/transactions` with every filter it knows, section 9). Actions "Open budget" (`/budgets?open=<id>`) when it has one. Month by month (`charts.Bar`, one series, ink). **Parts** (a category: subcategories, then shops; others: categories). **Payments**: exactly those that count here, 20 at first, the counted part of a split with "Part of $210.40", and one of which something came back with "$60.00 of $180.00 came back", each → `/transactions?open=<id>` |
| `2026-11`, `2026-11-04`, `2025` | A step. In, out, kept; its five largest categories; "Show only this month" (sets `month`); Transactions |
| `sum` | How this is worked out, as in the wireframe. `widgets.Descriptions` `Inline`; what is not counted, with number and amount; the comparison in days; statements; the converted currencies |
| `files` | A list of files, each with one sentence and **Download**: Report as a table (months by category), Categories, Shops, People, Income, Every payment counted. "They cover Jan 1 to Dec 22, 2026, in USD." In the tax view: Deductions, Sales, for the tax year |
| `copies` | Copies of the old app, read only: name (it says which time they cover, in the words of that day; no dates are kept), day, in, out, kept, largest categories and shops; Delete with Undo |
| `taxes` | the form for the estimate, below |

**Full report**, `?view=full`: one column, no switches. The answer; in, out, kept; the chart; the table; every category with its change; 25 shops; people; tags; income; worth knowing; how it is worked out. Head: `Main` "Print or save as PDF" (`design.Print`), "Back to the report". On paper the rail, the head's buttons and links under the answer are gone and a panel does not break across two pages where it fits on one.
**Taxes**, `?view=tax`: `Scope` is `design.Period` with `Years`, the calendar year. No filters, and the page says "For the whole household." Answer: "You can deduct **$8,420** in 2026 so far. Send **$1,300** by Jan 15." or "Nothing is marked as deductible in 2026."
1. **What you can deduct**: `design.Rows` with `Groups` by line of the tax form, the total of each, categories in it; last group "No line chosen yet", its rows with "Choose a line" (`/categories?open=<id>`).
2. **Sold investments**: groups "Held for more than a year" and "Held for a year or less", `Signed`, rows → `/investments?open=<sale id>`. A third group, "Not in the sums", has the sales whose gain cannot be worked out, each with "Cost not known" or "Currency not known" in the place of the amount (`Sales.LeftOut`). A fourth, "In a retirement account", names the sales inside one: they are in no sum and in no loss, because tax asks for what is taken out of such an account and not for its sales. Below a loss: "$3,000 of the loss counts this year. $1,200 goes over to next year." Left out without sales.
3. **Tax to send**, only after `?open=taxes` was filled in: `widgets.Descriptions` `Inline`: income without tax taken out, deductions, tax for the year at your rate, the amount that is safe, sent so far, to send by Jan 15. Before that one line, "Do you earn money without tax taken out?" and **Estimate**. `design.Editor`: which income (`ListInput`, income categories), your rate (`PercentInput`), last year's tax and income (`AmountInput`), sent for each of the four dates (`AmountInput`). Always below: "An estimate by US rules from what you entered. It is not tax advice."

## 5. States
- **Loading**: head and time at once; two lines for the answer, a block, eight rows. After a change of time or filter the old figures stay until the new ones are in; the new answer is announced once. The full report enables "Print" when everything has been drawn.
- **Empty** (`Page.Empty`, no transactions at all): `widgets.EmptyState` "See where your money goes", "Add transaction" → `/transactions?open=new`. No time, no filters.
- **Nothing in this time**: the answer says so, time and filters stay. "Show all time" (`?months=all`); with a filter on also "Clear filters".
- **Failed**: `design.Load`, "Try again". A drawer or the tax view that fails leaves the rest alone. **Partial**: section 2, and each total in the page names its own missing currencies (`design.Total`). In a list, amounts that cannot be converted are one row, "In CHF, no exchange rate", with their own amounts and without a share.
- **View-only**: the line in the head; no attention, no rate, no saving or deleting, no tax form. Time, filters, files and printing work, and the time is still remembered (`EditOwn`).
- **Conflict**: only the tax form, with "Use mine" and "Use theirs". A saved report of the same name is replaced, and Undo brings the old one back. **Unknown `open`**, or a record that is gone: `design.Gone`. A row without anything in this time: its title and "Nothing in the time shown."

## 6. What moved, merged or went away
| Baseline | Now |
|---|---|
| Tabs Summary and Full, 14 numbered sections, index, "Annual review" | One page and its version for paper |
| Verdict, Income, Spending, Kept, savings rate with "How is this number built?" | The answer; `?open=sum` has the figures and what they rest on |
| Health score, 01 What's strong, the weak factors in 09, Core trends of debt | **Health** (`/health`), which has each factor with its records. Strengths and risks said the same thing twice |
| Net worth; return of each investment account; 00 Where you stand: averages, months covered, debts, card use | **Net worth**, **Investments**, **Health** (`?open=kept`, `reserve`, `payments`, `cards`) and **Debt**, which own them |
| 02 Money flow, "Where each $100 went"; 03 The year in motion: table, heaviest and lightest month, purchases, weekdays | Views Flow and Table, Worth knowing, `?open=days`. The lightest month is in the chart. The line of the credit score is dropped, as Credit shows none |
| 04, 05, 13: categories, tags, payees, biggest payments, members, own field, fixed and chosen spending, folded table | **Merged** into "Where it went" with one choice of "by". "Roll up subcategories" is dropped: always on, and the drawer has the parts |
| 06 Goals, 07 Budgets, "How far budgets landed from plan"; 10 The plan, Recommended actions, "Turn into action" | **Goals**; **Budgets**, `/budgets?view=year&year=`; **Fix my finances**. A to-do "Follow up on the report" said nothing about what to do |
| 08 Watch list, 09 Problem spots | "Changed most". Subscriptions and price rises: **Bills & recurring**. The rest: attention and Worth knowing; months with more going out: the chart and its title. Transfers entered twice: Transactions |
| 11, 12 Deductions, tax form, sales, estimate; "How this is computed" with outside benchmarks | **Merged** into Taxes, by calendar year; into one drawer and one sentence in each other. Benchmarks are Health's |
| Institutions, owners, types, accounts; saved scopes; saved views | Four filters and **one** kind of saved report, which keeps time and filters. Both old kinds are taken over; one with several accounts keeps them |
| **Dropped:** taking a snapshot; the limits of 20 views and 24 snapshots, where the oldest goes without a word | A PDF is the better copy: it holds the whole report and can be sent. Old ones stay readable |
| **Dropped:** Report metrics. "Not final yet" with statements | Studio has the builder and every `report_*` figure. One sentence in `?open=sum` |
| 12 CSV files with overlapping content | Six, and two for taxes. All follow the time, the filters and the exact figures of the page, and carry currency and days |

## 7. Addresses and keys
`/reports` with the time as one of `month=2026-11`, `year=2026`, `months=1|3|6|12|24|60|all`, `from=2026-12-01&to=2026-12-07` (the weekly summary links so); `against=before|year|none`; `member`, `bank`, `kind`, `account` (several ids with commas, from a saved report); `by=shop|member|tag|class|payment|field:<key>`, `sort=change`; `view=table|full|tax`; `into=<id>` for the line the flow is about; one `open`. Without a time: the one used last, else 12 months. A time nobody can read counts as none. Without `against`: up to a month the time before, longer the same time a year before.
Changing time, filters, `view=table`, `by` or `sort` replaces the entry in the history. Opening a drawer, the full report or taxes adds one, so Back returns.
**Old addresses:** `/reports/summary` → `/reports`; `/reports/full` → `/reports?view=full`; `#rpta-04` → `/reports`, whose list shows categories.
Keys: `[` and `]` step through the time, as elsewhere. No main action, so `n` does nothing, except in the full report, where it prints. Escape closes.
Focus: a drawer starts at its title and returns to what opened it. "Show more" moves it to the first new row. The arrows walk the lists, and in the chart from month to month: "November: $5,700 in, $3,420 out." The table is read with the category and the month of a cell. Targets in the head and the switches are 44 px; at 200% text the switches wrap.

## 8. Copy
Keys start with `web.reports.`; plural forms are one / other. Amounts in sentences are `design.Whole`. `{time}` and `{than}` are phrases from the row "time".

| About | Key and text |
|---|---|
| page, More | `title` Reports<br>`full` Full report<br>`files` Download<br>`tax` Taxes<br>`ask` Ask the assistant<br>`copies` Older copies<br>`back` Back to the report<br>`print` Print or save as PDF<br>`empty.title` See where your money goes<br>`empty.text` Add or import transactions. Then you see here what came in, what went out and what changed.<br>`empty.add` Add transaction |
| time (`design.TimeShown` has the names of its choices) | `time.month` in {month}<br>`time.monthSoFar` in {month} so far<br>`time.year` in {year}<br>`time.yearSoFar` in {year} so far<br>`time.months` in the last {count} month / in the last {count} months<br>`time.days` from {from} to {to}<br>`time.day` on {day}<br>`time.all` since {day}<br>`than.month` in {month}<br>`than.byDay` by this day in {month}<br>`than.year` in the same time a year before<br>`than.before` in the {count} day before / in the {count} days before |
| answer | `answer.more` You spent {amount} {time}, {change} more than {than}.<br>`answer.less` You spent {amount} {time}, {change} less than {than}.<br>`answer.same` You spent {amount} {time}, about the same as {than}.<br>`answer.only` You spent {amount} {time}.<br>`answer.nothing` You spent nothing {time}.<br>`answer.partial` That leaves out amounts in {currencies}, which have no exchange rate.<br>`answer.noRates` Add an exchange rate for {currencies} to see what you spent.<br>`answer.over` That is {amount} more than came in.<br>`answer.noIncome` Nothing came in.<br>`answer.grew` {name} grew the most: {amount} more.<br>`answer.fell` {name} fell the most: {amount} less.<br>`answer.largest` Most of it went to {name}: {amount}. |
| links, attention, filters | `sum` How this is worked out<br>`rate` Add rate for {currencies}<br>`all` Show all time<br>`check.transfers` {count} payment looks like a transfer between your own accounts. It adds {amount} to what you spent. / {count} payments look like transfers between your own accounts. They add {amount} to what you spent.<br>`check.transfers.do` Check them<br>`check.none` {amount} has no category. That is {percent} of what you spent.<br>`check.none.do` Choose categories<br>`filter.member` Person<br>`filter.bank` Bank<br>`filter.kind` Kind of account<br>`filter.account` Account<br>`filter.all` All<br>`filter.shared` Shared<br>`filter.matches` Show {count} transaction / Show {count} transactions<br>`saved` Report saved<br>`forgotten` Saved report deleted |
| chart | `chart.kept` You kept money in {kept} of {count} finished month. / You kept money in {kept} of {count} finished months.<br>`chart.one` {in} came in and {out} went out.<br>`flow.kept` You kept {amount} of the {in} that came in<br>`flow.over` You took {amount} from savings<br>`flow.saved` Nothing came in, so all of it came from savings<br>`flow.into` What the {amount} for {name} went to<br>`chart.table` Every category, month by month<br>`view` What this shows<br>`view.steps` By month; `.days` By day; `.years` By year<br>`view.table` Table<br>`in` In<br>`out` Out<br>`kept` Kept<br>`soFar` {month} so far<br>`step.says` {step}: {in} in, {out} out.<br>`line.savings` From your savings<br>`line.others` Everything else |
| where it went | `went` Where it went<br>`came` Where it came from<br>`by` Show by<br>`by.category` Category<br>`by.shop` Shop<br>`by.member` Person<br>`by.tag` Tag<br>`by.class` Everyday or bill<br>`by.payment` Biggest payments<br>`sort` Order<br>`sort.size` Largest<br>`sort.change` Changed most<br>`share` {percent}<br>`change.more` {amount} more<br>`change.less` {amount} less<br>`change.same` No change<br>`change.new` New<br>`none.category` Without a category<br>`none.shop` Without a name<br>`none.member` Nobody in particular<br>`none.tag` Without a tag<br>`none.field` Not filled in<br>`several.tags` Several tags<br>`noRate` In {currency}, no exchange rate<br>`class.flex` Everyday<br>`class.fixed` Bills<br>`class.non-monthly` Now and then<br>`more` Show {count} more |
| worth knowing | `know` Worth knowing<br>`know.fees` Fees and interest<br>`know.dearest` The month you spent most<br>`know.biggest` The biggest payment<br>`know.free` You spent nothing on {count} day / You spent nothing on {count} days<br>`know.bills` Bills take {percent} of what you spent<br>`know.tax` You can deduct this in {year}<br>`know.event` {event}, {day} |
| drawers: a row, a step, days | `row.more` You spent {amount} on this, {change} more than {than}.<br>`row.less` You spent {amount} on this, {change} less than {than}.<br>`row.same` You spent {amount} on this, about the same as {than}.<br>`row.only` You spent {amount} on this {time}.<br>`row.income` {amount} came in from this {time}.<br>`row.steps` Month by month<br>`row.parts` Subcategories<br>`row.shops` Shops<br>`row.categories` Categories<br>`row.payments` Payments<br>`partOf` Part of {whole}<br>`returned` {amount} of {whole} came back<br>`row.budget` Open budget<br>`transactions` Transactions<br>`nothing` Nothing in the time shown.<br>`step.only` Show only this month; `.year` Show only this year<br>`step.kept` You kept {amount} {time}.<br>`step.over` You spent {amount} more than came in {time}.<br>`days.title` When you spend<br>`days.says` {weekday} is the day you spend most.<br>`days.count` Payments<br>`days.average` Average payment<br>`days.middle` Half of them are below |
| worked out | `sum.in` Came in<br>`sum.out` Went out<br>`sum.kept` Kept<br>`sum.keptShare` Kept, {percent} of it<br>`sum.counted` {count} transaction / {count} transactions<br>`sum.accounts` From {count} account / From {count} accounts<br>`sum.left` Not counted<br>`sum.transfers` {count} transfer between accounts / {count} transfers between accounts<br>`sum.excluded` {count} you marked to leave out<br>`sum.later` {count} dated after today<br>`sum.refunds` Money back is taken off its purchase, on the day of the purchase.<br>`sum.against` Compared with {from} to {to}, the same number of days.<br>`sum.months` Averages leave out {month}, which is not over.<br>`sum.checked` Checked against statements through {day}.<br>`sum.unchecked` Not checked against a statement yet.<br>`sum.rates` Amounts in {currencies} are converted at the rates you saved. |
| files, copies | `file.table` Months by category; `.categories` Categories; `.shops` Shops; `.members` People; `.income` Income; `.payments` Every payment counted; `.deductions` Deductions; `.sales` Sold investments<br>`file.covers` They cover {from} to {to}, in {currency}.<br>`file.get` Download<br>`file.done` {file} downloaded<br>`copies.says` Figures as they were on the day you kept them.<br>`copies.delete` Delete copy<br>`copies.deleted` Copy deleted |
| taxes | `tax.says` You can deduct {amount} {time}.<br>`tax.nothing` Nothing is marked as deductible {time}.<br>`tax.send` Send {amount} by {day}.<br>`tax.enough` You have sent enough so far.<br>`tax.whole` For the whole household.<br>`tax.deduct` What you can deduct<br>`tax.noLine` No line chosen yet<br>`tax.line` Choose a line<br>`tax.sales` Sold investments; `.long` Held for more than a year; `.short` Held for a year or less<br>`tax.loss` {amount} of the loss counts this year. {rest} goes over to next year.<br>`tax.estimate` Tax to send<br>`tax.ask` Do you earn money without tax taken out?<br>`tax.start` Estimate<br>`tax.edit` Edit<br>`tax.income` Income without tax taken out; `.minus` Deductions; `.year` Tax for the year at {percent}; `.safe` Safe amount; `.sent` Sent so far; `.due` To send by {day}<br>`tax.safe.says` {percent} of last year's tax. Sending that much avoids a penalty, whatever this year brings.<br>`tax.advice` An estimate by US rules from what you entered. It is not tax advice.<br>`form.title` Your taxes in {year}<br>`form.which` Which income has no tax taken out?<br>`form.rate` Your tax rate (%)<br>`form.last` Last year's tax<br>`form.lastIncome` Last year's income<br>`form.sent` Sent by {day}<br>`form.saved` Tax details saved |

## 9. Missing
**`internal/kernel/reports`** (area empty today). It fixes #546, #547, #548, #549, #551, #552 and #553 on the way. `Page` is needed first.
```go
type API interface {
	Page(ctx context.Context, view View) (Page, error); Row(ctx context.Context, view View, rowID string, payments int) (Row, error) // a drawer; payments: how many to return
	Table(ctx context.Context, view View) (Table, error); Full(ctx context.Context, view View) (Full, error) // Full: Page, Table, and every list for paper
	Tax(ctx context.Context, year int) (Tax, error); File(ctx context.Context, view View, request FileRequest) (File, error) // Kind, Year for taxes, Headings map[Column]string
	Choice(ctx context.Context) (View, error); Choose(ctx context.Context, view View) (kernel.Receipt, error); Save(ctx context.Context, name string, view View) (kernel.Receipt, error); Forget(ctx context.Context, name string) (kernel.Receipt, error)
	Copies(ctx context.Context) ([]Copy, error); RemoveCopy(ctx context.Context, copyID string) (kernel.Receipt, error); EditTax(ctx context.Context, edit TaxEdit) (kernel.Receipt, error) // Year, Stamp, TaxDraft
}
type View struct { Time Time; Against Against; MemberID, BankID, Kind string; AccountIDs []string; By string; Changed bool }
type Time struct { Kind TimeKind; Months int; From, To time.Time }  // Month, Year, Months, All, Days; the page fills in what the address says, Page.Time is the result
type Page struct {
	Today time.Time; CanEdit, Empty bool; Time, Before *Span; Against Against // Span{Time; From, To; Running bool; Days int}; Before nil: nothing to compare with
	Answer Answer                       // Way (More, Less, Same, Only, Nothing, Back, NoRates), Change *money.Money, Then Reason, Name, Amount
	In, Out, Kept kernel.Total; KeptShare *int                     // hundredths of a percent; nil without income
	Checks []Check; Sum Sum             // Check{Kind, Count, Amount, Percent}; Sum: counted, accounts, transfers, left out, later, statement day, converted currencies
	Steps []Step; StepKind StepKind; KeptIn, Finished int // Step{ID string; From, To; In, Out, Kept money.Money; Running bool}
	Flow Flow                           // Sources, Targets []Share{RowID, Name, Amount, OfHundred money.Money}; Kept or FromSavings
	Went, Came List; Ways []Way; Findings []Finding; Choices Choices // Way{By, Name}: only those that apply here
	Saved []Saved; ActiveSaved string; Copies int
}
type List struct { Total kernel.Total; Rows []Line }               // in the order asked for; complete, the page shows the first eight
type Line struct { ID, Name string; Kind LineKind; Amount money.Money; Share *int; Before, Change *money.Money; New bool; Day time.Time }
type Row struct { Line; Steps []Step; Parts []Part; Payments []Payment; PaymentCount int; BudgetID string; Filter Filter } // Part{Kind, Rows []Line}
type Payment struct { TransactionID, Name, Account string; Day time.Time; Counted money.Money; Of *money.Money; Back bool }
type Tax struct { Span Span; Deductible kernel.Total; Lines []TaxLine; Sales *Sales; Estimate *Estimate; Draft TaxDraft; Stamp kernel.Stamp }
```
- **One definition of spent, income and kept**, in a pure package that Home, Budgets, Household, Health and this page use: whole time given, both days included, nothing dated after today, transfers and excluded ones out, money back taken off its purchase, on the day of the purchase, splits by line, each amount converted once. Home's December and `?month=2026-12` must be the same cent for cent.
- **Rows add up** to their total, in every `By`, with their own rows for no category, several tags and missing rates. Shares are rounded so that they come to 100%. `OfHundred` comes to exactly 100.
- **Comparison**: the same days, moved back by months or a year; a day a month does not have is its last. `Before` is nil when records begin after its first day. Averages and `KeptIn` use finished steps only, from the first record on. **Shop** is the cleaned name of the transaction (Rules). **Fees** are found as today, but only what went out counts.
- **Tax**: always the calendar year; the estimate takes only the chosen income; 110% when last year's income asks for it; the payment in January belongs to the year before. For a year whose rules the app does not know there is no estimate and no form (`NoRules`), never last year's rule. Last year's tax stays empty when that return was not for all 12 months, and a married person who files alone says so (`Separate`). Sales without a known cost and amounts without a rate are in no sum, and the page says how many. A line of the form is known by its key, because its number can change from year to year. Old entries, saved views, scopes and snapshots are taken over from the browser's storage, once.

**Shared parts**, most needed first:
```go
type RangeOpts struct { Today, First rx.Getter[time.Time]; Shown rx.Getter[Range]; Choose func(Range); Against bool } // First: the first record, for "All time"
type Range struct { Month, Year string; Months int; All bool; From, To time.Time; Against string }
func RangeOf(rc *router.Context) rx.Getter[Range]                         // reads month, year, months, from and to, against
func TimeShown(ctx context.Context, rc *router.Context, o RangeOpts) h.Node // the button, [ and ], and the drawer ?open=time, on widgets.PeriodPicker
func Print(ctx context.Context) error                                // and the paper styles of the shell and of design.Page
func Download(ctx context.Context, name, mime string, data []byte) error // Artifacts asks for DownloadFile: one of the two is enough
```
Transactions, Activity and Household choose days as well and could use `TimeShown`.
**Other pages.** `pages.go`: `/reports/summary` and `/reports/full` in `moved`. Transactions reads `from`, `to`, `category`, `member`, `account`, `bank`, `kind`, `tag`, `shop=<name>`, and `review=transfers`. Categories reads `open=<id>`. Investments' link "Reports" beside sold investments goes to `/reports?view=tax`. Budgets keeps "See spending by category" on `/reports`. The address table of the design language needs `year`, `against`, `sort`, `bank`, `kind`.
**Widgets:** filed [#230](https://github.com/monstercameron/GoWebFrameWidgets/issues/230), amounts and colours in `charts.Sankey`; the flow is drawn by `design.FlowPicture`, which bends to a phone as well. Open already: #219, totals in `MatrixTable`. **Werks:** filed [#221](https://github.com/monstercameron/GoWebFrameWerks/issues/221), printing.
