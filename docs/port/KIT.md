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
	Actions []widgets.Action    // two at most
	Menu    []widgets.MenuEntry // the rest, behind one button
	OnMenu  func(id string)
}
type Fact struct { Text string; Tone Tone }
type Tick struct { Done bool; Label string; Set func(done bool) }
// Meter is a bar under the row. Marker, from 1 to 100, is where it should be by now; 0 draws none.
type Meter struct { Percent, Marker int; MarkerText string; Tone Tone }

type Group struct {
	ID, Title, Note string
	Count  int           // shown after the title when it is not 0
	Total  *kernel.Total
	Rows   []Row
	Folded bool
	Action *widgets.Action // for all rows of the group
	More   *widgets.Action // "Show 20 more"
}
type RowsOpts struct {
	Label, Title kit.Text
	Rows      rx.Getter[[]Row]
	Groups    rx.Getter[[]Group] // instead of Rows
	OnFold    func(groupID string, folded bool) // nil: groups do not fold
	Plain     bool       // no panel around it: inside a tile or a drawer
	Selection *Selection // nil: rows cannot be selected
	Total     rx.Getter[*kernel.Total] // the sum of the list, beside its title
}
func Rows(ctx context.Context, o RowsOpts) h.Node
func RowBody(ctx context.Context, row Row) h.Node // the row's contents for a card on a board
```

- A register can be walked with the arrow keys from title to title. When a row goes away, the focus moves to the same control of the next row, else the one before, else the group's heading.
- Redrawing follows the rule of today's `Rows`: new texts change in place, and only parts that come or go redraw a row.

**Selecting several.** `Select` starts it, the whole row then toggles, and a bar at the bottom says what can be done. "All" means every record that matches, shown or not. A command that succeeds ends it, one that fails keeps it, Escape leaves it.

```go
func NewSelection(ctx context.Context, all rx.Getter[[]string]) *Selection
func (s *Selection) IDs(t *rx.Track) []string
func (s *Selection) Signal() *rx.Signal[[]string] // for a wide DataTable, which then uses the same bar
func (s *Selection) Button(ctx context.Context) h.Node
func SelectionBar(ctx context.Context, s *Selection, actions []BulkAction) h.Node
type BulkAction struct { ID string; Label kit.Text; Run func(ids []string) error; Choices []BulkChoice }
type BulkChoice struct { ID string; Label kit.Text; Heading bool; Run func(ids []string) error }
```

## Boards (next)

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
}
func Arranger(ctx context.Context, o ArrangerOpts) h.Node
```

## The page (there, extended next)

- `Opening.Links []widgets.Action`: quiet links under the answer.
- `PageOpts.MoreFn rx.Getter[[]widgets.MenuEntry]`: instead of `More` when the menu depends on data.
- `widgets.Action.Href` works for the main action.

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
type Filter struct { ID string; Label kit.Text; Options rx.Getter[[]kit.Option] } // the first option is the default
type FiltersOpts struct { Search kit.Text; KeepSearch bool; Filters []Filter; Matches rx.Getter[string]; Views *ViewsOpts }
type ViewsOpts struct { Names rx.Getter[[]string]; Active rx.Getter[string]; Choose, Save, Forget func(name string) }
func Filters(ctx context.Context, rc *router.Context, o FiltersOpts) h.Node

// Trend is an amount over time, with the expected part drawn lighter. For Accounts, Net worth, Debt and Goals.
type DayAmount struct { Day time.Time; Amount money.Money }
// The scale follows the data, with a line at zero when the amounts cross it. Other is a second line, told
// apart by a dash and not only by its colour; Name and OtherName name the two. "Show data" opens a table
// with the same numbers.
type TrendOpts struct { Title, Name, OtherName kit.Text; Past, Expected, Other rx.Getter[[]DayAmount] }
func Trend(ctx context.Context, o TrendOpts) h.Node

// Record is a record to read, inside a Drawer: its answer, what needs attention, its buttons, then sections.
type Section struct { Title kit.Text; When rx.Getter[bool]; Body func(context.Context) h.Node } // When nil: always there
type RecordOpts struct {
	Answer    rx.Getter[[]Sentence]
	Attention rx.Getter[[]Attention]
	Main      *widgets.Action
	Actions   []widgets.Action
	More      []widgets.MenuEntry
	OnMore    func(id string)
	Sections  []Section
	Close     func()
}
func Record(ctx context.Context, o RecordOpts) h.Node
```

**Figures in sentences.** `AmountText` writes "$182,400.37", for amounts a person compares with a bill. `Whole(m money.Money) string` leaves out the cents, for totals: "$182,400". `PlotValue(m money.Money) float64` is for charts and bars only, never for a text or a sum. The answer of a page is announced when it changes after the first load.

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
| `SwitchInput` | `bool` | |
| `ChoiceInput` | `string` | takes `[]kit.Option`; radio up to four, else a list |
| `PickInput` | `string` | searchable; its options depend on the form: `func(context.Context, T) ([]kit.Option, error)`. With `Free` as a last argument, words that are not in the list may stand as they are, such as the name of a new bank |
| `ListInput` | `[]string` | several of the options |
| `CustomInputs` | `map[string]any` | the household's own fields, as `[]CustomField{Key, Label, Kind, Options, Required}`; returns several fields, named `custom.<key>` |

- `Fold(label, fields...)` puts fields behind a heading that opens by itself when one of them has a value or an error.
- `EditorOpts.Equal func(a, b T) bool`: for drafts with slices or maps. Without it the editor compares with `reflect.DeepEqual`; it must never panic.
- A conflict offers "Use mine" and "Use theirs", as the design language says. `EditorOpts.Reload func(context.Context) (T, func(context.Context, T) (kernel.Receipt, error), error)` reads the newest draft and how to save on top of it.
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
```

## Asked for, and not made

- *Changing an amount inside a row* (Budgets): the budget's drawer does it. A second way to save the same thing needs its own errors, conflicts and Undo in a place with no room for them.
- *A separate list for records with a target* (Budgets, Goals): that is `Rows` with `Meter` and `Reading`.
