// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

const maxPreviewDrops = 3

func combineDropsView(ctx context.Context, now rx.Getter[settings.Conflict], expanded *rx.Signal[bool]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(now(t).CombineDrops) > 0 }, func(ctx context.Context) h.Node {
		fewer := kit.Msg("web.settings.sync.combine.fewer").Getter(ctx)
		return h.Fragment(
			design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.sync.combine.preview.title"), Plain: true, Rows: func(t *rx.Track) []design.Row {
				return combineDropsRows(ctx, now(t).CombineDrops, expanded.Get(t))
			}}),
			h.If(func(t *rx.Track) bool { return len(now(t).CombineDrops) > maxPreviewDrops }, func(ctx context.Context) h.Node {
				return kit.Button(ctx, kit.ButtonOpts{
					Common: kit.Common{
						ID: "sync-drops-toggle",
						Attrs: []h.Item{h.BindAttr("aria-expanded", func(t *rx.Track) string {
							return strconv.FormatBool(expanded.Get(t))
						})},
					},
					Label: kit.Fn(func(t *rx.Track) string {
						if expanded.Get(t) {
							return fewer(t)
						}
						return message(ctx, "sync.differs.more", len(now(t).CombineDrops)-maxPreviewDrops)
					}),
					Variant: kit.Ghost,
					OnClick: func() { expanded.Set(!expanded.Peek()) },
				})
			}),
		)
	})
}

func combineDropsRows(ctx context.Context, drops []settings.DroppedChange, expanded bool) []design.Row {
	limit := len(drops)
	if !expanded && limit > maxPreviewDrops {
		limit = maxPreviewDrops
	}
	rows := make([]design.Row, 0, limit)
	for i := range limit {
		dc := drops[i]
		rows = append(rows, design.Row{
			ID:    dc.Kind + "/" + dc.Name + "/" + strconv.Itoa(i),
			Title: droppedChangeText(ctx, dc),
		})
	}
	return rows
}

func droppedChangeText(ctx context.Context, dc settings.DroppedChange) string {
	if genericDiffKinds[dc.Kind] {
		return i18n.T(ctx, "web.settings.sync.differs.kind."+dc.Kind)
	}
	if dc.Kind == "transfer" || dc.Kind == "payment" {
		return i18n.T(ctx, "web.settings.sync.drop."+dc.Kind, i18n.Str("amount", design.AmountText(dc.Amount)), design.Named("name", dc.Name),
			i18n.Str("day", design.DayAlone(ctx, dc.Day, time.Time{})))
	}
	if dc.Kind == "bulk" && dc.Count > 0 {
		return message(ctx, "sync.drop.bulk", dc.Count)
	}
	if dc.Kind == "posted-bills" && dc.Name != "" {
		if dc.Count > 1 {
			return i18n.T(ctx, "web.settings.sync.drop.posted-bills", design.Named("name", dc.Name), design.Count("count", dc.Count-1))
		}
		return i18n.T(ctx, "web.settings.sync.drop.posted-bill", design.Named("name", dc.Name))
	}
	if len(dc.Payments) > 1 {
		return message(ctx, "sync.drop.payments."+dc.Kind, dc.Count, design.Named("names", shortList(ctx, dc.Payments)))
	}
	switch dc.Kind {
	case "paid", "moved", "added", "updated", "deleted", "undone", "redone", "kept-account", "imported", "conversation":
		if dc.Name != "" {
			return i18n.T(ctx, "web.settings.sync.drop."+dc.Kind, design.Named("name", dc.Name))
		}
	}
	if dc.Name != "" {
		return dc.Name
	}
	return i18n.T(ctx, "web.settings.sync.drop.unnamed")
}

func droppedListText(ctx context.Context, drops []settings.DroppedChange) string {
	parts := make([]string, len(drops))
	for i := range drops {
		parts[i] = droppedChangeText(ctx, drops[i])
	}
	return shortList(ctx, parts)
}

// shortList names the first few of a list and counts the others.
func shortList(ctx context.Context, all []string) string {
	limit := min(len(all), maxPreviewDrops)
	shown := strings.Join(all[:limit], ", ")
	if len(all) > limit {
		return i18n.T(ctx, "web.settings.sync.list.andMore", i18n.Str("shown", shown), design.Count("count", len(all)-limit))
	}
	return shown
}

// twiceLink leads to the page on which a person can look at what the sync did, if there is one.
func twiceLink(what settings.Twice) widgets.Action {
	switch what {
	case settings.TwiceSpare, settings.TwiceRun:
		return widgets.Action{ID: "sync-transfers", Label: kit.Msg("web.settings.sync.transfers"), Href: "/transactions"}
	case settings.TwiceBoth:
		return widgets.Action{ID: "sync-duplicates", Label: kit.Msg("web.settings.sync.duplicates"), Href: "/duplicates"}
	case settings.TwiceStatement, settings.TwiceAccount, settings.TwiceParted:
		return widgets.Action{ID: "sync-accounts", Label: kit.Msg("web.settings.sync.accounts"), Href: "/accounts"}
	case settings.TwiceCategory:
		return widgets.Action{ID: "sync-categories", Label: kit.Msg("web.settings.sync.categories"), Href: "/categories"}
	}
	return widgets.Action{}
}

// paidTwiceText names the bills that were paid on two devices and of which this became. It is empty without any.
func paidTwiceText(ctx context.Context, now settings.SyncStatus, what settings.Twice) string {
	var out []string
	for _, bill := range now.PaidTwice {
		if bill.What == what && (what == settings.TwiceSpare || what == settings.TwiceRun) {
			out = append(out, i18n.T(ctx, "web.settings.sync.twice.move", i18n.Str("amount", design.AmountText(bill.Amount)),
				design.Named("name", bill.Name), i18n.Str("day", design.DayAlone(ctx, bill.Due, now.Today))))
		} else if bill.What == what && bill.Due.IsZero() {
			out = append(out, bill.Name)
		} else if bill.What == what {
			out = append(out, i18n.T(ctx, "web.settings.sync.twice.bill", design.Named("name", bill.Name), i18n.Str("day", design.DayAlone(ctx, bill.Due, now.Today))))
		}
	}
	return shortList(ctx, out)
}

func settledSentence(ctx context.Context, s settings.SyncSettled) design.Sentence {
	if len(s.Dropped) == 0 {
		if s.Kept > 0 {
			return design.SayCount("web.settings.sync.settled.kept", s.Kept)
		}
		return design.Say("web.settings.sync.settled.keptAll")
	}
	return design.SayCount("web.settings.sync.settled.dropped", s.Kept,
		design.Word("dropped", droppedListText(ctx, s.Dropped)),
	)
}

// restoredSentence says on which device a backup was put back, when, and when it was made. It is empty when none was.
func restoredSentence(ctx context.Context, r settings.Restored) []design.Sentence {
	if r.At.IsZero() {
		return nil
	}
	key, words := "web.settings.sync.restored.other", []design.Part{design.Word("at", design.DaySaid(r.At, design.DayFull))}
	switch {
	case r.Here:
		key = "web.settings.sync.restored.here"
	case r.Device != "":
		key, words = "web.settings.sync.restored.named", append(words, design.Word("device", deviceName(ctx, r.Device)))
	}
	if !r.Made.IsZero() {
		key, words = key+".made", append(words, design.Word("made", design.DaySaid(r.Made, design.DayFull)))
	}
	return []design.Sentence{design.Say(key, words...)}
}

func replacedSentence(ctx context.Context, count int, names []settings.DroppedChange) design.Sentence {
	if len(names) > 0 {
		return design.Say("web.settings.sync.replaced.named", design.Word("dropped", droppedListText(ctx, names)))
	}
	return design.SayCount("web.settings.sync.replaced", count)
}

var genericDiffKinds = map[string]bool{
	"setting":     true,
	"saved-views": true,
	"templates":   true,
	"suggestions": true,
	"prefs":       true,
	"appearance":  true,
	"layout":      true,
	"alerts":      true,
	"bills":       true,
	"planning":    true,
	"imports":     true,
	"history":     true,
	"other":       true,
}

func differenceRows(ctx context.Context, all settings.Conflict) []design.Row {
	var rows []design.Row
	for i, d := range all.Differences {
		title := d.Name
		if genericDiffKinds[d.Record] {
			title = i18n.T(ctx, "web.settings.sync.differs.kind."+d.Record)
		}
		row := design.Row{ID: d.Record + "/" + d.Name + "/" + strconv.Itoa(i), Title: title, Detail: i18n.T(ctx, "web.settings.sync.differs.both")}
		switch {
		case d.NewThere:
			row.Detail = i18n.T(ctx, "web.settings.sync.differs.newThere")
		case d.NewHere:
			row.Detail = i18n.T(ctx, "web.settings.sync.differs.newHere")
		case d.GoneHere:
			row.Detail = i18n.T(ctx, "web.settings.sync.differs.goneHere")
		case d.GoneThere:
			row.Detail = i18n.T(ctx, "web.settings.sync.differs.goneThere")
		case d.Here != nil && d.There != nil:
			row.Detail = i18n.T(ctx, "web.settings.sync.differs.amounts", i18n.Str("here", design.AmountText(*d.Here)), i18n.Str("there", design.AmountText(*d.There)))
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 && all.More == 0 {
		rows = append(rows, design.Row{
			ID:     "other",
			Title:  i18n.T(ctx, "web.settings.sync.differs.kind.other"),
			Detail: i18n.T(ctx, "web.settings.sync.differs.both"),
		})
	}
	if all.More > 0 {
		rows = append(rows, design.Row{ID: "more", Title: message(ctx, "sync.differs.more", all.More)})
	}
	return rows
}
