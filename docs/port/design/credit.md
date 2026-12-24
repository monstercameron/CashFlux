# Credit habits

Baseline: [pages/credit.md](../pages/credit.md). Issues: #471 (page), #472 (phone). Shared parts: [KIT.md](../KIT.md). It is the view `/debt?view=credit` of [Debt](debt.md), which owns the head, the switch between views and the drawer of one debt.

## 1. Question and kind
**Am I using too much of my cards, and what would I have to pay?** A **plan**: each card with a bar, a mark at 30%, and the payment that gets it there. On an ordinary day the first sentence is enough. On a bad day a card is at its limit or a payment was forgotten, and the button that settles it is beside it. People come about once a month, often before a statement closes or before they ask for a loan.

**There is no score here.** The old page made up one from 0 to 100, in a ring, with words such as "Excellent" and "Fair". That is how a credit score looks, and a line below saying that it is none does not undo it. It would also be the second score beside Health (asked in #377). Percentages, amounts and payments are things a person can check on a statement. The page never says "score" about its own figures, uses no gauge, and grades nothing with words.

## 2. The answer
From `Page.Answer`. Two sentences at most. When something is not counted, that takes the place of the second one, because an incomplete figure must not look complete; the payments are in the list all the same.

| `Case` | Sentences |
| --- | --- |
| `Low`: no card above 30% | Your cards use **18%** of their limits. That is within the 30% many lenders like to see. |
| `High`, one card above 30% | Your cards use **39%** of their limits. Paying **$1,400** on Sapphire Card brings that card to 30%. |
| `High`, several | Your cards use **47%** of their limits. Paying **$2,100** in all brings every card to 30%. |
| `Nothing`: nothing owed | You owe nothing on your cards. |
| `NoLimits`: no card has a limit | You owe **$2,410** on your cards. Add their limits to see how much of them you use. |
| Second sentence: a card without a limit | Travel Card has no limit yet, so it is not counted. / 2 cards have no limit yet, so they are not counted. |
| Second sentence: no exchange rate | That leaves out cards in CHF, which have no exchange rate. |
| `NoRate`: nothing can be counted | Add an exchange rate for CHF to see how much of your limits you use. |
| `Unknown`: a balance is damaged | The balance of Sapphire Card cannot be worked out. |
| No cards | No answer. The empty view speaks (section 5). |

With `?member=` the forms ending in `.member`: "Maya's cards use …", "Maya owes …". The percentage is Good in `Low`, Bad above 100, otherwise Plain: using a card is not an error.

**Directly after it, always**: "This is not a credit score." What lenders look at besides stands in the fold at the end, so that the answer stays short on a phone.

**Link**: "Ask the assistant" → `/assistant?about=credit`.

**Attention**, from `Page.Concerns`, worst first:

| Kind | Text | Action |
| --- | --- | --- |
| `OverLimit`, red | Sapphire Card is $120 over its limit of $5,000. | Pay: `/accounts?open=transfer&to=<id>&amount=<to reach 30%>` |
| `Unpaid`, amber: the latest due date has passed, no payment was found, and something is still owed | No payment for Sapphire Card was found for Dec 5. | Pay: `/accounts?open=transfer&to=<id>` |

## 3. Wireframes
360 px. The part above the line belongs to Debt.
```
┌────────────────────────────────┐ ┌────────────────────────────────┐
│ CashFlux                     🔔│ │ (further down)                 │
│ Debt                 More ˅ [+]│ │ ┌ Payments found for ────────┐ │
│                                │ │ │ 23 of 24 due dates         │ │
│ ( Plan | Loans | Cards )       │ │ │ The last 12 months         │ │
├────────────────────────────────┤ │ │ Sapphire Card     11 of 12 │ │
│ Your cards use 39% of their    │ │ │ No payment found for Nov 5 │ │
│ limits. Travel Card has no     │ │ │          See transactions  │ │
│ limit yet, so it is not counted│ │ ├────────────────────────────┤ │
│ This is not a credit score.    │ │ │ Everyday Card     12 of 12 │ │
│ Lenders and credit bureaus …   │ │ ├────────────────────────────┤ │
│ Ask the assistant              │ │ │ Travel Card                │ │
│ ┌ How much you use ──────────┐ │ │ │ No payment day entered     │ │
│ │ Sapphire Card     58% used │ │ │ │           Add payment day  │ │
│ │ ███████│███████░░░░░░░░░░  │ │ │ └────────────────────────────┘ │
│ │ $2,900 of $5,000           │ │ │ ┌ You owe $840 less than ────┐ │
│ │ Statement closes Jan 14    │ │ │ │ on Dec 31, 2025            │ │
│ │ Pay $1,400 to reach 30%    │ │ │ │ $4k ──___                  │ │
│ │                        Pay │ │ │ │ $3k      ‾‾‾──___          │ │
│ ├────────────────────────────┤ │ │ │ $2k - - - - - - - - 30% of │ │
│ │ Everyday Card      8% used │ │ │ │                your limits │ │
│ │ ███░░░░│░░░░░░░░░░░░░░░░░  │ │ │ │ Show data                  │ │
│ │ $240 of $3,000             │ │ │ └────────────────────────────┘ │
│ ├────────────────────────────┤ │ │ ▸ What lenders look at         │
│ │ Travel Card                │ │ │                                │
│ │ You owe $85.     Add limit │ │ │                                │
│ │ No limit yet               │ │ │                                │
└────────────────────────────────┘ └────────────────────────────────┘
```

From 56.25 rem the cards take the left column, payments and the chart the right one. Between 48 and 56.25 rem there is one column, and a row has its amount and button on one line.
```
│ Debt                                          Whose [Everyone ˅]  More ˅    [Add debt] │
│ ( Plan | Loans | Cards )                                                               │
│ Your cards use 39% of their limits. Paying $1,400 on Sapphire Card brings that card to 30%.│
│ This is not a credit score.                                                            │
│ ┌ How much you use ───────────────────────────┐ ┌ Payments found for 23 of 24 dates ─┐ │
│ │ Sapphire Card                      58% used │ │ Sapphire Card             11 of 12 │ │
│ │ ██████████│█████████░░░░░░░░░░░░░           │ │ No payment found for Nov 5         │ │
│ │ $2,900 of $5,000   Statement closes Jan 14  │ │ Everyday Card             12 of 12 │ │
│ │ Pay $1,400 to reach 30%               [Pay] │ ├ You owe $840 less than … ──────────┤ │
│ │ Everyday Card                       8% used │ │ (line, and a dashed one at 30%)    │ │
│ └─────────────────────────────────────────────┘ └────────────────────────────────────┘ │
│ ▸ What lenders look at                                                                 │
```

## 4. Parts
`View(ctx, rc, area)` returns, in this order, the parts below, from one `design.ReadBy` on `?member=`. It writes nothing: a payment is recorded by the transfer form and a limit by the account form, both of Accounts.

| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Answer, link, attention | `design.OpeningPart` (section 9) | `Answer`, `Concerns`, `CanPay` | section 2 |
| Note | `widgets.Callout`, `Variant: CalloutQuiet`, `HideIcon` | | |
| How much you use | `design.Rows`, `Title`. Per card: `Title` the name; `Href` `?open=<id>`, the drawer of Debt; `Reading` "58% used"; `Meter` with `Percent`, `Marker` `Card.Target`, `MarkerText` "30% of the limit"; `Facts` "$2,900 of $5,000", and when something is to pay "Statement closes Jan 14"; `Note` "Pay $1,400 to reach 30%" | `Cards`, sorted by the kernel: most used first, then the ones that are not counted | "Pay", only when there is something to pay and `CanPay`: `/accounts?open=transfer&to=<id>&amount=1400.00` |
| Payments found | `design.Rows`, `Title` from the counts. Per card: `Reading` "11 of 12"; a quiet fact when payments were booked after the due date; `Note` "No payment found for Nov 5", Watch, or else what cannot be told, quiet | `Payments` | "See transactions" for a missing payment: `/transactions?account=<id>&from=<day>&to=<day>`. "See what came in" for money nobody explained: `/transactions?open=<id>`, or the days when there is more than one |
| Over time | `widgets.Panel`, `HeadingLevel` 2, with `design.Trend`: `Title` the change, `Past` what was owed at the end of each of the last 12 months and today, `Other` 30% of today's limits. Only cards with a limit, and a line that says so when that leaves one out | `History` | "Show data" |
| What lenders look at | `kit.Disclosure`, `Quiet`, closed; four short paragraphs (section 8) | | |

How a card reads, by `Card.State`:

| State | Reading, bar, tone | Line | Button |
| --- | --- | --- | --- |
| `Within`, up to and with 30% | 8% used, Good | | |
| `Above` 30% | 58% used, Watch | Pay $1,400 to reach 30% | Pay |
| `Over` the limit | 103% used, full bar, Bad | $120 over the limit. Pay $3,620 to reach 30% | Pay |
| `InFavor`, paid too much | 0% used, Good | fact: $500 in your favor | |
| `NoLimit` | none, no bar | You owe $85. No limit yet | Add limit: `/accounts?edit=<id>` |
| `NoRate`, limit in another currency | none, no bar | Needs an exchange rate for CHF | Add rate: `/settings?view=currencies` |
| `Unknown` | none, no bar | The balance cannot be worked out | |

A card in another currency shows its own amounts. The payment is always in the currency of the card.

### The picture
"Over time" stands first, between the answer and the list, as a `design.Showpiece` with `design.LinePicture`: what the cards owed together at the end of each month, and a second line at 30% of today's limits. Its title says how far that has moved since the first day. With fewer than two points it says that there is nothing to compare yet. The note about the credit score is the last sentence of the answer.

A card also says when it is paid next: "At least $35 due Jan 8", "Next payment due Jan 8" without a saved minimum, or "Payment found for Jan 8" (`Card.Due`, `DueLeast`, `DuePaid`).

## 5. States
- **Loading**: `design.Load`, `Lines` 6: two for the answer, four for the cards. Another member keeps what is there until the new figures are in; the new answer is announced once. **Failed**: `design.Load`, "Try again"; the head and the switch of Debt keep working.
- **Empty**: `widgets.EmptyState` "No credit cards yet", "Add a card to see how much of its limit you use.", "Add account" → `/accounts?open=new`; no note, no panels. A member without cards: "Jonas has no credit cards", "Show everyone".
- **Read-only** (`CanEdit`, `CanPay` false): no "Pay", "Add limit" or "Add payment day"; attention stays without a button, or is left out if the shared part needs one. **Conflict**: none, nothing is saved here.
- **Partial**: section 2 and the states of a card; the total never includes a card that is listed as not counted.
- **Payments**: a due date the records cannot judge is not counted, neither as paid nor as missing: the card was new, nothing was owed, or its entries start later. When no due date can be judged the title is "Payments found" and the text "No due dates to check yet", or "We can't tell for 2 due dates". Rules 14 and 15 of `docs/adr/0002-money.md` hold here: a payment booked up to five days after the due date counts and gives those days, and the page never says "late" or "on time". Money that may be a payment or a refund counts as neither; the page names it and leads to it. A card without a payment day has "No payment day entered".
- **Over time**: with fewer than two months the shared part says so. Nothing owed in all months: the panel is left out.

## 6. What moved, merged or went away
| Before | Now |
| --- | --- |
| Score from 0 to 100, ring, colour, "Excellent" to "Critical" | **Dropped.** Section 1. The formula variables `credit_*` stay in Studio, where the person sees that it is a formula |
| Points for each part, "costs 25 points", "+9 pts → 77", weights, "How it's measured & scored" | **Dropped** with the score. "What lenders look at" says in words what matters |
| Use of all cards, target, bar with a mark | The answer; the bar is on each card, where something can be done |
| Each card: use, bar, amounts, payment to reach 30% | The list, with a button to pay |
| "Best" to "Worst" | **Dropped.** The mark at 30% and the words "$120 over the limit" say it |
| What's holding your score back, How to improve | **Merged** into the row of each card, and into attention. The same advice stood there up to three times |
| On-time payments | A panel with a line for each card and the missing dates. It says "found", because the app only knows what was recorded |
| Account age | **Dropped.** CashFlux does not know when a card was opened. "What lenders look at" mentions it |
| Trend per card, last eight recorded balances | "Over time" for all cards, by month. One card: the chart in its drawer on Accounts |
| Edit limit in the row | `/accounts?edit=<id>`, from "Add limit" when it is missing. A limit changes once in years, and one form means one place for errors and Undo |
| Analyze with AI | "Ask the assistant" |
| Credit metrics, formula of the score | Studio |
| Disclaimer in small print | The note under the answer, and no score that would need it |
| Basis: base currency, rates, date | Said where it matters: currencies without a rate. The page is always about today |
| Always the whole household | `?member=`, because a credit file belongs to one person. "What lenders look at" says so |
| Short form on the Debt page | The switch between views. If Debt wants a line, it uses `Page.Answer`, without a ring |

## 7. Addresses and keys
`/debt?view=credit` with `member=<id>`, and `open=<account id>` for Debt's drawer, which leaves both in place. `/credit` leads here. Health and Reports link to `/debt?view=credit`. No keys of its own: the arrows walk through a list, Enter opens a card, Escape closes the drawer and returns the focus to its name.

A bar is read as "Sapphire Card, 58%", with "30% of the limit" as its description. Nothing depends on the colour: the words give the use, the payment and the overshoot. Touch targets and wrapping are those of `design.Rows`; long names wrap, the reading stays at the edge.

## 8. Copy
`internal/webui/pages/credit/copy.go`; keys start with `web.credit.`; plural forms are written one / other.

| About | Key and text |
| --- | --- |
| answer | `answer.use` Your cards use {percent}% of their limits.<br>`answer.low` That is within the 30% many lenders like to see.<br>`answer.payOne` Paying {amount} on {card} brings that card to 30%.<br>`answer.payAll` Paying {amount} in all brings every card to 30%.<br>`answer.nothing` You owe nothing on your cards.<br>`answer.noLimits` You owe {amount} on your cards.<br>`answer.addLimits` Add their limits to see how much of them you use.<br>`answer.skippedOne` {card} has no limit yet, so it is not counted.<br>`answer.skipped` {count} card has no limit yet, so it is not counted. / {count} cards have no limit yet, so they are not counted.<br>`answer.partial` That leaves out cards in {currencies}, which have no exchange rate.<br>`answer.noRate` Add an exchange rate for {currencies} to see how much of your limits you use.<br>`answer.unknown` The balance of {card} cannot be worked out. |
| one member | `answer.use.member` The cards of {member} use {percent}% of their limits.<br>`answer.nothing.member` {member} owes nothing on their cards.<br>`answer.noLimits.member` {member} owes {amount} on their cards. |
| note, link | `note` This is not a credit score.<br>`ask` Ask the assistant |
| attention | `need.over` {card} is {amount} over its limit of {limit}.<br>`need.unpaid` No payment for {card} was found for {day}. |
| cards | `cards` How much you use<br>`used` {percent}% used<br>`of` {owed} of {limit}<br>`marker` 30% of the limit<br>`closes` Statement closes {day}<br>`toPay` Pay {amount} to reach 30%<br>`over` {amount} over the limit. Pay {pay} to reach 30%<br>`favor` {amount} in your favor<br>`noLimit` You owe {amount}. No limit yet<br>`noLimit.nothing` No limit yet<br>`noRate` Needs an exchange rate for {currencies}<br>`unknown` The balance cannot be worked out<br>`pay` Pay<br>`addLimit` Add limit<br>`addRate` Add rate |
| payments | `paid.title` Payments found for {paid} of {count} due date / due dates<br>`paid.none` Payments found<br>`paid.months` In the last month / In the last {count} months<br>`paid.unsure` We can't tell for {count} more due date / due dates<br>`paid.onlyUnsure` We can't tell for {count} due date / due dates<br>`paid.card` {paid} of {count}<br>`paid.after` Paid for {day}, booked {count} day / days after the due date<br>`paid.afterMore` {payments} payments booked after the due date, the last one {count} day / days after {day}<br>`paid.missing` No payment found for {day}<br>`paid.missingMore` No payment found for {count} date / dates, the last on {day}<br>`paid.look` See transactions<br>`paid.noDay` No payment day entered<br>`paid.addDay` Add payment day<br>`paid.empty` No due dates to check yet |
| next due date | `due` Next payment due {day}<br>`due.today` Due today, not paid yet<br>`due.least` At least {amount} due {day}<br>`due.paid` Paid {paid}, due {day}<br>`due.marked` Marked as paid, due {day}<br>`due.booked` Nothing owed, but a payment is still recorded automatically {day} |
| what nobody can tell | `unsure` We can't tell if this was a payment or a refund: {entry} / We can't tell if these {count} were payments or refunds. The last one: {entry}<br>`unsure.entry` {name}, {amount}, {day}<br>`unsure.entry.noName` {amount}, {day}<br>`unsure.look` See what came in |
| over time | `trend.less` You owe {amount} less than on {day}<br>`trend.more` You owe {amount} more than on {day}<br>`trend.same` You owe as much as on {day}<br>`trend.owed` Owed on cards<br>`trend.target` 30% of your limits<br>`trend.note` The dashed line uses today's limits.<br>`trend.left` Cards without a limit are left out. |
| what lenders look at | `about` What lenders look at<br>`about.paid` Whether you pay on time usually matters most. CashFlux counts a due date as paid when it finds a payment for it, so a payment you did not record shows as missing. Banks can book a payment some days after you make it. CashFlux waits five days for it, and cannot tell whether it was on time.<br>`about.used` How much of your limits you use often comes next. 30% is a rule of thumb, not a limit, and lower is better. Many card companies report the balance on the statement, so a payment before it closes counts sooner.<br>`about.other` They also look at how long you have had credit, new applications and other loans. This page does not include those.<br>`about.person` A credit file belongs to one person. With more than one person in the household, choose whose cards to see. For your real score, ask your bank or a credit bureau. |
| empty | `empty.title` No credit cards yet<br>`empty.text` Add a card to see how much of its limit you use.<br>`empty.add` Add account<br>`empty.member` {member} has no credit cards<br>`empty.everyone` Show everyone |

## 9. Missing
**Kernel**, `internal/kernel/credit` (#469). One query, no commands. The figures follow #541.

```go
type API interface {
	// Page returns how the credit cards in use are used today: those of one member with the shared
	// ones, or of the whole household for an empty id.
	Page(ctx context.Context, memberID string) (Page, error)
}
// Page: Member is the name, or "" for everybody. Concerns are worst first, Cards most used first and then those
// that are not counted. Without cards, Cards is empty.
type Page struct { Today time.Time; CanEdit, CanPay bool; Member string; Answer Answer; Concerns []Concern; Cards []Card; Payments Payments; History History }
// Answer: Percent is of all cards that are counted, Pay brings every card to the target, High counts the cards above
// it, Card is the one card above it, or the one that is not counted or unknown.
type Answer struct { Case Case; Percent int; Owed, Pay kernel.Total; High, NoLimit int; Card string; Missing []string }
type Concern struct { Kind ConcernKind; AccountID, Card string; Amount, Limit, Pay money.Money; Day time.Time }
// Card: amounts are in the currency of the card and never negative. Favor is what was paid too much, Excess what is
// above the limit, Pay what leads to Target (30). Closes is the next statement day, zero when it is not known.
type Card struct { AccountID, Name string; State State; Percent, Target int; Owed, Limit, Favor, Excess, Pay money.Money; Closes time.Time; Missing []string }
type Payments struct { Months, Paid, Judged int; Cards []CardPayments }
type CardPayments struct { AccountID, Name string; HasDay bool; Paid, Judged int; Missed []Missed } // latest first
type Missed struct { Due, From, To time.Time } // From and To: the days in which a payment was looked for, both included
type History struct { Points []Point; Way Way; Change money.Money; Since time.Time; LeavesOut bool } // Way: Less, More, Same
type Point struct { Day time.Time; Owed, Target money.Money }
```

- **The rules.** Owed is what the balance is below zero at the end of today. At 30% is within the target. The percentage is rounded to the nearest whole, but a card above 30% never reads 30%, nor one above its limit 100%. The same function serves Accounts (`LimitUsed`), Health and the notifications.
- **Payments found** judges each due date of each card, over the last 12 months or as far as the records go, by the rule the credit formulas use too (#735). What somebody marked as paid in Bills counts here.

**Shared parts**
```go
// OpeningPart draws an Opening in the body of a page whose views each have an answer of their own.
func OpeningPart(ctx context.Context, opening rx.Getter[*Opening]) h.Node
```
Today only `design.Page` can draw one. Loans needs it too. The switch then stands above the answer, since it decides what the answer is about. Otherwise this package exports `Opening(ctx, rc, area) rx.Getter[*design.Opening]` for the page of Debt.

**Other pages**
- **Debt**: the word "Cards" for this view in the switch; `design.MemberFilter` in `Scope`; `design.PageOpts.Opening` left out for this view; the texts of `credit.Copy` in the bundle, beside those of Debt.
- **Accounts**: `/accounts?open=transfer` has to read `amount`, a decimal number in the currency of `to`. **Reports**: the chart of the score goes away, or becomes the use of the limits. **Health**: keeps the one score of the app; its factor "credit utilization" links here. **Assistant**: read `about=credit`, with the same `Page` and no score.
- Widgets and Werks: nothing is missing.
