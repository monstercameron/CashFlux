// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/css"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// This file keeps the room of tiles and boards that are not drawn yet.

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

// whenNear keeps room until it comes near the window (or forceShow becomes true
// for print, find-in-page, or fragment links), and builds then what belongs there.
func whenNear(ctx context.Context, room rx.Getter[TileRoom], forceShow *rx.Signal[bool], build func(context.Context) h.Node) h.Node {
	near := rx.New(false)
	show := func(t *rx.Track) bool { return (forceShow != nil && forceShow.Get(t)) || near.Get(t) }
	return h.IfElse(show, build, func(ctx context.Context) h.Node {
		high := func(lines func(TileRoom) float64) rx.Getter[string] {
			return func(t *rx.Track) string { return strconv.FormatFloat(max(lines(room(t)), 1), 'f', 2, 64) + "lh" }
		}
		return h.Div(boardRoomStyle.Sheet(),
			css.BindProp("--room", high(func(r TileRoom) float64 { return r.Wide })),
			css.BindProp("--room-narrow", high(func(r TileRoom) float64 { return r.Narrow })), h.Aria("hidden", "true"), h.OnMount(func(ctx context.Context, el *h.ElRef) {
				seen := stopgap.NearWindow(ctx, el, BoardNearWindow)
				rx.WatchSync(ctx, func(t *rx.Track) {
					if seen(t) {
						near.Set(true)
					}
				})
			}))
	})
}
