// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"fmt"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/importdraft"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// ImportPanelFrame includes the step-aware pinned footer. The shell host must
// use NoFooter and FlushBody so it supplies neither a second footer nor scrolling.
func ImportPanelFrame(_ struct{}) ui.Node {
	if appstate.Default == nil {
		return P(css.Class("empty"), uistate.T("common.notReady"))
	}
	return useDocumentsController().renderFrame()
}

func (c *documentsController) renderFrame() ui.Node {
	c.pinnedFooter = true
	return Div(Style(map[string]string{"display": "flex", "flex-direction": "column", "height": "100%", "min-height": "0"}), Attr("data-testid", "import-frame"),
		Div(Style(map[string]string{"padding": "var(--space-4) var(--space-5)", "border-bottom": "var(--border-hairline)"}), importProgress(c.progressStep())),
		Div(Style(map[string]string{"flex": "1 1 auto", "min-height": "0", "overflow-y": "auto", "padding": "var(--space-5)"}), c.renderPanel()),
		ui.CreateElement(importModalFooter, c),
	)
}

func importModalFooter(c *documentsController) ui.Node {
	count := c.summary.Importable
	disabled := importdraft.StatementDisabled(c.summary, len(c.model.Errors), c.busy() || c.aiLoading.Get())
	if c.receiptMode.Get() {
		count = 1
		disabled = importdraft.ReconcileReceipt(c.rows, c.receiptTotal.Get(), c.recBaseCur, len(c.model.Errors), c.busy() || c.aiLoading.Get(), uistate.Units()).Disabled
	}
	key := "importux.importMany"
	if count == 1 {
		key = "importux.importOne"
	}
	label := uistate.T(key, count)
	if !c.receiptMode.Get() && c.importAcct.Get() == "" && len(c.rows) > 0 {
		label = fmt.Sprintf("Choose an account (%d)", len(c.rows))
	}
	if c.busy() {
		label = uistate.T("enc34.saving")
	}
	return Div(css.Class("set-foot"), Attr("data-testid", "import-footer"), Style(map[string]string{"justify-content": "space-between"}),
		uiw.ActionButton(uiw.ActionButtonProps{
			Label:    uistate.T("action.cancel"),
			Kind:     uiw.ActionGhost,
			TestID:   "import-cancel",
			Disabled: c.busy(),
			OnClick: func() {
				if !c.busy() {
					CancelImportPanel()
					c.importModalOpen.Set(false)
				}
			},
		}),
		If(c.inReview, uiw.ActionButton(uiw.ActionButtonProps{
			Label:    label,
			Kind:     uiw.ActionPrimary,
			Submit:   true,
			Form:     ImportModalFormID,
			TestID:   "flip-save",
			Disabled: disabled,
		})),
	)
}
