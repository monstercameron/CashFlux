# Net worth

Baseline: [pages/networth.md](../pages/networth.md). Issues: #371 (page), #372 (phone). Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind
**Where do we stand, and which way is it going?** A **story**: the answer, one trend, then the reasons as a ranked list. On an ordinary day the first sentence is enough. On a bad day the person asks "why did it drop?" and follows the figure down: change → reason → account → its transactions.
People come once or twice a month and only read. Nothing is added here, so there is **no main button** and no "More". Balances are updated on Accounts, debts are planned on Debt, how healthy it all is belongs to Health. This page has what they do not: the change over time and what caused it.
It is always about the whole household, today. The one filter is how far back to look.

## 2. The answer
From `Page.Answer` (new, section 9). Two sentences at most: the first by `Way` and `Below`, the second by `Reason`, or what is left out.

| State | Sentences |
|---|---|
| Up | Your net worth is **$182,400**, **$9,350 more** than on Jul 1. The biggest reason: you kept $6,200 of what came in. |
| Down | Your net worth is **$171,900**, **$1,150 less** than on Jul 1. The biggest reason: your investments lost $4,300. |
| Unchanged | Your net worth is **$182,400**, the same as on Jul 1. |
| More owed than owned | You owe **$12,300 more** than you own. That is **$2,100 better** than on Jul 1. The biggest reason: you paid off $1,900 of debt. (or "worse") |
| "This month" on the 1st, and the first day of a new household | Your net worth is **$182,400**. There is nothing to compare it with yet. |
| A rate is missing | Your net worth is **$182,400**, **$9,350 more** than on Jul 1. That leaves out amounts in CHF, which have no exchange rate. |
| Nothing has a rate; or every account is left out by choice | Add an exchange rate for CHF to see your net worth. / None of your accounts count toward net worth. |
| No accounts | No answer. The empty view (section 5). |

Figures are in ink in every state, also when they fall or are below zero: that is not an error, and the words say it. The missing currency takes the place of the reason, because a partial total must not look complete; the reasons are still in "What changed".

**Links under the answer** (`Opening.Links`) keep the rest in sight without a warning box:

| Link | When | Leads to |
|---|---|---|
| Counts 9 of 10 accounts / Counts all 9 accounts | always | `?open=counts` |
| 2 balances need a check | `Page.Old` is not empty | `/accounts?open=confirm`; `?open=counts` for a view-only member |
| Add rate for CHF | `Net.Missing` is not empty, may edit | `/settings?view=currencies` |

**Attention**, amber, in one case only: the balance that is a third or more of everything owned is old (`Page.LargestOld`). Then the answer itself is in doubt: "Maple Street house is 57% of what you own and was last checked Jan 14, 2025." **Update balance** → `/accounts?confirm=<id>`. Not for view-only members, who cannot settle it.

## 3. Wireframes
360 px. Left the page, in the middle `?open=counts`, right `?open=kept` and, after a press on a name, `?open=<account>`.

```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ CashFlux                    🔔 │ │ What this counts         Close │ │ Money you kept           Close │
│ Net worth         [6 months ▾] │ │                                │ │                                │
│                                │ │ 9 of 10 accounts, of the whole │ │ $6,200 more came in than went  │
│ Your net worth is $182,400,    │ │ household.                     │ │ out since Jul 1.               │
│ $9,350 more than on Jul 1.     │ │                                │ │ [Transactions]                 │
│ The biggest reason: you kept   │ │ Need a check   Update balances │ │ Rainy Day Savings   +$5,400.00 │
│ $6,200 of what came in.        │ │ Maple Street house $140,000.00 │ │ Fidelity 401(k)       +$800.00 │
│ Counts 9 of 10 accounts        │ │   Last checked Jan 14, 2025    │ ├────────────────────────────────┤
│ 2 balances need a check        │ │   Typed in by hand             │ │ Fidelity 401(k)          Close │
│ ┌ Net worth over 6 months ───┐ │ │ Brokerage           $12,300.00 │ │                                │
│ │ (Net worth | Own and owe)  │ │ │   Last checked Oct 2           │ │ It holds $52,300, $3,700 more  │
│ │ $185k               ___.── │ │ │                                │ │ than on Jul 1.                 │
│ │ $175k ──‾‾‾‾‾‾──‾‾‾        │ │ │ Not counted                    │ │ [Transactions]  [Open account] │
│ │ At this pace, $200,000 is  │ │ │ Old boat             $4,000.00 │ │ On Jul 1            $48,600.00 │
│ │ about 11 months away.      │ │ │   You left it out              │ │ Money in and out      +$800.00 │
│ └────────────────────────────┘ │ │                                │ │ New values entered  +$2,900.00 │
│ ┌ What changed ──────────────┐ │ │ Maple Street house is 57% of   │ │ Today               $52,300.00 │
│ │ From $173,050 to $182,400  │ │ │ what you own, so its value     │ │ Last checked             Dec 3 │
│ │ (By reason | By account)   │ │ │ matters most.                  │ │ Balance from   A value you     │
│ │ Money you kept  +$6,200.00 │ │ │ Amounts in EUR are converted   │ │                entered         │
│ │ Investments     +$2,900.00 │ │ │ at the rates you saved.        │ └────────────────────────────────┘
│ │ gained                     │ │ │ Exchange rates                 │
│ │ (three more)               │ │ └────────────────────────────────┘
│ └────────────────────────────┘ │
│ You own, You owe, Milestones ▸ │
│ Home Transactions Add Budgets  │
└────────────────────────────────┘
```

From 64 rem, the widest step of `widgets.Stack`: the chart keeps the full width; the reasons stand beside the two sides. The drawer slides in from the right and the list stays in view.

```
│ Net worth                                                                      [6 months ▾] │
│ Your net worth is $182,400, $9,350 more than on Jul 1.                                      │
│ The biggest reason: you kept $6,200 of what came in.                                        │
│ Counts 9 of 10 accounts     2 balances need a check                                         │
│ ┌ Net worth over 6 months ──────────────────────────────────── (Net worth | Own and owe) ┐  │
│ │ (one line, as wide as the page)                                                        │  │
│ │ At this pace, $200,000 is about 11 months away.                              Show data │  │
│ └────────────────────────────────────────────────────────────────────────────────────────┘  │
│ ┌ What changed ─────── (By reason | By account) ┐ ┌ You own ─────────────── All accounts ┐  │
│ │ From $173,050 to $182,400.                    │ │ You own $246,000. …                  │  │
│ │ Money you kept                     +$6,200.00 │ │ ▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▒▒▒▒▒▒▒▒░░░░        │  │
│ │ Investments gained                 +$2,900.00 │ └──────────────────────────────────────┘  │
│ │ Debt paid off                      +$2,150.00 │ ┌ You owe ─────────────────── Debts ───┐  │
│ │ New debt                           −$1,200.00 │ │ You owe $63,600, 25% of what you own.│  │
│ │ New values entered                   −$700.00 │ │ ▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓▓░        │  │
│ └───────────────────────────────────────────────┘ └──────────────────────────────────────┘  │
│ ▸ Milestones                                                                                │
```

## 4. Parts
`Page(area networth.API) router.PageFunc`. One `design.ReadBy` on the `months` parameter; without it the query first asks `area.Choice`. All parts and drawers read this one `networth.Page`, so they cannot disagree. `View.Adjustment` is `adjustment` from section 8.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame | `design.Page`, `ViewOnly` | `Page.CanEdit` | |
| How far back | `kit.Select` in `Scope`, name "Time shown": This month, 6 months (standard), 1 year, 2 years, 5 years, All, as `networth.Windows` lists them | `Page.Window.Months` | replaces `?months=`, and `area.Choose` without a message |
| Answer, links, attention | `design.Opening` | `Page.Answer`, `Net.Missing`, `Old`, `LeftOut`, `Largest` | section 2 |
| Chart | `widgets.Panel` (`HeadingLevel: 2`) with `design.Trend`, `Past` only: the same part as on Home. `kit.Segmented`: **Net worth**, one line; **Own and owe**, two lines, the gap between them is net worth. Below, one muted line with the pace, only when `Next` is there | `Page.Points`, `Page.Next` | `?view=sides`; "Show data" gives the figures by month |
| What changed | `widgets.Panel`; the sentence "From … to …."; `kit.Segmented`; `design.Rows` `Plain`, `Signed`, gains in green and the rest in ink. **By reason**: at most six rows. **By account**: `Detail` "From $48,600 to $52,300"; more than six accounts start as five with "Show 3 more", and the same button then says "Show fewer", so the focus stays on it | `Page.Steps`, `Page.Movers` | `?by=account`; titles are links to `?open=` |
| You own, You owe | `widgets.Panel` with a sentence and `charts.ShareBar`: `Value` `Part.Percent`, `Text` the amount, kinds named as on Accounts; header link "All accounts" (`/accounts`), "Debts" (`/debt`) | `Own`, `Owe`, `Health.RunwayTenths`, `.RunwayOK`, `.DebtToAsset` | `OnPick` → `?open=<kind>` |
| Milestones | `widgets.Panel` `Collapsible`, closed at first; `design.Rows` `Plain`, newest first, shortened in the same way; then how the pace is worked out | `Page.Milestones`, `Next` | |

**Drawer**, one `design.Drawer` with `design.Record`; its key is `open`. Words first, everything else is an account id.

| `open` | Title and answer | Sections and buttons |
|---|---|---|
| `counts` | What this counts. "9 of 10 accounts, of the whole household." | `Rows` in groups. **Need a check** (`Page.Old`): "Last checked …" in amber, "Typed in by hand", group action "Update balances". **Not counted** (`Page.LeftOut`): the reason, and "Add rate" where it helps. Then the largest holding and the converted currencies, with "Exchange rates" |
| `kept`, `market`, `paid`, `borrowed`, `values`, `rounding` | The reason. A sentence that says what counts there | `Rows`: `Step.Accounts`, each → `?open=<id>`. Button: "Transactions" (`/transactions?from=&to=`) for `kept`, "Investments" for `market`, "Debts" for `paid` and `borrowed` |
| `cash`, `locked`, `invested`, `property`, `other`, `cards`, `loans` | The kind. "$64,600, 26% of what you own." An overdrawn account is owed, so a kind can be on both sides: then a sentence for each | A section "You own" and one "You owe" with `Rows`: `Part.Accounts`, amount, "$3,700 more than on Jul 1", each → `?open=<id>` |
| `<account id>` | The account. "It holds $52,300, $3,700 more than on Jul 1." | `widgets.Descriptions` `Inline`: start, money in and out, new values entered, today (they add up); amount in its own currency if that differs; last checked; where the balance comes from. Buttons "Transactions" (`/transactions?account=<id>&from=&to=`) and "Open account" (`/accounts?open=<id>`). One that was on the other side before: "You owe $30. On Jul 1 it held $50." An account that is not counted: what it holds, why it is in no figure, "Add rate" or nothing, and "Open account" |

## 5. States
- **Loading**: head at once, then two lines for the answer, a block for the chart, five lines for the reasons. When the time changes, what is there stays until the new figures are in, and the new answer is announced once.
- **Empty** (`Page.Empty`): `widgets.EmptyState` "See where you stand", "Add account" → `/accounts?open=new`. Head without the time filter.
- **Failed**: `design.Load`, "Try again". A damaged balance makes the whole page fail, as today; the kernel's problem names the account (section 9).
- **Partial**: section 2; the totals of "You own" and "You owe" carry the note of `design.Total`. Spending in a currency without a rate: "Spending in CHF is not part of that." after the months covered.
- **Not enough**: no whole month of spending yet: "You own $246,000." alone. No property: "You owe $8,400." alone. No debts: the panel "You owe" says "You owe nothing." Nothing changed: "Nothing changed since Jul 1." and no switch; on the first day "Nothing changed yet." When the reasons cancel out while accounts moved: "What went up and what went down cancel each other out."
- **View-only**: the line in the head; no attention, no "Add rate", no "Update balances". Everything else works, and the time shown is still remembered (`EditOwn`). **Conflict**: none, the page writes nothing but the person's choice of time. **Unknown drawer**, or an account that is gone: `design.Gone`. A step or kind without an amount: its title and "Nothing in the time shown."

## 6. What moved, merged or went away
| Baseline | Now |
|---|---|
| "Your balance sheet as of …", net worth, change with arrow, currencies left out, accounts left out, totals | The answer and its links; the totals are in the panels of the two sides |
| Period: 5 choices, remembered | The same five in one select, remembered and now in the address |
| **Glance and Detail**, index with numbers, Back to top, Back to Glance | **Merged**: one short page, details in the drawer. `Choice.Full` is no longer used |
| The bridge: waterfall, its list for narrow screens, floor of the scale, "?" | **Merged** into the list "What changed", on every width. It adds up line by line and needs no explaining. Largest step first. "Unexplained" is now "Rounding between currencies", all it can be since #518, and is left out when zero |
| "What it means" with the largest cause and its percentage | The second sentence of the answer. The percentage goes: the amounts are in the list |
| Three ratios with verdicts and colours, "Ratios & health" | Cash and debt are said in "You own" and "You owe"; the share in cash is a part of the bar. Verdicts are Health's |
| Two sides chart, start and end figures, make-up bars, figures by month | "Own and owe" on the chart with "Show data"; the panels of the two sides |
| Marks on the chart, pace, milestones: the same thing three times | One line under the chart, one list "Milestones", which also says how the pace is worked out |
| Every account that moved; 02 and 03, every account with share, amount, movement; row details in place | "By account"; a kind's drawer; the full list is Accounts. Details are in the drawer: the list keeps its place, which is what #372 asks for. Its facts are the same, but the interest rate is on Accounts |
| What this figure rests on | "What this counts". Age in days: the date says it. The oldest typed value: marked in the list when it is old, and no news when it is not |
| **Confirm all as current** | Accounts, "Update balances", which has "All are still right" with Undo. That also ends the defect that it covered accounts outside the figure |
| **Dropped:** Build a custom metric | Studio has the builder and every `networth_*` figure |
| "The page ignores Viewing as" and does not say so | "of the whole household" in "What this counts". The Home tile links here with the household's figure beside the member's |

## 7. Addresses and keys
`/networth` with `months=1`, `6`, `12`, `24`, `60` or `all` (without it: the one used last, else 6; any other value counts as none), `view=sides`, `by=account`, `open=<word or account id>`. Changing `months`, `view` or `by` replaces the entry in the history; opening adds one, so Back goes from an account to the reason it was opened from, and then to the page. Escape closes the drawer at once.
No main action, so `n` does nothing here.
Focus: a drawer starts at its title, also when it changes from a reason to an account, and returns to the link that opened it. The chart takes the arrow keys and reads each point.

## 8. Copy
Keys start with `web.networth.`; plural forms are written one / other. `{day}` is `design.Day`, amounts in sentences are `design.Whole`.

| About | Key and text |
|---|---|
| page | `title` Net worth<br>`months` Time shown<br>`months.1` This month<br>`months.6` 6 months<br>`months.12` 1 year<br>`months.24` 2 years<br>`months.60` 5 years<br>`months.all` All<br>`empty.title` See where you stand<br>`empty.text` Add what you own and what you owe. CashFlux adds it up and shows which way it is going.<br>`empty.add` Add account |
| answer, the first three as on Home | `answer.up` Your net worth is {amount}, {change} more than on {day}.<br>`answer.down` Your net worth is {amount}, {change} less than on {day}.<br>`answer.same` Your net worth is {amount}, the same as on {day}.<br>`answer.started` Your net worth is {amount}. There is nothing to compare it with yet.<br>`answer.better` You owe {amount} more than you own. That is {change} better than on {day}.<br>`answer.worse` You owe {amount} more than you own. That is {change} worse than on {day}.<br>`answer.belowSame` You owe {amount} more than you own, the same as on {day}.<br>`answer.belowStarted` You owe {amount} more than you own. There is nothing to compare that with yet.<br>`answer.partial` That leaves out amounts in {currencies}, which have no exchange rate.<br>`answer.noRate` Add an exchange rate for {currencies} to see your net worth.<br>`answer.none` None of your accounts count toward net worth. |
| reason, by step and direction | `reason.kept.up` The biggest reason: you kept {amount} of what came in.<br>`reason.kept.down` The biggest reason: you spent {amount} more than came in.<br>`reason.market.up` The biggest reason: your investments gained {amount}.<br>`reason.market.down` The biggest reason: your investments lost {amount}.<br>`reason.paid.up` The biggest reason: you paid off {amount} of debt.<br>`reason.borrowed.down` The biggest reason: you took on {amount} of new debt.<br>`reason.values.up` The biggest reason: new values you entered added {amount}.<br>`reason.values.down` The biggest reason: new values you entered took off {amount}. |
| links, attention | `counts.all` Counts your one account / Counts all {count} accounts<br>`counts.some` Counts {counted} of {count} account / Counts {counted} of {count} accounts<br>`check` {count} balance needs a check / {count} balances need a check<br>`rate` Add rate for {currencies}<br>`old` {account} is {percent}% of what you own and was last checked {day}.<br>`old.never` {account} is {percent}% of what you own, and its balance was never checked.<br>`old.update` Update balance |
| chart | `chart` Net worth since {day}, because a young household has less than the time asked for<br>`chart.month` Net worth this month<br>`chart.sides` What you own and owe since {day}<br>`chart.sides.month` What you own and owe this month<br>`view` What the chart shows<br>`view.net` Net worth<br>`view.sides` Own and owe<br>`next` At this pace, {amount} is about {count} month away. / At this pace, {amount} is about {count} months away. |
| what changed | `changed` What changed<br>`changed.range` From {before} to {now}.<br>`changed.moved` From {before} to {now}<br>`changed.evenedOut` What went up and what went down cancel each other out.<br>`changed.started` Nothing changed yet.<br>`changed.none` Nothing changed since {day}.<br>`by` Sort the change<br>`by.reason` By reason<br>`by.account` By account<br>`showMore` Show {count} more<br>`showFewer` Show fewer |
| steps, and their sentence in the drawer | `step.kept` Money you kept<br>`step.kept.down` Spent more than came in<br>`step.market` Investments gained<br>`step.market.down` Investments lost<br>`step.paid` Debt paid off<br>`step.borrowed` New debt<br>`step.values` New values entered<br>`step.rounding` Rounding between currencies<br>`step.kept.says` {amount} more came in than went out since {day}.<br>`step.kept.down.says` {amount} more went out than came in since {day}.<br>`step.market.says` Your investments gained {amount} since {day}, not counting what you paid in or took out.<br>`step.market.down.says` Your investments lost {amount} since {day}, not counting what you paid in or took out.<br>`step.paid.says` Payments and refunds made your debts {amount} smaller since {day}.<br>`step.borrowed.says` New charges, loans and interest made your debts {amount} larger since {day}.<br>`step.values.says` New values for property, vehicles and other accounts, and corrected balances, since {day}.<br>`step.rounding.says` Cents that are lost or won when amounts in other currencies are converted.<br>`step.none` Nothing in the time shown. |
| two sides | `own` You own<br>`owe` You owe<br>`own.says` You own {amount}.<br>`own.months` Your cash and savings would cover about {months} months of usual spending. (in tenths, "9.8", as the kernel gives them)<br>`own.month` Your cash and savings would cover about a month of usual spending.<br>`own.short` Your cash and savings would cover less than a month of usual spending.<br>`own.missing` Spending in {currencies} is not part of that.<br>`owe.says` You owe {amount}.<br>`owe.share` You owe {amount}, {percent}% of what you own.<br>`owe.none` You owe nothing.<br>`side.partial` That leaves out amounts in {currencies}.<br>`accounts` All accounts<br>`debts` Debts<br>`investments` Investments<br>`transactions` Transactions |
| kinds, named as on Accounts | `kind.cash` Cash and savings<br>`kind.locked` Locked savings<br>`kind.invested` Investments<br>`kind.property` Property and vehicles<br>`kind.other` Other<br>`kind.cards` Cards<br>`kind.loans` Loans<br>`kind.own` {amount}, {percent}% of what you own.<br>`kind.owe` {amount}, {percent}% of what you owe.<br>`kind.none` Nothing here right now.<br>`move.up` {amount} more than on {day}<br>`move.down` {amount} less than on {day}<br>`move.crossed` Changed by {amount} since {day} |
| one account | `account` Account<br>`accountList` Accounts<br>`account.now` It holds {amount}.<br>`account.crossed` It holds {amount}. On {day} you owed {before} on it.<br>`account.owes.now` You owe {amount}.<br>`account.owes.crossed` You owe {amount}. On {day} it held {before}.<br>`account.byChoice` You left it out, so it is in no figure on this page.<br>`account.noRate` It is in no figure on this page, because {currency} has no exchange rate.<br>`account.path` How it got there<br>`account.about` About this balance<br>`account.up` It holds {amount}, {change} more than on {day}.<br>`account.down` It holds {amount}, {change} less than on {day}.<br>`account.same` It holds {amount}, the same as on {day}.<br>`account.owes.up` You owe {amount}, {change} more than on {day}.<br>`account.owes.down` You owe {amount}, {change} less than on {day}.<br>`account.owes.same` You owe {amount}, the same as on {day}.<br>`account.start` On {day}<br>`account.flow` Money in and out<br>`account.values` New values entered<br>`account.today` Today<br>`account.held` In {currency}<br>`account.checked` Last checked<br>`account.never` Never<br>`account.source` Balance from<br>`account.counted` Its transactions<br>`account.typed` A value you entered<br>`account.open` Open account |
| what this counts | `counts.title` What this counts<br>`counts.says` Your one account. / {count} accounts, of the whole household.<br>`counts.saysSome` {counted} of {count} accounts, of the whole household.<br>`counts.check` Need a check<br>`counts.checked` Last checked {day}<br>`counts.never` Never checked<br>`counts.typed` Typed in by hand<br>`counts.update` Update balances<br>`counts.left` Not counted<br>`counts.byChoice` You left it out<br>`counts.noRate` No exchange rate for {currency}<br>`counts.rate` Add rate<br>`counts.weighs` Weighs the most<br>`counts.other` Other currencies<br>`counts.largest` {account} is {percent}% of what you own, so its value matters most.<br>`counts.converted` Amounts in {currencies} are converted at the rates you saved.<br>`counts.rates` Exchange rates |
| milestones | `mile` Milestones<br>`mile.passed` Passed {amount}<br>`mile.after` {month}, {count} month after {before} / {month}, {count} months after {before}<br>`mile.above` More owned than owed<br>`mile.below` More owed than owned<br>`mile.back` Fell below {amount}<br>`mile.high` Highest so far, {amount}<br>`mile.fall` Fell from {before} to {amount}<br>`mile.none` No round figure passed yet.<br>`mile.pace` The pace is the average change of the last month, {amount}, whatever caused it. / The pace is the average change of the last {count} months, {amount} a month, whatever caused it.<br>`mile.stalled` Net worth has not been growing lately, so there is no next figure to name. |
| not shown | `adjustment` Balance adjustment. It recognizes corrections booked by the old app, so it keeps the old wording in every language (`accounts.balanceAdjustment`) |

## 9. Missing
**Shared parts:** all in [KIT.md](../KIT.md): `Trend` with `Other` for the second line, `Rows` with `Groups` and `Plain`, `Record`, `Opening.Links`, `Whole`. The second line should not be drawn in `--fw-chart-2`, which is the violet of things one can press.

**`internal/kernel/networth`**, most important first:

```go
type Answer struct { // Page.Answer
	Way    Way  // Up, Down, Same, Started (the window opens today), NoRates, NoneCounted
	Below  bool // more is owed than owned
	Amount, Change money.Money // never negative
	Reason *Reason // Kind and Amount (never negative) of the largest step in the direction of Way; nil without one
}
type Step struct { Kind StepKind; Amount money.Money; Accounts []StepAccount } // kept, market, paid, borrowed, values, rounding
// StepAccount{AccountID, Name string; Amount money.Money}. Page.Steps []Step, largest first, without those of zero. Page.Start money.Money, which Steps lead from to Net.
type Point struct { Day time.Time; Net, Own, Owe money.Money } // Page.Points; daily for This month, which has two points today
// Page.Old []Account, longest unchecked first; Page.LeftOut []Account with Reason (ByChoice, NoRate). Account gains Checked time.Time.
// Page.Largest *Account (a third or more of what is owned, with other things beside it) and LargestOld bool. Part.Accounts []Account. Page.CanEdit bool.
type Milestone struct { Kind MilestoneKind; Day time.Time; Amount, From money.Money; Months int } // Page.Milestones, newest first
type Next struct { Amount, PerMonth money.Money; Months, Average int } // Page.Next, nil when there is none; Page.Stalled bool
```

- The types and constants of `attribution` and `balancesheet` must not reach the page, which may not import them. Minor units as `int64` neither. `Choice.Full` goes with the old screen; until then the page passes on what it read.
- **Milestones and pace over the whole history**, whatever time is shown. Today "first above zero" and the pace change with the period.
- **`Movers` holds accounts that are left out by choice**, so "By account" would not add up to the change. They belong in `LeftOut` only.
- **One set of kinds** with Accounts: `cards`, and `loans` with the mortgage in it. Today this area has seven parts and Accounts plans six. **You own and you owe** follow "One meaning on every page" in KIT.md. `balancesheet.SideOf` already counts an overpaid card as owned, but it still keeps an overdrawn account among what is owned, where KIT.md calls it owed.
- A history before the first record repeats the opening balances as a flat line. `Points` and `Window.From` should not start before the first transaction or account. A balance that cannot be worked out gives an `InvalidError` whose problem names the account.

**Other pages:** Home's tile needs `answer.better` and `answer.worse` too, and "This month" on the 1st; it offers 5 years, which this page does not have: "2 years" would match. Accounts must read `?open=confirm` and `?confirm=<id>` (designed), Transactions `account`, `from` and `to`.

**Widgets:** filed [#208](https://github.com/monstercameron/GoWebFrameWidgets/issues/208) naming a line at its end instead of in a legend (until then a legend above the chart), and [#209](https://github.com/monstercameron/GoWebFrameWidgets/issues/209) dates in charts without "12:00 AM". Open already: #202, the title of a row as a link. Werks: nothing.
