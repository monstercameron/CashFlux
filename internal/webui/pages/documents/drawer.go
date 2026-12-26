// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"errors"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// A drawer that is not about ?open= has the word before the id in its key.
const (
	keyFile     = fileKey + ":"
	keySend     = sendKey + ":"
	keyTakeBack = takeBackKey + ":"
)

// drawerKey says which drawer the address opens. The one from Filters has its own key in ?open=,
// which design.Drawer leaves alone.
func (l *list) drawerKey(t *rx.Track) string {
	for word, prefix := range map[string]string{fileKey: keyFile, sendKey: keySend, takeBackKey: keyTakeBack} {
		if id := l.rc.Query(t, word); id != "" {
			return prefix + id
		}
	}
	return l.rc.Query(t, design.OpenKey)
}

func (l *list) isSmart(t *rx.Track) bool { return l.rc.Query(t, smartKey) == smartValue }

func (l *list) close() {
	words := []string{design.OpenKey, "", smartKey, "", fileKey, "", sendKey, "", takeBackKey, "", paymentKey, ""}
	if l.rc.PeekQuery(design.OpenKey) == design.OpenNew {
		words = append(words, accountKey, "")
	}
	l.open(words...)
}

func (l *list) drawer(ctx context.Context) h.Node {
	return design.Drawer(ctx, design.DrawerOpts{
		Key: l.drawerKey, Ready: l.data.Ready, Close: l.close, Title: l.drawerTitle,
		Body: func(ctx context.Context, key string, close func()) h.Node {
			switch {
			case key == design.OpenNew:
				return l.adding(ctx, "")
			case strings.HasPrefix(key, keyFile):
				return l.adding(ctx, strings.TrimPrefix(key, keyFile))
			case strings.HasPrefix(key, keySend):
				if !l.data.Peek().CanEdit {
					return design.EmptyState(ctx, widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Title: design.WhyViewOnly(ctx)})
				}
				return (&sending{imports: l.imports, id: strings.TrimPrefix(key, keySend), close: close}).draw(ctx)
			case strings.HasPrefix(key, keyTakeBack):
				return l.asking(ctx, strings.TrimPrefix(key, keyTakeBack), close)
			}
			return l.details(ctx, key, close)
		},
	})
}

func (l *list) drawerTitle(key string) kit.Text {
	switch {
	case key == design.OpenNew, strings.HasPrefix(key, keyFile):
		return kit.Fn(func(t *rx.Track) string {
			if l.isSmart(t) {
				return i18n.T(l.ctx, "web.documents.smart.title")
			}
			return i18n.T(l.ctx, "web.documents.new")
		})
	case strings.HasPrefix(key, keySend):
		return kit.Msg("web.documents.send")
	case strings.HasPrefix(key, keyTakeBack):
		return kit.Msg("web.documents.back.title")
	}
	return kit.Fn(func(t *rx.Track) string {
		page, _ := l.data.Get(t)
		for _, row := range page.Done {
			if row.ID == key && row.File != "" {
				return row.File
			}
		}
		return kit.Msg("web.documents.one").Resolve(l.ctx)
	})
}

// found is something that was looked up by its id, which may be gone.
type found[T any] struct {
	value T
	gone  bool
}

// look makes a query say that a record is gone instead of failing.
func look[T any](query func(context.Context, string) (T, error)) func(context.Context, string) (found[T], error) {
	return func(ctx context.Context, id string) (found[T], error) {
		value, err := query(ctx, id)
		if errors.Is(err, kernel.ErrNotFound) {
			return found[T]{gone: true}, nil
		}
		return found[T]{value: value}, err
	}
}
