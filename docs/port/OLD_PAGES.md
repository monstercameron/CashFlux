# What the old pages still work out themselves

This is the list for the day the old pages are taken out. It names every place where an old page still
counts, chooses or looks at the clock itself instead of asking the kernel. The new pages do none of this:
they show what `internal/kernel` answers.

- The line numbers are those of commit `ea1a925a4`. A line is one that calls a package that calculates.
  The list was made from these calls and from the clock (`time.Now`), not by reading every file, so a sum
  written out by hand in a file that calls nothing else can be missing.
- "Nothing of it is used any more in …" means that other old pages take something from this file, often only
  a small helper. These have to go first or together with it.
- A file that is not in the table only draws. It can go with its page.
- Events, Activity, Artifacts, Household, Help, About, Plans, Admin and Fix My Finances work out nothing
  about money themselves.

## All old pages go at once

The new app takes the place of the old one as a whole, in one version. There is no version in which a
household has both the old and the new Imports ([DECISIONS.md](DECISIONS.md), #617). "Can be deleted
when" in the table below tells what has to be ready first; it doesn't mean that single pages are swapped
before. Until the switch nobody changes the old import page, except for defects that lose or double money.

### Must not run side by side

An old page is in question here when it writes something past a record that the kernel keeps. The kernel
owners answered from reading the code. Nobody tried both pages on one household.

| Page | Must not run side by side | Reason |
| --- | --- | --- |
| Imports | **yes** | The old page doesn't know what the new one brought. A payment that was corrected since is booked twice (#617). |
| Goals | **yes** | The payday split (`goals_waterfall.go`) doesn't count what was set aside on the new page and offers the part of the month again, until #731 lands. Quick funding (`goals_allocate_form.go`, `goals_row.go`, `goals_earmarks.go`) sets money aside without an entry, so the new page asks for more in that month. "Archive" leaves the money of a goal set aside (#592), and "reset to zero" empties its log without an entry. |
| Assistant | **yes** | The old chat saves a conversation with its text only: what was shared, proposed and agreed is lost, and an answer on its way is overwritten. It changes records directly, so a payment or a to-do that both add is there twice. The summary and the helpers on a schedule have their own memory, so people are told twice and the service is paid twice. |
| Settings: main currency | **yes** | The old page saves the new currency only. The exchange rates, the amount for everyday spending and the limits of alerts keep their old numbers, which then count in the new currency (#619). The old income and limits are divided by 100 in every currency (#649). |
| Setup: main currency | **yes**, when it is opened again later | The old wizard keeps the rates when the currency changes. In an empty household this does no harm. |
| Setup: first account, members and income | **yes**, when it is opened again later | The old wizard adds the account and the person each time, without looking whether they are there. The account then counts twice with its opening balance, and a debt gets the sign of the old app (#530). The income is kept in a second place: the old wizard writes one typed amount, the new one a payment that repeats, so changing one leaves the other as it is, and budgets set to the typed amount don't notice. |
| Studio: figures | **yes** | The old page saves a name and a formula only, so a title, a unit and an explanation are lost. It also deletes a figure that new tiles use. |
| Studio: tiles | **yes**, after a tile was changed in the new Studio | The kernel reads its own record of the tile then. What the old designer saves shows only in the old app. No money is doubled. |
| Custom pages | **yes**, after a page was changed in the new app | The old page doesn't know the new tiles, and what is changed there on an old tile doesn't reach the new page. |
| Rules | **yes**, until the old screen goes through the kernel (queued) | The old form drops every condition after the third, so the rule files payments it wasn't meant for. "Apply to existing" has no step that the new page can undo. |
| Workflows | **yes**, until the old schedule asks the kernel (queued) | Two engines run the same workflow. |
| Transactions | **yes**, once an account was matched with a statement | The old page changes and deletes payments past the kernel, so nothing that follows from a change happens: an account goes on saying that it is matched although its balance no longer fits, and later changes on the new page don't put that right. A payment that is taken out of an event there is proposed again (#725). Deleting a transfer takes both sides and their links with it. Not checked: changing a transfer in the old form, the other things that follow from a change (`apphost/hooks.go`), the calendar. The marks of #530 are safe in the forms that were read, once the store sets them. |
| Bills & recurring | **yes**, after the amount to keep was set on a new page | The amount is stored in two places then. The old page and the payday check of the old Home go on with the old one, so both apps can disagree on whether the money lasts until payday. No payment is booked twice, also not after a bill was moved; a moved one that was only marked as paid can look open on the old page. |
| Backups: putting an old copy back | **yes** | It replaces the whole household in one go, with its history. What the new pages did since the copy is gone and can't be undone, and the old page makes no copy first when an earlier state is chosen from the list. A file that was deleted since can be back in the list without its contents. |
| Activity | no | Undo of the old page compares every record with what the change left behind, and refuses when it is different by now. The kernel takes back what the kernel changed. Both write into the same history. |
| Files | no | Adding, renaming and deleting go through the kernel. |
| Duplicates | no, but better at once | A pair that was kept apart on the new page is offered again on the old one. No money is lost or doubled: merging goes through the kernel, and a line that was deleted there is asked about at the next import. |
| Household, Categories, Allocate, Budgets, Debt payoff, Loans, Investments, Planning, Fix my finances, Events | no | They write through the kernel, or change only the record itself. |
| Accounts | no | The page writes through the kernel, which keeps the marks of #530. The calls were looked for; not every form was read. |
| Credit | no | The old page changes the limit of a card past the kernel, and only that. The last change counts. |
| Home, Net worth, Reports, Financial health | no | They show figures. The tiles of Home are kept apart from those of the old Home, so one arrangement doesn't change the other. |

### The way back

Somebody can open a household that the new app has saved with the older one: from the cache, in a tab
that stayed open, or on another device.

- **Saving must not be switched on before `SchemaVersion` is above 2.** The older app opens a household of
  version 2 without a word. With its next save it drops everything it doesn't know: moved bill days,
  pauses and entries of goals, marks of debts, the lots of a sale. Version 3 comes as a commit of its
  own ([DECISIONS.md](DECISIONS.md), section 2).
- **From version 3 on the older app refuses.** It sets a copy aside, stops saving and shows a banner. "Start
  fresh" keeps the copy. The banner calls the household unreadable, which is wrong, but versions that are
  out can't learn better any more.
- **A tab that stayed open can't overwrite it.** Each save compares the generation of the household in the
  same step in which it writes. The old tab says that another page has saved, and stops.
- **With a server there is a gap.** There the older app goes on saving after it refused, because the copy of
  the server may take the place of the one on the device. As long as the new app sends nothing to the
  server, the older household of the server would replace the newer one. So the new app doesn't save
  the household of somebody with a server before sync is in it, and says so. That makes sync a condition for
  the release.
- **Another device** has its own storage and notices nothing before sync is there.
- **Without a network** the older app starts from its service worker, and the new one has none yet. The old one doesn't go
  before the new one starts offline and takes over from that service worker (#755).

`TestThisAppKeepsWhatANewerOneSaved` holds this for the code of `main`, for a tab that stayed open and for a
later start (commit `ef76b08f`, green in run 51183985996; the test doesn't land). The case with a server and
the one with another device were only read in the code.

A browser test opens one household with both builds at one address, there and back (commit `363dcb09`, green in
run 51194657840, not on the branch yet). Each app opens what the other saved, a tab of the current app that
stayed open turns read-only when the new one saves, and an open window of the new app follows what the current one
saves. It is no proof for the switch: both builds still wrote version 2, and it only added to-dos to the example
household, without an app lock, a second workspace or a server. It runs again once version 3 is in, and then
the current app has to refuse.

## Packages that only old pages use

Nobody audited the figures of these packages. They can go with their page.

| Package | What it works out | Used by |
| --- | --- | --- |
| `internal/vitals` | The gauges of debt and credit in the yearly report | [reports_vitals.go](../../internal/screens/reports_vitals.go), and `internal/reportview` for the other old report screens |
| `internal/coverplan` | Which goals cover an overspent budget | [budgets_coverall.go](../../internal/screens/budgets_coverall.go) |
| `internal/goalhistory` | What was paid in by month, and how many months a goal is behind | [goals_contrib_history.go](../../internal/screens/goals_contrib_history.go) |

`internal/spendpattern` is not one of them: the new assistant uses it too, so it has to be right.

## What each old page works out

| Page | File and lines | What it still works out itself | Can be deleted when |
| --- | --- | --- | --- |
| Home | [dashboard.go](../../internal/screens/dashboard.go) 180, 189, 244, 482, 484, 1115, 1700 | The figures of formula tiles, which accounts and transactions belong to the person viewed, the findings, and its own division of an amount; takes today from the browser (69, 93, 167, 176 …) | #299 has taken the page's place; nothing of it is used any more in Assistant, Categories, Custom pages, Debt payoff, Duplicates, `generic_list.go`, Goals, Documents, Investments, Net worth, Studio, Planning, Bills & recurring, Reports, Transactions, Rules, `surface_tiles.go`, To-do |
| Home | [dashboard_hero.go](../../internal/screens/dashboard_hero.go) 140 | How the budgets stand, for the first card; takes today from the browser (199, 273, 539, 608) | #299 has taken the page's place; nothing of it is used any more in Reports |
| Home | [dashboard_resume.go](../../internal/screens/dashboard_resume.go) 103, 158 | How much is still to be given to a budget, and what waits for review; takes today from the browser (103) | #299 has taken the page's place; nothing of it is used any more in Documents, Goals |
| Home | [dashboard_widgets.go](../../internal/screens/dashboard_widgets.go) 72 | The figure of a single tile | #299 has taken the page's place |
| Home | [month_ready.go](../../internal/screens/month_ready.go) 75, 165 | Whether next month is ready, with the income and bills expected | #299 has taken the page's place; nothing of it is used any more in Budgets |
| Home | [monthly_review.go](../../internal/screens/monthly_review.go) 69, 176, 201, 204, 222 | How each budget closed the month, and whether to offer the review; takes today from the browser (50, 54, 57, 60 …) | #299 has taken the page's place; nothing of it is used any more in Assistant |
| Home | [payday_preflight.go](../../internal/screens/payday_preflight.go) 68, 94, 108, 269 | Which bills come before payday and whether the money lasts, with its own conversion; takes today from the browser (42) | #299 has taken the page's place; nothing of it is used any more in Bills & recurring |
| Home | [next_actions.go](../../internal/screens/next_actions.go) 76 | The order of what to do next | #299 has taken the page's place; nothing of it is used any more in Assistant |
| Home | [quickadd_budget_impact.go](../../internal/screens/quickadd_budget_impact.go) 68 | What a new payment does to its budget; takes today from the browser (52) | #299 has taken the page's place; the dialog in `quickadd.go` is gone |
| Home | [selectors.go](../../internal/screens/selectors.go) 65, 73, 91 | Net worth and the totals of a time for the whole old app; takes today from the browser (58, 65) | #299 has taken the page's place; nothing of it is used any more in Accounts, Assistant |
| Accounts | [accounts.go](../../internal/screens/accounts.go) 166, 167, 195 | Balances as shown, use of a card's limit; takes today from the browser (187) | #311 has taken the page's place; nothing of it is used any more in Allocate, Assistant, Bills & recurring, Budgets, Household, Debt payoff, Studio, Goals, Financial health, Investments, Net worth, Notifications, Transactions, Planning, Reports, Rules, Setup, Home, `sweep_card.go`, To-do |
| Accounts | [accounts_details_model.go](../../internal/screens/accounts_details_model.go) 92, 102, 139 | What came in and went out of an account, its past and expected balance | #311 has taken the page's place |
| Accounts | [accounts_edit_form.go](../../internal/screens/accounts_edit_form.go) 80, 81, 419, 485, 489, 500, 811 | The balance on a day, the difference to a typed one, shares of owners; takes today from the browser (78, 126, 436) | #311 has taken the page's place; the dialog in `accountedithost.go` is gone |
| Accounts | [accounts_row.go](../../internal/screens/accounts_row.go) 288, 289, 632 | The balance and profile of a line, the change of an investment this month; takes today from the browser (632, 738) | #311 has taken the page's place |
| Accounts | [accounts_services.go](../../internal/screens/accounts_services.go) 121, 151, 192 | What services cost in a month | #311 has taken the page's place |
| Accounts | [accounts_tiles.go](../../internal/screens/accounts_tiles.go) 262, 324, 417, 432, 445, 452, 454, 634 … | Own, owe and net worth with its line, cash that lies idle, what can be spent, balances that are old, the conversion of a transfer; takes today from the browser (411, 627, 720, 733 …) | #311 has taken the page's place; nothing of it is used any more in Net worth; the dialog in `accounttransferhost.go` is gone |
| Accounts | [accountaddform.go](../../internal/screens/accountaddform.go) 591, 610, 612 | The shares of owners; takes today from the browser (337) | #311 has taken the page's place; nothing of it is used any more in Documents, Studio; the dialog in `addhost.go` is gone |
| Accounts | [accounts_recurring.go](../../internal/screens/accounts_recurring.go) 149 | Which payments come again, by its own search; takes today from the browser (127) | #311 has taken the page's place |
| Accounts | [provisional_notice.go](../../internal/screens/provisional_notice.go) 37, 50 | How much of a balance rests on corrections | #311 has taken the page's place; nothing of it is used any more in Reports |
| Transactions | [transactions_widget.go](../../internal/screens/transactions_widget.go) 117, 121, 139, 166, 170, 412, 423, 432 … | Which transactions are shown, their order and totals; takes today from the browser (173, 205, 217, 450 …) | #305 has taken the page's place |
| Transactions | [transactions_tiles.go](../../internal/screens/transactions_tiles.go) 75, 76, 98 | What waits for review, doubles and likely transfers, the days of a filter; takes today from the browser (70, 606, 1060, 1538) | #305 has taken the page's place; nothing of it is used any more in Accounts; the dialog in `txncolumnshost.go` is gone |
| Transactions | [transactions_derive.go](../../internal/screens/transactions_derive.go) 30 | The filter | #305 has taken the page's place |
| Transactions | [transactions_scopebar.go](../../internal/screens/transactions_scopebar.go) 251, 254, 257, 258, 277, 293, 325, 326 … | The months to step through; takes today from the browser (51) | #305 has taken the page's place |
| Transactions | [transactions_calendar.go](../../internal/screens/transactions_calendar.go) 42, 47, 362, 374 | The balance and the sums of each day, and bills to come; takes today from the browser (107) | #305 has taken the page's place |
| Transactions | [transactions_statement_review.go](../../internal/screens/transactions_statement_review.go) 84 | What an imported statement adds | #305 has taken the page's place; nothing of it is used any more in Documents |
| Transactions | [transaction_edit_form.go](../../internal/screens/transaction_edit_form.go) 37, 51, 212, 287, 326 | Checks and builds the edited record, and what a shop usually costs; takes today from the browser (37, 287, 326, 469) | #305 has taken the page's place; nothing of it is used any more in Reports; the dialog in `txnedithost.go` is gone |
| Transactions | [txn_countline.go](../../internal/screens/txn_countline.go) 126, 476, 477 | The totals above the list, over its own filter; takes today from the browser (82, 83, 179) | #305 has taken the page's place |
| Transactions | [txn_summary.go](../../internal/screens/txn_summary.go) 32 | The totals of the first card | #305 has taken the page's place |
| Transactions | [txn_flags.go](../../internal/screens/txn_flags.go) 119, 135 | Unusual payments and doubles; takes today from the browser (92) | #305 has taken the page's place |
| Transactions | [txn_flags_schedule.go](../../internal/screens/txn_flags_schedule.go) 52 | When unusual payments are looked for again | #305 has taken the page's place |
| Transactions | [txn_nomatch.go](../../internal/screens/txn_nomatch.go) 275, 306 | Bills that no payment fits; takes today from the browser (53, 56) | #305 has taken the page's place |
| Transactions | [txn_upcoming_strip.go](../../internal/screens/txn_upcoming_strip.go) 71, 105 | Bills still to come this month; takes today from the browser (61) | #305 has taken the page's place; nothing of it is used any more in Budgets, Notifications |
| Transactions | [txn_link.go](../../internal/screens/txn_link.go) 44, 80, 84, 100 | Which payment pays which bill | #305 has taken the page's place; the dialog in `txnlinkhost.go` is gone |
| Transactions | [txn_refundpair.go](../../internal/screens/txn_refundpair.go) 47 | Which money back belongs to which payment | #305 has taken the page's place; the dialog in `refundpairhost.go` is gone |
| Transactions | [txn_smartcat.go](../../internal/screens/txn_smartcat.go) 51, 58, 85 | Which transactions to ask the assistant about, and what its answers change | #305 has taken the page's place; the dialog in `txnsmartcathost.go` is gone |
| Transactions | [txn_catsuggest_modal.go](../../internal/screens/txn_catsuggest_modal.go) 66, 72 | Which other payments of a shop to change as well | #305 has taken the page's place; the dialog in `catsuggesthost.go` is gone |
| Transactions | [txn_splitsuggest.go](../../internal/screens/txn_splitsuggest.go) 68, 88, 122 | How a payment is divided | #305 has taken the page's place |
| Transactions | [txn_v5row.go](../../internal/screens/txn_v5row.go) 24 | The sum of transfers in the list | #305 has taken the page's place |
| Transactions | [transfer_leak.go](../../internal/screens/transfer_leak.go) 66, 72, 82 | How much of the spending is really transfers | #305 has taken the page's place; nothing of it is used any more in Budgets, Reports |
| Transactions | [transfer_review.go](../../internal/screens/transfer_review.go) 124, 159, 170, 202, 341, 361, 499 | Which payments are two sides of one transfer | #305 has taken the page's place; the dialog in `transferreviewhost.go` is gone |
| Transactions | [review_surface.go](../../internal/screens/review_surface.go) 60, 179, 188, 194 | What waits for review and in which order; takes today from the browser (184, 500) | #305 has taken the page's place; nothing of it is used any more in Documents, Assistant; the dialog in `reviewinboxhost.go` is gone |
| Transactions | [review_inbox.go](../../internal/screens/review_inbox.go) 70, 73 | Why a transaction waits | #305 has taken the page's place |
| Transactions | [review_rows.go](../../internal/screens/review_rows.go) 222 | What a shop usually costs; takes today from the browser (222) | #305 has taken the page's place |
| Transactions | [review_suggest.go](../../internal/screens/review_suggest.go) 49 | Which category a payment gets | #305 has taken the page's place |
| Transactions | [receipt_split_flow.go](../../internal/screens/receipt_split_flow.go) 136, 142, 149 | How a receipt is divided into categories | #305 has taken the page's place |
| Transactions | [split_editor.go](../../internal/screens/split_editor.go) 115, 325 | What is left of a split | #305 has taken the page's place; nothing of it is used any more in Budgets, Assistant, Net worth, Home, Reports; the dialog in `txnsplithost.go` is gone |
| Transactions | [merchant_trend.go](../../internal/screens/merchant_trend.go) 30, 57, 78 | What a shop cost by month, with its own conversion; takes today from the browser (78) | #305 has taken the page's place |
| Transactions | [payeeclean_modal.go](../../internal/screens/payeeclean_modal.go) 120 | Which names mean the same shop | #305 has taken the page's place; the dialog in `payeecleanhost.go` is gone |
| Transactions | [savedviews.go](../../internal/screens/savedviews.go) 323, 346 | Whether a watched amount is reached; takes today from the browser (168, 275, 602) | #305 has taken the page's place |
| Budgets | [budgets.go](../../internal/screens/budgets.go) 227, 343, 363, 411, 587, 616, 729 | How each budget stands, average income, pace, age of money, its own conversion of goals; takes today from the browser (154, 312, 333, 389 …) | #323 has taken the page's place; nothing of it is used any more in Accounts, Assistant, Custom pages, Home, Studio, Goals, Financial health, Documents, Reports, Rules, `sweep_card.go`, Transactions |
| Budgets | [budgets_adjustall.go](../../internal/screens/budgets_adjustall.go) 94, 123 | What changing all limits by a percentage comes to; takes today from the browser (98) | #323 has taken the page's place; the dialog in `adjustallhost.go` is gone |
| Budgets | [budgets_annualgrid.go](../../internal/screens/budgets_annualgrid.go) 105, 125 | The plan for the year | #323 has taken the page's place |
| Budgets | [budgets_annual_projection.go](../../internal/screens/budgets_annual_projection.go) 35 | The end of the year | #323 has taken the page's place |
| Budgets | [budgets_autobudget.go](../../internal/screens/budgets_autobudget.go) 64, 148, 310, 321 | Suggested limits and what they do to the plan; takes today from the browser (62, 139) | #323 has taken the page's place; nothing of it is used any more in Assistant, Documents, Transactions, Rules; the dialog in `autobudgethost.go` is gone |
| Budgets | [budgets_coverall.go](../../internal/screens/budgets_coverall.go) 56, 143, 202 | How overspent budgets are covered; takes today from the browser (56) | #323 has taken the page's place |
| Budgets | [budgets_edit_data.go](../../internal/screens/budgets_edit_data.go) 117, 137 | Which budgets can cover another one | #323 has taken the page's place |
| Budgets | [budgets_edit_fields.go](../../internal/screens/budgets_edit_fields.go) 184, 188, 197, 206 | What is left of a limit | #323 has taken the page's place |
| Budgets | [budgets_edit_form.go](../../internal/screens/budgets_edit_form.go) 304, 331, 339, 430, 677 | Suggested limit, and what topping up does; takes today from the browser (520) | #323 has taken the page's place; nothing of it is used any more in Transactions; the dialog in `budgetedithost.go` is gone |
| Budgets | [budgets_edit_raise.go](../../internal/screens/budgets_edit_raise.go) 91, 178 | How much to raise a limit | #323 has taken the page's place |
| Budgets | [budgets_flex.go](../../internal/screens/budgets_flex.go) 94, 128 | What is left for everyday spending | #323 has taken the page's place; nothing of it is used any more in Goals, Reports, Bills & recurring |
| Budgets | [budgets_future.go](../../internal/screens/budgets_future.go) 117, 124, 133, 140, 142, 148, 279, 298 … | Income and spending of the months to come, with its own sums; counts refunds as income; takes today from the browser (76, 232, 259) | #323 has taken the page's place; nothing of it is used any more in Home, Bills & recurring |
| Budgets | [budgets_glance.go](../../internal/screens/budgets_glance.go) 50 | The line of a budget in the overview | #323 has taken the page's place |
| Budgets | [budgets_income_alloc.go](../../internal/screens/budgets_income_alloc.go) 50 | How income is shared out | #323 has taken the page's place |
| Budgets | [budgets_list_rows.go](../../internal/screens/budgets_list_rows.go) 219 | The totals above the list; takes today from the browser (144) | #323 has taken the page's place |
| Budgets | [budgets_monthclose.go](../../internal/screens/budgets_monthclose.go) 59, 61, 74, 78, 96, 154, 158, 432 | How a month closed and what goes over; takes income from transactions before refunds are taken off; takes today from the browser (362, 426) | #323 has taken the page's place |
| Budgets | [budgets_overage_explain.go](../../internal/screens/budgets_overage_explain.go) 59, 71 | Why a budget went over | #323 has taken the page's place |
| Budgets | [budgets_plan_next_month.go](../../internal/screens/budgets_plan_next_month.go) 92, 93, 104 | The plan of next month, and spending without a budget | #323 has taken the page's place |
| Budgets | [budgets_recurring.go](../../internal/screens/budgets_recurring.go) 50, 261, 281, 285 | What bills need of the budgets; takes today from the browser (40) | #323 has taken the page's place |
| Budgets | [budgets_row.go](../../internal/screens/budgets_row.go) 255, 256, 509, 610, 726, 1026, 1034, 1117 | Limit with carried money, free amount, largest payments, the part of each category as a decimal fraction; takes today from the browser (416, 716, 803, 1063 …) | #323 has taken the page's place |
| Budgets | [budgets_row_details.go](../../internal/screens/budgets_row_details.go) 362, 508, 529, 550, 554 | Money of goals in a budget and the payments that count; takes today from the browser (324, 604) | #323 has taken the page's place |
| Budgets | [budgets_row_figures.go](../../internal/screens/budgets_row_figures.go) 97 | Whether an overrun is large; takes today from the browser (69) | #323 has taken the page's place |
| Budgets | [budgets_suggest.go](../../internal/screens/budgets_suggest.go) 255, 261, 273, 336 | A better limit from the past | #323 has taken the page's place |
| Budgets | [budgets_summary.go](../../internal/screens/budgets_summary.go) 117, 129, 187, 317, 336, 407, 850 | Spent, planned and left for the household; takes income from transactions before refunds are taken off | #323 has taken the page's place |
| Budgets | [budgets_targets_ui.go](../../internal/screens/budgets_targets_ui.go) 125, 135, 147, 318 | What a target still needs; takes today from the browser (298) | #323 has taken the page's place |
| Budgets | [budgets_tiles.go](../../internal/screens/budgets_tiles.go) 161, 801, 805, 809, 1222 | The first card and what another method would change | #323 has taken the page's place; nothing of it is used any more in Categories, Goals; the dialog in `budgetbasishost.go` is gone |
| Budgets | [budgets_trackuntracked.go](../../internal/screens/budgets_trackuntracked.go) 136, 138, 183, 314 | Payments that no budget has | #323 has taken the page's place; nothing of it is used any more in Goals, To-do |
| Budgets | [budgets_unbudgeted.go](../../internal/screens/budgets_unbudgeted.go) 87, 189 | Spending without a budget; takes today from the browser (60) | #323 has taken the page's place |
| Budgets | [budgets_view.go](../../internal/screens/budgets_view.go) 86, 97, 188, 193, 199, 213, 240, 277 … | Totals over all budgets, transfers among the spending, its own conversion | #323 has taken the page's place |
| Budgets | [budgets_whyover.go](../../internal/screens/budgets_whyover.go) 86, 95, 96, 97 | Why a budget went over; takes today from the browser (76) | #323 has taken the page's place |
| Budgets | [budgetaddform.go](../../internal/screens/budgetaddform.go) 149, 594, 631 | A suggested limit and the amounts of a template; takes today from the browser (139) | #323 has taken the page's place; the dialog in `addhost.go` is gone |
| Goals | [goals.go](../../internal/screens/goals.go) 49, 60, 80 | What is set aside where, and what goals are funded; takes today from the browser (67) | #329 has taken the page's place; nothing of it is used any more in Accounts, Budgets, Home |
| Goals | [goals_allocate_form.go](../../internal/screens/goals_allocate_form.go) 50, 327, 330 | How money is shared among goals; takes today from the browser (194) | #329 has taken the page's place; nothing of it is used any more in Accounts; the dialog in `goaledithost.go` is gone |
| Goals | [goals_compare.go](../../internal/screens/goals_compare.go) 60, 73, 115, 138 | What paying more into one goal does to another; takes today from the browser (174) | #329 has taken the page's place; the dialog in `goalcomparehost.go` is gone |
| Goals | [goals_contrib_history.go](../../internal/screens/goals_contrib_history.go) 58, 66 | What was paid in by month | #329 has taken the page's place |
| Goals | [goals_earmarks.go](../../internal/screens/goals_earmarks.go) 71, 72 | What is set aside per account; takes today from the browser (222) | #329 has taken the page's place |
| Goals | [goals_edit_form.go](../../internal/screens/goals_edit_form.go) 357, 435, 466 | The monthly amount and the pace; takes today from the browser (254, 357, 434) | #329 has taken the page's place; the dialog in `goaledithost.go` is gone |
| Goals | [goaladdform.go](../../internal/screens/goaladdform.go) 294 | The monthly amount of a new goal; takes today from the browser (97, 166, 283, 294) | #329 has taken the page's place; the dialog in `addhost.go` is gone |
| Goals | [goals_interest.go](../../internal/screens/goals_interest.go) 34 | Interest of the linked account | #329 has taken the page's place |
| Goals | [goals_lane5.go](../../internal/screens/goals_lane5.go) 138, 151 | The order in which goals are funded; takes today from the browser (78, 134) | #329 has taken the page's place |
| Goals | [goals_pause_form.go](../../internal/screens/goals_pause_form.go) 98, 104 | What a pause costs; takes today from the browser (76, 89) | #329 has taken the page's place; the dialog in `goaledithost.go` is gone |
| Goals | [goals_planplus.go](../../internal/screens/goals_planplus.go) 53, 276, 377 | Promises of members and the size of an emergency fund; takes today from the browser (51, 274) | #329 has taken the page's place |
| Goals | [goals_row.go](../../internal/screens/goals_row.go) 54, 240, 375, 521, 541 | Progress and pace of a goal; takes today from the browser (53, 227, 440, 629 …) | #329 has taken the page's place |
| Goals | [goals_tiles.go](../../internal/screens/goals_tiles.go) 50, 189, 460, 518, 521, 550 | The totals of the first card, which goals are urgent; takes today from the browser (414) | #329 has taken the page's place |
| Goals | [goals_trajectory.go](../../internal/screens/goals_trajectory.go) 76, 81 | When a goal is reached | #329 has taken the page's place |
| Goals | [goals_waterfall.go](../../internal/screens/goals_waterfall.go) 230 | What taking money from the emergency fund does; takes today from the browser (64) | #329 has taken the page's place |
| Goals | [goals_widget.go](../../internal/screens/goals_widget.go) 40 | Whether a pause is over; also ends it and adds a to-do | #329 has taken the page's place |
| Goals | [roundups_card.go](../../internal/screens/roundups_card.go) 494, 504, 509 | What rounding up brings; takes today from the browser (74, 175) | #329 has taken the page's place |
| Net worth | [networth_sides.go](../../internal/screens/networth_sides.go) 191, 270 | The axis of the line | #371 has taken the page's place |
| Net worth | [networth_detail.go](../../internal/screens/networth_detail.go) 682 | The next round amount | #371 has taken the page's place |
| Reports | [reports_annual.go](../../internal/screens/reports_annual.go) 199, 311, 320, 326, 354 | All figures of the report, the time before, budgets kept, financial health | #359 has taken the page's place; nothing of it is used any more in Net worth; the dialog in `app.go` is gone |
| Reports | [reports_screen.go](../../internal/screens/reports_screen.go) 147, 212, 239, 295, 366, 413 | Tables by own fields, investments and deductions, and their files | #359 has taken the page's place; nothing of it is used any more in `about.go`, Activity, Artifacts, Categories, Help, Household, Transactions, Planning, Rules |
| Reports | [reports_sections.go](../../internal/screens/reports_sections.go) 89, 130, 159, 341, 350, 517, 561, 689 | The way of the money, of a hundred, busiest day | #359 has taken the page's place |
| Reports | [reports_spendmix.go](../../internal/screens/reports_spendmix.go) 57, 72, 86 | Fixed and everyday spending | #359 has taken the page's place |
| Reports | [reports_tax.go](../../internal/screens/reports_tax.go) 52, 121, 126, 319, 452, 517 | Tax to send, business lines and gains; takes today from the browser (51) | #359 has taken the page's place |
| Reports | [reports_events.go](../../internal/screens/reports_events.go) 33 | Which events lie in the time | #359 has taken the page's place |
| Reports | [reports_sankey.go](../../internal/screens/reports_sankey.go) 133 | The widths of the streams | #359 has taken the page's place; nothing of it is used any more in Assistant |
| Reports | [reports_drill.go](../../internal/screens/reports_drill.go) 80 | Which accounts belong to a filter | #359 has taken the page's place |
| Reports | [reports_snapshots.go](../../internal/screens/reports_snapshots.go) 85 | The largest lines of a snapshot; takes today from the browser (83) | #359 has taken the page's place |
| Reports | [reports_saved.go](../../internal/screens/reports_saved.go) 59, 63 | Which time a saved view means | #359 has taken the page's place |
| Bills & recurring | [recurring.go](../../internal/screens/recurring.go) 142, 295, 298, 322, 577, 611 | How far the money lasts, what stopped, what is still charged; counts what is due by the day of the browser; takes today from the browser (374, 609, 667) | #317 has taken the page's place |
| Bills & recurring | [recurring_agenda.go](../../internal/screens/recurring_agenda.go) 57, 68, 142, 337, 598 | Which bills are due and settled in a month; takes today from the browser (159, 468) | #317 has taken the page's place |
| Bills & recurring | [recurring_calendar.go](../../internal/screens/recurring_calendar.go) 61, 94, 96, 160 | The sums of a month; takes today from the browser (60) | #317 has taken the page's place |
| Bills & recurring | [recurring_form.go](../../internal/screens/recurring_form.go) 97 | The amount and its direction | #317 has taken the page's place; the dialog in `recurringedithost.go` is gone |
| Bills & recurring | [recurring_memo.go](../../internal/screens/recurring_memo.go) 77 | Which payments come again | #317 has taken the page's place; nothing of it is used any more in Accounts, Budgets |
| Bills & recurring | [recurring_pricecreep.go](../../internal/screens/recurring_pricecreep.go) 32 | Which prices rose | #317 has taken the page's place |
| Bills & recurring | [price_accept.go](../../internal/screens/price_accept.go) 138 | Which prices rose | #317 has taken the page's place |
| Bills & recurring | [recurring_review.go](../../internal/screens/recurring_review.go) 187, 214, 227, 228, 231, 460 | Which found payments are really bills; takes today from the browser (321) | #317 has taken the page's place |
| Bills & recurring | [recurring_roster.go](../../internal/screens/recurring_roster.go) 85, 101, 136 | What a group costs in a month, price changes, debts among the bills; takes today from the browser (68) | #317 has taken the page's place |
| Bills & recurring | [bills_screen.go](../../internal/screens/bills_screen.go) 52, 72 | How bills fit the budgets | #317 has taken the page's place; nothing of it is used any more in Transactions |
| Bills & recurring | [bills_smart.go](../../internal/screens/bills_smart.go) 75, 86, 90 | In which order to pay before payday; takes today from the browser (229) | #317 has taken the page's place; nothing of it is used any more in Home, Planning; the dialog in `recurringedithost.go` is gone |
| Bills & recurring | [spend_habits.go](../../internal/screens/spend_habits.go) 35, 62 | Habits that repeat | #317 has taken the page's place; nothing of it is used any more in Assistant |
| Bills & recurring | [subscriptions_screen.go](../../internal/screens/subscriptions_screen.go) 219, 298, 308, 318, 334, 342, 367 | Subscriptions with their price changes, renewals and yearly cost; takes today from the browser (282, 308, 413) | #317 has taken the page's place; nothing of it is used any more in Assistant |
| Debt payoff | [debt_coach.go](../../internal/screens/debt_coach.go) 51 | Which debt to pay first and what it saves | #335 has taken the page's place; nothing of it is used any more in Loans |
| Debt payoff | [debt_accelerate.go](../../internal/screens/debt_accelerate.go) 175, 180 | Interest rate and extra amount as typed | #335 has taken the page's place |
| Debt payoff | [debt_tiles.go](../../internal/screens/debt_tiles.go) 378 | The usual payment of a debt | #335 has taken the page's place; nothing of it is used any more in Financial health, Planning |
| Debt payoff | [payoffcalc.go](../../internal/screens/payoffcalc.go) 72, 82 | Reads its inputs itself; the rest comes from the kernel | #335 has taken the page's place |
| Planning | [planning.go](../../internal/screens/planning.go) 402, 403, 673, 754, 761 | Money until payday, what-ifs and projections; takes today from the browser (123, 898) | #347 has taken the page's place; nothing of it is used any more in Accounts, Goals |
| Planning | [planning_prepared.go](../../internal/screens/planning_prepared.go) 21, 95 | The plan of the whole page | #347 has taken the page's place |
| Planning | [planning_retirement.go](../../internal/screens/planning_retirement.go) 121, 126, 319 | The retirement model | #347 has taken the page's place |
| Planning | [planning_realdollars.go](../../internal/screens/planning_realdollars.go) 41 | Amounts in today's money | #347 has taken the page's place |
| Planning | [plan_add_modal.go](../../internal/screens/plan_add_modal.go) 80 | The balance a plan starts from | #347 has taken the page's place |
| Allocate | [allocate_view.go](../../internal/screens/allocate_view.go) 166 | Rates from decimal numbers | #341 has taken the page's place |
| Investments | [investments_tiles.go](../../internal/screens/investments_tiles.go) 149 | Amounts as decimal numbers for the chart | #365 has taken the page's place |
| Financial health | [health.go](../../internal/screens/health.go) 33 | Collects the figures the score is made of; takes today from the browser (62) | #377 has taken the page's place; nothing of it is used any more in Credit habits, Home, Reports, Studio |
| Credit habits | [credit.go](../../internal/screens/credit.go) 286 | The used part of the limits | #471 has taken the page's place; nothing of it is used any more in Debt payoff, Duplicates, Investments, Assistant |
| Loans | [loans.go](../../internal/screens/loans.go) 27, 97 | Reads its inputs itself; the rest comes from the kernel | #477 has taken the page's place; nothing of it is used any more in Activity, Allocate, Debt payoff |
| To-do | [todo_tiles.go](../../internal/screens/todo_tiles.go) 106, 634, 649, 658 | Which to-dos are shown, their order and pages; takes today from the browser (103, 255, 601, 702 …) | #383 has taken the page's place |
| To-do | [todo_snapshot.go](../../internal/screens/todo_snapshot.go) 19, 21 | Counts of open and late to-dos | #383 has taken the page's place |
| To-do | [todo_calendar.go](../../internal/screens/todo_calendar.go) 102 | To-dos by day | #383 has taken the page's place |
| To-do | [todo_bulk.go](../../internal/screens/todo_bulk.go) 91 | The new day of several to-dos | #383 has taken the page's place |
| To-do | [todo_board.go](../../internal/screens/todo_board.go) 55, 65 | The columns; takes today from the browser (52) | #383 has taken the page's place |
| To-do | [task_edit_form.go](../../internal/screens/task_edit_form.go) 88, 89, 159 | Reads and defaults the day itself | #383 has taken the page's place; the dialog in `taskedithost.go` is gone |
| To-do | [task_parsehint.go](../../internal/screens/task_parsehint.go) 68 | The day in a typed sentence; takes today from the browser (68, 93) | #383 has taken the page's place |
| To-do | [taskaddform.go](../../internal/screens/taskaddform.go) 190, 191 | Reads and defaults the day itself | #383 has taken the page's place; the dialog in `addhost.go` is gone |
| Notifications | [notifications_tiles.go](../../internal/screens/notifications_tiles.go) 132, 135 | How many alerts of each kind; takes today from the browser (380) | #389 has taken the page's place |
| Assistant | [insights.go](../../internal/screens/insights.go) 178, 181, 200, 210 | Suggestions and figures of the overview; takes today from the browser (180, 384, 469, 1021 …) | #395 has taken the page's place; nothing of it is used any more in Home |
| Assistant | [insights_localqa.go](../../internal/screens/insights_localqa.go) 140, 209, 243, 257, 307, 381, 439, 509 … | Answers from the books: net worth, balances, bills, health score; takes today from the browser (43, 67) | #395 has taken the page's place |
| Assistant | [smartai.go](../../internal/screens/smartai.go) 131, 150, 154, 162 | The figures sent along with a question; takes today from the browser (153, 360, 367, 376 …) | #395 has taken the page's place; nothing of it is used any more in Budgets, Credit habits, Home, Transactions, Rules, To-do |
| Assistant | [smart_adapter.go](../../internal/screens/smart_adapter.go) 100, 107, 119, 178 | All findings; takes today from the browser (52, 65, 116, 149 …) | #395 has taken the page's place; nothing of it is used any more in Accounts, Budgets, Credit habits, Home, Goals, Transactions, Bills & recurring, Reports, Rules, To-do |
| Assistant | [smart_affordances.go](../../internal/screens/smart_affordances.go) 260 | The findings of a page | #395 has taken the page's place; nothing of it is used any more in Accounts, Budgets, Home, Goals, Planning, Bills & recurring; the dialog in `quickadd.go` is gone |
| Assistant | [smart_digest_driver.go](../../internal/screens/smart_digest_driver.go) 87, 93 | The summary by day or week; takes today from the browser (69) | #395 has taken the page's place; the dialog in `shell.go` is gone |
| Assistant | [smart_surface.go](../../internal/screens/smart_surface.go) 93, 94, 95 | Which findings are shown; takes today from the browser (87) | #395 has taken the page's place; nothing of it is used any more in Studio |
| Assistant | [ag_auditor.go](../../internal/screens/ag_auditor.go) 41, 113 | The check of the books | #395 has taken the page's place |
| Assistant | [ag_benchmark.go](../../internal/screens/ag_benchmark.go) 43, 45, 46, 47 | The comparison with other households, from decimal amounts | #395 has taken the page's place |
| Assistant | [ag_reports.go](../../internal/screens/ag_reports.go) 433, 560, 567, 575, 604, 608, 618, 718 … | All reports the assistant can make | #395 has taken the page's place |
| Assistant | [ag_reports_edit.go](../../internal/screens/ag_reports_edit.go) 138, 142, 355, 392, 397, 536 | Amounts of transactions to be changed; takes today from the browser (339) | #395 has taken the page's place |
| Assistant | [ag_authoring.go](../../internal/screens/ag_authoring.go) 145, 292 | Which transactions a rule would fit | #395 has taken the page's place |
| Assistant | [ag_explain.go](../../internal/screens/ag_explain.go) 36 | Where a figure comes from | #395 has taken the page's place; nothing of it is used any more in Financial health |
| Assistant | [contradictions.go](../../internal/screens/contradictions.go) 105 | Figures that contradict each other; takes today from the browser (113) | #395 has taken the page's place; nothing of it is used any more in Accounts |
| Assistant | [chat_agent_basic_creation.go](../../internal/screens/chat_agent_basic_creation.go) 109, 171, 216 | Checks and amounts of new records | #395 has taken the page's place |
| Assistant | [chat_agent_account_writes.go](../../internal/screens/chat_agent_account_writes.go) 81, 185, 397 | Amounts of balance changes | #395 has taken the page's place |
| Assistant | [chat_agent_creation.go](../../internal/screens/chat_agent_creation.go) 114, 164, 204 | Checks new transactions, looks for doubles; takes today from the browser (169) | #395 has taken the page's place |
| Assistant | [chat_agent_transaction_writes.go](../../internal/screens/chat_agent_transaction_writes.go) 155, 172, 217, 221, 245, 249 | Amounts, their sign, and doubles | #395 has taken the page's place |
| Assistant | [chat_agent_goal_writes.go](../../internal/screens/chat_agent_goal_writes.go) 177, 181, 188, 192, 259 | Whether a goal is covered | #395 has taken the page's place |
| Assistant | [chat_agent_finance.go](../../internal/screens/chat_agent_finance.go) 84 | All figures for a question about money; an account locked until a day opens the evening before (#719) | #395 has taken the page's place |
| Assistant | [chat_agent_planning.go](../../internal/screens/chat_agent_planning.go) 57 | The plan; the same (#719); takes today from the browser (178) | #395 has taken the page's place |
| Assistant | [chat_agent_formula.go](../../internal/screens/chat_agent_formula.go) 495, 525, 712 | The figures of formulas | #395 has taken the page's place |
| Assistant | [chat_agent_coach.go](../../internal/screens/chat_agent_coach.go) 100, 147 | How to talk about a bill, and a look at all goals | #395 has taken the page's place; nothing of it is used any more in Home |
| Assistant | [chat_agent_d.go](../../internal/screens/chat_agent_d.go) 192, 221, 265 | Tax figures of a year | #395 has taken the page's place; nothing of it is used any more in Documents |
| Assistant | [chat_agent_lists.go](../../internal/screens/chat_agent_lists.go) 192, 194, 342 | Doubles and the days of a month | #395 has taken the page's place |
| Assistant | [chat_agent_tasks.go](../../internal/screens/chat_agent_tasks.go) 103 | The next day of a repeating to-do; takes today from the browser (84) | #395 has taken the page's place |
| Assistant | [chat_agent_sandbox.go](../../internal/screens/chat_agent_sandbox.go) 116, 165 | Amounts and months of a what-if | #395 has taken the page's place |
| Studio | [studio_designer.go](../../internal/screens/studio_designer.go) 39, 49 | The figures of the preview; takes today from the browser (38) | #407 has taken the page's place; nothing of it is used any more in Home, `generic_list.go` |
| Studio | [studio_formulas.go](../../internal/screens/studio_formulas.go) 56 | The value of a formula | #407 has taken the page's place; nothing of it is used any more in `customize.go` |
| Studio | [customize_formula.go](../../internal/screens/customize_formula.go) 53 | The value of a formula | #407 has taken the page's place; nothing of it is used any more in Assistant |
| Studio | [formula_builder.go](../../internal/screens/formula_builder.go) 136, 165, 167, 183, 186, 330 | The figures a formula can use, and paydays; takes today from the browser (75, 183) | #407 has taken the page's place; nothing of it is used any more in Accounts, Assistant, Allocate, Bills & recurring, Custom pages, Debt payoff, Financial health, Investments, Net worth, Home, Planning, Reports |
| Studio | [widget_builder.go](../../internal/screens/widget_builder.go) 711, 768, 808 | The figures of a tile that is being built; takes today from the browser (565, 684, 867) | #407 has taken the page's place; nothing of it is used any more in Home |
| Studio | [page_widget_ctx.go](../../internal/screens/page_widget_ctx.go) 101 | Which days a tile covers; takes today from the browser (101) | #407 has taken the page's place; nothing of it is used any more in Custom pages |
| Studio | [workflows.go](../../internal/screens/workflows.go) 210, 405, 675, 683 | Checks a transfer and reads its amount; takes today from the browser (732) | #407 has taken the page's place |
| Custom pages | [custompage.go](../../internal/screens/custompage.go) 567, 578, 613 | The figures of the tiles; takes today from the browser (595, 700, 753) | #499 has taken the page's place; nothing of it is used any more in Allocate, Artifacts, Budgets, `generic_list.go`, Documents, Investments, Transactions, Notifications, Studio, Rules, To-do; the dialog in `app.go` is gone |
| Categories | [categories.go](../../internal/screens/categories.go) 285 | What each category cost in the time | #419 has taken the page's place; nothing of it is used any more in Household |
| Rules | [rules.go](../../internal/screens/rules.go) 131, 164, 223, 232, 316, 450 | Which rule fits first, and what applying it changes; takes today from the browser (220) | #425 has taken the page's place; nothing of it is used any more in Household |
| Rules | [ruleaddform.go](../../internal/screens/ruleaddform.go) 302, 523 | Which transactions a new rule fits | #425 has taken the page's place; nothing of it is used any more in Household; the dialog in `addhost.go` is gone |
| Documents | [documents_order_import.go](../../internal/screens/documents_order_import.go) 41, 62, 166 | Which order belongs to which payment | #483 has taken the page's place |
| Documents | [documents_preflight.go](../../internal/screens/documents_preflight.go) 60, 159, 206, 224 | The sign of an amount, and learned categories | #483 has taken the page's place |
| Documents | [documents_spend_summary.go](../../internal/screens/documents_spend_summary.go) 37 | Spending by month in an import | #483 has taken the page's place |
| Documents | [import_controller.go](../../internal/screens/import_controller.go) 530, 532, 543, 590, 601, 628 | Reads files and applies the layout; takes today from the browser (247, 666, 788) | #483 has taken the page's place |
| Documents | [import_draft.go](../../internal/screens/import_draft.go) 46, 278 | Whether a file was imported before; takes today from the browser (225) | #483 has taken the page's place |
| Documents | [import_layout.go](../../internal/screens/import_layout.go) 31 | The totals of an import | #483 has taken the page's place |
| Documents | [import_views.go](../../internal/screens/import_views.go) 236, 339 | Whether a statement's balances fit; takes today from the browser (347) | #483 has taken the page's place |
| Duplicates | [duplicates.go](../../internal/screens/duplicates.go) 51, 482, 487 | Which transactions are doubles, and which one stays | #489 has taken the page's place; the dialog in `duplicateshost.go` is gone |
| Setup | [setup.go](../../internal/screens/setup.go) 133, 152, 215 | Income, first account and first plan; takes today from the browser (171) | #465 has taken the page's place |
| Settings | [datahealth_section.go](../../internal/app/datahealth_section.go) 48, 51, 92 | The check of the books; takes today from the browser (48, 96) | #443 has taken the page's place |
| Settings | [settings_budget_rekey.go](../../internal/app/settings_budget_rekey.go) 36 | Moves the budgets when the first day of the period changes | #443 has taken the page's place |
| Adding a transaction | [quickadd.go](../../internal/app/quickadd.go) 75, 170, 243, 273 | Builds the new transaction, its amount and sign, and the likely other account of a transfer; takes today from the browser (74, 170) | #305 has taken the page's place |
| Around all pages | [scheduledworkflows.go](../../internal/app/scheduledworkflows.go) 27, 77 | When workflows on a schedule run | All old pages are gone, and the kernel runs them |

## What an old page does not do, and the new one does

These are no figures. They end when the old page goes.

| Page | File | What the old page leaves undone |
| --- | --- | --- |
| Settings | [airoute.go](../../internal/uistate/airoute.go) | Removing the key of the AI service does not end a question that is already on its way. Turning AI off or changing the address does. The new page ends it in all three cases. |
