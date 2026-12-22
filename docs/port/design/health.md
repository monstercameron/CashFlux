# Health

Baseline: [pages/health.md](../pages/health.md). Issues: #377 (page), #378 (phone). Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind
**Are we doing all right, and what holds us back?** A **story**: the score in a sentence, then what it is made of, most costly first. On an ordinary day the first sentence is enough. On a bad day the person asks "why so low?" and opens the first line of the list.
People come about once a month and only read, so there is **no main button** and no "More". Always the whole household, today: no filter.

**The border with Fix my finances (`/plan`): Health judges, Fix my finances acts.** Health says how things are, how far each is from good, and which records say so. It never says what to do or in which order; its buttons only open the records behind a figure. The one step onward is the link under the answer. Fix my finances names the step, shows no score, and may link to `/health?open=<word>` as the evidence for it. Both take months covered and money kept from one function.

**One score.** Credit habits becomes `/debt?view=credit` and should show no second figure from 0 to 100: how much of the limits is in use is one line here, and what each card needs is there (#471).

## 2. The answer
From `Page.Score`. The first sentence by `Band`, the second by `Gap`, the line that lost most points.

| State | Sentences |
|---|---|
| Excellent, good, fair | Your money health is **86** out of 100, and that is excellent. / **66** … good. / **48** … fair. The biggest gap: your cash and savings would last 2.3 months. |
| Weak, critical | Your money health is **30** out of 100. That needs some work. / **18** … That needs attention now. The biggest gap: you spend $1,500 a month more than comes in. |
| All points | Your money health is **100** out of 100. Nothing holds it back. |
| A rate is missing | Your money health is **66** out of 100, and that is good. That leaves out amounts in CHF, which have no exchange rate. |
| Too little yet, time helps | Your first score comes after a whole month of records: **Jan 1**. |
| Too little, time does not help | There is too little here for a score. It needs at least two of the lines below. |
| No accounts | No answer. The empty view (section 5). |

The figure is green for excellent and good, amber for fair and weak, red for critical; the words say it too. The missing currency takes the place of the gap, as on Net worth.

**Links under the answer** (`Opening.Links`): **See what to do first** → `/plan`, always. **How this is worked out** → `?open=score`. **Add rate for CHF** → `/settings?view=currencies`, when `Missing` is not empty and the member may edit. **Attention: never.** The gap is in the answer already, and what to do about it is Fix my finances.

## 3. Wireframes
360 px. Left the page, in the middle `?open=reserve`, right `?open=bill` and `?open=score`. Score, band, gap and the way to the first step are in the first half of the screen.

```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ CashFlux                    🔔 │ │ Cash to fall back on     Close │ │ A surprise bill          Close │
│ Health                         │ │                                │ │                                │
│                                │ │ Your cash and savings would    │ │ A bill of $2,000 would leave   │
│ Your money health is 66 out of │ │ last 2.3 months without        │ │ $6,096 of your cash.           │
│ 100, and that is good. The     │ │ income.                        │ │ $1,000              $7,096 left│
│ biggest gap: your cash and     │ │ [Accounts]                     │ │ $2,000              $6,096 left│
│ savings would last 2.3 months. │ │ 12 of 25 points                │ │ $4,000              $4,096 left│
│ See what to do first           │ │ Good from 3 months: $2,464     │ │ $7,000              $1,096 left│
│ How this is worked out         │ │ more than you have.            │ │ Your cash today: $8,096.       │
│ ┌ What counts ───────────────┐ │ │                                │ ├────────────────────────────────┤
│ │ Cash to fall back on       │ │ │ How it is worked out           │ │ How this is worked out   Close │
│ │                   12 of 25 │ │ │ Cash and savings     $8,096.00 │ │                                │
│ │ Would last 2.3 months      │ │ │ A month costs        $3,520.00 │ │ Six things together make 100   │
│ │ Good from 3 months         │ │ │ Lasts               2.3 months │ │ points. What does not apply to │
│ │ ▓▓▓▓▓▓▓▓▓▓▓▓░░░│░░░░░░░░░  │ │ │ The average of Sep, Oct and    │ │ you is left out, and the others│
│ │ Money you keep    15 of 25 │ │ │ Nov, with loan payments.       │ │ count for more.                │
│ │ 12% of what comes in       │ │ │                                │ │                                │
│ │ (four more)                │ │ │ Accounts                       │ │ Excellent           80 to 100  │
│ └────────────────────────────┘ │ │ Joint checking       $3,096.00 │ │ Good                 60 to 79  │
│ ┌ Over time ─────────────────┐ │ │ Rainy Day Savings    $5,000.00 │ │ Fair                 40 to 59  │
│ │ 3 points better than a     │ │ │                                │ │ Needs work           25 to 39  │
│ │ month ago. (12 bars)       │ │ │ How points are given           │ │ Needs attention       0 to 24  │
│ └────────────────────────────┘ │ │ A quarter of them at 1 month,  │ │ It is about this household and │
│ (If something goes wrong)      │ │ 60% at 3 and all from 6.       │ │ is worked out on this device.  │
│ Home Transactions Add Budgets  │ └────────────────────────────────┘ │ It is not a credit score.      │
└────────────────────────────────┘                                    └────────────────────────────────┘
```

From 56.25 rem: the list on the left, the two smaller panels beside it on the right. The drawer slides in from the right.

```
│ Health                                                                                      │
│ Your money health is 66 out of 100, and that is good.                                       │
│ The biggest gap: your cash and savings would last 2.3 months.                               │
│ See what to do first     How this is worked out                                             │
│ ┌ What counts ─────────────────────────────────┐ ┌ Over time ───────────────────────────┐   │
│ │ Cash to fall back on                12 of 25 │ │ 3 points better than a month ago.    │   │
│ │ Would last 2.3 months   Good from 3 months   │ │ 58 58 60 61 59 60 62 61 62 64 63 66  │   │
│ │ ▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓░░░░│░░░░░░░░░░░░░░░        │ │ ▆  ▆  ▆  ▆  ▆  ▆  ▆  ▆  ▆  ▆  ▆  ▆   │   │
│ │ Money you keep                      15 of 25 │ │ Jan Feb Mar … Nov Now      Show data │   │
│ │ 12% of what comes in    Good from 20%        │ └──────────────────────────────────────┘   │
│ │ Card limits in use                   5 of 10 │ ┌ If something goes wrong ─────────────┐   │
│ │ 42% of your limits      Good up to 30%       │ │ 20% less income                      │   │
│ │ Net worth over 6 months              6 of 10 │ │ Your cash would last 25 months       │   │
│ │ Budgets kept                         8 of 10 │ │ A bill of $2,000                     │   │
│ │ Debt payments                       20 of 20 │ │ $6,096 of your cash is left          │   │
│ │ (Not counted: what does not apply, and why)  │ │ Card rates up 5 points: $8.75 a month│   │
│ └──────────────────────────────────────────────┘ └──────────────────────────────────────┘   │
```

## 4. Parts
`Page(area health.API) router.PageFunc`. One `design.Read` of `area.Page`; the page and every drawer read it, so they cannot disagree. No command.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame | `design.Page`: `Title`, `ViewOnly`, `Opening` | `CanEdit`, `Score`, `Ready`, `Missing` | section 2 |
| What counts | `design.Rows` with two `Groups`. **counts**: `Title`, `Href` `?open=<word>`, `Facts` value and target, `Reading` "12 of 25", `Meter` (`Percent` the part of its points, `Marker` where good begins, `MarkerText` the target, `Tone`). Good is `Good`, short is `Watch`, no points at all is `Bad`. When more goes out than comes in, a last row "More going out than coming in", `Reading` "−15", `Tone` `Bad`, no link: the readings add up to the score. **left**: `Detail` why; note "Their points are shared among the others." | `Factors`, `Score.Deducted`, `NotCounted` | "Add budget" `/budgets?open=new`; "Add rate"; "Add limit" `/accounts?edit=<id>`, only when one card is meant. Not for view-only members |
| Over time | `widgets.Panel` (`HeadingLevel: 2`), the sentence, `charts.Bar`: one series, `Slot: 1`, `Domain{0, 100}`, `ShowValues`, `DataToggle`, months as labels, the last one "Now". Bars, because each month is judged by itself and the figure is then on the bar, without pointing. The list comes before this chart, unlike on Net worth: the parts are the evidence, and the history explains nothing | `History`, `Change` | |
| If something goes wrong | `widgets.Panel` with `design.Rows` `Plain`, one row for each of three: `Title` the case in its standard size, `Detail` the result, `Href` `?open=pay`, `bill`, `rates` | `Shocks` | |

**Drawer**, one `design.Drawer` with `design.Record`; its key is `open`. For a factor: `Answer` the sentence; section "Points" with "12 of 25 points" and the distance to good; "How it is worked out" (`widgets.Descriptions` `Inline`, the last line is the value, and one line on the time it covers); its rows (`design.Rows` `Plain`); "How points are given", one sentence.

| `open` | Worked out from | Rows | Buttons |
|---|---|---|---|
| `kept` | Came in, went out, kept, by month | **Month by month**: what was kept in each. **Higher than usual**: at most three categories, "$640 lately, usually $480", → `/transactions?category=&from=&to=`. One line: bills and subscriptions take $1,480 of it a month | Transactions (`?from=&to=`), Bills (`/recurring`) |
| `reserve` | Cash and savings, what a month costs | Accounts → `/accounts?open=<id>` | Accounts |
| `payments` | Payments a month, income a month | Debts with their payment → `/debt?open=<id>`; one without a payment says "No payment entered" | Debts (`/debt`) |
| `cards` | Owed, limits | Cards, "$2,100 of $5,000"; one without a limit says so → `/debt?open=<id>` | Card habits (`/debt?view=credit`) |
| `worth` | On Jul 1, today | none | Net worth (`/networth?months=6`) |
| `budgets` | Kept, of how many | Budgets that went over, "$38 over" → `/budgets?open=<id>&month=` | Budgets |
| `pay`, `bill`, `rates` | `Descriptions` `Inline`: every size with its result, side by side in one look, nothing to choose. Then what it rests on | | |
| `score` | Text of the wireframe, the bands, and "Earlier months are worked out again from your records, with today's budgets, limits and payments." | | |

## 5. States
- **Loading**: head at once, two lines for the answer, six for the list. After a change elsewhere the page stays until the new figures are in; a changed answer is announced once.
- **Empty** (`Empty`, no account in use): `widgets.EmptyState` "See how your money is doing", "Add account" → `/accounts?open=new`.
- **Too little**: the answer of section 2; "What counts" shows what is known, without points (`Reading` empty, no `Meter`), and "Not counted" says what is missing. No history. "If something goes wrong" only with what is known.
- **Failed**: `design.Load`, "Try again". One factor that fails is not a failed page: it goes to "Not counted" with "Could not be read", and never looks like one that does not apply.
- **View-only**: the line in the head and no "Add" buttons. **Conflict**: none, the page writes nothing. **Partial**: amounts without a rate are left out of a factor and named; when nothing else is left the factor goes to "Not counted" with "Add rate".
- **Less than three months of records**: the average of the whole months there are, and the drawer names them. **History** with fewer than two months: "Next month you can compare." instead of the chart. **Unknown `open`**, or a factor that is not counted: `design.Gone`.

## 6. What moved, merged or went away
| Baseline | Now |
|---|---|
| Ring, "out of 100", band, colours. Change since last month, streaks, recovery | The first sentence; a ring would say the same figure again. One sentence over the chart, always against the end of last month |
| Runway in the hero and as the head of "what if" | **Merged** with the emergency fund: it was the same figure three times |
| Warning about spending more than earned | The biggest gap is then always that; and the row with the points taken off |
| "Why this score" bar with legend | The readings "12 of 25". They add up to the score, so shares, weights and a second scale are not needed |
| Six tiles: value, target, period, bar, why it matters | One line each; the rest in its drawer. "Why it matters" is dropped: the name and sentence of each line now say it |
| "How it's measured & scored", worked examples with invented figures, "Act on this" | In the drawer: "How points are given", the distance to good in the household's own amounts, and a button to the records |
| **Where to focus next** | **Moved to Fix my finances**: the order is its answer. The biggest gap and the order of the list stay |
| What if: pay cut, bill, card rates, with chips | Three rows; all sizes side by side in a drawer. The bills are round amounts that fit the household. The bill larger than all cash is dropped; the largest size is two months of spending |
| Where the money leaks: recurring load, spending creep | Both in `kept`, where they explain something: a line with a link (count, total by year and the largest are on Bills), and "Higher than usual" |
| Score history from saved months | Worked out from the records, so there are no holes and no visit to Home is needed. The saved scores are no longer read: they contain the mistakes of #557 |
| Formula of the score, engine variables, **Health metrics** | **Dropped** here. Studio has the builder, `health_score` and every `health_*` figure. Its text must say that a changed formula does not change this page |
| "Not applicable to you" | "Not counted", each with its reason |
| Privacy note; "Viewing as" ignored without a word | Both are said in "How this is worked out" |

## 7. Addresses and keys
`/health` with `open=score`, `kept`, `reserve`, `payments`, `budgets`, `cards`, `worth`, `pay`, `bill` or `rates`. Opening adds to the history, so Back closes; Escape closes at once. No main action, so `n` does nothing.
Focus: a drawer starts at its title and returns to the link that opened it. The arrow keys walk the list from title to title. A row is read as name, value, target, "12 of 25". The chart takes the arrow keys and reads each month.

## 8. Copy
Keys start with `web.health.`; plural forms are one / other. Amounts in sentences are `design.Whole`, except interest (`AmountText`). `{months}` is `design.Months`, `{percent}` `design.Percent`.

| About | Key and text |
|---|---|
| page | `title` Health<br>`empty.title` See how your money is doing<br>`empty.text` Add your accounts. After a whole month of records you get a score out of 100, with what it is made of.<br>`empty.add` Add account<br>`first` See what to do first<br>`how` How this is worked out<br>`rate` Add rate for {currencies} |
| answer | `answer.excellent` Your money health is {score} out of 100, and that is excellent.<br>`answer.good` … and that is good.<br>`answer.fair` … and that is fair.<br>`answer.weak` Your money health is {score} out of 100. That needs some work.<br>`answer.critical` Your money health is {score} out of 100. That needs attention now.<br>`answer.full` Nothing holds it back.<br>`answer.partial` That leaves out amounts in {currencies}, which have no exchange rate.<br>`answer.wait` Your first score comes after a whole month of records: {day}.<br>`answer.tooLittle` There is too little here for a score. It needs at least two of the lines below. |
| gap | `gap.reserve` The biggest gap: your cash and savings would last {months}.<br>`gap.kept` The biggest gap: you keep {percent} of what comes in.<br>`gap.kept.over` The biggest gap: you spend {amount} a month more than comes in.<br>`gap.kept.none` The biggest gap: nothing has come in lately.<br>`gap.payments` The biggest gap: debt payments take {percent} of what comes in.<br>`gap.budgets` The biggest gap: {over} of your {count} budgets went over.<br>`gap.cards` The biggest gap: you use {percent} of your card limits.<br>`gap.worth.up` The biggest gap: your net worth grew only {percent} in 6 months.<br>`gap.worth.down` The biggest gap: your net worth fell {percent} in 6 months.<br>`gap.worth.same` The biggest gap: your net worth has not grown in 6 months. |
| list | `counts` What counts<br>`points` {points} of {of}<br>`left` Not counted<br>`left.note` Their points are shared among the others.<br>`over` More going out than coming in<br>`over.says` Takes off points on top<br>`over.points` −{points} |
| lines: name, value, target | `reserve` Cash to fall back on · `reserve.is` Would last {months} · `reserve.good` Good from 3 months<br>`kept` Money you keep · `kept.is` {percent} of what comes in · `kept.over` {amount} a month too much spent · `kept.none` Nothing came in · `kept.good` Good from 20%<br>`payments` Debt payments · `payments.is` {percent} of what comes in · `payments.none` You have no debts · `payments.noIncome` Nothing came in to pay them from · `payments.good` Good up to 36%<br>`budgets` Budgets kept · `budgets.is` {kept} of {count} · `budgets.good` Good when all are kept<br>`cards` Card limits in use · `cards.is` {percent} of your limits · `cards.good` Good up to 30%<br>`worth` Net worth over 6 months · `worth.up` Up {percent} · `worth.down` Down {percent} · `worth.same` No change · `worth.good` Good from 5% more |
| not counted | `left.month` No whole month of records yet<br>`left.noBudgets` You have no budgets<br>`left.noCards` You have no cards<br>`left.noLimits` No card has a limit entered<br>`left.below` You owed more than you owned on {day}, so a share says nothing<br>`left.short` No records from six months ago<br>`left.rate` No exchange rate for {currencies}<br>`left.unread` Could not be read<br>`add.budget` Add budget<br>`add.rate` Add rate<br>`add.limit` Add limit |
| over time | `time` Over time<br>`time.better` {count} point better than a month ago. / {count} points better than a month ago.<br>`time.worse` {count} point lower than a month ago. / {count} points lower than a month ago.<br>`time.same` The same as a month ago.<br>`time.none` Next month you can compare.<br>`time.chart` Your score at the end of each month<br>`time.now` Now |
| what if | `if` If something goes wrong<br>`pay` {percent} less income<br>`bill` A bill of {amount}<br>`rates` Card rates up {count} point / Card rates up {count} points<br>`pay.left` You would still have {amount} a month to spare<br>`pay.lasts` Your cash would last {months}<br>`pay.nocash` There is no cash to make up for it<br>`bill.left` {amount} of your cash is left<br>`bill.debt` {amount} of it would become debt<br>`bill.interest` {amount} of it would become debt, with {interest} of interest a month<br>`rates.more` {amount} more interest a month, {year} a year<br>`rates.none` You owe nothing on cards<br>`if.unknown` This cannot be worked out yet<br>`pay.title` Less income<br>`bill.title` A surprise bill<br>`rates.title` Higher card rates<br>`pay.rests` {income} comes in and {spending} goes out in an average month. Your cash is {cash}.<br>`bill.rests` Your cash today: {cash}.<br>`rates.rests` You owe {amount} on cards today. |
| every drawer, distance to good | `part.points` Points<br>`part.of` {points} of {of} points<br>`part.how` How it is worked out<br>`part.rule` How points are given<br>`part.average` The average of {month}. / The average of the last {count} whole months.<br>`part.missing` Amounts in {currencies} are left out: they have no exchange rate.<br>`short.reserve` Good from 3 months: {amount} more than you have.<br>`short.kept` Good from 20%: {amount} more kept a month.<br>`short.payments` Good up to 36%: {amount} less a month.<br>`short.cards` Good up to 30%: {amount} less owed.<br>`short.worth` Good from 5% more: {amount} above what it is.<br>`good` This is good. |
| reserve | `reserve.says` Your cash and savings would last {months} without income.<br>`reserve.cash` Cash and savings<br>`reserve.month` A month costs<br>`reserve.lasts` Lasts<br>`reserve.loans` Loan payments are included.<br>`reserve.rule` A quarter of the points at 1 month, 60% at 3 and all of them from 6. |
| kept | `kept.says` You keep {amount} a month, {percent} of what comes in.<br>`kept.says.over` You spend {amount} a month more than comes in.<br>`kept.says.none` Nothing came in, and {amount} a month went out.<br>`kept.in` Came in<br>`kept.out` Went out<br>`kept.left` Kept<br>`kept.months` Month by month<br>`kept.higher` Higher than usual<br>`kept.habit` {amount} lately, usually {usual}<br>`kept.bills` Bills and subscriptions take {amount} of it a month.<br>`kept.rule` None at 0%, and all of them from 20%, evenly in between. Spending more than comes in takes off 15 more. |
| payments | `payments.says` {amount} a month goes to debts, {percent} of what comes in.<br>`payments.month` Payments a month<br>`payments.income` Comes in a month<br>`payments.share` Share<br>`payments.list` Debts<br>`payments.unknown` No payment entered<br>`payments.rule` All of them up to 15%, half at 36% and none from 43%. |
| budgets | `budgets.says` You kept {kept} of {count} budget. / You kept {kept} of {count} budgets.<br>`budgets.now` Of the time that runs now.<br>`budgets.last` Of last month, because this one has just started.<br>`budgets.list` Went over<br>`budgets.overBy` {amount} over<br>`budgets.rule` The share of budgets kept is the share of the points. |
| cards | `cards.says` You owe {amount} on cards, {percent} of your limits.<br>`cards.owed` Owed<br>`cards.limits` Limits<br>`cards.share` In use<br>`cards.list` Cards<br>`cards.card` {amount} of {limit}<br>`cards.nolimit` No limit entered, so it is not counted<br>`cards.rule` All of them up to 10%, 70% at 30% and none from 80%. |
| worth | `worth.says.up` Your net worth is {amount}, {percent} more than on {day}.<br>`worth.says.down` Your net worth is {amount}, {percent} less than on {day}.<br>`worth.says.same` Your net worth is {amount}, the same as on {day}.<br>`worth.start` On {day}<br>`worth.today` Today<br>`worth.rule` None at 10% less, 40% at 2% more, 80% at 5% and all of them from 10%. |
| how the score works; buttons | `score.says` Six things together make 100 points. What does not apply to you is left out, and the others count for more.<br>`score.bands` What the score means<br>`band.excellent` Excellent<br>`band.good` Good<br>`band.fair` Fair<br>`band.weak` Needs work<br>`band.critical` Needs attention<br>`band.range` {from} to {to}<br>`score.past` Earlier months are worked out again from your records, with today's budgets, limits and payments.<br>`score.private` It is about this household and is worked out on this device. It is not a credit score.<br>`open.accounts` Accounts<br>`open.transactions` Transactions<br>`open.bills` Bills<br>`open.debts` Debts<br>`open.credit` Card habits<br>`open.budgets` Budgets<br>`open.worth` Net worth |

## 9. Missing
**`internal/kernel/health`** (#375), all in one query. The wrong figures of #557 are fixed on the way.

```go
type API interface { Page(ctx context.Context) (Page, error) }
type Page struct {
	Today time.Time; CanEdit, Empty bool
	Score *Score; Ready time.Time     // no score: the day the first whole month is complete, zero when time does not help
	Factors, NotCounted []Factor      // most points lost first; what is not counted has a Reason
	History []Reading; Change int     // at most 11 month ends and today, none before the first whole month; against the one before
	Shocks []Shock; Missing []string  // Missing: every currency left out of a figure here
	Months []MonthFlow                // the whole months the averages are from, 1 to 3
	Kept *Kept; Reserve *Reserve; Payments *Payments; Budgets *Budgets; Cards *Cards; Worth *Worth // evidence; nil when unknown
}
type Score struct { Points int; Band Band; Gap FactorKind; Deducted int } // Gap "" when no points are lost. Page.Bands []BandRange{Band; From, To int}
type Factor struct { Kind FactorKind; Points, Of int; Rating Rating // Good, Short, NoPoints
	Value int                        // hundredths of a percent; tenths of a month for reserve; budgets kept for budgets
	GoodFrom int                     // percent of its points at the target, for the mark on the bar
	Short *money.Money               // what is missing to the target; nil when met or not an amount
	Reason Reason; Day time.Time; Missing []string; AccountID string } // of NotCounted. AccountID: the only card without a limit
type Reading struct { Day time.Time; Points int; Band Band }; type Shock struct { Kind ShockKind; Standard int; Sizes []Outcome } // Standard: index of the size on the page
type Outcome struct { Percent int; Bill money.Money; State OutcomeState // Spare, Lasts, NoCash, Left, Debt, More, NoCards, Unknown
	Amount money.Money; Tenths int64; Interest, Yearly *money.Money }
type MonthFlow struct { From, To time.Time; In, Out, Kept money.Money }; type Kept struct { In, Out, Left money.Money; Higher []Habit; Bills kernel.Total } // Habit{CategoryID, Name; Recent, Usual money.Money; From, To}
type Reserve struct { Cash, Month money.Money; Accounts []Item }    // Item{ID, Name string; Amount money.Money}
type Payments struct { Month, Income money.Money; Debts []Debt }    // Debt{Item; Known bool}
type Budgets struct { Kept, Count int; Last bool; Over []Item; Month time.Time } // Last: last month, because this one has just started
type Cards struct { Owed, Limits money.Money; Cards []Card }        // Card{Item; Limit *money.Money}
type Worth struct { Before, Now money.Money; Day time.Time }
```

- **Points add up**: `Of` to 100, and `Points` less `Deducted` to the score, which is the one of today's rules. Share out the points *lost*, largest remainder first, so that a perfect factor shows all of its points. Weights, scales, bands and the deduction stay as they are, except that without income `kept` counts as 0, and `payments` too when there are debts.
- `Value` is rounded to what is shown (whole percent, one decimal for `worth`), but never across the target: 4.96% is not shown as "5%" and short.
- **Net worth over 6 months** starts on the same day as `/networth?months=6` (Jul 1), not a month earlier as today. Sizes of a bill: round amounts near a quarter, half, one and two months of spending, the second one standard.

**One function for several areas**, in pure packages, because pages must agree:
- **Months covered**, for Health, Net worth (`Reserve`), Fix my finances and Home. To decide: Net worth leaves out loan payments booked as transfers. Without income they still have to be paid, so this design includes them, and Net worth should too. A first month that is not complete must not count.
- The **score with its factors**, for Home: "Your money health is 66 out of 100" and the three lines that cost most, each to `/health?open=<word>`. Fix my finances needs the inputs.
- What bills and subscriptions cost a month, as on Bills; card limits in use, as in `/debt?view=credit`.

**Shared parts** in `internal/webui/design`: `func Months(ctx context.Context, tenths int64) string` ("2.3 months", "1 month", "14 months" from 10 on, "less than a month" below 1), `func Percent(hundredths int) string` ("12%", "3.1%"), `func ShortMonth(day time.Time) string` ("Jan", for charts), and panels beside a list, as on Net worth. **Address table**: nothing new; words after `open` are the page's own.
**Other pages**: Transactions must read `category`, `from`, `to`; Debt `open` and `view=credit`; Budgets `open` with `month`. **Widgets, Werks**: nothing.
