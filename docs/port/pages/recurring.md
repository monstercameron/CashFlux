# Bills and subscriptions: what the pages do today

Routes `/recurring`, `/bills` and `/subscriptions`. All three show the same page; `/subscriptions` opens
its list of items on "Subscriptions", and `/bills` differs in nothing a person can see. This is the
baseline for the port: everything here must still be possible afterwards, or be listed as dropped in the
design.

## Purpose

Answers three questions: what is due and when, whether the cash lasts until the next income, and what the
household pays again and again. Items are added, paid, paused and cancelled here, and the app proposes
repeating charges it found among the transactions.

## What the page depends on

- **The recurring items**: name, amount (negative is paid, positive comes in), cadence (weekly to yearly;
  daily exists in older data), next due date, account, category, and how it is paid:
  - *Auto*: the app books it on the due date. Needs an account.
  - *Watching*: the biller collects it; the app looks for the transaction.
  - *Manual*: somebody pays and says so.
- **Accounts**: cash and savings for the forecast; a debt with a due day and a minimum payment is a bill
  too. When an item pays the same amount on the same day, the two are shown as one.
- **Transactions**: a due date is paid when somebody marked it, the app booked it or a transaction matched
  it. Repeating charges, price changes and cancelled subscriptions are found among them.
- **Budgets**: whether a bill still fits the budget of its category.
- **Exchange rates**: totals are in the household's currency.
- The page is about the whole household; "Viewing as" changes nothing.

There are no route parameters. Adding, editing, detection preferences and the pay schedule open as
dialogs, also from other pages.

## Sections, top to bottom

1. **Payday check-in** (dismissible for the pay cycle): bills until the next paycheck with "mark planned",
   the lowest balance on the way against the amount to keep, accounts that run thin with "move money".
2. **This month's rhythm**: a line of the cash over the pay cycle with what comes in and goes out on it, and
   one sentence: runs out, tightest day, or no tight spot. Beside it net, in and out by month. Without income
   it asks for a paycheck.
3. **Overdue**, only when there is something: count and total, one row for each with "mark paid".
4. **Waiting for your review**: repeating charges the app found, with the evidence in a sentence ("4 payments,
   monthly around the 7th, about $15.99, last Mar 7") and the transactions behind it. *Confirm* makes an item,
   *not recurring* hides it for good, *also file these automatically* adds a categorising rule. A link leads to
   weaker signals. With an OpenAI key, "look deeper" asks the AI about unclear patterns; its answers are checked
   against the transactions before they are shown.
5. **Up next**: everything due in the next 45 days as a list by month (12 rows, then "show all"), or as a month
   calendar with amounts, paid and missed days and the projected balance of each day. A row shows date, name,
   how it is paid, the debt it pays, whether it fits its budget, the amount, "mark paid" and a menu with
   "negotiate".
6. **Calendar**: a second month calendar of the same due dates, without income or balances.
7. **The lineup**: all items, filtered (all, bills, subscriptions, income) and sorted (size, next date, name,
   trend), with a total by month and year. A row shows its share, name, how it is paid, account, a price that
   rises, cadence, next date and amount by month. Cancelled items sit in a fold below.
8. **Worth a look**: subscriptions that charge after they were cancelled ("add a to-do"), items without a
   payment for two periods ("pause it"), and prices that rose ("accept", raise the budget with it, or make a task
   to cancel or downgrade).
9. **Tools**: add, post due (with a count), detection preferences, smart pay schedule, formulas over these
   figures, download as CSV.

## Actions

| Action | Rules |
| --- | --- |
| Add, edit | Name, out or in, amount in the account's currency, cadence, account, category, next due date (today when empty), auto, watching. A quarterly or yearly bill can have a goal that saves for it. Saving is refused when somebody else changed the item meanwhile. |
| Delete | Asks first. Booked transactions stay; the savings goal and price reminders of the item go. |
| Pause, resume | A paused item is never due and in no total. |
| Mark paid | Books a transaction dated today, or a transfer when the item pays a debt. Once per due date, however often it is pressed. A minimum payment opens the transfer form instead. |
| Post due | Books what is due by today for the *auto* items. The app also does this when it opens. |
| Cancel, keep watching | Remembers the day; the item stays, and later charges are reported. Can be taken back. |
| Confirm a finding | Creates an item, matches the charges it was found from, and the next one falls after the last seen. |
| Not recurring, show again | Hides a finding, or brings it back (in detection preferences). |
| Accept a price | The new amount; optionally raises the budget by the difference for its period. |
| Question a price | A task that is done by itself when the old price is charged again. |
| Smart pay schedule | From a known payday and a frequency, puts every bill that is paid by hand on a payday before its due date so that paychecks carry even loads, and lists due dates worth moving at the biller. It changes only the dates shown. |
| Detection preferences | Categories and kinds of accounts to leave out, weaker signals, hidden findings. |
| Row menu | Edit, transactions of the item, budget, account, pause, cancel, copy the formula name, delete. |
| Negotiate | Opens a new task with points for the call. |

## States

- **Loading**: forecast, overdue and up next at once; findings and lineup about 0.3 seconds later.
- **Empty**: "nothing scheduled ahead" and "nothing here yet", and the forecast asks for an income.
- **Exchange rate missing**: the amount says "not ready", and so does every total it belongs to.
- **Read-only member**: sees everything; saving is refused with a message. The buttons are not hidden.

## Links

`/transactions` with account and text, `/budgets` with the budget in view, `/accounts`, `/settings`.

## Remembered

- With the dataset: what is marked as paid, confirmed names, ignored names, cancellations, the pay schedule
  (`cashflux:bills-smart`), and in the settings the hidden findings (`cashflux:rhythm-detect-pins`).
- On the device: list or calendar, the dismissed check-in. Filter and order of the lineup are forgotten.

## Defects and confusing behaviour

Fixed with the move to the kernel: a bill booked twice by two devices, an automatic payment on top of a
payment made by hand, months that lost their last day (#524, #525, #526).

Fixed in the kernel's page query, and gone from the screen when it uses it (#533, #534, #535):

- The forecast left out overdue bills and minimum payments of debts, and still counted bills that were paid
  early. Its cash included transactions dated in the future, and was 0 when it could not be worked out.
- Paused items were part of the totals. Months were worked out with a truncating division, so twelve of
  them were not a year. A daily item counted as a monthly one.
- Charges in a currency without a rate were skipped without a word, and prices in another currency were
  compared and labelled in the household's.

Left for the new page:

- Two calendars and a list show the same due dates.
- The same figure has several names: rhythm, tideline, cushion, lineup, Smart, Smart+.
- "Bills" in the lineup are only items that pay a debt, so rent is not one of them.
- A charge that comes every four weeks or twice a year becomes a monthly or quarterly item, because an
  item cannot have that cadence. The page says "detected every 4 weeks, tracked as monthly".
- The check-in and the forecast can disagree: they use different stretches of time and different balances.
- CSV has only what is up next, and writes every amount with the decimals of the household's currency.

## What the kernel offers

`host.Recurring.Page(ctx, View{From, To})` answers all of the page in one reading: items with month, year
and share, totals by kind, what is overdue, how many are to post, a forecast with every event and the balance of
every day, the due dates between two days (this month when both are empty) with what is still to pay and to
come, and a review: findings with their evidence, price changes with the budget they affect, cancelled
subscriptions that still charge, and items that stopped. Every total names the currencies it had to leave
out. The commands are the actions above; `docs/adr/kernel-api/recurring.txt` lists them.

Not there yet: whether a bill fits its budget, and the smart pay schedule with the check-in. Say in the design
whether the page keeps them and what it needs.
