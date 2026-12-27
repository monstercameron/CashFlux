// SPDX-License-Identifier: MIT

package design

import (
	"context"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// RowBody is what a row shows, for a card of a widgets.Board. The card draws the space around it.
// Rows below the row stay out: a card is one record.
func RowBody(ctx context.Context, row Row) h.Node {
	row.Rows = nil
	figure := strconv.FormatBool(row.Reading != "" || row.Total != nil)
	return h.Div(listStyle.Sheet(), layered(), h.Div(rowStyle.Sheet(), h.Data("card", "true"), h.Data("row", row.ID), h.Data("figure", figure),
		drawRow(ctx, RowsOpts{}, rx.NewEqual(row, sameRow), rx.Const(false), nil)))
}
