// SPDX-License-Identifier: MIT

package design

import (
	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/charts"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"
)

// Copy is the wording of the shared parts.
var Copy = i18n.Catalog{Messages: map[string]string{
	"web.more":          "More",
	"web.row.actions":   "Actions for {name}",
	"web.attention":     "Needs attention",
	"web.viewOnly":      "You can look at this page, but not change it.",
	"web.undo":          "Undo",
	"web.cancel":        "Cancel",
	"web.undone":        "Undone",
	"web.gone.title":    "This no longer exists",
	"web.gone.text":     "It may have been removed on another device.",
	"web.gone.close":    "Close",
	"web.load.failed":   "This could not be loaded",
	"web.load.retry":    "Try again",
	"web.total.missing": "without {currencies}, which has no exchange rate",
	"web.day.yesterday": "yesterday",
	"web.day.today":     "today",
	"web.day.tomorrow":  "tomorrow",
}}

// Bundle returns the messages of the widgets, the shared parts and the given pages.
func Bundle(pages ...i18n.Catalog) *i18n.Bundle {
	bundle := i18n.NewBundle("en")
	bundle.AddCatalog("en", i18n.Catalog{Messages: kit.Catalog("en"), Plurals: kit.Plurals("en")})
	for _, messages := range []func(string) map[string]string{
		widgets.Catalog, widgets.BoardCatalog, widgets.ConversationCatalog, widgets.DashboardGridCatalog,
		widgets.EditablePanelCatalog, widgets.ExpressionEditorCatalog, widgets.FilterBarCatalog,
		widgets.ImageGalleryCatalog, widgets.ImportWizardCatalog, widgets.MatrixGridCatalog,
		widgets.NodeEditorCatalog, widgets.RecordRowCatalog, widgets.RepeaterCatalog,
		widgets.ReviewQueueCatalog, widgets.RuleBuilderCatalog, widgets.TokenFieldCatalog,
		widgets.UploadQueueCatalog, charts.Catalog,
	} {
		bundle.AddMessages("en", messages("en"))
	}
	bundle.AddCatalog("en", copyLists)
	bundle.AddCatalog("en", Copy)
	bundle.AddCatalog("en", copyForms)
	bundle.AddCatalog("en", copyWords)
	bundle.AddCatalog("en", copyPictures)
	bundle.AddCatalog("en", copyScore)
	for _, page := range pages {
		bundle.AddCatalog("en", page)
	}
	return bundle
}
