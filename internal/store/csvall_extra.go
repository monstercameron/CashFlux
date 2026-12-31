// SPDX-License-Identifier: MIT

package store

import (
	"cmp"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func extraCSVSheets(ds Dataset, units currency.Units) []csvSheet {
	return []csvSheet{
		{name: "custom_pages.csv", rows: customPagesCSVRows(ds.CustomPages)},
		{name: "placements.csv", rows: placementsCSVRows(ds.Placements)},
		{name: "tiles.csv", rows: studioTilesCSVRows(ds.Placements)},
		{name: "custom_figures.csv", rows: customFiguresCSVRows(ds.Molecules)},
		{name: "formulas.csv", rows: formulasCSVRows(ds.Formulas)},
		{name: "workflows.csv", rows: workflowsCSVRows(ds.Workflows)},
		{name: "artifacts.csv", rows: artifactsCSVRows(ds.Artifacts)},
		{name: "payee_aliases.csv", rows: payeeAliasesCSVRows(ds.PayeeAliases)},
		{name: "account_groups.csv", rows: accountGroupsCSVRows(ds.AccountGroups)},
		{name: "debt_payment_links.csv", rows: debtPaymentLinksCSVRows(ds.DebtPaymentLinks, units)},
		{name: "custom_fields.csv", rows: customFieldsCSVRows(ds.CustomFields)},
		{name: "plans.csv", rows: plansCSVRows(ds.Plans, ds.Settings.BaseCurrency, units)},
	}
}

func customPagesCSVRows(items []domain.CustomPage) [][]string {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b domain.CustomPage) int {
		return cmp.Compare(a.ID, b.ID)
	})
	rows := [][]string{{
		"id", "name", "slug", "icon", "order", "hidden",
		"opening", "former", "layout_count", "widget_count", "created_at",
	}}
	for _, p := range sorted {
		rows = append(rows, guardCells(
			p.ID, p.Name, p.Slug, p.Icon, strconv.Itoa(p.Order), strconv.FormatBool(p.Hidden),
			p.Opening, strings.Join(p.Former, ";"), strconv.Itoa(len(p.Layout)),
			strconv.Itoa(len(p.Widgets)), csvDay(p.CreatedAt),
		))
	}
	return rows
}

func placementsCSVRows(items []domain.Placement) [][]string {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b domain.Placement) int {
		return cmp.Compare(a.ID, b.ID)
	})
	rows := [][]string{{
		"id", "surface", "spec_id", "kind", "title", "col_span", "row_span",
		"importance", "hidden", "source_lib_key", "lib_link", "schema_version",
	}}
	for _, p := range sorted {
		rows = append(rows, guardCells(
			p.ID, p.Surface, p.Spec.ID, string(p.Spec.Kind), p.Spec.Title,
			strconv.Itoa(p.Layout.ColSpan), strconv.Itoa(p.Layout.RowSpan),
			strconv.Itoa(p.Layout.Importance), strconv.FormatBool(p.Hidden),
			p.SourceLibKey, p.LibLink, strconv.Itoa(p.SchemaVersion),
		))
	}
	return rows
}

type studioTileGraph struct {
	Kind  string `json:"Kind"`
	Width int    `json:"Width"`
	Text  string `json:"Text"`
	Lines []struct {
		Formula string `json:"Formula"`
	} `json:"Lines"`
	Chart struct {
		Formula string `json:"Formula"`
	} `json:"Chart"`
}

func studioTilesCSVRows(items []domain.Placement) [][]string {
	var studioItems []domain.Placement
	for _, p := range items {
		if p.Surface == "studio" {
			studioItems = append(studioItems, p)
		}
	}
	slices.SortFunc(studioItems, func(a, b domain.Placement) int {
		return cmp.Compare(a.ID, b.ID)
	})
	rows := [][]string{{"id", "title", "kind", "width", "formula", "note", "graph_json"}}
	for _, p := range studioItems {
		var g studioTileGraph
		_ = json.Unmarshal(p.Spec.Graph, &g)
		width := g.Width
		if width == 0 {
			width = p.Layout.ColSpan
		}
		formula := g.Chart.Formula
		if len(g.Lines) > 0 {
			formula = g.Lines[0].Formula
		}
		rows = append(rows, guardCells(
			p.ID, p.Spec.Title, g.Kind, strconv.Itoa(width), formula, g.Text, string(p.Spec.Graph),
		))
	}
	return rows
}

func customFiguresCSVRows(items []domain.Molecule) [][]string {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b domain.Molecule) int {
		return cmp.Compare(a.Name, b.Name)
	})
	rows := [][]string{{"name", "title", "formula", "shown", "replaced", "doc"}}
	for _, m := range sorted {
		rows = append(rows, guardCells(m.Name, m.Title, m.Formula, m.Shown, m.Replaced, m.Doc))
	}
	return rows
}

func formulasCSVRows(items []domain.Formula) [][]string {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b domain.Formula) int {
		return cmp.Compare(a.ID, b.ID)
	})
	rows := [][]string{{"id", "name", "expr", "enabled"}}
	for _, f := range sorted {
		rows = append(rows, guardCells(f.ID, f.Name, f.Expr, strconv.FormatBool(f.Enabled)))
	}
	return rows
}

func workflowsCSVRows(items []workflow.Workflow) [][]string {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b workflow.Workflow) int {
		return cmp.Compare(a.ID, b.ID)
	})
	rows := [][]string{{
		"id", "name", "enabled", "trigger_kind", "trigger_cadence", "trigger_next_run",
		"trigger_day", "trigger_since", "condition", "action_count", "actions_json",
	}}
	for _, w := range sorted {
		day := ""
		if w.Trigger.Day != 0 {
			day = strconv.Itoa(w.Trigger.Day)
		}
		actionsJSON := ""
		if len(w.Actions) > 0 {
			raw, _ := json.Marshal(w.Actions)
			actionsJSON = string(raw)
		}
		rows = append(rows, guardCells(
			w.ID, w.Name, strconv.FormatBool(w.Enabled), string(w.Trigger.Kind),
			string(w.Trigger.Cadence), csvDay(w.Trigger.NextRun), day, csvDay(w.Trigger.Since),
			w.Condition, strconv.Itoa(len(w.Actions)), actionsJSON,
		))
	}
	return rows
}

func artifactsCSVRows(items []domain.Artifact) [][]string {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b domain.Artifact) int {
		return cmp.Compare(a.ID, b.ID)
	})
	rows := [][]string{{
		"id", "name", "kind", "mime", "size", "digest", "file",
		"columns", "row_count", "blob_hash", "created_at",
	}}
	for _, a := range sorted {
		blobHash := ""
		if a.BlobRef != nil {
			blobHash = a.BlobRef.Hash
		}
		rows = append(rows, guardCells(
			a.ID, a.Name, a.Kind, a.MIME, strconv.Itoa(a.Size), a.Digest, a.File,
			strings.Join(a.Columns, ";"), strconv.Itoa(len(a.Rows)), blobHash, csvDay(a.CreatedAt),
		))
	}
	return rows
}

func payeeAliasesCSVRows(items []domain.PayeeAlias) [][]string {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b domain.PayeeAlias) int {
		return cmp.Compare(a.ID, b.ID)
	})
	rows := [][]string{{"id", "raw_payee", "display", "history_count", "created_at"}}
	for _, a := range sorted {
		rows = append(rows, guardCells(
			a.ID, a.RawPayee, a.Display, strconv.Itoa(len(a.History)), csvDay(a.CreatedAt),
		))
	}
	return rows
}

func accountGroupsCSVRows(items []domain.AccountGroup) [][]string {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b domain.AccountGroup) int {
		return cmp.Compare(a.ID, b.ID)
	})
	rows := [][]string{{"id", "name", "account_ids", "order", "var_name"}}
	for _, g := range sorted {
		rows = append(rows, guardCells(
			g.ID, g.Name, strings.Join(g.AccountIDs, ";"), strconv.Itoa(g.Order), g.VarName,
		))
	}
	return rows
}

func debtPaymentLinksCSVRows(items []domain.DebtPaymentLink, units currency.Units) [][]string {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b domain.DebtPaymentLink) int {
		return cmp.Compare(a.ID, b.ID)
	})
	rows := [][]string{{
		"id", "transaction_ids", "debt_account_id", "currency",
		"principal", "interest", "fees", "escrow",
		"estimated", "method", "source", "created_revision", "created_at",
	}}
	for _, l := range sorted {
		rows = append(rows, guardCells(
			l.ID, strings.Join(l.TransactionIDs, ";"), l.DebtAccountID, l.Currency,
			units.Plain(money.New(l.PrincipalMinor, l.Currency)),
			units.Plain(money.New(l.InterestMinor, l.Currency)),
			units.Plain(money.New(l.FeesMinor, l.Currency)),
			units.Plain(money.New(l.EscrowMinor, l.Currency)),
			strconv.FormatBool(l.Estimated), string(l.Method), string(l.Source),
			strconv.FormatUint(l.CreatedRevision, 10), csvDay(l.CreatedAt),
		))
	}
	return rows
}

func customFieldsCSVRows(items []customfields.Def) [][]string {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b customfields.Def) int {
		return cmp.Compare(a.ID, b.ID)
	})
	rows := [][]string{{"id", "entity_type", "key", "label", "type", "options", "required", "order"}}
	for _, d := range sorted {
		rows = append(rows, guardCells(
			d.ID, d.EntityType, d.Key, d.Label, string(d.Type),
			strings.Join(d.Options, ";"), strconv.FormatBool(d.Required), strconv.Itoa(d.Order),
		))
	}
	return rows
}

func plansCSVRows(items []domain.Plan, baseCurrency string, units currency.Units) [][]string {
	sorted := slices.Clone(items)
	slices.SortFunc(sorted, func(a, b domain.Plan) int {
		return cmp.Compare(a.ID, b.ID)
	})
	rows := [][]string{{
		"id", "name", "horizon_months", "start_balance", "currency",
		"from", "household", "annual_return_pct", "item_count", "items_json",
	}}
	for _, p := range sorted {
		itemsJSON := ""
		if len(p.Items) > 0 {
			raw, _ := json.Marshal(p.Items)
			itemsJSON = string(raw)
		}
		rows = append(rows, guardCells(
			p.ID, p.Name, strconv.Itoa(p.HorizonMonths),
			units.Plain(money.New(p.StartBalance, baseCurrency)), baseCurrency,
			csvDay(p.From), strconv.FormatBool(p.Household),
			strconv.FormatFloat(p.AnnualReturnPct, 'f', -1, 64),
			strconv.Itoa(len(p.Items)), itemsJSON,
		))
	}
	return rows
}
