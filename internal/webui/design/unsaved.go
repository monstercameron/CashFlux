// SPDX-License-Identifier: MIT

package design

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
)

// guardDirty is a variable for the tests, where nobody can be asked.
var guardDirty = router.GuardDirty

// GuardDirty asks before a person leaves the page while dirty is true, and lets Unsaved know. An
// Editor does it by itself. A part that keeps a draft of its own has to call it.
func GuardDirty(ctx context.Context, dirty rx.Getter[bool]) {
	tongue, forget := Tongue(ctx), func() {}
	rx.WatchSync(ctx, func(t *rx.Track) { // the question is a text, and has to be in the language of now
		tongue(t)
		forget()
		forget = guardDirty(ctx, dirty, dirtyLeaveOptions(ctx))
	})
	countDraft(ctx, dirty)
}

func dirtyLeaveOptions(ctx context.Context) router.DirtyLeaveOptions {
	return router.DirtyLeaveOptions{
		Message:             i18n.T(ctx, "web.unsaved.leave"),
		IncludeBeforeUnload: true,
	}
}

// countDraft lets Unsaved know of a draft without asking anybody who leaves the page.
func countDraft(ctx context.Context, dirty rx.Getter[bool]) {
	drafts := &Use(ctx).drafts
	drafts.Store(&dirty, dirty)
	rx.OnCleanup(ctx, func() { drafts.Delete(&dirty) })
}

// Unsaved says whether anything on the page as it stands would be lost by opening the app anew. It
// may be asked at any time, from any goroutine.
func (r *Runtime) Unsaved() bool {
	unsaved := false
	r.drafts.Range(func(_, dirty any) bool {
		unsaved = dirty.(rx.Getter[bool])(rx.Untracked())
		return !unsaved
	})
	return unsaved
}
