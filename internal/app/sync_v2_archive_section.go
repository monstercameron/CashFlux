// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"

	"github.com/monstercameron/CashFlux/internal/appstate"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func syncConflictArchivesSection() uic.Node { return uic.CreateElement(syncConflictArchivesCard) }

func syncConflictArchivesCard() uic.Node {
	_ = state.UseAtom(syncRevAtomID, 0).Get()
	scope, ok := currentV2Scope()
	if !ok {
		return Fragment()
	}
	items, _, err := v2ArchiveIndex(scope)
	if err != nil {
		return uiw.Callout(uiw.CalloutProps{Tone: uiw.CalloutWarn, Body: Span(uistate.T("sync.archiveUnreadable"))})
	}
	if len(items) == 0 {
		return Fragment()
	}
	rows := make([]v2ArchiveMeta, 0, len(items))
	for i := len(items) - 1; i >= 0; i-- {
		rows = append(rows, items[i])
	}
	return uiw.Card(uiw.CardProps{
		TestID: "sync-conflict-archives",
		Header: Div(css.Class("card-head"), H3(css.Class(tw.FontLG, tw.FontSemibold), uistate.T("sync.archivesTitle"))),
		Body: Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap3),
			P(css.Class(tw.FontMD, tw.TextDim), uistate.T("sync.archivesHint")),
			MapKeyed(rows, func(m v2ArchiveMeta) any { return m.ID }, func(m v2ArchiveMeta) uic.Node {
				return uic.CreateElement(syncArchiveRow, syncArchiveRowProps{Meta: m})
			}),
		),
	})
}

type syncArchiveRowProps struct{ Meta v2ArchiveMeta }

func syncArchiveRow(p syncArchiveRowProps) uic.Node {
	download := func(server bool) {
		scope, ok := currentV2Scope()
		if !ok {
			uistate.PostNotice(uistate.T("sync.archiveUnreadable"), true)
			return
		}
		raw := lsGet(v2ArchiveScopeKey(v2ArchiveDataPrefix, scope) + ":" + p.Meta.ID)
		var archived v2ConflictArchive
		if err := json.Unmarshal([]byte(raw), &archived); err != nil || !archived.Scope.Same(scope) || archived.ID != p.Meta.ID {
			uistate.PostNotice(uistate.T("sync.archiveUnreadable"), true)
			return
		}
		name, content := "cashflux-local-copy.json", archived.Local
		if server {
			name, content = "cashflux-server-preview.json", archived.ServerPreview
		}
		if len(content) == 0 || !json.Valid(content) {
			uistate.PostNotice(uistate.T("sync.archiveUnreadable"), true)
			return
		}
		// Earlier versions kept more in the copies than a file may have.
		content, err := appstate.DatasetForFile(content)
		if err != nil {
			uistate.PostNotice(uistate.T("sync.archiveUnreadable"), true)
			return
		}
		downloadBytes(name, "application/json", content)
	}
	return uiw.SettingRow(uiw.SettingRowProps{
		Title: p.Meta.At.Format("Jan 2, 2006 3:04 PM"),
		Action: Fragment(
			uiw.ActionButton(uiw.ActionButtonProps{Label: uistate.T("sync.archiveLocal"), Kind: uiw.ActionQuiet, OnClick: func() { download(false) }}),
			uiw.ActionButton(uiw.ActionButtonProps{Label: uistate.T("sync.archiveServer"), Kind: uiw.ActionQuiet, OnClick: func() { download(true) }}),
		),
	})
}
