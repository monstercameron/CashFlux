# Decisions on the page designs

All designs in `docs/port/design` are accepted with the decisions below. Where a design says something else, this file wins; change the design when you next touch it. A new question goes to the coordinator, and its answer goes here.

## 1. One definition, one owner

A figure that stands on two pages comes from one function. The owner writes it, proves it where it makes money, and names it in the pull of its area. Everybody else calls it.

| Figure | Rule | Owner |
|---|---|---|
| Spent, income, kept (#549, #554, #922) | Split lines count by their own category and tags. A linked refund lowers spending on the purchase's day from the refund's own day on (not when it is dated after today), and not when either of the two is left out of reports (a refund left out of reports lowers nothing); it is never income. Money back marked on an incoming transaction without a linked purchase lowers spending in its category on its own day and is never income; it is no payment (`counted.Entry.IsPayment`), so it is not in the number of payments, the average, the middle or the largest one, and a day with only money back is a day without spending; once linked to a purchase, the linked-refund rule applies and it is never counted twice. Transfers count as neither. Transactions dated after today are listed and never counted. | Kernel C |
| Whose a payment is | The member named on the split line; else the members named on the payment; else, when the account belongs to one person alone (no shares), that person; else nobody, which is the household (`domain.Transaction.EffectiveLineOwners` / `LineBelongsTo` / `LineBelongsToHousehold`). "No one" in a filter means the last. Archived accounts keep counting for money that came and went, not for what somebody owns now. Home, Reports, Transactions, Studio, and individual budgets use it. | Kernel C |
| Months covered (#557) | Cash today, divided by a usual month of what has to be paid. **Loan payments count, also when they are booked as transfers**, because they still fall due without income. **What is paid to a card beyond what was bought with it counts too**, because that money leaves the account: for each card, over the same whole months, what was paid to it less what was bought with it, never below zero and never more than was owed. A card that is paid in full each month adds nothing, also when it is paid a month later. One payment is no pace, and neither is the part of a payment that is more than twice every other. A month that is not complete does not count as a month. The rule is `PaidOffCards` in `internal/cashflow`, proved in `formal/lean/CashFlux/CardPayoff.lean`. | Kernel G |
| The health score and its factors | One score in the app, on Health and Home. Credit has none. The points add up to the score. | Kernel G |
| What falls due (#581) | One list of dues, without paid, paused and cancelled ones, for Bills, Accounts, Home and Planning. | Kernel B |
| The cash forecast | From that list plus what is entered for later days. | Kernel B |
| The order of debts, months left and interest | Fix my finances, Allocate and Loans call Debt. | Kernel F |
| Free to share out, and the month's part of a goal (#570) | Goals gives each goal its part of the month, Allocate the money beyond it. | Kernel E |
| You can spend (#537) | Cash, less overdrawn cash accounts, less late items, less bills still open, less the goals' part, until the last day of the month. An overdrawn cash account is not part of "cash and savings" (`accountkind.Spendable` stays as it is), and comes off first as a line of its own ("Overdrawn accounts"), because that money has to be found first. Every item counts once: a paid bill is not taken off again, and a bill charged to a card is not taken off, because the card's own payment is. Late items, and money shared out that still has to be transferred, each have a line of their own. The lines add up to the cash exactly, chart and headline agree, and Home, Goals, Allocate, Planning, idle cash, the assistant and `safe_to_spend` show the same number. | Kernel C |
| Money set aside for goals (#584) | What is already set aside for goals in the accounts that count comes off "You can spend", as a line of its own, next to what goals still ask for this month. `goals.BuildAccountReservations` says how much it is, for each account at most what the account holds. Setting money aside therefore does not change the result. When the bills need some of it, the app says how much. | Kernel B |
| The amount to keep | What the household wants to have in cash at all times comes off "You can spend" once, as its own last line, and only when somebody set it: a default takes nothing off. It is another amount than what is set aside for goals, and no cent counts for both, also when a goal's account is among the cash. It stays out of what bills and goals leave, so it never makes the answer negative; the app says how much of it is missing. It is about the cash of the whole household, so it does not count on the page of one member. `saving.ToSpend` takes it off for Home, Allocate and "Can we afford it?", and idle cash and `safe_to_spend` follow. `saving.Daily` says on Home and Planning alike when a later day ends below it. | Kernel G |
| Figures written by a household | One package for Studio, custom pages and Home. Studio's figures come from the same functions as the pages (`internal/lookback` for `report_*` habits, spend-free days and payees; the old `internal/reports` package is not called by `report_*`). | Kernel K |
| Contents of files | One `kernel.Files` for every page. | Kernel L |
| First steps | Home's four. Help and Setup read the same list. | Kernel L |
| Which possible copies are still open | In `internal/dedupe`, for every page that mentions them. | Kernel J |
| Budgets starting mid-period | A saved budget always begins on the first day of one of its periods. One that does not, from an older app, a restored copy or another device, is moved to the start of its period when it is read or received (`budgeting.MendFirstDay`): the whole amount it had on that day and all spending of that period then count. The one exception is a budget whose recorded amounts all belong to later periods, which begins with the next period. Counting a period in part (`budgeting.ActivePeriod` / `ActiveRange` / `ActiveOn`, the one definition for every page) stays only as the safe reading until a budget has been moved. | Kernel E |
| When a budget is expected to go over | One payment is no pace. What was spent besides bills only goes on when it was spent on two days or more of the period; several payments on one day count as one. Bills that are known still count, and what is over is over. `budgeting.ProjectBudgetPace` is the one rule for every page, and all budgets together expect no more of what a budget spent once. What a saving budget puts aside goes on after one payment. | Kernel E |
| Bills of a debt in a budget | Every transfer to the debt counts once, on its day, in one bill of the debt: parts add up to the same as the whole, and a part does not free the rest. What more is paid to a loan counts too; what more is paid to a card is for what was bought with it and does not. What is still due is asked from `repay.Household.Rest`, as on Bills and Home (`budgeting.StillDue`), so a payment that came early or made up for last month is known. Proved in `CashFlux.BillParts`. | Kernel B |
| What is gone of a budget | One figure on every page: what its categories count, bills that were paid by transfer, and, once a period is over, what it put aside for bills that are spread over months. So such a month can be over its limit without a payment for it. The month in which the bill is paid counts its own part only, and a year counts the bill once; the months ahead in the year view show the parts too. `budgeting.Status.Stands` says it for a period and `budgeting.AlsoGone` for any days; Budgets, Health, Notifications, Home and the assistant ask them. Proved in `CashFlux.Gone`. | Kernel B |
| Waiting transfers to or from an archived account | A waiting transfer counts nowhere and is not listed when either its source or destination account is archived, and comes back when the account is unarchived. `waiting.Counts` (with `waiting.Filter` / `waiting.Active`) is the one rule; "You can spend", Allocate, Sweeps, Planning, Goals, Workflows, formulas and the assistant all ask it. | Kernel E |
| Closed reconciliations | A closed reconciliation opens again after any change that alters its balance, also the opening balance, currency or kind of the account. `accounts.reopen` watches both transactions and accounts and checks `reconcile.Holds`. | Kernel C |
| Cleared on a transfer | Cleared belongs to one side of a transfer. Editing one side changes the other side's only when that is what the person changed (`transactions.editTransfer` updates the other side's cleared mark only when `Cleared` changed; bulk `Change` does so only when `Cleared` is set). | Kernel C |
| Record shape on write | Any record changed by any way of writing keeps these: a transfer side has no category, splits, money-back mark, bill or subscription (`domain.Transaction.JoinTransfer` / `ClearTransferExtras`); a split payment has no category of its own (`SetSplits` / `SetCategory`); categories fit the direction (`domain.CategoryFits`: expenses and money back never take an income category); money back is not in an income category. Older saved records are named by `internal/integrity` and not changed silently (ADR 0002, rule 11). | Kernel C |

## 2. Saved data

- Nothing saved is changed without the person knowing (ADR 0002, rule 11). A wrong saved amount is shown, explained and corrected by the person, or repaired after they agree, with a copy that can be put back.
- **Exchange rates** are kept as exact fractions, not `float64` (Kernel D). Reading an old file takes the decimal number as it was written.
- **Changing the main currency** (#619) needs a rate, shows the result first and can be undone. Going there and back gives the same rates.
- **Alert limits and income in currencies without cents** (#649): show what the saved limit means today and ask once. Do not guess.
- **Loan payments already booked** (#561) stay as they are. From now on interest is an entry of its own. A loan whose past payments took off too much says so and asks for the balance the lender gives.
- **Old "saved" amounts of goals** become "not tied to an account", and the person says where the money is.
- **Formula names** (`alloc_*`, `pool_*` and others) keep their meaning. A new meaning gets a new name.
- **One amount to keep** replaces the three of today. It starts with the largest one already set and is changed in the Bills form.
- **Alerts on saved views** of Transactions keep working until their owner has turned them into a budget or removed them.
- **Saving** (#695): what changed is written after each command, a moment later, several commands together and one save at a time. The whole household is written at the first save, when many changes lie beside it and nobody looks at the window, and after 1,000 changed records in any case, because that takes more than a second for a large one. It is saved when the device's transaction has completed, and the state before stays readable until then. Storage and encryption are those of the current app (`internal/saved`), and so is the format up to version 2. Version 3 the current app refuses to open. So the household is kept as it was before its first save in a newer version, in the same transaction, and later saves leave that copy alone. Without room for it nothing is saved, and the person is told. `saved.GoBack` puts it back; the current app does not have it yet. The app offers once to ask the browser to keep the data when space runs low, and Settings shows the answer. The app says nothing while this works. When it does not, one message on every page says why, offers a copy and stays until it works again. What cannot be opened is never written over: saving stays off and nobody can enter anything until the person decides, and a copy of the original is kept. Two windows: one without changes of its own follows the other, one with changes stops saving and lets the person download a copy before it opens what is saved. Nothing is merged silently. `formal/saved/Windows.tla` and `Before.tla` are the models, `internal/keep` the code (Kernel A).
- **Stored files that belong to nothing** (#601): CashFlux deletes by itself only contents that this version stored, and only when no record, no change that can still be undone, no other household or copy on the device and no other window names them. If one of these places cannot be read, nothing goes. Whatever an earlier version stored is only listed on Files, where a person can download it and delete it.

## 3. Addresses

The words below join the table in the design language. A word means the same on every page.

| Word | Meaning |
|---|---|
| `open` | `new`, a record's id, or the name of a drawer |
| `view` | which view of the page |
| `account`, `category`, `member`, `bill`, `goal`, `transaction`, `document` | only what belongs to that record. `category` includes its subcategories. `member=none` is the household's |
| `shop`, `bank`, `kind`, `tag`, `flow`, `state`, `source`, `min`, `max` | filters |
| `from`, `to`, `month`, `year`, `day` | days, last day included |
| `against`, `sort`, `group`, `show`, `split` | how it is shown |
| `amount`, `extra`, `title` | fill in a form or a trial |
| `review`, `line`, `takeback`, `file`, `why`, `send`, `undo` | the drawer or step of that name |
| `about` | what a question to the assistant is about |

Accounts' transfer form (`/accounts?open=transfer`) reads `amount` and `day`. Goals' form reads `title`, `amount` and `member`. Investments links "sold" to `/reports?view=tax`, Reports links a sale to `/investments?open=<id>`. In Household `open=new` adds a person, and with `view=split` a cost.

Old addresses go into `moved` in `internal/webui/pages.go` (Integration): those listed by Settings, Studio, Assistant, Reports, Recurring and Custom pages.

## 4. Menu and names

- "Household" moves to the end of "Every day". "Documents" is called **Imports**; its address stays. "Your pages" stands between "Understand" and "Set up".
- "Debt" has the views Plan, Loans and Cards. `internal/webui/pages.go` hands Loans and Cards to `debt.Page`; no page imports another. Each view draws its own answer.
- A balance "needs confirming" on every page, not "a check".
- `?` opens `/help?view=keys`. Ctrl+Z is not bound outside text fields.
- The version and the changelog are on About; Help links there.

## 5. Page by page

- **Activity:** entries are kept 12 months, the values undo needs 90 days. Undo is refused when something left behind would point to a record that is gone, unless those changes go with it.
- **Admin:** the page only shows; the console on the server keeps the actions.
- **Allocate:** the step Fix my finances stands on comes first, until the household chooses its own order. The proposed safety and access values are defaults that can be seen and changed.
- **Assistant:** every member can read every conversation, and the page says so. Nothing is sent without a press.
- **Bills:** "Mark as paid" stays one tap with Undo and books the payment. An import has to recognise that payment (Imports and Duplicates). Repeating transfers between own accounts come later, as an issue.
- **Bills, another day:** one payment can be moved to another day or skipped. It keeps the day of its schedule as its name, so paying, skipping, matching and undoing always mean the same payment, and the payment after it stays on its own day. The new day is not before today and lies between the payments before and after it. A new amount, rhythm or start takes away a move that no longer fits, and undoing the change brings it back. The day it was moved to stays stored until the next payment is moved or the schedule goes on, so that undoing a payment finds it.
- **Categories:** no colours. Saved ones stay in the data. Budgets says when its income names a category that is gone.
- **Credit:** no score. "This is not a credit score" stands under the answer.
- **Custom pages and Home:** taking a tile off a board never deletes it. Home changes its design. `studio.Tile` may be exported beside `Page` and `Copy`; it is the only page package that may.
- **Debt:** accounts left out of the household's totals are always outside the plan. Apart from rounding to whole cents, avalanche never costs more interest than snowball for the same payments (#334). Interest is rounded for each debt and month: with two debts of about $20 beside one of $9,704.75, avalanche costs $3.26 more over 175 months, and both figures are right.
- **Duplicates:** the same payment on two days close together, and transfers entered twice, are found as well, always under "Might both be real".
- **Files:** a member sees a file when they may see what it belongs to. Contents are deleted without being asked only when this version kept them and no record, no undo, no copy and no other household on the device names them. Older contents that belong to nothing are listed on the page, can be opened and saved, and go only when a person deletes them. When one of these places cannot be read, nothing is deleted.
- **Fix my finances:** an order picked on Debt wins. Texts on tax, limits and credit reports are checked against official sources before they are shown.
- **Imports:** one way to import for the whole app, at `/documents?open=new`.
- **Imports, the old screens:** an exception to rule 1. `internal/screens/documents*.go`, `import_*.go` and `receipt_split_flow.go`, with `appstate.StageCSV`, `Stage` and their commits, still import on their own. The kernel works on a review that is saved, which these screens do not have, so switching them would mean rebuilding pages that go away. They are deleted in the same commit that puts the new page in their place. Until then `internal/kernel/apphost/oldimport_test.go` checks that a file that went through one of them is not booked again by the other.
- **Investments:** custom charts belong to Studio, index and targets to the household's data.
- **Loans:** an account can say which part of a payment is taxes and insurance; that part never lowers the debt.
- **Menu:** each member arranges their own: hide a group or an entry, bring back a group or everything, mark favorites, change the order, and make groups with pages and links and one of three layouts. It is only about looking. A page that the household left out in the settings stays out for everybody, and the search finds what somebody hid. The rules are in `internal/kernel/menu`, and the pages the app has are in `internal/apppages`, which the menu, the settings and the kernel read. A typed link is a path of the app or begins with https://.
- **AI services:** there is one way to them, `internal/kernelread/aidesk`. An area asks a `Desk` for a job, and the desk applies the monthly limit, books what it cost and names what went wrong. `internal/aiservice` is the one implementation, over the browser or the server. No page and no area talks to a service itself. Only the questions about the household in the settings still go through `settings.Host`.
- **Smart+:** a suggestion from a service has a plus on its border, so that it is told apart from one of a rule or a past payment. The app asks for them by itself only when the person switched the service on in the settings.
- **Notifications:** no selection of several, no line about members who only look. Browser notifications outside CashFlux intentionally tighten today's app: they re-check the app lock directly before sending, use neutral copy ("You have a new alert in CashFlux" / count) when an app lock is set up (or amounts are hidden on this device) so amounts and payees never leak, collapse more than 3 new alerts from one check into a single count notification, and fall back to the registered service worker's `showNotification` when `new Notification(...)` throws (Chrome on Android).
- **Plans and About:** the page never promises what the code does not do. Cloud says "CashFlux Cloud is not open for subscriptions yet." until the connected server says that checkout is possible (`settings.Plan.CanSubscribe`). Only then a page names its prices, a trial or a way to subscribe (Dec 23). Prices stay as they are and come from `internal/cloudoffer`. About uses the corrected sentences of section 9a of its design. Plans may use the settings area.
- **Reports:** one "How this is computed" for the page. No new snapshots; old ones can still be read and removed.
- **Rules:** undo restores the earlier categories. If one of the transactions was changed or deleted since, it says so and changes nothing (#424). This is how undo works for every command. The old app looked only at the category, and skipped a deleted transaction and restored the rest.
- **Settings:** eleven sections in three groups. No music, no quote, no lock screen greeting for now. Wanted difference from today's app: the emergency pack names the first household owner (roles resolved through `memberrole`, falling back to the first member only when there is no owner), rather than `Members()[0]`, which could name a child or viewer.
- **Look:** six themes in place of the old sets, and Spanish as the first language besides English. The standard look and English stay what a new household gets.
- **Search:** one window for everything, opened with Ctrl+K or the button in the top bar. "/" stays the search of the page, and "g" the search of the menu.
- **Setup:** a first visit starts with an empty household and offers the sample. Every ISO 4217 currency can be chosen, with its own number of decimals (Kernel D).

## 6. Shared parts of `internal/webui/design`

One part per need. Where two designs name the same thing differently, this is the name.

| Owner | Parts |
|---|---|
| Forms and filters | `RateInput`, `DecimalInput`, `EntriesInput` (also what Studio calls `RepeatInput`), `Worksheet` (also what Planning calls `Tryout`), `AmountRows`, `EvaluateAmount`, `FormulaInput`, `KindOptions`, `Filter.Several`, `Filter.Range`, `TimeShown` with `RangeOf`, and in `EditorOpts`: `Says`, `SaysFirst`, `Links`, `Actions`, `InPage`, `GiveUp`, `Final`, `Reload`, `History` |
| Lists and boards | `Row.Switch`, `Row.Picture`, `Row.Rows` with `Folded`, `RowsOpts.Keys`, `BulkAction.Open`, `Selection.End`, `RecordOpts.ActionsLast`, `Arranger` with `More`, `MenuRows`, `PageMenu` with `More` and `Arrange`, `Smart`, `TrendOpts.Floor` |
| Words and frames | `RateText`, `Decimal`, `Months`, `Percent`, `Bytes`, `Moment`, `Clock`, `ShortMonth`, `ValueText`, `Written`, `OpeningPart`, `Beside`, `Topics` (index beside sections, in `PageOpts`), `PageOpts.Step`, `SettingList`, `NewSaved`, `ConfirmName`, `Shortcuts`, `PickFiles`, `FileView`, `DownloadFile` (also Reports' `Download`), `Print`, `Workbench` |

A part gets the signature the design proposes. Where two differ, take the smaller one that serves both. Text pages use `h.P(ds.Prose, …)`; there is no `design.Prose`.
## 7. Port rules decided by the owner (2026-12-23)

- **Random numbers in kernel tests:** `_test.go` files under `internal/kernel` may import `math/rand/v2` (enforced by `tools/kernelgate`). Shipping kernel code may not, the older `math/rand` remains disallowed, and no other entry in the gate import list changes. Tests use a fixed seed or print the seed on failure so every failure can be repeated.
- **Combining changes on sync (#752):** on the port branch, devices combine their changes when they sync instead of letting an established device overrule the others. When two devices changed the same entry without knowing of each other, both copies are kept and the person decides, as #752 describes.
- **Screen-reader verification (#797):** a page issue may close when its automated checks are green and its manual screen-reader steps are recorded in `PHONE_CHECKLIST.md` ("steps in the checklist; tried by a person before release"). One full manual pass with a real screen reader across all pages blocks release under #797. Real-phone testing is not covered by this rule and still requires physical devices.
- **App mark and icons (R7-12-1):** the dial with the red needle (as drawn in `cmd/cashflux-web/index.html` and the top bar) is CashFlux's mark everywhere — in the browser tab (`web/favicon.svg`, `web/favicon.ico`), on home screens (`web/icon-192.png`, `web/icon-512.png`, `web/apple-touch-icon.png`), and inside maskable cutouts (`web/icon-maskable-192.png`, `web/icon-maskable-512.png`). `tools/genicons` generates every raster icon deterministically from `web/favicon.svg`.
