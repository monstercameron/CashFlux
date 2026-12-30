// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const (
	// balancesID stands in the address for the form with the balances of the statement.
	balancesID = "balances"
	// correct before the id of a line opens its form instead of its question.
	correct = "edit:"
	// What ?send= says while a file is reviewed: the file, or the texts of its lines.
	sendsFile  = "file"
	sendsNames = "names"
)

// drawerKey says which drawer the address opens: about a line, or before something is sent.
func (r *review) drawerKey(t *rx.Track) string {
	if send := r.rc.Query(t, sendKey); send != "" {
		return keySend + send
	}
	return r.rc.Query(t, lineKey)
}

func (r *review) close() { design.CloseDrawer(r.rc, lineKey, sendKey) }

func (r *review) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key: r.drawerKey, Ready: r.data.Ready, Close: r.close,
		Title: func(key string) kit.Text {
			return kit.Fn(func(t *rx.Track) string { return drawerTitle(ctx, r.now(t), key) })
		},
		Body: func(ctx context.Context, key string, close func()) h.Node {
			fresh := documents.Line{ID: kernel.NewID()}
			opened := r.data.Follow(ctx, func(found[documents.Review]) bool { return r.drawerKey(rx.Untracked()) == key })
			now := func(t *rx.Track) documents.Review { return opened(t).value }
			same := func(a, b documents.Review) bool {
				// What goes to a service says by itself what it is.
				return strings.HasPrefix(key, keySend) && a.CanEdit == b.CanEdit || design.Same(a, b)
			}
			return design.Anew(ctx, now, same, func(ctx context.Context, now documents.Review) h.Node { return r.opens(ctx, now, key, fresh, close) })
		},
	})
}

// opens is what the drawer with a key shows.
func (r *review) opens(ctx context.Context, now documents.Review, key string, fresh documents.Line, close func()) h.Node {
	filed, isPart := "", key == restID
	if now.Receipt != nil {
		for _, line := range now.Receipt.Lines {
			if line.ID == key {
				filed, isPart = line.CategoryID, true
			}
		}
	}
	changes := isPart || slices.Contains([]string{keySend + sendsFile, keySend + sendsNames, balancesID, design.OpenNew}, key)
	switch {
	case changes && !now.CanEdit:
		return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
	case isPart:
		return r.filing(ctx, key, filed, close)
	case key == balancesID:
		return r.statement(ctx, now, close)
	case key == design.OpenNew:
		return r.form(ctx, now, fresh, close)
	case changes:
		return (&sending{imports: r.imports, id: r.id, names: key == keySend+sendsNames, close: close}).draw(ctx)
	}
	return r.line(ctx, now, key, close)
}

func drawerTitle(ctx context.Context, now documents.Review, key string) string {
	switch key {
	case keySend + sendsFile, keySend + sendsNames:
		return i18n.T(ctx, "web.documents.send")
	case balancesID:
		return i18n.T(ctx, "web.documents.check.enter")
	case design.OpenNew:
		return i18n.T(ctx, "web.documents.review.line")
	}
	for i, line := range now.Lines.Need {
		if line.ID == key {
			return i18n.T(ctx, "web.documents.ask.count", i18n.Int("number", i+1), design.Count("total", len(now.Lines.Need)))
		}
	}
	return i18n.T(ctx, "web.documents.form")
}

// line is the question about a line, or the form to change it.
func (r *review) line(ctx context.Context, now documents.Review, key string, close func()) h.Node {
	id, corrects := strings.CutPrefix(key, correct)
	for _, lines := range [][]documents.Line{now.Lines.Need, now.Lines.New, now.Lines.Here, now.Lines.Left} {
		for _, line := range lines {
			switch {
			case line.ID != id:
				continue
			case line.State == documents.StateNeed && !corrects:
				return r.ask(ctx, now, line, close)
			case line.TookBack != nil:
				return r.tookBack(ctx, now, line, close)
			case !now.CanEdit, line.State == documents.StateHere, line.State == documents.StateLeft, now.Kind != documents.Statement:
				return r.settled(ctx, now, line, close)
			}
			return r.form(ctx, now, line, close)
		}
	}
	return design.Gone(ctx, close)
}

// inFile shows the line as the file has it.
func inFile(line documents.Line) design.Section {
	title := kit.Msg("web.documents.ask.added")
	if line.Number > 0 {
		title = kit.Msg("web.documents.ask.file", i18n.Int("line", line.Number))
	}
	return design.Section{Title: title, Body: func(context.Context) h.Node { return h.P(h.T(line.Raw)) }}
}

// lineRows shows one line in a list of its own, without a way to press it.
func lineRows(now documents.Review, line documents.Line) design.Section {
	return design.Section{Title: kit.Msg("web.documents.ask.read"), Body: func(ctx context.Context) h.Node {
		row := lineRow(ctx, line, now.Today)
		row.Note = ""
		return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.documents.ask.read"), Plain: true, Rows: rx.Const([]design.Row{row})})
	}}
}
