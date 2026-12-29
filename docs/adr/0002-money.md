# 0002: The standard for money

Status: accepted on 2026-12-21. The owner asked for every money bug to be fixed "to the highest financial standard". This is what that means here. It binds everybody who writes, moves or reviews code that touches an amount, and it adds to the money section of [0001](0001-kernel.md).

CashFlux keeps books for a household. It is not audited accounting software and does not claim to follow GAAP or IFRS. It does keep the properties that make books trustworthy: they balance, they are exact, nothing is lost or counted twice, and every figure can be explained.

## The rules

1. **One sign.** An amount is what it does to the account: negative when money leaves or is charged, positive when it comes in. A debt has a negative balance. That holds for every account, source and form. "You owe $50" is wording, worked out from the balance at the edge.
2. **Exact.** Amounts are whole minor units with their currency, which has 0, 2 or 3 decimals. Rates and percentages are `money.Rate`, read as the decimal number somebody typed. Nothing that ends up in an amount, a comparison of amounts or a decision about money passes through `float64`. What a person types, imports or exports comes back as the same number.
3. **Rounded once, and on purpose.** Work out the exact result, round it once at the end, half away from zero, unless a rule outside the app says otherwise; then name that rule in the comment. A schedule rounds each step as a statement does, carries the rounded balance on, and the last payment takes up the difference.
4. **Nothing appears or disappears.** The parts of a split, a pledge, an allocation or a settlement add up to the whole, to the cent. A transfer changes two accounts in one commit, and between accounts of one currency it changes no total. A fee or a difference in the exchange is an entry of its own.
5. **The books tie out.** Opening balance plus entries is the closing balance. The accounts add up to net worth. The rows of a report add up to its total, and the same figure on two pages comes from one function.
6. **Never silently.** A missing exchange rate, an overflow, an entry that cannot be read or an account that is left out is returned and shown. It is never 0, never 1, and never a row that is just not there.
7. **Once.** Pressing twice, trying again after a failure, importing the same file again, or a second device doing the same thing books it once. Ids follow from what is booked wherever two devices can book the same thing.
8. **The right day.** An entry belongs to the calendar day of the household. Planned entries are not in today's balance. Periods include both their first and last day, and every day belongs to exactly one period.
9. **Checked balances stay.** What was matched with a statement does not change behind a person's back. Changing or deleting such an entry says so first, and reopens the match. This holds after a sync too: when another device changed or removed the entry, the statement is open again on every device, and Settings says why.
10. **History stays.** A correction is an entry, not an edit of the past, and it says what it corrects. Every command that changes money is in the activity list with who, when and what, and can be undone as a whole. What was booked in two currencies keeps both amounts; a new rate changes what it is worth in the total, not what was paid. The amount of a refund link is worked out from its two payments; only an amount that a person typed is stored.
11. **Repairs of saved data** keep a copy of the original first, tell the person what changed, ask where it is not certain, and do the same thing once however often they run.
12. **An estimate says so.** Forecasts, payoff plans, growth and tax figures name their assumptions, and are never added to what is known.

## Decisions about figures

Five choices between readings that both make sense. The coordinator made them on 2026-12-22, and the last on 2026-12-28, by the standard above, and the owner can still change them. The numbers go on from the rules, because the code names them.

13. **A yearly growth is what a whole year brings.** An expected return, a rise in prices and a yield (APY) are all read that way: a month grows by `(1+r)^(1/12) - 1`, never by a twelfth of `r`. The root is cut after 30 decimals (`money.Rate.Root`), and only the amounts it is used for are rounded, by rule 3. Twelve months give the yearly rate to the cent, and a test shows it on a large amount. The interest on a debt is not a growth: it is the yearly rate divided by 12, or counted by the day, as the lender does it. A page says which one it uses.
    Example: $10,000.00 at an expected 6% a year is $10,600.00 after twelve months. A twelfth of 6% each month would make it $10,616.79. A loan of $10,000.00 at 6% is charged $50.00 for its first month.
14. **A payment booked up to five days after the due date counts, and says so.** Banks post a payment later than it is made, so the records cannot show that it was late, and not that it was on time either. It reads "Paid, booked 3 days after the due date". A due date is missed only when the five days are over.
    Example: a card is due on May 15. A payment booked on May 14 reads "Paid", one booked on May 18 "Paid, booked 3 days after the due date". Without any, the due date is open until May 20 and missed from May 21.
15. **A refund is not a payment, and what cannot be told is not judged.** A transfer from an own account is a payment, and so is an expense linked to the bill. A credit that is linked to a purchase, or that comes from somebody the card had bought from for at least as much, is a refund. For any other credit the app says "we can't tell", and the due date counts neither as paid nor as missed.
    Example: three due dates, one with $50.00 from Checking, one with $50.00 back from a shop where the card had paid $80.00, and one with $50.00 from a name the card never paid. That is 1 of 2 due dates with a payment, and one we can't tell. It is not 3 of 3, and not 1 of 3.
16. **What is left out of an answer is named in it, with what it needs.** This is rule 6 for sentences: "all on track" about the goals that could be worked out sounds like all of them.
    Example: one goal in dollars is on track and one in yen has no exchange rate. The review says "1 of 1 goals on track. Not counted: Trip to Kyoto, which needs an exchange rate for JPY."
17. **A comma is read by one rule in every language** (`money.PointDecimals`). A comma that cannot stand between thousands stands before the decimals: "12,50", "1.234,56", "0,5". "1,250" is one thousand two hundred and fifty where a number has at most two decimals. Where more are possible, as with shares and dinars, "1,234" can be two numbers: English reads the thousand and says so before anything is saved, Spanish refuses it, and an exchange rate written that way is refused in every language. "1,2,3" and "12.34,56" are refused with a reason. No number is ever read as another one without a word.

## Evidence

| Claim | How it is shown |
| --- | --- |
| a formula is right | proved in Lean, and the Go code is tested against the proved model |
| something happens once, in order, on two devices | TLA+, with a broken configuration for each guard |
| the books tie out | `internal/integrity` checks rules 1, 4, 5, 7 and 9 on a whole household, in the app and in tests. `kerneltest` runs it after every test, so that a command which breaks the books fails its test, whatever the test was looking for |
| no float decides about money | the source rules of `kernelgate`, for the kernel and for every package the kernel imports for money |
| a defect is gone | a test that fails without the fix |

A proof covers the formula and a test the cases in it. Neither shows that the right formula was chosen: for that, compare with a source outside the app, such as a published loan table, a bank statement or the text of a tax rule, and name it in the test.

### Example: what a goal asks for each month

$7,500.00 are there, $80,000.00 have to be there on 1 February 2029, and somebody expects 5% a year. In March 2026 there are 35 months to go: this one and every later one that begins before the day.

- The first amount is set aside now, and the last one 34 months from now, in January 2029.
- What is there grows between two amounts, so the $7,500.00 grow for 34 months and the last amount not at all. A month grows by 1.05^(1/12) − 1, so that twelve months make 5%. The interest of each month is rounded to the cent.
- $1,901.84 a month make $80,000.04, and $1,901.83 make $79,999.68. So the goal asks for $1,901.84.
- Without growth it would ask for $72,500.00 / 35 = $2,071.43, rounded up. Growth is an estimate (rule 12), so a page that shows the one says the other.

The formula for equal payments at the end of each month gives $1,900.90: it lets the $7,500.00 grow for one month more. A twelfth of 5% for each month gives $1,898.07: that is 5.12% a year. `Least` in `internal/goalplan` works it out, `formal/lean/CashFlux/GoalAsk.lean` proves that nothing smaller is enough, and `TestTheExampleOfTheStandard` holds these figures.

## When you find a money bug

It comes before everything else you are doing. Open an issue labelled `defect` and `money` with an example in numbers: what is shown, what is right, and how you know. Fix it where the figure is worked out, not where it is shown. Look for the same mistake in the rest of the app before you close it. If data that people have saved is wrong because of it, say so in the issue and stop there: a repair follows rule 11, and the coordinator decides about it.
