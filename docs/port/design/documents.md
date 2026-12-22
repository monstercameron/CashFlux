# Documents

Baseline: [pages/documents.md](../pages/documents.md). Issues: #483 (page), #484 (phone).

## 1. Question and kind

**Is everything from the bank in here, and only once?** A **register** of imports. On an ordinary day, once or twice a month, somebody has downloaded a file and wants it in within a minute. On a bad day the balance is off, or the wrong file went in, and they want to see which line did what, and take it back.

**One import for the whole app (#483 asks).** This page is it. Transactions, Accounts, Home and the Add menu link to `/documents?open=new`, with the account filled in, and Back returns to where one was. The dialog on other pages goes away: a review takes minutes and has to survive a reload and a change of device. The page stays in the menu. **I suggest the name "Imports"**: "Documents" beside "Files" sends people to the wrong one, and Accounts calls the files of an account "Documents". The address stays. Three promises shape everything below: a line never becomes two transactions, no line disappears without a word, and one press takes an import back.

## 2. The answer

From `Page.Answer`. File names, accounts and days are `design.Figure`.

| `Case` | Sentences |
| --- | --- |
| `Waiting`, one / several | **June.csv** is not finished. 3 of its 43 lines need an answer. (or: It is ready to be added.) / **2** imports are not finished. |
| `Behind` | **Sapphire Card** is filled in through **Nov 4**. Your other accounts reach at least Dec 14. |
| `Current`, one / several accounts | **Everyday Checking** is filled in through **Dec 18**. / All **3** accounts you fill from files reach at least **Dec 14**. |
| `Receipts` / `Unknown`, only imports from before the move | 2 receipts are in. No bank file yet. / 6 files were imported. Up to which day is not known for them. (`Empty`: no answer; the empty view speaks.) |

**Attention**, picked by the kernel, all `Watch`: a file whose lines do not add up (**Look** → `?open=<id>`); money that moved between two files (**Import a file** → `?open=new&account=<id>`), only when both files state a balance, so that a quiet week raises no alarm; a receipt without its payment for 14 days (**Look**).

**While reviewing** (`?review=<id>`) the page is about that file, from `Review.Answer`: "June.csv has **36** new transactions for **Everyday Checking**. 4 are already here." Then "**3** lines need an answer." or "Its lines add up to the statement." A receipt: "**Corner Market**, **$42.10** on Dec 12." Orders: "**9** of 12 orders fit a payment." Nothing new: "Everything in June.csv is already here."

## 3. Wireframes

```
PHONE, 360 px                          REVIEW, ?review=<id>                   ONE QUESTION AT A TIME, &line=<id>
┌────────────────────────────────────┐ ┌────────────────────────────────────┐ ┌────────────────────────────────────┐
│ Imports        [Import a file]  ⋯  │ │ ‹ Imports                          │ │ Question 1 of 3                  ✕ │
│ Sapphire Card is filled in through │ │ June.csv                        ⋯  │ │ Blue Bottle, −$5.50 on Dec 3, is   │
│ Nov 4. Your other accounts reach   │ │ June.csv has 36 new transactions   │ │ already here with another name.    │
│ at least Dec 14.                   │ │ for Everyday Checking. 4 are       │ │ Is it the same payment?            │
│ ▌The lines of May.pdf are $12.40   │ │ already here. 3 lines need an      │ │                                    │
│ ▌short of the statement.    [Look] │ │ answer.                            │ │ In the file, line 12               │
│ ┌────────────────────────────────┐ │ │ [Next question]                    │ │ 12/03 SQ *BLUE BOTTLE 123  -5.50   │
│ │ Not finished  1                │ │ │ › How it was read                  │ │                                    │
│ │ June.csv            [Continue] │ │ │ ┌────────────────────────────────┐ │ │ Already here                       │
│ │ Everyday Checking              │ │ │ │ Need an answer  3              │ │ │ Blue Bottle                 −$5.50 │
│ │ 3 lines need an answer         │ │ │ │ SQ *BLUE BOTTLE 123     −$5.50 │ │ │ Dec 3   Coffee   Typed in          │
│ ├────────────────────────────────┤ │ │ │ Dec 3   Same as Blue Bottle?   │ │ │                                    │
│ │ Finished  14                   │ │ │ │ 12/31 RENT 1.200,00            │ │ │                                    │
│ │ May.pdf                     ⋯  │ │ │ │ The amount cannot be read      │ │ │                                    │
│ │ Sapphire Card  Apr 5 to May 4  │ │ │ │ New  36                 Select │ │ │                                    │
│ │ 41 added   2 were here         │ │ │ │ Corner Market          −$42.10 │ │ ├────────────────────────────────────┤
│ │ Off by $12.40                  │ │ │ │ Dec 12   Groceries             │ │ │ [Same payment]  [Another one]      │
│ └────────────────────────────────┘ │ │ │ › Already here  4              │ │ │  Leave it out             Skip     │
│ Home Transactions Add Budgets More │ │ └────────────────────────────────┘ │ └────────────────────────────────────┘
└────────────────────────────────────┘ └────────────────────────────────────┘

IMPORT A FILE, ?open=new               BEFORE ANYTHING IS SENT                AFTERWARDS, ?open=<id>
┌────────────────────────────────────┐ ┌────────────────────────────────────┐ ┌────────────────────────────────────┐
│ Import a file                    ✕ │ │ Send this picture?               ✕ │ │ June.csv                         ✕ │
│ ┌ - - - - - - - - - - - - - - - -┐ │ │ receipt.jpg can only be read by an │ │ 38 transactions were added on      │
│   Choose or drop a bank file, a    │ │ AI service.                        │ │ Dec 20. 4 were already here, 1 was │
│   receipt or a list of orders.     │ │ Goes to    OpenAI, with your key   │ │ left out.                          │
│   CSV, OFX, QFX, Excel, PDF, photo │ │ What       this picture, 1.2 MB,   │ │ [See transactions]                 │
│ └ - - - - - - - - - - - - - - - -┘ │ │            and category names      │ │ Match with a statement   More ▾    │
│ [Take a photo of a receipt]        │ │ Costs      about $0.01             │ │ Its lines add up to the statement. │
│ For    Everyday Checking        ▾  │ │ It can show names and card numbers.│ │ $1,204.50 on Dec 1                 │
│ ☐ Keep a copy in Files             │ │ You are asked for every file.      │ │ $2,491.10 on Dec 31                │
│ › Paste text instead               │ │ [Send this picture]                │ │ All 43 lines                       │
│ › Where do I get such a file?      │ │ Type it in myself      Not now     │ │ …                          Close   │
└────────────────────────────────────┘ └────────────────────────────────────┘ └────────────────────────────────────┘

WIDE, 1280 px, reviewing
┌ rail ───┬──────────────────────────────────────────────────────────────────────────────────────────────────────┐
│ …       │ ‹ Imports   June.csv                                                    [Next question]     More ▾   │
│ Imports │ June.csv has 36 new transactions for Everyday Checking. 4 are already here. 3 lines need an answer.  │
│         │ ┌ Need an answer  3 ─────────────────────────────────────────────┐ ┌ How it was read ──────────────┐ │
│         │ │ SQ *BLUE BOTTLE 123                                     −$5.50 │ │ Account    Everyday Checking ▾│ │
│         │ │ Dec 3   Same as Blue Bottle?     [Same payment]   Another one  │ │ 03/04 is   March 4  April 3   │ │
│         │ │ New  36                                                 Select │ │ Purchases  With minus         │ │
│         │ │ Corner Market   Dec 12   Groceries                     −$42.10 │ │ In $4,200.00  Out $2,913.40   │ │
└─────────┴─┴────────────────────────────────────────────────────────────────┴─┴───────────────────────────────┴─┘
```

Below 56.25 rem "How it was read" and the sums are folded under the answer, and open while one of its questions is. A wide window adds the buttons of a question on its row. Nothing is only there.

## 4. Parts

| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Head, list | `design.Page`. `Main` "Import a file" → `?open=new`, `MainWhen` `CanEdit`. `MoreFn`: Duplicates → `/duplicates` | `CanEdit` | |
| Imports | `design.Rows`, `Groups` Not finished and Finished. `Title` the file, `Href` `?review=<id>` or `?open=<id>`; `Facts` account, days, added, were here, left out, off by (both `Watch`), waits for its payment, taken back. `design.Filters`: search and account | `Open`, `Done`, `DoneCount` | "Continue"; ⋯ See transactions, Take back; when unfinished Throw away (`Discard`) |
| Import a file | `design.Drawer`: `widgets.FileDrop` (`Multiple`, `MaxFiles` 10, `MaxFileBytes`, `OnReject`); `kit.FileField` with `Capture: "environment"`; `kit.Select` For; `kit.Switch`; `kit.Disclosure` with a `Multiline` `kit.TextField`; `kit.Disclosure` with help | `Accounts`, `Limits` | `Read` for each file, then `?review=<id>`; several files wait in the list as not finished |
| Asking to send | the same drawer: `widgets.Descriptions` and the buttons. Without a key: Add a key → `/settings?view=ai`; the file waits as not finished, "Not read yet", and "Continue" asks again | `Offer` | `ReadWithService`; Type it in myself → `/transactions?open=new` |
| Head, review | `design.Page`, title the file, a `kit.Link` back. `Main`: "Next question" while there are any, then "Add 38 transactions", or "Finish" when nothing is new. `More`: Add a line, Ask an AI service for categories, Throw away | `Review` | `Add`, `Discard` |
| How it was read | `kit.Segmented` or `kit.Select` for each `Question`, with an example from the file; what the file settles is shown as a fact with "Change". Columns not recognized: `kit.Select` for Day, Text, Amount or Out and In | `Questions`, `Columns` | `Answer`, `SetColumns`; remembered for that account and kind of file |
| Sums | `widgets.Descriptions`: in, out, balance before and after, all from the lines that will be added; the check against the statement, or "Enter the statement's balances" | `Sums`, `Check` | `SetStatement` |
| Lines | `design.Rows`, `Groups` Need an answer, New, Already here, Left out; the last two `Folded`; 100 at first, then `More`. A last sentence adds the four counts up to the lines of the file. `design.SelectionBar`: Category, Leave out | `Lines`, `Counts` | `Decide`, `Categorize` |
| A line | `design.Drawer`. With a question: `design.Record` with "In the file" and what it was compared with. Without: `design.Editor` with Day, Text, Amount, Category (`PickInput`), and Paid from for a payment on a card | `Lines` | `Decide`, then the next question; `EditLine` |
| A receipt | the review with one transaction: `design.Rows` of its lines with categories, and what is missing up to the total. Question: which payment is it? Up to three, else "Wait for the bank" (standard) or "Paid in cash" | `Receipt` | `Decide`; "Put the rest under {category}" |
| Orders | the review with a row for each order: the payment or payments that add up to it, or "No payment found". Accepting splits the payment by its items | `Lines` | `Decide` |
| An import | `design.Drawer`, `design.Record`. `Main` See transactions → `/transactions?document=<id>`. `Actions` Match with a statement → `/accounts?match=<account id>`. `More`: Look for duplicates → `/duplicates?document=<id>`, Remind me next month → `/todo?open=new&account=<id>`, Take back. Sections: the check, all lines by outcome, the copy in Files | `Details` | `TakeBack` |

**The questions a line can have**, in this order: it cannot be read (correct it or leave it out); it may be here already; it may be the other side of a transfer; it may belong to a receipt that waits. A group of equal questions has `Group.Action` "All are the same payment", with Undo.

**Adding** is one command. It saves the transactions, their links and what became of every line, says "38 transactions added" with Undo, and leads to `?open=<id>`. Undo puts the review back as it was. **Taking back** removes what this import added, undoes its splits and links, and touches nothing else. It runs at once, with Undo. When some were changed since, or ticked on a statement, `?takeback=<id>` names them first: "Take back all 38", "Keep the 3 that changed". **Focus**: after an answer it goes to the next question, after the last one to the main button. A closed drawer gives it back to its row.

## 5. States

- **Loading**: eight lines. Reading: the button is busy, "Reading June.csv"; with the AI service also "Stop". **Failed**: what was chosen or pasted stays, and the message says why (`bad.*`), with "Try again" where that can help.
- **Empty**: "Fill an account from your bank", with the button and the help. **No account yet**: "Add an account first" → `/accounts?open=new`.
- **The same file again**: opens the import it already is, "June.csv was imported on Dec 20." After that was taken back, it can be imported anew. **Another kind of file**: holdings lead to `/investments?open=import`, a backup of CashFlux to `/settings`.
- **View-only**: list, details and review without buttons. **Conflict**: when transactions changed since the review was read, nothing is added; the lines are compared again and the message says so. Two people in one review: the last answer counts, and `Add` refuses until the page shows it. **Gone**: `design.Gone`.
- **Partial**: a balance that cannot be worked out is "Unknown" and the sums stay. A file without balances says that it has none. **Offline**: everything but the AI service.

## 6. What changed

| Before | Now |
| --- | --- |
| Five tiles that ask for the kind of file; three steps; a separate card for CSV | One field for all of them, since the file says what it is, and one review |
| PDF always read by OpenAI | Read on the device when it contains text. Only pictures and scans need the service |
| One consent until the panel closes; key form in the panel | A question for every file, naming it. The key belongs to Settings |
| "Possibly present" is a note, and the row is added | A question that must be answered |
| "Transfer from X" on one side; list of pairs; "Merchant refund" | A question; the answer books or links both sides. A refund is an ordinary line |
| "Add interest row", "Add missing row" | Dropped: they made a statement match by inventing money. "Add a line" asks for day, text and amount; a difference stays visible as "off by" |
| Column profiles with names; "Apply formats"; account from recent use | Remembered for the account. A file with an account number finds its account; otherwise it is a question |
| Suggest categories, a button | Done while reading, by the household's rules and history. A line without a category does not hold anything up |
| Balance and jump warning | Balance before and after. The warning is dropped: the questions about account and sign catch its causes |
| Money per month, "Add another source", replace or append | Dropped: Reports shows months. Each file is an import of its own, so that each can be taken back |
| "As one receipt"; "Attach", only if the receipt comes second; an order is offered a smaller payment | A photo is a receipt, text can be marked as one. A receipt can also wait for its payment. For an order "No payment found" |
| Roll back the whole dataset, for the last five copies; five past imports, link to Activity | Take back this import, at any time; all imports, with every line. Activity links here |
| Statement check on Transactions | Its totals are the check here, ticking is `?match=` of Accounts, copies are Duplicates |
| "Remind me monthly"; split by receipt, from a transaction | A link to the form of To-do; `/documents?open=new&transaction=<id>`, without the question which payment it is |

**Not here**: files kept for themselves (Files), what is in twice (Duplicates), holdings (Investments), ticking a statement (Accounts). `ImportWizard`, `UploadQueue`, `DataGrid` and `Stepper`, named in #483, are not used: they show all columns in a table to scroll, or steps this page no longer has.

## 7. Addresses and keys

`/documents` with `q`, `account`; `open=new` (with `account`, `transaction`), `file=<id>` (the same drawer, with a file that is already in Files), `open=<id>`, `takeback=<id>`; `review=<id>` with `line=<id>`. Links here: Home for its unfinished import (`?review=<id>`, better than `/documents`), the Add menu, Transactions and Accounts (`?open=new&account=<id>`), Files (`?file=<id>`, and `?open=<id>` from a saved statement), Duplicates and Activity (`?open=<id>`), Help. `n` is the main action of the list, and in a review the next question; adding has no key. `/` searches, arrows move between titles, Enter opens, Space selects, Escape and Back close.

## 8. Copy

Keys start with `web.documents.`. Plural forms are written one / other.

| About | Key and text |
| --- | --- |
| page | `title` Imports<br>`new` Import a file<br>`duplicates` Duplicates<br>`find` Search imports<br>`open` Not finished<br>`done` Finished<br>`more` Show {count} more |
| answer | `answer.waiting` {file} is not finished.<br>`answer.need` {count} of its {total} lines needs an answer. / {count} of its {total} lines need an answer.<br>`answer.ready` It is ready to be added.<br>`answer.waitingMany` {count} import is not finished. / {count} imports are not finished.<br>`answer.through` {account} is filled in through {day}.<br>`answer.others` Your other accounts reach at least {day}.<br>`answer.all` All {count} accounts you fill from files reach at least {day}.<br>`answer.receipts` {count} receipt is in. No bank file yet. / {count} receipts are in. No bank file yet.<br>`answer.unknown` {count} file was imported. Up to which day is not known for it. / {count} files were imported. Up to which day is not known for them. |
| attention | `need.short` The lines of {file} are {amount} short of the statement.<br>`need.over` The lines of {file} are {amount} more than the statement.<br>`need.gap` The balance of {account} changed by {amount} between {from} and {to}, and no file covers those days.<br>`need.receipt` The payment for {shop}, {amount}, has not come in yet.<br>`do.look` Look |
| row | `do.continue` Continue<br>`do.discard` Throw away<br>`do.takeBack` Take back<br>`fact.days` {from} to {to}<br>`fact.added` {count} added<br>`fact.here` {count} was here / {count} were here<br>`fact.left` {count} left out<br>`fact.off` Off by {amount}<br>`fact.unread` Not read yet<br>`fact.waits` Waits for its payment<br>`fact.back` Taken back |
| new | `drop` Choose or drop a bank file, a receipt or a list of orders.<br>`drop.kinds` CSV, OFX, QFX, Excel, PDF, photo<br>`photo` Take a photo of a receipt<br>`for` For<br>`for.file` The file says it<br>`keep` Keep a copy in Files<br>`paste` Paste text instead<br>`paste.do` Read this text<br>`help` Where do I get such a file?<br>`help.text` Sign in to your bank, open the account and look for "Download" or "Export". OFX or QFX is best, then CSV, then PDF.<br>`reading` Reading {file}<br>`stop` Stop |
| sending | `send.picture` Send this picture?<br>`send.file` Send this file?<br>`send.names` Send these texts?<br>`send.why` {file} can only be read by an AI service.<br>`send.whyNames` {count} line has no category. / {count} lines have no category.<br>`send.to` Goes to<br>`send.own` {service}, with your key<br>`send.server` {service}, through your server<br>`send.what` What<br>`send.whatPicture` this picture, {size}, and category names<br>`send.whatFile` this file, {size}, and category names<br>`send.whatNames` the texts of these lines and category names, without amounts and days<br>`send.cost` Costs<br>`send.about` about {amount}<br>`send.costUnknown` not known<br>`send.care` It can show names and card numbers. You are asked for every file.<br>`send.doPicture` Send this picture<br>`send.doFile` Send this file<br>`send.doNames` Send these texts<br>`send.type` Type it in myself<br>`send.not` Not now<br>`send.key` This needs a key for an AI service.<br>`send.addKey` Add a key<br>`send.limit` This month's limit for the AI service is reached. |
| review | `review.new` {file} has {count} new transaction for {account}. / {file} has {count} new transactions for {account}.<br>`review.noAccount` {file} has {count} transaction. / {file} has {count} transactions.<br>`review.here` {count} is already here. / {count} are already here.<br>`review.need` {count} line needs an answer. / {count} lines need an answer.<br>`review.adds` Its lines add up to the statement.<br>`review.none` Everything in {file} is already here.<br>`review.receipt` {shop}, {amount} on {day}.<br>`review.orders` {count} of {total} orders fits a payment. / {count} of {total} orders fit a payment.<br>`review.next` Next question<br>`review.add` Add {count} transaction / Add {count} transactions<br>`review.finish` Finish<br>`review.line` Add a line<br>`review.ask` Ask an AI service for categories<br>`review.sum` {total} lines in the file: {new} new, {here} already here, {left} left out, {need} without an answer. |
| how it was read | `read` How it was read<br>`read.account` Which account is it?<br>`read.example` {example} is<br>`read.sign` Purchases<br>`read.minus` With minus<br>`read.plus` With plus<br>`read.receipt` This is one receipt<br>`read.columns` Which column is what?<br>`column.day` Day<br>`column.text` Text<br>`column.amount` Amount<br>`column.out` Money out<br>`column.in` Money in<br>`column.none` Not in the file<br>`read.change` Change<br>`read.kept` Remembered for {account} |
| sums | `sum.in` In<br>`sum.out` Out<br>`sum.balance` Balance<br>`sum.change` {before} becomes {after}<br>`sum.owe` You owe {after} instead of {before}<br>`sum.unknown` Unknown<br>`check.none` This file states no balance.<br>`check.enter` Enter the statement's balances<br>`check.start` Balance at the start<br>`check.end` Balance at the end<br>`check.on` {amount} on {day}<br>`check.from` The balance in the file stops adding up at line {line}. |
| lines | `lines.need` Need an answer<br>`lines.new` New<br>`lines.here` Already here<br>`lines.left` Left out<br>`line.noCategory` No category<br>`line.same` Same as {name}?<br>`line.transfer` Transfer with {account}?<br>`line.receipt` Receipt of {shop}?<br>`line.noPayment` No payment found<br>`line.bad.day` The day cannot be read<br>`line.bad.amount` The amount cannot be read<br>`line.bad.text` The text is missing<br>`line.bad.currency` It is in {currency}, the account in {other}<br>`line.bad.short` The line has too few columns |
| questions, changing a line | `ask.count` Question {number} of {total}<br>`ask.same` {name}, {amount} on {day}, is already here with another name. Is it the same payment?<br>`ask.sameDay` {name}, {amount}, is already here on {day}. Is it the same payment?<br>`ask.deleted` You deleted this transaction on {day}. Add it again?<br>`ask.transfer` {amount} moved in {account} on {day}. Is this one transfer?<br>`ask.receipt` Which payment is this receipt for?<br>`ask.order` Is this the payment for the order?<br>`ask.file` In the file, line {line}<br>`ask.here` Already here<br>`do.same` Same payment<br>`do.other` Another one<br>`do.allSame` All are the same payment<br>`do.transfer` One transfer<br>`do.separate` Two separate ones<br>`do.addAgain` Add it again<br>`do.leave` Leave it out<br>`do.skip` Skip<br>`do.correct` Correct it<br>`do.wait` Wait for the bank<br>`do.cash` Paid in cash<br>`do.split` Split this payment<br>`do.rest` Put the rest under {category}<br>`form` Change this line<br>`form.day` Day<br>`form.text` Text<br>`form.amount` Amount<br>`form.category` Category<br>`form.from` Paid from<br>`form.save` Save line |
| an import | `was.added` {count} transaction was added on {day}. / {count} transactions were added on {day}.<br>`was.rest` {here} already here, {left} left out.<br>`was.changed` {count} was changed or deleted since. / {count} were changed or deleted since.<br>`was.back` It was taken back on {day}.<br>`was.old` It is from an earlier version, which kept no lines.<br>`see` See transactions<br>`match` Match with a statement<br>`look` Look for duplicates<br>`remind` Remind me next month<br>`all` All {count} lines<br>`copy` Copy in Files<br>`back.title` Take back {file}<br>`back.changed` {count} of its transactions was changed since. / {count} of its transactions were changed since.<br>`back.ticked` {count} is ticked on a statement. That match opens again. / {count} are ticked on a statement. That match opens again.<br>`back.all` Take back all {count}<br>`back.keep` Keep the {count} that changed |
| messages | `did.add` {count} transaction added / {count} transactions added<br>`did.receipt` Receipt added<br>`did.wait` Receipt kept until its payment comes in<br>`did.takeBack` Import taken back<br>`did.discard` Import thrown away<br>`did.leave` {count} line left out / {count} lines left out<br>`did.answer` Answer saved<br>`did.category` Category set for {count} line / Category set for {count} lines<br>`did.save` Line saved<br>`changed` Your transactions changed meanwhile. Look at the lines again before you add them. |
| failed | `bad.kind` {file} is not a kind of file we can read.<br>`bad.damaged` {file} is damaged.<br>`bad.locked` {file} is protected by a password. Save it without one and try again.<br>`bad.size` {file} is larger than {limit}.<br>`bad.lines` {file} has more than {limit} lines. Download a shorter time.<br>`bad.empty` There is nothing in {file}.<br>`bad.offline` There is no connection. {file} waits here.<br>`bad.key` The AI service refused your key.<br>`bad.answer` The AI service could not read {file}. A sharper picture may help.<br>`bad.holdings` {file} is a list of holdings. Import it in Investments.<br>`bad.backup` {file} is a backup of CashFlux. Restore it in Settings.<br>`again` {file} was imported on {day}. |
| nothing there | `empty.title` Fill an account from your bank<br>`empty.text` Download a file from your bank and choose it here. You see every line before anything is added.<br>`none.account` Add an account first<br>`none.account.do` Add account<br>`none.found` No import matches<br>`none.clear` Clear search |

## 9. Missing

**Kernel, `documents.API`** (#481), all of it. The page passes on bytes and answers; every reading, comparison, sum and count is the kernel's.

```go
type API interface {
	Page(ctx context.Context, view View) (Page, error)
	Review(ctx context.Context, importID string) (Review, error); Details(ctx context.Context, importID string) (Details, error) // unfinished; finished
	Read(ctx context.Context, importID string, file File) (Outcome, error) // on the device; saves an unfinished import
	Offer(ctx context.Context, importID string, ask Ask) (Offer, error) // Ask: file or categories; sends nothing
	ReadWithService(ctx context.Context, importID string, offer Agreed) (Outcome, error) // sends exactly what the offer named; an offer works once
	Answer(ctx context.Context, importID string, question QuestionKind, choice string) (kernel.Receipt, error)
	SetColumns(ctx context.Context, importID string, columns map[Column]int) (kernel.Receipt, error); SetStatement(ctx context.Context, importID string, start, end *money.Money) (kernel.Receipt, error)
	Decide(ctx context.Context, importID string, d Decision, lineIDs ...string) (kernel.Receipt, error)
	EditLine(ctx context.Context, importID string, line LineEdit) (kernel.Receipt, error) // a new ID adds one
	Categorize(ctx context.Context, importID, categoryID string, lineIDs ...string) (kernel.Receipt, error)
	Add(ctx context.Context, importID string, seen kernel.Stamp) (kernel.Receipt, error)
	TakeBack(ctx context.Context, importID string, keepChanged bool) (kernel.Receipt, error); Discard(ctx context.Context, importID string) (kernel.Receipt, error)
}
type View struct { Search, AccountID string; Done int }; type Page struct { Today time.Time; CanEdit bool; Accounts []Choice; Limits Limits; Answer Answer; Concerns []Concern; Open, Done []Row; DoneCount int }
type Answer struct { Case Case; File, Account string; Through, Others time.Time; Count, Lines, Need int }; type Concern struct { Kind ConcernKind; ImportID, File, AccountID, Name string; Amount money.Money; From, To time.Time }
type Row struct { ID, File, Account string; Kind Kind; From, To, At time.Time; Counts Counts; Off *money.Money; Unread, Waits, TakenBack bool }; type Counts struct { Lines, New, Here, Left, Need int } // New+Here+Left+Need == Lines, always
type File struct { Name, MIME string; Data []byte; FileID, AccountID, TransactionID string; Keep bool } // FileID instead of Data: one from Files
type Outcome struct { kernel.Receipt; ImportID string; NeedsService bool; Known time.Time } // Known: already imported then, as ImportID
type Offer struct { Agreed Agreed; Service string; Through Through; Size int64; Cost *money.Money; Lines int; Blocked Blocked } // Blocked: noKey limit offline
type Review struct { Row; Stamp kernel.Stamp; CanEdit bool; AccountID string; Questions []Question; Columns []FileColumn; Categories []Choice; Sums Sums; Check *Check; Lines []Line; Receipt *Receipt }
type Question struct { Kind QuestionKind; Example string; Options []Choice; Chosen string; Open bool } // account order decimal sign receipt
type Sums struct { In, Out money.Money; Before, After *money.Money; Owed bool }; type Check struct { Start, End, Off money.Money; From, To time.Time; Line int } // Line: where a running balance stops adding up
type Line struct { ID string; Number int; Raw string; Day time.Time; Text, CategoryID, Category string; Amount *money.Money; State State; Ask AskKind; Problem ProblemKind; Others []Other; FromAccountID, TransactionID string }; type LineEdit struct { ID string; Day time.Time; Text, CategoryID, FromAccountID string; Amount *money.Money }
type Other struct { TransactionID, Name, Account, Category, File string; Day time.Time; Amount money.Money; Source domain.TxnSource }
type Details struct { Row; AccountID, FileID string; Check *Check; Lines []Line; Changed, Ticked int; CanTakeBack bool; TakenBackAt time.Time }
type Decision struct { Kind DecisionKind; TransactionID, AccountID string }; type Receipt struct { Shop string; Total, Rest money.Money; Lines []ReceiptLine; Fits []Other } // Kind: same other transfer again leave wait cash split; ReceiptLine{Text, CategoryID, Category; Amount}
```

What it must hold, best specified in `formal/documents`, as for reconciling. It fixes #617, #618, #620 and #621:

1. **Never twice.** A transaction's id follows from its source line: account and bank id, else account, day, amount, original text and occurrence. The import remembers each line and its transaction, also after that is renamed, moved, merged or deleted; the line is then "already here", or `ask.deleted`. Adding twice, also on two devices, gives one set.
2. **Never silent.** `Counts` add up. `Add` refuses while `Need` is not 0 or a `Question` is open, and returns `kernel.ErrConflict` when a line would now be decided differently.
3. **One step back.** `Add` and `TakeBack` are one commit each, with funds, tasks, rules and links. Older imports are taken back by `SourceDocID` when they are `RowsLinked`; for the others `CanTakeBack` is false.
4. **Asked each time.** The service gets nothing without an `Agreed` made for that very file. It is reached through a port of the host, which also keeps the monthly limit. Unfinished imports are records of the household: the lines and a checksum. The file itself is kept only in Files, or while it waits to be read. Categories are ids and reasons are codes. The name of a file is kept, which Duplicates needs too.

**Other areas and pages.** Transactions: `/transactions?document=<id>`, and "Split by a receipt" linking here. Rules: the one function that decides (#563). Files: keep a file with the id of its import. Settings: `?view=ai` for key and limit. Duplicates: a line answered "Another one" counts as kept apart.

**For the coordinator.** The name in the menu; `review`, `line`, `takeback`, `file` and `document` in the table of address words. For "share a file to the app" (#484), Werks has `pwa.ShareTargetConfig`; the shell has to receive the file and open `?open=new` with it. **Shared parts**: `RecordOpts.ActionsLast`, asked for by Duplicates, also for the questions here. **Widgets, Werks**: nothing.
