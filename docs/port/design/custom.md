# Custom pages, made by people in Studio

Baseline: [pages/custom.md](../pages/custom.md). Issues: #499 (page), #500 (phone). Follows [dashboard.md](dashboard.md) for the board and [studio.md](studio.md) section 4a for the tiles. Shared parts: [KIT.md](../KIT.md).

## 1. Question and kind
**How is this one thing going?** The shop, the trip, the car. CashFlux has no page for it, so the household put its own tiles together. A **board**, like Home, with the same tiles, the same frame and the same way of arranging.
People look once a week, see that the shop earned something, and leave. On a bad day a figure is lower than expected, and its title leads to the records behind it.

**Who does what.** Studio makes and changes tiles, and gives a page its name, its first sentence and its place in the menu. This page shows it and says which tiles stand here, in which order and how wide. Home owns its standard tiles, and they are the same here.

**No period, no "Whose money".** A tile names its own time and its own member; "As on the page" means this month, as on Home. The old page mixed tiles that followed the top bar with tiles that did not, and nothing said which. A page for one person is made of tiles for that person. Past months are in Reports.

## 2. The answer
Only the household knows what its page is about, so the answer is a sentence it writes, with figures in it, like a note in Studio: "The shop kept {{shop_kept|money}} in {{month}}."

| Case | Shown |
|---|---|
| A sentence, all figures known | The shop kept **$718** in December so far. |
| A figure leaves something out | … That leaves out amounts in CHF, which have no exchange rate. |
| A figure is gone or cannot be worked out | Amber, instead of the sentence: "The sentence at the top uses a figure that is gone." → **Change it** (`/studio?view=pages&open=<page id>`; without the link for a member who may only look) |
| No sentence | No answer. The page opens with its tiles. Most converted pages start like this, and it must look finished |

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
| Head | `design.Page`; `Title` is the page's name, `ViewOnly`, `MoreFn` only when `CanEdit`: "Arrange tiles", "Page settings". No main button: this page is for looking | `Page.Name`, `.CanEdit` | `?open=tiles`; `/studio?view=pages&open=<page id>` |
| Answer | `design.Opening`; the sentence is the person's own text, so it needs `design.Written` (new, section 9) | `Page.Opening`, `.Missing`, `.Trouble` | section 2 |
| Board | `design.Board`; `Label` "Tiles of Side hustle"; `OnAdd` only when `CanEdit` | `Page.Tiles` | `?open=tiles` |
| A tile people made | `do.CustomTile`, drawn by Studio | the tile's id | its link |
| A standard tile | `do.HomeTiles`, drawn by Home, with the options kept here | id and `Options` | its link |
| Drawer "Tiles" | `design.Drawer` with `design.Arranger`, without `Sets`, plus the link "Build a tile". `Own` is false for all: taking a tile off never deletes it | `Page.Tiles`, `.Others` | `Move`, `Resize`, `Put`, `TakeOff`; `/studio?edit=new&on=<page id>` |
| Options of a standard tile | in the same drawer with "Back", drawn by Home (`do.HomeOptions`) | `Options` | `?edit=<tile id>`; `Configure` |

- **Tiles on offer**: first the household's own that are not here, then the standard tiles, except "Since Tuesday", which belongs to a visit to Home. A tile stands once on a page and on any number of pages.
- **Changing a tile people made** is in its `⋯` in the drawer: "Change in Studio" (`/studio?edit=<tile id>`). It says "This changes it everywhere it is shown." when the tile is on another board too. So #500's "edit a widget in a sheet" is Studio's form, one press away.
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
- **Conflict**: none. Arranging has no form to lose; the newest order wins. `?edit=` of a tile that is gone: `design.Gone`.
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
| My pages in the menu: new, rename, hide, delete, order, hidden pages | Studio, Pages. The menu only leads somewhere; section 9 |
| A new name breaks the address | Old addresses go on working and lead to the new one |
| Icon of a page | Dropped: it was never shown |

**Pages of the current app** are converted once, without a person noticing, and with nothing lost:

| Saved | Becomes |
|---|---|
| `kpi`, with or without `Spec` | A figure. Format *number* becomes an amount when the formula gives one. An empty formula: a figure that asks for one |
| `list` | A list with 5 rows, its account or tag kept. `budgets` shows what is used of the limit, `tasks` only open ones, `accounts` only those in use, `bills` also the amount, `transactions` none of days to come |
| `chart` without `Spec` | A chart of net worth over 6 months; with one, the same subject and months. *cashflow* shows in and out |
| `text`, `table`, `image` | A note, a table, a picture. Without a file: one that asks for it |
| `component` without account, own period or own title | The standard tile, by the table of Home (`kpi-income` becomes `month`, and so on). Two that become the same: the first stays |
| `component` with one of these | A tile of the household's own: figure, list or chart with that account and time. Where the tile never followed the account (budgets, goals, to-do, health), the standard tile |
| An unknown kind | A note that names what stood there |
| Width 1, 2, 3 to 4 | `Small` for a figure and `Half` for the rest; `Half`; `Full` |
| Order | That of `Layout`, then tiles missing in it. This is what a wide window showed; the phone now follows it |

## 7. Addresses and keys
`/p/{slug}`, all of today's; `?open=tiles`; `?edit=<tile id>`. A former address of a page leads to the present one with everything after `?`, and replaces the entry in the history. A page in use wins over a former address of another.
Links out: `/studio?view=pages`, `&open=<page id>`, `/studio?edit=<tile id>`, `/studio?edit=new&on=<page id>`, and those of the tiles. After saving, Studio leads back here.
`Esc` closes the drawer; there is no `n`, as there is no main button. Focus and announcements in the drawer are those of Home. When the menu leads to another custom page, the focus goes to the new `h1`, as with every page.

## 8. Copy
Keys start with `web.custom.` unless they are written in full.

| Key | Text |
|---|---|
| `arrange` | Arrange tiles |
| `settings` | Page settings |
| `board` | Tiles of {page} |
| `answer.missing` | That leaves out amounts in {currencies}, which have no exchange rate. |
| `answer.gone` | The sentence at the top uses a figure that is gone. |
| `answer.failed` | The sentence at the top cannot be worked out. |
| `answer.change` | Change it |
| `tile.change` | Change in Studio |
| `tile.everywhere` | This changes it everywhere it is shown. |
| `none.title` | This page does not exist |
| `none.text` | It may have been deleted. |
| `none.home` | Go to Home |
| `none.pages` | All your pages |
| `web.nav.yours` | Your pages |
| from the board | `web.board.*` as in Home's design |

For Studio's page form: "Sentence at the top" with the help "Say what this page is about, with figures in double braces: {example}. You can leave it empty."

## 9. Missing
**The menu.** The rail has one more group, **"Your pages"**, between "Understand" and "Set up", in the order set in Studio, each page by its name, without icons. On a phone and a tablet it stands in the same place behind "More" and "All pages". The bottom bar stays as it is. Hidden pages are left out and still open by address. Without pages, or while they are read, there is no group and no gap; if reading fails, the rail simply lacks it. It follows every change at once, also Undo. Long names wrap to two lines. Nothing is made or changed in the menu: Studio, Pages does that, and it is in the next group.
The shell needs, from `pages.go`: `YourPages func(context.Context) ([]MenuPage, error)`, `type MenuPage struct { ID, Name, Slug string }`, from `pages.API.List` without the hidden ones. `NavRailOpts.Groups` cannot follow data (Widgets#226); until then the shell draws the rail again when this list changes, and only then. Search, when the shell has one, reads the same list.

**Shared parts.** `Board`, `Drawer`, `Opening` as they are, and:
```go
// Written is a person's own sentence, which has no message in the catalogue. The values in it are set in bold.
func Written(parts ...Part) Sentence
// Arranger as in KIT.md, and one more entry for the menu of a tile:
//   More func(id string) []widgets.Action
```
**Home and Studio** export how they draw their tiles; pages do not import each other, so `pages.go` hands them over:
```go
type Commands struct {
	CustomTile  func(context.Context, string) design.Tile // studio.Tile(host.Studio), the same Home gets
	HomeTiles   func(ctx context.Context, options rx.Getter[map[string]widgetcfg.Config]) func(context.Context, string) design.Tile // reads once for all tiles of the page
	HomeOptions func(ctx context.Context, id string, value rx.Getter[widgetcfg.Config], set func(widgetcfg.Config)) h.Node }
```
**`internal/kernel/pages`** (not moved yet). Studio's design asks for `List`, `Address`, `Add`, `Edit`, `Move` and `Remove`; its `Draft` and form need one more field, `Opening string`. This page needs besides, commands returning `(kernel.Receipt, error)` with Undo and `kernel.EditRecords`:
```go
Page(ctx context.Context, slug string) (Page, error) // a not-found problem when no page has or had this address
PutTile(ctx, pageID, tileID string); TakeOff(ctx, pageID, tileID string)
PlaceTile(ctx, pageID, tileID, neighbourID string)   // takes the neighbour's place, as Arranger.Move
ResizeTile(ctx, pageID, tileID string, width int)    // 1, 2 or 4 quarters, as on Home
Configure(ctx, pageID, tileID string, options widgetcfg.Config) // standard tiles only

type Page struct { ID, Name, Slug string; CanEdit bool // Slug is the present one: if it differs, the address was a former one
	Opening []Words; Missing []string; Trouble *kernel.Problem // Words{Text string; Value *Value}, as in a note of Studio
	Tiles []Tile; Others []Tile }
type Tile struct { ID, Title string; Width int; Standard, Elsewhere bool; Options widgetcfg.Config; Widths []int }
```
- `Words`, `Value` and the calculation of a figure in a text are Studio's. Areas do not import each other, so they belong in a pure package that studio, pages and dashboard share. That is also where #609 gets fixed.
- New fields of a stored page: `Opening`, and `Former []string`, its earlier slugs. Both are optional, so old exports load. A page keeps ids and widths of its tiles; the tiles themselves become Studio's records. The conversion in section 6 must be one command with Studio's own, and be tested with the three sample pages.
- `artifacts` refuses to delete a file that a page uses; after the conversion the use is a tile's.

**Pins** of the old menu that lead to `/p/{slug}` keep working through former addresses. **Other pages** link here with `/p/<slug>` only.
**Widgets:** [#226](https://github.com/monstercameron/GoWebFrameWidgets/issues/226) `NavRail` groups that follow data; [#200](https://github.com/monstercameron/GoWebFrameWidgets/issues/200) as on Home. Werks: nothing.
