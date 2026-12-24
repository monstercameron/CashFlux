// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"strings"
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// sharedKey marks /documents?shared=1 after the service worker saves shared files on the device.
const sharedKey = "shared"

// SharedFile is one file kept on the device by the web share target handler.
type SharedFile struct {
	Name string
	MIME string
	Data []byte
}

// SharedRefusal records a shared file that the share target handler refused.
type SharedRefusal struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// SharedBatch is what waits on the device after a share action. Clear removes it after handling.
type SharedBatch struct {
	Files   []SharedFile
	Refused []SharedRefusal
	Clear   func(context.Context) error
}

// ReadShared loads any pending shared files saved on the device.
type ReadShared func(context.Context) (SharedBatch, error)

// WithShared returns Page wired to read files shared to the app via the web share target.
func WithShared(read ReadShared) func(documents.API) router.PageFunc {
	return func(area documents.API) router.PageFunc {
		return func(ctx context.Context, rc *router.Context) h.Node {
			return h.Key(rx.At(rc.Query, reviewKey), func(ctx context.Context, id string) h.Node {
				p := &imports{area: area, rc: rc, do: design.NewCommand(ctx), shared: read}
				if id != "" {
					return (&review{imports: p, id: id}).draw(ctx)
				}
				return (&list{imports: p}).draw(ctx)
			})
		}
	}
}

// watchShared consumes /documents?shared=1 once the page data has loaded. Nothing is read while
// locked (gate.Frame prevents mounting), nothing is auto-sent to AI, and nothing is booked.
func (l *list) watchShared(ctx context.Context) {
	if l.shared == nil {
		return
	}
	var started atomic.Bool
	rx.WatchSync(ctx, func(t *rx.Track) {
		if l.rc.Query(t, sharedKey) != "1" {
			started.Store(false)
			return
		}
		page, ok := l.data.Get(t)
		if !ok || !started.CompareAndSwap(false, true) {
			return
		}
		if !page.CanEdit {
			// Viewers cannot import; leave the existing ViewOnly banner and clear the trigger param.
			l.replace(sharedKey, "")
			return
		}
		if len(page.Accounts) == 0 {
			// Keep the shared files waiting on the device until an account exists.
			l.replace(sharedKey, "", design.OpenKey, design.OpenNew)
			return
		}
		rx.After(ctx, 0, func() { l.takeShared(ctx, page) })
	})
}

func (l *list) takeShared(ctx context.Context, page documents.Page) {
	app.Go(ctx, func(ctx context.Context) {
		batch, err := l.shared(ctx)
		if err != nil {
			l.replace(sharedKey, "")
			l.say(ctx, kit.Lit(design.Use(ctx).Problem(err)))
			return
		}
		if batch.Clear != nil {
			_ = batch.Clear(ctx)
		}
		l.replace(sharedKey, "")
		if len(batch.Refused) > 0 {
			texts := make([]string, 0, len(batch.Refused))
			for _, ref := range batch.Refused {
				texts = append(texts, sharedRefusalText(ctx, ref, page.Limits))
			}
			design.Use(ctx).Toasts.Show(widgets.Toast{ID: "share-refused", Tone: widgets.ToneDanger, Text: kit.Lit(strings.Join(texts, " ")), Duration: -1})
		}
		if len(batch.Files) == 0 {
			return
		}
		list := make([]chosen, len(batch.Files))
		for i, file := range batch.Files {
			data := file.Data
			list[i] = chosen{
				id:    kernel.NewID(),
				name:  file.Name,
				mime:  file.MIME,
				bytes: func(context.Context) ([]byte, error) { return data, nil },
			}
		}
		a := l.newAdding(ctx, page, false)
		a.onPage = true
		a.sayErrors = true
		a.read(list)
	})
}

func sharedRefusalText(ctx context.Context, ref SharedRefusal, limits documents.Limits) string {
	switch ref.Code {
	case "size":
		return why(ctx, kernel.Problem{Code: documents.ProblemSize, Args: []any{ref.Name, limits.Bytes}})
	case "many":
		return i18n.T(ctx, "web.documents.bad.many", i18n.Int("limit", limits.Files))
	case "empty":
		return why(ctx, kernel.Problem{Code: documents.ProblemEmpty, Args: []any{ref.Name}})
	case "room":
		return i18n.T(ctx, "web.documents.bad.room", i18n.Str("file", fileName(ctx, ref.Name)))
	case "damaged":
		return why(ctx, kernel.Problem{Code: documents.ProblemDamaged, Args: []any{ref.Name}})
	default:
		return why(ctx, kernel.Problem{Code: documents.ProblemKind, Args: []any{ref.Name}})
	}
}
