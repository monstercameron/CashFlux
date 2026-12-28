# CashFlux design language

Binding for every page under `internal/webui`. The shared parts are code, in `internal/webui/design` and `internal/webui/shell`. When this text and that code disagree, tell the coordinator; do not work around either.

## The idea

A paper ledger, kept by someone calm. Ledger paper is tinted green because it is easy on the eyes. Entries are in dark ink. The clerk's working marks are in violet copying pencil.

One thing should be remembered: **every page opens with an answer in a sentence**, set in a printed-ledger typeface, with the figure inside it.

> You can spend **$412** until Friday.
> Groceries is **$38 over**. The other 11 budgets are on track.
> The car loan is paid off in **March 2029**.

It is not a big number under a small label. A sentence says what the number means, what period it covers and what it is compared with.

Under the answer stands the second thing to remember: **the page's showpiece**, one living picture of the household's own money, that draws itself, can be touched and answers. Calm is how the pages read, not how they look: a page without a showpiece is unfinished. Everything around the two stays quiet.

## Colour

| Role | Light | Dark | Used for |
|---|---|---|---|
| Paper | `#E6EDE4` | `#18231E` | the page |
| Sheet | `#F6F9F3` | `#202D27` | panels, tables, forms |
| Ink | `#16261F` | `#E6EEE6` | text, and money that is simply there |
| Pencil | `#4A3A94` | `#BCAEF7` | the main button, links in text, focus, selection, the current page |
| Green | `#1C6640` | `#7FCF9F` | money coming in, a target met |
| Amber | `#7D4C00` | `#EDB964` | needs a look soon |
| Red | `#B3261E` | `#FF8F82` | something is wrong now, or an action destroys something |

1. **Spending is not an error.** An ordinary expense is in ink, not red. Red means overdrawn, over budget, overdue or failed.
2. **Violet always means you can act on it.** Never use it for a figure or for decoration. Second and third buttons are in ink (`kit.Outline`, `kit.Ghost`). A button is red only when what it destroys cannot be brought back with Undo.
3. **Colour never speaks alone.** A sign, a word or an icon says the same thing.
4. Use tokens (`--fw-*`) and tones (`widgets.ToneSuccess` and so on). Never write a colour, a font, a radius or a pixel size in a page.
5. Chart series use `--fw-chart-1` to `-8` in order. A category keeps its colour across all charts on a page. Income and spending use green and ink.
6. **Each group of the menu has an ink**, taken from the chart inks that judge nothing: Every day `--fw-chart-6`, Plan `--fw-chart-5`, Understand `--fw-chart-4`, Your pages `--fw-chart-7`, Organize `--fw-chart-8`. Settings & help is about the app and not about the money, so it has the ink of quiet words, `--fw-muted`. It says where one is, and only on what nobody presses: the sign of a page, the lines under its head, the line under the open tab, and a bar without a tone. `design/areas.go` has all of them; a page never names an ink for this.
7. A page works in light, dark and high contrast, and with any accent the person picks in Appearance.

## Type

| Face | Where |
|---|---|
| **Besley** (`--fw-font-display`), a Clarendon, the face of ledgers and banknotes | the answer, page titles, the main figure of a panel |
| **Libre Franklin** (`--fw-font-body`) | everything else |

Headings come in three steps, and a page skips none: the title of the page (`--fw-text-xl`), the title of a panel, a list, a tile or a topic (`--fw-text-lg`), and a part inside one (`--fw-text-base`, `design.SectionTitle` in a drawer). The answer is larger than all of them.

Figures in columns use tabular numerals and line up at the decimal point; `design.Amount` does it. While somebody types an amount with a comma, the field says how it reads it ("Read as 12.50"), and it holds that number when it is left. Sentence case everywhere. No all-caps labels, no small label above a heading, no monospace for figures. Prose is at most 70 characters wide.

## The page

```
┌ CashFlux ─────Budgets──────────────────────────────── who is here, news ─────┐
├ rail ───────┬───────────────────────────────────────────────────────────────┤
│ Home        │ [‹ March 2026 ›]                          [Add budget] [⋯]│  filters; main action, menu
│ Transactions│                                                               │
│ Accounts    │ Groceries is $38 over. The other 11 budgets are on track.     │  the answer
│ …           │                                                               │
│             │ ▌Groceries: $38 over with 9 days left            [Move money] │  attention, only if there is any
│             │                                                               │
│             │  the evidence: a list, a table or a chart                     │
│             │                                                               │
│             │  secondary panels                                             │
└─────────────┴───────────────────────────────────────────────────────────────┘
```

Top to bottom, and in this order in the markup:

1. **Head.** Two sides. On the left the title, followed by what the page is looking at: the few filters that rule all of it, usually the period and the member (`PageOpts.Scope`). On the right what can be done: the one main action, an optional secondary action, and last the ⋯ menu with everything rare. Every control is one control high (`--fw-control-icon`) and has the same frame. Where the menu stands beside the page (from 56.25 rem), the title is in the bar of the app, in line with the page below it, and stays in sight. The page then begins with one line of filters and buttons, or with its answer when it has neither. On smaller screens the title and the buttons keep the first line of the page, and the filters get a line of their own under it; the main action never drops below the title unless the text is enlarged. `design.Page` does all of this: a page never arranges its own head, and never puts an action among the filters. The sign of the page stands before the title, except on the smallest phones, and two thin lines in the ink of its area stand under it, as on the head of a ledger page: under the title in the bar, or under the whole head.
2. **Answer.** One or two sentences, from the kernel's view model. It states the result, never a tip or a greeting. When it cannot be known, it says what is missing: "Add an account to see what you can spend."
   The answer is **one large sentence with one figure**, at most three lines on a phone. Everything else is a note under it, set as text.
3. **Attention.** Up to three things that need a decision, worst first, each with the action that fixes it. Absent when there are none. No "all good" box. When a notice offers the main action of the page, the main button is left out or quiet; it comes back when the notice is dismissed.
4. **Showpiece.** See below. It is the page's main evidence, wide, and never decoration.
5. **The list or table** behind it. A shortened list says how many more there are.
6. **Everything else**, in panels, collapsed if few people need it.

Between the parts of a page there is one distance, `--fw-space-lg`. A page takes its columns from three functions and sets no grid of its own: `design.Stacked` for one below the other, `design.Beside` for a part with something about it (wide and narrow), `design.Pair` for two parts of the same weight. All of them are one column in a narrow window.

Left aligned, also where there is nothing to show yet. Panels sit directly on the paper. **No panel inside a panel.** A group inside a panel gets a heading and space, not another box. Do not chop a list into cards: rows are for things you compare, cards only for things you browse by picture.

### Six kinds of page

Pages of one kind work the same way, so learning one teaches the others.

| Kind | Shape | Pages |
|---|---|---|
| **Register** | filter bar, table or list, detail in a side drawer, bulk actions | Transactions, Accounts, Bills & recurring, Categories, Rules, Documents, Artifacts, Activity, Duplicates, To-do, Notifications, Events |
| **Plan** | rows with a target, a bar and a pace marker; adjust in place | Budgets, Goals, Allocate, Debt, Loans, Credit |
| **Story** | the answer, one main chart, then the reasons as a ranked list | Reports, Net worth, Investments, Health, Fix My Finances, Planning |
| **Board** | tiles the person arranges | Home, Custom pages |
| **Workbench** | list, canvas, inspector; on a phone one at a time | Studio, Assistant |
| **Settings** | index beside sections; each change saves by itself | Settings, Household, Admin, Help, About, Plans, Setup (one step at a time) |

## Phones and narrow windows

Design the phone layout first, at 360 px wide. Then say what a wide screen adds.

- **Below 48 rem**: the rail becomes a bottom bar: Home, Transactions, Add, Budgets, More. One column. The main action of a page stays in the head as an icon button with a name; "Add" in the bar always means a transaction.
- **Tables become rows** with two lines: what and how much on the first, when and where on the second. The amount stays at the right edge. A table never scrolls sideways, except a report matrix, inside its own box with the first column fixed.
- **Drawers open from the bottom** and fill the height a form needs. Dialogs are for confirming only.
- **48 to 56.25 rem**: the rail is behind "All pages" in the top bar. **From 56.25 rem** it is always there, and evidence may take two columns. Each entry of the rail is a sign and a word. The sign has the ink of its group.

  **The menu** (`design.PageMenu`) starts with a search for pages; the key `g` leads to it, and Enter opens the first page it finds. Each group folds and has a sign of its own. A closed group still shows the current page. Its name is in full ink, and its sign has the ink of the group. The pages hang on a thin line in the same ink that comes from the middle of that sign, so one sees what belongs together. The button beside the search narrows the menu to its signs, which say their names when one points at them. The browser remembers both. Light, dark and high contrast are chosen in Settings under Look, not in the frame of the app.

  **The search over everything** opens with Ctrl+K, or Command+K on a Mac, and with the button in the top bar. It has the pages, the settings, what one can add and every record by name. The arrow keys, Enter and Esc work in it, and so does the mouse. Before somebody types it lists only the pages and what one can add. Hidden pages and their records are not in it, and whoever may only look is not offered to add anything. Its last entry looks for the same words in all transactions.

  **One grid**: every line of the menu is 2 rem high. The mark of the app, the lens in the search, and the signs of the groups stand on one vertical line, the signs of the pages on a second beside the line of their group, and what is at the end of a line on a third. A narrow menu has one column of signs.
- Targets are at least 44 px under a coarse pointer (`ds.Touch()`). Nothing depends on hover. A swipe always has a visible button that does the same.
- Filters fold into one "Filters" button that shows how many are on.
- Respect safe areas and the on-screen keyboard: the field being typed in and the Save button stay visible.
- At 200% zoom and at 320 px nothing is cut off or overlaps.

## Showpieces and motion

The current app had good ideas; the new one keeps them and goes further: tiles a person arranges, a tile that turns over to show its settings, figures that count to their value, small trend lines beside names, charts that open what is under a part.

### One showpiece on each page

It shows this household's own figures from the kernel, answers the page's question at a glance, and **does something**: pointing or tapping reads out a part, choosing a part filters the list below or opens its records. It has the sentence and the table every chart needs, and works at 360 px in a form made for a phone, not a shrunken one.

| Page | Showpiece |
|---|---|
| Home | the board: arrange tiles by dragging, turn a tile over for its settings; first tile is the month as a line of cash from today to the last day, with each bill as a drop |
| Transactions | the month as a calendar strip, days inked by what was spent; choosing days filters the list |
| Accounts | what you own against what you owe as two stacked bars; each account with its trend line |
| Bills & recurring | the cash line of the coming weeks with every due bill on it; dragging along it reads the day |
| Budgets | all budgets as filling bars with today's pace mark; moving money pours from one bar into the other |
| Goals | each goal as a ring that fills, on a line of dates |
| Allocate | one bar of the free money that is shared out already; a slider changes one place at a time, and every goal and debt shows at once what its part does |
| Debt, Loans | what is owed melting away over the years; a slider for more a month redraws it and shows the months and interest saved |
| Planning | the coming years as a line with the likely range around it; a choice moves the line |
| Reports | money flowing from income through categories to what was kept (`charts` Sankey), and a treemap that opens a category |
| Net worth | the line over time, and the reasons for the change as a waterfall |
| Investments | holdings as a treemap, size by value and tone by gain |
| Health | the score as a dial built from its parts; choosing a part tells what would raise it |
| Fix my finances | the steps as a path with the present place on it |
| Events, Activity | a time line that can be scrubbed |
| Household | who pays and who owes what, as flows between members |
| Studio | the canvas itself |
| Categories, Rules, Files, Duplicates, Imports | a small one in proportion: a share bar, a before and after |
| Settings, Help, About, Plans, Admin, Setup | none; motion only |

### Seven moves

Nothing else moves. Durations and curves are motion tokens and Widgets presets, never numbers in a page.

| Move | When | What |
|---|---|---|
| **Write** | once, when a page is opened | the answer's figure counts to its value, then the showpiece draws itself in the direction of time. One movement of at most 900 ms. Lists do not fade in. |
| **Change** | a period, filter or amount changes | figures roll from the old value to the new one, bars and lines move to their new shape, rows glide to their new place |
| **Connect** | going from one thing to another | a row grows into its drawer, a tile turns over, a chosen part of a chart becomes the heading of what it opens, the mark of the current page in the menu and the line under the open tab slide |
| **Answer** | a person presses, drags, saves, undoes | a press gives way, a dragged thing lifts and its neighbours make room, a saved row is marked in pencil for a moment |
| **Arrive** | the app starts, or a person goes to another page | while the app starts, the needle of its dial looks for the right place, and then the dial goes to where the mark stands in the bar. In the menu the mark goes to the new page at once; a ring turns over the old page if the new one needs longer than a moment, and the new page fades in. |
| **Point** | a mouse points at an entry of the menu | its sign shows once what it stands for: the wallet opens, the needle of the compass swings, the coins hop. Each sign has a movement of its own, in `design/signs.go` or from Widgets |
| **Celebrate** | a goal is reached, a debt is paid off, a month ends within its budgets | one stamp in ink, once for each event, at most 1.2 s, with a sentence that says what was achieved. The only show without a press. |

1. The page can be used from the first frame. Motion never holds back a click, a key or a figure, and a new press overtakes a running one.
2. Only place, size as a transform, turn and opacity move, so that it stays at 60 frames a second on a cheap phone. Nothing loops and nothing moves by itself afterwards, except the needle and the ring of **Arrive** while somebody waits.
3. A figure that counts is never read as true on the way: assistive technology gets the final value at once, copying gives the final value, and the last frame is the exact text of `design.Amount`. It does not count on Back, on a refresh, or for a changed cent.
4. With reduced motion everything is at its end at once, and nothing is lost.
5. The parts are shared: a page takes them from `internal/webui/design`, which builds them from Widgets and Werks `anim`. A page writes no animation of its own. What Widgets cannot do gets an issue there.

## Languages

Every text stands in the `copy.go` of its page, in English. The other languages are in `internal/webui/language/texts`, by the same keys, and a test there names each text that is missing or that puts in other values. Write no word in code outside `copy.go`, and do not put a sentence together from parts: another language has another order.

A day in a sentence is `design.Day`, and a day alone in a column or a fact is `design.DayAlone`: Spanish says "vence el 3 abr", and "3 abr" in a column. For another layout use `design.DaySaid` and `design.DateText` in the same way, never `time.Format`. They also write it in the style of days that the person chose, such as 2026-04-03; only the days along a chart stay in words (`design.DateWords`). A part that keeps a text it has written follows `design.Tongue`, or is drawn with `design.Rewritten`; a label that code writes, such as the name of a month over a column, is `design.LiveText`. Leave a third more room than the English words need.

## Which component

Use what is in this table before looking for something else. The full list is in [COMPONENT_MAP.md](COMPONENT_MAP.md).

| To show or do | Use |
|---|---|
| The page itself | `design.Page` |
| Data from the kernel | `design.Read` and `design.Load`, which draw loading, failed and empty states and reload after every commit |
| A command | `design.NewCommand(ctx).Run`, which reports success with Undo and explains a refusal |
| A list of records | `design.Rows`: name, a line of facts, an optional note, an amount, at most two buttons |
| A record's drawer | `design.Drawer`, opened by the address |
| A form to add or change a record | `design.Editor` with `design.TextInput`, `design.DayInput` and the like, inside a `design.Drawer` |
| The sentence at the top | `design.Opening` with `design.Say` and `design.SayCount` |
| An amount or a total | `design.Amount`, `design.Total` |
| Records to compare by column | `widgets.DataTable`; `widgets.VirtualList` for a long feed |
| A filter | `widgets.FilterBar`, with its state in the address |
| Confirming something that cannot be undone | `widgets.Dialog` with `Alert` |
| Progress to a target | `kit.Meter` |
| Shares of a whole | `charts.ShareBar`; a pie only for two or three parts |
| Change over time | `charts.Line` or `charts.Area`; `charts.Bar` for separate periods |
| Facts about one thing | `widgets.Descriptions` |
| Two to four views of the same data | `kit.Segmented`: the tasks as a list, a board or a calendar |
| Two to four parts of a page, each with its own content | `design.Tabs`: the rules, and beside them the names of merchants |
| On or off, at once | `kit.Switch`; `kit.Checkbox` inside a form |
| An amount to enter | `design.AmountInput`; `kit.CurrencyField` outside a form |

One of a few is a joined frame that wraps. What opens has one mark before its words, an angle: right is closed, down is open. It turns when that opens, and changes at once under reduced motion. A legend is a dot with a word. `internal/webui/design/onelook.go` gives every page these looks.

One primary button on a page or drawer. The rest are secondary or ghost. Icon-only buttons have an accessible name and a tooltip.

A button with words has a sign before them that says what it does, and one thing has one sign on every page: a plus adds, a pencil changes, a bin deletes. `design.Button` finds it by the first words of the label, so a page chooses none. The words stay; a sign alone is for the few buttons everybody knows.

## Behaviour

**Loading.** Nothing for 150 ms, then skeletons in the shape of what is coming. Never a spinner for a page. Data already on screen stays while it refreshes.

**Empty.** Say what will be here and give the button that starts it. An empty result of a filter says so and offers "Clear filters".

**Failed.** Say what did not work and what to do, with "Try again". Other panels keep working.

**Missing exchange rate.** A total without one says which currency is left out and links to Settings. Never show a partial total as if it were complete.

**Read-only members** see no actions they cannot use, and one line in the head saying the page is view-only. Ask `Kernel.Allows`.

**Forms** open in a drawer, start with the caret in the first field, check a field when it is left, and keep Save enabled. On Save, errors appear at their fields, a summary lists them, and focus goes to the first. Ids come from `kernel.NewID` when the form opens, so a double press is harmless. Leaving with unsaved changes asks first.

**Somebody changed it meanwhile** (`kernel.ErrConflict`). Keep what the person typed, show what is different, offer "Use mine" and "Use theirs".

**Undo instead of "Are you sure?".** Every command that can be undone runs at once and offers Undo for 8 seconds. Ask first only when it cannot be undone or leaves the device.

**Addresses.** Tab, filter, period and open record are in the URL, so Back, reload and a shared link work. Old addresses keep working. Every page uses the same words, because pages link to each other:

| Address | Shows |
| --- | --- |
| `?open=<id>` | the drawer of a record: its details, or its form when there is nothing else to see |
| `?open=new` | the form for a new record. Other parameters fill it in, for example `&account=<id>` |
| `?open=<word>` | a drawer that is not about one record, such as `?open=tiles` |
| `?<verb>=<id>` | a drawer for one action on a record: `edit`, `pay`, `cover`, `confirm` |
| `view` | which tab, section or layout; left out for the standard one. `/settings?view=currencies` is a section of Settings |
| `by` | how a list is grouped or sorted; left out for the standard way |
| `from`, `to` | first and last day, both included, as `2026-12-01` |
| `month` | one month, as `2026-12` |
| `months`, `days` | how far back a chart or report goes, as a number or `all`. Months are offered as 1, 6, 12, 24, 60 and `all`; a page may offer fewer, and reads the others too, because pages link to each other |
| `member`, `account`, `category`, `budget`, `goal`, `event`, `transaction` | filters, by id |
| `q` | what was searched for |

Opening adds to the history, so Back closes. One drawer is open at a time.

**Keyboard.** Tab order follows the page. `/` goes to search, `n` starts the main action, `Esc` closes the top layer and returns focus. In a register, the arrow keys move, Enter opens, Space selects.

**Motion** follows the seven moves under "Showpieces and motion".

**Screen readers.** One `h1`, headings without gaps, landmarks from the shell. A chart has a sentence with its message and a table with its numbers. Changes are announced once.

## Words

- Say what it is or does. "Save changes", then "Changes saved". A button and its message use the same verb.
- Short, plain, second person. No jargon: "money left", not "remaining allocation". No exclamation marks, no praise, no blame.
- Money: `$1,204.50`; whole units in sentences and charts when cents do not matter. A minus sign for money out in registers; none where the column already says so. In code: `AmountText` in sentences, `FullAmount` with its cents in lists, columns and cards. A currency code stands with a no-break space, so that no line ends between the two.
- Dates: "today", "Friday" within a week, "3 Apr" this year, "3 Apr 2027" otherwise, in the person's own format.
- Every string is a message in the page's own `copy.go`, a Werks `i18n.Catalog` named `Copy`, key `web.<page>.<what>`. Problem codes of the kernel keep their wording in `internal/kerneltext`. Never join sentences from parts; use one message with arguments, and plural forms.
- No middle dots or dashes between facts on a line. Put them in columns or on separate lines.

## Charts

One message each, stated in the title: "Spending is down 8% since January". Label lines directly when there are up to four. Axes start at zero for bars. No 3D, no dual axes. The area under a line may fade out towards the axis; other gradients have no place in a chart. Interactive details must also be reachable by keyboard and touch.

## The design of a page

Before a page is built it gets `docs/port/design/<page>.md`, based on its baseline in `docs/port/pages/<page>.md` and the area's `API`. At most about 150 lines:

1. **Question** the page answers, and the **kind** of page.
2. **The answer** in every state: normal, good, bad, empty, cannot know. Real sentences.
3. **Phone** wireframe (360 px) and **wide** wireframe, in ASCII, with realistic data.
4. **Table of parts**: part, component and options, data (`API` field), action (`API` command).
5. **States**: loading, empty, failed, read-only, conflict, partial.
6. **What moved, merged or went away** compared with the baseline, and where each feature is now. Every feature in the baseline must appear here or in the table. Nothing is dropped without saying so.
7. **Addresses and keys.**
8. **Copy**: every message with its key.
9. **Missing**: anything the kernel API, Werks or Widgets cannot do yet, with the issue number filed.

A design uses only what exists. If it needs a new shared part, it asks the coordinator, who adds it to `internal/webui/design` for everyone.

## Rules for the code

1. One package per page: `internal/webui/pages/<page>`, exporting `Page(area.API) router.PageFunc` and `Copy`, and named on its line in `internal/webui/pages.go`. Pages do not import each other. **`internal/webui/pages/events` is the reference: copy its structure.**
2. Imports: Werks, Widgets, `internal/webui/design`, the page's kernel area, `internal/kernel`, `internal/money`, `internal/currency`, `internal/stopgap`. `kernelgate` enforces it. No `syscall/js`, no `h.Raw`, no CSS beyond layout with tokens.
3. No arithmetic on money, no comparing of dates, no sorting or filtering of records. If the page needs it, the area's API is missing something: ask its owner.
4. A page is tested natively with `internal/webui/webuitest`: each state, each action, names of controls. Then run `go run ./tools/webpreview -shots <dir> /events "/events?open=new"` and **look at the pictures and at the page moving**: 360, 768 and 1280 px, light and dark. It also fails on sideways scrolling, axe violations and console errors. If the sample household has nothing to show, add examples in `cmd/cashflux-web`.
5. A missing or rough part of Werks or Widgets gets an issue there first. Then the coordinator adds a stand-in to `internal/stopgap`. Never build one inside a page.
