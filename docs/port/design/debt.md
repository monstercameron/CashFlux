# Debt

Baseline: [pages/debt.md](../pages/debt.md). Issues: #335 (page), #336 (phone). Shared parts: [KIT.md](../KIT.md). The page has three views: **Plan**, which this document designs, [Loans](loans.md) and [Cards](credit.md). The frame around them and what a view may do in it are in section 4.

## 1. Question and kind
**What do I pay next, and when are we done?** A **plan**: the debts in the order to pay them, one amount to change, and at once what it does. On an ordinary day the first sentence is enough: a debt, an amount and a day. On a bad day the payments do not cover the interest, or somebody has $200 to spare and wants to know if it matters. People come once a month to pay, and a few times a year to change the plan. The plan is always the whole household's, because one extra amount goes through all debts. **Looking never changes it**: trying another amount or order is in the address, and is saved only with "Keep this plan".

## 2. The answer
From `Page.Answer`. Two sentences at most: the next payment, then the end.

| `Case` | Sentences |
| --- | --- |
| `Pay`, the usual one | Pay **$290** on **Sapphire Card** by Jan 5, and the minimum on the others. At $1,555 a month, the 5 debts in your plan are paid off in **April 2030**. |
| `PayOff`: this payment clears it | Pay **$244** on **Everyday Card** by Jan 12. That pays it off. At $1,655 a month, … |
| `Minimums`: nothing extra | Pay the minimum on each debt, **$1,355** a month in all. The 5 debts in your plan are paid off in **November 2030**. |
| `One`: one debt in the plan | Pay **$290** on **Sapphire Card** by Jan 5. At $290 a month it is paid off in **December 2027**. |
| `Never` | At $60 a month, Sapphire Card is **never paid off**. It takes more than $60.39 a month. / At $900 a month, your debts are **never paid off**. It takes more than $1,012 a month. |
| `NeedsDetails`: no debt has all it needs | Add the interest rate of Travel Card to see when it is paid off. / Add what is missing to see when your debts are paid off. |
| `NonePlanned`: all taken out by choice | You owe **$213,480**, and none of it is in your plan. |
| `Nothing`: nothing owed; `Unknown`: a balance is damaged | You owe **nothing**. / The balance of Sapphire Card cannot be worked out, so there is no plan. |

Without any debt there is no answer; the empty view speaks. "5 debts in your plan" becomes "your 5 debts" when no debt is outside it. A debt without a payment day has "this month" instead of "by Jan 5" (`.month`). What was already paid for a due date counts, so after paying the sentence moves to the next one. "never paid off" is Bad, "nothing" Good, the rest Plain. The answer is about the saved plan, also while another one is tried. **Attention**, from `Page.Concerns`, worst first, only with `CanEdit`:

| Kind | Text | Action |
| --- | --- | --- |
| `Grows`, red: the minimum is not above the interest | Sapphire Card grows: its minimum is $60, and the interest is $60.39 a month. | See debt: `?open=<id>` |
| `NeedsRate`, `NeedsMinimum`, amber | Travel Card is not in the plan, because its interest rate is missing. (or "minimum payment") | Add rate, Add minimum: `/accounts?edit=<id>` |
| `NeedsExchange`, amber | Swiss loan is not in the plan, because CHF has no exchange rate. | Add rate: `/settings?view=currencies` |

## 3. Wireframes
360 px. Second picture: further down. Third: $300 is tried.
```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ Debt                 More ˅ [$]│ │ ┌ Pay in this order ─────────┐ │ │ Debt                    More ˅ │
│ ( Plan | Loans | Cards )       │ │ │ In your plan    $56,090.00 │ │ │ ( Plan | Loans | Cards )       │
│ Pay $290 on Sapphire Card by   │ │ │ Sapphire Card    $2,900.00 │ │ │ Pay $290 on Sapphire Card by … │
│ Jan 5, and the minimum on the  │ │ │ Pay $290 by Jan 5          │ │ │ ┌ Your plan ─────────────────┐ │
│ others. At $1,555 a month, the │ │ │ 24.99% a year              │ │ │ │ With $300 extra a month    │ │
│ 5 debts in your plan are paid  │ │ │ Done in December 2027      │ │ │ │ you are done in February   │ │
│ off in April 2030.             │ │ ├────────────────────────────┤ │ │ │ 2030, 4 years and 5 months │ │
│ ▌Travel Card is not in the     │ │ │ Everyday Card      $240.00 │ │ │ │ sooner than with only the  │ │
│ ▌plan, because its interest    │ │ │ …                          │ │ │ │ minimums, and pay $5,285   │ │
│ ▌rate is missing.   Add rate   │ │ │ Not in the plan            │ │ │ │ less interest.             │ │
│ ┌ Your plan ─────────────────┐ │ │ │                $213,565.00 │ │ │ │ ──────────●─────── + $300  │ │
│ │ With $200 extra a month    │ │ │ │ Mortgage       $213,480.00 │ │ │ │ Another amount [$ 300.00 ] │ │
│ │ you are done in April      │ │ │ │ Mortgages start outside it │ │ │ │ [Keep this plan]           │ │
│ │ 2030, 4 years and 3 months │ │ │ │                Add to plan │ │ │ │ Back to $200               │ │
│ │ sooner than with only the  │ │ │ ├────────────────────────────┤ │ │ │ Where the extra goes       │ │
│ │ minimums, and pay $4,800   │ │ │ │ Travel Card         $85.00 │ │ │ │ (●) Highest rate first     │ │
│ │ less interest.             │ │ │ │ Interest rate missing      │ │ │ │     February 2030, $5,217  │ │
│ │ Extra, on top of $1,355    │ │ │ │                   Add rate │ │ │ │     interest               │ │
│ │ ───────●────────── + $200  │ │ │ └────────────────────────────┘ │ │ │ ( ) Smallest debt first    │ │
│ │ Another amount [$ 200.00 ] │ │ │ ┌ You owe $11,940 less than ─┐ │ │ │     February 2030, $5,392  │ │
│ │ Where the extra goes       │ │ │ │ on Dec 31, 2025            │ │ │ │     interest               │ │
│ │ (●) Highest rate first …   │ │ │ │ (line down to 2030, and a  │ │ │ └────────────────────────────┘ │
│ │ ( ) Smallest debt first …  │ │ │ │ dashed one: only minimums) │ │ │ ┌ In this order, with $300 ──┐ │
│ │ $307 of the next $1,555    │ │ │ └────────────────────────────┘ │ │ │ extra                      │ │
│ │ is interest.               │ │ │ ▸ How this is worked out       │ │ │ …                          │ │
└────────────────────────────────┘ └────────────────────────────────┘ └────────────────────────────────┘
```
From 56.25 rem "Your plan" is at the left and stays in sight while the list at the right scrolls; the chart and the explanation run below both. The two orders stand side by side. Between 48 and 56.25 rem there is one column with the orders side by side.
```
│ Debt                                                                         More ˅     [Pay] │
│ ( Plan | Loans | Cards )                                                                      │
│ Pay $290 on Sapphire Card by Jan 5, and the minimum on the others. At $1,555 a month, …       │
│ ┌ Your plan ─────────────────────────────────┐ ┌ Pay in this order ────────────────────────┐  │
│ │ With $200 extra a month you are done in …  │ │ In your plan                   $56,090.00 │  │
│ │ Extra, on top of $1,355  ────●──── + $200  │ │ Sapphire Card                   $2,900.00 │  │
│ │ (●) Highest rate first  ( ) Smallest debt  │ │ Pay $290 by Jan 5   Done in December 2027 │  │
│ └────────────────────────────────────────────┘ └───────────────────────────────────────────┘  │
```

## 4. Parts
### The frame and its views
| The frame of Debt gives, in all three views | A view draws, in this order |
| --- | --- |
| `h1` "Debt" and the title of the tab, "More", the line for viewers | Its own answer, links and attention, with `design.OpeningPart`. The answer belongs to the view, because each has its own question. The frame leaves `PageOpts.Opening` out |
| The switch, above the answer: `widgets.Tabs`, `Block`, "Plan", "Loans", "Cards". A tab is there when the household has such an account, or the address asks for it. No switch when neither is there | Panels with `HeadingLevel` 2. Its own loading, failed and empty states from its own `design.Read`; the frame knows nothing about them |
| `design.MemberFilter` in `Scope`, in Loans and Cards only | It reads `member`, `account`, `extra` and its own `<verb>=<id>` from the address, and writes only those |
| The drawer of one debt for `open=<account id>`, over any view | Links to it as `?open=<id>`, never draws it, never writes `open` or `view`. Its own drawer (`edit` in Loans) stays closed while `open` is there |
| One primary button, "Pay", in the view Plan only | No primary button outside its drawers. Buttons are `kit.Outline` or `kit.Ghost` |
| Changing the view starts it afresh: only `view` stays in the address | Texts under `web.loans.`, `web.credit.` in its own `Copy` |

**Who answers what.** What to pay next, in what order, when all of it is done, combining: Plan. One debt inside the plan: the drawer. One loan by its own terms, paying more on that loan alone, its schedule, every two weeks: Loans, which says "at $620 a month". How much of the limits is used, payments on time: Cards. Balance, rate, minimum, limit and payment day are changed on Accounts. A date in the plan and one in Loans differ once the extra, or the payment of a debt that is gone, reaches the loan; the drawer says both.

No page imports another: `internal/webui/pages.go` hands the views in. The frame reads `Frame`; each view reads its own data, only while it is shown.
```go
type Views struct{ Loans, Cards func(ctx context.Context, rc *router.Context) h.Node }
func Page(area debt.API, views Views) router.PageFunc
// pages.go: debt.Page(host.Debt, debt.Views{Loans: func(ctx, rc) h.Node { return loans.View(ctx, rc, host.Loans) }, Cards: …})
```

### The view Plan
| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Main action | `Main` "Pay"; `MainWhen`: `CanEdit`, there is a next payment and nothing is being tried | `Answer.Next` | `/accounts?open=transfer&to=<id>&amount=290.00` |
| More | "Add debt", "Compare one new loan" (from two debts in the plan), "Work out another debt"; viewers: only the last two | `Frame` | `/accounts?open=new`; `?open=combine`; `?open=estimate` |
| Answer | `design.OpeningPart` | `Answer`, `Concerns` | section 2 |
| Your plan | `widgets.Panel`. First the result, `h.P`, `aria-live` polite, by `design.Say`. Then as in Loans: `kit.Slider` over the places of `Stops`, `Step` 1, and `kit.CurrencyField` "Another amount". The sentence follows the thumb without asking the kernel | `Stops`, `Chosen` | letting go or leaving the field replaces `extra` |
| Where the extra goes | `kit.RadioGroup`, `RadioCards`, `CardColumns` 2, `OptionsFn`; `Description` "April 2030, $5,702 interest". Left out with one debt | `Orders` | replaces `by` |
| Trying | "Keep this plan" (primary; "Pay" is away meanwhile), "Back to $200" (`kit.Ghost`) | `Trying`, `CanEdit` | `SetPlan`, with Undo; clears `extra` and `by` |
| The list | `design.Rows`, `Groups` with `Total`. In the plan: `Href` `?open=<id>`; `Facts` "Pay $290 by Jan 5", "24.99% a year", "Done in December 2027"; `Total` what is owed. No buttons: the next payment is the main action, the others are in the drawer | `Planned`, in the order of the plan | |
| Not in the plan | second group: `Facts` the reason (below), one button | `Outside`, largest first | `SetInPlan`, with Undo, or the link that adds what is missing |
| Over time | `widgets.Panel` with `design.Trend`: `Past` what was owed on these debts, 12 months; `Expected` the plan; `Other` only the minimums | `Past`, `Ahead`, `Minimum` | "Show data" |
| How this is worked out | `kit.Disclosure`, `Quiet`, closed | | |

| `Reason` | Fact | Button |
| --- | --- | --- |
| `Mortgage`; `Chosen` | Mortgages start outside it / You left it out | Add to plan |
| `NeedsRate`, `NeedsMinimum`, `NeedsBoth`, `NeedsExchange` | Interest rate missing / Minimum payment missing / Rate and minimum payment missing / No exchange rate for CHF, Watch | Add rate, Add minimum, Add details |
| `Overdrawn`: cash below zero | Overdrawn | Move money: `/accounts?open=transfer&to=<id>` |
| `LeftOut` of the household's totals | Not in your totals. In no sum here either | none |

**One debt**, `?open=<id>`: `design.Drawer` with `design.Record` on `Debt`.
1. Answer: "Sapphire Card is paid off in **December 2027** with your plan. Until then it costs **$386** in interest." Outside the plan: "Mortgage is not in your plan." and why. Paid off, in favor, never, details missing: as in Loans (`answer.done`, `.favor`, `.never`, `.needsRate`). Its own concerns.
2. Main "Pay" (this debt's next payment). "Take out of plan" or "Add to plan" (`SetInPlan`), "Transactions" (`/transactions?account=<id>`). More: Edit details (`/accounts?edit=<id>`), Open account (`/accounts?open=<id>`), See bill (`/recurring?account=<id>`, with `HasBill`).
3. "Next payment", `widgets.Descriptions`, `Inline`: You owe, Next payment, Minimum, Interest in it, Interest per year. Then a link: "By its own terms: May 2029. See this loan" → `/debt?view=loans&account=<id>`, or "See card use" → `/debt?view=credit`.
4. "What it still takes", `design.Rows`, `Plain`, `Groups` by year, folded: each month what is paid, the interest and what is left (`Debt.Years`).

**One new loan**, `?open=combine`: `design.Worksheet` (section 9). Which debts (`ListInput`, those in the plan, cards ticked), Interest per year, Number of payments, Fee. Above the fields the result, with the same $1,555 a month: "Combining Sapphire Card and Car loan costs **$435 less**, the fee included. You are done in April 2030, as with your plan." Then "The new loan is $19,300 for 48 months at $452 a month. The two take $710 a month now." and the note `new.check`. **Another debt**, `?open=estimate`: You owe, Interest per year, You pay each month → "At $150 a month it is paid off in **January 2030** and costs $1,531 in interest." or "At $70 a month it is **never paid off**. It takes more than $73 a month." Neither saves anything.

## 5. States
- **Loading**: `design.Load`, `Lines` 6. Another amount or order keeps what is there until the new figures are in. **Failed**: "Try again"; head and switch keep working. **Conflict** on `SetPlan`: what was tried stays in the address, with "The plan changed meanwhile. Keep yours?". **Empty**: no switch, `widgets.EmptyState` "No debts", "Add a card or a loan to see in what order to pay and when you are done.", "Add account" → `/accounts?open=new`, and "Work out another debt". **Nothing owed**: the answer; paid-off debts are on Accounts.
- **`Never`, `NeedsDetails`, `NonePlanned`, `Unknown`**: no chart. "Your plan" stays when an extra would help: "With $50 extra a month you are done in March 2030."
- **Read-only**: everything can be tried and nothing kept: no "Pay", "Keep this plan", attention or buttons in rows.
- **Partial**: a debt that cannot be planned is outside with its reason, so the plan is right for the debts it names. A group total without an exchange rate says so, as everywhere. **Unknown `open`**: `design.Gone`. An `extra` that cannot be read counts as none.

## 6. What moved, merged or went away
| Before | Now |
| --- | --- |
| Total owed; debt-free date; excluded amount | Totals of the two groups; the answer |
| Chips: limits used, minimums, debts against assets, count | Cards; "on top of $1,355"; Net worth; the answer |
| Jumps, bar in sight, "Nothing to worry about" | **Dropped.** Three views and a shorter page need no map; the answer is on top |
| Watch-outs | No minimum, minimum below interest: attention. Over the limit, card use: Cards. Debts above assets: Net worth. High rate, mostly interest, slow: **merged** into the order, "$307 of the next $1,555 is interest" and the date, which say it without a verdict |
| Ladder with place, "Pay first", bills, lender, own fields | The list and the drawer; lender and own fields on Accounts; the bar of card use in Cards. In plan / Add to plan: the drawer, and the button of a debt outside |
| Extra with − and +, Clear | The slider and the field, saved only with "Keep this plan" |
| "Suggest an amount" | **Dropped.** A quarter of the minimums says nothing about what the household can spare. The slider shows what each amount does |
| Snowball and avalanche, "Recommended", order of completion, chart of both | Two orders with month and interest; dates in the list. The two lines of the chart almost covered each other |
| "Paid off X since", Start tracking, Reset | The title of the chart, over 12 months. The stored starting point is not read any more (#645) |
| Combine; every two weeks; calculator | "Compare one new loan", judged against the plan and with the fee (#644); Loans; "Work out another debt", where the extra is just a higher payment |
| Five questions to learn from, formulas | "How this is worked out" and Help; Studio |
| Thresholds, "leave mortgages out" | **Dropped**: no screen could change them. 30% is Cards' rule |

## 7. Addresses and keys
`/debt` with `extra=<amount>` in the household's currency and `by=rate|balance` to try a plan, `open=<account id>|combine|estimate`, `view=loans|credit`. `extra` and `by` replace the entry in the history, the rest adds to it, so Back closes a drawer and returns to a view. `/loans` and `/credit` lead here. `n` is "Pay". The slider takes arrows, Home and End and says "$200". After keeping a plan the focus is on the slider; after a debt moves between the groups, as in every list, on the next row. Slider, field and result are about 260 px high together, so they stay in sight above the keypad. Buttons and thumb are 44 px.

## 8. Copy
`internal/webui/pages/debt/copy.go`; keys start with `web.debt.`; plural forms are written one / other. `{span}` is made as in Loans, from `web.debt.span.*`.

| About | Key and text |
| --- | --- |
| page | `title` Debt<br>`views` Views<br>`view.plan` Plan<br>`view.loans` Loans<br>`view.credit` Cards<br>`pay` Pay<br>`add` Add debt<br>`combine` Compare one new loan<br>`estimate` Work out another debt |
| answer | `answer.pay` Pay {amount} on {debt} by {day}, and the minimum on the others.<br>`answer.pay.month` Pay {amount} on {debt} this month, and the minimum on the others.<br>`answer.last` Pay {amount} on {debt} by {day}. That pays it off.<br>`answer.last.month` Pay {amount} on {debt} this month. That pays it off.<br>`answer.one` Pay {amount} on {debt} by {day}.<br>`answer.one.month` Pay {amount} on {debt} this month.<br>`answer.minimums` Pay the minimum on each debt, {amount} a month in all.<br>`answer.end` At {monthly} a month, your {count} debt is paid off in {month}. / At {monthly} a month, your {count} debts are paid off in {month}.<br>`answer.end.some` At {monthly} a month, the {count} debt in your plan is paid off in {month}. / At {monthly} a month, the {count} debts in your plan are paid off in {month}.<br>`answer.end.minimums` Your {count} debt is paid off in {month}. / Your {count} debts are paid off in {month}.<br>`answer.end.minimums.some` The {count} debt in your plan is paid off in {month}. / The {count} debts in your plan are paid off in {month}.<br>`answer.end.one` At {monthly} a month it is paid off in {month}.<br>`answer.never.one` At {monthly} a month, {debt} is {never}.<br>`answer.never` At {monthly} a month, your debts are {never}.<br>`answer.never.word` never paid off<br>`answer.needed` It takes more than {needed} a month.<br>`answer.rate` Add the interest rate of {debt} to see when it is paid off.<br>`answer.minimum` Add the minimum payment of {debt} to see when it is paid off.<br>`answer.details` Add what is missing to see when your debts are paid off.<br>`answer.none` You owe {amount}, and none of it is in your plan.<br>`answer.nothing` You owe {nothing}.<br>`answer.nothing.word` nothing<br>`answer.unknown` The balance of {debt} cannot be worked out, so there is no plan. |
| attention | `need.grows` {debt} grows: its minimum is {minimum}, and the interest is {interest} a month.<br>`need.rate` {debt} is not in the plan, because its interest rate is missing.<br>`need.minimum` {debt} is not in the plan, because its minimum payment is missing.<br>`need.exchange` {debt} is not in the plan, because {currency} has no exchange rate.<br>`act.see` See debt<br>`act.rate` Add rate<br>`act.minimum` Add minimum<br>`act.details` Add details |
| your plan | `plan` Your plan<br>`more.sooner` With {extra} extra a month you are done in {month}, {span} sooner than with only the minimums, and pay {saved} less interest.<br>`more.free` With {extra} extra a month you are done in {month}, {span} sooner than with only the minimums.<br>`more.cheaper` With {extra} extra a month you are done in the same month as with only the minimums, and pay {saved} less interest.<br>`more.same` With {extra} extra a month nothing changes.<br>`more.ends` With {extra} extra a month you are done in {month}.<br>`more.still` Even with {extra} extra a month your debts are never paid off.<br>`more.none` Without extra you are done in {month}. When a debt is gone, its payment goes to the next one. That saves {span} and {saved} in interest.<br>`more.slider` Extra, on top of {minimums}<br>`more.other` Another amount<br>`interest` {interest} of the next {monthly} is interest. |
| order, trying | `order` Where the extra goes<br>`order.rate` Highest rate first<br>`order.balance` Smallest debt first<br>`order.says` {month}, {interest} interest<br>`order.never` Never paid off<br>`keep` Keep this plan<br>`kept` Plan saved<br>`back` Back to {extra}<br>`back.plan` Back to your plan<br>`changed` The plan changed meanwhile. Keep yours? |
| list | `list` Pay in this order<br>`list.try` In this order, with {extra} extra<br>`in` In your plan<br>`out` Not in the plan<br>`row.pay` Pay {amount} by {day}<br>`row.pay.month` Pay {amount} this month<br>`row.rate` {rate} a year<br>`row.free` No interest<br>`row.done` Done in {month}<br>`why.mortgage` Mortgages start outside it<br>`why.chosen` You left it out<br>`why.rate` Interest rate missing<br>`why.minimum` Minimum payment missing<br>`why.both` Rate and minimum payment missing<br>`why.exchange` No exchange rate for {currency}<br>`why.overdrawn` Overdrawn<br>`why.leftOut` Not in your totals<br>`put` Add to plan<br>`put.done` {debt} is in your plan<br>`take` Take out of plan<br>`take.done` {debt} is out of your plan<br>`move` Move money |
| over time, how | `trend.less` You owe {amount} less than on {day}<br>`trend.more` You owe {amount} more than on {day}<br>`trend.same` You owe as much as on {day}<br>`trend.plan` Your plan<br>`trend.minimums` Only the minimums<br>`how` How this is worked out<br>`how.same` The same amount goes to your debts every month: all minimums and the extra. When a debt is gone, its share goes to the next one.<br>`how.now` Rates and minimums stay as they are today, and nothing new is bought on the cards. Then you are done as planned; new purchases make it later.<br>`how.order` Highest rate first costs the least interest. Smallest debt first clears single debts sooner.<br>`how.minimums` "Only the minimums" means that each debt is paid by itself, with today's minimum until it is gone. |
| one debt | `debt.ends` {debt} is paid off in {month} with your plan.<br>`debt.costs` Until then it costs {interest} in interest.<br>`debt.free` It costs no interest.<br>`debt.out` {debt} is not in your plan.<br>`debt.done` {debt} is {done}.<br>`debt.done.word` paid off<br>`debt.favor` {debt} is {done}, with {amount} in your favor.<br>`debt.next` Next payment<br>`debt.owed` You owe<br>`debt.minimum` Minimum<br>`debt.interest` Interest in it<br>`debt.rate` Interest per year<br>`debt.own` By its own terms: {month}<br>`debt.loan` See this loan<br>`debt.card` See card use<br>`debt.years` What it still takes<br>`debt.left` {amount} left<br>`debt.paid` {payment} paid, {interest} of it interest<br>`debt.transactions` Transactions<br>`debt.edit` Edit details<br>`debt.account` Open account<br>`debt.bill` See bill |
| one new loan, another debt | `new.which` Which debts<br>`new.rate` Interest per year (%)<br>`new.count` Number of payments<br>`new.fee` Fee<br>`new.start` Enter what the lender offers to see if it is worth it.<br>`new.less` Combining {debts} costs {amount}, the fee included. (with `new.less.word` {amount} less, `new.more.word` {amount} more)<br>`new.equal` Combining {debts} costs the same, the fee included.<br>`new.sooner` You are done in {month}, {span} sooner.<br>`new.later` You are done in {month}, {span} later.<br>`new.when` You are done in {month}, as with your plan.<br>`new.loan` The new loan is {amount} for {count} month at {payment} a month. / The new loan is {amount} for {count} months at {payment} a month.<br>`new.now` These debts take {amount} a month now.<br>`new.above` That is {amount} a month more than your plan.<br>`new.check` Check first: a fee for paying off early, a rate that can change, and whether you would use the emptied cards again.<br>`other.owed` You owe<br>`other.rate` Interest per year (%)<br>`other.payment` You pay each month<br>`other.start` Enter a debt to see when it is paid off. Nothing is saved.<br>`other.ends` At {payment} a month it is paid off in {month} and costs {interest} in interest.<br>`other.never` At {payment} a month it is {never}. |
| spans, empty view | `span.months` {count} month / {count} months<br>`span.years` {count} year / {count} years<br>`span.both` {years} and {months}<br>`empty.title` No debts<br>`empty.text` Add a card or a loan to see in what order to pay and when you are done.<br>`empty.add` Add account |

## 9. Missing
**Kernel**, `internal/kernel/debt` (#333). Every figure follows #642, #644 and #645.
```go
type API interface {
	Frame(ctx context.Context) (Frame, error)                                        // what the page needs around any of its views
	Page(ctx context.Context, view View) (Page, error)                               // the plan, saved or tried; changes nothing
	Debt(ctx context.Context, accountID string, view View) (Debt, error)             // one debt inside that plan
	SetPlan(ctx context.Context, edit PlanEdit) (kernel.Receipt, error)              // keeps extra and order
	SetInPlan(ctx context.Context, accountID string, in bool) (kernel.Receipt, error)
	Combine(ctx context.Context, offer Offer) (Combined, error)                      // the plan with one new loan in place of some debts
	Estimate(ctx context.Context, single Single) (Estimate, error)                   // a debt that is not in the app
}
type Frame struct { CanEdit, HasDebts, HasLoans, HasCards bool; Planned []Choice; Members []Choice } // Choice{ID, Name string; Card bool}
type View struct { Extra, By string } // as in the address; "" is the saved one, unreadable too
type Page struct { Today time.Time; CanEdit, Trying bool; Answer Answer; Concerns []Concern; Minimums, Monthly, Interest, SavedExtra money.Money
	Stops []Stop; Chosen Stop; Orders []OrderResult; Planned, Outside Group; Past, Ahead, Minimum []DayAmount; Edit PlanEdit }
type Answer struct { Case Case; Next Next; Debt string; Owed kernel.Total; Monthly, Needed money.Money; Done time.Time; Count int; Others bool } // Others: some debts are outside
type Next struct { AccountID, Name string; Amount money.Money; Day time.Time } // Amount in the debt's currency; Day zero without a payment day
type Concern struct { Kind ConcernKind; AccountID, Debt, Currency string; Minimum, Interest money.Money }
type Stop struct { Extra, Saves money.Money; Done time.Time; Sooner Span; Effect Effect } // against only the minimums; Span as in Loans
type OrderResult struct { By Order; Done time.Time; Interest money.Money; Ends, Chosen bool }
type Group struct { Total kernel.Total; Rows []Row }; type Row struct { AccountID, Name string; Owed money.Money; Next Next; Rate *money.Rate; Done time.Time; Reason Reason; Currency string }
type Debt struct { Row; State State; InPlan, HasBill, IsLoan, IsCard, CanEdit, Gone bool; Interest, Minimum, NextInterest, Favor *money.Money; Own time.Time; Concerns []Concern; Years []Year } // Year and Month as in Loans
type PlanEdit struct { Extra money.Money; By Order; Stamp kernel.Stamp }
type Offer struct { AccountIDs []string; Rate *money.Rate; Count *int; Fee *money.Money }; type Combined struct { Ready bool; Names []string; Difference, Borrowed, Payment, Now, Above money.Money; Done time.Time; Span Span; Way Way } // Difference: interest and fee, less today's plan
type Single struct { Owed, Payment *money.Money; Rate *money.Rate }; type Estimate struct { Ready, Ends bool; Done time.Time; Interest, Needed money.Money }
```
- **The rules.** Owed is what `balancesheet` says at the end of today. A debt needs a rate (0 is one), a minimum and an exchange rate to be in the plan; for a loan, the payment that Loans works out from its term will do. The k-th month of the plan is the k-th payment of each debt from now on, on its payment day, by the function Loans uses: until extra or freed money reaches a loan, both views name the same month. `Includes` of a mortgage (Loans) pays nothing off. The money of a month never shrinks. "Only the minimums" does not hand freed minimums on; the old page did, without saying so. Equal rates: the smaller debt first; equal debts: the higher rate; then by id. "Never" means that no order of the same money ends it.
- **Stops** are round amounts up to about half the minimums, 12 at most, with 0 and the saved extra among them. To check in #334: a higher extra never ends later or costs more in "highest rate first"; every payment adds up; the last one clears.
- **Extra and order** move from this device (`cashflux:debt:config`) to the household, with a currency and behind `kernel.EditRecords`. Today a viewer can change them.

**Shared parts**
```go
func OpeningPart(ctx context.Context, opening rx.Getter[*Opening]) h.Node // the same as Credit and Loans ask for
type WorksheetOpts[T any] struct { Start T; Fields func(*validate.TypedForm[T]) []widgets.FormField[T]; Result func(context.Context, T) ([]Sentence, error); Notes func(context.Context, T) []string }
func Worksheet[T any](ctx context.Context, o WorksheetOpts[T]) h.Node
```
A `Worksheet` is a form that saves nothing: its result stands above the fields and follows them as each is left. Planning's "Can I afford it?" is one too. `RateInput` and `RateText` as Loans asks. **Other places.** `pages.go`: `debt.Views` as in section 4, and `loans.Copy` and `credit.Copy` in the bundle although they have no address. Menu: "Debt" instead of "Debt payoff". Accounts: `open=transfer` reads `amount`. Loans and Credit: the head has "Pay" in Plan and no main button in their views; "Add debt" is under "More". Design language: the address words `extra` and `amount`. Widgets and Werks: nothing is missing.
