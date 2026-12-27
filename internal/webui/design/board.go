// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// TileSize is how much of a wide board a tile takes. On a phone every tile takes all of it.
type TileSize string

// The sizes: a quarter of a wide board, half of it, or all of it.
const (
	TileSmall TileSize = "small"
	TileHalf  TileSize = "half"
	TileFull  TileSize = "full"
)

// Placed is a tile in its place on the board.
type Placed struct {
	ID   string
	Size TileSize
	// Lines is about how many lines of text its body is high. On a board with Near that much room is
	// kept until the body is built, and on every board while the tile is Waiting.
	Lines int
}

// Tile is one view on a board: a title, one sentence that says what it means, and the evidence.
type Tile struct {
	Title kit.Text
	// Link leads to the page behind the tile, or is one command.
	Link *widgets.Action
	// Open is an address the whole tile leads to, such as "?open=<id>". The links and buttons in the
	// tile stay their own.
	Open string
	// Menu is what can be done with the tile, behind three dots at the end of its head.
	Menu []widgets.MenuEntry
	// Says returns nil when the evidence speaks for itself.
	Says rx.Getter[*Sentence]
	Body func(context.Context) h.Node
	// Waiting is true while the data of the tile is being read. Its body then keeps the room of
	// Placed.Lines, so that the tiles below it do not move when the evidence arrives.
	Waiting rx.Getter[bool]
	// Empty is shown instead of Says and Body while it is not nil. It is always compact.
	Empty rx.Getter[*widgets.EmptyOpts]
	// Failed says why the tile could not be worked out. The tiles around it do not care.
	Failed rx.Getter[error]
	Retry  func()
	// Back is what the tile has on its back, such as its settings: the same panel with the same title.
	// Turned says which side is up.
	Back   func(context.Context) h.Node
	Turned rx.Getter[bool]
	// Grows is the key under which the tile grows into something else and back, see Grown.
	Grows string
}

// BoardOpts parameterises Board.
type BoardOpts struct {
	// Label names the board for screen readers when it has no Title.
	Label kit.Text
	// Title stands above the board when a page has several, with the Count behind it unless that is nil
	// or 0. The titles of the tiles are then one level below it.
	Title kit.Text
	Count rx.Getter[int]
	// Near builds the body of a tile when it comes near the window. From then on it stays.
	Near bool
	// Short cuts the body of a tile off on a phone, below a whole row. What is cut off cannot be seen
	// there, so it must not hold anything to press, and the tile should lead to all of it.
	Short bool
	Tiles rx.Getter[[]Placed]
	// Tile describes a tile. It is asked once for each id, so a tile keeps its state when it
	// moves or changes its size.
	Tile func(ctx context.Context, id string) Tile
	// OnAdd starts adding tiles to an empty board. Nil offers nothing.
	OnAdd func()
}

// Board shows tiles in their order, which is also the order on a phone, in the markup and for the
// Tab key. The last tile of a line fills it, and a tile stands right under the one above it, however
// tall its neighbours are. What is still free below a tile then belongs to it, so that a board has no
// holes.
func Board(ctx context.Context, o BoardOpts) h.Node {
	if o.Title.Zero() {
		return boardTiles(ctx, o, o.Label.Attr(ctx, "aria-label"))
	}
	id := a11y.UseID(ctx, "board")
	title := []h.Item{groupTitle.Sheet(), h.ID(id), o.Title.Node(ctx)}
	if o.Count != nil {
		title = append(title, h.If(func(t *rx.Track) bool { return o.Count(t) != 0 }, func(context.Context) h.Node {
			return h.Fragment(h.T(" "), h.Span(groupCountStyle.Sheet(), h.Text(func(t *rx.Track) string { return strconv.Itoa(o.Count(t)) })))
		}))
	}
	return h.Div(titledBoard.Sheet(), h.H2(title...), boardTiles(ctx, o, h.Aria("labelledby", id)))
}

// titleLevel is the level of the titles of the tiles.
func (o BoardOpts) titleLevel() int {
	if o.Title.Zero() {
		return 2
	}
	return 3
}

func boardTiles(ctx context.Context, o BoardOpts, name h.Item) h.Node {
	var forceShow *rx.Signal[bool]
	listeners := h.Group()
	if o.Near {
		forceShow = rx.New(hasURLHash())
		expand := func() { forceShow.Set(true) }
		listeners = h.Group(
			h.OnWindow("beforeprint", func(h.Event) { expand() }),
			h.OnWindow("hashchange", func(h.Event) { expand() }),
			h.OnWindow("keydown", func(e h.Event) {
				if (e.CtrlKey() || e.MetaKey()) && !e.AltKey() && (e.Key() == "f" || e.Key() == "F") {
					expand()
				}
			}),
		)
	}
	return h.IfElse(func(t *rx.Track) bool { return len(o.Tiles(t)) == 0 },
		func(ctx context.Context) h.Node { return emptyBoard(ctx, o) },
		func(ctx context.Context) h.Node {
			heights := rx.NewEqual(map[string]int{}, maps.Equal[map[string]int])
			batch := newHeightBatch(ctx, heights)
			free := func(columns int) rx.Getter[[]int] {
				return rx.NewMemoEqual(ctx, slices.Equal[[]int], func(t *rx.Track) []int { return fillBelow(o.Tiles(t), heights.Get(t), columns) }).Get
			}
			free2, free4 := free(2), free(4)
			return h.Div(boardStyle.Sheet(), layered(), listeners, h.Ul(boardGrid.Sheet(), name, keepTileFocus(ctx, o.Tiles),
				h.ForSlice(o.Tiles, func(p Placed) string { return p.ID }, func(a, b Placed) bool { return a == b },
					func(ctx context.Context, item rx.Read[Placed], index rx.Read[int]) h.Node {
						columns := func(of int) rx.Getter[string] {
							return func(t *rx.Track) string { return at(columnsOf(o.Tiles(t), of), index.Get(t)) }
						}
						filler := func(free rx.Getter[[]int]) rx.Getter[string] {
							return func(t *rx.Track) string { return strconv.Itoa(at(free(t), index.Get(t))) + "px" }
						}
						height, measured := tileHeight(func(rows int) {
							batch.set(item.Peek().ID, rows)
						})
						return h.Li(boardItem.Sheet(), layered(), h.Data("tile", item.Peek().ID),
							css.BindProp("--of-2", columns(2)), css.BindProp("--of-4", columns(4)), css.BindProp("--height", height),
							css.BindProp("--free-2", filler(free2)), css.BindProp("--free-4", filler(free4)),
							h.Div(tileSpace.Sheet(), measured, safely(func(ctx context.Context) h.Node {
								return bothSides(ctx, o, o.Tile(ctx, item.Peek().ID), item, forceShow)
							})))
					})))
		})
}

// heightBatch coalesces burst ResizeObserver measurements from all tiles on a board into one
// heights update so fillBelow's O(N^2) packing runs once per batch instead of once per tile.
type heightBatch struct {
	ctx     context.Context
	heights *rx.Signal[map[string]int]
	mu      sync.Mutex
	pending map[string]int
	timer   *time.Timer
}

func newHeightBatch(ctx context.Context, heights *rx.Signal[map[string]int]) *heightBatch {
	b := &heightBatch{ctx: ctx, heights: heights}
	if ctx != nil {
		context.AfterFunc(ctx, b.stop)
	}
	return b
}

func (b *heightBatch) set(id string, rows int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pending == nil && b.heights.Peek()[id] == rows {
		return
	}
	if b.pending == nil {
		b.pending = make(map[string]int)
	}
	if cur, ok := b.pending[id]; ok && cur == rows {
		return
	}
	b.pending[id] = rows
	if b.timer == nil && (b.ctx == nil || b.ctx.Err() == nil) {
		b.timer = time.AfterFunc(8*time.Millisecond, b.flush)
	}
}

func (b *heightBatch) flush() {
	b.mu.Lock()
	pending := b.pending
	b.pending = nil
	b.timer = nil
	b.mu.Unlock()
	if len(pending) == 0 || (b.ctx != nil && b.ctx.Err() != nil) {
		return
	}
	cur := b.heights.Peek()
	var next map[string]int
	for id, rows := range pending {
		if cur[id] == rows {
			continue
		}
		if next == nil {
			next = maps.Clone(cur)
		}
		next[id] = rows
	}
	if next != nil {
		b.heights.Set(next)
	}
}

func (b *heightBatch) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	b.pending = nil
}

func emptyBoard(ctx context.Context, o BoardOpts) h.Node {
	empty := widgets.EmptyOpts{Title: kit.Msg("web.board.empty"), HeadingLevel: o.titleLevel()}
	if o.OnAdd != nil {
		empty.Actions = []widgets.Action{{ID: "add", Label: kit.Msg("web.board.fill"), OnClick: o.OnAdd}}
	}
	return EmptyState(ctx, empty)
}

// tileHeight measures a tile in rows of a pixel. The board then knows where the next one can start.
// Until the browser has measured it, and without a browser, it is one row that grows.
func tileHeight(measured func(rows int)) (rx.Getter[string], h.Item) {
	rows := rx.New("1")
	return rows.Get, h.OnMount(func(ctx context.Context, el *h.ElRef) {
		size := observers.ElementSize(ctx, el)
		rx.WatchSync(ctx, func(t *rx.Track) {
			height := size(t).Height
			whole := int(height)
			if float64(whole) < height {
				whole++ // or the next tile would cover the last bit
			}
			if whole > 0 {
				rows.Set(strconv.Itoa(whole))
				measured(whole)
			}
		})
	})
}

// columnsOf says which of the columns each tile takes, in the words of CSS: "3 / span 2".
func columnsOf(tiles []Placed, columns int) []string {
	out := make([]string, len(tiles))
	for i, at := range ranges(tiles, columns) {
		out[i] = fmt.Sprintf("%d / span %d", at.start, at.span)
	}
	return out
}

// columnRange is the first column of a tile, counted from 1, and how many it takes.
type columnRange struct{ start, span int }

func (p columnRange) meets(other columnRange) bool {
	return p.start < other.start+other.span && other.start < p.start+p.span
}

func ranges(tiles []Placed, columns int) []columnRange {
	out, start := make([]columnRange, len(tiles)), 1
	for i, span := range spans(tiles, columns) {
		out[i] = columnRange{start, span}
		if start += span; start > columns {
			start = 1
		}
	}
	return out
}

// mostlyFull is how much a tile may take of what is free below it: half of its height. That closes the
// step between neighbours. More would make a short tile a tall one that is mostly empty, and the room
// below it stays open instead.
const mostlyFull = 2

// fillBelow says how many rows each tile takes of what is free between it and the next one below it, or
// the end of the board. It puts the tiles where the browser does, each as high up as it fits. While a
// height is missing no tile takes any.
func fillBelow(tiles []Placed, heights map[string]int, columns int) []int {
	type area struct {
		columnRange
		top, bottom int
	}
	fill, laid, end := make([]int, len(tiles)), make([]area, 0, len(tiles)), 0
	for i, where := range ranges(tiles, columns) {
		height, known := heights[tiles[i].ID]
		if !known {
			return fill
		}
		a := area{columnRange: where, bottom: height}
		for moved := true; moved; {
			moved = false
			for _, other := range laid {
				if a.meets(other.columnRange) && a.top < other.bottom && other.top < a.bottom {
					a.top, a.bottom, moved = other.bottom, other.bottom+height, true
				}
			}
		}
		laid, end = append(laid, a), max(end, a.bottom)
	}
	for i, a := range laid {
		next := end
		for _, other := range laid {
			if a.meets(other.columnRange) && other.top >= a.bottom {
				next = min(next, other.top)
			}
		}
		if free := next - a.bottom; free*mostlyFull <= a.bottom-a.top {
			fill[i] = free
		}
	}
	return fill
}

// spans says how many of the columns each tile takes.
func spans(tiles []Placed, columns int) []int {
	out, free := make([]int, len(tiles)), columns
	for i, tile := range tiles {
		out[i] = map[TileSize]int{TileSmall: max(columns/4, 1), TileHalf: columns / 2}[tile.Size]
		if out[i] == 0 {
			out[i] = columns
		}
		if out[i] > free {
			out[i-1] += free
			free = columns
		}
		if free -= out[i]; free == 0 {
			free = columns
		}
	}
	if free < columns {
		out[len(out)-1] += free
	}
	return out
}

// safely draws a tile so that a fault in it stays in it.
func safely(draw func(context.Context) h.Node) h.Node {
	return h.ErrorBoundary(func(_ error, reset func()) h.Node {
		return withContext(func(ctx context.Context) h.Node { return tileFrame(ctx, "", "", tileFailed(ctx, nil, reset)) })
	}, draw)
}

// withContext draws where a callback has no context of its own.
func withContext(draw func(context.Context) h.Node) h.Node { return h.If(rx.Const(true), draw) }

type tileState int

const (
	tileReady tileState = iota
	tileEmpty
	tileBroken
)

// bothSides draws a tile, and what is on its back when it has been turned over.
func bothSides(ctx context.Context, board BoardOpts, o Tile, place rx.Read[Placed], forceShow *rx.Signal[bool]) h.Node {
	front := func(ctx context.Context) h.Node { return tile(ctx, board, o, place, forceShow) }
	if o.Back == nil || o.Turned == nil {
		return front(ctx)
	}
	return Turning(ctx, o.Turned, front, func(ctx context.Context) h.Node {
		id := a11y.UseID(ctx, "tile")
		return tileFrame(ctx, id, o.Grows, h.Div(tileHead.Sheet(), board.tileTitle(tileTitle.Sheet(), h.ID(id), o.Title.Node(ctx))), o.Back(ctx))
	})
}

func (o BoardOpts) tileTitle(parts ...h.Item) h.Node {
	if o.titleLevel() == 3 {
		return h.H3(parts...)
	}
	return h.H2(parts...)
}

func tile(ctx context.Context, board BoardOpts, o Tile, place rx.Read[Placed], forceShow *rx.Signal[bool]) h.Node {
	id := a11y.UseID(ctx, "tile")
	state := func(t *rx.Track) tileState {
		switch {
		case o.Failed != nil && o.Failed(t) != nil:
			return tileBroken
		case o.Empty != nil && o.Empty(t) != nil:
			return tileEmpty
		}
		return tileReady
	}
	title := o.Title.Node(ctx)
	if o.Open != "" {
		title = link(ctx, rx.Const(o.Open), tileCover.Sheet(), title)
	}
	head := []h.Item{tileHead.Sheet(), board.tileTitle(tileTitle.Sheet(), h.ID(id), title)}
	if o.Link != nil {
		head = append(head, h.Div(tileLink.Sheet(), textLink(ctx, func(*rx.Track) widgets.Action { return *o.Link })))
	}
	parts := []h.Item{h.BindAttr("data-size", func(t *rx.Track) string { return string(place.Get(t).Size) }), h.Data("opens", strconv.FormatBool(o.Open != "")),
		h.Data("menu", strconv.FormatBool(len(o.Menu) > 0)), h.Div(head...)}
	if o.Open != "" {
		parts = append(parts, opensTile(ctx, o.Open))
	}
	if len(o.Menu) > 0 {
		more := kit.Fn(func(t *rx.Track) string {
			i18n.Locale(ctx)(t)
			return i18n.T(ctx, "web.row.more", i18n.Str("name", o.Title.Getter(ctx)(t)))
		})
		parts = append(parts, h.Div(tileMenu.Sheet(), dots(ctx, widgets.MenuOpts{Common: kit.Common{AriaLabel: more}, Items: o.Menu})))
	}
	language := i18n.Locale(ctx)
	return tileFrame(ctx, id, o.Grows, append(parts, h.Key(state, func(ctx context.Context, now tileState) h.Node {
		switch now {
		case tileBroken:
			return tileFailed(ctx, o.Failed(rx.Untracked()), o.Retry)
		case tileEmpty:
			return h.Key(func(t *rx.Track) string { return language(t) + emptyShape(ctx, o.Empty(t)) }, func(ctx context.Context, _ string) h.Node {
				return emptyTile(ctx, newest(o.Empty(rx.Untracked())))
			})
		}
		return tileContent(ctx, board, o, place.Peek().Lines, forceShow)
	}))...)
}

// opensTile follows href when a press on the tile meets nothing that does something itself. A figure in
// the tile can still be pointed at.
func opensTile(ctx context.Context, href string) h.Item {
	const own = `a, button, input, select, textarea, label, summary, [tabindex], [role="menu"], `
	rc := router.From(ctx)
	return h.Delegate("click", own+"[data-opens]", func(e h.Event) {
		if pressed := e.MatchedEl(); pressed != nil && pressed.Data("opens") != "" && plainPress(e) {
			goTo(rc, href)
		}
	})
}

// tileFrame is the panel of a tile. Its heading is drawn here, because the sentence of a small tile
// stands beside it.
func tileFrame(ctx context.Context, titleID, grows string, parts ...h.Item) h.Node {
	attrs := []h.Item{tilePanel.Sheet(), Grown(ctx, grows)}
	if titleID != "" {
		attrs = append(attrs, h.Aria("labelledby", titleID))
	}
	return Panel(ctx, widgets.PanelOpts{Common: kit.Common{Attrs: attrs}, Body: func(context.Context) h.Node {
		return h.Div(append(parts, tileStyle.Sheet())...)
	}})
}

func tileContent(ctx context.Context, board BoardOpts, o Tile, lines int, forceShow *rx.Signal[bool]) h.Node {
	var parts []h.Item
	if o.Says != nil {
		language := i18n.Locale(ctx)
		parts = append(parts, h.Key(func(t *rx.Track) string { return language(t) + fmt.Sprint(newest(o.Says(t))) }, func(ctx context.Context, _ string) h.Node {
			if says := o.Says(rx.Untracked()); says != nil {
				return h.P(tileSays.Sheet(), says.Nodes(ctx))
			}
			return h.Fragment()
		}))
	}
	if o.Body != nil {
		body := o.Body
		if board.Near {
			body = func(ctx context.Context) h.Node { return whenNear(ctx, lines, forceShow, o.Body) }
		}
		parts = append(parts, h.Div(tileBody.Sheet(), h.Data("short", strconv.FormatBool(board.Short)), waitingRoom(o.Waiting, lines), body(ctx)))
	}
	return h.Fragment(parts...)
}

var waitingRoomStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(css.Decls("min-block-size: var(--waiting-room, 0px)"))
}}

// waitingRoom keeps the room of some lines while the data of a tile is being read.
func waitingRoom(waiting rx.Getter[bool], lines int) h.Item {
	if waiting == nil || lines <= 0 {
		return h.Group()
	}
	return h.Group(waitingRoomStyle.Sheet(), css.BindProp("--waiting-room", func(t *rx.Track) string {
		if waiting(t) {
			return strconv.Itoa(lines) + "lh"
		}
		return "0px"
	}))
}

// BoardNearWindow keeps compact tile skeletons from flipping near all at once far below the fold.
const BoardNearWindow = "120px 0px"

// SecondaryBoardNearWindow keeps a second board sitting just below the viewport from mounting as
// part of page opening; it mounts once it enters the viewport.
const SecondaryBoardNearWindow = "0px 0px"

var boardRoomStyle = ds.Lazy{Build: func() css.Sheet {
	return css.Style(
		css.Decls("height: var(--room-narrow, var(--room)); pointer-events: none"),
		css.Media(atSplit, css.Decls("height: var(--room)")),
	)
}}

// BoardRoom reserves approximate vertical space for a deferred secondary board until it enters
// the viewport, using wideLines at split widths and narrowLines on single-column phones. It sets
// aria-hidden="true" and no aria-busy so Back scroll restoration never waits on off-screen boards.
func BoardRoom(wideLines, narrowLines int) h.Node {
	wide := strconv.Itoa(max(wideLines, 1)) + "lh"
	narrow := strconv.Itoa(max(narrowLines, 1)) + "lh"
	return h.Div(boardRoomStyle.Sheet(), h.Data("board-room", ""),
		css.BindProp("--room", rx.Const(wide)),
		css.BindProp("--room-narrow", rx.Const(narrow)),
		h.Aria("hidden", "true"))
}

// whenNear keeps the room of some lines until it comes near the window (or forceShow becomes true
// for print, find-in-page, or fragment links), and builds then what belongs there.
func whenNear(ctx context.Context, lines int, forceShow *rx.Signal[bool], build func(context.Context) h.Node) h.Node {
	near := rx.New(false)
	show := func(t *rx.Track) bool { return (forceShow != nil && forceShow.Get(t)) || near.Get(t) }
	return h.IfElse(show, build, func(ctx context.Context) h.Node {
		room := strconv.Itoa(max(lines, 1)) + "lh"
		return h.Div(tileRoom.Sheet(), css.BindProp("--room", rx.Const(room)), h.Aria("hidden", "true"), h.OnMount(func(ctx context.Context, el *h.ElRef) {
			seen := stopgap.NearWindow(ctx, el, BoardNearWindow)
			rx.WatchSync(ctx, func(t *rx.Track) {
				if seen(t) {
					near.Set(true)
				}
			})
		}))
	})
}

// emptyShape changes when an empty view has to be drawn again.
func emptyShape(ctx context.Context, o *widgets.EmptyOpts) string {
	if o == nil {
		return ""
	}
	shape := o.Title.Resolve(ctx) + o.Text.Resolve(ctx)
	for _, a := range o.Actions {
		shape += actionShape(a)
	}
	return shape
}

// emptyTile is drawn here, because widgets.EmptyState centres its text and gives it a title larger
// than the one of the tile.
func emptyTile(ctx context.Context, o widgets.EmptyOpts) h.Node {
	parts := []h.Item{tileBody.Sheet(), h.P(tileText.Sheet(), o.Title.Node(ctx))}
	if !o.Text.Zero() {
		parts = append(parts, h.P(tileText.Sheet(), factStyle.Sheet(), o.Text.Node(ctx)))
	}
	if len(o.Actions) > 0 {
		buttons := []h.Item{tileButtons.Sheet()}
		for _, a := range o.Actions {
			a.Variant = kit.Outline
			buttons = append(buttons, actionButton(ctx, a, rx.Const(a)))
		}
		parts = append(parts, h.Div(buttons...))
	}
	return h.Div(parts...)
}

func tileFailed(ctx context.Context, err error, retry func()) h.Node {
	parts := []h.Item{tileBody.Sheet(), h.Role("status"), h.P(tileText.Sheet(), kit.Msg("web.board.failed").Node(ctx))}
	if err != nil {
		parts = append(parts, h.P(tileText.Sheet(), factStyle.Sheet(), h.T(Use(ctx).Problem(err))))
	}
	if retry != nil {
		parts = append(parts, h.Div(tileButtons.Sheet(), Button(ctx, kit.ButtonOpts{
			Common: kit.Common{Size: kit.SizeSm}, Label: kit.Msg("web.load.retry"), Variant: kit.Outline, OnClick: retry})))
	}
	return h.Div(parts...)
}

// keepTileFocus keeps the focus inside a tile while the board puts the tiles in another order.
func keepTileFocus(ctx context.Context, tiles rx.Getter[[]Placed]) h.Item {
	const controls = "a, button, input, select, textarea, [tabindex]"
	var held guarded[*h.ElRef]
	var shown guarded[[]Placed]
	rx.WatchSync(ctx, func(t *rx.Track) {
		now := tiles(t)
		sameOrder := slices.EqualFunc(shown.swap(now), now, func(a, b Placed) bool { return a.ID == b.ID })
		if el := held.get(); el != nil && !sameOrder {
			rx.AfterCommit(ctx, func() {
				if el.IsConnected() {
					el.Focus()
				}
			})
		}
	})
	return h.Group(
		h.Delegate("focusin", controls, func(e h.Event) { held.set(e.MatchedEl()) }),
		h.Delegate("focusout", controls, func(h.Event) { held.set(nil) }))
}
