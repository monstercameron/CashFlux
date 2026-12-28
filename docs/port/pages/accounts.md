# Accounts: what the page does today

Route `/accounts`. This is the baseline for the port: everything here must still be possible afterwards, or be listed as dropped in the design.

## Purpose

Shows everything the household owns and owes: what each account holds, how fresh that number is, and what it adds up to. Balances are kept right here: by confirming them, by correcting them, and by reconciling with a statement.

## What the page depends on

- **Member**: with one member chosen, only the accounts that person owns or shares count.
- **Base currency and exchange rates**: every total is in the base currency. An account without a rate is left out, and the page says which currency is missing.
- **Freshness window** (household setting, or per account): after how many days a balance counts as old.
- **Choices per account**: leave it out of net worth, leave it out of the allocation advice.

There are no route parameters. Other places open the page with a dialog already showing (add an account, edit one, transfer).

## Sections, top to bottom

1. **Sweep suggestions**: a card per sweep rule whose source holds more than it must keep. Approve or dismiss for this period.
2. **Welcome**, only without accounts: load sample data or add the first account.
3. **Summary**: net worth, assets, debts, change this month, a six-month line, a word about how it is going. Below it available cash, number of accounts, debt compared with assets, and how many balances are fresh. Then money by how quickly it can be used, idle cash with a link to the allocation page, and warnings when the numbers contradict each other (for example more earmarked for goals than the account holds).
4. **Toolbar**: search, sort, filters by type, show archived, active filters with "clear all", "mark all updated", and a menu with transfer, groups, institutions, sweep rules and exchange rates.
5. **List**: all, assets, debts, or services. Accounts can be in named groups that fold and show a subtotal. When more than half of the balances are old, the old ones are folded away behind one line.
6. **Archived accounts**, when asked for.
7. **How these numbers are calculated**, when asked for.

A **row** shows icon, name, type, owner, institution, balance, how old the balance is, and badges (old, primary, locked, credit used, minimum due, excluded, over its limit). **Details** adds money in and out this period, a balance chart (90 days, 12 months, everything) with the expected line for the next 90 days, the lowest balance expected in 30 days, change in value for holdings, how a card's bill is paid, money set aside for goals, custom fields, notes, documents, and what repeats on the account.

**Services** are accounts for things like insurance or a phone contract: they have a due date and no balance.

## Actions

| Action | Rules |
| --- | --- |
| Add | Name, type, currency, opening balance, owner, institution. Debts add credit limit, rate, minimum payment, due day, statement day. Savings and investments add yield, lock date, minimum balance. Custom fields and notes. |
| Edit | As add. The currency is fixed once anything is recorded in it. The type cannot turn an asset into a debt once a debt payment names it. |
| Set the balance | Type today's balance, or the one of an earlier day. The difference is booked as a correction on that day; earlier and later days that somebody named stay as they were said, also when what a correction stood in for is entered or imported later. Setting it again the same day replaces the correction. What is typed for today afterwards comes on top. The balance of an earlier day does not count as checked today. |
| Mark updated, mark all updated | "The balance is still right." Only the date changes. Undo restores the dates. |
| Reconcile | Statement date and balance, tick what the statement shows, see what is left to explain. Can be left and continued. Finish when nothing is left, or book the rest as an adjustment, or finish anyway with the difference recorded. |
| Undo the last reconciliation | Reopens it. The last 36 are kept as a history. |
| Transfer | From, to, amount, date, optional fee, the amount received when the currencies differ. Shows both balances before and after. A payment to a card can mark its bill as paid. |
| Sweep rules | When the source holds more than an amount to keep, move the rest to another account, once per week, month or quarter. Money set aside for goals is kept too. Add and remove; a rule cannot be changed or paused. |
| Make it the default | For the household, or for one member. Used when a form does not say which account. |
| Monthly transfers | Set up on `/workflows`: once a month, move what is above an amount to keep, and the round-ups of last month's expenses. They run when the app starts. |
| Archive, restore | Archived accounts keep their history and leave the lists and totals. |
| Delete | Only without transactions; otherwise archiving is offered. Everything that names the account goes with it. |
| Groups | Name and members. An account is in one group at most; adding it to another moves it. |
| Institutions | Name, website, support number, colour, notes. Deleting one keeps its name on the accounts as text. |
| Documents | Attach a file with a label and an expiry date, open, remove. An expiry date creates a task some time before. |
| Sign-in details | Kept in the encrypted vault, unlocked separately. |
| Show transactions | Opens the ledger filtered to the account. |

## States

- **Loading**: "Getting things ready" until the data is open. The six-month line appears a moment later.
- **Empty**: the welcome section. No match: says so and offers to clear the filters. No debts, no services: one line each.
- **Error**: a refused action shows a sentence at the top right. A total with a missing rate says that it is incomplete.
- **Viewer**: sees everything; saving is refused with a message. The buttons are not hidden.

## Keyboard

Escape clears the search and closes dialogs. The page has no shortcuts of its own. The command palette lists accounts by name.

## Links

`/transactions` (filtered), `/debt`, `/allocate`, `/investments`, `/goals`, and the household settings for exchange rates.

## Remembered

- With the dataset: which groups are folded, which sweep suggestions were dismissed or done, unfinished reconciliations, quick-add templates.
- On the device: sort order, and whether all, assets, debts or services are shown.

## Defects and confusing behaviour

- Fixed, #505: deleting left things behind; group and institution forms overwrote each other; templates changed elsewhere were not shown.
- Fixed, #506: a corrected balance could come out wrong next to future transactions; details and balance were saved in two steps; a form overwrote changes made elsewhere.
- Fixed, #513: ticking and leaving a reconciliation wrote row by row; a finished one could stop matching; reopening twice took off two; a statement from the future was accepted.
- Fixed, #517: a double click could move money twice; the bill of a transfer was marked in a second write; the transfer preview showed debts with their stored sign.
- Fixed, #519: automatic sweeps could run twice, took money set aside for goals, and counted future income; round-ups covered only the first days of a month; rules that cannot work said nothing.
- Fixed, #523: a document renewed every year was reminded of once; reminders were always in English and saved apart from the document.
- Fixed, #529: deleting a bank left its accounts without a bank.
- A reminder of a document that a person deletes comes back the next time the page opens.
- Balances "today" can differ from the balance on other pages, where future transactions count.
- When the idle cash cannot be calculated, it is simply missing.
- Viewers are offered actions that are then refused.
