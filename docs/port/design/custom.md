# Custom pages, made by people in Studio

Baseline: [pages/custom.md](../pages/custom.md). Issues: #499 (page), #500 (phone). Follows [dashboard.md](dashboard.md) for the board and [studio.md](studio.md) section 4a for the tiles. Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind
**How is this one thing going?** The shop, the trip, the car. CashFlux has no page for it, so the household put its own tiles together. A **board**, like Home, with the same tiles, the same frame and the same way of arranging.
People look once a week, see that the shop earned something, and leave. On a bad day a figure is lower than expected, and its title leads to the records behind it.

**Who does what.** Studio makes, changes and draws tiles, and keeps the list of pages: their order, new ones, hidden ones. This page shows one of them, says which tiles stand here, in which order and how wide, and has the form for its own name and sentence (`?open=settings`), so that people see what they change. The standard tiles of Home stay on Home ([DECISIONS.md](../DECISIONS.md) section 5: only Studio's package hands out how it draws tiles); a list, a chart or a figure from Studio says the same here.

**No period, no "Whose money".** A tile names its own time and its own member; "As on the page" means this month, as on Home. The old page mixed tiles that followed the top bar with tiles that did not, and nothing said which. A page for one person is made of tiles for that person. Past months are in Reports.

## 2. The answer
Only the household knows what its page is about, so the answer is a sentence it writes, with figures in it, like a note in Studio: "The shop kept {{shop_kept|money}} in {{month}}."

| Case | Shown |
|---|---|
| A sentence, all figures known | The shop kept **$718** in December so far. |
| A figure leaves something out | … That leaves out amounts in CHF, which have no exchange rate. |
| A figure is gone or cannot be worked out | Amber, instead of the sentence: "The sentence at the top uses a figure that is gone." → **Change it** (`?open=settings`; without the link for a member who may only look) |
| No sentence | No answer, but a quiet link in its place: **Write a sentence for the top** (`?open=settings`). A member who may only look sees the tiles at once. Most converted pages start like this, and it must look finished |

There is no attention list: a tile that has a problem says so in its place, and Studio lists all of them.

## 3. Wireframes
```
360 px                                1280 px
┌────────────────────────────────┐    ┌ rail ───────┬──────────────────────────────────────────────────────────────────┐
│ CashFlux                    🔔 │    │ …           │ Side hustle                                            [More ▾]  │
│ Side hustle             More ▾ │    │ Understand  │ The shop kept $718 in December so far.                           │
│ The shop kept $718 in          │    │  Reports    │ ┌ Kept this month ┐ ┌ Savings rate ──┐ ┌ In and out ─── Reports ┐│
│ December so far.               │    │  …          │ │ $2,060          │ │ 33%            │ │ You kept $2,060 in     ││
│ ┌ Kept this month ── $2,060  ┐ │    │ Your pages  │ │ whole household │ │ this month     │ │ December.              ││
│ │ whole household            │ │    │ ▌Side hustle│ └─────────────────┘ └────────────────┘ │ ▇▂ ▇▃ ▇▂ ▇▂            ││
│ └────────────────────────────┘ │    │  Priya's B… │ ┌ Business ────── All transactions ┐   │ Sep Oct Nov Dec        ││
│ ┌ Savings rate ──────── 33%  ┐ │    │  Marcus's … │ │ Etsy payout          +$412.60    │   │ Show data              ││
│ └────────────────────────────┘ │    │ Set up      │ │ Sales, Dec 18                    │   └────────────────────────┘│
│ ┌ In and out ─────── Reports ┐ │    │  Categories │ │ Candle Supply Co      −$64.20    │   ┌ Orders ────── Open file ┐│
│ │ You kept $2,060 in         │ │    │  Studio     │ └──────────────────────────────────┘   │ Month   Orders  Revenue ││
│ │ December.                  │ │    │  …          │                                        │ Nov         49    1,012 ││
│ │ ▇▂ ▇▃ ▇▂ ▇▂   Show data    │ │    │             │                                        └─────────────────────────┘│
│ └────────────────────────────┘ │    └─────────────┴──────────────────────────────────────────────────────────────────┘
│ Home Transactions Add Budgets  │    (tiles of one row are equally high; drawn unequal here to show their contents)
└────────────────────────────────┘
"More": Arrange tiles, Page settings.         Address that leads nowhere:
Drawer "Tiles", as on Home, from the bottom   ┌──────────────────────────────────────────────┐
on a phone, from the right on a wide window:  │ This page does not exist                     │
│ On this page:      In and out   ↑ ↓ ⋯       │ It may have been deleted.                    │
│ Not on this page:  Trip money   [Add]       │ [Go to Home]   All your pages                │
│                    Net worth    [Add]       └──────────────────────────────────────────────┘
│ [Build a tile]
```
**48 to 56.25 rem**: one column of tiles, as on Home, with the rail behind "All pages".

## 4. Parts
`Page(area pages.API, do Commands) router.PageFunc`; `Commands` is in section 9. Data: `design.ReadBy` on the slug, `area.Page(ctx, slug)`.

| Part | Component and options | Data | Action |
|---|---|---|---|
| Head | `design.Page`; `Title` is the page's name, `ViewOnly`, `MoreFn` only when `CanEdit`: "Arrange tiles", "Page settings". No main button: this page is for looking | `Page.Name`, `.CanEdit` | `?open=tiles`; `?open=settings` |
| Answer | `design.Opening`; the sentence is the person's own text, so it is `design.Written` | `Page.Opening` | section 2 |
| Board | `design.Board`; `Label` "Tiles of Side hustle"; `OnAdd` only when `CanEdit` | `Page.Tiles` | `?open=tiles` |
| A tile people made | `do.CustomTile`, drawn by Studio | the tile's id | its link |
| Drawer "Page settings" | `design.Editor`: Name, Sentence at the top, Show in the menu; "Delete page" with Undo. A link leads to Studio's figures, whose names go into the sentence | `area.List` with the stamp of the page | `Edit`, `Remove` |
| Drawer "Tiles" | `design.Drawer` with `design.Arranger`, without `Sets`, plus the link "Build a tile". `Own` is false for all: taking a tile off never deletes it | `Page.Tiles`, `.Others` | `PlaceTile`, `ResizeTile`, `PutTile`, `TakeOff`; `/studio?edit=new&on=<page id>` |

- **Tiles on offer**: the household's own that are not here, by title. A tile stands once on a page and on any number of pages.
- **Changing a tile people made** is in its `⋯` in the drawer: "Change in Studio" (`/studio?edit=<tile id>`). When the tile is on another board too it says "Change it everywhere, in Studio". So #500's "edit a widget in a sheet" is Studio's form, one press away.
- **What this page asks of Studio's tiles**, because sample pages depend on it:
  - The account, category, tag or member a tile is limited to stands under the title as a quiet line. Two tiles called "Net worth" must not be told apart by guessing.
  - Something it is about was deleted: the tile says so ("The account this was about is gone.") with "Change in Studio". It never counts something else instead (#609).
  - A table fits 360 px without scrolling sideways: each row becomes a `design.Rows` row, the first column as title, the last as `Reading`, up to three between them as `Facts` with their heading ("Orders 49"). From 48 rem `widgets.DataTable`. Cells are shown as they are in the file; numbers stand at the right edge and are never added up. "10 of 24 rows" stands below when there are more.
  - Headings in a note start at level 3, below the title of the tile. Links to other sites open in a new tab and say so.
  - A picture is as wide as the tile and at most 24 rem high, whole, with its description. Its link is "Open file".

## 5. States
- **Loading**: the head keeps its place; the name comes with the page. After 150 ms one skeleton for each saved tile once the arrangement is read, before that four. Moving from one custom page to another shows the new one's skeleton, never the old tiles under a new name. **Failed**: `design.Load` under the head. A tile that fails does so alone.
- **Empty page**: the board's own empty view, "There are no tiles on this page" with "Add tiles". Without the button for a member who may only look.
- **No such page**: `widgets.EmptyState` with heading level 1, "This page does not exist", as in section 3. The same when the page is deleted while it is open. Undo brings it back in place.
- **Partial**: each tile names what it leaves out; the sentence does so too.
- **View-only**: the line in the head, no "More". Unlike Home, a page belongs to the household, so arranging it needs the right to edit.
- **Conflict**: arranging has no form to lose, so the newest order wins. In "Page settings" somebody else may have saved first: nothing is overwritten, and the form offers to load what they saved.
- **An unknown figure in the sentence**: the form keeps what was typed and names the figure below the field.
- **Offline**: everything works, pictures too, once they are on this device.

## 6. What moved, merged or went away
| Baseline | Now |
|---|---|
| Add widget, with its form | "Arrange tiles" puts tiles on the page, "Build a tile" makes one in Studio and puts it here |
| Edit widget, inside the tile | Studio. A tile with a `Spec` can be changed at last (#610) |
| Cycle width, cycle height, drag | The drawer: ↑, ↓ and three widths, the same with a finger, a keyboard and a mouse. No heights |
| Remove widget | "Take off", with Undo. The tile stays in Studio |
| Period of the top bar for tiles from Home | Gone; section 1 |
| The account's name as a pill | A line under the title |
| Chart titles that always lead to Accounts | The page behind the data, chosen by the kernel |
| My pages in the menu: new, order, hidden pages | Studio, Pages. The menu only leads somewhere; section 9 |
| Rename, hide, delete | "Page settings" on the page itself, and in Studio, Pages |
| A new name breaks the address | Old addresses go on working and lead to the new one |
| Icon of a page | Dropped: it was never shown |

**Pages of the current app** are converted once, without a person noticing, and with nothing lost:

| Saved | Becomes |
|---|---|
| `kpi`, with or without `Spec` | A figure. Format *number* becomes an amount when the formula gives one. An empty formula: a figure that asks for one |
| `list` | A list with 5 rows, its account or tag kept. `budgets` shows what is used of the limit, `tasks` only open ones, `accounts` only those in use, `bills` also the amount, `transactions` none of days to come |
| `chart` without `Spec` | A chart of net worth over 6 months; with one, the same subject and months. *cashflow* shows in and out |
| `text`, `table`, `image` | A note, a table, a picture. Without a file: one that asks for it |
| `component` (a tile of Home) | A tile of the household's own with the same subject, account and time: `kpi-…`, `savings`, `health` a figure; `accounts`, `recent`, `bills`, `budgets`, `goals`, `todo` a list; `trend`, `cashflow`, `breakdown`, `forecast` a chart. Its name becomes its title. What only makes sense on Home (`attention`, `freshness`, `highlight`, `smart-digest`, `anomaly-hub`, `monthly-recap`) becomes a note that says where it is now |
| An unknown kind | A note that names what stood there |
| Width 1, 2, 3 to 4 | `Small` for a figure and `Half` for the rest; `Half`; `Full` |
| Order | That of `Layout`, then tiles missing in it. This is what a wide window showed; the phone now follows it |

## 7. Addresses and keys
`/p/{slug}`, all of today's; `?open=tiles`, `?open=settings`. A new name gives a new address, and the page moves there after saving. A former address of a page leads to the present one with everything after `?`, and replaces the entry in the history. A page in use wins over a former address of another.
Links out: `/studio?view=pages`, `/studio?view=figures`, `/studio?edit=<tile id>`, `/studio?edit=new&on=<page id>`, and those of the tiles. After saving, Studio leads back here.
`Esc` closes the drawer; there is no `n`, as there is no main button. Focus and announcements in the drawer are those of Home. When the menu leads to another custom page, the focus goes to the new `h1`, as with every page.

## 8. Copy
Keys start with `web.custom.` unless they are written in full.

| Key | Text |
|---|---|
| `answer.missing` | That leaves out amounts in {currencies}, which have no exchange rate. |
| `answer.gone` | The sentence at the top uses a figure that is gone. |
| `answer.failed` | The sentence at the top cannot be worked out. |
| `answer.change` | Change it |
| `answer.write` | Write a sentence for the top |
| `board` | Tiles of {page} |
| `arrange` | Arrange tiles |
| `settings` | Page settings |
| `form.name` | Name |
| `form.opening` | Sentence at the top |
| `form.openingHelp` | Say how it is going. A figure goes in double braces, such as {example}. You can leave this empty. |
| `form.figures` | Find a figure in Studio |
| `form.menu` | Show in the menu |
| `form.address` | Its address becomes {address}. The old one keeps working. |
| `form.save` | Save changes |
| `form.remove` | Delete page |
| `saved` | Changes saved |
| `removed` | Page deleted |
| `tile.change` | Change in Studio |
| `tile.everywhere` | Change it everywhere, in Studio |
| `none.title` | This page does not exist |
| `none.text` | It may have been deleted. |
| `none.home` | Go to Home |
| `none.pages` | All your pages |
| `web.nav.yours` | Your pages |
| from the board | `web.board.*` as in Home's design |

## 9. Missing
**The menu.** The rail has one more group, **"Your pages"**, between "Understand" and "Set up", in the order set in Studio, each page by its name, without icons. On a phone and a tablet it stands in the same place behind "More" and "All pages". The bottom bar stays as it is. Hidden pages are left out and still open by address. Without pages, or while they are read, there is no group and no gap; if reading fails, the rail simply lacks it. It follows every change at once, also Undo. Long names wrap to two lines. Nothing is made or changed in the menu: Studio, Pages does that, and it is in the next group.
The shell reads `pages.API.List` and leaves out the hidden ones. `NavRailOpts.Groups` cannot follow data (Widgets#226); until then the shell draws the rail again when this list changes, and only then. Search, when the shell has one, reads the same list.

**Shared parts.** `Board`, `Arranger`, `Drawer` and `Written` as they are. One wish: `ArrangerOpts.Build string`, where "Build a tile" leads, so that the new tile comes back to this page (`/studio?edit=new&on=<page id>`); until then it is `/studio`.

**Studio** draws the tiles with `studio.Tile`; `internal/webui/custompage.go` brings the two together.

**`internal/kernel/pages`**: the contract is [api.go](../../../internal/kernel/pages/api.go), for this page, Studio's "Pages" and the menu. It answers now; the example household has `/p/side-hustle`, `/p/priya-business` and `/p/marcus-hobbies`, each with a sentence. The examples in `internal/webui/pages/custom` serve only its tests.
- `Words`, `Value` and the calculation of a figure in a text are Studio's too. Areas do not import each other, so they belong in the pure package that studio, pages and dashboard share (Kernel K). That is also where #609 gets fixed.
- New fields of a stored page: the first sentence, and its former slugs. Both are optional, so old exports load. A page keeps ids and widths of its tiles; the tiles themselves become Studio's records. The conversion in section 6 must be one command with Studio's own, and be tested with the three sample pages.
- `artifacts` refuses to delete a file that a page uses; after the conversion the use is a tile's.

**Pins** of the old menu that lead to `/p/{slug}` keep working through former addresses. **Other pages** link here with `/p/<slug>` only.
**Checks**: `scripts/port-look.sh tip --script custom.mjs` opens the three pages from the menu at 360, 768 and 1280, light and dark, at 320 px and with letters of 200 %, and uses them by touch and by keyboard.
**Widgets:** [#277](https://github.com/monstercameron/GoWebFrameWidgets/issues/277) percent axes are cut off; [#276](https://github.com/monstercameron/GoWebFrameWidgets/issues/276) labels of charts with letters of 200 %; [#226](https://github.com/monstercameron/GoWebFrameWidgets/issues/226) `NavRail` groups that follow data; [#200](https://github.com/monstercameron/GoWebFrameWidgets/issues/200) as on Home. Werks: nothing.
