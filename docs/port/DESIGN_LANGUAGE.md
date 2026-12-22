# CashFlux design language

Binding for every page under `internal/webui`. The shared parts are code, in `internal/webui/design` and `internal/webui/shell`. When this text and that code disagree, tell the coordinator; do not work around either.

## The idea

A paper ledger, kept by someone calm. Ledger paper is tinted green because it is easy on the eyes. Entries are in dark ink. The clerk's working marks are in violet copying pencil.

One thing should be remembered: **every page opens with an answer in a sentence**, set in a printed-ledger typeface, with the figure inside it.

> You can spend **$412** until Friday.
> Groceries is **$38 over**. The other 11 budgets are on track.
> The car loan is paid off in **March 2029**.

It is not a big number under a small label. A sentence says what the number means, what period it covers and what it is compared with. Everything around it stays quiet.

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
6. A page works in light, dark and high contrast, and with any accent the person picks in Appearance.

## Type

| Face | Where |
|---|---|
| **Besley** (`--fw-font-display`), a Clarendon, the face of ledgers and banknotes | the answer, page titles, the main figure of a panel |
| **Libre Franklin** (`--fw-font-body`) | everything else |

Figures in columns use tabular numerals and line up at the decimal point; `design.Amount` does it. Sentence case everywhere. No all-caps labels, no small label above a heading, no monospace for figures. Prose is at most 70 characters wide.

## The page

```
┌ rail ───────┬───────────────────────────────────────────────────────────────┐
│ Home        │ Budgets                           ‹ March 2026 ›   [Add budget]│  title, period, one main action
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

1. **Head.** Title, at most one filter that rules the whole page (usually the period), one main action. Everything else goes in a "More" menu.
2. **Answer.** One or two sentences, from the kernel's view model. It states the result, never a tip or a greeting. When it cannot be known, it says what is missing: "Add an account to see what you can spend."
3. **Attention.** Up to three things that need a decision, worst first, each with the action that fixes it. Absent when there are none. No "all good" box.
4. **Evidence.** What backs up the answer. One main view, not a wall of cards.
5. **Everything else**, in panels, collapsed if few people need it.

Left aligned. Panels sit directly on the paper. **No panel inside a panel.** A group inside a panel gets a heading and space, not another box. Do not chop a list into cards: rows are for things you compare, cards only for things you browse by picture.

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
- **48 to 56.25 rem**: the rail is behind "All pages" in the top bar. **From 56.25 rem** it is always there, and evidence may take two columns. The rail is text only.
- Targets are at least 44 px under a coarse pointer (`ds.Touch()`). Nothing depends on hover. A swipe always has a visible button that does the same.
- Filters fold into one "Filters" button that shows how many are on.
- Respect safe areas and the on-screen keyboard: the field being typed in and the Save button stay visible.
- At 200% zoom and at 320 px nothing is cut off or overlaps.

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
| Two to four views of the same data | `kit.Segmented`; `widgets.Tabs` when each has its own content |
| On or off, at once | `kit.Switch`; `kit.Checkbox` inside a form |
| An amount to enter | `design.AmountInput`; `kit.CurrencyField` outside a form |

One primary button on a page or drawer. The rest are secondary or ghost. Icon-only buttons have an accessible name and a tooltip.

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

**Motion** only answers an action: a drawer sliding in, a row settling after a move. Nothing moves on page load. Reduced motion turns it off.

**Screen readers.** One `h1`, headings without gaps, landmarks from the shell. A chart has a sentence with its message and a table with its numbers. Changes are announced once.

## Words

- Say what it is or does. "Save changes", then "Changes saved". A button and its message use the same verb.
- Short, plain, second person. No jargon: "money left", not "remaining allocation". No exclamation marks, no praise, no blame.
- Money: `$1,204.50`; whole units in sentences and charts when cents do not matter. A minus sign for money out in registers; none where the column already says so.
- Dates: "today", "Friday" within a week, "3 Apr" this year, "3 Apr 2027" otherwise, in the person's own format.
- Every string is a message in the page's own `copy.go`, a Werks `i18n.Catalog` named `Copy`, key `web.<page>.<what>`. Problem codes of the kernel keep their wording in `internal/i18n`. Never join sentences from parts; use one message with arguments, and plural forms.
- No middle dots or dashes between facts on a line. Put them in columns or on separate lines.

## Charts

One message each, stated in the title: "Spending is down 8% since January". Label lines directly when there are up to four. Axes start at zero for bars. No 3D, no gradients, no dual axes. Interactive details must also be reachable by keyboard and touch.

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
4. A page is tested natively with `internal/webui/webuitest`: each state, each action, names of controls. Then run `go run ./tools/webpreview -shots <dir> /events "/events?open=new"` and **look at the pictures**: 360, 768 and 1280 px, light and dark. It also fails on sideways scrolling, axe violations and console errors. If the sample household has nothing to show, add examples in `cmd/cashflux-web`.
5. A missing or rough part of Werks or Widgets gets an issue there first. Then the coordinator adds a stand-in to `internal/stopgap`. Never build one inside a page.
