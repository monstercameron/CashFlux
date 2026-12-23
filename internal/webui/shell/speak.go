// SPDX-License-Identifier: MIT

package shell

import (
	"context"
	"sync"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type speakCache struct {
	mu      sync.Mutex
	has     bool
	version uint64
	lang    string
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

// speak lets the app follow the language the household chose. Labels change by themselves. What a page has
// written from its records is written again, because every page reads them again.
func speak(ctx context.Context, area settings.API) {
	if area == nil {
		return
	}
	rt := design.Use(ctx)
	cache := speakCacheFor(rt)
	chosen := design.Read(ctx, func(ctx context.Context) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		cache.mu.Lock()
		defer cache.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return "", err
		}
		ver := rt.Commits.Peek()
		if cache.has && cache.version == ver {
			return cache.lang, nil
		}
		calendar, err := area.Calendar(ctx)
		if err != nil {
			return "", err
		}
		cache.has, cache.version, cache.lang = true, ver, calendar.Language
		return calendar.Language, nil
	})
	commits := rt.Commits
	rx.WatchSync(ctx, func(t *rx.Track) {
		tag, ok := chosen.Get(t)
		if !ok || tag == design.Language() {
			return
		}
		design.SetLanguage(tag)
		i18n.SetLocale(ctx, tag)
		commits.Update(func(n uint64) uint64 { return n + 1 })
	})
}
