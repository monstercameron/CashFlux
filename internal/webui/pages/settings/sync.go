// SPDX-License-Identifier: MIT

package settings

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/a11y"
	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// The drawers of the section.
const (
	connectDrawer  = "connect"
	conflictDrawer = "conflict"
	codeDrawer     = "unlock"
	passwordDrawer = "password"
	recoveryDrawer = "recovery"
)

func stateWord(state settings.SyncState) string {
	if state == settings.SyncOff {
		return "off"
	}
	return string(state)
}

func (p *page) cloud(ctx context.Context) h.Node {
	data := design.Read(ctx, p.area.SyncStatus)
	top := section{opening: func(t *rx.Track) *design.Opening {
		now, ok := data.Get(t)
		if !ok {
			return nil
		}
		return p.syncOpening(ctx, now)
	}}
	return h.Fragment(
		p.belowTitle(func(ctx context.Context) h.Node {
			return top.draw(ctx, design.Load(ctx, design.LoadOpts[settings.SyncStatus]{Data: data, Lines: 4, View: p.syncParts}))
		}),
		p.drawer(ctx, data.Ready, func(id string) kit.Text {
			switch id {
			case connectDrawer, conflictDrawer, codeDrawer, passwordDrawer, recoveryDrawer:
				return kit.Msg("web.settings.sync." + id + ".title")
			}
			return title(cloud)
		}, func(ctx context.Context, id string, close func()) h.Node {
			now := design.Field(data, func(s settings.SyncStatus) settings.SyncStatus { return s })
			switch id {
			case connectDrawer:
				return p.codeFirst(now, func() {}, func(ctx context.Context) h.Node { return p.connect(ctx, now, close, data.Reload) })
			case conflictDrawer:
				return p.conflict(ctx, close)
			case codeDrawer:
				return ask(ctx, p, question[codeDraft]{
					text: []kit.Text{kit.Msg("web.settings.sync.unlock.text")}, fields: codeField, save: kit.Msg("web.settings.sync.locked.do"), slow: kit.Msg("web.editor.slow.sync"), close: close,
					do: func(ctx context.Context, d codeDraft) error { return p.area.Unlock(ctx, d.Passcode) },
				})
			case passwordDrawer:
				return p.codeFirst(now, close, func(ctx context.Context) h.Node { return p.passwordForm(ctx, close) })
			case recoveryDrawer:
				return p.recovery(ctx, now(rx.Untracked()).Account != "", close)
			}
			return design.Gone(ctx, close)
		}),
	)
}

// signOut leaves the account, and says how far that came.
func (p *page) signOut() {
	var out settings.Exit
	p.act(kit.Text{}, func(ctx context.Context) (err error) {
		out, err = p.area.SignOut(ctx)
		return err
	}, func() {
		switch {
		case out.Deleted && out.Told:
			p.say(kit.Msg("web.settings.sync.signedOut.done"), kit.Text{}, nil)
		case out.Deleted:
			p.say(kit.Msg("web.settings.sync.signedOut.untold"), kit.Text{}, nil)
		case out.Told:
			p.say(kit.Msg("web.settings.sync.signedOut.kept"), kit.Text{}, nil)
		default: // whoever opens the app next would be signed in, so this stays until somebody closes it
			p.app.Toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: kit.Msg("web.settings.sync.signedOut.stays"), Duration: -1})
		}
	})
}

// syncOpening is the one state that sync is in, in words, with the one thing to do about it.
func (p *page) syncOpening(ctx context.Context, now settings.SyncStatus) *design.Opening {
	word := stateWord(now.State)
	key := "web.settings.sync." + word
	action := widgets.Action{ID: "sync-" + word, Label: kit.Msg(key + ".do")}
	switch now.State {
	case settings.SyncOff, settings.SyncSetup, settings.SyncOther, settings.SyncSignedOut:
		action.OnClick = p.open(connectDrawer)
	case settings.SyncConflict:
		action.OnClick = p.open(conflictDrawer)
	case settings.SyncLocked, settings.SyncOtherCode:
		action.OnClick = p.open(codeDrawer)
	case settings.SyncDone:
		action.Busy = p.run.IsBusy
		action.OnClick = func() { p.act(kit.Text{}, p.area.SyncNow, nil) }
	case settings.SyncFailed:
		if now.Reason == settings.ProblemWorkspaceDeleted {
			action = widgets.Action{
				ID: "sync-stop", Label: kit.Msg("web.settings.sync.stop"), Busy: p.run.IsBusy,
				OnClick: func() { p.act(kit.Msg("web.settings.sync.stopped"), p.area.StopSync, nil) },
			}
		} else {
			action.Busy = p.run.IsBusy
			action.OnClick = func() { p.act(kit.Text{}, p.area.SyncNow, nil) }
		}
	}
	if now.State.Waits() {
		text := design.Say(key)
		if now.State == settings.SyncFailed {
			text = design.Say(key+".because", design.Word("reason", p.reason(ctx, now.Reason)))
		}
		return &design.Opening{Attention: []design.Attention{{ID: "sync", Tone: design.Bad, Text: text, Action: action}}}
	}
	out := &design.Opening{Answer: []design.Sentence{design.Say(key)}}
	defer p.protection(out, now)
	switch now.State {
	case settings.SyncRunning:
		out.Answer = []design.Sentence{design.SayCount(key, now.Waiting)}
		if now.Waiting == 0 {
			out.Answer = []design.Sentence{design.Say(key + ".zero")}
		}
	case settings.SyncDone:
		out.Answer = append(out.Answer, design.Say("web.settings.sync.last", design.Word("at", design.Moment(ctx, now.Last, now.Today))))
		if now.Arrived > 0 {
			out.Answer = append(out.Answer, design.SayCount("web.settings.sync.arrived", now.Arrived))
			out.Links = append(out.Links, widgets.Action{ID: "sync-activity", Label: kit.Msg("web.settings.sync.activity"), Href: "/activity"})
		}
		if now.Settled != nil {
			out.Answer = append(out.Answer, settledSentence(ctx, *now.Settled))
			out.Links = append(out.Links, widgets.Action{ID: "sync-copies", Label: kit.Msg("web.settings.sync.copies"), Href: at(files, "")})
		} else if now.Replaced > 0 {
			out.Answer = append(out.Answer, replacedSentence(ctx, now.Replaced, now.ReplacedNames))
			out.Links = append(out.Links, widgets.Action{ID: "sync-copies", Label: kit.Msg("web.settings.sync.copies"), Href: at(files, "")})
		}
		for _, what := range []settings.Twice{settings.TwiceGone, settings.TwiceLess, settings.TwiceBoth, settings.TwiceSpare, settings.TwiceRun, settings.TwiceStatement, settings.TwiceAccount, settings.TwiceParted, settings.TwiceCategory} {
			if named := paidTwiceText(ctx, now, what); named != "" {
				out.Answer = append(out.Answer, design.Say("web.settings.sync.twice."+string(what), design.Word("bills", named)))
				if link := twiceLink(what); link.ID != "" && !slices.ContainsFunc(out.Links, func(a widgets.Action) bool { return a.ID == link.ID }) {
					out.Links = append(out.Links, link)
				}
			}
		}
	case settings.SyncOff:
		out.Answer = append(out.Answer, design.Say("web.settings.sync.off.text"))
	}
	if action.OnClick != nil {
		out.Links = append([]widgets.Action{action}, out.Links...)
	}
	return out
}

// protection says after everything else that the server's copy could be protected better, and leads to that.
func (p *page) protection(out *design.Opening, now settings.SyncStatus) {
	if now.Protection == settings.ProtectionFine {
		return
	}
	out.Answer = append(out.Answer, design.Say("web.settings.sync."+string(now.Protection)))
	switch {
	case now.Protection == settings.ProtectionWaits:
	case now.ShortPasscode:
		out.Links = append(out.Links, widgets.Action{ID: "longer-passcode", Label: kit.Msg("web.settings.sync.short.do"), Href: at(vault, passcodeDrawer)})
	default:
		out.Links = append(out.Links, widgets.Action{ID: "own-passcode", Label: kit.Msg("web.settings.sync.short.own"), Busy: p.run.IsBusy, OnClick: func() {
			p.act(kit.Msg("web.settings.lock.saved"), p.area.Reprotect, nil)
		}})
	}
}

// reason says why sync failed, when somebody knows.
func (p *page) reason(ctx context.Context, code string) string {
	if code == "" {
		return i18n.T(ctx, "web.settings.sync.failed.unknown")
	}
	return p.app.Problem(&kernel.InvalidError{Problems: []kernel.Problem{{Code: code}}})
}

// syncParts is what there is once this device is signed in to a server.
func (p *page) syncParts(_ context.Context, now rx.Getter[settings.SyncStatus]) h.Node {
	return h.IfElse(func(t *rx.Track) bool { return now(t).Account != "" }, func(ctx context.Context) h.Node {
		return h.Fragment(
			design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.sync.account"), Title: kit.Msg("web.settings.sync.account"), Rows: func(t *rx.Track) []design.Row {
				signOut := p.signOut
				if now(t).NewCode {
					signOut = p.open(recoveryDrawer) // signing out would lose it
				}
				return []design.Row{{ID: "account", Title: now(t).Account, Detail: now(t).Server, Actions: []widgets.Action{
					button("change-password", "web.settings.sync.password", p.open(passwordDrawer)),
					button("sign-out", "web.settings.sync.signOut", signOut),
				}}}
			}}),
			h.If(func(t *rx.Track) bool { return len(now(t).Devices) > 0 }, func(ctx context.Context) h.Node {
				return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.sync.devices"), Title: kit.Msg("web.settings.sync.devices"), Rows: func(t *rx.Track) []design.Row {
					var rows []design.Row
					for _, device := range now(t).Devices {
						rows = append(rows, p.deviceRow(ctx, device, now(t)))
					}
					return rows
				}})
			}),
			howItWorks(ctx),
			// There is nothing to stop before the first sync.
			h.If(func(t *rx.Track) bool { return now(t).On }, func(ctx context.Context) h.Node { return p.syncEnd(ctx, now) }),
		)
	}, func(ctx context.Context) h.Node {
		return howItWorks(ctx, "web.settings.sync.cloud")
	})
}

// howItWorks says what sync covers, what whoever runs the server can see of it and what not, and that the contents of
// files are not in it. docs/SYNC_PRIVACY_REVIEW.md has the reasons. more are messages for
// somebody who has no sync yet.
func howItWorks(ctx context.Context, more ...string) h.Node {
	var parts []func(context.Context) h.Node
	for _, key := range append([]string{"web.settings.sync.how.text", "web.settings.sync.sees", "web.settings.sync.unseen", "web.settings.sync.files"}, more...) {
		parts = append(parts, func(ctx context.Context) h.Node { return h.P(ds.Prose, kit.Msg(key).Node(ctx)) })
	}
	return panel(ctx, kit.Msg("web.settings.sync.how"), parts...)
}

// syncEnd has the two ways to stop: one keeps both copies, the other deletes the server's. Why the
// deletion failed stands by its button, which the text names: a message at the edge would cover it.
func (p *page) syncEnd(ctx context.Context, now rx.Getter[settings.SyncStatus]) h.Node {
	asked, tongue := rx.New(false), design.Tongue(ctx)
	household := func(t *rx.Track) string { return now(t).Household }
	return h.Fragment(design.ConfirmName(ctx, design.ConfirmNameOpts{
		Open: asked, Title: kit.Msg("web.settings.sync.delete.title"), Text: kit.Msg("web.settings.sync.delete.text"), Button: kit.Msg("web.settings.sync.delete.do"), Name: household,
		Do: func() { p.deleteCopy(ctx, household(rx.Untracked())) },
	}), design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.sync.end"), Title: kit.Msg("web.settings.sync.end"), Rows: func(t *rx.Track) []design.Row {
		tongue(t)
		return []design.Row{
			{ID: "stop", Title: i18n.T(ctx, "web.settings.sync.stop"), Detail: i18n.T(ctx, "web.settings.sync.stop.text"), Actions: []widgets.Action{
				button("stop-sync", "web.settings.sync.stop.do", func() { p.act(kit.Msg("web.settings.sync.stopped"), p.area.StopSync, nil) }),
			}},
			{ID: "delete", Title: i18n.T(ctx, "web.settings.sync.delete.title"), Detail: i18n.T(ctx, "web.settings.sync.delete.text"), Note: p.undeleted.Get(t), NoteTone: design.Bad, Actions: []widgets.Action{
				button("delete-copy", "web.settings.sync.delete.do", func() { asked.Set(true) }),
			}},
		}
	}}))
}

// deleteCopy deletes the server's copy of the household, or says at its button why it is still there.
func (p *page) deleteCopy(ctx context.Context, household string) {
	p.undeleted.Set("")
	p.run.Run(design.RunOpts{
		Do: func(ctx context.Context) (kernel.Receipt, error) {
			return kernel.Receipt{}, p.area.DeleteServerCopy(ctx, household)
		},
		Then: func(kernel.Receipt) {
			p.refresh()
			p.say(kit.Msg("web.settings.sync.delete.done"), kit.Text{}, nil)
		},
		Invalid: func(problems []kernel.Problem) {
			why := p.app.Problem(&kernel.InvalidError{Problems: problems})
			p.undeleted.Set(why)
			a11y.Announce(ctx, why, a11y.Assertive)
		},
	})
}

func (p *page) deviceRow(ctx context.Context, device settings.SyncDevice, now settings.SyncStatus) design.Row {
	row := design.Row{ID: device.ID, Title: device.Name, Detail: i18n.T(ctx, "web.settings.sync.device.last", i18n.Str("at", design.Moment(ctx, device.Last, now.Today)))}
	if device.This {
		row.Reading = i18n.T(ctx, "web.settings.sync.device.this")
		return row
	}
	row.Actions = []widgets.Action{button("sign-out-"+device.ID, "web.settings.sync.signOut", func() {
		p.act(kit.Msg("web.settings.sync.device.out", design.Named("name", device.Name)), func(ctx context.Context) error { return p.area.SignOutDevice(ctx, device.ID) }, nil)
	})}
	row.ActionLabels = []kit.Text{actionOf(ctx, row.Actions[0].Label, device.Name)}
	return row
}

func (p *page) passwordForm(ctx context.Context, close func()) h.Node {
	return ask(ctx, p, question[settings.PasswordDraft]{
		save: kit.Msg("web.settings.sync.password.save"), done: kit.Msg("web.settings.sync.password.saved"),
		slow: kit.Msg("web.editor.slow.server"), do: p.area.SetPassword, close: close, stays: true, // the recovery code follows
		fields: func(model *validate.TypedForm[settings.PasswordDraft]) []widgets.FormField[settings.PasswordDraft] {
			return []widgets.FormField[settings.PasswordDraft]{
				secretInput(model, "old", "web.settings.sync.password.old", "", "current-password",
					func(d settings.PasswordDraft) string { return d.Old }, func(d *settings.PasswordDraft, v string) { d.Old = v }),
				secretInput(model, "new", "web.settings.sync.password.new", "web.settings.sync.password.help", "new-password",
					func(d settings.PasswordDraft) string { return d.New }, func(d *settings.PasswordDraft, v string) { d.New = v }),
			}
		},
	})
}

// conflict shows what differs, what Combine both will drop, and three ways out.
func (p *page) conflict(ctx context.Context, close func()) h.Node {
	data := design.Read(ctx, p.area.Conflict)
	expanded := rx.New(false)
	return design.Load(ctx, design.LoadOpts[settings.Conflict]{
		Data: data, Lines: 4, Empty: func(c settings.Conflict) bool { return c.ID == "" },
		EmptyView: &widgets.EmptyOpts{Title: kit.Msg("web.settings.sync.conflict.over"), Text: kit.Msg("web.settings.sync.conflict.over.text"), HeadingLevel: 3},
		View: func(ctx context.Context, now rx.Getter[settings.Conflict]) h.Node {
			end := func(how settings.Resolution, variant kit.Variant) widgets.Action {
				return widgets.Action{ID: string(how), Label: kit.Msg("web.settings.sync.resolve." + string(how)), Variant: variant, Busy: p.run.IsBusy, OnClick: func() {
					id := now(rx.Untracked()).ID
					p.act(kit.Msg("web.settings.sync.resolved"), func(ctx context.Context) error {
						err := p.area.Resolve(ctx, id, how)
						if err != nil {
							data.Reload()
							p.refresh()
						}
						return err
					}, close)
				}}
			}
			combine := end(settings.ResolveCombine, kit.Primary)
			diffSection := design.Section{
				Title: kit.Msg("web.settings.sync.differs"),
				Body: func(ctx context.Context) h.Node {
					return design.Rows(ctx, design.RowsOpts{Label: kit.Msg("web.settings.sync.differs"), Plain: true, Rows: func(t *rx.Track) []design.Row {
						return differenceRows(ctx, now(t))
					}})
				},
			}
			return h.Key(func(t *rx.Track) bool { return now(t).CombineBlocked }, func(ctx context.Context, blocked bool) h.Node {
				if blocked {
					return design.Record(ctx, design.RecordOpts{
						Answer: func(t *rx.Track) []design.Sentence {
							return append(restoredSentence(now(t).Restored), design.Say("web.settings.sync.combine.blocked"))
						},
						Actions:  []widgets.Action{end(settings.ResolveServer, kit.Ghost), end(settings.ResolveHere, kit.Ghost)},
						Sections: []design.Section{diffSection},
					})
				}
				return design.Record(ctx, design.RecordOpts{
					Answer: func(t *rx.Track) []design.Sentence {
						out := append(restoredSentence(now(t).Restored), design.Say("web.settings.sync.conflict.text"))
						if len(now(t).CombineDrops) == 0 {
							out = append(out, design.Say("web.settings.sync.combine.keepsAll"))
						} else {
							out = append(out, design.Say("web.settings.sync.combine.except"))
						}
						return out
					},
					Main:    &combine,
					Actions: []widgets.Action{end(settings.ResolveServer, kit.Ghost), end(settings.ResolveHere, kit.Ghost)},
					Sections: []design.Section{
						{
							Title: kit.Msg("web.settings.sync.combine.preview.title"),
							When:  func(t *rx.Track) bool { return len(now(t).CombineDrops) > 0 },
							Body:  func(ctx context.Context) h.Node { return combineDropsView(ctx, now, expanded) },
						},
						diffSection,
					},
				})
			})
		},
	})
}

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
func restoredSentence(r settings.Restored) []design.Sentence {
	if r.At.IsZero() {
		return nil
	}
	key, words := "web.settings.sync.restored.other", []design.Part{design.Word("at", design.DaySaid(r.At, design.DayFull))}
	switch {
	case r.Here:
		key = "web.settings.sync.restored.here"
	case r.Device != "":
		key, words = "web.settings.sync.restored.named", append(words, design.Word("device", r.Device))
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
