# Custom pages: what they do today

Route `/p/{slug}`. Code: `internal/screens/custompage.go`, `page_widget_ctx.go`; menu: `internal/app/custompagesnav.go`. Logic: `internal/pages`, `internal/widgetdata`, `internal/widgetspec`, `internal/widgetengine`, `internal/widgetsource`, `internal/engineenv`, `internal/dashlayout`, `internal/appstate` (`PutCustomPage`, `DeleteCustomPage`). Read from the code on 2026-12-22; nothing was run.

## What it is for

A page of a household's own making: a name and a board of tiles. The sample household has three: Side hustle, Priya's Business and Marcus's Hobbies (`store/sample.go:1144`). A page has no purpose text, owner or period, and everybody in the household sees the same one.

## What decides the figures

- **Whole household.** "Viewing as" does not apply (`custompage.go:594`).
- **Period**: figures and charts take the current calendar month, in UTC, and end with it. Only a tile from Home follows the top bar's period, and only while its own period is "Follow global period" (`widgetdata/scope.go:59`). Nothing on the page says which tiles follow it.
- **Account**: a list and a tile from Home can count one account; its name then stands beside the title.
- **Currency**: the household's, US dollars when none is set. Formulas use the same variables as Studio ([studio.md](studio.md)).

## From top to bottom

1. **Add widget**, always there. No heading in the page; the name is in the top bar and the browser tab ("Page" when unknown).
2. **The board**: tiles in the order and sizes of `Layout`, 4 columns; 2 below 966 px of content, 1 below 710 px. A tile that finds no room moves to the next free place, so gaps can stay. A tile without a size is 1 by 1.
   The markup follows the order in which tiles were added (`Widgets`). The first two are drawn at once, the others about 0.3 seconds later.

**A tile** has a grip, a title, the account's name if it counts one, a menu and its body. Without a title of its own it shows the name of its kind. The title leads to: the page behind a tile from Home (`page_widget_ctx.go:71`); the page of a list's records; Accounts, for every chart; nothing for the other kinds.

## The kinds of tile

A tile is described in one of two ways: with `Binding` and `Config` (made on this page), or with a `Spec` (made by the assistant or the sample; it wins when both are there).

| Kind | What it shows |
|---|---|
| **Figure** `kpi` | The result of a formula. Format *number*: up to two decimals, no currency; *percent*, one decimal at most; *currency*, rounded to the smallest unit, negative in brackets. With a `Spec` also a line below, and red below zero |
| **List** `list` | At most 5 rows, name and value. `transactions`: newest day first, with the day, optionally only one tag (`tag:business`); `accounts`: balance; `budgets`: limit; `goals`: percent; `tasks`: status; `bills`: "due today", "due tomorrow", "due in 6 days", soonest first. All but transactions and bills in stored order |
| **List or table** with a `Spec` | A source with filter, order and limit, as in Studio |
| **Chart** `chart` | Without a `Spec`: net worth, an area of six points, the last being now. No settings. With one: *networth*, *cashflow* (this month included), *flow* of a category (`cat:`), tag (`tag:`) or own field (`cf:`), or a *formula* by month (both end with the last full month), over a number of months of its own |
| **Text** `text` | Markdown. HTML is shown as text; links open in a new tab, unsafe ones are dropped |
| **Table** `table` | The first 8 rows and all columns of a file, as text, without a word about the rest |
| **Picture** `image` | A picture from Artifacts, fitted into the tile, with the file's name for screen readers |
| **Live CashFlux widget** `component` | Any tile of Home, with its options, and an account and a period of its own (This month, Last month, This year) |

## Actions

All save at once; the app-wide Undo covers them. None asks first, except deleting a page.

- **Add widget**: kind, title, and one thing by kind: formula, source, text, file, or tile of Home. A chart, a list and most tiles of Home start 2 wide, the others 1. A figure starts as *number*. New tiles go last.
- **Menu of a tile**: Cycle width (1 to 4, then 1), Cycle height (1 to 3), Edit widget (a form in the tile), Remove widget.
- **Drag** a grip onto another tile: takes its place. No way with a keyboard or a finger.
- **In the menu of the app**, "My pages", which can be folded: open, drag to reorder, pin; New page (asks for a name, opens it), Rename, Hide from sidebar, Delete page ("Delete this page and its widgets? This can't be undone."). Hidden pages are listed below and still open by address. Studio's tab Pages also adds and deletes. Search finds pages that are not hidden.

## Addresses

`/p/` and the name in small letters, digits and hyphens (`pages.Slug`); "page" when nothing is left; `-2`, `-3` when taken. A new name makes a new address, and the old one stops working. No parameters. Nothing is remembered but the page itself, which is kept with the dataset and is part of exports and backups.

## The cases #496 asks about

| Case | Today |
|---|---|
| No tiles | "This page is empty. Add a widget to get started." below the button |
| Address of no page | "That page doesn't exist. It may have been deleted." No way on; top bar: "Page" |
| File deleted, or never chosen | "Choose an artifact in this widget's settings." The Artifacts page refuses to delete a file that a page uses |
| Picture whose contents are missing | The same sentence, although the file is chosen |
| Formula empty, wrong, or with a variable that is gone (a deleted budget, account or own variable), or one that needs an exchange rate | Without a `Spec`: "No formula yet — click Edit (✏) to add one." With one: "—" |
| A chart's formula fails in some months | 0 in those months |
| Category or tag of a chart is gone | A line at 0 |
| Account of a tile is gone | The whole household's figures under the same title (#609) |
| Unknown source of a list | "Pick a data source." |
| Nothing to list | "Nothing to show yet." |
| Text without text | "No text set." |
| Unknown kind | "Unknown widget type." |
| A tile that crashes | "This widget couldn't load."; the others stay |
| Data not loaded | "App state is not ready yet." |

**Pages saved by the current app** hold: id, slug, name, icon (kept, never shown), order, hidden, layout (id, width, height, in order), tiles, day made. A tile holds id, kind, title, `Binding` (`Expr`, `Source`, `Filter`, `Columns`, `ArtifactID`), `Config` (`format`, `text`, `_account`, `_period`, options of Home's tile) and perhaps a `Spec`. `Columns` is never read. A tile can be in `Widgets` and not in `Layout`; it then comes last.

Kinds in the sample: figures, charts, lists, texts, tables and pictures; none from Home.

## Read-only member

Sees every button. Changes are refused without a word; the form closes as if it had worked (#610).

## Defects and confusing behaviour

Wrong figures (#609; do not copy them):

- "Cash flow" draws only the money that went out: with $6,200 in and $4,100 out, 4,100.
- Lists with a `Spec` write foreign amounts with the household's sign: €1,000.00 as $1,000.00, ¥10,000 as $100.00.
- A tile about a deleted account counts all accounts.
- A tile's own month starts at midnight here, transactions at midnight UTC: in America the 1st falls out and the next 1st comes in.
- Charts of a balance by formula show today's balance in every month; a month that fails is 0.
- A net worth chart with a `Spec` has every balance under the next month: on December 22, 2026 its last point is called "Jan '27". That point also counts transactions up to the end of the month.
- Without an exchange rate, amounts are left out of charts unseen; "Cash flow" shows 0 for the month.
- "Accounts" counts days to come and closed accounts, and can show a debt as money owned. "Transactions" starts with days to come.

Other (#610):

- Editing a tile with a `Spec` changes only its title. All figures and charts of the sample are such tiles.
- A new name breaks links, bookmarks and pins, and can move a person to another page.
- Phone, Tab key and screen reader follow the order of adding.
- Lists with a `Spec` name records by their id.
- A chart's title leads to Accounts whatever it shows; tables and lists do not say that there is more.
- "Budgets" shows limits only, "Tasks" also those that are done, "Bills" no amounts.

In the sample, "Recent side income" lists all transactions of the household: it has no filter.

## Not recorded

#496 asks for saved results, checked with `go test`. The parts outside the browser have tests of their own (`widgetdata`, `widgetspec`, `widgetsource`, `pages`, `dashlayout`), but no test covers a whole page, and several of today's results are wrong. The tables above are the list for the tests of the kernel (#497).
