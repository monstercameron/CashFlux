// SPDX-License-Identifier: MIT

package shell

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// speak lets the app follow the language the household chose. Labels change by themselves. What a page has
// written from its records is written again, because every page reads them again.
func speak(ctx context.Context, area settings.API) {
	if area == nil {
		return
	}
	chosen := design.Read(ctx, func(ctx context.Context) (string, error) {
		calendar, err := area.Calendar(ctx)
		return calendar.Language, err
	})
	commits := design.Use(ctx).Commits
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
