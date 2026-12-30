// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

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
	ID   string
	Name string
	MIME string
	Data []byte
}

// SharedRefusal records a shared file that the share target handler refused.
type SharedRefusal struct {
	ID   string `json:"id"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// SharedBatch is what waits on the device after one or more share actions.
type SharedBatch struct {
	Files   []SharedFile
	Refused []SharedRefusal
}

// SharedStore reads and updates waiting files saved on the device by the web share target.
// Implementations coordinate across open windows and the service worker via WithLock and must not
// create a cache when Has reports nothing is waiting.
type SharedStore interface {
	Has(context.Context) (bool, error)
	WithLock(context.Context, func(context.Context) error) error
	Read(context.Context) (SharedBatch, error)
	Remove(ctx context.Context, fileIDs, refusalIDs []string) error
	Save(context.Context) error
}

// WithShared returns Page wired to read files shared to the app via the web share target.
func WithShared(store SharedStore) func(documents.API) router.PageFunc {
	return func(area documents.API) router.PageFunc {
		return func(ctx context.Context, rc *router.Context) h.Node {
			// Alternate an h.IfElse branch instead of h.Key so GoWebFrameWerks v1.23.1 does not
			// fall back and double-render draw's h.Fragment root (see internal/webui/mount.go).
			var (
				hasInit bool
				curID   string
				parity  bool
			)
			when := func(t *rx.Track) bool {
				next := rc.Query(t, reviewKey)
				if !hasInit {
					hasInit, curID = true, next
					return parity
				}
				if next != curID {
					curID = next
					parity = !parity
				}
				return parity
			}
			branch := func(ctx context.Context) h.Node {
				p := &imports{area: area, rc: rc, do: design.NewCommand(ctx), shared: store}
				if curID != "" {
					return (&review{imports: p, id: curID}).draw(ctx)
				}
				return (&list{imports: p}).draw(ctx)
			}
			return h.IfElse(when, branch, branch)
		}
	}
}

// watchShared checks for waiting shared files whenever Documents opens (not only when ?shared=1 is
// present), once unlocked (gate.Frame prevents mounting while locked) and once the page data loads.
// Nothing is auto-sent to AI and nothing is booked.
func (l *list) watchShared(ctx context.Context) {
	if l.shared == nil {
		return
	}
	var (
		mu              sync.Mutex
		didCheck        bool
		prevParam       bool
		prevCanEdit     bool
		prevHasAccounts bool
		running         bool
	)
	rx.WatchSync(ctx, func(t *rx.Track) {
		param := l.rc.Query(t, sharedKey) == "1"
		page, ok := l.data.Get(t)
		if !ok {
			return
		}
		hasAccounts := len(page.Accounts) > 0
		mu.Lock()
		trigger := !didCheck || (param && !prevParam) || (hasAccounts && !prevHasAccounts) || (page.CanEdit != prevCanEdit)
		if !trigger || running {
			mu.Unlock()
			return
		}
		didCheck = true
		prevParam = param
		prevCanEdit = page.CanEdit
		prevHasAccounts = hasAccounts
		running = true
		mu.Unlock()

		rx.After(ctx, 0, func() {
			l.checkShared(ctx, page, param, func() {
				mu.Lock()
				running = false
				mu.Unlock()
			})
		})
	})
}

func (l *list) checkShared(ctx context.Context, page documents.Page, hadParam bool, done func()) {
	app.Go(ctx, func(ctx context.Context) {
		defer done()
		has, err := l.shared.Has(ctx)
		if err != nil {
			if hadParam {
				l.replace(sharedKey, "")
			}
			l.say(ctx, kit.Lit(design.Use(ctx).Problem(err)))
			return
		}
		if !has {
			if hadParam {
				l.replace(sharedKey, "")
			}
			return
		}
		if page.CanEdit && len(page.Accounts) == 0 {
			// Keep waiting files on the device until an account exists.
			if hadParam {
				l.replace(sharedKey, "", design.OpenKey, design.OpenNew)
			}
			return
		}
		if !page.CanEdit {
			l.clearSharedForViewer(ctx, hadParam)
			return
		}
		l.takeShared(ctx, page, hadParam)
	})
}

func (l *list) clearSharedForViewer(ctx context.Context, hadParam bool) {
	var showed bool
	err := l.shared.WithLock(ctx, func(ctx context.Context) error {
		batch, err := l.shared.Read(ctx)
		if err != nil {
			return err
		}
		if len(batch.Files) == 0 && len(batch.Refused) == 0 {
			return nil
		}
		showed = true
		design.Use(ctx).Toasts.Show(widgets.Toast{
			ID:       "share-viewer",
			Tone:     widgets.ToneDanger,
			Text:     kit.Msg("web.documents.bad.viewer"),
			Duration: -1,
		})
		return l.shared.Remove(ctx, sharedFileIDs(batch.Files), sharedRefusalIDs(batch.Refused))
	})
	if hadParam {
		l.replace(sharedKey, "")
	}
	if err != nil && !showed {
		l.say(ctx, kit.Lit(design.Use(ctx).Problem(err)))
	}
}

func (l *list) takeShared(ctx context.Context, page documents.Page, hadParam bool) {
	var (
		saved      int
		saveFailed bool
		failed     []string
		last       documents.Outcome
	)
	lockErr := l.shared.WithLock(ctx, func(ctx context.Context) error {
		batch, err := l.shared.Read(ctx)
		if err != nil {
			return err
		}
		if len(batch.Refused) > 0 {
			l.showSharedRefusals(ctx, batch.Refused, page.Limits)
		}
		var failedIDs []string
		for _, file := range batch.Files {
			importID := "share-" + file.ID
			outcome, err := l.area.Read(ctx, importID, documents.File{
				Name: file.Name,
				MIME: file.MIME,
				Data: file.Data,
			})
			if errors.Is(err, context.Canceled) {
				// Leave the file waiting so it is picked up on the next open.
				return err
			}
			if err != nil {
				if isFinishedImport(err) {
					// Already saved by an earlier interrupted attempt; remove without duplicating.
					_ = l.shared.Remove(ctx, []string{file.ID}, nil)
					continue
				}
				failed = append(failed, failure(ctx, err))
				failedIDs = append(failedIDs, file.ID)
				continue
			}
			if saveErr := l.shared.Save(ctx); saveErr != nil {
				// Keep the waiting file on the device until the import is durably saved.
				saveFailed = true
				failed = append(failed, design.Use(ctx).Problem(saveErr))
				continue
			}
			_ = l.shared.Remove(ctx, []string{file.ID}, nil)
			saved++
			last = outcome
		}
		if len(failed) > 0 {
			l.say(ctx, kit.Lit(strings.Join(failed, " ")))
		}
		if len(failedIDs) > 0 {
			_ = l.shared.Remove(ctx, failedIDs, nil)
		}
		return nil
	})
	if hadParam {
		l.replace(sharedKey, "")
	}
	if lockErr != nil && !errors.Is(lockErr, context.Canceled) {
		l.say(ctx, kit.Lit(design.Use(ctx).Problem(lockErr)))
		return
	}
	if saved == 0 {
		return
	}
	if l.refresh != nil {
		l.refresh()
	}
	if len(failed) == 0 && !saveFailed {
		a := l.newAdding(ctx, false)
		a.onPage = true
		a.sayErrors = true
		a.lead(ctx, last, saved)
	}
}

func (l *list) showSharedRefusals(ctx context.Context, refused []SharedRefusal, limits documents.Limits) {
	texts := make([]string, 0, len(refused))
	for _, ref := range refused {
		texts = append(texts, sharedRefusalText(ctx, ref, limits))
	}
	design.Use(ctx).Toasts.Show(widgets.Toast{
		ID:       "share-refused",
		Tone:     widgets.ToneDanger,
		Text:     kit.Lit(strings.Join(texts, " ")),
		Duration: -1,
	})
	_ = l.shared.Remove(ctx, nil, sharedRefusalIDs(refused))
}

func isFinishedImport(err error) bool {
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) {
		return false
	}
	return slices.ContainsFunc(invalid.Problems, func(p kernel.Problem) bool {
		return p.Code == documents.ProblemFinished
	})
}

func sharedFileIDs(files []SharedFile) []string {
	if len(files) == 0 {
		return nil
	}
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.ID
	}
	return out
}

func sharedRefusalIDs(refused []SharedRefusal) []string {
	if len(refused) == 0 {
		return nil
	}
	out := make([]string, len(refused))
	for i, r := range refused {
		out[i] = r.ID
	}
	return out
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
		return i18n.T(ctx, "web.documents.bad.room", design.Named("file", fileName(ctx, ref.Name)))
	case "expired":
		return i18n.T(ctx, "web.documents.bad.expired", design.Named("file", fileName(ctx, ref.Name)))
	case "corrupt":
		return i18n.T(ctx, "web.documents.bad.corrupt")
	case "damaged":
		return why(ctx, kernel.Problem{Code: documents.ProblemDamaged, Args: []any{ref.Name}})
	default:
		return why(ctx, kernel.Problem{Code: documents.ProblemKind, Args: []any{ref.Name}})
	}
}
