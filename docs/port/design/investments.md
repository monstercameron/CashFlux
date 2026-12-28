# Investments

Baseline: [pages/investments.md](../pages/investments.md). Issues: #365 (page), #366 (phone). Shared parts: [KIT.md](../KIT.md). Kernel area `internal/kernel/investments`. **Section 10 describes the page as it is now and wins over the sections before it.**

## 1. Question and kind
**How are our investments doing, and is that still true?** A **story**: the answer, one chart, then what is held as a ranked list. On an ordinary day the two sentences are enough. On a bad day a person looks for what fell, and whether they lost money or only stopped paying in.
The app fetches no prices, so the weekly job is typing them: **Update prices** is the main button, as "Update balances" is on Accounts. A few times a year people buy, sell, get a dividend or import a file from their broker; that starts at a holding or in "More". Once a year they look at the mix and the fees.

**One figure for "what are they worth": the balances of the investment accounts**, the same as "Investments" on Accounts and Net worth. Prices explain that figure, they do not compete with it. What the holdings do not explain is "Cash and other".
**What changes a balance:** a new balance, a dividend, money paid in or taken out. A purchase or a sale does not: it turns cash in the account into shares, or back. Every form says so where it matters.

## 2. The answer
From `Page.Opening`. The first sentence by `Way`, the second about the gain. All figures are in ink, also losses: the words say it, as on Net worth.

| State | Sentences |
|---|---|
| Up | Your investments are worth **$29,300**. What you hold has gained **$6,471** since you bought it. |
| Down; neither | Your investments are worth **$21,900**. What you hold has lost **$1,240** since you bought it. / What you hold is worth what you paid. |
| Some costs or prices missing | … has gained **$6,471** since you bought it, not counting 2 holdings whose cost or price is missing. |
| No cost known at all | Your investments are worth **$29,300**. Enter what you paid to see what you gained. |
| No holdings | Your investments are worth **$29,300**. In the last 12 months they earned **$2,600**. (or "lost"; left out when unknown) |
| One account, group or person shown | Brokerage is worth **$11,500**. … / {name}'s investments are worth … |
| A rate is missing | Your investments are worth **$29,300**. That leaves out amounts in CHF, which have no exchange rate. |
| No rate at all; all left out by choice | Add an exchange rate for CHF to see what your investments are worth. / None of these accounts count in your totals. |
| No investment account | No answer. The empty view (section 5). |

**Links under the answer:** "3 of 6 prices are more than a month old" → `?open=prices`; "1 balance needs confirming" → `/accounts?open=confirm`; "Add rate for CHF" → `/settings?view=currencies`. Not for view-only members, except the first as plain text in the list.
**Attention**, amber, only when two figures contradict each other: "Brokerage says $10,900, but its holdings are worth $11,132." **Update balance** → `/accounts?confirm=<id>`. One line per account, never one sum: accounts must not hide each other. At most three, largest gap first.

## 3. Wireframes
360 px: the page, one holding, `?open=prices` with the keypad over the lower half.

```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ Investments             More ▾ │ │ Vanguard Total Market    Close │ │ Update prices            Close │
│ Show [Everything ▾]            │ │                                │ │                                │
│ [ Update prices ]              │ │ It is worth $5,753, $1,333     │ │ Prices of [ Dec 22, 2026    ]  │
│                                │ │ more than you paid.            │ │                                │
│ Your investments are worth     │ │ [Update price]                 │ │ VTI                            │
│ $29,300. What you hold has     │ │ [Buy]  [Sell]           More ▾ │ │ Vanguard Total Market          │
│ gained $6,471 since you bought │ │                                │ │ $293.50 on Nov 2               │
│ it.                            │ │ Shares                    19.6 │ │ ┌──────────────┐               │
│ 3 of 6 prices are more than a  │ │ Price       $293.50 on Nov 2   │ │ │              │ [Still right] │
│ month old                      │ │ You paid             $4,420.00 │ │ └──────────────┘               │
│ ┌ How they did ──────────────┐ │ │ Account              Brokerage │ │ TSLA                           │
│ │ [12 months ▾]              │ │ │ Kind                    Stocks │ │ Tesla                          │
│ │ (Your money | S&P 500)     │ │ │ Yearly fee               0.03% │ │ $251.50 on Nov 2               │
│ │ $30k               ___.──  │ │ │                                │ │ ┌──────────────┐               │
│ │ $20k ──‾‾‾‾‾- - - - - -    │ │ │ Bought                     Add │ │ │ 263.10       │ [Save]        │
│ │ You paid in $6,000, and    │ │ │ 12 shares            $2,610.00 │ │ └──────────────┘               │
│ │ they earned $2,600.        │ │ │   Mar 4, 2024                  │ │ 1 more                         │
│ │ How this adds up         ▸ │ │ │ 7.6 without a date   $1,810.00 │ │                                │
│ └────────────────────────────┘ │ │                                │ │ › Newer than a month (3)       │
│ What you hold       $29,300.00 │ │ Paid out                       │ │                                │
│ (By account | By gain)         │ │ $74 in the last 12 months.     │ │ All are still right     [Done] │
│ ▾ Fidelity 401(k)   $17,800.00 │ │ Oct 1                   $19.20 │ └────────────────────────────────┘
│ Target 2050 fund    $16,999.12 │ │ Sold                           │
│   412.6 shares                 │ │ Nothing sold yet.              │
│   $41.20 on Dec 18             │ └────────────────────────────────┘
│   Up $3,899.12, 30%            │
│ (then Brokerage, mix, costs)   │
└────────────────────────────────┘
```

From 56.25 rem the chart keeps the full width; the holdings stand beside the mix, the fees and the sales. The drawer slides in from the right.

```
│ Investments                                     Show [Everything ▾]   More ▾  [Update prices] │
│ Your investments are worth $29,300. What you hold has gained $6,471 since you bought it.      │
│ 3 of 6 prices are more than a month old                                                       │
│ ┌ How they did ─────────────────────────────── (Your money | S&P 500)  [12 months ▾] ┐        │
│ │ (two lines: worth, and without gains or losses)                                    │        │
│ │ You paid in $6,000, and they earned $2,600.              Show data How this adds up│        │
│ └────────────────────────────────────────────────────────────────────────────────────┘        │
│ ┌ What you hold ── $29,300.00 ── (By account | By gain) ┐ ┌ What it is invested in ─────────┐ │
│ │ ▾ Fidelity 401(k)                          $17,800.00 │ │ ▓▓▓▓▓▓▓▓▓▓▓▓▓▓▒▒▒▒▒▒▒▒▒░        │ │
│ │ Target 2050 fund                           $16,999.12 │ │ Mixed funds   58%    $16,999.12 │ │
│ │ 412.6 shares   $41.20 on Dec 18   Up $3,899.12, 30%   │ │ Stocks        38%    $11,131.90 │ │
│ │ Cash and other                                $800.88 │ │ Cash and other 4%     $1,168.98 │ │
│ │ ▾ Brokerage                                $11,500.00 │ └─────────────────────────────────┘ │
│ │ VTI, NVDA, TSLA, PLTR, GME, Cash and other            │ ▸ What it costs   About $22 a year  │
│ └───────────────────────────────────────────────────────┘ ▸ Sold                              │
```

## 4. Parts
`Page(area investments.API) router.PageFunc`. One `design.ReadBy` on `account`, `group`, `member`, `months`; every part reads that one `investments.Page`, so they cannot disagree. Drawers read their own query.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame | `design.Page`; `Main` "Update prices", or "Add holding" while there is none; `MainWhen` `CanEdit` | `Page.CanEdit`, `Holdings` | `?open=prices`, `?open=new` |
| More | `MoreFn`: Add holding, Import holdings, Compare with an index, Targets | `Page.CanEdit` | `?open=new`, `import`, `index`, `targets` |
| Show | `kit.Select` in `Scope`, `Option.Group`: Everything; People (two members or more); My groups (when Accounts has some); Accounts. Hidden with one choice only | `Page.Scopes` | replaces `member`, `group`, `account` |
| Answer | `design.Opening` | `Page.Opening`, `Concerns` | section 2 |
| How they did | `widgets.Panel` (`HeadingLevel: 2`) with `design.Trend`: `Past` what it was worth, `Other` what they were worth at the start plus the money paid in since, less what was taken out, so the gap is what they earned. `kit.Select` for the months (1, 6, 12 standard, 24, 60, all). `kit.Segmented` "Your money" and the name of the index, only when there is one; with it `Other` is the same payments put into the index on the same days | `Page.Points`, `Result`, `Index` | `?months=`, `?view=compare` |
| How this adds up | `kit.Disclosure` `Quiet` in that panel: `widgets.Descriptions` `Inline`: At the start, Paid in, Taken out, Dividends and interest, Price changes, Fees taken, Now. It adds up to the cent. Then up to three sentences on the yearly return | `Page.Result` | |
| What you hold | `design.Rows`, `Groups` one per account, `Group.Total` its balance, last row "Cash and other"; `RowsOpts.Total`; `OnFold`. Row: `Title` the name, `Href` `?open=<id>`; `Facts` shares, and price with its day (`Warn` when old or missing); `Total` value; `Note` "Up $1,332.60, 30%" with `NoteTone` good or bad. Largest first | `Page.Accounts` | `kit.Segmented` By account, By gain: `?by=gain` is one list from the largest gain to the largest loss, unknown ones last |
| What it is invested in | `widgets.Panel` with `charts.ShareBar`, no `OnPick`; below it `design.Rows` `Plain` with `Reading` "58%", `Total`, and with targets `Note` "2% over your target. Moving about $586 out would close it." `kit.Segmented` Kind, Industry, Region, only when a holding has one | `Page.Mix` | `?split=industry`, `region`; "Targets" in the header |
| What it costs | `widgets.Panel`: a sentence; `design.Rows` `Plain` per fund, dearest first, `Detail` "0.12% a year"; then "3 holdings have no fee entered." | `Page.Fees` | rows → `?open=<id>` |
| Sold | `widgets.Panel` `Collapsible`, closed at first; `design.Rows` in groups by year, `Group.Total` the gain, `Signed`. Header link "Reports" | `Page.Sales` | rows → `?open=<sale id>` |

- **A holding**, `?open=<id>`: `design.Record`. Answer as in the wireframe; `Attention` when purchases and shares disagree: "You hold 19.6 shares, but the purchases add up to 21." **Main** "Update price" (`?price=<id>`). **Actions** "Buy" (`?buy=<id>`), "Sell" (`?sell=<id>`). **More**: Record dividend (`?income=<id>`), Edit details (`?edit=<id>`), Transactions (`/transactions?account=<id>`), Delete holding. **Sections**: the facts (`widgets.Descriptions`); "Bought", `design.Rows` `Plain`, each with "Held for more than a year" or "for a year or less", menu Edit and Remove; "Paid out", a sentence and its transactions; "Sold", its sales.
- **A sale**, `?open=<sale id>`: `design.Record`: "You sold 12 shares of X for **$1,800**, **$480** more than they cost." Held more than a year, a year or less, without a date; which purchases were used, with shares and gain of each; More: **Take back this sale**, which puts shares and cost back.
- **Update prices**, `?open=prices`; `?price=<id>` for one: the same drawer and manners as "Update balances". One row per security, also when two accounts hold it: one price for both (`Prices` groups them by ticker, currency and account kind; without a ticker each holding is alone). The day stands once at the top (`kit.DateField`, today, not later). Each row is an `h.Form` with `design.DecimalInput` and one submit button: empty "Still right", with something typed "Save". It saves by itself (`SetPrices`) and the focus goes to the next open row. Old and missing prices first, the rest under `kit.Disclosure` "Newer than a month". "All are still right" confirms every old row that is still empty and has a price. After the last row, for each account that no longer agrees, its line from Attention with "Update balance".

**Forms**, all `design.Editor`; `SaveLabel` is the title.

| Address | Fields | Shown while typing |
|---|---|---|
| `open=new` (`account=`), `edit=<id>` | Account (new only); Ticker; Name; Kind (`ChoiceInput`); Shares, What you paid in all, Price of one share, Price from (new only, all but shares may stay empty); in `Fold` "More": Yearly fee, Industry, Region (`PickInput`, `Free`), Bought on. New has the switch "Add another one after this", which keeps the account | value and gain |
| `buy=<id>`, `purchase=<id>` | Day, Shares, What you paid, Note | "You will hold 24.6 shares for which you paid $5,920.00." |
| `sell=<id>` | Shares, with "All of them"; What you received; Day; Which shares (`ChoiceInput`: Oldest first, standard; Most expensive first; Newest first) | from `SellPreview`: gain, held more than a year or not, what is left. "The money stays in Brokerage as cash. To move it to another account, make a transfer." → `/accounts?open=transfer&account=<id>` |
| `income=<id>` | Amount in the currency of the account, Day, Note | "This adds a transaction and raises the balance of Brokerage." |
| `open=targets` | one `PercentInput` per kind that is held or has a target | "These add up to 90%. 10% is left." Saves only at 100% or all empty. "CashFlux buys and sells nothing. It only shows the difference." |
| `open=index` | Name; `kit.TextField` `Multiline` or `widgets.FileDrop` with days and values | "142 days, Jan 2, 2020 to Dec 18, 2026", rows it could not read. With an index: Replace, Remove |

**Import**, `?open=import`: `widgets.Stepper` `NoActions` in the drawer. **1 File**: account, day of the prices, `widgets.FileDrop` or paste. **2 Check** from `PreviewImport`: `design.Rows` in groups New, Changed ("10 shares become 12", "$41.20 becomes $42.05"), Same (folded), Not in this file (each with `kit.Segmented` "Keep it" standard, "I no longer have it"), Left out, with the reason. A row whose shares went down says "If you sold 2, record the sale instead", with a switch to leave it out. `kit.Disclosure` "How the columns were read": a `kit.Select` per column; it opens by itself when shares or name are not recognized, or when "total" and "per share" cannot be told apart. The kernel asks, it never guesses. **Import 6 holdings** is one command with Undo.

## 5. States
- **Loading**: head at once, two lines for the answer, a block for the chart, five rows. On another filter the old figures stay until the new ones are there; the answer is announced once.
- **Empty**, no investment account: `widgets.EmptyState` "See how your investments are doing", "Add account" → `/accounts?open=new&kind=investment`. No main button. **An account without holdings**: its group has only "Cash and other" and the action "Add holding". Without any holding the mix, the fees and the sales are not there.
- **Failed**: `design.Load`, "Try again". **Partial**: section 2, and `design.Total` on each sum. **Unknown**: a holding without a price shows "No price yet" instead of an amount and is in its account's "Cash and other"; without a cost "You have not said what you paid"; a cost of 0 that was typed is "Got for free", without a percentage.
- **Not counted**: accounts left out of net worth by choice stand last, in the group "Not in the totals", and count in no total, chart or share.
- **View-only**: the line in the head; no main button, no menu but Transactions, no attention. **Conflict**: the editor's "Use mine" and "Use theirs"; a row in Update prices says "This changed meanwhile and is now $294.10. Save again to use yours." **Gone**, also an unknown `account`, `group` or `member`: `design.Gone`.
- **Short history**: a yearly return only from a full year on, before that the plain return of the days shown. An index that ends early: both lines end there, and the sentence names the day.

## 6. What moved, merged or went away
| Baseline | Now |
|---|---|
| "Portfolio value" from prices, the reconciliation line and its tooltip, "Net worth counts …", the value in the chart | **Merged** into one figure, the balances. "Cash and other" is a row in each account; a contradiction is Attention |
| Gain, return, cost in the summary | Gain in the answer; percentage and cost with each holding |
| Growth with its change in percent; two returns, "the timing of your contributions cost", values and transfers behind them | "How they did", with the money paid in as a second line, so paying in no longer looks like a gain. "How this adds up": the amounts, then the returns in plain sentences |
| Compare against a benchmark | "Compare with an index": the same payments on the same days. Stored with the household's data, no longer only in this browser and left behind when all data is deleted |
| Securities as cards with bars, sorted by value; Update price in 20 menus | A list; the bars are gone, the amounts say it. Titles open the drawer. One drawer for all prices |
| Purchase history that changes nothing; "Record a sale" only with complete purchases | A purchase adds shares and cost; shares without a date may be sold and count as the oldest |
| "Close position" and "Delete record" | **Merged** into "Delete holding" with Undo, for mistakes. Its sales and dividends stay. Who sold presses "Sell" |
| Security type and asset class | **One** choice, "Kind"; the stored type stays, and fills it in where the class is empty. "Stocks" and "stocks" are one |
| Targets and fees that nobody could enter; editing a holding | Forms (#630) |
| A growth card per account, link to its transactions | "Show" with that account; the link is on the holding and on Accounts |
| Custom charts | "Show" with a group from Accounts. **No longer made here.** Those that exist and their `pool_<name>_value` keep working in formulas; they belong to Studio, which also has the **Formula builder** that is dropped here |

## 7. Addresses and keys
- **Address**: `/investments` with one of `account`, `group`, `member`; `months`, `view=compare`, `by=gain`, `split=industry|region`, and one drawer: `open=<holding or sale id>`, `open=new|prices|import|index|targets`, `price`, `buy`, `sell`, `income`, `edit` `=<holding id>`, `currency=<account id>`, or `open=<holding id>` with `purchase=<purchase id>`. Filters and views replace the entry in the history, opening adds one. After a form on a holding that holding is open again.
- **Keys**: `n` is the main button; arrow keys walk the holdings, ← → fold an account, Escape closes.
- **Focus**: a form starts in its first empty field, a record at its title; both return it to what opened them. After "Take back this sale", "Delete holding" or selling everything it goes to the next row, else to the heading "What you hold". Undo stands in the toast for 8 seconds.
- **360 px**: a figure stays on the line of its title and the facts wrap below; the two switches stand under their headings; nothing scrolls sideways.

## 8. Copy
Keys start with `web.investments.`; plural forms are written one / other. `{day}` is `design.Day`, amounts in sentences `design.Whole`, in lists exact. `{count}` for shares is the written number, such as 19.6; exactly 1 takes "share".

| About | Key and text |
|---|---|
| page | `title` Investments<br>`update` Update prices<br>`add` Add holding<br>`import` Import holdings<br>`index` Compare with an index<br>`targets` Targets<br>`show` Show<br>`show.all` Everything<br>`show.people` People<br>`show.groups` My groups<br>`show.accounts` Accounts<br>`empty.title` See how your investments are doing<br>`empty.text` Add the account your shares, funds or coins are in. Then add what it holds, or import it from your broker.<br>`empty.add` Add account |
| answer | `answer.worth` Your investments are worth {amount}.<br>`answer.worth.one` {name} is worth {amount}.<br>`answer.worth.person` {name}'s investments are worth {amount}.<br>`answer.up` What you hold has gained {amount} since you bought it.<br>`answer.down` What you hold has lost {amount} since you bought it.<br>`answer.same` What you hold is worth what you paid.<br>`answer.up.some` What you hold has gained {amount} since you bought it, not counting {count} holding whose cost or price is missing. / … {count} holdings whose cost or price is missing.<br>`answer.down.some` the same with "lost"; `answer.same.some` What you hold is worth what you paid, not counting … (as above)<br>`answer.noCost` Enter what you paid to see what you gained.<br>`answer.earned` In the last {count} month they earned {amount}. / In the last {count} months they earned {amount}.<br>`answer.lost` the same with "lost"<br>`answer.partial` That leaves out amounts in {currencies}, which have no exchange rate.<br>`answer.noRate` Add an exchange rate for {currencies} to see what your investments are worth.<br>`answer.noneCount` None of these accounts count in your totals. |
| links, attention | `old` {count} of {total} prices is more than a month old / {count} of {total} prices are more than a month old<br>`check` {count} balance needs confirming / {count} balances need confirming<br>`rate` Add rate for {currencies}<br>`behind` {account} says {balance}, but its holdings are worth {value}.<br>`behind.update` Update balance |
| how they did | `did` How they did<br>`did.months` Time shown<br>`did.months.1` 1 month; `.6` 6 months; `.12` 12 months; `.24` 2 years; `.60` 5 years; `.all` All<br>`did.view` Compare with<br>`did.money` Your money<br>`did.worth` Worth<br>`did.paid` Without gains or losses<br>`did.up` You paid in {paid}, and they earned {amount}.<br>`did.down` You paid in {paid}, and they lost {amount}.<br>`did.out.up` You took out {paid}, and they earned {amount}.<br>`did.out.down` You took out {paid}, and they lost {amount}.<br>`did.only.up` They earned {amount}.<br>`did.only.down` They lost {amount}.<br>`did.unknown` What they earned cannot be worked out, because {account} has no balance from before {day}.<br>`did.index.more` The same money in {index} would be worth {amount}, {gap} more.<br>`did.index.less` The same money in {index} would be worth {amount}, {gap} less.<br>`did.index.same` The same money in {index} would be worth the same.<br>`did.index.until` {index} is only known until {day}.<br>`did.index.none` {index} has no values for the time shown. |
| how it adds up | `sum` How this adds up<br>`sum.start` On {day}<br>`sum.in` Paid in<br>`sum.out` Taken out<br>`sum.income` Dividends and interest<br>`sum.prices` Price changes<br>`sum.fees` Fees taken<br>`sum.now` Now<br>`sum.year` Your investments returned {percent}% a year.<br>`sum.short` Your investments returned {percent}% in {count} day. / … in {count} days.<br>`sum.yours` Counting when you paid in and took out, you returned {percent}% a year.<br>`sum.yours.short` Counting when you paid in and took out, you returned {percent}%. |
| what you hold | `held` What you hold<br>`by` Sort holdings<br>`by.account` By account<br>`by.gain` By gain<br>`shares` {count} share / {count} shares<br>`price` {price} on {day}<br>`price.noDay` {price}, day not known<br>`price.none` No price yet<br>`gain.up` Up {amount}, {percent}%<br>`gain.down` Down {amount}, {percent}%<br>`gain.none` Worth what you paid<br>`gain.noCost` You have not said what you paid<br>`gain.free` Got for free<br>`cash` Cash and other<br>`leftOut` Not in the totals |
| mix, fees | `mix` What it is invested in<br>`mix.by` Sort by<br>`mix.kind` Kind; `.industry` Industry; `.region` Region<br>`mix.none` Not sorted yet<br>`mix.share` {percent}%<br>`mix.over` {percent}% over your target. Moving about {amount} out would close it.<br>`mix.under` {percent}% under your target. Moving about {amount} in would close it.<br>`mix.on` On target<br>`kind.stocks` Stocks; `.bonds` Bonds; `.mixed` Mixed funds; `.property` Real estate; `.commodities` Gold and other goods; `.crypto` Crypto; `.cash` Cash; `.other` Other<br>`fees` What it costs<br>`fees.says` About {amount} a year in fund fees.<br>`fees.none` No fees entered.<br>`fees.rate` {percent}% a year<br>`fees.missing` {count} holding has no fee entered. / {count} holdings have no fee entered. |
| one holding | `one.up` It is worth {amount}, {gain} more than you paid.<br>`one.down` It is worth {amount}, {gain} less than you paid.<br>`one.same` It is worth {amount}, what you paid.<br>`one.noCost` It is worth {amount}.<br>`one.noPrice` Add a price to see what it is worth.<br>`one.price` Update price<br>`one.buy` Buy; `.sell` Sell; `.income` Record dividend; `.edit` Edit details; `.transactions` Transactions; `.remove` Delete holding<br>`one.removed` {name} deleted<br>`one.differ` You hold {held} shares, but the purchases add up to {bought}.<br>`fact.shares` Shares; `.price` Price; `.paid` You paid; `.each` Per share; `.account` Account; `.ticker` Ticker; `.kind` Kind; `.fee` Yearly fee; `.industry` Industry; `.region` Region<br>`bought` Bought<br>`bought.add` Add<br>`bought.undated` {count} share without a date / {count} shares without a date<br>`bought.long` Held for more than a year<br>`bought.short` Held for a year or less<br>`bought.edit` Edit; `.remove` Remove; `.removed` Purchase deleted<br>`paid` Paid out<br>`paid.year` {amount} in the last 12 months.<br>`paid.yield` {amount} in the last 12 months, {percent}% of what you paid.<br>`paid.none` Nothing paid out yet. |
| sales | `sold` Sold<br>`sold.none` Nothing sold yet.<br>`sold.reports` Reports<br>`sale.up` You sold {shares} of {name} for {amount}, {gain} more than they cost.<br>`sale.down` … {gain} less than they cost.<br>`sale.same` … what they cost.<br>`sale.long` Held for more than a year; `.short` Held for a year or less; `.undated` Bought on an unknown day<br>`sale.used` Shares that were sold<br>`sale.undo` Take back this sale<br>`sale.undone` Sale taken back. You hold {shares} of {name} again. |
| update prices | `prices.day` Prices of<br>`prices.field` Price of one share of {name} in {currency}<br>`prices.save` Save<br>`prices.right` Still right<br>`prices.allRight` All are still right<br>`prices.done` Done<br>`prices.new` Newer than a month ({count})<br>`prices.now` {name}: now {price}<br>`prices.saved` Price of {name} updated<br>`prices.confirmed` {count} price confirmed / {count} prices confirmed<br>`prices.meanwhile` This changed meanwhile and is now {price}. Save again to use yours. |
| forms | `form.account` Account; `.ticker` Ticker; `.name` Name; `.kind` Kind; `.shares` Shares; `.paid` What you paid in all; `.price` Price of one share; `.priced` Price from; `.more` More; `.fee` Yearly fee (%); `.industry` Industry; `.region` Region; `.bought` Bought on; `.day` Day; `.note` Note; `.amount` Amount<br>`form.another` Add another one after this<br>`form.unknown` Leave it empty if you do not know.<br>`form.worth` That is worth {amount}.<br>`form.save` Save holding; `.saved` {name} saved; `.edited` Changes saved<br>`buy.save` Add purchase; `.saved` Purchase added; `.after` You will hold {shares} for which you paid {amount}.<br>`sell.all` All of them; `.received` What you received; `.which` Which shares; `.oldest` Oldest first; `.dearest` Most expensive first; `.newest` Newest first; `.save` Sell; `.saved` Sale recorded<br>`sell.up` You gain {amount}.<br>`sell.down` You lose {amount}.<br>`sell.split` {long} on shares held for more than a year, {short} on the others.<br>`sell.left` {count} share is left. / {count} shares are left.<br>`sell.cash` The money stays in {account} as cash.<br>`sell.move` Move money to another account<br>`income.save` Record dividend; `.saved` Dividend recorded; `.says` This adds a transaction and raises the balance of {account}. |
| targets, index | `targets.sum` These add up to {percent}%.<br>`targets.left` {percent}% is left.<br>`targets.over` That is {percent}% too much.<br>`targets.says` CashFlux buys and sells nothing. It only shows the difference.<br>`targets.save` Save targets; `.saved` Targets saved; `.clear` Remove targets<br>`index.name` Name of the index<br>`index.values` Days and values<br>`index.help` One line per day, such as 2026-12-18, 5870.20. You can copy it from a spreadsheet.<br>`index.read` {count} day, {from} to {to} / {count} days, {from} to {to}<br>`index.skipped` {count} line could not be read. / {count} lines could not be read.<br>`index.save` Save index; `.saved` Index saved; `.remove` Remove index; `.removed` Index removed |
| import | `file.step` File; `check.step` Check<br>`file.drop` Choose the file from your broker; `.paste` or paste the table here; `.day` Prices of<br>`check.new` New; `.changed` Changed; `.same` Same; `.missing` Not in this file; `.leftOut` Left out<br>`check.becomes` {before} becomes {after}<br>`check.keep` Keep it; `.gone` I no longer have it<br>`check.fewer` If you sold {shares}, record the sale instead.; `.skip` Leave this one out<br>`check.columns` How the columns were read; `.unused` Not used; `.which` Is this the total or the amount per share?<br>`why.noShares` No number of shares; `.noName` No ticker or name; `.number` "{text}" is not a number CashFlux can read; `.total` This is a total line<br>`check.nothing` Everything in this file is already here.<br>`import.save` Import {count} holding / Import {count} holdings<br>`import.saved` {count} holding imported / {count} holdings imported |

## 9. What changed while building
The interface is `internal/kernel/investments/api.go`, and it wins over the names in section 4.

- **An unknown currency** (#625): older holdings and sales in an account of another currency do not say what they are in. The answer says so per account, with "Say the currency" → `?currency=<account id>`, a choice of two. Until then they show "Currency not known" instead of any amount, and can only be deleted.
- **A purchase** is opened as `?open=<holding id>&purchase=<purchase id>`, because the kernel finds it in its holding.
- **A price and its day** are written "$41.20, Dec 18", since the day can also be "today".
- **Sell** starts with the switch "Sell all 19.6", which takes the place of a button "All of them".
- **Edit holding** says what is wrong with the number of shares in the answer, not as Attention.
- **Not built**: "Add another one after this"; value and gain while a new holding is typed, which only the kernel may work out; the sum of the targets while typing; "Add holding" in an account without one, which has the main button or the menu; a link from the sale form to a transfer.
- **Targets** list every kind, not only those that are held.
- **An import** marks "I no longer have it" with a switch on the row, and leaves a line out from its menu.

Rules the figures rest on, for the owner of the area and its tests:
- `Opening.Worth` is the same function as "Investments" on Accounts and Net worth. `Result.Prices` over the same days is Net worth's step "Investments gained". `Result` adds up: Start + In − Out + Income + Prices − Fees = Now.
- A payment and a balance of the same day belong to the same point, by the household's day and never by UTC (#627). With an unconverted payment there is no `Result`, only `Missing`.
- Money is in the currency of the account (#625). A gain is worked out there and converted at today's rate. A sale keeps which purchases it used, so that it can be taken back and explained. `TakeBack` is refused when a later change stands in its way.
- "More than a year" starts the day after the anniversary; bought on Feb 29, that is Mar 1 (#624). `PreviewImport` is `Unsure` about a column it cannot place, and `Import` is refused while there is one (#623).

- **Other pages.** Accounts: "Update balance" of an investment account could say "Its holdings are worth $11,131.90"; `open=new` should read `kind`. Net worth links here without a filter, which fits. Net worth says "need a check" and Accounts "need confirming"; this page follows Accounts, which owns balances. Reports keeps gains by tax year and should link each sale to `/investments?open=<sale id>`. `split` and `group` are not in the address table of the design language yet.
- **Widgets:** nothing new. [#225](https://github.com/monstercameron/GoWebFrameWidgets/issues/225), a list of changes with before and after, would fit step 2 of the import; until then `design.Rows`. `ImportWizard` does not fit: it has nowhere to say what a line changes in a record that is already there, or what is missing from the file. Werks: nothing.

## 10. The second pass
The page runs on the kernel; the made-up records are gone. Its tests run on the kernel too, with a household whose figures were worked out by hand (`household_test.go`).

**Order.** The answer, then the showpiece and "How this adds up", with the mix, the fees and the sales beside them. What is held is below over the full width: how many, the price and its day stand in columns there, so that a holding takes less height. Where there is one column, the mix comes before the list of holdings, which can be long.

**Showpiece.** What the investments were worth, and dotted the same start with only the money paid in and taken out since. The space between is green for a gain and red for a loss, so new money never looks like a gain. The title says both, with the time first: "Since Dec 22, 2025, you paid in $5,800, took out $1,000, and gained $4,500". One sentence below says how to read it; what the dotted line follows and the return in percent are in "How this adds up". The dotted line is called "Paid in" only over all time; in a shorter window the money at the start may hold older gains, so it is called "Without gains". Pointer and arrow keys read out a day, with the gain or loss up to then first, the lines are named at their ends, and "Show the numbers" has the table. The control is a strip from 1 month to 5 years and all, on a phone a list; with an index saved there is a second one for the same money in that index. When its values end more than a week ago, the title says up to which day it compares.

**On a phone** the filter is the first entry of "More", "Choose what to show". It would take a line of its own there, and the first sentence names what is chosen.

**Lists** show ten rows and say how many more there are.

**Mix.** Each kind has its share of what is held, and a mark where the person wants it to be. The words count points and money ("6 points more than you want, about $2,100") and never say to buy or sell. Options are a part of their own, because they behave differently from the stocks they are for; they have no target.

**Words.**
- Two gains stand on the page, so each starts with its time: "Since you bought it, …" in the answer, "Since Dec 22, 2025, …" on the picture.
- When the time shown lost and the holdings gained since they were bought, or the other way round, a sentence below the picture says that the two count from different days. It does not say how much of a gain is older, because no answer of the kernel says that.
- A price has its day behind it. That prices have no day is said once, in the link at the top that leads to them, and the rows stay quiet; only a missing price is marked. Who may not edit has no link and reads it above the list.
- No text says "shares" where a holding may also be coins or contracts: "2 at $1,320.00", "How many", "Price of one". With a saved type the unit is named: "19.6 shares", "0.5 coins", "2 contracts" (#689). An option also has its last day; once that is over it says so, shows no price, and asks what came of it.
- "What it costs" offers the fee of the largest holding without one while no fee is known. After that "3 holdings have no fee entered" opens the list of them, and each leads to its form.
