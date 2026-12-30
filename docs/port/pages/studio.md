# Studio: what the page does today

Routes `/studio`, `/customize`, `/fields`, `/workflows`, `/widget-builder`, `/widget-manager`. Code: `internal/screens/studio.go` and the files named below. Logic: `internal/appstate`, `internal/widgetcatalog`, `internal/widgetengine`, `internal/widgetsource`, `internal/cardgraph`, `internal/widgetbuilderdata`, `internal/engineenv`, `internal/formula`, `internal/workflow`, `internal/wfpreset`, `internal/pages`.

Read from the code only. No figure below was produced by running the app.

## What it is for

Making what CashFlux does not have by itself: figures, tiles, fields, automations and pages.

Seven tabs (`studio.go:30`), in this order: **Design** (first shown), **Formulas**, **Fields**, **Workflows**, **Build**, **Manage**, **Pages**. The chosen tab is not in the address and is forgotten on leaving. `/customize`, `/fields`, `/workflows`, `/widget-builder` and `/widget-manager` show one tab each as a page of its own (`screens.go:149`).

## What decides the figures

- **Period**: always the current calendar month (`formula_builder.go:121`). The period of the top bar and "Viewing as" do not apply here. A finished tile follows the dashboard's period instead.
- **Currency**: the household's; US dollars when none is set.
- **Variables**, 350 and more: basic ones (assets, liabilities, income, expense, counts), compound ones (below), and for every budget, account, goal, debt, group of accounts, event, plan, repeating payment and number field (`formula_builder.go:97`). A basic variable that cannot be worked out, for example without an exchange rate, is missing, and every formula that uses it fails.
- **Formulas** (`internal/formula`): `+ - * / %`, comparisons, `sum avg min max count abs round floor ceil clamp safediv if and or not contains lower`. Numbers are floating point. Equal means equal to one part in a billion. Division by zero, an unknown name or a result that is not a finite number is an error.
- **Compound variables** with a standard definition (`DefaultMolecules` in `internal/engineenv`): net_worth, cashflow_net, savings_rate, safe_to_spend, unreserved_cash, daily_allowance, credit_utilization, debt_to_asset_pct, health_score, credit_proxy. A household can redefine each one, and then every page that reads it changes.

## Design (`studio_designer.go`)

1. **Starters**, one press each (`widgetcatalog.go:543`): Net worth, Savings rate, Income vs spending, Recent activity, Spending breakdown, Net worth trend.
2. **Name** and **kind**: single figure, custom layout, list, chart.
3. **Data**, by kind:
   - *Single figure*: a variable or a formula; money, percent or number; a caption in which `{{variable}}` or `{{formula|money}}` stands for a figure.
   - *List*: recent transactions, all transactions, account balances, budgets, upcoming bills, spending by category. Order by one column, down or up; each list has a standard order (newest, largest, most used, soonest). Show the top 3, 5, 6, 10 or 15, scroll, or page; the last two stop at 100 rows. A link to the page behind the list, on at first.
   - *Chart*: net worth over 6 months, money in and out over 4 months, or a breakdown of one of the lists.
   - *Custom layout*: blocks in a column or side by side: figure, text, icon, line, space, embedded data. Add, move, remove, width.
4. **Size**: 1 to 4 columns, 1 to 4 rows.
5. **Live preview**, drawn by the dashboard's own engine.
6. **Publish** puts the tile at the end of the dashboard, then links there.

A published design cannot be opened again. Publishing once more adds a second tile. The kernel can also hold charts of a formula by month and of transactions with a tag, category or field value; only the assistant and the sample make them.

## Formulas (`studio_formulas.go`, `customize_formula.go`, `formula_builder.go`)

- **Calculator**: one line with the result beside it, "—" when empty, the error in words when wrong. Four presets: savings rate `round((income - expense) / income * 100)`, spending share `round(expense / income * 100)`, gross assets `assets`, over budget `if(expense > income, 1, 0)`.
- **Variables** in groups with search and explanations. A press adds the name at the end of the line, not where the caret is.
- **Saved formulas**: name and expression; load and delete, at once and without Undo. Nothing else reads them.
- **Compound variables**: value, explanation, formula, and whether built in, changed or own. Edit (warns that every page changes), Save, Reset (built in) or Delete (own). Name of a new one: small letters, digits and underscores, not in use. Refused: a formula that cannot be read, one that uses itself or closes a circle, deleting one that another one uses (`appstate.go:1794`, `:1865`).

## Fields (`customfields.go`)

Fields of the household on accounts, transactions, budgets, category goals ("cover"), goals and members. Text, number, date, yes or no, choice. A name for formulas, a label, required or not. Listed by record; records without fields are named in one line. Add and delete; a field cannot be changed. Delete asks first and says that saved values go too and which formulas stop working.

## Workflows (`workflows.go`, `workflow_presets.go`)

- **Saving by itself**, three quick starts: *Pay yourself first* (from, to, amount, weekly or monthly; the same one twice is refused), *Surplus sweep* (once a month, everything above an amount to keep), *Round-up* (last month's expenses rounded up to 1, 5 or 10). The last two run when the app starts and are not in the list of workflows.
- **Ready-made**, added switched on (`internal/wfpreset`): a charge 15% above what the shop normally takes → to-do; a bill due → to-do; a charge over 500 → tag and message; monthly: apply rules and a to-do to check statements; every quarter: a to-do to update balances; a budget over → to-do.
- **Own**: name; when (by hand, a transaction is added, on a schedule, a budget is over, a goal is reached, a bill is due); how often (weekly, monthly, quarterly, yearly); an optional condition as a formula, with the transaction's variables when one starts it; one or more actions. Below, the draft is read back as a sentence.
- **Actions**: add a to-do, apply rules, show a message, book due repeating payments, make to-dos of budgets that are over; only for a transaction: set category, add tag, tag for review; never for a transaction: transfer, ask the assistant (one paid AI call per run). Texts may hold `{{variable}}`.
- **List**: on or off, name, when, the condition in words when it is a single comparison, number of actions. **Try out** says what would happen and changes nothing; one started by a transaction is tried on the latest one. **Run now** when on and not started by a transaction. Menu: on or off, edit (**name and condition only**), diagram, delete (asks first; past runs stay).
- **History**: the 12 latest runs that did something, with day and number of actions. Trying out is not kept.

## Build (`widget_builder.go`)

- A **canvas of steps** joined by lines: 25 kinds in 7 groups (`cardgraph/nodes.go`). Data: a figure, a table, a fixed number, text, yes/no or colour. Transform: filter, group, aggregate, rule. Logic: formula, compare, choose. Display: figure, figure with change, text, progress, badge, chart (line, area, bar, donut, divided bar), list. Style, layout (up to four side by side or stacked), and button and switch. A step can have a name that later formulas use.
- Tables: transactions, accounts, budgets, goals, to-dos, "bills", net worth of the last six months.
- **23 presets** (`widget_builder.go:1422`): net worth, income, spending, assets, assets with change, liabilities, number of accounts, safe to spend, savings rate, health, cash flow, spent of income, lists of budgets, to-dos, bills, transactions and accounts, spending by category as bars and as a donut, spending trend, net worth trend, coloured figure, income beside spending.
- Drag, zoom, fit; a panel for the chosen step; size 1 to 4 by 1 to 3; live preview; undo and redo; New.
- **Library** of saved cards by name: load, save, delete, publish to the dashboard. The unfinished card is kept (`cashflux:wb-graph`), as are positions, zoom and the library (`cashflux:wb-cards`), all with the dataset.
- A button or switch in a card can apply rules, book due repeating payments or add a to-do.
- Problems of the graph are listed as text. A circle, a wrong connection or no output shows no card (`cardgraph/validate.go`).

## Manage (`widgets.go`)

The dashboard's tiles in order: width, height, up, down, visible, show all, hide all, "x of y visible", a small map of the board. A **style editor** for all tiles or one: colours of background, text, border and accent, width and roundness of the border, font, weight, shadow, reset.

## Pages (`studio.go:131`)

Pages in their order: name, "Hidden", address `/p/<name>`, number of widgets. Open; delete asks first, as widgets and layout go too. New page: name, with the address shown while typing; a taken address gets a number. The new page opens empty. An empty name does nothing.

## States

- **Empty texts**: "No saved formulas", "No fields defined yet", "Nothing automated yet", "No pages yet", "Nothing to preview yet.", "No rows.", "No data to chart."
- **Read-only member**: formulas, fields, pages and workflows are refused on saving; the buttons are there all the same.
- **Loading**: none; everything is read at once. **Failing** calculations show the raw message.
- Studio is reached from the menu, Home ("Manage widgets"), to-dos and Settings.

## Defects and confusing behaviour

Wrong figures, with their issues. The rest is #635.

- Cards from **Build** never convert: €100 and $50 are added as 150 (#631). Their lists show every number as money of the household. `widgetbuilderdata.go`, `widget_builder.go:2354`.
- "Upcoming bills" in **Build** lists every expense ever booked; "Recent transactions" shows the lowest ids instead of the latest days; "Assets + monthly change" shows the change of net worth; spending charts cover all time, ignore refunds and count transactions left out of reports (#631).
- The switch "Mark all updated" books due repeating payments, when switched on and again when switched off (#633).
- Transfers in **Workflows** are typed and shown in the household's currency and moved in the currency of the account: 100 becomes ¥10,000 (#632).
- Without an exchange rate, "Money in and out" shows 0 and "Spending by category" leaves amounts out, both without saying so; a month in which a formula fails is drawn as 0 (#609).
- The preview in **Design** and the conditions of workflows know fewer variables than the calculator and the finished tile. A condition with `plan_…`, `event_…`, `pool_…` or `group_…` passes the check and fails when it runs; with `alloc_…`, `runway_buffer`, `forecast_horizon` or `smart_…` it runs with 0 instead of the real figure (#634).
- Three of the four formula presets fail or mislead without income, and `savings_rate` in the variables is limited to −100 to 100 while the preset is not.

Other:

- Two ways to make a card that know nothing of each other; one cannot change what it made.
- Saving a card under a name in use replaces it without a word. Delete follows the typed name.
- Joining steps by dragging cannot be undone; each letter typed is a step of undo; undo leaves the size as it is; dragged positions are shared by all cards.
- Two fields of one record can get the same name (`appstate.go:3757`). Errors when saving or deleting pages, formulas and workflows are swallowed in several places (`studio.go:162`, `:180`).
- The history counts actions that were skipped.
- Raw program messages ("appstate: molecule …"), and English that is not translated in Design and Build.
- `widgets.go:38-154` is an older builder nobody can reach.

## Not recorded

#404 asks for saved results, checked with `go test`. That needs the logic in the kernel (#405): the formulas, presets, dry runs and definitions above are the list of what to check there. The widgets of custom pages are in the baseline of Custom pages (#496).
