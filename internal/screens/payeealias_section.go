// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"strings"

	uiw "github.com/monstercameron/CashFlux/internal/ui"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel"
	rulekernel "github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/ui/tw"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// PayeeAliasSection is the merchant-name (payee alias) management surface (TX1),
// rendered as a tile on the Rules screen. It lists learned aliases with inline
// edit + delete and an add row, so a user can clean up processor-noise payee
// names in one place. The mapping is view-layer only; the raw payee stays on
// each transaction.
func PayeeAliasSection() ui.Node {
	return ui.CreateElement(payeeAliasSection, struct{}{})
}

func payeeAliasSection(_ struct{}) ui.Node {
	if appstate.Default == nil {
		return Fragment()
	}
	_ = uistate.UseDataRevision().Get()

	rawS := ui.UseState("")
	dispS := ui.UseState("")
	errS := ui.UseState("")

	onRaw := ui.UseEvent(func(v string) { rawS.Set(v) })
	onDisp := ui.UseEvent(func(v string) { dispS.Set(v) })

	add := ui.UseEvent(Prevent(func() {
		if err := nameMerchant(rawS.Get(), dispS.Get()); err != nil {
			errS.Set(err.Error())
			return
		}
		rawS.Set("")
		dispS.Set("")
		errS.Set("")
	}))

	var names rulekernel.Names
	if problem := withRules(func(ctx context.Context, api rulekernel.API) (err error) {
		names, err = api.Names(ctx, "")
		return err
	}); problem != "" {
		return P(css.Class("empty"), problem)
	}

	// Row callbacks are plain funcs passed to a per-row component (loop-hook-safe).
	saveRow := func(n rulekernel.NameRow, shown string) {
		if err := nameMerchant(n.Raw, shown); err != nil {
			uistate.PostNotice(err.Error(), true)
		}
	}
	deleteRow := func(n rulekernel.NameRow) {
		uistate.ConfirmModal(uistate.T("payeealias.deleteConfirm", n.Shown), true, func(ok bool) {
			if !ok {
				return
			}
			var receipt kernel.Receipt
			if doRules(func(ctx context.Context, api rulekernel.API) (err error) {
				receipt, err = api.RemoveName(ctx, n.ID)
				return err
			}) {
				uistate.PostKernelUndo(uistate.T("payeealias.deleted"), receipt)
			}
		})
	}

	addRow := Form(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2, tw.Mb2), OnSubmit(add),
		Input(css.Class("field"), Type("text"), Attr("aria-label", uistate.T("payeealias.rawLabel")),
			Placeholder(uistate.T("payeealias.rawPlaceholder")), OnInput(onRaw), uiw.FieldValue(rawS.Get())),
		Span(css.Class("muted"), "→"),
		Input(css.Class("field"), Type("text"), Attr("aria-label", uistate.T("payeealias.displayLabel")),
			Placeholder(uistate.T("payeealias.displayPlaceholder")), OnInput(onDisp), uiw.FieldValue(dispS.Get())),
		Button(css.Class("btn btn-tool"), Type("submit"), Attr("data-testid", "payeealias-add"), uistate.T("payeealias.addBtn")),
	)

	var body ui.Node
	if len(names.Names) == 0 {
		body = P(css.Class("empty"), uistate.T("payeealias.empty"))
	} else {
		body = Div(css.Class(tw.Flex, tw.FlexCol, tw.Gap1),
			MapKeyed(names.Names,
				func(n rulekernel.NameRow) any { return n.ID },
				func(n rulekernel.NameRow) ui.Node {
					return ui.CreateElement(payeeAliasRow, payeeAliasRowProps{
						Name:     n,
						OnSave:   saveRow,
						OnDelete: deleteRow,
					})
				},
			),
		)
	}

	return rptTile("rules-payeealias", "1 / span 4",
		rptSection("sec-payeealias", uistate.T("payeealias.sectionTitle"), nil, Fragment(
			P(css.Class("muted"), uistate.T("payeealias.sectionHint")),
			addRow,
			errText("payeealias-err", errS.Get()),
			body,
		)),
	)
}

// payeeAliasRowProps configures one editable alias row.
type payeeAliasRowProps struct {
	Name     rulekernel.NameRow
	OnSave   func(rulekernel.NameRow, string)
	OnDelete func(rulekernel.NameRow)
}

// payeeAliasRow is one alias in the management list: the raw name (read-only,
// it is the transaction's data), an editable display name, and a delete button.
// Its own component so the edit-state hook is a stable render position (never a
// loop-registered On* handler).
func payeeAliasRow(props payeeAliasRowProps) ui.Node {
	dispS := ui.UseState(props.Name.Shown)
	onDisp := ui.UseEvent(func(v string) { dispS.Set(v) })
	save := ui.UseEvent(func() { props.OnSave(props.Name, dispS.Get()) })
	del := ui.UseEvent(func() { props.OnDelete(props.Name) })
	dirty := strings.TrimSpace(dispS.Get()) != strings.TrimSpace(props.Name.Shown)

	return Div(css.Class(tw.Flex, tw.ItemsCenter, tw.Gap2), Attr("data-testid", "payeealias-row"),
		Span(css.Class(tw.Flex1, "t-caption"), props.Name.Raw),
		Span(css.Class("muted"), "→"),
		Input(css.Class("field"), Type("text"), Attr("aria-label", uistate.T("payeealias.displayLabel")), OnInput(onDisp), uiw.FieldValue(dispS.Get())),
		If(dirty, Button(css.Class("btn btn-tool"), Type("button"), OnClick(save), uistate.T("action.save"))),
		Button(css.Class("btn btn-tool"), Type("button"), Attr("data-testid", "payeealias-del"),
			Attr("aria-label", uistate.T("action.delete")), OnClick(del), uistate.T("action.delete")),
	)
}
