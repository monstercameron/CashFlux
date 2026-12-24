// SPDX-License-Identifier: MIT

//go:build js && wasm

package screens

import (
	"context"
	"maps"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountpicker"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	uiw "github.com/monstercameron/CashFlux/internal/ui"
	"github.com/monstercameron/CashFlux/internal/uistate"
	"github.com/monstercameron/GoWebComponents/v8/css"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/ui"
)

// holdingImportProps carries the investment accounts a paste can land in.
type holdingImportProps struct{ Accounts []domain.Account }

// holdingImportPanel is the paste-a-brokerage-export importer (C376).
//
// Adding an investment account meant typing every position by hand while every
// brokerage exports exactly this table. The panel takes a paste and shows what
// committing WOULD do before writing anything: that, and not the reading, is what
// makes the button safe to press. A column that could mean two things is asked
// about, because a guess would be saved as money (#623).
func holdingImportPanel(props holdingImportProps) ui.Node {
	open := ui.UseState(false)
	idS := ui.UseState("")
	raw := ui.UseState("")
	acct := ui.UseState("")
	columns := ui.UseState(map[int]investments.ColumnUse{})
	// committed keeps the last result on screen after a commit, so the panel
	// reports what it did rather than resetting to an empty box that looks like
	// nothing happened.
	committed := ui.UseState("")

	toggle := ui.UseEvent(Prevent(func() { open.Set(!open.Get()); committed.Set("") }))
	onRaw := ui.UseEvent(func(v string) {
		raw.Set(v)
		columns.Set(map[int]investments.ColumnUse{})
		committed.Set("")
	})

	target := acct.Get()
	if target == "" && len(props.Accounts) == 1 {
		// One investment account is not a choice; picking it for the user removes
		// a required step that has exactly one answer.
		target = props.Accounts[0].ID
	}
	file := investments.Import{ID: idS.Get(), AccountID: target, Day: investToday(), Table: raw.Get(), Columns: columns.Get()}
	ready := open.Get() && target != "" && strings.TrimSpace(file.Table) != ""
	var preview investments.ImportPreview
	problem := ""
	if ready {
		preview, problem = askInvestments(func(ctx context.Context, api investments.API) (investments.ImportPreview, error) {
			return api.PreviewImport(ctx, file)
		})
	}
	canCommit := ready && problem == "" && !preview.Unsure && preview.Count > 0

	commit := ui.UseEvent(Prevent(func() {
		if !canCommit {
			return
		}
		order := file
		// Of this very preview: the kernel refuses to do anything else than what is on the screen.
		order.ID, order.Stamp = formID(idS.Get(), idS.Set), preview.Stamp
		done := uistate.T("holdingImport.saved", len(preview.New), len(preview.Changed))
		if !changeInvestmentsNoticed(done, func(ctx context.Context, api investments.API) (kernel.Receipt, error) {
			return api.Import(ctx, order)
		}) {
			return
		}
		committed.Set(done)
		idS.Set("")
		raw.Set("")
		columns.Set(map[int]investments.ColumnUse{})
	}))

	if !open.Get() {
		return Div(css.Class("hld-import-entry"),
			Button(css.Class("btn btn-tool"), Type("button"), Attr("data-testid", "hld-import-open"),
				OnClick(toggle), uistate.T("holdingImport.open")))
	}

	var body ui.Node
	switch {
	case !ready:
		body = P(css.Class("muted"), uistate.T("holdingImport.hint"))
	case problem != "":
		body = P(css.Class("err"), Attr("role", "alert"), Attr("data-testid", "hld-import-error"), problem)
	default:
		body = holdingImportPreview(preview, columns.Get(), func(column int, use investments.ColumnUse) {
			next := maps.Clone(columns.Get())
			next[column] = use
			columns.Set(next)
		})
	}
	return Div(css.Class("hld-import"), Attr("data-testid", "hld-import"),
		Div(css.Class("hld-import-head"),
			H4(css.Class("t-caption"), uistate.T("holdingImport.title")),
			Button(css.Class("btn btn-sm"), Type("button"), Attr("data-testid", "hld-import-close"),
				OnClick(toggle), uistate.T("action.cancel"))),
		Label(css.Class("hld-import-ctrl"),
			Span(css.Class("t-caption"), uistate.T("holdingImport.account")),
			accountpicker.Picker(accountpicker.Props{
				ID:         "hld-import-account",
				Label:      uistate.T("holdingImport.account"),
				Accounts:   props.Accounts,
				Selected:   target,
				OnChange:   func(id string) { acct.Set(id) },
				ClearLabel: uistate.T("holdingImport.pickAccount"),
				TestID:     "hld-import-account",
			})),
		uiw.TextAreaInput(uiw.TextFieldProps{
			Class:       "hld-import-text",
			Rows:        "8",
			TestID:      "hld-import-paste",
			AriaLabel:   uistate.T("holdingImport.pasteLabel"),
			Placeholder: uistate.T("holdingImport.placeholder"),
			OnInput:     onRaw,
			Value:       raw.Get(),
		}),
		body,
		If(committed.Get() != "", P(css.Class("muted"), Attr("data-testid", "hld-import-done"), committed.Get())),
		Button(css.Class("btn btn-primary"), Type("button"), Attr("data-testid", "hld-import-commit"),
			Attr("aria-disabled", ariaBool(!canCommit)), Attr("disabled", disabledIf(!canCommit)),
			OnClick(commit), uistate.T("holdingImport.commit", preview.Count)),
	)
}

// holdingImportPreview says what an import would do, or asks what a column is first.
func holdingImportPreview(preview investments.ImportPreview, chosen map[int]investments.ColumnUse, choose func(int, investments.ColumnUse)) ui.Node {
	var ask []investments.Column
	var read []string
	for _, column := range preview.Columns {
		if _, said := chosen[column.Index]; said || column.Unsure {
			ask = append(ask, column)
		}
		if column.Use != investments.NotUsed && !column.Unsure {
			read = append(read, column.Title+" → "+columnUseLabel(column.Use))
		}
	}
	mapping := uistate.T("holdingImport.mapNone")
	if len(read) > 0 {
		mapping = strings.Join(read, " · ")
	}
	names := make([]string, len(preview.Missing))
	for i, row := range preview.Missing {
		names[i] = importName(row)
	}
	return Fragment(
		If(len(ask) > 0, Div(css.Class("hld-import-ask"), Attr("role", "group"), Attr("data-testid", "hld-import-ask"),
			P(css.Class("t-caption"), uistate.T("holdingImport.ask")),
			MapKeyed(ask, func(c investments.Column) any { return c.Index }, func(c investments.Column) ui.Node {
				return ui.CreateElement(importColumn, importColumnProps{Column: c, Choose: choose})
			}))),
		If(!preview.Unsure, Fragment(
			P(css.Class("muted"), Attr("data-testid", "hld-import-summary"),
				Attr("role", "status"), Attr("aria-live", "polite"),
				uistate.T("holdingImport.found", len(preview.New), len(preview.Changed), len(preview.Same), len(preview.LeftOut))),
			holdingImportTable(preview),
			If(len(names) > 0, P(css.Class("muted"), Attr("data-testid", "hld-import-missing"),
				uistate.T("holdingImport.missing", strings.Join(names, ", ")))))),
		// How the titles were read, stated plainly. A reading the user cannot see
		// is one they cannot correct.
		P(css.Class("hld-import-map"), uistate.T("holdingImport.mapped", mapping)),
	)
}

func columnUseLabel(use investments.ColumnUse) string {
	return uistate.T("holdingImport.use." + string(use))
}

type importColumnProps struct {
	Column investments.Column
	Choose func(int, investments.ColumnUse)
}

// importColumn asks what one column is.
func importColumn(props importColumnProps) ui.Node {
	c := props.Column
	options := make([]uiw.SelectOption, 0, len(investments.ColumnUses())+1)
	selected := string(c.Use)
	if c.Unsure {
		selected = ""
		options = append(options, uiw.SelectOption{Label: uistate.T("holdingImport.choose")})
	}
	for _, use := range investments.ColumnUses() {
		options = append(options, uiw.SelectOption{Value: string(use), Label: columnUseLabel(use)})
	}
	label := uistate.T("holdingImport.askColumn", c.Title, c.Sample)
	return labeledField(label, uiw.SelectInput(uiw.SelectInputProps{
		Options: options, Selected: selected, AriaLabel: label, TestID: "hld-import-column-" + strconv.Itoa(c.Index),
		OnChange: func(v string) {
			if v != "" {
				props.Choose(c.Index, investments.ColumnUse(v))
			}
		},
	}))
}

// holdingImportTable renders the preview: one row for each holding of the table and for each line that is
// left out, with what committing would do to it.
func holdingImportTable(preview investments.ImportPreview) ui.Node {
	var rows []any
	add := func(line int, class, action, name, shares, note string) {
		rows = append(rows, Tr(Attr("data-testid", "hld-import-row-"+strconv.Itoa(line)),
			Td(Span(ClassStr("hld-import-tag "+class), action)), Td(name), Td(shares), Td(css.Class("muted"), note)))
	}
	for _, row := range preview.New {
		add(row.Line, "hld-import-add", uistate.T("holdingImport.actionAdd"), importName(row), row.After.Shares.String(), "")
	}
	for _, row := range preview.Changed {
		note := ""
		if row.Fewer > 0 {
			note = uistate.T("holdingImport.fewer", row.Fewer.String())
		}
		// The count it REPLACES is stated, because "12" alone does not tell whether that is a change.
		add(row.Line, "hld-import-update", uistate.T("holdingImport.changed"), importName(row),
			uistate.T("holdingImport.sharesFrom", row.Before.Shares.String(), row.After.Shares.String()), note)
	}
	for _, row := range preview.Same {
		add(row.Line, "hld-import-skip", uistate.T("holdingImport.same"), importName(row), row.After.Shares.String(), "")
	}
	for _, line := range preview.LeftOut {
		note := uistate.T("holdingImport.skip." + string(line.Reason))
		if line.Text != "" {
			note = uistate.T("holdingImport.skip."+string(line.Reason), line.Text)
		}
		add(line.Line, "hld-import-skip", uistate.T("holdingImport.left"), line.Name, "", note)
	}
	if len(rows) == 0 {
		return Fragment()
	}
	return uiw.DataTable(uiw.DataTableProps{
		Class:  "hld-import-table",
		TestID: "hld-import-table",
		Columns: []uiw.Column{
			{Label: uistate.T("holdingImport.colAction")},
			{Label: uistate.T("holdingImport.colPosition")},
			{Label: uistate.T("holdingImport.colShares")},
			{Label: uistate.T("holdingImport.colNote")},
		},
		Body: rows,
	})
}

func importName(row investments.ImportRow) string {
	if row.Ticker == "" {
		return row.Name
	}
	return row.Ticker
}

// disabledIf returns the value for a boolean HTML attribute.
func disabledIf(b bool) string {
	if b {
		return "disabled"
	}
	return ""
}
