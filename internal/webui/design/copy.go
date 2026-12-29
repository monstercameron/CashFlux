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
	"web.more":              "More",
	"web.row.actions":       "Actions for {name}",
	"web.attention":         "Needs attention",
	"web.viewOnly":          "You can look at this page, but not change it.",
	"web.undo":              "Undo",
	"web.undo.elsewhere":    "Something else has changed it since. Activity shows what can still be undone.",
	"web.undo.gone":         "It can't be undone here any more, because something else has changed it since.",
	"web.undo.look":         "Open Activity",
	"web.cancel":            "Cancel",
	"web.undone":            "Undone",
	"web.unsaved.leave":     "You have unsaved changes. Leave anyway?",
	"web.unsaved.here":      "Changed, but not saved",
	"web.unsaved.here.text": "This change is only in this window for now.",
	"web.gone.title":        "This no longer exists",
	"web.gone.text":         "It may have been removed on another device.",
	"web.gone.close":        "Close",
	"web.load.failed":       "This could not be loaded",
	"web.load.retry":        "Try again",
	"web.total.missing":     "without {currencies}, because there is no exchange rate",
	"web.day.yesterday":     "yesterday",
	"web.day.today":         "today",
	"web.day.tomorrow":      "tomorrow",
	"web.day.on":            "on {day}",
}}

// Bundle returns the messages of the widgets, the shared parts and the given pages.
func Bundle(pages ...i18n.Catalog) *i18n.Bundle {
	bundle := i18n.NewBundle("en")
	addWidgets(bundle, "en")
	for _, texts := range append(Texts(), pages...) {
		bundle.AddCatalog("en", texts)
	}
	return bundle
}

// AddLanguage adds the texts of the app in another language, and those that Widgets has in it.
func AddLanguage(bundle *i18n.Bundle, tag string, texts i18n.Catalog) {
	addWidgets(bundle, tag)
	bundle.AddCatalog(tag, texts)
}

func addWidgets(bundle *i18n.Bundle, tag string) {
	bundle.AddCatalog(tag, i18n.Catalog{Messages: kit.Catalog(tag), Plurals: kit.Plurals(tag)})
	for _, messages := range []func(string) map[string]string{
		widgets.Catalog, widgets.BoardCatalog, widgets.ConversationCatalog, widgets.DashboardGridCatalog,
		widgets.EditablePanelCatalog, widgets.ExpressionEditorCatalog, widgets.FilterBarCatalog,
		widgets.ImageGalleryCatalog, widgets.ImportWizardCatalog, widgets.MatrixGridCatalog,
		widgets.NodeEditorCatalog, widgets.RecordRowCatalog, widgets.RepeaterCatalog,
		widgets.ReviewQueueCatalog, widgets.RuleBuilderCatalog, widgets.TokenFieldCatalog,
		widgets.UploadQueueCatalog, charts.Catalog,
	} {
		bundle.AddMessages(tag, messages(tag))
	}
}

// Texts are the messages of the shared parts, in the order in which one takes the place of another.
func Texts() []i18n.Catalog {
	return []i18n.Catalog{copyLists, Copy, copyForms, copyWords, copyPictures, copyScore}
}
