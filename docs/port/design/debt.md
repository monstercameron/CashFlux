# Debt

Baseline: [pages/debt.md](../pages/debt.md). Issues: #335 (page), #336 (phone). Shared parts: [KIT.md](../KIT.md). The page has three views: **Plan**, which this document designs, [Loans](loans.md) and [Cards](credit.md). The frame around them and what a view may do in it are in section 4.

## 1. Question and kind
**What do I pay next, and when are we done?** A **plan**: the debts in the order to pay them, one amount to change, and at once what it does. On an ordinary day the first sentence is enough: a debt, an amount and a day. On a bad day the payments do not cover the interest, or somebody has $200 to spare and wants to know if it matters. People come once a month to pay, and a few times a year to change the plan. The plan is always the whole household's, because one extra amount goes through all debts. **Looking never changes it**: trying another amount or order is in the address, and is saved only with "Keep this plan".

## 2. The answer
From `Page.Answer`. The end comes first, set large. What to do until then follows in smaller text.

| `Case` | Sentences |
| --- | --- |
| `Pay`, the usual one | The 5 debts in your plan are paid off in **April 2030**. / Next, pay $290 on Sapphire Card by Jan 5, and the minimum on the others. Keep paying $1,555 a month. When a debt is gone, its payment goes to the next one. |
| `PayOff`: this payment clears it | … Next, pay $244 on Everyday Card by Jan 12. That pays it off. … |
| `Minimums`: nothing extra | The 4 debts in your plan are paid off in **April 2032**. / Keep paying $1,640 a month. When a debt is gone, its payment goes to the next one. |
| `One`: one debt in the plan | Sapphire Card is paid off in **December 2027**. / Next, pay $290 by Jan 5. Keep paying $290 a month. |
| any of these, when the minimums alone lead nowhere (`MinimumsOnly`) | With only the minimums they are never paid off. |
| `Never` | At $60 a month, Sapphire Card is **never paid off**. It takes more than $60.39 a month. / At $900 a month, your debts are **never paid off**. It takes more than $1,012 a month. |
| `NeedsRate`, `NeedsMinimum`, `NeedsDetails`: no debt has all it needs | Add the interest rate of Travel Card to see when it is paid off. / Add what is missing to see when your debts are paid off. |
| `NonePlanned`: all taken out by choice | You owe **$213,480**, and none of it is in your plan. |
| `Nothing`: nothing owed; `Unknown`: a balance is damaged | You owe **nothing**. / The balance of Sapphire Card cannot be worked out, so there is no plan. |

Without any debt there is no answer; the empty view speaks. "5 debts in your plan" becomes "your 5 debts" when no debt is outside it. A debt without a payment day has "this month" instead of "by Jan 5" (`.month`), one to pay today has "today" (`.today`), and one whose day has passed "due since Dec 5" (`.passed`). What was already paid for a due date counts, so after paying the sentence moves to the next one. "never paid off" is Bad, "nothing" Good, the rest Plain. The answer is about the saved plan, also while another one is tried. **Attention**, from `Page.Concerns`, holds the payments that are late (`Page.Late`), first and for view-only members too, and then, only with `CanEdit`, debts that grow. The other concerns stand on the row of their debt, with the button that settles them, so that the plan is not three notices away:

| Kind | Text | Action |
| --- | --- | --- |
| `Page.Late`, red: a payment that Bills calls late (`kernelread.LateOf`), also on a debt outside the plan. At the top, on the row and in the drawer | Student loan payment of $320 was due Dec 5; without a bill, $320 on Student loan was due Dec 5. On the row: Late: $320 was due Dec 5. What can still be booked, or came in partly, is not late and only says "due since". | Record payment: `/recurring?pay=<bill>&due=<day>`, or Pay: a transfer to the debt, without a bill; view-only: Open, on Bills |
| `Grows`, red: the minimum is not above the interest | Sapphire Card grows: its minimum is $60, and the interest is $60.39 a month. In its drawer it goes on with `Row.More`: "Gets more from February 2031, when Car loan is gone." At the top it does not, because the line would come and go with the slider and move the picture. | Change minimum: `/accounts?edit=<id>` |
| `WrongBalance`, on its row, amber | You owe about $166 more than this | Update balance: `/accounts?confirm=<id>` |
| `NoRate`, `NoMinimum`, `NoExchange`, on their rows | the reasons in section 4 | Add rate, Add minimum, Add exchange rate |

## 3. Wireframes
1280 px. At 360 px the same parts follow each other: answer, picture, list, order.
```
│ Debt                                                                         More ˅     [Pay] │
│ ( Plan | Loans | Cards )                                                                      │
│ The 4 debts in your plan are paid off in April 2032.                                          │
│ Keep paying $1,640 a month. When a debt is gone, its payment goes to the next one. …          │
│ ┌ Marcus's Car Loan and Priya's Car Loan are gone first, in February 2031 ───────────────┐   │
│ │ Another amount ($)      With $200 extra a month you are done in …: … sooner, with … less │   │
│ │ [ Such as 75      ]     interest.                                                        │   │
│ │ Extra a month, on top of $1,640   ──●──────────────────────────────────────────── $200   │   │
│ │ [Keep this plan] Back to your plan                                                       │   │
│ │ ▓▓▓▓▓▓▓▓▒▒▒▒░░░    one band for each debt, the last to go at the bottom                  │   │
│ └──────────────────────────────────────────────────────────────────────────────────────────┘   │
│ ┌ Pay in this order ───────────────────────────────────────────────────────────────────────┐   │
│ │ In your plan                                                          $77,437.35         │   │
│ │ Marcus's Car Loan                                                     $26,220.00         │   │
│ │ You owe about $166 more than this   Pay $620 by Jan 15                    Update balance │   │
│ └──────────────────────────────────────────────────────────────────────────────────────────┘   │
│ ┌ Where the extra goes ────────────────────────────────────────────────────────────────────┐   │
│ │ [ (●) Highest rate first ]                 [ ( ) Smallest debt first ]                   │   │
│ └──────────────────────────────────────────────────────────────────────────────────────────┘   │
```

## 4. Parts
### The frame and its views
| The frame of Debt gives, in all three views | A view draws, in this order |
| --- | --- |
| `h1` "Debt" and the title of the tab, "More", the line for viewers | Its own answer, links and attention, with `design.OpeningPart`. The answer belongs to the view, because each has its own question. The frame leaves `PageOpts.Opening` out |
| The views, above the answer: `design.Tabs`, "Plan", "Loans", "Cards", because each has content of its own. A tab is there when the household has such an account, or the address asks for it. No switch when neither is there | Panels with `HeadingLevel` 2. Its own loading, failed and empty states from its own `design.Read`; the frame knows nothing about them |
| `design.MemberFilter` in `Scope`, in Loans and Cards only | It reads `member`, `account`, `extra` and its own `<verb>=<id>` from the address, and writes only those |
| The drawer of one debt for `open=<account id>`, over any view | Links to it as `?open=<id>`, never draws it, never writes `open` or `view`. Its own drawer (`edit` in Loans) stays closed while `open` is there |
| One primary button, "Pay", in the view Plan only | No primary button outside its drawers. Buttons are `kit.Outline` or `kit.Ghost` |
| Changing the view starts it afresh: only `view` stays in the address | Texts under `web.loans.`, `web.credit.` in its own `Copy` |

**Who answers what.** What to pay next, in what order, when all of it is done, combining: Plan. One debt inside the plan: the drawer. One loan by its own terms, paying more on that loan alone, its schedule, every two weeks: Loans, which says "at $620 a month". How much of the limits is used, payments on time: Cards. Balance, rate, minimum, limit and payment day are changed on Accounts. A date in the plan and one in Loans differ once the extra, or the payment of a debt that is gone, reaches the loan; the drawer says both.

No page imports another: `internal/webui/pages.go` hands the views in. The frame reads `Frame`; each view reads its own data, only while it is shown.
```go
type Views struct{ Loans, Cards func(ctx context.Context, rc *router.Context) h.Node }
func With(area debt.API, views Views) router.PageFunc // Page(area) is the plan alone
// pages.go: debt.With(host.Debt, debt.Views{Loans: func(ctx, rc) h.Node { return loans.View(ctx, rc, host.Loans) }, Cards: …})
```

### The view Plan
| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Main action | `Main` "Pay"; `MainWhen`: `CanEdit`, there is a next payment and nothing is being tried | `Answer.Next` | `/accounts?open=transfer&to=<id>&amount=290.00` |
| More | "Add debt", "Compare one new loan" (from two debts in the plan), "Work out another debt"; viewers: only the last two | `Frame` | `/accounts?open=new`; `?open=combine`; `?open=estimate` |
| Answer | `design.OpeningPart` | `Answer`, `Concerns` | section 2 |
| The way out of debt, the showpiece | `design.Showpiece` with `design.BandsPicture`: one band for each debt, each with a colour of its own that stays when the order changes. Its title says which debt is gone first and when. `Control` is `design.WhatIf` over the places of `Stops`, and `kit.CurrencyField` "Another amount". Bands, title and sentence follow the thumb without asking the kernel, because every stop brings its `Road`. The sentence compares with the same plan without extra (`Sooner`, `Less`, `Rescues`), so that it says what the extra itself does. Below: how much of the next payment is interest | `Stops`, `Chosen`, `Road` | letting go or leaving the field replaces `extra` |
| Where the extra goes | A panel beside the list. `kit.RadioGroup`, `RadioCards`, `CardColumns` 1, `OptionsFn`; `Description` "April 2030, $5,702 interest". Left out with one debt | `Orders` | replaces `by` |
| Trying, beside the field | "Keep this plan" (primary; "Pay" is away meanwhile), "Back to your plan" (`kit.Ghost`) | `Trying`, `CanEdit` | `SetPlan`, with Undo; clears `extra` and `by` |
| The list | `design.Rows`, `Groups` with `Total`. In the plan: `Href` `?open=<id>`; `Facts` "Pay $290 by Jan 5", "24.99% a year", "Done in December 2027"; `Total` what is owed. No buttons: the next payment is the main action, the others are in the drawer | `Planned`, in the order of the plan | |
| Not in the plan | second group: `Facts` the reason (below), one button | `Outside`, largest first | `SetInPlan`, with Undo, or the link that adds what is missing |
| How this is worked out | `kit.Disclosure`, `Quiet`, closed | | |

| `Reason` | Fact | Button |
| --- | --- | --- |
| `Mortgage`; `Chosen` | Mortgages start outside the plan / You left it out | Add to plan |
| `RateMissing`, `MinimumMissing`, `BothMissing`, `ExchangeMissing` | Interest rate missing / Minimum payment missing / Rate and minimum payment missing / No exchange rate for CHF, Watch | Add rate, Add minimum, Add details, Add exchange rate |
| `Overdrawn`: cash below zero | Overdrawn | Move money: `/accounts?open=transfer&to=<id>` |
| `LeftOut` of the household's totals | Not in your totals. In no sum here either | none |

**One debt**, `?open=<id>`: `design.Drawer` with `design.Record` on `Detail`.
1. Answer: "Sapphire Card is paid off in **December 2027** with your plan. Until then it costs **$386** in interest." Outside the plan: "Mortgage is not in your plan." and why. Paid off, in favor, never, details missing: as in Loans (`answer.done`, `.favor`, `.never`, `.needsRate`). Its own concerns.
2. Main "Pay" (this debt's next payment). "Take out of plan" or "Add to plan" (`SetInPlan`), "Transactions" (`/transactions?account=<id>`). More: Edit details (`/accounts?edit=<id>`), Open account (`/accounts?open=<id>`), See bill (`/recurring?account=<id>`, with `HasBill`).
3. "Next payment", `widgets.Descriptions`, `Inline`: You owe, Next payment, Minimum, Interest in it, Interest per year. Then a link: "By its own terms: May 2029. See this loan" → `/debt?view=loans&account=<id>`, or "See card use" → `/debt?view=credit`.
4. "What it still takes", `design.Rows`, `Plain`, `Groups` by year, folded: each month what is paid, the interest and what is left (`Detail.Years`).

**One new loan**, `?open=combine`: `design.Worksheet` (section 9). Which debts (`ListInput`, those in the plan, cards ticked), Interest per year, Number of payments, Fee. Above the fields the result, with the same $1,555 a month: "Combining Sapphire Card and Car loan costs **$435 less**, the fee included. You are done in April 2030, as with your plan." Then "The new loan is $19,300 for 48 months at $452 a month. The two take $710 a month now." and the note `new.check`. **Another debt**, `?open=estimate`: You owe, Interest per year, You pay each month → "At $150 a month it is paid off in **January 2030** and costs $1,531 in interest." or "At $70 a month it is **never paid off**. It takes more than $73 a month." Neither saves anything.

## 5. States
- **Loading**: `design.Load`, `Lines` 6. Another amount or order keeps what is there until the new figures are in. **Failed**: "Try again"; head and switch keep working. **Conflict** on `SetPlan`: what was tried stays in the address, with "The plan changed meanwhile. Keep yours?". **Empty**: no switch, `widgets.EmptyState` "No debts", "Add a card or a loan to see in what order to pay and when you are done.", "Add account" → `/accounts?open=new`, and "Work out another debt". **Nothing owed**: the answer; paid-off debts are on Accounts.
- **`Never`, `NeedsDetails`, `NonePlanned`, `Unknown`**: no chart. "Your plan" stays when an extra would help: "With $50 extra a month you are done in March 2030."
- **Read-only**: everything can be tried and nothing kept: no "Pay", "Keep this plan" or buttons in rows, and no attention but late payments.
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
`internal/webui/pages/debt/copy.go` and `copy_drawer.go` are the wording; keys start with `web.debt.`, and problems of the kernel have the keys of the kernel. Sentences name the end by its month, amounts of a whole plan without cents, and payments exactly.

## 9. Built and missing
**In the picture** at most two days have words, the first debt that is gone and the end. Debts that are gone in the same month are named together. A dotted line shows the way without the extra. On a phone the names stand in a list below the picture, each with its colour and the month in which it is gone, and choosing one marks its band. The row and the drawer of a debt that takes over money say from when and from which. "Pay" in the drawer is there only for the plan the household keeps, not for one that is tried.

**Built**: the answer, the way out of debt with the slider, keeping and Undo, the list with its reasons, the two orders, one debt with its years in the drawer, one new loan, another debt, the switch and the place for the two views, the empty view, the line for viewers.

**Kernel**: the contract is `internal/kernel/debt/api.go` (#333); it wins over this document. Every figure follows #642, #644 and #645.
- **The rules.** Owed is what `balancesheet` says at the end of today. A debt needs a rate (0 is one), a minimum and an exchange rate to be in the plan; for a loan, the payment that Loans works out from its term will do. The k-th month of the plan is the k-th payment of each debt from now on, on its payment day, by the function Loans uses: until extra or freed money reaches a loan, both views name the same month. `Includes` of a mortgage (Loans) pays nothing off. The money of a month never shrinks. "Only the minimums" does not hand freed minimums on; the old page did, without saying so. Equal rates: the smaller debt first; equal debts: the higher rate; then by id. "Never" means that no order of the same money ends it.
- **Stops** are round amounts up to about half the minimums, 12 at most, with 0 and the saved extra among them. To check in #334: a higher extra never ends later or costs more in "highest rate first"; every payment adds up; the last one clears.
- **Extra and order** move from this device (`cashflux:debt:config`) to the household, with a currency and behind `kernel.EditRecords`. Today a viewer can change them.

**Shared parts**
```go
func OpeningPart(ctx context.Context, opening rx.Getter[*Opening]) h.Node // the same as Credit and Loans ask for
type WorksheetOpts[T any] struct { Start T; Fields func(*validate.TypedForm[T]) []widgets.FormField[T]; Result func(context.Context, T) ([]Sentence, error); Notes func(context.Context, T) []string }
func Worksheet[T any](ctx context.Context, o WorksheetOpts[T]) h.Node
```
A `Worksheet` is a form that saves nothing: its result stands above the fields and follows them as each is left. Planning's "Can I afford it?" is one too. `RateInput` and `RateText` as Loans asks. **Other places.** `pages.go`: `debt.Views` as in section 4, and `loans.Copy` and `credit.Copy` in the bundle although they have no address. Menu: "Debt" instead of "Debt payoff". Accounts: `open=transfer` reads `amount`. Loans and Credit: the head has "Pay" in Plan and no main button in their views; "Add debt" is under "More". Design language: the address words `extra` and `amount`. Widgets: the slider keeps empty room for marks it does not have (monstercameron/GoWebFrameWidgets#245) and is drawn in the colour for danger (monstercameron/GoWebFrameWidgets#246).
