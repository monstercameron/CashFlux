# Categories

Baseline: [pages/categories.md](../pages/categories.md). Issues: #419 (page), #420 (phone).

## 1. Question and kind

**Is everything in the right category, and can I tidy up without losing anything?** A **register**. On an ordinary day a person looks something up, renames a category or adds one. On a bad day there are too many of them, two for the same thing, and the fear that tidying breaks budgets and past figures. So every step says beforehand what moves, does it in one go, and can be undone.

Every week: transactions without a category, which Transactions sorts. A few times a year: add, rename, move, merge, delete. Once a year: marks for tax.

**The border.** Categories owns the names, their order and the marks for tax. What was spent in which month belongs to Reports, limits to Budgets, filing by itself to Rules, choosing a category for a transaction to Transactions. Whether a category is everyday, a bill or now and then stays on Budgets.

## 2. The answer

From `Page.Standing`: transactions of the last 12 months without transfers, counted as on Rules, so both pages give the same number. Bold is `design.Figure`, tone `Plain`.

| State | Sentence |
| --- | --- |
| `Some` | **18** transactions have no category yet. This is about the last 12 months. |
| `Every` | Every transaction of the last 12 months has a category. |
| `Waiting`, no transactions | Your 24 categories are ready for the first transactions. |
| `NoCategories` | No answer; the empty view speaks. |
| An exchange rate is missing | A line of attention, not part of the answer: Amounts in CHF are left out, because they have no exchange rate. **Add rate** |

**Links**: "Sort them" → `/transactions?category=none&from=…&to=…` (with `Some`), "See spending by category" → `/reports` (not with `Waiting`).

**Attention**, from `Page.Twins`, three at most: “Gas” is there twice. **Merge them** → `?merge=<id>&into=<id>`. Inside another category: “Gas” is there twice in Getting around.

## 3. Wireframes

```
PHONE, 360 px                          A CATEGORY                             MERGE
┌────────────────────────────────────┐ ┌────────────────────────────────────┐ ┌────────────────────────────────────┐
│ CashFlux                         🔔│ │ Food                             ✕ │ │ Merge Eating out                 ✕ │
│ Categories     [Add category] More▾│ │ $8,140 went to Food in the last 12 │ │ Everything in Eating out moves to  │
│ 18 transactions of the last 12     │ │ months, in 214 transactions.       │ │ the category you choose, and       │
│ months have no category yet.       │ │ $120 is in Food itself.            │ │ Eating out is deleted.             │
│ Sort them                          │ │ [Edit]  Transactions       More ▾  │ │ Move everything to                 │
│ ▌“Gas” is there twice in           │ │ In it                              │ │ [Restaurants                    ▾] │
│ ▌Getting around.      [Merge them] │ │ Eating out                 $2,310  │ │ Type a new name to add a category. │
│ [Search categories               ] │ │ Groceries                  $5,710  │ │ 61 transactions move to            │
│ Spending                  $38,400  │ │ Used by                            │ │ Restaurants.                       │
│ Last 12 months                     │ │ Food                               │ │ The budget Eating out counts       │
│ ▸ Food                     $8,140 ⋯│ │   Budget                           │ │ Restaurants instead.               │
│   Eating out, Groceries            │ │ 3 rules                            │ │ 2 rules file into Restaurants      │
│ ▾ Getting around           $2,310 ⋯│ │ Taxes                              │ │ instead.                           │
│   │ Gas                      $500 ⋯│ │ Tax-deductible   No                │ │ The budgets Eating out and         │
│   │ Gas                      $330 ⋯│ └────────────────────────────────────┘ │ Restaurants would then count the   │
│   │ Repairs                $1,480 ⋯│ EDIT                                   │ same spending.                     │
│   Gifts        Last used Mar 2024 ⋯│ ┌────────────────────────────────────┐ │                 Cancel    [Merge]  │
│ ▸ Home                    $26,438 ⋯│ │ Edit Gas                         ✕ │ └────────────────────────────────────┘
│   Rent, Utilities                  │ │ Name     [Gas                     ]│
│   Pets              Nothing in it ⋯│ │ Kind     ● Spending  ○ Income      │
│ ▸ Work                     $1,200 ⋯│ │ Part of  [Getting around         ▾]│
│   Office, Travel                   │ │ Leave empty to keep it on its own. │
│   Without a category         $312  │ │ Taxes                            ▸ │
│ Income                    $51,600  │ │         Cancel      [Save changes] │
│ …                                  │ └────────────────────────────────────┘
│ Home Transactions Add Budgets More │
└────────────────────────────────────┘

WIDE, from 56.25 rem
┌ rail ─────┬──────────────────────────────────────────────────────────────────────────────────────┐
│ …         │ Categories                                                 [Add category]    More ▾  │
│ Categories│ 18 transactions of the last 12 months have no category yet.                          │
│           │ Sort them   See spending by category                                                 │
│           │ ▌“Gas” is there twice in Getting around.                              [Merge them]   │
│           │ [Search categories            ]                                                      │
│           │ Spending  Last 12 months           $38,400 │ Income  Last 12 months       $51,600    │
│           │ ▸ Food                             $8,140 ⋯│   Salary                     $48,000 ⋯  │
│           │   Eating out, Groceries                    │ ▸ Other income                $3,600 ⋯  │
│           │ ▾ Getting around                   $2,310 ⋯│   Interest, Refunds                     │
└───────────┴──────────────────────────────────────────────────────────────────────────────────────┘
```

**From 48 rem** the drawers come from the right. **From 56.25 rem** the two lists stand side by side, about 2 to 1, each with its own height. Below that Income follows Spending. **The map is the list.** Closed, a category names what is in it, so the whole tree can be read at a glance and stays short. Open, its subcategories are rows with everything a row has.

## 4. Parts

| Part | Component and options | Data | Action |
| --- | --- | --- | --- |
| Head | `design.Page`; `Main` "Add category", `MainWhen` `CanEdit` and not empty; `MoreFn`: Merge categories (from two), Delete unused categories (when `Unused` is not 0); `ViewOnly` | `CanEdit`, `Unused` | `?open=new`, `?open=merge`, `?open=unused` |
| Search | `design.Filters`, only `Search`, `KeepSearch` | `Matching` | `?q=` |
| Order | A menu beside the search with the order in use as its name: "Largest first", as the page opens, or "By name" | `View.By` | `?by=name` |
| Lists | Two `design.Rows`, each with one `Group`: `Title` Spending or Income, `Note` "Last 12 months", `Total`. In the order of the kernel, "Without a category" last | `Spending`, `Income` | |
| A row | `Title`, `Href` `?open=<id>`; `Total` with everything in it. `Detail` while closed: names of its subcategories. `Facts`: "$120 in Food itself" when both have something, "Tax-deductible". `Reading` in place of a zero: "Last used Mar 2024", "Nothing in it", and "$40 came back" when refunds are larger | `Category` | |
| Subcategories | `Row.Rows`, `Row.Folded` (section 10a), at any depth. All closed at first; the address keeps which are open. A closed category in which a name stands twice says so. While searching, all that match are open, with the categories they are in | `Category.In` | |
| Without a category | A last row without ⋯; `Href` as "Sort them". Absent at none | `Side.Without` | |
| Row menu ⋯ | Edit, Merge into another, Add a category in it, Delete | `CanEdit` | `?edit=<id>`, `?merge=<id>`, `?open=new&category=<id>`, below |
| **Delete** | Nothing uses it: at once, with Undo; what is in it moves up, and the message says so. Something uses it: opens `?merge=<id>`, which moves and deletes | `Category.Used` | `Remove(id, stamp)` |
| A category | `design.Drawer`, `design.Record`. `Answer` as drawn. `Main` Edit; `Actions` Transactions → `/transactions?category=<id>&from=…&to=…`; `More` as the row, and Add a rule → `/rules?open=new&category=<id>`, Give it a budget → `/budgets?open=new&category=<id>` (spending that no budget counts) | `Category(id)` | |
| … In it | `design.Rows` `Plain`; absent when there are none | `In` | |
| … Used by | `design.Rows` `Plain`: each budget, goal and bill by name with what it is, → `/budgets?open=`, `/goals?open=`, `/recurring?open=`; the rules as one row → `/rules?category=<id>`; favourites, workflows, saved filters, income and essentials without a link. Absent when nothing does | `Uses` | |
| … Taxes | `widgets.Descriptions`: Tax-deductible, Line on Schedule C, this year so far. Only for spending | `Tax` | |
| Form | `design.Drawer`, `design.Editor` with `Reload`; fields below | `Form(id, partOfID)` | `Add`, `Edit` |
| Glyphs (Smart+) | `design.Drawer` (`?open=icons`): shows what is sent to whom and estimated cost, then proposals with old → new glyph (`design.GlyphProposalBadge`, `+` on border), checkbox per row, and "Use {count} glyphs" | `OfferIcons`, `ProposeIcons` | `SetIcons` |
| Merge | `design.Drawer`, `design.Editor`: Merge (`PickInput`, only with `?open=merge`), Move everything to (`PickInput`, `Free`; categories of the same kind by path, without the one that goes). `EditorOpts.Says` for the live lines, `SaveLabel` Merge | `Choices`, `TryMerge` | `Merge` |
| Unused | `design.Drawer`, `design.Editor`, one `ListInput` with the categories nothing uses, by path, none ticked | `Choices` | `RemoveUnused` |

**The form.** The caret starts in the first field.

1. *Name*: `TextInput`, required.
2. *Kind*: `ChoiceInput`, Spending or Income. A change takes along what is in it, clears "Part of", and a live line says so. It is refused while a budget counts the category.
3. *Part of*: `PickInput`, categories of that kind by path, without the category itself and what is in it. Empty means on its own.
4. *Glyph*: `design.GlyphGrid` (44 px touch targets, accessible name per glyph, current marked), "Choose automatically" to clear back to the deterministic guess, and "Suggest with Smart+" when an AI service is set up and the stored category has no hand-chosen glyph.
5. `design.Fold` *Taxes*, `Hidden` for income: Tax-deductible (`SwitchInput`), and while it is on, Line on Schedule C (`ChoiceInput`, "Not chosen yet" first).

**The live lines of a merge**, in this order, each only when it applies: how many transactions move; budgets that count the new one instead; rules; categories that move into it; other places, by name; two budgets that would count the same spending; what changes for this year's taxes; two subcategories with the same name; that a category inside the other takes its place. They are the promise: `Merge` changes exactly that.

**Focus.** After Delete it goes to the next title, after Merge to the row of the category that took over, after Add to the new row, with the categories around it open. Folding leaves it on the arrow. A closed drawer gives it back to what opened it.

## 5. States

- **Loading**: eight lines in each list. **Failed**: `design.Load`; the drawer fails on its own.
- **Empty**: `EmptyOpts` with "Add category". One kind without categories: its list is left out. **Nothing matches**: says so, with "Clear search".
- **View-only**: no main button, More or ⋯; the drawer has Transactions and its sections.
- **Conflict**: the form through `design.Editor`. `Remove` and `Merge` carry the stamp of the category that goes; when it changed, the message says so and the drawer shows the new one. **Gone**: `design.Gone`.
- **Partial**: `design.Total` names the currency at each figure it concerns, and the answer says it once. A category whose every amount lacks a rate shows that in place of an amount, never zero. The live lines are left out while they cannot be worked out, and Merge waits for them: nobody moves what was not shown.

## 6. What changed

| Before | Now |
| --- | --- |
| A total, four chips and "Groceries leads this period's spending" | One sentence about what this page can put right. Where the money went: Reports |
| Period of the top bar | Always the last 12 months, and it says so: long enough to tell what is in use. Months are in Reports |
| Map and list, each with every category | One list that is both |
| Amounts without subcategories; numbers of all time without splits | A category contains what is in it, rows add up to the total, and number and amount are about the same transactions (#648) |
| Bars against the largest category | A bar shows the share of all spending or income, not of the largest one. Months and comparisons are in Reports |
| Order by name only | The largest first, by name as the other choice |
| Sort by usage | **Merged** into "Delete unused categories", which is what it was for, and "Last used" in the rows |
| Merge, and "Reassign before deleting" | One drawer that shows what moves, for both. "Merge into a new category" is typing a name; the new one takes over the marks for tax and the class for budgets (#646) |
| No Undo | Undo for all of them |
| Deleting an unused one without a word | A message with Undo |
| Colour of a category | Kept for one thing: the bar under a category that shows its share of all spending, with its subcategories as parts of it. The names stand beside it, so that the colour never speaks alone. A form for choosing it is still to come |
| Suggest categories (Smart+) | **Moved** to Transactions, where they are applied. "Sort them" leads there |
| Error in a box on the page | At its field, or as the message of the action |
| Tax-deductible, Schedule C line, subcategories at any depth, links to transactions and Reports | Kept |

`widgets.Tree`, `TreeSelect` and `SortableList`, named in #419: a tree cannot show amounts and actions (Widgets #229), "Part of" is found by typing (#420), and the order follows the amounts or the names.

## 7. Addresses and keys

`/categories` with `q`, `by=name`, and `in=<id>` for each category that shows what is in it. Drawers: `open=<id>`, `open=new` (with `category=<id>`, the one it is part of), `edit=<id>`, `merge=<id>` (with `into=<id>`), `open=merge`, `open=unused`, `open=icons`.

`n` opens the form, `/` the search. Up and Down move between titles, Right opens a category and Left closes it, Enter opens its drawer. On a phone the arrow is a button of its own, 44 px, before the name.

## 8. Copy

Keys start with `web.categories.`. Plural forms are written one / other.

| About | Key and text |
| --- | --- |
| page | `title` Categories<br>`add` Add category<br>`more.merge` Merge categories<br>`more.unused` Delete unused categories<br>`search` Search categories<br>`spending` Spending<br>`income` Income<br>`since` Last 12 months<br>`matches` Show {count} category / Show {count} categories |
| answer | `answer.some` {count} transaction of the last 12 months has no category yet. / {count} transactions of the last 12 months have no category yet.<br>`answer.every` Every transaction of the last 12 months has a category.<br>`answer.waiting` Your category is ready for the first transactions. / Your {count} categories are ready for the first transactions.<br>`answer.rate` Amounts in {currencies} are left out, because they have no exchange rate.<br>`answer.sort` Sort them<br>`answer.reports` See spending by category<br>`answer.addRate` Add rate |
| twice | `twin.top` “{name}” is there twice.<br>`twin.in` “{name}” is there twice in {parent}.<br>`twin.merge` Merge them<br>`twin.look` Look at one |
| rows | `row.own` {amount} in {name} itself<br>`row.tax` Tax-deductible<br>`row.back` {amount} came back<br>`row.last` Last used {month}<br>`row.never` Nothing in it<br>`row.noRate` No exchange rate for {currencies}<br>`row.none` Without a category<br>`row.elsewhere.spending` Spent from income categories<br>`row.elsewhere.income` Received in spending categories<br>`row.show` Show the category in {name} / Show the {count} categories in {name}<br>`row.hide` Hide the category in {name} / Hide the {count} categories in {name} |
| actions | `do.edit` Edit<br>`do.merge` Merge into another<br>`do.addIn` Add a category in it<br>`do.rule` Add a rule<br>`do.budget` Give it a budget<br>`do.delete` Delete<br>`do.transactions` Transactions |
| a category | `one.spent` {amount} went to {name} in the last 12 months, in {count} transaction. / … in {count} transactions.<br>`one.earned` {amount} came from {name} in the last 12 months, in {count} transaction. / … in {count} transactions.<br>`one.back` {amount} more came back to {name} than was spent in the last 12 months.<br>`one.gave` {amount} more was given back from {name} than came in during the last 12 months.<br>`one.last` Nothing was filed in {name} in the last 12 months. The last time was in {month}.<br>`one.never` Nothing is filed in {name} yet.<br>`one.own` {amount} is in {name} itself.<br>`one.in` In it<br>`one.used` Used by<br>`one.taxes` Taxes |
| used by | `use.budget` Budget<br>`use.goal` Goal<br>`use.bill` Bill or repeating payment<br>`use.rules` {count} rule / {count} rules<br>`use.favorite` Favorite transaction<br>`use.workflow` Workflow<br>`use.filter` Saved filter<br>`use.tile` Tile<br>`use.income` Income for your budgets<br>`use.essential` Essential in a usual month<br>`use.ignored` Left out when looking for subscriptions |
| taxes | `tax.is` Tax-deductible<br>`tax.yes` Yes<br>`tax.no` No<br>`tax.line` Line on Schedule C<br>`tax.lineHelp` For the US tax return of a business.<br>`tax.noLine` Not chosen yet<br>`tax.sum` This year so far |
| form | `form.add` Add category<br>`form.edit` Edit {name}<br>`form.save` Save changes<br>`form.name` Name<br>`form.kind` Kind<br>`form.spending` Spending<br>`form.income` Income<br>`form.part` Part of<br>`form.partHelp` Leave empty to keep it on its own.<br>`form.taxes` Taxes<br>`form.withIncome` {names} becomes income too. / {names} become income too.<br>`form.withSpending` {names} becomes spending too. / {names} become spending too.<br>`form.taxAdds` {amount} of this year's spending will count as deductible.<br>`form.taxDrops` {amount} of this year's spending will no longer count as deductible. |
| merge | `merge.title` Merge {name}<br>`merge.any` Merge categories<br>`merge.text` Everything in {name} moves to the category you choose, and {name} is deleted.<br>`merge.textAny` Everything in the first moves to the second, and the first is deleted.<br>`merge.from` Merge<br>`merge.into` Move everything to<br>`merge.intoHelp` Type a new name to add a category.<br>`merge.save` Merge |
| live lines | `try.moves` {count} transaction moves to {into}. / {count} transactions move to {into}.<br>`try.nothing` Nothing uses {name}, so it is only deleted.<br>`try.budgets` The budget {names} counts {into} instead. / The budgets {names} count {into} instead.<br>`try.rules` {count} rule files into {into} instead. / {count} rules file into {into} instead.<br>`try.children` {names} moves into {into}. / {names} move into {into}.<br>`try.others` This changes too: {names}. / These change too: {names}.<br>`try.double` The budgets {names} would then count the same spending.<br>`try.taxAdds` {amount} of this year's spending will count as deductible.<br>`try.taxDrops` {amount} of this year's spending will no longer count as deductible.<br>`try.twins` Both have a category called {names}. You can merge those afterwards. / Both have the categories {names}. You can merge those afterwards.<br>`try.place` {into} takes the place of {name}. |
| unused | `unused.title` Delete unused categories<br>`unused.text` No transaction, budget, rule or anything else uses these.<br>`unused.list` Categories<br>`unused.save` Delete |
| messages | `did.add` Category added<br>`did.save` Changes saved<br>`did.merge` Merged into {into}<br>`did.delete` Category deleted<br>`did.deleteUp` Category deleted. {names} moved up.<br>`did.unused` Unused categories deleted |
| nothing there | `empty.title` Name what your money is for<br>`empty.text` Categories such as Groceries or Rent show where your money goes, and budgets and rules use them.<br>`none.title` Nothing matches<br>`none.clear` Clear search |

Problem codes, worded in `internal/i18n`, start with `categories.problem.`: `name` Enter a name. `nameTaken` There is already a category called {name} in the same place. `part` A category cannot be part of itself or of one that is in it. `kind` A category and what it is part of have to be of the same kind. `kindBudget` The budget {name} counts this category, so its kind cannot change. `used` {name} is in use now. Choose the category that takes over. `same` Choose two different categories. `icon` Choose a glyph from the list. Plus Smart+ proposal codes (`agreed`, `offline`, `key`, `credit`, `busy`, `settings`, `limit`, `cost`, `price`, `answer`, `service`).

Glyphs: each category has a glyph from the fixed list of 45 household icons (`internal/kernelread/caticon`), chosen by hand or resolved deterministically from English/Spanish whole words, then parent, then spending/income default. `design.CategorySign(ctx, name)` draws each glyph on the 24×24 grid (`aria-hidden="true"`), and `design.CategoryRows` places it before every row's title (including parent rows). `copy_icons.go` holds `web.categories.form.glyph*`, `web.categories.more.icons`, `web.categories.did.icons`, `web.categories.icons.*`, and `web.categories.glyph.<name>` in English (Spanish in `es.pages.json`).

## 9. Built so far

The interface is `internal/kernel/categories/api.go`, which wins over 10b. The first version of the page leaves out, until the shared part or the interface has it:

- **The live lines** of a merge and of a new kind. The merge says in words that everything moves and that the category is deleted.
- **Merge categories** in More. A merge starts at a row, a drawer or the attention line, because a category that is picked in the form comes without its stamp.
- **The numbers of the lines of Schedule C.** They change from year to year while the saved key stays, so only their names are shown.

Added: a last row for what is filed in a category of the other kind, so that the rows add up to the total. A viewer gets "Look at one" for two of the same name. The bars with the shares, the search and the order are built; on a phone the order is in the page's More, so that the search has the whole width. A receipt whose parts do not add up counts whole, and a line under the answer says so and leads to it (#700).

## 10. Missing

**10a. Shared parts.** Rows below rows, for this list, and accounts or files later: `Row.Rows []Row`, `Row.Folded bool` and `Row.FoldLabel string` (what the arrow says); `RowsOpts.OnFold` gets the id of the row as it gets that of a group. Drawn as a list inside the list, indented, with a button before the title that carries `aria-expanded`; Right and Left fold, and the focus rules of `Rows` go through open rows. `EditorOpts.Says`, as asked for by Rules, plus `SaysFirst bool`: Save waits until the lines for this draft are there.

**10b. `internal/kernel/categories`**, most needed first.

```go
Page(ctx context.Context, view View) (Page, error) // View{Search string}
Category(ctx context.Context, id string) (Details, error)
Form(ctx context.Context, id, partOfID string) (Draft, error) // id "": a new one
Choices(ctx context.Context, ask Ask) ([]Choice, error) // Ask{Kind Kind; WithoutID string; WithoutIn, Unused bool}. Label is unique
TryMerge(ctx context.Context, merge Merge) (Effects, error); TryEdit(ctx context.Context, draft Draft) (EditEffects, error)
Add(ctx context.Context, draft Draft) (kernel.Receipt, error); Edit(ctx context.Context, draft Draft) (kernel.Receipt, error)
Merge(ctx context.Context, merge Merge) (Merged, error); Remove(ctx context.Context, id string, stamp kernel.Stamp) (kernel.Receipt, error)
RemoveUnused(ctx context.Context, ids []string) (kernel.Receipt, error)

type Page struct { Since, Today time.Time; CanEdit bool; Standing Standing; Missing []string; Count, Matching, Unused int; Spending, Income Side; Twins []Twin }
type Standing struct { Case Case; Without, Categories int }; type Twin struct { ID, IntoID, Name, Parent string } // ID is the less used one
type Side struct { Total kernel.Total; Categories []Category; Without *Without }; type Without struct { Count int; Total kernel.Total }
type Category struct { ID, Name string; Stamp kernel.Stamp; Kind Kind; Total, Own kernel.Total; HasOwn, CameBack, Used, Deductible bool
	Count int; LastUsed time.Time; In []Category; InNames []string } // CameBack: Total is what came back, above zero
type Details struct { Category; Path []Choice; Uses []Use; Tax *Tax; Budgeted bool } // Use{Kind UseKind; ID, Name string; Count int}; Tax{Line string; Sum kernel.Total}
type Draft struct { ID string; Stamp kernel.Stamp; Name string; Kind Kind; PartOfID string; Deductible bool; TaxLine string }
type Merge struct { FromID string; Stamp kernel.Stamp; Into, NewID string } // Into: an id, or the name of a new one, which gets NewID
type Effects struct { From, Into string; Transactions, Rules int; Budgets, Children, Others, Double, Twins []string; TaxAdds, TaxDrops *kernel.Total; TakesPlace, Nothing bool }
type EditEffects struct { Along []string; TaxAdds, TaxDrops *kernel.Total }; type Merged struct { kernel.Receipt; ID, Name string }; type Choice struct { ID, Label string }
```

- **One definition of spending** and of income by category, shared with Reports, Budgets and Home (#549): lines of a split at their own category, refunds taken off, positive lines too. `Side.Total` is the sum of its rows and equals what Reports says for the same days.
- `Count` is the number of transactions that make up `Total`, a split once per category. `/transactions?category=<id>` has to show the same ones, those of its subcategories included.
- **One list of places** that name a category, used by `Uses`, `Effects`, `Merge`, `Remove` and `Unused` alike, and a test that searches the saved data for the old id (#646). `Used` leaves out what is only in it, and what the app has learned about payees, which moves along.
- `Merge` is one commit. When `Into` is inside `FromID`, it first takes the place of `FromID` (#647). Categories in a loop or below one that is gone are shown at the top.
- Ids left behind by earlier merges are not repaired in silence; Budgets has to say when its income names a category that is gone.

**10c. Other pages.** Transactions: `category=<id>` with its subcategories, `category=none`, and the suggestions for what has no category. Budgets: `open=new&category=<id>` and `category=none` as they are. **Widgets**: nested records with an amount, a link and actions, GoWebFrameWidgets#229. Werks: nothing.
