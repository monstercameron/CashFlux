// SPDX-License-Identifier: MIT

package shell

import (
	"cmp"
	"context"
	"sync"
	"sync/atomic"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/storage"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type speakCache struct {
	mu      sync.Mutex
	has     bool
	version uint64
	now     tongue
}

// tongue is what the app writes its texts in: the language, and how it writes days.
type tongue struct {
	lang  string
	dates settings.DateStyle
}

var speakCaches sync.Map // map[any]*speakCache, keyed by *kernel.Kernel (or *design.Runtime)

func speakCacheFor(rt *design.Runtime) *speakCache {
	var key any = rt
	if rt != nil && rt.Kernel != nil {
		key = rt.Kernel
	}
	if v, ok := speakCaches.Load(key); ok {
		return v.(*speakCache)
	}
	v, _ := speakCaches.LoadOrStore(key, &speakCache{})
	return v.(*speakCache)
}

// chosen returns the language of the household and the style of days of whoever uses the app at a version of its
// records, reading them once for each version.
func (c *speakCache) chosen(ctx context.Context, area settings.API, version func() uint64) (tongue, error) {
	if err := ctx.Err(); err != nil {
		return tongue{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return tongue{}, err
	}
	now := version()
	if c.has && c.version == now {
		return c.now, nil
	}
	calendar, err := area.Calendar(ctx)
	if err != nil {
		return tongue{}, err
	}
	c.has, c.version, c.now = true, now, tongue{lang: calendar.Language, dates: calendar.Dates}
	return c.now, nil
}

// speak lets the app follow the language the household chose, and the style of days of whoever uses it. Labels
// change by themselves. What a page has written from its records is written again, because every page reads them
// again.
func speak(ctx context.Context, area settings.API, load func(context.Context, string) error) {
	if area == nil {
		return
	}
	rt := design.Use(ctx)
	cache := speakCacheFor(rt)
	chosen := design.Read(ctx, func(ctx context.Context) (tongue, error) { return cache.chosen(ctx, area, rt.Commits.Peek) })
	commits := rt.Commits
	savedLang := storage.LocalSignal(ctx, "cashflux.lang", "", storage.WithCodec(storage.StringCodec))
	var reqSeq atomic.Uint64
	fetching := rx.New(0)
	design.Loading(ctx, func(t *rx.Track) bool { return fetching.Get(t) > 0 })
	// The page that opens the app speaks the language of this copy. It follows also when the language came
	// before the app did, from a file, from another window or with another household.
	remember := func(tag string) {
		if stored := cmp.Or(tag, "en"); savedLang.Peek() != stored {
			savedLang.Set(stored)
		}
	}
	// written is what this window writes in. The app has one for all of them, and another may have changed it.
	written := rx.New(tongue{lang: i18n.Locale(ctx)(rx.Untracked()), dates: design.Dates()})
	apply := func(tag string, dates settings.DateStyle) {
		written.Set(tongue{lang: tag, dates: dates})
		design.ChangeTongue(ctx, tag, dates)
		commits.Update(func(n uint64) uint64 { return n + 1 })
	}
	rx.WatchSync(ctx, func(t *rx.Track) {
		now, ok := chosen.Get(t)
		if !ok {
			return
		}
		tag := now.lang
		// Whatever is still being fetched is not wanted any more, also when somebody took the choice back and
		// the app speaks the right language already.
		seq := reqSeq.Add(1)
		spoken := design.Language()
		if tag == spoken || tag == "" || tag == "en" || load == nil {
			remember(tag)
			if tag != spoken || now.dates != design.Dates() || now != written.Peek() {
				apply(tag, now.dates)
			}
			return
		}
		if now.dates != design.Dates() { // days do not wait for the network
			apply(spoken, now.dates)
		}
		fetching.Update(func(n int) int { return n + 1 })
		go func() {
			defer fetching.Update(func(n int) int { return n - 1 })
			if err := load(ctx, tag); err != nil {
				if reqSeq.Load() != seq {
					return
				}
				if rt.Toasts != nil {
					rt.Toasts.Show(widgets.Toast{
						ID:   "language-failed",
						Tone: widgets.ToneDanger,
						Text: kit.Msg("web.language.failed", i18n.Str("language", tag)),
					})
				}
				return
			}
			if reqSeq.Load() != seq {
				return
			}
			remember(tag)
			apply(tag, now.dates)
		}()
	})
}
