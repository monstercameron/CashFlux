# Credit habits: what the page does today

Route `/credit`. Not in the menu; reached from Debt ("See what's driving this score, card by card"), from
Health (the step about card balances) and from a chart in Reports. In the new interface the address leads to
`/debt?view=credit`.

Code: `internal/screens/credit.go`, `credit_controller.go`. Logic: `internal/creditview`,
`internal/credithealth`. The same figures are formula variables (`internal/engineenv/creditvars.go`).

## What it is for

How the household uses its credit cards, as a score from 0 to 100 that the app makes up, the three parts of
that score, what lowers it, and what to pay to use at most 30% of each limit. Everywhere it says: "This is a
local estimate based on your data — not a FICO score or credit bureau report."

## What decides the figures

- **Cards**: accounts of the kind credit card that are not archived, of the whole household. "Viewing as"
  changes nothing (`creditview/model.go:117`). In the order in which accounts are stored.
- **Owed**: the size of the balance, whatever its sign (`credithealth/checked.go:83`). All transactions
  count, also those dated in the future (`creditview/model.go:126`).
- **Limit**: `Account.CreditLimit`, in the account's currency or another one, converted at the saved rate.
- **Use of a card**: owed / limit, to the nearest whole percent, half away from zero (`checked.go:48`).
- **Use of all cards**: owed and limits of all cards with a limit, each converted to the household's currency
  and added up. A card without a limit is in neither sum. One card that cannot be worked out makes the total
  unavailable.
- **To pay**: owed less 30% of the limit, the 30% rounded down to the cent, never below zero
  (`checked.go:54`). The same for 10% exists only as a formula variable.
- **Words for a use** (`credithealth.go:114`): up to 10% Best, 30% Good, 50% Fair, 80% Poor, above Worst. Best
  and Good are green, Fair amber, the others red.

### The score

| Part | Weight | 0 to 100 | Not counted when |
| --- | --- | --- | --- |
| Use of all cards | 55 | 100 up to 10%, falling to 70 at 30% and to 0 at 80% | never; without any limit it is 0 |
| On-time payments | 30 | months out of the last three whole ones with a payment | no card has a due day |
| Account age | 15 | average months since the balance of a card was confirmed, 84 months being 100 | no card has such a date |

- Weights of parts that do not count are shared among the others. The score is rounded down
  (`credithealth.go:704`, `checked.go:231`).
- A payment is an amount **below** zero on the card, at most five days before or after the due day in the same
  calendar month. One card is enough for the month (`credithealth.go:591`).
- Words (`credithealth.go:188`): from 80 Excellent, 60 Good, 40 Fair, 25 Needs work, below Critical. The same
  as on Health.
- What lowers it: 100 less the part, times its weight, rounded. A payment's effect: the score with that card at
  30%, less the score now (`details.go:46`).

## From top to bottom

1. **Headline**: a ring with the score, coloured from red to green, the word for it, the disclaimer, and "All
   active household credit cards. Totals use USD and your current saved exchange rates, as of Dec 22, 2026."
   A fold shows the formula of `credit_proxy`. "Credit metrics" opens a formula builder at the end of the page.
2. **Card utilization**: the use of all cards, on target or not (below 30%), a bar with a tick at 30%, why it
   matters, a fold with how it is scored. Then each card: name, percent and word, bar, "$2,100.00 of $5,000.00
   limit", "Pay $600.00 to reach 30% utilization" when that is above zero, the trend, and **Edit limit**.
   Last, how many cards have no limit.
   - **Trend**: the latest eight recorded balances of the card, oldest first, each as a bar against today's limit
     and today's rates. Fewer than two: "Not enough history yet". A record that cannot be compared stays as a
     dated line "Unavailable".
   - **Edit limit**: a number field that saves when it is left. The currency is fixed. A negative or empty
     amount, or an account whose currency changed meanwhile, is refused with one message. 0 takes the limit off.
3. **On-time payments** and **Account age**: the part's score, a bar, a word on whether it is good (from 90), why
   it matters, a fold with how it is scored, its weight and its variable. Without data they say what is missing.
4. **What's holding your score back**: the parts with the points they cost, then single cards above their limit
   or above 50%, then the number of cards without a limit. Most points first.
5. **How to improve**: for each card above 30% "Pay $600.00 on Sapphire Card to reach 30% utilization" with "+9
   pts → 77"; pay near each due date; add the missing limits. Most points first.
6. **Analyze with AI**: only when the feature SMART-A11 is on. Sends score, parts, cards with their use, and both
   lists as text to the AI and shows a few sentences. Without a key it says what is needed.

**On Debt** a short form with the ring, the word, the use of all cards, the disclaimer and a link to this page.

## Expected results

Worked out by hand from the code. The tests of `internal/credithealth` (31), `internal/creditview` (3) and
`internal/engineenv/creditvars*` (7) cover the same rules with fixed data and a fixed date.

| Case | Shown today | Right |
| --- | --- | --- |
| Sapphire Card, $2,100 owed of $5,000; paid on time 3 of 3; date 48 months back | 42%, Fair; pay $600.00; parts 54, 100, 57; score 68, Good; use costs 25 points; after paying 77 | 42%, pay $600.00 |
| The same with Everyday Card, $300 of $3,000 | 42% and 10%; together $2,400 of $8,000 is 30% | the same |
| $5,120 of $5,000 | 102%, bar full, "over its limit"; pay $3,620.00 | the same |
| $300 of $1,000 | 30%, Good, nothing to pay, but "not on target" | on target |
| Card with $500 in the person's favor, limit $1,000 | 50%, "$500.00 of $1,000.00", pay $200.00 | 0%, nothing to pay |
| Card without a limit, no due day, confirmed today | "No limit set"; score 0, Critical | no figure |
| No cards | "Add a credit-card account with a credit limit to see your utilization breakdown here.", Add account | the same |
| Past balances of $900, $700 and $400 with today's limit of $1,000 | 90%, 70%, 40%, oldest first | the same |
| A purchase of $80 on the 14th of each month, due on the 15th, never paid | on time: 100 | 0 of 3 paid |

## States

- **Loading**: none; it is worked out while drawing.
- **Empty**: above. **Accounts cannot be read**: one message instead of the page.
- **Exchange rate missing**: "Unavailable" for the card, the total and the score; other cards keep their
  figures, and a payment in the card's own currency stays when only the total fails. The lists say that facts
  are missing.
- **Transactions cannot be read**: owed, use and on-time are unavailable.
- **Read-only member**: sees everything; saving a limit is refused.

## Addresses, keys, memory

No parameters, no shortcuts, nothing remembered. The formula builder is closed on each visit.

## Defects

**Wrong figures, #541**: purchases count as payments and payments do not; one card hides a missed payment on
another; an overpaid card counts as debt; a card without a limit scores 0; confirming a balance makes the cards
"new"; the suggested payment leads to a use that is still "not on target"; planned transactions count.

**Confusing**

- Another scale beside that of Health, from 0 to 100, in a ring and with the words lenders use. The disclaimer is small print.
- A credit file belongs to a person. The page adds up the cards of everybody in the household.
- Three sets of limits for the same question: 30, 50 and 80 here, 30 and 75 on Debt
  (`uistate/financial_policy.go`), below 30 on Health.
- The same advice is there up to three times: under the card, as a cause and as a tip.
- The field for the limit is named after the id of the account for a screen reader (`credit.go:281`).
- Leaving the field saves even when nothing changed, and leaving it empty is an error.
- The days of the trend have no year, and it only has the days on which somebody recorded a balance.
- Words such as "Fair" and "Worst", and the disclaimer, cannot be translated.
