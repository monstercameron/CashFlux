// SPDX-License-Identifier: MIT

package documents

import (
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// What of a file is in no import. A page shows it beside the lines.
const (
	// NoticeLeftSheet is a worksheet without payments, or a hidden one. Its arguments are the name and how
	// many lines it has.
	NoticeLeftSheet = "documents.notice.left.sheet"
	// NoticeLeftPages says how many pages of a PDF show pictures and no text.
	NoticeLeftPages = "documents.notice.left.pages"
	// NoticeLeftUndated says how many lines have an amount and no day, and gives the first of them.
	NoticeLeftUndated = "documents.notice.left.undated"
	// NoticeLeftAbove says how many lines with a day and an amount stand above the names of the columns,
	// and gives the first of them.
	NoticeLeftAbove = "documents.notice.left.above"
	// NoticeLeftTrades says how many purchases and sales of an investment account were not read. Its
	// arguments are how many, and the account as the file calls it.
	NoticeLeftTrades = "documents.notice.left.trades"
)

func (h head) leftOut() []kernel.Notice {
	var out []kernel.Notice
	for _, o := range h.Omitted {
		switch o.What {
		case statement.OmittedSheet:
			out = append(out, kernel.Notice{Code: NoticeLeftSheet, Args: []any{o.Name, o.Lines}})
		case statement.OmittedPages:
			out = append(out, kernel.Notice{Code: NoticeLeftPages, Args: []any{o.Lines}})
		case statement.OmittedUndated:
			out = append(out, kernel.Notice{Code: NoticeLeftUndated, Args: []any{o.Lines, o.Name}})
		case statement.OmittedAbove:
			out = append(out, kernel.Notice{Code: NoticeLeftAbove, Args: []any{o.Lines, o.Name}})
		case statement.OmittedTrades:
			out = append(out, kernel.Notice{Code: NoticeLeftTrades, Args: []any{o.Lines, o.Name}})
		}
	}
	return out
}
