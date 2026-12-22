# Loans: what the page does today

Route `/loans`, title "Loans", subtitle "Installment loan amortization and extra-payment simulation"
(`internal/screens/screens.go:155`). It is not in the menu. The same panel is a section of `/debt`, there
only while a loan exists (`debt_tiles.go:520`), with a link "Manage loans" to `/accounts`. This is the
baseline for the port (#474): everything here must still be possible afterwards, or be listed as dropped in
the design. Read from the code; nothing was run.

Code: `internal/screens/loans.go` (524 lines). Logic: `internal/loanview`, `internal/payoff/amortization.go`,
`internal/trust`, `internal/actionpreview`. Nothing is in the kernel yet.

## What it is for

For each loan: the payment, the interest and the end that follow from the balance, the rate and the term, and
what paying more every month would save.

## What the page depends on

- **Accounts** of the types loan, personal loan and mortgage that are not archived, in the order they are
  stored (`loans.go:33`, `:467`). Of each: name, type, currency, rate (none is not the same as 0), minimum
  payment, term in months, day of the last confirmed balance. Payment day, start of the loan and lender are on
  the account too, but are not used here.
- **Transactions**: the balance is the opening balance and all entries, also those dated later, without its
  sign (`loans.go:487`).
- **The base currency**, only for an account without a currency. Every loan is shown in its own currency;
  there is no total over loans and no exchange rate is used.
- **The clock of the device**, not the household's day (`loans.go:120`).
- "Viewing as" and the period of the top bar change nothing.

## One card for each loan, top to bottom

1. **Name**, a badge with the kind (Mortgage, Personal loan, Loan), the rate ("7.40% APR", or "No APR
   recorded"), and what is owed, in red.
2. **Term**, 1 to 1,200 months. Filled in from the account, else 360 for a mortgage and 60 for the others.
   Every number typed that can be read is saved on the account at once; there is no Save button and no message.
   The visible label is "Term", the one for screen readers "remaining term (months)".
3. **Four figures**: modeled payment, total interest, total paid, payoff date (month and year). Under the
   payment "Recorded min: $620.00" when the account has another one.
4. **How far to trust it**, a line that is absent when all is well: "These figures are missing the interest
   rate, so the payoff date is arithmetic over a number nobody supplied." or "These figures rest on the balance,
   the loan term, worth knowing before acting on the payoff date." Missing: rate, balance. Doubtful: a balance
   confirmed more than 60 days ago, a term that is the page's own guess.
5. **Extra per month**, an amount in the loan's currency. It is not kept anywhere.
6. **What this would change**, once there is an extra amount: total interest, months to pay off and what leaves
   the account each month, before and after, green for better and amber for worse; then "Unchanged: what you owe
   today."
7. **With extra payment**: months saved, interest saved, new payoff date, payments left.
8. **Show all 72 payments**: a table with number, month, payment, principal, interest and balance left. With an
   extra amount it is the faster schedule, and says so. Only one loan's table is open at a time, on both pages;
   it is remembered until the app is closed.

## Rules of the figures

Results of the current code, by `internal/loanview` and `internal/payoff`:

- Interest of a month: balance × rate / 12, rounded to the cent. Payment: the annuity formula over the whole
  term, rounded to the cent; at 0% the balance divided by the term, rounded up (`amortization.go:26`).
- The last payment clears the balance exactly. Interest and total are the sums of the rows.
- The first payment is dated today, the next ones each a month after the one before.
- An extra amount goes to the principal every month. Months and interest saved are never below zero.
- An extra amount has at most the decimals of the currency and is not negative.

| Example, first payment Jan 1, 2027 | Payment | Payments | Interest | Last payment |
| --- | --- | --- | --- | --- |
| $24,000.00 at 7.4%, term 72 | $413.80 | 72 | $5,793.74 | Dec 2032 |
| $24,000.00 at 7.4%, 33 left | $806.01 | 33 | $2,598.47 | Sep 2029 |
| $16,200.00 at 7.4%, $620.00 a month | $620.00 | 29, the last $359.67 | $1,519.67 | May 2029 |
| the same with $100.00 more | $720.00 | 25, the last $214.19 | $1,294.19 | Jan 2029 |
| $213,480.00 at 4.1%, $1,480.00 a month | $1,480.00 | 200, the last $66.74 | $81,106.74 | Aug 2043 |
| $5,600.00 at 0%, $200.00 a month | $200.00 | 28 | $0.00 | Apr 2029 |

The first two rows are how the page works today, the others pay a fixed amount (`AmortizeAtPayment`, which
`/debt` uses). They were worked out by a small script with the same rounding, not by the Go code.

## States

- **No loans**: "No installment loans found" and "Add a loan, personal loan, or mortgage account to see its
  amortization schedule here.", without a button. On `/debt` the section is absent.
- **Paid off, or a balance that cannot be worked out**: no figures, but "Enter a balance, APR, and term to see
  the amortization." The amount is $0.00, or a dash with the reason as a tooltip.
- **An extra amount that cannot be read**: "Enter a valid amount with up to 2 decimal places.", and no savings.
- **A term that cannot be read**: nothing is said; the figures use 60 or 360 months.
- **Read-only member**: sees everything; saving a term is refused with a message.
- **Before the app is ready**: a short note.

## Addresses, keys, memory

No parameters and no shortcuts. Only the term is stored, on the account. It counts as an edit of the account.

## Neighbours

- `/debt` answers in what order to pay debts off. It has its own extra payment for the whole plan, a calculator
  for one debt that is not in the app (balance, rate, payment, extra), "paying every two weeks" for one debt, and
  "combining these debts into one".
- `/accounts` shows payment, rate and term in a loan's row. Its form has the rate, the minimum payment, the
  payment day and the lender, but neither the term nor the day the loan began. That day has no field anywhere.

## Defects and confusing behaviour

Wrong figures, not to be copied:

- **#559** The term of the contract is used as the number of payments left, starting again every day; the payment
  that was recorded is not used; payments start today and pass over February; "every two weeks" takes 60 months.
- **#560** An overpaid loan looks like a debt; later entries count today; a missing rate counts as zero; a balance
  that was never confirmed raises no doubt; the term is saved on every key press; an empty term shows other
  figures than the saved ones; a loan that is paid off asks for its details.
- **#561** Recording a payment lowers what is owed by the whole payment, interest included. Not this page's own
  mistake, but all its figures rest on that balance.

Left for the new page:

- Payoff order, payoff calculator, "every two weeks" and this what-if are four places for one question.
- The savings say the same thing twice: once as before and after, once as tiles.
- A payment for a mortgage often includes taxes and insurance. Nothing can say so, and it would make the loan end
  too early.
- Words: amortization, APR, modeled, principal, installment.
- The table has six columns and up to 1,200 rows, on a phone too.
