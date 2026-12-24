// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

type v2ArchiveLoadState struct {
	key   string
	reqID uint64
	ready bool
	ok    bool
	scope conflictcheckpoint.Scope
	items []v2ArchiveMeta
	err   error
}

// syncArchiveCandidateKey checks in-memory session and connection state without
// touching HTTP or browser storage so render never blocks.
func syncArchiveCandidateKey(syncRev int) (string, bool) {
	if browserstore.Locked() {
		return "", false
	}
	pr := uistate.LoadPrefs().Normalize()
	if !backendSessionReady() || !backendConnectionActive(pr) {
		return "", false
	}
	userID := strings.TrimSpace(signedInUserID())
	endpoint := normalizedDatasetServerURL(pr.ServerURL)
	if userID == "" || endpoint == "" {
		return "", false
	}
	wsID := strings.TrimSpace(activeWorkspaceID())
	if wsID == "" {
		wsID = defaultWSID
	}
	return fmt.Sprintf("%d|%s|%s|%s", syncRev, endpoint, userID, wsID), true
}

func syncConflictArchivesSection() uic.Node { return uic.CreateElement(syncConflictArchivesCard) }

func syncConflictArchivesCard() uic.Node {
	syncRev := state.UseAtom(syncRevAtomID, 0).Get()
	candidateKey, active := syncArchiveCandidateKey(syncRev)
	loadState := uic.UseState(v2ArchiveLoadState{})
	reqSeqRef := uic.UseRef((*atomic.Uint64)(nil))
	if reqSeqRef.Get() == nil {
		reqSeqRef.Set(&atomic.Uint64{})
	}
	uic.UseEffect(func() func() {
		if !active || candidateKey == "" {
			return nil
		}
		seq := reqSeqRef.Get()
		reqID := seq.Add(1)
		cancelled := false
		targetKey := candidateKey
		var queue uistate.RenderQueue
		go func() {
			scope, ok := currentV2Scope()
			if cancelled || seq.Load() != reqID {
				return
			}
			if !ok {
				queue.Post(func() {
					if !cancelled && seq.Load() == reqID {
						loadState.Set(v2ArchiveLoadState{key: targetKey, reqID: reqID, ready: true, ok: false})
					}
				})
				return
			}
			items, _, err := v2ArchiveIndex(scope)
			if cancelled || seq.Load() != reqID {
				return
			}
			queue.Post(func() {
				if !cancelled && seq.Load() == reqID {
					loadState.Set(v2ArchiveLoadState{
						key:   targetKey,
						reqID: reqID,
						ready: true,
						ok:    true,
						scope: scope,
						items: items,
						err:   err,
					})
				}
			})
		}()
		return func() {
			cancelled = true
			seq.Add(1)
			queue.Close()
		}
	}, active, candidateKey)

	if !active {
		return Fragment()
	}
	st := loadState.Get()
	if !st.ready || st.key != candidateKey {
		return uiw.Card(uiw.CardProps{
			TestID: "sync-conflict-archives-checking",
			Header: Div(css.Class("card-head"), H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("sync.archivesTitle"))),
			Body:   P(css.Class(tw.FontMD, tw.TextDim), Attr("role", "status"), uistate.T("sync.archivesChecking")),
		})
	}
	if !st.ok {
		return Fragment()
	}
	if st.err != nil {
		return uiw.Callout(uiw.CalloutProps{Tone: uiw.CalloutWarn, Body: Span(uistate.T("sync.archiveUnreadable"))})
	}
	if len(st.items) == 0 {
		return Fragment()
	}
	rows := make([]v2ArchiveMeta, 0, len(st.items))
	for i := len(st.items) - 1; i >= 0; i-- {
		rows = append(rows, st.items[i])
	}
	return uiw.Card(uiw.CardProps{
		TestID: "sync-conflict-archives",
		Header: Div(css.Class("card-head"), H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("sync.archivesTitle"))),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(css.Class(tw.FontMD, tw.TextDim), uistate.T("sync.archivesHint")),
			MapKeyed(rows, func(m v2ArchiveMeta) any { return m.ID }, func(m v2ArchiveMeta) uic.Node {
				return uic.CreateElement(syncArchiveRow, syncArchiveRowProps{Meta: m, Scope: st.scope})
			}),
		),
	})
}

type syncArchiveRowProps struct {
	Meta  v2ArchiveMeta
	Scope conflictcheckpoint.Scope
}

func syncArchiveRow(p syncArchiveRowProps) uic.Node {
	download := func(server bool) {
		go func() {
			scope, ok := currentV2Scope()
			if !ok || !scope.Same(p.Scope) {
				uistate.PostNotice(uistate.T("sync.archiveUnreadable"), true)
				return
			}
			name, content, ok := loadV2ArchiveDownload(scope, p.Meta.ID, server)
			if !ok {
				uistate.PostNotice(uistate.T("sync.archiveUnreadable"), true)
				return
			}
			downloadBytes(name, "application/json", content)
		}()
	}
	return uiw.SettingRow(uiw.SettingRowProps{
		Title: p.Meta.At.Format("Jan 2, 2006 3:04 PM"),
		Action: Fragment(
			uiw.ActionButton(uiw.ActionButtonProps{Label: uistate.T("sync.archiveLocal"), Kind: uiw.ActionQuiet, OnClick: func() { download(false) }}),
			uiw.ActionButton(uiw.ActionButtonProps{Label: uistate.T("sync.archiveServer"), Kind: uiw.ActionQuiet, OnClick: func() { download(true) }}),
		),
	})
}
