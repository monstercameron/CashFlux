# Duplicates: what the page does today

Route `/duplicates`, and the same review in a dialog on Transactions. Code: `internal/screens/duplicates.go` (the review), `internal/app/duplicateshost.go` (the dialog). Logic: `internal/dedupe`, `internal/appstate/appstate.go`. The kernel area `internal/kernel/duplicates` is empty. Issue: #486.

## What it is for

Find transactions that were entered or imported twice, and make one of them.

It is not in the menu (`screens.go:165`). People get there from:

- Transactions, More: "Review duplicates", or "Review 2 duplicates" when there are any (`transactions_tiles.go:883`, `:906`). Opens the dialog.
- The mark "Possible duplicate" on a row of Transactions, "Open duplicates" (`txn_flags.go:391`). Opens the dialog with all groups, not at that row.
- The review of an imported statement, "Review duplicates" (`transactions_statement_review.go:101`). Opens the dialog, limited to that statement.
- The address `/duplicates`.

Two other places show the same groups without a link here: the review inbox ("Looks like 2 copies of the same charge", `review_rows.go:203`) and the assistant's findings (`smartengine/transactions.go:116`), which can also merge by itself after approval (`chat_agent_transaction_writes.go:100`).

## What counts as a duplicate

`dedupe.Key` (`dedupe.go:51`). Two transactions are copies when all of these are the same:

- account
- calendar day
- signed amount and currency
- payee, or the description when there is no payee, without regard to capitals and extra spaces

Transfers never count (`dedupe.go:106`). Everything else does: cleared or not, income, planned entries, balance corrections, archived accounts. The household's member filter does not apply. The import skips rows by the same key, as many as there are already in the account; a second equal row in the same file is imported and then shows up here.

Groups are sorted newest first, then by description. Entries in a group are sorted by id. The number in the headline is the number of entries that could go: each group less one.

## From top to bottom

1. **Summary**: "3 possible duplicate entries across 2 groups" or "1 possible duplicate entry", and "Each group shares the same date, amount, and description. Keep one — delete the rest."
2. One **card for each group** (`dupeGroup`, line 44):
   - "2 entries", "on Rewards Card", which entry is kept ("First entry is kept", "Second entry is kept", "Entry #3 is kept"), button **Merge (keep one)**.
   - "Merge also keeps: 1 receipt · a category · the tag #work" (`dupMergeCarryItems`, line 218).
   - "Differs on: category, note — merging keeps the chosen entry's values."
   - Description, date as `2026-06-21`, amount with sign, green or red.
   - A line for each entry: account, date, category or "Split (2)", Cleared, tags, the first 40 characters of the note, number of receipts. Buttons **Open** (the transaction's form), and on the ones not kept **Keep this one** and **Delete duplicate**.

## Actions

| Action | What happens |
| --- | --- |
| Keep this one | chooses the entry that stays. Not remembered |
| Merge (keep one) | asks: "Merge 2 entries into one? “…” on … stays, and 1 copy is removed. You can undo this from Activity." Then writes the kept entry, and deletes the others one by one (`mergeTxns`, line 509). Refused when the accounts differ |
| Delete duplicate | asks, naming the copy that goes and the one that stays by description, date, amount and account. Then deletes it. Nothing is carried over |
| Undo | a restore point is taken before each, and the message offers Undo |

There is no way to say that both are real.

### What a merge keeps (`dedupe.Merge`, line 147)

| Of the kept entry | Taken from the others when it has none | Joined | Lost without a word |
| --- | --- | --- | --- |
| id, account, day, amount, description, source | category, payee, note, bill or subscription link, file it came from | tags, receipts, owners; cleared if any was, with the first one's moment | split, left out of reports, goal, holding, own fields; links of the removed copy to an event, a bill, a refund, an order or a debt payment |

**On balances.** The account changes by the amount of every entry removed, with the sign reversed. Nothing on the page says so. No other account changes.

## States

- **Empty**: "No duplicate transactions found. Your ledger looks clean — no accidental double entries detected."
- **Empty for one statement**: "No possible duplicates found in this statement." and, when there are others, "Review 2 duplicate group(s) across all accounts".
- **Loading, failed**: none. Before the data is there: "not ready".
- **View-only member**: sees all buttons; the command is refused with a technical message.

## Addresses, keys, settings

`/duplicates` without parameters. The statement it is limited to lives in memory (`cf.duplicates.scopeDocID`), so it is gone after a reload. No keys, no settings, nothing remembered. The mark on Transactions follows the household's setting for hints; the page does not.

## Expected results

Today is 4 July 2026. All in USD, no transaction is a transfer unless it says so.

| Entries | Group | Entries that could go | Merging changes the account by |
| --- | --- | --- | --- |
| Rewards Card, Jun 21, DoorDash, −38.49, twice; the first cleared with the tag `work`, the second with a receipt | yes, 2 | 1 | +38.49 |
| Checking, Jul 1, Rent, −1,400.00, three times | yes, 3 | 2 | +2,800.00 |
| Checking, Jul 2, Blue Bottle Coffee, −5.00, twice, two real coffees | yes, 2: a look-alike that is not told apart | 1 | +5.00, wrongly |
| Checking, Jul 1, payee "Costco", description "Groceries", and payee " costco ", description "Party food", −120.00 | yes, 2 | 1 | +120.00 |
| Checking, Jul 1, Paycheck, +4,700.00, twice | yes, 2 | 1 | −4,700.00 |
| Netflix, −15.49, the same day on Checking and on Rewards Card | no | | |
| Costco, −120.00 and −120.01, the same day | no | | |
| Gym, −30.00, Jul 1 and Jul 2 | no | | |
| Transfer of 500.00 from Checking to Savings, entered twice | no: transfers are never looked at | | |

Order: the groups of Jul 2, of Jul 1 (Groceries, Paycheck and Rent, by description), of Jun 21. Headline: 6 possible duplicate entries across 5 groups.

Merging the first pair while keeping the first entry: id, category and tag of the first, cleared, with the receipt of the second.

Covered by tests that run without a browser: `internal/dedupe/dedupe_test.go`, `account_scope_test.go`, `survivor_test.go`, `filter_doc_173_test.go`, and `internal/appstate/transaction_expected_test.go` for the assistant's merge. The table above as one test belongs to #487; it does not exist yet.

The sample household has one group: DoorDash Wingstop, −38.49, twice on Rewards Card.

## Defects and confusing behaviour

Wrong figures, filed. Read from the code, not reproduced in a running app:

- #579: merging loses a split, an event, a refund, a bill match or a debt payment of the copy that goes, joins the owners, and is not saved in one step.
- #582: a sinking fund that paid twice does not get the money back.
- #583: merging after the balance was corrected, or after both copies were matched with a statement, makes the account wrong without a word.

Left for the kernel and the new page:

- Two real payments are offered for merging for ever; "not duplicates" does not exist. The catalogue of hints promises it ("offer one-tap merge or dismiss", `smart/catalog.go:80`).
- The page does not say why it thinks so, or where each entry came from, although it is known (`Source`, `SourceDocID`).
- "Your ledger looks clean" says more than was checked: transfers entered twice are never found.
- Balance corrections can be offered for merging. They belong to Accounts.
- Two groups with the same day and description change places from one drawing to the next (`dedupe.go:121` and `:129`: map order, then an unstable sort).
- Dismissing the assistant's hint for one account also hides the same payment on another one: its key has no account (`smartengine/transactions.go:124`).
- "Delete duplicate" sits beside "Merge" and drops the receipt and tags that a merge would keep.
- Errors of a failed merge or delete are shown as ordinary messages (`duplicates.go:499`, `:538`, `:543`), in technical English.
- Texts written in the code cannot be translated: the statement's empty text, "receipt(s)", and the names of what differs (`dedupe.go:274`). The note is cut at 40 bytes, which can break a letter.
- The button to delete is named for screen readers after the transaction's id.
- The date in the card is written as `2026-06-21`, whatever the household's date format.
