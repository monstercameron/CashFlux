# Loans

Baseline: [pages/loans.md](../pages/loans.md). Issues: #477 (page), #478 (phone). Shared parts: [KIT.md](../KIT.md). It is the view `/debt?view=loans` of [Debt](debt.md), which owns the head, the switch between views and the drawer of one debt, as for [Credit habits](credit.md).

## 1. Question and kind
**When is this loan paid off, and what would paying more save?** A **plan**. On an ordinary day the first sentence is enough: a month and what the interest still costs. On a bad day a payment does not even cover the interest, or money is left to pay when the term ends, and the page says so first.

People look a few times a year: after a raise, before a big extra payment, when a letter from the lender comes. So nothing here is a weekly button. The one thing to play with, "pay more each month", is on the screen without a press, and its result stands above the control, where no thumb and no keypad covers it. The loan's details are entered once, in a drawer. With several loans the view starts with a list.
**In what order** to pay several debts, one extra amount for all of them, and combining debts belong to the view Plan.

## 2. The answer
From `Page.Answer`. Drawn with `design.OpeningPart`, under the switch.

| `Case` | Sentences |
| --- | --- |
| **One loan** `Ends` | Car loan is paid off in **May 2029**. Until then it costs **$1,520** in interest. |
| `Ends`, no interest | Family loan is paid off in **April 2029**. It costs no interest. |
| `NeverEnds` | At $140 a month, Student loan is **never paid off**. The interest alone is $142.77 a month. |
| `NeedsRate` | Add the interest rate of Family loan to see when it is paid off. |
| `NeedsPayment` | Add what you pay each month for Family loan to see when it is paid off. |
| `PaidOff`; `InFavor` | Car loan is **paid off**. / Car loan is **paid off**, with $50 in your favor. |
| `Unknown` | The balance of Car loan cannot be worked out, so there is no date. |
| **Several loans** `AllEnd` | Your last loan is paid off in **August 2043**. Until then your 4 loans cost **$89,630** in interest. |
| `SomeEnd`: details are missing, or one never ends | 3 of your 4 loans are paid off by **August 2043**. Until then they cost **$82,626** in interest. |
| `NoneEnd` | Add what is missing to see when your loans are paid off. |
| `AllPaidOff` | Your loans are **paid off**. |
| A currency has no rate (several loans only) | … That leaves out interest in CHF, which has no exchange rate. |
| No loans | No answer. The empty view speaks. |

"never paid off" is Bad, "paid off" Good, all else Plain. Amounts of the future are whole (`design.Whole`), the interest beside a payment is exact (`AmountText`). An estimate says so once, under the details.

**Links**: "All loans", first, when the address names a loan and there are others. "Add details" → `edit=<id>` for `NeedsRate` and `NeedsPayment`; only with `CanEdit`.

**Attention**, from `Page.Concerns`, worst first, only with `CanEdit`. In the list `WrongBalance`, `OldBalance` and `LeftAtTerm` stand on the row instead, and several `LeftAtTerm` make one sentence: "The terms of 3 loans end before they are paid off. Ask your lenders what happens then.", with "See the first one"

| Kind | Text | Action |
| --- | --- | --- |
| `Page.Late`, red, before all others and for view-only members too: a payment that Bills calls late | Student loan payment of $320 was due Dec 5; without a bill, $320 on Student loan was due Dec 5. On its row: Late: $320 was due Dec 5. | Record payment, or Pay without a bill, as on Debt; view-only: Open |
| `StaysOpen`, red, in the list | At $140 a month, Student loan is never paid off. | See loan: `account=<id>` |
| `LeftAtTerm`, amber | Car loan ends in March 2029, with about $971 still to pay. Ask your lender what happens then. | See details: `edit=<id>` |
| `EndsEarly`, amber: a mortgage ends over a year before its term and nobody said what the payment includes | Mortgage seems to end 6 years early. If the $1,480 includes taxes or insurance, enter how much. | Check payment: `edit=<id>` |
| `WrongBalance`, amber: booked payments took off their interest too (#561) | Payments on Car loan took off their interest too, about $84, so you owe more than it says here. Enter the balance your lender gives. | Update balance: `/accounts?confirm=<id>` |
| `OldBalance`, amber | The balance of Car loan needs confirming. That was last done on Nov 2, so these figures may be off. | Update balance: `/accounts?confirm=<id>` |

## 3. Wireframes
360 px: several loans; one loan; the same, further down. The part above the line belongs to Debt.
```
┌────────────────────────────────┐ ┌────────────────────────────────┐ ┌────────────────────────────────┐
│ CashFlux                     🔔│ │ Debt                 More ˅ [+]│ │ ┌ Interest by year ──────────┐ │
│ Debt                 More ˅ [+]│ │ ( Plan | Loans | Cards )       │ │ │ with $100 more a month     │ │
│ ( Plan | Loans | Cards )       │ ├────────────────────────────────┤ │ │                  $1,294.19 │ │
├────────────────────────────────┤ │ Car loan is paid off in        │ │ │ ˅ 2027             $941.16 │ │
│ Your last loan is paid off in  │ │ May 2029. Until then it costs  │ │ │   $8,501.16 left at the end│ │
│ August 2043. Until then your   │ │ $1,520 in interest.            │ │ │ January             $99.90 │ │
│ 4 loans cost $89,630 in        │ │ All loans                      │ │ │ $620.10 off the loan       │ │
│ interest.                      │ │ ┌ Pay more each month ───────┐ │ │ │ $15,579.90 left            │ │
│ ┌ You still owe  $266,430.00 ┐ │ │ │ With $100 more a month it  │ │ │ │ February            $96.08 │ │
│ │ Family loan      $5,600.00 │ │ │ │ is paid off in January     │ │ │ │ …                          │ │
│ │ Paid off in April 2029     │ │ │ │ 2029, 4 months sooner, and │ │ │ │ › 2028             $351.72 │ │
│ │ No interest                │ │ │ │ costs $225 less interest.  │ │ │ │   $212.88 left at the end  │ │
│ ├────────────────────────────┤ │ │ │ You pay $720 a month       │ │ │ │ › 2029               $1.31 │ │
│ │ Car loan        $16,200.00 │ │ │ │ instead of $620.           │ │ │ │   Paid off in January      │ │
│ │ Paid off in May 2029       │ │ │ │ On top of $620      + $100 │ │ │ └────────────────────────────┘ │
│ │ $1,520 interest to go      │ │ │ │ ────────●───────────────── │ │ │ ┌ Details ────────────  Edit ┐ │
│ ├────────────────────────────┤ │ │ │ Another amount             │ │ │ │ You owe         $16,200.00 │ │
│ │ Student loan    $31,150.00 │ │ │ │ ┌──────────────┐           │ │ │ │ Last confirmed       Dec 3 │ │
│ │ Paid off in July 2034      │ │ │ │ │ $ 100.00     │ Pay extra │ │ │ │ Interest per year     7.4% │ │
│ │ $7,004 interest to go      │ │ │ │ └──────────────┘           │ │ │ │ You pay each month    $620 │ │
│ ├────────────────────────────┤ │ │ │ Half every two weeks ends  │ │ │ │ Payments left           29 │ │
│ │ Mortgage       $213,480.00 │ │ │ │ it 2 months sooner.    Try │ │ │ │ Still to pay    $17,719.67 │ │
│ │ Paid off in August 2043    │ │ │ └────────────────────────────┘ │ │ │ Worked out from the balance│ │
│ │ $81,107 interest to go     │ │ │ ┌ What you still owe ────────┐ │ │ │ of today, …                │ │
│ └────────────────────────────┘ │ │ │ (two lines falling to zero)│ │ │ └────────────────────────────┘ │
│ › Paid off (1)                 │ │ └────────────────────────────┘ │ │                                │
└────────────────────────────────┘ └────────────────────────────────┘ └────────────────────────────────┘
```
From 56.25 rem one loan has two columns: at the left what to play with and what it does, at the right the years and the details. The list of loans stays one column. Between 48 and 56.25 rem there is one column, and the slider and the field stand side by side.
```
│ Debt                                             Whose [Everyone ˅]  More ˅   [Add debt] │
│ ( Plan | Loans | Cards )                                                                 │
│ Car loan is paid off in May 2029. Until then it costs $1,520 in interest.                │
│ All loans                                                                                │
│ ┌ Pay more each month ─────────────────────────┐ ┌ Interest by year ───────── $1,294.19 ┐ │
│ │ With $100 more a month it is paid off in     │ │ ˅ 2027                       $941.16 │ │
│ │ January 2029, 4 months sooner, and costs …   │ │   January                     $99.90 │ │
│ │ You pay $720 a month instead of $620.        │ │   $620.10 off the loan  $15,579.90 … │ │
│ │ On top of $620 ───●────────────── + $100     │ │ › 2028                       $351.72 │ │
│ │ Another amount [$ 100.00 ]       [Pay extra] │ │ › 2029                         $1.31 │ │
│ ├ What you still owe ──────────────────────────┤ ├ Details ─────────────────────── Edit ┤ │
│ │ (a full line at $620, a dashed one at $720)  │ │ You owe                   $16,200.00 │ │
```

## 4. Parts
`View(ctx, rc, area)` returns the parts below in this order, from one `design.ReadBy` on `loans.View{MemberID, AccountID, Extra}`, taken from the address. With one loan `Page.Loan` is there without an `account`; otherwise it is there when the address names one.

| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Answer, links, attention | `design.OpeningPart` | `Answer`, `Concerns` | section 2 |
| Loans, when `Page.Loan` is nil | `design.Rows`, `Title` "You still owe", `Total`; `Groups`: the loans, without a heading if the shared part allows it, then "Paid off", folded. `Title` the name, `Href` the loan; `Facts` by state below; `Total` what is owed, Plain, in the loan's currency | `Page.Loans`, in the order they end; problems first | `?view=loans&account=<id>` |
| Pay more each month | `widgets.Panel`, `HeadingLevel` 2. Result: `h.P`, `aria-live` polite, set by `design.Say`, changing while the thumb moves. `kit.Slider`: `Value` is the place in `Loan.Stops`, `Step` 1, `Format` writes that stop's amount, so no amount is ever a float. `kit.CurrencyField` "Another amount" on the same choice, above the slider and empty ("Such as 75") while there is nothing extra. "Pay extra" `kit.Outline`, once there is an amount and with `CanPay` | `Loan.Stops` holds the result of every stop, so moving asks nothing; a typed amount is `Loan.Chosen` | releasing the thumb or leaving the field replaces `extra`; "Pay extra" → `/accounts?open=transfer&to=<id>&amount=<extra>` |
| Half every two weeks | a line in the same panel with "Try" (`kit.Ghost`), only if it saves something | `Loan.TwoWeeks` | sets `extra` to `TwoWeeks.Extra` |
| What you still owe | `widgets.Panel` with `design.Trend`: `Past` with today's payment, `Name` "$620 a month"; `Other` with the extra, `OtherName` "$720 a month" | `Loan.Owed`, `Loan.OwedFaster` | "Show data" |
| Interest by year | `design.Rows` with `Groups`, `OnFold`, `Total`. A year: `Note` what is left at its end, `Total` its interest. A month: `Facts` "$620.10 off the loan", "$15,579.90 left"; `Total` its interest. The first year is open. The edge always shows interest, so a column never changes its meaning. Months are given to `Rows` only for open years | `Loan.Years`: the schedule with the extra, if there is one, and the title says so | |
| Details | `widgets.Panel`, `widgets.Descriptions` `Inline`, only what is known; below it one muted line on how the figures are worked out | `Loan.Facts` | "Edit" → `edit=<id>`; "Last confirmed" links to `/accounts?confirm=<id>` |
| Form | `design.Drawer` on `edit`, `design.Editor` | `area.Form` | `SetTerms` |

**A row's facts**: `Ends` "Paid off in May 2029", "$1,520 interest to go" (or "No interest"). `NeverEnds` "Never paid off at $140 a month", Bad. `NeedsRate` "Interest rate missing", `NeedsPayment` "Payment missing", Watch. `Unknown` "The balance cannot be worked out" and no amount. `InFavor` "$50 in your favor". An old balance adds "Last confirmed Nov 2", Watch. `LeftAtTerm` adds "Its term ends in July 2029, with about $10,616 still to pay", Watch. `WrongBalance` takes the place of an old balance, because a new balance settles both, and stands on the row as "You owe about $84 more than this" with "Update balance", so the list opens with its picture and not with warnings. A loan left out of the household's totals says "Not in your totals" and counts neither in the total nor in the answer.

**The result**, by `Stop.Effect`: `Sooner`, the usual one; `Cheaper` "in the same month, and costs $3 less interest"; `EndsNow`, for a loan that never ends otherwise, "With $60 more a month it is paid off in October 2049."; `Still` "Even with $1 more a month it is never paid off."; no interest: without the last part. With nothing chosen: "See what paying a little more would save."

**The form**, "Loan details": Interest per year, help "Enter 0 if there is none."; What you pay each month; Taxes and insurance in it (mortgages; help "They do not pay off the loan."); Payment day; First payment; Number of payments, help "A 30-year mortgage has 360." Everything may stay empty. Saving says "Loan details saved", with Undo.

### The pictures
They take the place of the panels "Pay more each month" and "What you still owe" and of the two columns above.

- **All loans**: `design.Showpiece` with `design.WaysPicture` between the answer and the list: each loan on its way to the day it is gone, on one line of time. The title names the one that is gone first. "Never paid off" is red and has no end. At most eight are drawn; the note counts the others, and those whose end cannot be worked out. Pressing a loan opens it.
- **One loan**: `design.Showpiece` with `design.WhatIf`, the field and "Pay extra" above `design.BandsPicture`: what is left until the end, from `Stop.Balances`, so that it follows the thumb. A dotted line, "As now", keeps the way without the extra. The title is the interest in the next payment (`Loan.Next`), which is the reason why the balance falls slowly. A loan that never ends says so in the title, and an empty view asks for a larger amount.
- **Details** stand in a sheet, `details=<id>`, opened by a link under the answer; "Edit" puts the form in its place. A loan that has nothing to draw shows them on the page.

## 5. States
- **Loading**: `design.Load`, `Lines` 6. Another loan, member or amount keeps what is there until the new figures are in; a new answer is announced once. **Failed**: "Try again"; the head and the switch of Debt keep working.
- **Empty**: `widgets.EmptyState` "No loans yet", "Add account" → `/accounts?open=new`. A member without loans: "Jonas has no loans", "Show everyone".
- **Read-only**: no "Edit", "Add details" or "Pay extra", and no attention but late payments. The slider works: it changes nothing.
- **Conflict**: the form keeps what was typed and offers "Use mine" and "Use theirs". **Unknown `account`**, or one that is not a loan: `design.Gone`, whose button leads to all loans. An `extra` that cannot be read counts as none.
- **Partial**: `NeedsRate`, `NeedsPayment`, `Unknown`: the answer and the details stay, the panels that need figures are left out. Paid off: only the details.
- **No payment recorded**, but term and first payment known: the payment is worked out from them, and the details say "About $806, worked out from the term".

## 6. What moved, merged or went away
| Before | Now |
| --- | --- |
| A card for each loan with everything in it | A list, and one loan with room to read. With a single loan the list never appears |
| Modeled payment beside "Recorded min" | What is really paid decides. The term is used only without a payment, and to say what is left when it ends (#559) |
| Term, saved while typing, filled with 60 or 360 | The form, with the first payment beside it. Nothing is guessed |
| Total interest, payoff date; total paid, payments left | The answer; the details |
| "These figures are missing…", "rest on…" | The answer asks for what is missing. Old balances are an attention, by the same rule as on Accounts (#560) |
| Extra per month; before and after; savings tiles | **Merged** into two sentences: what it saves and what it costs each month. The list "Unchanged" goes: nothing suggests otherwise |
| Table of all payments: number, month, payment, principal, interest, balance; one open at a time, remembered | Years that open to months, as #478 asks. The number is dropped; the payment is one figure in the details with the last one beside it |
| Kind and rate at the name | Details |
| Debt: "Paying every two weeks" for any debt | **Moved here**, for the loan in view, because it is a way of paying more. It cannot be compared for a card, which has no fixed payment |
| Debt: combine debts, payoff order, calculator for a debt that is not in the app | The view Plan |
| Link "Manage loans" | "Update balance", "Edit" and "Pay extra", each at its place |
| `/loans` | leads to `/debt?view=loans` |

## 7. Addresses and keys
`/debt?view=loans` with `member=<id>`, `account=<id>` for one loan, `extra=<amount>` in the loan's currency, such as `100` or `51.67`, and `edit=<id>` for the form. Opening a loan or the form adds to the history, so Back returns to the list; `extra` replaces the entry. Leaving a loan drops `extra`. `account` rather than `open`, because this is the whole view for one account and `open` is Debt's drawer, which should link here with "See this loan".

A loan opens with the focus on "All loans", and going back puts it on the loan's name. The slider takes the arrow keys, Home and End, and says "$100". Years fold with ← and →, as in every list. The form starts in the first empty field that is needed. No keys of its own.

Phone: the result, slider and field together are about 260 px high, so they stay in view above the keypad. Buttons and thumb are 44 px. Long names wrap; amounts stay at the edge.

## 8. Copy
`internal/webui/pages/loans/copy.go`; keys start with `web.loans.`; plural forms are written one / other. `{month}` is `design.Month`, `{day}` is `design.Day`.

| About | Key and text |
| --- | --- |
| answer, one loan | `answer.ends` {loan} is paid off in {month}.<br>`answer.costs` Until then it costs {interest} in interest.<br>`answer.free` It costs no interest.<br>`answer.never` At {payment} a month, {loan} is {never}.<br>`answer.never.word` never paid off<br>`answer.neverWhy` The interest alone is {interest} a month.<br>`answer.needsRate` Add the interest rate of {loan} to see when it is paid off.<br>`answer.needsPayment` Add what you pay each month for {loan} to see when it is paid off.<br>`answer.done` {loan} is {done}.<br>`answer.done.word` paid off<br>`answer.favor` {loan} is {done}, with {amount} in your favor.<br>`answer.unknown` The balance of {loan} cannot be worked out, so there is no date. |
| answer, several | `answer.all` Your last loan is paid off in {month}.<br>`answer.all.costs` Until then your {count} loan costs {interest} in interest. / Until then your {count} loans cost {interest} in interest.<br>`answer.all.free` They cost no interest.<br>`answer.some` {known} of your {count} loan is paid off by {month}. / {known} of your {count} loans are paid off by {month}.<br>`answer.some.costs` Until then they cost {interest} in interest.<br>`answer.none` Add what is missing to see when your loans are paid off.<br>`answer.allDone` Your loans are {done}.<br>`answer.partial` That leaves out interest in {currencies}, which has no exchange rate.<br>`all` All loans<br>`add` Add details |
| attention | `need.never` At {payment} a month, {loan} is never paid off.<br>`need.left` {loan} ends in {month}, with about {amount} still to pay. Ask your lender what happens then.<br>`need.early` {loan} seems to end {span} early. If the {payment} includes taxes or insurance, enter how much.<br>`need.wrong` Payments on {loan} took off their interest too, about {amount}, so you owe more than it says here. Enter the balance your lender gives.<br>`need.old` The balance of {loan} needs confirming. That was last done on {day}, so these figures may be off.<br>`need.unconfirmed` The balance of {loan} needs confirming. That was never done, so these figures may be off.<br>`act.see` See loan<br>`act.details` See details<br>`act.payment` Check payment<br>`act.balance` Update balance |
| list | `owed` You still owe<br>`row.ends` Paid off in {month}<br>`row.interest` {interest} interest to go<br>`row.free` No interest<br>`row.never` Never paid off at {payment} a month<br>`row.needsRate` Interest rate missing<br>`row.needsPayment` Payment missing<br>`row.unknown` The balance cannot be worked out<br>`row.favor` {amount} in your favor<br>`row.old` Last confirmed {day}<br>`row.unconfirmed` Never confirmed<br>`row.leftOut` Not in your totals<br>`done` Paid off |
| paying more | `more` Pay more each month<br>`more.start` See what paying a little more would save.<br>`more.sooner` With {extra} more a month it is paid off in {month}, {span} sooner, and costs {saved} less interest.<br>`more.soonerFree` With {extra} more a month it is paid off in {month}, {span} sooner.<br>`more.cheaper` With {extra} more a month it is paid off in the same month, and costs {saved} less interest.<br>`more.same` With {extra} more a month it is paid off in the same month.<br>`more.ends` With {extra} more a month it is paid off in {month}.<br>`more.still` Even with {extra} more a month it is never paid off.<br>`more.pay` You pay {new} a month instead of {old}.<br>`more.slider` On top of {payment}<br>`more.extra` + {extra}<br>`more.other` Another amount ({currency})<br>`more.do` Pay extra<br>`more.weeks` Paying half, {half}, every two weeks ends it {span} sooner and saves {saved}. That is {more} more a year. Ask your lender first.<br>`more.weeks.cheaper` Paying half, {half}, every two weeks saves {saved}. That is {more} more a year. Ask your lender first.<br>`more.try` Try<br>`span.months` {count} month / {count} months<br>`span.years` {count} year / {count} years<br>`span.both` {years} and {months} |
| chart, years | `chart` What you still owe<br>`chart.line` {payment} a month<br>`years` Interest by year<br>`years.more` Interest by year, with {extra} more a month<br>`years.left` {amount} left at the end<br>`years.done` Paid off in {month}<br>`month.off` {amount} off the loan<br>`month.left` {amount} left<br>`month.last` Last payment |
| details | `details` Details<br>`edit` Edit<br>`fact.owed` You owe<br>`fact.confirmed` Last confirmed<br>`fact.never` Never<br>`fact.kind` Kind<br>`kind.loan` Loan<br>`kind.personal_loan` Personal loan<br>`kind.mortgage` Mortgage<br>`fact.rate` Interest per year<br>`fact.payment` You pay each month<br>`fact.worked` About {amount}, worked out from the term<br>`fact.includes` Taxes and insurance in it<br>`fact.day` Payment day<br>`fact.count` Payments left<br>`fact.last` Last payment<br>`fact.total` Still to pay<br>`fact.first` First payment<br>`fact.term` Its term ends<br>`fact.lender` Lender<br>`how` Worked out from today's balance, with the same rate and payment every month. Your lender's figures can differ a little. |
| form | `form` Loan details<br>`form.rate` Interest per year<br>`form.rate.help` Enter 0 if there is none.<br>`form.payment` What you pay each month<br>`form.includes` Taxes and insurance in it<br>`form.includes.help` They do not pay off the loan.<br>`form.day` Payment day<br>`form.day.help` A day of the month, from 1 to 31.<br>`form.first` First payment<br>`form.count` Number of payments<br>`form.count.help` A 30-year mortgage has 360.<br>`form.save` Save details<br>`saved` Loan details saved |
| empty | `empty.title` No loans yet<br>`empty.text` Add a car loan, a mortgage or money you borrowed from family to see when it is paid off.<br>`empty.add` Add account<br>`empty.member` {member} has no loans<br>`empty.member.text` Loans that belong to somebody else are not shown.<br>`empty.everyone` Show everyone |

## 9. Missing
**Kernel**: the contract is [internal/kernel/loans/api.go](../../../internal/kernel/loans/api.go) (#475), and its comments are the rules. Every figure follows #559 and #560. Beyond what this document asked for it has `Stop.Interest`, `Loan.Place` (where the thumb stands for a typed amount), `Row.LeftOut` and the concern `WrongBalance`.
- **The rules.** Owed is today's balance as Accounts has it. Payment less `Includes` pays interest and loan. Without a payment it is worked out from the payments left: `Count` less those due since `First`; `Count` alone says nothing. A payment falls on the payment day, else the day of `First`, else a month from today. Stops are round amounts up to about one payment, 12 at most. Rules in #476: principal adds up to the balance, the last payment clears it, more never costs more.
- **`Includes`** is new on the account, nil while nobody said; `EndsEarly` asks only then. `Count` and `First` are `TermMonths` and `OriginationDate`, which should be the first payment. People may have typed the payments that were left into `TermMonths`: do not convert it, the form shows it beside "First payment".
- **#561**: from now on interest is booked on its own. Payments booked before stay as they are, so a loan whose balance they made too low says so (`WrongBalance`) until somebody enters the balance the lender gives.

**Shared parts**
```go
func OpeningPart(ctx context.Context, opening rx.Getter[*Opening]) h.Node // the same as Credit asks for
// RateInput is a yearly rate in percent with up to four decimals. PercentInput stops at two, but mortgages cost 6.875%. Accounts needs it too.
func RateInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) *money.Rate, set func(*T, *money.Rate)) widgets.FormField[T]
func RateText(r money.Rate) string // "7.4%", "6.875%"
```
`Rows` with `Groups` should draw no heading for a group without a `Title`. If not, the list is two `Rows`.

**Other pages.** Debt: `MemberFilter` in `Scope`, no `Opening` for this view, `loans.Copy` in the bundle, "See this loan" in the drawer of a loan, and its `Drawer` must leave `edit` to this view. Accounts: `/accounts?open=transfer` reads `amount`, as for Credit; "Number of payments" and "First payment" stay out of its form. Address words to add to the design language: `extra`, `amount`. Widgets and Werks: nothing is missing.
