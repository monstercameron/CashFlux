# The shared kit

What pages share, in `internal/webui/design`. The first designs asked for the same things in different shapes; this is the one shape each of them gets. Designs and pages use these names. A page that needs something else asks the coordinator; it does not make its own.

Status: *there* is built, *next* is being built. The source is the reference once a part is built.

## Lists (there, extended next)

One row for every list in the app: registers, tiles and drawers. A title that opens the record, facts below it, one figure at the right edge, and at most two buttons or a menu.

```go
type Row struct {
	ID    string
	Title string
	Href  string // makes the title a link, usually ?open=<id>
	Tick  *Tick  // a checkbox at the left, for things that get done
	// Detail is one quiet sentence. Facts are short facts side by side, used instead of a sentence
	// joined with commas. Note is a last line of its own.
	Detail   string
	Facts    []Fact
	Note     string
	NoteTone Tone
	// Total is the amount at the right edge; Reading is words there instead, such as "$38 over".
	Total   *kernel.Total
	Reading string
	Tone    Tone
	Signed  bool
	Meter   *Meter
	Course  []DayAmount // a small line of the last months in the same place, hidden from screen readers
	Shares  []Share // a bar in the place of the meter: how much of the whole the record is, and of which parts
	Actions []widgets.Action    // two at most
	Menu    []widgets.MenuEntry // the rest, behind one button
	OnMenu  func(id string)
	Switch  *Switch // instead of Actions, for a record that is on or off
	Rows      []Row // records below this one, such as subcategories
	Folded    bool  // hides them, when RowsOpts.OnFold is there
	Brief     bool  // one line for a journal: Detail follows the title, Facts stand at the edge instead of Total, Reading and Course
	FoldLabel string // names the arrow, such as "Subcategories of Food"
	Part      string // the part of the page's picture it belongs to; several rows may have the same
}
type Switch struct { On bool; Label string; Set func(on bool) } // shows On, like a Tick
type Fact struct { Text string; Tone Tone }
type Tick struct { Done bool; Label string; Set func(done bool) }
// Meter is a bar under the row. Marker, from 1 to 100, is where it should be by now; 0 draws none.
// Limit is for a target that should not be passed, such as a budget: the bar has room beyond it, and what goes over is red.
type Meter struct { Percent, Marker int; Limit bool; MarkerText string; Tone Tone }

// Share is a part of a row's bar. Percent is of the whole list. Color is as stored, "" for ink.
type Share struct { Name string; Percent int; Color string }

type Group struct {
	ID, Title, Note string
	Count  int           // shown after the title when it is not 0
	Total  *kernel.Total
	Rows   []Row
	Folded bool
	Fixed  bool           // always open, without an arrow, in a list whose rows fold
	Action *widgets.Action // for all rows of the group
	More   *widgets.Action // "Show 20 more"
}
type RowsOpts struct {
	Label, Title kit.Text
	Rows      rx.Getter[[]Row]
	Groups    rx.Getter[[]Group] // instead of Rows
	OnFold    func(id string, folded bool) // the id of a group or of a row with rows; nil: nothing folds
	Plain     bool       // no panel around it: inside a tile or a drawer
	Selection *Selection // nil: rows cannot be selected
	Total     rx.Getter[*kernel.Total] // the sum of the list, beside its title
	Keys      map[string]func(id string) // letters that act on the record whose title has the focus
	Limit     int // rows shown at first, in the list or in each group; then "3 more" opens the rest
	MoreText  func(group string, count int) string // instead of "3 more": "3 more late payments"
	Pointed   *rx.Signal[string] // the part that is pointed at, shared with the picture; "" for none
	Abreast   bool // for long lists: from 52rem the facts, the same in each row, have columns beside the title and the amounts end at the edge
}
func Rows(ctx context.Context, o RowsOpts) h.Node
func RowBody(ctx context.Context, row Row) h.Node // the row's contents for a card on a board
func RowKeys(ctx context.Context, id string, keys map[string]func(id string)) h.Item // the same letters for a title in a DataTable
```

- A register can be walked with the arrow keys from title to title. When a row goes away, the focus moves to the same control of the next row, else the one before, else the group's heading.
- A list that shows only some of its records says so. Pass all rows and a `Limit`; the list cuts, counts and draws the button. It never hides a single row, and while people select it shows all of them.
- Redrawing follows the rule of today's `Rows`: new texts change in place, and only parts that come or go redraw a row.

**A table of the same records.** `RecordTable` is for a long list in a wide window that people look things up in and sort, such as payments. It takes the `Row` of `Rows` and says in which column its facts stand, so a page words a record once and shows it as a list below `ds.AtLG`. The rows come sorted: `OnSort` hands the press to the kernel, which sorts all matches and not only those on screen. It has the menus, buttons, notes, letters and arrow keys of `Rows`. With a `Selection` every row has a box from the start, so the page has no "Select" button beside it. The headings stay below the bar of the app while the rows go by.

```go
type RecordColumn struct { ID string; Title kit.Text; Part RecordPart; Fact int; Sorts, Buttons, Numeric bool } // Part: FactPart, NamePart or FigurePart
type RecordTableOpts struct {
	Label     kit.Text
	Rows      rx.Getter[[]Row]
	Columns   []RecordColumn // fixed; put the table in an h.Key when they change
	Menus     bool
	Selection *Selection
	Keys      map[string]func(id string)
	Pointed   *rx.Signal[string]
	Sort      rx.Getter[widgets.TableSortState]
	OnSort    func(column string, down bool) // an empty column asks for the usual order
	Plain     bool // frameless, non-sticky, non-sortable compact table for drawers and tiles
}
func RecordTable(ctx context.Context, o RecordTableOpts) h.Node
```

**Pages.** `Pager` goes under a list or table that the kernel hands out in parts. It says "26 to 50 of 122", turns the pages and offers how many records a page has. It is not there while everything fits on the smallest page, and a new page starts at the top of the list.

```go
type PageShown struct { Skipped, Size, Count int }
type PagerOpts struct { Shown rx.Getter[PageShown]; Sizes []int; OnPage, OnSize func(int); List *h.ElRef }
func Pager(ctx context.Context, o PagerOpts) h.Node
```

**Selecting several.** `Select` starts it, the whole row then toggles, and a bar at the bottom says what can be done. "All" means every record that matches, shown or not. A command that succeeds ends it, one that fails keeps it, Escape leaves it.

```go
func NewSelection(ctx context.Context, all rx.Getter[[]string]) *Selection
func (s *Selection) IDs(t *rx.Track) []string
func (s *Selection) Signal() *rx.Signal[[]string] // for a wide DataTable, which then uses the same bar
func (s *Selection) Button(ctx context.Context) h.Node
func (s *Selection) Start() // for "Select" as an entry of the page's menu, on phones
s.Says rx.Getter[string] // optional: words beside the count, such as what the rows come to
func (s *Selection) End() // after a drawer that BulkAction.Open opened has done its work
func SelectionBar(ctx context.Context, s *Selection, actions []BulkAction) h.Node
type BulkAction struct { ID string; Label kit.Text; Run func(ids []string) error; Open func(ids []string); Choices []BulkChoice } // Open asks for more first, instead of Run
type BulkChoice struct { ID string; Label kit.Text; Heading bool; Run func(ids []string) error }
```

## Boards (there)

For Home, custom pages and Studio.

```go
type TileSize string // TileSmall, TileHalf, TileFull
type Placed struct { ID string; Size TileSize }
type Tile struct {
	Title  kit.Text
	Link   *widgets.Action                // the page behind the tile, or one command
	Says   rx.Getter[*Sentence]           // nil shows none
	Body   func(context.Context) h.Node
	Empty  rx.Getter[*widgets.EmptyOpts]  // compact, instead of Says and Body
	Failed rx.Getter[error]
	Retry  func()
	Back   func(context.Context) h.Node  // its settings, on the back; Turned says which side is up
	Turned rx.Getter[bool]
}
type BoardOpts struct { Label kit.Text; Tiles rx.Getter[[]Placed]; Tile func(ctx context.Context, id string) Tile; OnAdd func() }
func Board(ctx context.Context, o BoardOpts) h.Node

type BoardChoice struct { Placed; Title string; Sizes []TileSize; Options, Own bool }
type ArrangerOpts struct {
	On, Off rx.Getter[[]BoardChoice]
	Sets    []widgets.MenuEntry
	OnSet   func(id string)
	Move    func(id, neighbourID string)
	Resize  func(id string, size TileSize)
	Add, Remove, Options func(id string)
	More    func(id string) []widgets.Action // further entries for the menu of a tile
}
func Arranger(ctx context.Context, o ArrangerOpts) h.Node
```

## The page (there, extended next)

- `Opening.Links []widgets.Action`: quiet links under the answer.
- `PageOpts.MoreFn rx.Getter[[]widgets.MenuEntry]`: instead of `More` when the menu depends on data.
- `PageOpts.Second *widgets.Action`: an optional secondary action drawn directly before `Main`, at most one, for something people look for next to the main action. It follows `MainWhen` like `Main`, and on phones (`ds.BelowMD`) it is not drawn as a button and stands first in the page's menu instead. Pages without `Second` stay as they are.
- `design.SmartWith(ctx, action, titleKey)`: like `design.Smart`, marks a button with the Smart+ plus on its border using its own title key instead of "Suggested by Smart+". `design.SmartEntry(entry)` marks a menu entry so `design.Menu` draws the plus on its glyph.
- `widgets.Action.Href` works for the main action.
- `Notice(ctx, widgets.AlertOpts)` is every warning and hint on a page, instead of `widgets.Alert`. The widget fades in, and stays invisible when it is built while a part of the page is swapped (GoWebFrameWerks#238). `Tabs`, `Stepper`, `Accordion`, `Banner` and `EditablePanel` take the place of the widgets of the same name for the same reason, with the same options.
- `PageOpts.Keys map[string]func()`: the keys of a page, such as `design.KeyAdd` ("n") for adding. A listener in a fragment (`h.Shortcut` beside other nodes) is dropped by the browser (GoWebFrameWerks#241), and a test refuses it.
- `Link(name, text, href)` is a part of a sentence that leads somewhere, beside `Word` and `Figure`.
- `GuardDirty(ctx, dirty)` asks before somebody leaves the page with a draft. An `Editor` does it by itself; a part with a draft of its own calls it. `Use(ctx).Unsaved()` says whether there is one.
- `TextLink(ctx, action)` is a quiet link on its own, such as "All bills" at the end of a tile. Without `Href` it is a button that looks the same.

```go
// MemberFilter shows nothing until there are two members. The address holds ?member=<id>.
type MemberChoice struct { ID, Name string }
func MemberFilter(ctx context.Context, rc *router.Context, members rx.Getter[[]MemberChoice]) h.Node

// Period is ‹ March 2026 ›. The address holds ?month=2026-03, or ?year=2026 when Years is set; neither is the current one.
type PeriodOpts struct { Today rx.Getter[time.Time]; Years bool }
func Period(ctx context.Context, rc *router.Context, o PeriodOpts) h.Node
// Days is what Period shows, for a query. Both days are included, as everywhere in the kernel.
type Days struct { From, To time.Time }
func PeriodDays(rc *router.Context, o PeriodOpts) rx.Getter[Days]

// Filters is one button with the number of filters that are on, and its drawer. q and each ID are in the address.
// The first option is the default, except with Several, whose word holds the chosen ones for SplitWord. Range asks for two
// amounts instead, and AmountRange.Of reads them from the address.
type Filter struct { ID string; Label kit.Text; Options rx.Getter[[]kit.Option]; Several bool; Range *AmountRange }
type AmountRange struct { Min, Max string; Currency rx.Getter[string] }
type FiltersOpts struct { Search kit.Text; KeepSearch bool; Filters []Filter; Matches rx.Getter[string]; Views *ViewsOpts }
type ViewsOpts struct { Names rx.Getter[[]string]; Active rx.Getter[string]; Choose, Save, Forget func(name string); Actions func(t *rx.Track, name string) []widgets.Action }
func Filters(ctx context.Context, rc *router.Context, o FiltersOpts) h.Node
func ClearFilters(rc *router.Context, all []Filter) // for the page on which nothing matches

// TimeShown is for a page that shows more than a month or a year at a time: a button that names the time, and a drawer,
// ?open=time. The address holds month=, year=, months=1|12|all or from= and to=, and against=before|year|none. RangeOf reads
// it; a time nobody can read counts as none. Shown is for a page that then falls back to another time than everything.
type RangeOpts struct { Today, First rx.Getter[time.Time]; Shown rx.Getter[Range]; Choose func(Range); Against bool }
type Range struct { Month, Year string; Months int; All bool; From, To time.Time; Against string }
func RangeOf(rc *router.Context) rx.Getter[Range]
func TimeShown(ctx context.Context, rc *router.Context, o RangeOpts) h.Node

// Trend is an amount over time, with the expected part drawn lighter. For Accounts, Net worth, Debt and Goals.
type DayAmount struct { Day time.Time; Amount money.Money }
// The scale follows the data, with a line at zero when the amounts cross it. Other is a second line, told
// apart by a dash and not only by its colour; Name and OtherName name the two. "Show data" opens a table
// with the same numbers.
type TrendOpts struct { Title, Name, OtherName kit.Text; Past, Expected, Other rx.Getter[[]DayAmount]; Ink Ink; Small bool } // Ink: OwedInk for the balance of a debt; Small: a plain line for a tile, with nothing in it to press
func Trend(ctx context.Context, o TrendOpts) h.Node

// The showpiece of a page, and motion. COMPONENT_MAP.md has an example for each.
func Showpiece(ctx context.Context, o ShowpieceOpts) h.Node // the frame: message, readout, arrow keys, table, empty state; Longest keeps the room of a title that changes with a slider
func LinePicture(o LineOpts) Picture     // one amount over time, with a second line, the space between, bills, money that comes in (LineDrop.Comes), an amount to keep; Whole leaves out the cents, for an estimate
func BandsPicture(o BandsOpts) Picture   // a whole and its parts over time, on phones with a list of them (TimeBand.Note is beside the name); Other is the way to compare with while a slider moves
func SidesPicture(o SidesOpts) Picture   // what is owned above zero, what is owed below, and what that leaves
func ReasonsPicture(o ReasonsOpts) Picture // from one amount to another, a step for each reason
func PacePicture(bars rx.Getter[[]PaceBar]) Picture // bars with their limit, and today across them; PaceBar.Compare takes the limit as the usual amount, which is not wrong to pass, so nothing is red
func PathPicture(stops rx.Getter[[]PathStop], here rx.Getter[string]) Picture // the steps of a plan
func ChartPicture(chart func(context.Context) h.Node) Picture // a chart of Widgets in the same frame
func WhatIf(ctx context.Context, o WhatIfOpts) h.Node      // a slider, for ShowpieceOpts.Control; Marks name some of its stops. What the picture reads out stands below it, so that it stays under the finger
func ScorePicture(o ScoreOpts) Picture // a score taken apart into its parts, and its months; ScorePart.Short stands beside the ring, on phones only for the part that is read out, and not at 200 % text
func Tries(ctx context.Context, choice, try func(context.Context) h.Node) h.Node // a choice of what to try before its WhatIf: beside the sentence, over a slider of the full width
func StripPicture(o StripOpts) Picture // a day beside the other with its amount or its count as ink: a Month, or From and To, up to five weeks
func KeyFigure(ctx context.Context, o KeyFigureOpts) h.Node // the main figure of a page and how it adds up; Whole leaves out the cents
type Stretch struct { From, To rx.Getter[time.Time]; Choose func(from, to time.Time) } // a stretch of time to choose in a picture
func Counting(ctx context.Context, name string, text rx.Getter[string]) h.Node // a figure that rolls to its value
func Stamp(ctx context.Context, event string, text kit.Text) h.Node // an ink stamp, once for each event
func Turning(ctx context.Context, turned rx.Getter[bool], front, back func(context.Context) h.Node) h.Node // a tile with its settings on the back
func Grown(ctx context.Context, key string) h.Item // on a tile and on what it opens into, with one key: the one grows out of the other
func MarkSaved(ctx context.Context, ids ...string) // a pencil line under saved records; Command does it by itself
func HeldPicture(o HeldOpts) Picture // two bars of one scale, each made of its parts: what is owned and what is owed (Accounts)
func SharesPicture(parts rx.Getter[[]SharePart]) Picture // one bar of counted things and what it is made of (Rules)
func Bars(ctx context.Context, o charts.BarOpts) h.Node // charts.Bar that leaves room for large letters: use it in place of charts.Bar

// Record is a record to read, inside a Drawer: its answer, what needs attention, its buttons, then sections.
// The drawer keeps its own button to close in sight, so there is no Close at the end of RecordOpts.
// When the container is narrower than 24 rem, buttons fill each line.
type Section struct { Title kit.Text; Action *widgets.Action; When rx.Getter[bool]; Body func(context.Context) h.Node } // When nil: always there; Action sits at the right end of the heading's line
type RecordOpts struct {
	Answer    rx.Getter[[]Sentence]
	Attention rx.Getter[[]Attention]
	Main      *widgets.Action
	Actions   []widgets.Action
	More      []widgets.MenuEntry
	OnMore    func(id string)
	Sections  []Section
}
func Record(ctx context.Context, o RecordOpts) h.Node
```

**Figures in sentences.** `AmountText` writes "$182,400.37", for amounts a person compares with a bill. `Whole(m money.Money) string` leaves out the cents, for totals: "$182,400". `PlotValue(m money.Money) float64` is for charts and bars only, never for a text or a sum. The answer of a page is announced when it changes after the first load.

## Words, frames, settings and files (there)

All of them write exact numbers and never go through a float.

| Function | Writes |
| --- | --- |
| `Decimal(value int64, places int) string` | "19.6": a number with that many decimals, grouped, without zeros at the end. `Decimal(n, 0)` is a whole number |
| `Percent(hundredths int) string` | "4.25%" |
| `RateText(r money.Rate) string` | a share or an interest rate as percent: "6.875%" |
| `ExchangeText(r money.Rate) string` | an exchange rate as a number: "1.08", "0.006711" |
| `Months(ctx, tenths int64) string` | "2.3 months", "less than a month" |
| `Bytes(ctx, n int64) string` | "3.2 GB" |
| `Clock(ctx, at time.Time) string`, `Moment(ctx, at, today time.Time) string` | "2:24 PM"; "yesterday, 2:24 PM" |
| `ShortMonth(day time.Time) string` | "Dec" |
| `ValueText(ctx, value any) string` | any field of a record, for a list of what changed; "empty" when there is none |
| `OnDay(ctx, day, today time.Time) string` | a day after a verb: "on Friday", but "tomorrow" |
| `Plural(ctx, key string, n int, args ...i18n.Arg) string` | a message in the words for how many there are, with the number as `{count}` |
| `Written(parts ...Part) Sentence` | a sentence a person wrote, from `Word` and `Figure`, without a message in the catalogue |

Every page does these in the same way too: `JoinCopy` and `JoinTexts` put the wording of its parts together, `SetWord` changes one word of its address without a step for Back, `LoadFailed` says that a record could not be read, `Together` lists the currencies of several totals once each, `DayAmounts` takes the days of a kernel area over for a picture.

```go
// OpeningPart is an answer inside the body, for a page whose views each have one. Opening.More is the way to the rest, in the last line under Attention.
func OpeningPart(ctx context.Context, get rx.Getter[*Opening]) h.Node
// Stacked puts the parts of a page under one another, with the distance all of them have.
func Stacked(ctx context.Context, parts ...func(context.Context) h.Node) h.Node
// Pair is two parts of the same weight next to each other where there is room, such as came in and went out.
func Pair(ctx context.Context, parts ...func(context.Context) h.Node) h.Node
// Beside is two columns, a wide one and a narrow one, where the list of pages is always there, and one below the other elsewhere.
// A LinePicture or BandsPicture alone in its column grows until both end together.
func Beside(ctx context.Context, main, aside func(context.Context) h.Node) h.Node
// TopicLead is the start of a topic: its answer, and at the end of that line its one main action. Either may be nil.
func TopicLead(ctx context.Context, get rx.Getter[*Opening], main *widgets.Action, when rx.Getter[bool]) h.Node
// SectionTitle is the title of a part of a drawer that has no frame of its own.
func SectionTitle(ctx context.Context, title kit.Text) h.Node
// Sign draws the sign of the page with this address in the ink of its area. AreaOf names that area.
func Sign(path string) func(context.Context) h.Node
// PageMenu is the list of pages, for the shell only: a search, groups that fold, a button that narrows it to signs, the current page marked.
func PageMenu(ctx context.Context, o PageMenuOpts) h.Node
// PageOpts.Dock keeps a few words and the one main button in sight on a phone; it takes the place of Main. On a wide screen it stands at the
// end of the page, or with Inside where the page draws it. It rests while a finger types.
func DockPart(ctx context.Context, o DockOpts) h.Node

// PageOpts.Step names the step of a page of several steps. "" while it is not known; when it changes after that, the focus goes to the answer.

// PageOpts.Tabs takes the place of Body when each tab answers its own question: Opening then stands in the panel of the open tab. A page with one answer for all tabs puts design.Tabs into its body.
// PageOpts.Topics takes the place of Body: an index beside the topic in ?view=<id>. On phones the two are
// two screens, with a way back. Choosing puts the focus on the topic's title. At is the topic when the address
// has no view, for example that of ?open=. Above stands over both, such as a search. While Instead is true,
// Other takes the place of the topic.
type TopicsOpts struct {
	Label   kit.Text
	Groups  []TopicGroup
	At      rx.Getter[string]
	Above   func(context.Context) h.Node
	Instead rx.Getter[bool]
	Other   func(context.Context) h.Node
}
type TopicGroup struct { Title kit.Text; Topics []Topic }
type Topic struct { ID string; Title, For kit.Text; Summary rx.Getter[string]; Tone rx.Getter[Tone]; Unlisted rx.Getter[bool]; Body func(context.Context) h.Node }

// Setting is one line: its Control, which names itself with AriaLabel, or a Reading with an Action.
type Setting struct { ID string; Label, Help kit.Text; Control func(context.Context) h.Node; Reading rx.Getter[string]; Action *widgets.Action; When rx.Getter[bool] }
func SettingList(ctx context.Context, title kit.Text, settings ...Setting) h.Node
// NewSaved ties a control to a saved value: Signal() to show, Change(T) as its OnChange, IsBusy. It saves at
// once, and goes back and says why when that fails. Leave Done out where there is nothing to undo.
type SavedOpts[T comparable] struct { Value rx.Getter[T]; Save func(context.Context, T) (kernel.Receipt, error); Done kit.Text }
func NewSaved[T comparable](ctx context.Context, o SavedOpts[T]) *Saved[T]
// ConfirmName is for what cannot be taken back: the button works once the name is typed.
type ConfirmNameOpts struct { Open *rx.Signal[bool]; Title, Text, Button kit.Text; Name rx.Getter[string]; Other *widgets.Action; Do func() }
func ConfirmName(ctx context.Context, o ConfirmNameOpts) h.Node
// Shortcuts are the keys that mean the same on every page: KeyFind, KeySearch, KeyAdd, KeyPages, KeyHelp, KeyClose.
type Shortcut struct { Keys string; Does kit.Text }
func Shortcuts() []Shortcut

// Facts lists term-value pairs in a <dl> with the height, line and spacing of Rows(Plain). Terms sit on
// the left and values wrap at the right edge; a value can be a link and carry a category glyph.
func Facts(ctx context.Context, items []FactItem) h.Node
// PickFiles adds files one after the other, each with a line. A failed one stays with "Try again". Up to 20 MB each.
type PickedFile struct { Name, MIME string; Data []byte }
type PickFilesOpts struct { Label kit.Text; Accept string; Multiple bool; Add func(ctx context.Context, id string, file PickedFile) (kernel.Receipt, error); Done kit.Text; Line func(id string) *widgets.Action }
func PickFiles(ctx context.Context, o PickFilesOpts) h.Node
// PickFilesQuiet is PickFiles as one quiet line in the body font that still takes a drop or a press.
func PickFilesQuiet(ctx context.Context, o PickFilesOpts) h.Node
// PageOpts.Drop takes files dropped anywhere on the page, with the same options. Only those that wait or were refused have a line. PickFiles is needed as well: a finger and the keyboard cannot drop.
type DropOpts struct { PickFilesOpts; When rx.Getter[bool] }
// Swipe is content that one swipe decides, on touch only; every side also needs a button and a key.
func Swipe(ctx context.Context, o SwipeOpts) h.Node
// FileView shows a picture the app keeps itself, and on the whole screen when it is pressed, or says why it cannot.
type FileViewOpts struct { ID string; Name kit.Text; Load func(ctx context.Context, id string) (PickedFile, error) }
func FileView(ctx context.Context, o FileViewOpts) h.Node
// Photo shows the photo of a record in a place of fixed size, small or Wide. One that cannot be read or drawn gives the place back, or shows Else. Its small form stands on a way through Way.PhotoID and WaysOpts.Photo.
type PhotoOpts struct { ID string; Load func(ctx context.Context, id string) (PickedFile, error); Name kit.Text; Wide bool; Else func(context.Context) h.Node }
func Photo(ctx context.Context, o PhotoOpts) h.Node
func DownloadFile(ctx context.Context, file PickedFile) error
func Print(ctx context.Context) error // it blocks: call it in app.Go. Navigation and the page's buttons are left out on paper

// Workbench is a list, the open thing and its settings: beside each other, below 56.25rem without the list
// while something is open, on a phone one at a time. Inspector may be left out.
type WorkbenchOpts struct { List, Canvas, Inspector func(context.Context) h.Node; CanvasLabel, InspectorLabel kit.Text; Open rx.Getter[bool]; Back kit.Text; Close func() }
func Workbench(ctx context.Context, o WorkbenchOpts) h.Node
```

## One meaning on every page

Pages show the same figure only when the kernel has one definition of it, in a pure package that every area uses.

| Word | Definition |
| --- | --- |
| cash and savings | what can be spent now: checking, debit, savings and cash accounts that are in use |
| you own, you owe | by balance, not by kind: an overpaid card is money owned, an overdrawn account money owed. The kernel's `balancesheet` decides it, for every area |
| kinds of account | one set, in one order, for Accounts, Net worth and every picker |
| left out | accounts excluded by choice, and accounts without an exchange rate. They are named, never silently missing, and count in no total: not in net worth, not in cash and savings, not in a list of what changed |
| overdue, due today | compared with the household's day, `Kernel.Today` |

## Forms (there, extended next)

Like `TextInput` and `DayInput`: `(model *validate.TypedForm[T], field widgets.Field, get, set, …) widgets.FormField[T]`.

| Function | Value | Notes |
| --- | --- | --- |
| `AmountInput` | `*money.Money` | takes `currency func(T) string`; nil is an empty field; never through a float. Reads sums such as "12+8.50" |
| `NumberInput` | `*int` | |
| `PercentInput` | `*int`, hundredths of a percent | "4.25" is 425 |
| `RateInput` | `*money.Rate` | a yearly rate with up to four decimals of a percent: 6.875% |
| `DecimalInput` | `*int64`, the smallest steps | takes the number of decimals: with 8, "0.00012" is 12,000. For shares |
| `EntriesInput` | `[]E` | a list of small records, each with fields of its own, such as the parts of a split. Takes `one func() E` and `fields func(*validate.TypedForm[E]) []widgets.FormField[E]`, and as a last argument `EntriesOpts{Add, Status, Min, Max, Move, Place}`: `Move` gives each line buttons up and down, `Place` says where a new line goes |
| `FormulaInput` | `string` | a formula with a search for figures; takes `figures` and `check func(context.Context, T) (FormulaCheck, error)` |
| `SwitchInput` | `bool` | |
| `ChoiceInput` | `string` | takes `[]kit.Option`; radio up to four, else a list. `WordOptions(prefix, values...)` makes those whose words are in the copy |
| `ChosenInput` | `string` | `ChoiceInput` for a choice that always has a value: its list has no "Choose one" |
| `PickInput` | `string` | searchable; its options depend on the form: `func(context.Context, T) ([]kit.Option, error)`. With `Free` as a last argument, words that are not in the list may stand as they are, such as the name of a new bank. Leaving the field takes the option when only one fits; words that fit none or several stay, with a sentence, and stop saving |
| `ListInput` | `[]string` | several of the options |
| `CustomInputs` | `map[string]any` | the household's own fields, as `[]CustomField{Key, Label, Kind, Options, Required}`; returns several fields, named `custom.<key>` |

- `Fold(label, fields...)` puts fields behind a heading that opens by itself when one of them has a value or an error. `FoldOpen(label, open, fields...)` is for fields the kernel fills in: the page says whether it starts open.
- `EditorOpts.Equal func(a, b T) bool`: for drafts with slices or maps. Without it the editor compares with `reflect.DeepEqual`; it must never panic.
- A conflict offers "Use mine" and "Use theirs", as the design language says. `EditorOpts.Reload func(context.Context) (T, func(context.Context, T) (kernel.Receipt, error), error)` reads the newest draft and how to save on top of it. The editor asks only when the other person changed something that the form shows. What they changed elsewhere always stays, and "Use theirs" saves nothing.
- `EditorOpts.Says func(context.Context, T) ([]Sentence, error)` is what saving would do, in words under the fields, asked again when the draft has rested. With `SaysFirst` nobody can save before it has answered.
- `EditorOpts` also has `Links`, quiet links above the fields; `Actions`, more buttons that share the row of the form with `Remove`, `Cancel` and `Save`, standing at the other end (`data-aside`; when the container is narrower than 24 rem, `Delete` and `Cancel` share a line and `Save` fills the next); `History`, Undo and Redo for each field that was left, with Ctrl+Z, Ctrl+Shift+Z and Ctrl+Y as well; `Final`, for a change without Undo; `GiveUp` and `GiveUpLabel` instead of "Cancel". A form that is the page itself leaves `Close` out. There is no `InPage`: `widgets.Form` cannot keep its buttons at the lower edge yet.
- `Notice`'s button below the message starts under its words when the notice has an icon, not under the icon.
- `EvaluateAmount(currency)` reads sums for a `kit.CurrencyField` outside a form. `KindOptions(ctx, types)` names kinds of account in the one order.
- `Command.Queue` runs a change after the ones before it, for ticking quickly down a list. `Command.Run` ignores a press while it is busy.

```go
// QuickAdd adds a record from one line of text and says what it understood before it adds.
type QuickAddOpts struct {
	Label, Placeholder kit.Text
	Reads   func(ctx context.Context, line string) (string, error) // "" when it understood nothing beyond the words
	Add     func(ctx context.Context, id, line string, asTyped bool) (kernel.Receipt, error)
	Added   kit.Text
	Details func(line string)
}
func QuickAdd(ctx context.Context, o QuickAddOpts) h.Node

// Wording translates a copy key the kernel returned, with its arguments.
func Wording(ctx context.Context, key string, args ...any) string

// Worksheet is for trying something out: the result follows the fields and nothing is saved. Tried hears of every draft
// that has rested, for the address. With Save and Saved it offers to keep a draft or to go back to what is saved.
type WorksheetOpts[T any] struct {
	Title  kit.Text
	Start  T
	Fields func(*validate.TypedForm[T]) []widgets.FormField[T]
	Result func(context.Context, T) ([]Sentence, error)
	Notes  func(context.Context, T) []string
	Tried  func(T)
	Link   *widgets.Action
	Save            func(context.Context, T) (kernel.Receipt, error)
	Saved           rx.Getter[T]
	CanSave         rx.Getter[bool]
	SaveLabel, Done kit.Text
}
func Worksheet[T any](ctx context.Context, o WorksheetOpts[T]) h.Node

// AmountRows is a list in which every line has an amount to change. The page answers with new notes.
type AmountRow struct { ID, Title, Detail, Note string; NoteTone Tone; Currency string; Amount *money.Money }
type AmountRowsOpts struct { Label kit.Text; Field func(AmountRow) kit.Text; Rows rx.Getter[[]AmountRow]; OnChange func(id string, amount *money.Money) }
func AmountRows(ctx context.Context, o AmountRowsOpts) h.Node
```

## Buttons with a sign

`design.Button`, `design.Panel` and `design.EmptyState` are those of Widgets with a sign before the words of each button. `design.WithSigns` does it for the actions of any other widget. The words of a new action join the table in `actsigns.go`, in every language.

`design.Segmented`, `design.Tabs` and `design.Menu` do the same for choices, tabs and the commands of a menu. A row of choices has signs only when each choice has one of its own; 30, 60 and 90 days stay plain. On a phone they are left out when the words need the room. What a choice shows is in the table in `choicesigns.go`. A page never calls `kit.Segmented` or `widgets.Menu` itself.

## The search over everything

`shell/find.go` has pages, settings, what one can add, and the records by name from `internal/kernel/search`. A new page of the menu is in it by itself; give it other names in `web.find.words.<id>` and `alsoCalled`. A new kind of record needs a `search.Kind`, its page in `pagesOf` and `web.find.kind.<kind>`.

## The way to another page

A press on a link is answered before the next page is built. `design/turn.go` holds the change until the browser has painted: the mark of the menu is at the new page and the ring is there. Then the page is built and reads its records. A page does nothing for it. `design.Whereto` is the address a person is on or has just asked for. A change that tells the router more than an address, such as `WithReplace`, goes through `Runtime.AtOnce`. Back and Forward are never held.

What shows before the app is there is in `cmd/cashflux-web/index.html`, between the comments with "opening". `fw dev` shows the same.

## Another language

A language is a file `<tag>.<group>.json` in `internal/webui/language/texts` with `messages`, `plurals` and `kernel`, its tag in `brought` in `internal/kernel/settings/calendar.go`, its days and months in `design/dates.go`, and the first words of its buttons and choices in `design/actsigns.go` and `design/choicesigns.go`. The tests say what is missing.

## Asked for, and not made

- *Changing an amount inside a row* (Budgets): the budget's drawer does it. A second way to save the same thing needs its own errors, conflicts and Undo in a place with no room for them.
- *A separate list for records with a target* (Budgets, Goals): that is `Rows` with `Meter` and `Reading`.
