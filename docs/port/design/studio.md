# Studio

Baseline: [pages/studio.md](../pages/studio.md). Issues: #407 (page), #408 (phone). Shared parts: [KIT.md](../KIT.md). Section 4a is the one set of tiles for Home, custom pages (#499) and Studio.

## 1. Question and kind
**Can CashFlux show me this, or do this for me, although it has no page for it?** A **workbench**: what you made at the left, the thing itself in the middle, its settings at the right. On a phone one at a time.
People come a few times a year with a wish: "what is left for eating out per day", "tell me when a subscription gets dearer". They should find something ready that is nearly it, change two things and leave. On a bad day something they made stopped working or did something, and they ask what and why. So everything here says in words what it shows or does, and shows the result before it is saved.

Four things are made here, one view each: **Tiles** (standard), **Figures**, **Workflows**, **Pages**.
**Borders.** A *rule* fills in details of one transaction (Rules). *Regular transfers and spare money* belong to Accounts. *Fields* belong to Settings. *Arranging* tiles happens on the board where they are, Home or a page. Studio makes what is on it.

## 2. The answer
About the view that is open. Counts and the case come from the kernel.

| View, case | Sentence |
|---|---|
| Tiles | You have made **5 tiles**. 4 of them are on Home or on a page. / You have made **5 tiles**, and all are in use. |
| Figures | You have **3 figures** of your own. |
| Workflows, some on | **3 workflows** are on. Next is Month-end check, on Dec 31. |
| Workflows, on, none on a schedule | **3 workflows** are on. They wait for something to happen. |
| Workflows, all off | All your workflows are off. |
| Pages | You have **2 pages** of your own. |
| Nothing made in this view | No answer. The empty view (section 5). |

**Attention**, up to three, in every view, because they bring people back: a workflow that failed (red): "Save for the holidays did not work on Dec 1. Its account is closed." → **Edit**. A tile or figure that cannot be worked out (amber): "Eating out left uses a figure that is gone." → **Edit**. With a missing rate: "Trip money needs an exchange rate for CHF." → **Add rate**.

## 3. Wireframes
```
360 px: the list                      a tile being changed                  its steps
┌────────────────────────────────┐    ┌────────────────────────────────┐    ┌────────────────────────────────┐
│ CashFlux                    🔔 │    │ ‹ All tiles        Undo  Redo  │    │ ‹ All tiles        Undo  Redo  │
│ Studio              [Add tile] │    │ Eating out left                │    │ Spending by shop               │
│ You have made 5 tiles. 4 of    │    │ [ Settings │ Preview ]         │    │ [ Settings │ Preview ]         │
│ them are on Home or on a page. │    │ Title                          │    │ 1 Transactions                 │
│ [Tiles][Figures][Workflows][Pa…│    │ [Eating out left             ] │    │   312 rows                     │
│ ┌────────────────────────────┐ │    │ Figure                         │    │ 2 Keep only: kind is spending  │
│ │ Eating out left     $41.20 │ │    │ [Left in Dining out        ▾]  │    │   240 rows                     │
│ │ A figure   On Home         │ │    │ Line below                     │    │ 3 Add up Amount by Shop        │
│ │ Spending by shop         ⋯ │ │    │ [for {{days_left}} more days ] │    │   38 groups                    │
│ │ Steps      On Side hustle  │ │    │ Time      [As on the page  ▾]  │    │ 4 Show as bars                 │
│ │ Packing list             ⋯ │ │    │ Show it on [Home ✕]        ▾   │    │ [Add a step ▾]                 │
│ │ A note     Not shown       │ │    │ Shows: $41.20, for 9 more days │    │ Shows: Trader Joe's leads with │
│ └────────────────────────────┘ │    │                [Cancel] [Save] │    │ $412.60.       [Cancel] [Save] │
│ Home Transactions Add Budgets  │    └────────────────────────────────┘    └────────────────────────────────┘

1280 px, ?edit=<tile>
┌ rail ───┬───────────────────────────────────────────────────────────────────────────────────────────┐
│ …       │ Studio                                                                         [Add tile]  │
│ Studio  │ You have made 5 tiles. 4 of them are on Home or on a page.                                 │
│         │ Tiles   Figures   Workflows   Pages                                                        │
│         │ Eating out left   │ ┌ Eating out left ────────── Budgets ┐ │ Settings       Undo   Redo    │
│         │ Spending by shop ◂│ │ $41.20                              │ │ Title [Eating out left     ]  │
│         │ Packing list      │ │ for 9 more days                     │ │ Figure [Left in Dining out ▾] │
│         │ Trip money        │ └─────────────────────────────────────┘ │ Line below [for {{days_lef…]  │
│         │                   │ This is how it looks at half the width. │ Time [As on the page ▾]       │
│         │                   │ (steps: the canvas stands below here)   │ Width (Small│Half│Full)       │
│         │                   │                                         │ Show it on …  [Cancel] [Save] │
└─────────┴───────────────────────────────────────────────────────────────────────────────────────────┘
```
The wall, 1280 px, `/studio`. A phone has the same in one column.
```
│ Tiles   Figures   Workflows   Pages                                                          │
│ [Search tiles            ]  [Kind: all ▾]                                    [Wall │ List]   │
│ On Side hustle  5                                                                            │
│ ┌ Cash flow ───────────────── ⋯ ┐ ┌ Savings rate ──────────────── ⋯ ┐                        │
│ │ You kept $40,121.54.          │ │ From 68% to 26%                 │                        │
│ │ ▇▂ ▇▃ ▇▂ ▇▄ ▇▃ ▇▂             │ │ ▇ ▂ ▆ ▄ ▆ ▅ ▅ ▅ ▄ ▂ ▃ ▂         │                        │
│ └───────────────────────────────┘ └─────────────────────────────────┘                        │
│ On Priya's Business  14                                                                      │
│ ┌ Best sellers ────────────── ⋯ ┐ ┌ Monthly surplus ⋯ ┐ ┌ Net worth ─ ⋯ ┐                    │
│ │ three rows, "7 more"          │ │ $1,805.76         │ │ $142,116      │                    │
│ ┌ Start from a finished tile ────────────────────────────────────────────────────────────┐   │
│ └────────────────────────────────────────────────────────────────────────────────────────┘   │
```
**48 to 56.25 rem**: preview above, settings below, the list behind "All tiles". Figures, workflows and pages never take the middle: their lists use the full width and their drawers come from the right.

## 4. Parts
### 4a. One set of tiles
A tile is made **once**, in Studio, and shown on as many boards as one likes. Changing it changes it everywhere. Boards keep only its id and width. The widths and the frame are those of Home: `Small` (a figure only), `Half`, `Full`; title, one link, one sentence, the evidence.

| Kind | Says | Evidence | Settings | Takes over |
|---|---|---|---|---|
| **A figure**, one to four | the figure in bold and the line below | with several, or a target: `widgets.Descriptions` `Inline`, `kit.Meter` | figure or own formula, line below, a target ("of"), compare with the time before | `kpi`, compound blocks, KPI, stat, progress, badge |
| **A list** | none | `design.Rows`, 3, 5 or 10 rows, own currency each | transactions, accounts, budgets, goals, bills, to-dos, categories; only one account, category, tag or member; order | `list`, custom pages' lists |
| **A chart** | its message | `design.Trend` for amounts on days; `charts.Bar` for months; `charts.ShareBar` for shares | net worth; in and out; any figure by month; transactions of a category, tag or field; shares by category. 6, 12 or 24 months | `chart`, cash flow, "chart of net worth" |
| **A note** | none | text with figures in it, as paragraphs, lists and links | the text | Markdown text, text blocks |
| **A picture**, **a table** | none | an image with a description; `widgets.DataTable`, ten rows and "Open file" | a file from Artifacts | image, table |
| **Steps** | as its last step | one of the above, or up to three of them below one another | the steps | cards from Build |

Every kind also has a title, **Time** (as on the page, this month, last month, this year; as on the page means this month on Home), width and link: the page behind its data, chosen by the kernel. A page of custom pages adds **standard tiles** of Home and **own tiles**, and makes none itself: "Build a tile" leads here and comes back with `Show it on` filled in. Colours, borders and fonts of a tile are gone (section 6).
Studio draws the tile for everybody: `studio.Tile(area) func(context.Context, string) design.Tile`, which `pages.go` gives to Home and custom pages as `CustomTile`. There is no second drawing of a tile, so the preview cannot differ from the board.

### 4b. The page
| Part | Component and options | Data | Action |
|---|---|---|---|
| Frame | `design.Page`; `Main` "Add tile", "Add figure", "Add workflow" or "Add page"; `MainWhen` `CanEdit` and not empty; `More`: Your own fields → `/settings?view=fields`, Files → `/artifacts`, Ask the assistant → `/assistant` | `Page.CanEdit` | `?open=new`, keeps `view` |
| Views | `widgets.Tabs`, scrolls on a phone; `design.Opening` above it | the four areas' pages | `?view=` |
| Tiles, **Wall** (standard) | one `design.Board` for each board they stand on, with a heading and its count: Home, the pages in their order, "Not shown". A tile is drawn by the one set of 4a, `Small` or `Half`; lists and tables show three rows and "7 more". The whole tile opens it; `Menu` Make a copy, Delete. A tile on two boards stands under the first and says "Also on Portugal". A body is worked out and drawn when it comes near the window; a placeholder keeps its room | `studio.Tiles`, then `Tile` for each one near the window | `?edit=<id>`, `RemoveTile` |
| Tiles, **List** | `design.Rows` in the same groups: title → `?edit=<id>`; `Reading` for a figure; `Facts`: kind, "Also on Portugal"; `Note` the problem; the same `Menu` | `studio.Tiles` with values | the same |
| Above both, from 12 tiles on | `design.Filters`: search by name (`q`), kind (`kind`). Wall and List are `kit.Segmented`, because both show the same tiles, and the device remembers the choice. Tiles, Figures, Workflows and Pages are tabs, because each has its own content | | |
| Add a tile | `design.Drawer` `?open=new`, two lists of `design.Rows`: **Ready to use** (eight, each with its figure of today) and **Start with**: the seven kinds, one line each. Below: "Net worth, budgets, bills and more are ready on Home" → `/?open=tiles` | `Ready` | → `?edit=new&from=<id or kind>` |
| **Making a tile** | `design.Workbench` (new, section 9). List: the tiles, plain. Middle: the tile in its frame and width, redrawn 300 ms after a change and announced once; nothing is drawn over it while it waits. Right: `design.Editor` with the fields of its kind, `Says`, `History`; `ListInput` "Show it on" with Home and every page; Delete as `Remove` | `Form`, `Preview` | `AddTile`, `EditTile`, `RemoveTile` |
| Steps | in the settings, `RepeatInput`: number, the step in words, and what comes out of it. Opening one shows its fields, one step at a time, and "Takes from" (`PickInput`, the steps before it) when it is not simply the one above. "Add a step" is a menu: Take, Keep only, Add up, Work out, Choose, Show, Put together, Button. From 56.25 rem the same steps also stand as `widgets.NodeEditor` under the preview, once it draws lines (Widgets#221); it edits the same draft and never needs dragging. "Turn into steps" in the settings of a figure, list or chart; there is no way back, but Undo | `Form.Steps`, `Preview.Steps` | `ToSteps` |
| Figures | `design.Filters` with search. `design.Rows` with `Groups`: **Yours** first, then the built-in ones by subject, `Folded`: value, explanation, "Used in 2 tiles". Title → `?open=<name>` | `Figures` | |
| One figure | `design.Record`: "Left in Dining out is **$41.20**." Sections: how it is worked out (formula, with the value of every part), where it is used (links), its name in formulas. `Main` "Add a tile with it"; yours: Edit; built in: "Make your own from it" | `Figure` | `?edit=new&figure=`, `?edit=<name>`, `?open=new&figure=` |
| Figure form | `design.Editor`: name, formula (`FormulaInput`, new), shown as amount, percent or number (`ChoiceInput`); `Fold`: explanation, name in formulas. `Says`: the value now. Under it: "The pages of CashFlux keep their own figures" | `Check` | `AddFigure`, `EditFigure`, `RemoveFigure` |
| Workflows | `design.Rows` with `Groups` On, Off. `Detail` what starts it, `Facts` "Next Dec 31", "Last ran today". One that is on has a switch; one that is off leads with "Look and turn on" to its record. Then **What they did**: `Rows`, six runs and "Show older ones": day, workflow, what happened, "2 things done, 1 skipped" | `workflows.Page` | `SetEnabled`, `Remove` |
| One workflow | `design.Record`: "It runs every month. Next on Dec 31." `Main` "Edit", `Actions` "Run now" (`CanRun`), `More` Turn off, Make a copy, Delete. While it is off, `Main` is "Turn on", and the answer says when it will do by itself what stands below. For a schedule it names the first day. Sections: what it does (`widgets.FlowSteps`: starts, only when, each action), what it would do now, what it did last (five runs, each effect with its state and problem) | `Workflow` | `Run`, `Try` |
| Workflow form | Drawer. First, for a new one: ready-made ones as `Rows`, or "Start empty". Then `design.Editor`: name; **When** (`ChoiceInput`, six); how often and first day, only on a schedule; **Only when**: figure (`PickInput`), is more than, less than, equal to, contains (`ChoiceInput`), value (`AmountInput`, `NumberInput` or `TextInput`, by figure), and "Write it as a formula" → `FormulaInput`; **Then**: `RepeatInput` of actions, each a kind and its own fields. `Says` is a dry run: what it would do this moment. The kind "ask the assistant" says what it costs, "move money" asks in the currency of the account it leaves, "set the category" and "add a tag" show "A rule does this" → `/rules?open=new` unless there is a condition a rule cannot have | `workflows.Form`, `Try` | `Add`, `Edit` |
| Pages | `design.Rows`: name → `/p/<slug>`; "4 tiles", "Not in the menu"; `Menu` Rename, Move up, Move down, Hide from the menu, Delete. Form in the drawer: name (its address below), in the menu; a new one opens at once | `pages.List` | `Add`, `Edit`, `Move`, `Remove` |

Eight tiles ready to use: Left to spend each day; Kept of what came in; In and out this month; Spent of what came in; Spending by month; One category by month (asks which); Largest payments this month; What you owe of what you own. Ready workflows: the six of today, and Round up what you spend.
**On a phone everything can be made.** All forms work at 360 px; steps are a list. Only the canvas is for wide windows, and it does nothing the list cannot. On a tablet it works by touch, with port buttons.

## 5. States
- **Loading**: head and tabs at once, then six lines; the preview is a skeleton in the chosen width, once. **Failed**: `design.Load` for each view; the other views work. A failing preview says why in the frame of the tile, in words, and Save stays possible for a note or a tile whose data is not there yet.
- **Empty**, one for each view, with a main button and one line; Figures shows the built-in groups below. No attention.
- **Nothing to show** in a tile: "No transactions this month." It is still a good tile.
- **Partial**: a figure or chart without a rate says which currency it leaves out, on every board.
- **View-only**: the line in the head, no Add, no Edit, no menus. A tile opens with its preview alone, "Run now" is gone, "Try it" stays, because it changes nothing.
- **Conflict**: the editor keeps the draft and offers "Use mine" and "Use theirs" (`Reload`). **Gone**: `design.Gone`.
- **A name in use** is refused at its field; nothing is replaced. **Deleting a figure that is used** is refused and lists where. Deleting a tile takes it off its boards, deleting a page keeps its tiles; both have Undo.

## 6. What moved, merged or went away
| Baseline | Now |
|---|---|
| **Design and Build** | **One maker.** The form for what most people want, steps for the rest. Published tiles can be opened and changed at last |
| Starters and 23 presets | Eight ready ones. Net worth, budgets, bills, to-dos, accounts, recent transactions, cash flow, health and where it went are standard tiles of Home |
| Saved cards by name, publish, "finish later" draft | The list of tiles; "Show it on"; leaving asks first. A saved card that is on no board is "Not shown" |
| Canvas: drag, wires, zoom, fit, positions, panel | The list of steps, and `NodeEditor` on wide windows |
| Steps Colour, Accent, Tone, Badge, Rule | No longer offered: violet, green and red have a meaning. Cards that have them keep working without the colour; Rule is "Keep only" |
| Switch in a card | A button (#633) |
| Style editor for tiles, heights, size 1 to 4 | Dropped as on Home: three widths, no heights. Scroll and page through: 3, 5 or 10 rows and a link |
| **Saved formulas and compound variables** | **One thing: a figure.** Saved formulas become figures of your own |
| Redefining a built-in figure | "Make your own from it". Net worth means the same on every page. A household's changed definition becomes its own figure, "Net worth (yours)", and its tiles, workflows and figures go on using it |
| 350 variables always on screen, preview formulas | Search in Figures and while typing a formula; the presets are ready tiles or `savings_rate` |
| Pay yourself first | New ones: Accounts, Move money with Repeat. Existing ones stay as workflows and can be changed. A link in the empty view and the form |
| Surplus sweep | Accounts, Spare money. One that is on is listed under On, can be turned off here, and offers "Open spare money" |
| Round-up | A ready workflow, in the list like any other |
| Edit only name and condition; diagram | Everything can be changed; `FlowSteps` in the record |
| Dry run, run now, history | "Try it", also for a workflow that is not saved; Run now; What they did, with skipped things named |
| Fields, Manage | `/settings?view=fields`; Home, `/?open=tiles` |
| Pages: address while typing | Stays. Rename and order are new here |
| Chart of a formula, chart of a tag, which only the assistant could make | Kind "A chart" |

## 7. Addresses and keys
`/studio`, `?view=figures`, `workflows`, `pages`. `?open=new` with the view; `?open=<id>` a figure (its name), a workflow or a page's form. `?edit=<tile id>`, `?edit=new&from=<ready tile or kind>`, `&on=<page id>`, `&figure=<name>`; `?edit=<figure or workflow id>` its form. `q` searches figures. `/customize` leads to `/studio?view=figures`, `/workflows` to `/studio?view=workflows` (keeping an id as `open`), `/widget-builder` to `/studio`, `/widget-manager` to `/?open=tiles`, `/fields` to `/settings?view=fields`.

`n` adds, `/` searches figures, Ctrl+Z and Ctrl+Shift+Z undo and redo in the maker. Esc leaves the maker and asks when something changed. Focus: the maker starts in Title, on a phone too; "Preview" and "Settings" keep it on themselves; a new step gets it, a removed one gives it to the next; leaving returns it to the tile in the list. The preview is a labelled region outside the tab order of the settings.

## 8. Copy
Keys start with `web.studio.`; plural forms are written one / other. Names of figures, starts and actions come from the kernel as copy keys (`design.Wording`).

| About | Key and text |
|---|---|
| page | `title` Studio<br>`view` What you made<br>`view.tiles` Tiles<br>`view.figures` Figures<br>`view.workflows` Workflows<br>`view.pages` Pages<br>`add.tile` Add tile<br>`add.figure` Add figure<br>`add.workflow` Add workflow<br>`add.page` Add page<br>`more.fields` Your own fields<br>`more.files` Files<br>`more.assistant` Ask the assistant |
| answer | `answer.tiles` You have made {count} tile. / You have made {count} tiles.<br>`answer.used` {used} of them is on Home or on a page. / {used} of them are on Home or on a page.<br>`answer.unused` It is not on a page yet. / None of them is on a page yet.<br>`answer.allUsed` You have made {count} tile, and it is in use. / You have made {count} tiles, and all are in use.<br>`answer.figures` You have {count} figure of your own. / You have {count} figures of your own.<br>`answer.next` {count} workflow is on. Next is {workflow}, on {day}. / {count} workflows are on. Next is {workflow}, on {day}.<br>`answer.waiting` {count} workflow is on. It waits for something to happen. / {count} workflows are on. They wait for something to happen.<br>`answer.off` Your workflow is off. / All your workflows are off.<br>`answer.pages` You have {count} page of your own. / You have {count} pages of your own. |
| attention | `need.workflow` {workflow} did not work on {day}. {why}<br>`need.gone` {name} uses a figure that is gone.<br>`need.record` {name} is about something that was deleted.<br>`need.rate` {name} needs an exchange rate for {currencies}.<br>`need.formula` {name} cannot be worked out. {why}<br>`act.edit` Edit<br>`act.rate` Add rate |
| empty | `empty.tiles` Show what matters to you<br>`empty.tiles.text` Pick a ready tile and change it, or start with a figure, a list or a chart.<br>`empty.figures` No figures of your own<br>`empty.figures.text` Work out something new from the figures below.<br>`empty.workflows` Let CashFlux do it<br>`empty.workflows.text` Say when something should happen and what to do then. You see what it would do before you turn it on.<br>`empty.transfer` To move the same amount regularly, use Move money.<br>`empty.pages` Make a page of your own<br>`empty.pages.text` Put the tiles for one subject together, such as a trip or a side job. |
| tiles | `kind.figure` A figure<br>`kind.list` A list<br>`kind.chart` A chart<br>`kind.note` A note<br>`kind.picture` A picture<br>`kind.table` A table from a file<br>`kind.steps` Steps<br>`kind.figure.text` One number, or up to four<br>`kind.list.text` Transactions, accounts, budgets and more<br>`kind.chart.text` How something changed, or what it is made of<br>`kind.note.text` Your own words, with figures in them<br>`kind.picture.text` An image from your files<br>`kind.table.text` The first rows of a file<br>`kind.steps.text` Take, narrow down, add up and show, step by step<br>`on` On {places}<br>`onNone` Not shown<br>`copy` Make a copy<br>`copyOf` {name}, copy<br>`delete` Delete |
| adding | `new` Add a tile<br>`new.ready` Ready to use<br>`new.start` Start with<br>`new.home` Net worth, budgets, bills and more are ready on Home.<br>`ready.daily` Left to spend each day<br>`ready.kept` Kept of what came in<br>`ready.flow` In and out this month<br>`ready.share` Spent of what came in<br>`ready.months` Spending by month<br>`ready.category` One category by month<br>`ready.largest` Largest payments this month<br>`ready.debt` What you owe of what you own |
| maker | `back` All tiles<br>`tab.settings` Settings<br>`tab.preview` Preview<br>`undo` Undo<br>`redo` Redo<br>`preview.at` This is how it looks at {width}.<br>`width.small` a quarter of the width<br>`width.half` half the width<br>`width.full` the full width<br>`preview.wait` Choose what to show.<br>`shows` Shows: {text}<br>`save` Save<br>`saved` Tile saved<br>`deleted` Tile deleted |
| tile fields | `field.title` Title<br>`field.figure` Figure<br>`field.formula` Your own formula<br>`field.line` Line below<br>`field.line.help` Words, with figures in double braces: {example}<br>`field.target` Out of<br>`field.compare` Compare with the time before<br>`field.another` Add another figure<br>`field.records` What to list<br>`field.only` Only<br>`field.order` Order<br>`field.rows` Rows<br>`field.over` What to show<br>`field.months` Time shown<br>`field.text` Text<br>`field.file` File<br>`field.describe` Describe the picture<br>`field.time` Time<br>`time.page` As on the page<br>`time.month` This month<br>`time.last` Last month<br>`time.year` This year<br>`field.width` Width on a large screen<br>`field.on` Show it on<br>`home` Home |
| steps | `steps` Steps<br>`steps.turn` Turn into steps<br>`steps.add` Add a step<br>`step.take` Take<br>`step.keep` Keep only<br>`step.sum` Add up<br>`step.work` Work out<br>`step.choose` Choose<br>`step.show` Show<br>`step.join` Put together<br>`step.button` Button<br>`step.from` Takes from<br>`step.name` Name in formulas<br>`step.rows` {count} row / {count} rows<br>`step.groups` {count} group / {count} groups<br>`step.up` Move step {number} up<br>`step.down` Move step {number} down<br>`step.remove` Remove step {number}<br>`step.old` This step is no longer offered. It keeps working. |
| figures | `figures.yours` Yours<br>`figures.search` Search figures<br>`figures.none` No figure is called that.<br>`figure.is` {figure} is {value}.<br>`figure.how` How this is worked out<br>`figure.used` Used in<br>`figure.unused` Nothing uses it yet.<br>`figure.uses` Used in {count} place / Used in {count} places<br>`figure.name` Name in formulas<br>`figure.tile` Add a tile with it<br>`figure.own` Make your own from it<br>`figure.yours` {name} (yours)<br>`figure.shown` Shown as<br>`figure.amount` Amount<br>`figure.percent` Percent<br>`figure.number` Number<br>`figure.about` Explanation<br>`figure.now` Now it is {value}.<br>`figure.pages` The pages of CashFlux keep their own figures. Yours are for tiles and workflows.<br>`figure.saved` Figure saved<br>`figure.deleted` Figure deleted |
| workflows | `flow.on` On<br>`flow.off` Off<br>`flow.next` Next {day}<br>`flow.last` Last ran {day}<br>`flow.never` Has not run yet<br>`flow.turnOff` Turn off<br>`flow.turnOn` Turn on<br>`flow.try` Try it<br>`flow.run` Run now<br>`flow.does` What it does<br>`flow.would` What it would do now<br>`flow.did` What it did last<br>`flow.history` What they did<br>`flow.done` {count} thing done / {count} things done<br>`flow.skipped` {count} skipped / {count} skipped<br>`flow.failed` {count} failed / {count} failed<br>`flow.nothing` Right now it would do nothing, because the condition is not met.<br>`flow.noTransaction` Add a transaction to try it on.<br>`flow.tried` Tried on {payee}, {amount}<br>`flow.ready` Ready to use<br>`flow.empty` Start empty<br>`flow.name` Name<br>`flow.when` When<br>`flow.often` How often<br>`flow.first` First day<br>`flow.only` Only when<br>`flow.is` Is<br>`flow.value` Value<br>`flow.formula` Write it as a formula<br>`flow.then` Then<br>`flow.action` Add an action<br>`flow.cost` Each run asks the AI once and is paid with your key.<br>`flow.rule` A rule does this<br>`flow.spare` Open spare money<br>`flow.saved` Workflow saved<br>`flow.added` Workflow added and turned on<br>`flow.turnedOn` Workflow turned on<br>`flow.turnedOff` Workflow turned off<br>`flow.ran` {workflow} ran<br>`flow.deleted` Workflow deleted |
| pages | `page.tiles` {count} tile / {count} tiles<br>`page.hidden` Not in the menu<br>`page.name` Name<br>`page.address` Its address is {address}<br>`page.menu` Show it in the menu<br>`page.rename` Rename<br>`page.up` Move up<br>`page.down` Move down<br>`page.hide` Hide from the menu<br>`page.show` Show in the menu<br>`page.added` Page added<br>`page.saved` Page saved<br>`page.deleted` Page deleted |

## 9. Missing
**9a. Shared parts**, most needed first:
```go
// Workbench: list, canvas, inspector beside each other from 56.25 rem; below, one at a time. Also for Assistant.
type WorkbenchOpts struct { List, Canvas, Inspector func(context.Context) h.Node; Open rx.Getter[bool]; Back kit.Text; Close func(); CanvasLabel, InspectorLabel kit.Text }
func Workbench(ctx context.Context, o WorkbenchOpts) h.Node
// RepeatInput: a list inside a form, one row open at a time; add, move with buttons, remove. Rests on widgets.Repeater.
func RepeatInput[T, E any](model *validate.TypedForm[T], field widgets.Field, get func(T) []E, set func(*T, []E), row RepeatRow[E]) widgets.FormField[T]
type RepeatRow[E any] struct { Title, Detail func(E) kit.Text; Add []widgets.MenuEntry; New func(kind string) E; Fields func(ctx context.Context, item E, change func(func(*E))) h.Node }
// FormulaInput: one formula, figures suggested while typing, the problem marked, the result below.
func FormulaInput[T any](model *validate.TypedForm[T], field widgets.Field, get func(T) string, set func(*T, string), figures func(context.Context) ([]widgets.ExpressionIdentifier, error), check func(context.Context, T) (FormulaCheck, error)) widgets.FormField[T]
type FormulaCheck struct { Result kit.Text; Problem *kernel.Problem; Start, End int }
```
`EditorOpts.Says` as asked for by Rules. `EditorOpts.History bool`: Undo and Redo above the form, a step for each field that is left. `pages.go`: `studio.Page(host.Studio, host.Workflows, host.Pages)`; `studio.Tile(host.Studio)` as `CustomTile` for Home and custom pages.

**9b. `internal/kernel/studio`** (not moved yet). Queries also return an `error`, commands `(kernel.Receipt, error)`.
```go
Page(ctx) Page; Form(ctx, seed Seed) Form; Ready(ctx) []Ready                  // Seed{TileID, From, Figure, OnPage string}
Tile(ctx, id string, view View) Shown; Preview(ctx, draft Draft, view View) Shown // View{From, To time.Time; MemberID string}
ToSteps(ctx, draft Draft) Draft; AddTile(ctx, draft Draft); EditTile(ctx, draft Draft); RemoveTile(ctx, id string)
Figures(ctx, search string) []FigureGroup; Figure(ctx, name string) FigureDetails; Check(ctx, formula string) Checked
AddFigure(ctx, draft FigureDraft); EditFigure(ctx, draft FigureDraft); RemoveFigure(ctx, name string)

type Page struct { CanEdit bool; Tiles []TileRow; Used, OwnFigures int; Troubles []Trouble } // TileRow{ID, Title string; Kind Kind; Places []Place; Value *Value; Trouble *Trouble}
type Trouble struct { Kind TroubleKind; ID, Name string; Currencies []string; Problem *kernel.Problem } // Gone, Record, Rate, Formula
type Draft struct { ID string; Stamp kernel.Stamp; Title string; Kind Kind; Time Time; Width Width; Places []string // exactly one of the following
	Figures []FigureLine; List *List; Chart *Chart; Note string; File *File; Steps []Step }
type FigureLine struct { Name, Formula, Line, Target string; Shown ValueKind; Compare bool }
type List struct { Records Records; AccountID, CategoryID, MemberID, Tag, Order string; Rows int }
type Chart struct { Over ChartKind; Figure, CategoryID, Tag, Field, Value string; Months int }
type Step struct { ID, Name string; Kind StepKind; From []string; Set map[string]string; X, Y int }
type Shown struct { Title string; Kind Kind; Width Width; Link Link; Days Days; Lines []Line; Rows []Row; Points []Point; Slices []Slice; Text []Words; File *FileView
	Parts []Shown; Steps []StepResult; Missing []string; Empty bool; Problem *kernel.Problem }
type Value struct { Kind ValueKind; Total kernel.Total; Hundredths int64 } // Amount, Percent, Number, YesNo
type Checked struct { Value Value; Parts []FigurePart; Problem *kernel.Problem; Start, End int }
```
- **One calculation of a tile** and one set of figures, for boards, previews, formulas and conditions (#609, #631, #634). An amount is a `kernel.Total`, never a float: a formula adds amounts exactly, knows amount from number, and refuses to add the two. A failed month is a gap in a chart, not 0.
- `Places` puts the tile on Home (`dashboard`) and on pages (`pages`) in the same command, so Undo takes it back everywhere. `Remove` likewise.
- **What exists keeps working**: `us:` tiles, `wb:` cards and widgets of custom pages become tiles, at first use and without a person noticing; saved cards get an id; saved formulas and changed definitions become figures as in section 6. A formula that never worked is kept, with its trouble.
- Every command needs `kernel.EditRecords`.

**9c. `internal/kernel/workflows`**: `Page`, `Add`, `AddPreset`, `Edit`, `SetEnabled`, `Remove`, `Run`, `SetSweep` and `SetRoundUp` as they were being written on Dec 22. Beyond that: `Try(ctx, Draft) (Run, error)` for a draft that is not saved; `Workflow(ctx, id string) (Details, error)` with its last runs; `Runs(ctx, limit int) ([]Run, error)`; `Page.On int`, `Page.Next *Row`; `Draft.Clause *Clause` instead of `Condition` when there is one comparison, with the value as `money.Money`, a number or a text; round-up and sweep as rows of the same list.

**9d. `internal/kernel/pages`**: `List(ctx) (List, error)`, `Address(ctx, name, id string) (string, error)`, `Add(ctx, Draft)`, `Edit(ctx, Draft)`, `Move(ctx, id, neighbourID string)`, `Remove(ctx, id string)`; `List{CanEdit bool; Pages []Row}`, `Row{ID, Name, Slug string; Stamp kernel.Stamp; Tiles int; Hidden bool; Above, Below string}`. Shared with custom pages, whose "More" uses the same commands.

**9e. Other pages.** Home: "Build a tile" → `/studio?open=new`. Rules: "Workflows in Studio" → `/studio?view=workflows`; To-do can use it too. Accounts: `open=transfer` and `open=spare` (designed). Custom pages: section 4a.

**9f. Widgets:** [#220](https://github.com/monstercameron/GoWebFrameWidgets/issues/220) `ExpressionEditor` writes `${name}` and shows all 350 names; until then `FormulaInput` is a text field with a search for figures beside it. [#221](https://github.com/monstercameron/GoWebFrameWidgets/issues/221) `NodeEditor` draws no lines; until then steps are a list on every width. `RuleBuilder` is not used: its actions hold one text, and a transfer needs two accounts and an amount. Werks: nothing.

## 10. Second pass (Dec 22): what differs from the text above
Where this disagrees with sections 2 to 8, this holds.

- **Each view begins with one sentence about what can be made in it**, also when nothing has been made: "Make your own tiles, figures, workflows and pages." The counts follow. When something needs a repair, that is the first sentence.
- **Tiles and Workflows show a finished one**, drawn from the household's own figures, with others to look at beside it. It comes first while the household has made no tile. Once it has, the wall comes first and the finished ones stand below it, because people come back to see what they made. "Change and keep it" opens its form. A finished workflow shows its steps and what it would do right now. Somebody who may only look does not see this part.
- **The household's own tiles are a wall of living tiles**, grouped by the board they stand on, with a list as the second way to look (sections 3 and 4b). On a phone the wall has one column, and a tall tile is cut at a whole row. A chart is lower there than on a board, with the names of its colours above it, so that a cut never takes them away.
- **Opening a tile** lets it grow from its place on the wall into the middle of the workbench, and closing sends it back: the move "Connect", once, at most 400 ms, from the shared parts. With reduced motion it simply changes.
- **Speed**, measured by `studio.mjs` on GitHub with the 26 tiles of the example household: the first tiles within 300 ms after the view opens, no pause over 100 ms, and nothing moves while somebody scrolls.
- **What it counts** stands under every preview and in every figure: a sentence for each figure in the tile, what is in it and what is left out. A figure of the household's own without an explanation is explained by the figures it is made of.
- **The form of a tile** begins with what most people change: title, figure, the line below, more figures (up to four), and where to show it. Target, comparison, time, width and how it is shown are under "More settings". A setting that changes nothing is hidden. A list of transactions can hold payments only, or income only.
- **A tile made of steps** has a form: `design.EntriesInput`, a step for each entry, with what comes out of it in words. Every other figure, list and chart leads there with "Change it step by step". Steps of a kind that is no longer offered keep working and say so. The canvas (Widgets#221) is still to come.
- **Numbers of rows and months** that are not among those offered, in tiles of earlier versions, are offered beside them, so that saving changes nothing nobody chose.
- **Tiles of earlier versions** that may show something else now say so on the wall, in the list and on every board, which leads to the form. The form names what the tile asked for and what it shows instead (`Doubts` of `TileRow` and `Shown`). Saving, changed or not, settles it. (#778)
- **Figures**: the search stays in the address when a figure is opened and closed.
- **Pages**: a new page opens at once with its settings. Name, sentence and address of one that exists are changed on the page itself, at `/p/<slug>?open=settings`; order, menu and deleting stay here.
- **A workflow is turned on only where it says what that will change**: in its record, above what it does and what it would do now, or in its form. Turning one off needs no reading, so its switch stays in the list. Whoever may only look sees the lists and records without anything to press, and an address of a form says why there is none.
- **Workflows**: the history shows six runs and more on request. `?open=new&from=<ready id>`, `from=empty` and `from=copy:<id>` open the form filled in. The form says all the time what the workflow would do now, by the calculation of a real run. Spare money can be turned on and off and run here; it is set up on Accounts.
- **Checks**: `tools/webpreview/pages/studio.mjs`, run on GitHub with `scripts/port-look.sh tip --script studio.mjs`.
