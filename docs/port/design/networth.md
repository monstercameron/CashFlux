# Net worth

Baseline: [pages/networth.md](../pages/networth.md). Issues: #371 (page), #372 (phone). Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind
**Where do we stand, and which way is it going?** A **story**: the answer, the history as one picture, then the reasons in steps from the first figure to the last. On an ordinary day the first sentence is enough. On a bad day the person asks "why did it drop?" and follows the figure down: change → reason → account → its transactions.
People come once or twice a month and only read. Nothing is added here, so there is **no main button** and no "More". Balances are updated on Accounts, debts are planned on Debt, how healthy it all is belongs to Health. This page has what they do not: the change over time and what caused it.
It is always about the whole household, today. The one filter is how far back to look.

## 2. The answer
From `Page.Answer`. One sentence, by `Way` and `Below`, at most three lines at 360 px. The reason is the title of "What changed". What makes the figure doubtful is a quiet note under it: first what is left out, then the old balances.

| State | Sentences |
|---|---|
| Up | Your net worth is **$182,400**, **$9,350 more** than on Jul 1. |
| Down | Your net worth is **$171,900**, **$1,150 less** than on Jul 1. |
| Unchanged | Your net worth is **$182,400**, the same as on Jul 1. |
| More owed than owned | You owe **$12,300 more** than you own. That is **$2,100 better** than on Jul 1. (or "worse") |
| "This month" on the 1st, and the first day of a new household | Your net worth is **$182,400**. There is nothing to compare it with yet. |
| A rate is missing | Your net worth is **$182,400**, **$9,350 more** than on Jul 1. Note: It leaves out amounts in CHF, which have no exchange rate. |
| Nothing has a rate; or every account is left out by choice | Add an exchange rate for CHF to see your net worth. / None of your accounts count toward net worth. |
| No accounts | No answer. The empty view (section 5). |
| Balances are old | Note: 2 balances have not been confirmed for a while, so this may be off. If one of them is a third or more of what is owned (`Page.LargestOld`), it is named instead: Maple Street house is 57% of what you own and was last confirmed Jan 14, 2025, so this may be off. |

Figures are in ink in every state, also when they fall or are below zero: that is not an error, and the words say it.

**Links under the answer** (`Opening.Links`) keep the rest in sight without a warning box:

| Link | When | Leads to |
|---|---|---|
| Counts 9 of 10 accounts / Counts all 9 accounts | always | `?open=counts` |
| Confirm 2 balances | `Page.Old` is not empty, may edit | `/accounts?open=confirm` |
| Add rate for CHF | `Net.Missing` is not empty, may edit | `/settings?view=currencies` |

## 3. Wireframes
360 px. Left the page, in the middle `?open=counts`, right `?open=kept` and, after a press on a name, `?open=<account>`.

```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ CashFlux                    🔔 │ │ What this counts         Close │ │ Cash and assets up       Close │
│ Net worth         [6 months ▾] │ │                                │ │                                │
│                                │ │ 9 of 10 accounts, of the whole │ │ $6,200 more came in than went  │
│ Your net worth is $182,400,    │ │ household.                     │ │ out. This is about the time    │
│ $9,350 more than on Jul 1.     │ │                                │ │ since Jul 1.                   │
│ 2 balances have not been …     │ │ Need confirming                │ │ [Transactions]                 │
│ Counts 9 of 10 · Confirm 2     │ │                Update balances │ │ Rainy Day Savings   +$5,400.00 │
│ ┌ More is left after debts … ┐ │ │ Maple Street house $140,000.00 │ │ Fidelity 401(k)       +$800.00 │
│ │ ░░░ you own ░░░░░░░░░░░░░░ │ │ │   Last confirmed Jan 14, 2025  │ ├────────────────────────────────┤
│ │ ━━━━━━ net worth ━━●━━━━━━ │ │ │   Typed in by hand             │ │ Fidelity 401(k)          Close │
│ │ ────────── 0 ───────────── │ │ │                                │ │                                │
│ │ ▒▒▒ you owe ▒▒▒▒▒▒▒▒▒▒▒▒▒▒ │ │ │ Not counted                    │ │ It holds $52,300, $3,700 more  │
│ └────────────────────────────┘ │ │ Old boat             $4,000.00 │ │ than on Jul 1.                 │
│ ┌ The biggest reason: you … ─┐ │ │   You left it out              │ │ [Transactions]  [Open account] │
│ │ Jul 1          $173,050.00 │ │ │                                │ │ On Jul 1            $48,600.00 │
│ │ Cash and assets +$6,200.00 │ │ │ Maple Street house is 57% of   │ │ Money in and out      +$800.00 │
│ │ New debt        −$1,200.00 │ │ │ what you own, so its value     │ │ New values entered  +$2,900.00 │
│ │ Today          $182,400.00 │ │ │ matters most.                  │ │ Today               $52,300.00 │
│ └────────────────────────────┘ │ │ Amounts in EUR are converted   │ │ Last confirmed           Dec 3 │
│ You own, You owe,              │ │ at the rates you saved.        │ └────────────────────────────────┘
│ Accounts that changed,         │ │ Exchange rates                 │
│ Milestones ▸                   │ └────────────────────────────────┘
└────────────────────────────────┘
```

On a wide window the two pictures keep the full width; below them the two sides stand beside the accounts that changed. The drawer slides in from the right and the page stays in view.

## 4. Parts
`Page(area networth.API) router.PageFunc`. One `design.ReadBy` on the `months` parameter; without it the query first asks `area.Choice`. A second one on `from` and `to` asks `area.Between` for a chosen stretch. Everything reads these two, so the parts cannot disagree. `View.Adjustment` is `web.networth.adjustment` (section 8).

| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame | `design.Page`, `ViewOnly` | `Page.CanEdit` | |
| How far back | `kit.Select` in `Scope`, name "Time shown": This month, 6 months (standard), 1 year, 2 years, 5 years, All, as `networth.Windows` lists them | `Page.Window.Months` | replaces `?months=`, and `area.Choose` without a message |
| Answer, notes, links | `design.Opening` | `Page.Answer`, `Net.Missing`, `Old`, `LeftOut`, `Largest` | section 2 |
| The history, the showpiece | `design.Showpiece` with `design.BandsPicture`. First net worth alone, on an axis that fits it, because on one from what is owed to what is owned a change of a few percent looks flat. "What you own and owe" lays the two bands under the same line: what is owned above zero, what is owed below it. Up to three days say what moved it: "More in than out: $6,200". | `Page.Points`, `Marks` | `?view=sides`. Dragging, two presses or Shift and the arrow keys choose a stretch: `?from=&to=`. Escape or "Show all of it" takes it away |
| What changed | `design.Showpiece` with `design.ReasonsPicture`: steps from the first figure to the last. Its title is the biggest reason (debt paid off and new debt are always named together), or "What changed from Mar 3 to Mar 10" for a stretch. Without a step a panel says why there is none | `Page.Start`, `Steps`, or `Change` of the stretch | a step → `?open=<reason>` |
| Accounts that changed | `widgets.Panel` with `design.Rows` `Plain`, `Signed`, gains in green and the rest in ink, `Detail` "From $48,600 to $52,300"; more than six start as five with "Show 3 more" | `Page.Movers`, or those of the stretch | titles → `?open=<id>` |
| You own, You owe | `widgets.Panel` with a sentence and `charts.ShareBar` in `design.InOneInk`, the ink that side has in the history: `Value` `Part.Percent`, `Text` the amount, kinds named as on Accounts; header link "All accounts" (`/accounts`), "Debts" (`/debt`) | `Own`, `Owe`, `Reserve`, `DebtPercent` | `OnPick` → `?open=<kind>` |
| Milestones | `widgets.Panel` `Collapsible`, closed at first, with the next round figure in its head: "Next: $200,000, about 11 months away"; `design.Rows` `Plain`, newest first, shortened in the same way; then how the pace is worked out | `Page.Milestones`, `Next` | |

**Drawer**, one `design.Drawer` with `design.Record`; its key is `open`. Words first, everything else is an account id.

| `open` | Title and answer | Sections and buttons |
|---|---|---|
| `counts` | What this counts. "9 of 10 accounts, of the whole household." | `Rows` in groups. **Need confirming** (`Page.Old`): "Last confirmed …" in amber, "Typed in by hand", group action "Update balances". **Not counted** (`Page.LeftOut`): the reason, and "Add rate" where it helps. Then the largest holding and the converted currencies, with "Exchange rates" |
| `kept`, `market`, `paid`, `borrowed`, `values`, `rounding` | The reason. A sentence that says what counts there | `Rows`: `Step.Accounts`, each → `?open=<id>`. Button: "Transactions" (`/transactions?from=&to=`) for `kept`, "Investments" for `market`, "Debts" for `paid` and `borrowed` |
| `cash`, `locked`, `invested`, `property`, `other`, `cards`, `loans` | The kind. "$64,600, 26% of what you own." An overdrawn account is owed, so a kind can be on both sides: then a sentence for each | A section "You own" and one "You owe" with `Rows`: `Part.Accounts`, amount, "$3,700 more than on Jul 1", each → `?open=<id>` |
| `<account id>` | The account. "It holds $52,300, $3,700 more than on Jul 1." | `widgets.Descriptions` `Inline`: start, money in and out, new values entered, today (they add up, and what is zero has no line); amount in its own currency if that differs; last confirmed; where the balance comes from. With a stretch chosen, the path is about the stretch and the answer only says what the account holds now. Buttons "Transactions" (`/transactions?account=<id>&from=&to=`) and "Open account" (`/accounts?open=<id>`). One that was on the other side before: "You owe $30. On Jul 1 it held $50." An account that is not counted: what it holds, why it is in no figure, "Add rate" or nothing, and "Open account" |

## 5. States
- **Loading**: head at once, then two lines for the answer, a block for the chart, five lines for the reasons. When the time changes, what is there stays until the new figures are in, and the new answer is announced once.
- **Empty** (`Page.Empty`): `widgets.EmptyState` "See where you stand", "Add account" → `/accounts?open=new`. Head without the time filter.
- **Failed**: `design.Load`, "Try again". A damaged balance makes the whole page fail, as today; the kernel's problem names the account (section 9).
- **Partial**: section 2; the totals of "You own" and "You owe" carry the note of `design.Total`. Spending in a currency without a rate: "Spending in CHF is not part of that." after the months covered.
- **Not enough**: no whole month of spending yet: "You own $246,000." alone. No property: "You owe $8,400." alone. No debts: the panel "You owe" says "You owe nothing." Nothing changed: "Nothing changed since Jul 1." ; on the first day "Nothing changed yet." When the reasons cancel out while accounts moved: "What went up and what went down cancel each other out."
- **View-only**: the line in the head; no "Confirm 2 balances", no "Add rate", no "Update balances". Everything else works, and the time shown is still remembered (`EditOwn`). **Conflict**: none, the page writes nothing but the person's choice of time. **Unknown drawer**, or an account that is gone: `design.Gone`. A step or kind without an amount: its title and "Nothing in the time shown."

## 6. What moved, merged or went away
| Baseline | Now |
|---|---|
| "Your balance sheet as of …", net worth, change with arrow, currencies left out, accounts left out, totals | The answer and its links; the totals are in the panels of the two sides |
| Period: 5 choices, remembered | The same five in one select, remembered and now in the address |
| **Glance and Detail**, index with numbers, Back to top, Back to Glance | **Merged**: one short page, details in the drawer. `Choice.Full` is no longer used |
| The bridge: waterfall, its list for narrow screens, floor of the scale, "?" | The picture of steps, on every width, also for a chosen stretch. Largest step first. "Unexplained" is now "Rounding between currencies", all it can be since #518, and is left out when zero |
| "What it means" with the largest cause and its percentage | The title of the steps. The percentage goes: the amounts are in the list |
| Three ratios with verdicts and colours, "Ratios & health" | Cash and debt are said in "You own" and "You owe"; the share in cash is a part of the bar. Verdicts are Health's |
| Two sides chart, start and end figures, make-up bars, figures by month | The history picture with "Show the numbers"; the panels of the two sides |
| Marks on the chart, pace, milestones: the same thing three times | Up to three marks at the picture, the next figure in the head of one list "Milestones", which also says how the pace is worked out |
| Every account that moved; 02 and 03, every account with share, amount, movement; row details in place | "Accounts that changed"; a kind's drawer; the full list is Accounts. Details are in the drawer: the list keeps its place, which is what #372 asks for. Its facts are the same, but the interest rate is on Accounts |
| What this figure rests on | "What this counts". Age in days: the date says it. The oldest typed value: marked in the list when it is old, and no news when it is not |
| **Confirm all as current** | Accounts, "Update balances", which has "All are still right" with Undo. That also ends the defect that it covered accounts outside the figure |
| **Dropped:** Build a custom metric | Studio has the builder and every `networth_*` figure |
| "The page ignores Viewing as" and does not say so | "of the whole household" in "What this counts". The Home tile links here with the household's figure beside the member's |

## 7. Addresses and keys
`/networth` with `months=1`, `6`, `12`, `24`, `60` or `all` (without it: the one used last, else 6; any other value counts as none), `view=sides`, `from=` and `to=` (two days of the picture; days that are none count as no choice), `open=<word or account id>`. Changing `months` takes a stretch away. Changing `months`, `view` or a stretch replaces the entry in the history; opening adds one, so Back goes from an account to the reason it was opened from, and then to the page. Escape closes the drawer at once.
No main action, so `n` does nothing here.
Focus: a drawer starts at its title, also when it changes from a reason to an account, and returns to the link that opened it. The picture takes the arrow keys and reads each day; with Shift they choose a stretch.

## 8. Copy
All of it is in `internal/webui/pages/networth/copy.go`, which is the one place to change it. `{day}` is `design.Day`, amounts in sentences are `design.Whole`. `web.networth.adjustment` is not shown: it recognizes corrections booked by the old app, so it keeps the old wording in every language.

## 9. Missing
Nothing.
