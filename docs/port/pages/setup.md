# Setup: what the page does today

Route `/setup`. Not in the menu; the only link is "Open the guided setup" on Help (`help.go:171`). Neither an
empty dashboard nor a new household leads here.

Code: `internal/screens/setup.go`. Logic: `internal/setup` (`input.go` reads what was typed, `progress.go` knows
which steps are done).

## What it is for

Four steps for a new household: currency and first day of the week, monthly income, one account, members. Then a
last screen with a button to the dashboard.

## From top to bottom

1. **Welcome**: a card with two sentences, on every step.
2. **Progress**: Currency › Income › Account › Members, each with ✓ or ○. It cannot be pressed.
3. **The step**, one at a time. There is no way back, only forward.

| Step | Fields | Buttons |
| --- | --- | --- |
| Your base currency | Currency, a list of the 10 the app knows, "USD — $" (`currency.go:37`); starts at the saved one, else USD. Week starts on: Sunday (standard), Monday, Saturday | Continue |
| Your monthly income | Monthly take-home income, starts at the saved one | Continue, Skip for now |
| Add your first account | Name; type: checking (standard), savings, cash, credit card, investment, other; current balance. "You already have 3 account(s)" | Add account, Skip for now |
| Add household members | Name, with "Add member" as often as wanted; the members there are | Skip, it's just me |
| You're all set! | "Your basics are configured", or "You can finish the remaining steps any time from the setup checklist in Help" | Go to dashboard |

## What each step writes

| Step | Record | Rules |
| --- | --- | --- |
| opening the page | setting `cashflux:setup:wizardDone` = 1 | written once, read by nothing |
| 1 | `Prefs.WeekStart`, then `Settings.BaseCurrency`, then setting `cashflux:setup:currencyConfirmed` = 1 | three writes, not one; the wizard goes on once they are on disk (`setup.go:104`). A new first day of the week also moves budget periods |
| 2 | `Prefs.MonthlyIncomeMinor`, in minor units of the base currency | empty changes nothing; zero or more; not more decimals than the currency has |
| 3 | an `Account`: new id, owner the whole household, shared, class from the type, the base currency, opening balance, confirmed now; and a point in the balance history when it is not zero | name needed; balance zero or more, empty is zero. Goes on after one account |
| 4 | a `Member`: new id, name, color `#7c83ff`, no role, which counts as admin | name needed. Only an owner may do it |

What was written stays when the page is left. What was typed is lost, and so is the place: the page always opens
at step 1, also when every step is done.

**What the income is for.** Budgets use it as the month's income unless another basis was chosen
(`budgeting/income.go:18`), and the 50/30/20 plan starts from it. "Safe to spend" does not use it, though the text
says so.

## Which steps count as done (`progress.go:77`)

| Step | Done when |
| --- | --- |
| Currency | confirmed in this wizard. A household that set its currency in Settings sees it as open |
| Income | above zero |
| Account | there is at least one, archived ones included |
| Members | there are two or more |

The last screen says "all set" with currency and account. Income and members are not needed for it.
`NextIncompleteStep` and `IsFirstRun` are tested but nothing calls them.

Two more lists of first steps count other things. **Home**: account, transaction, budget, goal, until dismissed.
**Help**: currency (always done, because there is a standard one), account, transaction, budget, goal, members.

## Recorded results

Checked by plain `go test` in `internal/setup` (`input_test.go`, `progress_test.go`).

| Case | Result |
| --- | --- |
| Income "123.45" USD; "12345" JPY | 12345; 12345 |
| Income empty | saves nothing |
| Income "1.001" USD, "1.1" JPY, "-1.00", more than fits | refused, nothing saved |
| Account " Wallet ", checking, 100.01 USD | name "Wallet", asset, 10001 |
| Account "Card", credit card, 250 USD | debt, stored as **+25000**. Wrong since #530: it has to be −25000 |
| Account "Cash", no balance | 0 |
| Account without a name; "bad", "-1", "1.001" as balance; unknown currency or type | refused, nothing saved |
| Nothing there | nothing done, the next step is Currency |
| Currency confirmed, one account, one member | all needed steps done, the next open one is Income |
| One member; two members | members open; done |
| Currency not confirmed, one account | the next step is Currency |

In the browser test (`internal/screens/setup_money_wasm_test.go`): a refused amount stays in its field with a
message, and the step stays.

## States

- **Not ready**: one line. **Loading, failed to load**: none of its own.
- **Refused input**: a message under the fields; at the income it is announced, at account and member not.
- **Saving failed** in steps 1 and 2: "Budget period data could not be moved to the new calendar", whatever the
  reason. In steps 3 and 4 the raw error of the program.
- **View-only member**: sees every form; each button ends in one of those messages. Skipping works.
- **Sample data**: nothing says so. The wizard adds its account to the sample household.

## Defects

- **#530, money**: a credit card is stored as a positive amount owed, so a purchase of $50 on a card that owes $250
  shows $200.
- **#619, money**: another base currency keeps the old exchange rates and the income as a plain number: £100 become
  €127.00 instead of €117.59, and $4,000 become ¥400,000.
- **#622, money**: "Skip for now" saves the income that was typed, and a saved income cannot be removed.
- An account that is overdrawn, or a card that owes the person, cannot be entered. Loans and mortgages are missing
  from the types.
- An empty balance is saved as zero without a word.
- Step 1 can be half saved: the first day of the week without the currency.
- The preselected currency is USD wherever the person lives, and only 10 currencies can be chosen.
- No step back, no way to a step, and the position is lost on reload.
