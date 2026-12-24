# Categories: what the page does today

Route `/categories`. Code: `internal/screens/categories.go` (list, map, merge and delete), `categoryaddform.go` (add), `dataedit_forms.go:249-430` (edit). Logic: `internal/categoryview/period.go`, `internal/categorytree`, `internal/catname`, `internal/catmerge`, `internal/appstate/catmerge_ops.go`, `category_delete_refs.go`, `internal/validate/validate.go:121-194`. The kernel area `categories` is empty so far.

## What it is for

The list of things money goes to and comes from. A person adds, renames, nests, merges and deletes categories here, marks what counts for tax, and sees what each one took in or cost in a period.

## What decides the figures

- **Period**: that of the top bar (`categories.go:318`), first day included, last day of the range not. The page has no control for it. "Viewing as" does not apply.
- **Currency**: the household's base currency, US dollars when none is set (`:313-317`).
- **Spending** (`period.go`, `reports.SpendingByCategoryChecked`): expenses less refunds that are linked to them, transfers and transactions left out of reports not counted, each line of a split at its own category. A line with a positive amount is ignored.
- **Income** (`reports.IncomeByCategoryChecked`): each line of a split at its category without its sign, what the lines leave over at the category of the transaction. Refunds are not taken off.
- **Number of transactions**: all transactions of all time with this category, transfers included, lines of a split not.
- **Usage**, for sorting: that number plus the number of budgets.
- **Subcategories are not added** to the category above them, neither in amounts nor in numbers.
- **Bar**: the amount as a percentage of the largest one of the same kind, rounded down. The share without a category does not set the scale.

## From top to bottom

1. **Your categories**: "24 categories · from – to"; "Spent this period" with the total, including what has no category; small labels with the number of expense and income categories, of deductible ones when there are any, and the amount "Not filed yet" when there is one; a sentence: "Groceries leads this period's spending.", then "Everything you spent is filed under a category." or "$312.00 of it isn't filed under any category yet.", or "Nothing spent this period yet." (`:334-380`).
2. **Merge or delete panel**, only while one of them is going on (`:446-529`), and an error, if any, in a box of its own.
3. **Category map**, "Every category at a glance — parents with their sub-categories.": a block for each category at the top level with its subcategories and theirs, down to the third level. Each name jumps to its row (`#cat-row-<id>`).
4. **Expense categories**, with buttons: the spending report (`/reports`), Suggest categories (the Smart+ window of Transactions), Merge categories…, Sort by usage / Sort: alphabetical, Add category.
5. **Income categories**, with Add category.

**A row** (`:611-742`): colour, an arrow when it has subcategories (folding lasts until the page is left), name, indented by depth, "12 transactions" or "No transactions", "Deductible", the bar in the colour of the category, and, when it is above zero, the amount with "spent this period" or "earned this period". Rows without transactions are paler. Buttons: Edit, and a menu with View these transactions, Merge into…, Delete category. "12 transactions" and "View these transactions" open `/transactions` filtered by category, without dates.

**Order**: by name with numbers in natural order and without regard to case; subcategories directly under their parent. By usage: most used first, without nesting, equal ones by name.

## Actions

- **Add** (a window; also from the add menu of the top bar): name, type (expense or income), parent of the same type or none, colour, tax-deductible. Changing the type clears the parent. Message "Pets added.". No Undo offered.
- **Edit** (a window): the same, and "Schedule C line" with 22 choices of the US tax form while deductible. An empty name keeps the old one. The parent list offers every category of the type but the one being edited, also those below it. Turning off deductible clears the line.
- **Checks when saving**: a name; not the same as another category in the same place, ignoring case, spaces and type, asked only when the name changes; the parent exists, is of the same type, and is neither the category itself nor below it. The messages are technical English.
- **Delete** (`:192-240`): when nothing uses the category it goes at once, without a question, a message or Undo; its subcategories move up to its parent. Otherwise the panel "Reassign before deleting" says how many things use it and asks for another category of the same type; "Move and delete" does both. What counts as use: transactions, split lines, budgets, goals, rules, repeating bills, learned payees, filters of tiles.
- **Merge**: from a row (choose the target) or from the page (choose both). Target: any other category of the same type, or "＋ New category…" with a name; the new one takes type, parent and colour. Preview: "Moves 14 things into Food. (8 transactions, 2 split lines, 2 budgets, 1 rules, 1 sub-categories)". Learned payees and tile filters are in the number and not in the list. For a new category there is no preview. Message: "Merged Groceries into Food — 14 references moved.". Several lines of a split that end in the same category stay apart; a budget that had both keeps the target once; subcategories go under the target. No Undo offered.

## States

- **Not ready**: a sentence instead of the page.
- **Data cannot be read**: one message instead of the page (`:320`).
- **An exchange rate is missing**: all amounts of the kind are hidden, the total says "unavailable", the numbers of transactions stay. The currency is not named.
- **Empty**: "No expense categories yet." with "Add an expense category", and the same for income. A new household starts with a set of categories.
- **Read-only member**: all buttons are there; saving is refused.

## Addresses, keys, memory

- No route parameters. Anchors `#cat-row-<id>` from the map. No shortcuts of its own.
- The merge panel is kept in memory while other pages are visited; folding and sorting are not. Nothing is saved but the categories.

## Settings of a category that live elsewhere

- Everyday, bill or now and then, for the flexible budget: on Budgets.
- Counts for the income of the budgets: on Budgets. Counts as an essential of the usual month: in the panel for it.
- Own fields: there are none for categories.

## Expected results, in the repository

Fixed data and days, run with plain `go test`. They are the tests to keep passing, or to change on purpose with the issue named.

| What | Where | Result |
| --- | --- | --- |
| August 2026: $100 food with $40 refunded, a split with $30 food, $10 without a category and a line of +$10, €5 travel at 2.00, pay split into salary and bonus | `categoryview/period_test.go`, first test | food $90, without a category $10, travel $10, the positive line $0, total $110; salary $70, bonus $30, its bar 42% |
| No rate for one currency of spending | same file | spending unavailable, income and numbers kept |
| Refund links cannot be read; a total too large to add; the scale without a category; usage with budgets | same file | as named in the tests |
| Merge: what counts, and nothing left behind in what it knows | `catmerge/catmerge_test.go` | 12 references: 2 transactions, 3 lines, 3 budgets, 1 goal, 1 rule, 1 bill, 1 subcategory |
| Merge into a new category: name refused before anything moves, kinds not mixed | `appstate/catmerge_new_test.go` | as named |
| What stops a delete; subcategories move up | `appstate/category_delete_refs_test.go`, `categorytree/reparent_test.go` | as named |
| Nesting, loops, folding, order, names | `categorytree/*_test.go`, `catname/*_test.go` | as named |

Not covered by any test: a total with subcategories (there is none), and what a merge does to income, essentials and tax.

## Defects and confusing behaviour

Wrong, and not to be copied:

- **#646**, money: a merge or delete leaves the old category in the income of the budgets, the essentials, favourites, workflows, saved filters and ignored subscriptions, so those figures drop to zero. A merge into a new category loses the tax marks. Two budgets can end up counting the same spending. None of it is said.
- **#648**, money: subcategories are not counted, one missing rate hides everything, the number and the amount beside it follow different rules.
- **#647**: a merge into a subcategory makes a loop, and the categories in it disappear; changing the type strands subcategories; a delete can stop half way.
- **#549**, money, filed for Reports: positive lines of a receipt, refunds of income, and deductible lines of a split.

Confusing, for the new page to solve:

- Merge and "move and delete" do the same thing in two ways with different words, and only one shows what will move.
- Every category is shown twice, in the map and in the list.
- "Deleting" an unused category happens without a word, a used one asks. Neither offers Undo.
- "Sort: alphabetical" and "Sort by usage" are not translated; the button names what it does in one state and what is in the other.
- "Not filed yet", "isn't filed under any category", "uncategorized" and "Without a category" are the same thing.
- The period of the figures is chosen in the top bar, far from them.
