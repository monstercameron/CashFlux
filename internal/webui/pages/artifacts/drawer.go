// SPDX-License-Identifier: MIT

package artifacts

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// opened is the file the drawer is about. A file that cannot be read has an err instead.
type opened struct {
	id   string
	file artifacts.File
	err  error
}

// drawerWords are the words that open a drawer, topmost first: closing a form that was opened from
// a file leads back to it.
var drawerWords = []string{removeKey, attachKey, editKey, restoreKey, design.OpenKey}

// asked returns the word of the topmost drawer and what stands behind it.
func (f *files) asked(t *rx.Track) (word, value string) {
	for _, word := range drawerWords {
		if value := f.rc.Query(t, word); value != "" {
			return word, value
		}
	}
	return "", ""
}

// drawerKey tells the drawers apart. A file and a new one are named as everywhere, and the forms by
// their word in front of the file.
func (f *files) drawerKey(t *rx.Track) string {
	word, value := f.asked(t)
	if word == design.OpenKey || word == "" {
		return value
	}
	return word + " " + value
}

func (f *files) fileID(t *rx.Track) string {
	if _, value := f.asked(t); value != design.OpenNew && value != openLeftovers {
		return value
	}
	return ""
}

func (f *files) readFile(ctx context.Context, fileID string) (opened, error) {
	if fileID == "" {
		return opened{}, nil
	}
	file, err := f.area.File(ctx, fileID)
	return opened{id: fileID, file: file, err: err}, nil
}

// ready reports that the drawer has everything it draws.
func (f *files) ready(t *rx.Track) bool {
	at, loaded := f.open.Get(t)
	return f.page.Ready(t) && loaded && at.id == f.fileID(t)
}

func (f *files) close() {
	word, _ := f.asked(rx.Untracked())
	f.goTo(word, "")()
}

// leave closes everything that is about a file which is gone.
func (f *files) leave() {
	at := f.rc.Location(rx.Untracked())
	query, _ := url.ParseQuery(at.RawQuery)
	for _, word := range drawerWords {
		query.Del(word)
	}
	f.rc.Navigate(strings.TrimSuffix(at.Path+"?"+query.Encode(), "?"), router.WithScroll(false))
}

func (f *files) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key: f.drawerKey, Ready: f.ready, Close: f.close,
		Title: func(key string) kit.Text { return f.title(ctx, key) },
		Body: func(ctx context.Context, key string, close func()) h.Node {
			switch key {
			case design.OpenNew:
				if !f.page.Peek().CanEdit {
					return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
				}
				return f.addForm(ctx, close)
			case openLeftovers:
				if !f.page.Peek().CanEdit {
					return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
				}
				return f.leftovers(ctx)
			}
			word, _, isForm := strings.Cut(key, " ")
			lost := func(t *rx.Track) error { at, _ := f.open.Get(t); return at.err }
			return h.Key(func(t *rx.Track) bool { return lost(t) != nil }, func(ctx context.Context, failed bool) h.Node {
				switch {
				case failed:
					return f.unreadable(ctx, lost(rx.Untracked()), close)
				case isForm && !f.page.Peek().CanEdit: // an address somebody shared
					return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
				case word == attachKey:
					return f.attachForm(ctx, close)
				case word == editKey:
					return f.renameForm(ctx, close)
				case word == removeKey:
					return f.removeForm(ctx, close)
				case word == restoreKey:
					return f.restoreForm(ctx, close)
				}
				return f.record(ctx, close)
			})
		},
	})
}

func (f *files) title(ctx context.Context, key string) kit.Text {
	switch key {
	case design.OpenNew:
		return kit.Msg("web.artifacts.add")
	case openLeftovers:
		return kit.Msg("web.artifacts.leftover")
	}
	word, _, isForm := strings.Cut(key, " ")
	return kit.Fn(func(t *rx.Track) string {
		at, _ := f.open.Get(t)
		name := nameOf(ctx, at.file.Name)
		if isForm {
			return i18n.T(ctx, "web.artifacts."+word+".title", i18n.Str("file", name))
		}
		return name
	})
}

func (f *files) unreadable(ctx context.Context, err error, close func()) h.Node {
	if errors.Is(err, kernel.ErrNotFound) {
		return design.Gone(ctx, close)
	}
	return design.Notice(ctx, widgets.AlertOpts{
		Tone: widgets.ToneDanger, Live: true, Title: kit.Msg("web.load.failed"), Text: kit.Lit(design.Use(ctx).Problem(err)),
		Actions: []widgets.Action{{ID: "retry", Label: kit.Msg("web.load.retry"), Variant: kit.Secondary, OnClick: f.open.Reload}},
	})
}
