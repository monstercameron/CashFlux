// SPDX-License-Identifier: MIT

package settings

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// toneOf marks the sections that something is waiting in.
func toneOf(id string, now settings.Page) design.Tone {
	tone := design.Plain
	for _, alert := range now.Alerts {
		switch {
		case id == cloud && alert.Kind == settings.AboutSync:
			return design.Bad
		case id == currencies && (alert.Kind == settings.AboutMissingRate || alert.Kind == settings.AboutOldRates),
			id == files && alert.Kind == settings.AboutBackup:
			tone = design.Watch
		}
	}
	return tone
}

func (p *page) answer(ctx context.Context, now settings.Page) []design.Sentence {
	opening := now.Opening
	where := "local"
	if opening.Synced {
		where = "synced"
	}
	switch {
	case opening.Sample:
		return []design.Sentence{design.Say("web.settings.answer.sample")}
	case opening.Backup.IsZero():
		none := design.Figure("none", i18n.T(ctx, "web.settings.answer.none"), design.Plain)
		return []design.Sentence{design.Say("web.settings.answer."+where+".none", none)}
	}
	day := design.Figure("day", design.Day(ctx, opening.Backup, now.Today), design.Plain)
	return []design.Sentence{design.Say("web.settings.answer."+where, day)}
}

// attention leaves out what leads to a section that is not there, and omits the sync banner on the sync view itself.
func attention(now settings.Page, gone absent, view string) []design.Attention {
	out := make([]design.Attention, 0, len(now.Alerts))
	// Whoever may not change the rates is not asked to.
	lookAt := widgets.Action{ID: "see-rates", Label: kit.Msg("web.settings.alert.rates.look"), Href: at(currencies, "")}
	for _, alert := range now.Alerts {
		if (gone[cloud] || view == cloud) && alert.Kind == settings.AboutSync || gone[files] && alert.Kind == settings.AboutBackup {
			continue
		}
		entry := design.Attention{ID: string(alert.Kind), Tone: design.Watch}
		button := func(href string) widgets.Action {
			return widgets.Action{ID: "settle-" + string(alert.Kind), Label: kit.Msg("web.settings.alert." + string(alert.Kind) + ".do"), Href: href}
		}
		switch alert.Kind {
		case settings.AboutSync:
			entry.Tone = design.Bad
			entry.Text, entry.Action = design.Say("web.settings.sync."+string(alert.Sync)), button(at(cloud, ""))
		case settings.AboutMissingRate:
			entry.Text = design.SayCount("web.settings.alert.missingRate", alert.Count, design.Word("currency", alert.Currency))
			if alert.Count == 0 {
				entry.Text = design.Say("web.settings.alert.missingRate.other", design.Word("currency", alert.Currency))
			}
			entry.Action = button(at(currencies, alert.Currency))
			if !now.CanEdit {
				entry.Action = lookAt
			}
		case settings.AboutBackup:
			entry.Text, entry.Action = design.SayCount("web.settings.alert.backup", alert.Count), button(at(files, backupDrawer))
			if alert.Count == 0 {
				entry.Text = design.Say("web.settings.alert.backup.none")
			}
		case settings.AboutAssumed:
			entry.Text, entry.Action = design.SayCount("web.settings.alert.assumed", alert.Count), button(at(currencies, assumedDrawer))
			if !now.CanEdit {
				entry.Action = lookAt
			}
		case settings.AboutOldRates:
			entry.Text, entry.Action = design.SayCount("web.settings.alert.oldRates", alert.Count), button(at(currencies, ""))
			if !now.CanEdit {
				entry.Action = lookAt
			}
		default:
			continue
		}
		out = append(out, entry)
	}
	return out
}

// summary is what the index says about a section.
func summary(ctx context.Context, id string, now settings.Page) string {
	s := now.Summary
	word := func(key string) string { return i18n.T(ctx, "web.settings."+key) }
	count := func(key string, n int, args ...i18n.Arg) string {
		return design.Plural(ctx, "web.settings."+key, n, args...)
	}
	switch id {
	case currencies:
		return count("summary.rates", s.Rates, i18n.Str("currency", s.Currency))
	case calendar:
		return word("week." + string(s.WeekStart))
	case fields:
		return counted(ctx, "summary.fields", s.Fields)
	case alerts:
		return i18n.T(ctx, "web.settings.summary.alerts", design.Count("on", s.AlertsOn), design.Count("all", s.AlertsAll))
	case service:
		if s.AI == settings.AIOff {
			return word("summary.ai.off")
		}
		return word("summary.ai.on")
	case files:
		if s.Backup.IsZero() {
			return word("summary.noBackup")
		}
		return design.DayAlone(ctx, s.Backup, now.Today)
	case cloud:
		return word("sync.short." + stateWord(s.Sync))
	case vault:
		if s.Locked {
			return word("on")
		}
		return word("off")
	case workspaces:
		return count("summary.workspaces", s.Workspaces)
	}
	return ""
}
