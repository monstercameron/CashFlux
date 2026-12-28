# Documents: what the page does today

Route `/documents` (`internal/screens/screens.go:164`). Code: `internal/screens/documents*.go` and `import_*.go`,
20 files. Rules: `importdraft`, `staging`, `importsafe`, `dedupe`, `statement`, `ofx`, `importmap`, `importai`, `extract`,
`receiptmatch`, `receiptsplit`, `orderimport`, `ordermatch`, `spendsummary`, `importaudit`, `store/csv.go`, `store/csv_rows.go`,
`appstate/{import_stage,import_commit_batch,receipt,importprofile_ops}.go`. The kernel area is still empty.
Written by reading the code; nothing was run. Paths below are under `internal/`.

## What it is for

Bringing bank files, receipts and shop orders in as transactions, after a review. The page is not in the old menu. The
same panel opens as a dialog from Transactions (`app/importpanelhost.go`), with its own bar at the bottom: Cancel, and
"Import N" or "Choose an account (N)" (`screens/import_frame.go:37`).

## From top to bottom

Three steps are shown: Source, Read, Review (`screens/import_layout.go:70`).

1. **Unfinished review**, if there is one: "Resume" or "Discard", and whether new rows replace it or are added
   (`screens/import_views.go:49`).
2. **Five tiles** (`screens/documents_start.go:40`): Statement PDF (Smart+), CSV, Amazon order history, Receipt photo
   (Smart+), Statement text.
3. **Past imports** (`screens/documents_preflight.go:273`): the five newest under a heading with the number of all of
   them. Each: kind and account, how many were added, already there, unreadable and removed since, and the date.
   Buttons "Review results", "Resume statement review" and "Roll back"; a link to Activity.

## The ways in

| Way | Reads | Limits |
| --- | --- | --- |
| **CSV** (`documents_csv_import.go`, `csvTable.transaction` in `store/csv_rows.go`) | file or paste. Columns by name: day, amount, or money out and in, kind, payee, description, account, category, currency. The app's own export comes back complete | 25 MB, 10,000 rows (`documents.go:43`). Days only as `2026-12-18`, amounts only as `1234.50`: "$", "1,234.50" and "12/18/2026" are unreadable here, but not under Statement text |
| **Statement text** (`import_controller.go:498`) | pasted CSV, tabs, semicolons, bars; OFX and QFX. Finds the order of day and month and the decimal sign, which can be set by hand ("Apply formats") | 10,000 rows. The readers for XLSX, DOCX and PDF text in `statement/parseany.go` cannot be reached |
| **PDF** (`import_controller.go:850`) | through OpenAI, with the person's own key, which can be typed here and remembered on the device. Also opening and closing balance and interest. "Keep a copy" saves it to Files | 10 MB, 90 seconds (`import_jobs.go:104`) |
| **Receipt photo** (`documents_image_import.go`) | through OpenAI, with the own key or through the server | 10 MB, 90 seconds |
| **Amazon orders** (`documents_order_import.go`) | the shop's export, or text pasted from its page; on the device | |

- **Account**: chosen by the member filter, the workspace's standard and recent use. A PDF empties it, so that it must be
  chosen. A new choice throws a CSV preview away (`import_controller.go:461`).
- **Columns not recognized**, Statement text only: a form to say which column is Day, Description, Amount, Out and In. It
  can be saved under a name, used again and deleted, per workspace (`appstate/importprofile_ops.go`).
- "Remind me monthly" adds a repeating to-do, due in a month (`importdraft/wizard.go:70`).
- "Read with Smart+" sends pasted text, up to 256 KB (`importai/importai.go:26`).

## Before a CSV file is saved

A card (`screens/documents_preflight.go:55`): number of new, already present and unreadable rows; three reasons, then "+N
more"; four sample rows marked Incoming or Outgoing; the balance before and after; a warning when the import moves it
by at least 10,000.00 and more than three times what it was (`importsafe/importsafe.go:59`); up to four pairs that look
like transfers within three days. "Import rows (N)" or Cancel. Unreadable rows go on to the review, to be corrected.
The list of what each present row was matched with never shows, because nothing fills it (`documents_preflight.go:64`).

## The review

For statements, PDFs and receipts (`screens/import_views.go:249`, `screens/documents.go:191`), 100 rows a page.

- Head: account, first and last day, money in and out of new rows, number already present and possibly present.
- A row: day, description, category, amount. It can be edited or removed. A payment on a card can be marked "Card
  payment, excluded from income", "Transfer from X" or "Merchant refund".
- **Already present**: same account, day, amount, currency and payee, or description without one (`dedupe/dedupe.go:56`).
  Counted by occurrence: two in the file and one in the ledger make one new. **Possibly present**: same account, day and
  amount. It is marked, and imported all the same (`staging/staging.go:188`).
- **Suggest categories**: rules, then similar earlier payments (90%), then known shops; payments between people and
  contradictory history stay open (`importdraft/suggestions.go:51`). Or through OpenAI, 500 rows at most.
- **Statement totals**, for a PDF: opening balance plus rows compared with the closing balance; matched, off by X, or not
  possible. Off by X offers "Add interest row" and "Add missing row", which fill the gap
  (`importdraft/statement_check.go:48`).
- **Also**: the balance after the import; pairs inside the file; money out, in and net per month; "Add another source";
  "Clear all rows", which asks first; a link to Files.
- **As one receipt**: the rows become one payment, split by category, with shop and total. The rows must add up to the
  total. Up to three existing payments of exactly that amount within five days are offered (`receiptmatch.go:47`).
  "Attach" splits that payment, fills an empty payee and marks it reviewed (`appstate/receipt.go:182`).
- **Orders** have a list of their own: each with the payment it fits, two or three that add up to it, or the largest smaller
  one within three days. "Apply" opens the split of the payment, or groups the payments.
- Importing is refused while a row is unusable. The same rows sent again open the review as it was.

## Saving

1. A copy of the whole dataset, the last five of which are kept (`checkpoint/checkpoint.go:32`).
2. One write with the rows, the record of the import, and what rules, workflows, to-dos and sinking funds do with them. It
   is refused when the data changed since the review (`appstate/import_commit_batch.go:93`).
3. The panel waits until it is stored, and offers "Retry saving" if that fails.

The record (`domain/entities.go:841`): kind, account, time, numbers, the rows that were added, and the copy it can go back
to. The name of the file is never kept, although there is a field for it. "Roll back" restores the copy, after a question.

A **statement check** on Transactions follows (`screens/transactions_statement_review.go:46`): rows reviewed, opening,
closing, ledger, difference, and buttons for Transfers and Duplicates. Its figures are kept in the browser, not with the
data.

## Sending to an AI service

The first request of an open panel says what is sent, to whom, the model, and that it costs money
(`i18n/en_imb.go:16`). Agreeing covers everything until the panel closes (`import_jobs.go:92`). A monthly limit on
spending stops it. Failures are told apart: key or settings, try again, format, unknown. Reading can be cancelled.

## States

- **Loading**: a line and Cancel while the service reads. **Failed**: one line above the form; what was entered stays.
- **No account yet**: the picker is empty and nothing can be imported.
- **Nothing readable**: a message, and the list of expected columns only then.
- **Reload during a review**: the rows are gone. Home says that an import was unfinished
  (`screens/dashboard_resume.go:34`).
- **Offline**: everything works except the AI service.

## Addresses and links

No parameters. Links here: the Add menu (`app/addmenu.go:154`), Home, the empty state of other pages
(`screens/emptystate.go:70`), Help and the page search. Links away: Transactions, Activity, Files.

## Tests that exist

Native: `importdraft`, `staging`, `importsafe`, `dedupe`, `statement`, `ofx`, `importmap`, `orderimport`, `receiptmatch`,
`receiptsplit`, `store`, `appstate`. In the browser only: `documents_*_wasm_test.go`, `import_*_wasm_test.go`. Sample PDF
files and recorded AI answers are not in the repo.

## Defects and confusing behaviour

Wrong figures and lost lines:

- **#617**: a payment that was renamed, moved or deleted is booked again by the next file; a receipt and its bank line are
  both counted; "Transfer from X" changes one account only.
- **#618**: card files with positive purchases come in as income; shop orders are read with two decimals always and matched
  to unrelated payments; discounts are lost; two totals on the review disagree.
- **#620**: unreadable lines of a pasted statement disappear; older OFX files lose transactions and mix accounts.
- **#621**: rolling back removes everything entered since; a reload loses the review; one consent covers every later picture.

Confusing:

- Five tiles ask what kind of file it is before anything is read, and the wrong tile fails. The CSV tile refuses files that
  the Statement text tile reads.
- A CSV column "Type" with a word such as "Sale" or "ACH_DEBIT" makes every row unreadable, although the amounts have signs
  (`amountmath.DirectionOf`; since then only where no amount has a minus).
- "Possibly present" is a note that is easy to miss, on rows that will be added.
- "Add missing row" makes a statement match by inventing a payment.
- Nothing shows up to which day an account is filled in, so people import too much or leave gaps.
- Statement check, matching on Accounts, and the totals in the review are three ways to ask the same thing.
