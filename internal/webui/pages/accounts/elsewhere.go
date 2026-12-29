// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"errors"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// became is what became of an account that has no balance to confirm any more, such as one that another device
// archived while its form was open.
type became string

const (
	becameArchived became = "archived"
	becameDeleted  became = "deleted"
	becameOther    became = "other" // it is in use, but nobody can confirm a balance of it
)

type fate struct {
	became became
	name   string
}

func (p *page) fateOf(ctx context.Context, accountID string) *design.Data[fate] {
	return design.ReadBy(ctx, func(*rx.Track) string { return accountID }, func(ctx context.Context, accountID string) (fate, error) {
		d, err := p.area.Details(ctx, accountID, 1)
		switch {
		case errors.Is(err, kernel.ErrNotFound):
			return fate{became: becameDeleted}, nil
		case err != nil:
			return fate{}, err
		case d.Archived:
			return fate{becameArchived, d.Name}, nil
		}
		return fate{becameOther, d.Name}, nil
	})
}

// notConfirmed takes the place of the form for a balance that cannot be confirmed, and leads on.
func (p *page) notConfirmed(ctx context.Context, accountID string) h.Node {
	return design.Load(ctx, design.LoadOpts[fate]{Data: p.fateOf(ctx, accountID), View: func(ctx context.Context, now rx.Getter[fate]) h.Node {
		return h.Key(now, func(ctx context.Context, f fate) h.Node {
			account := design.Named("account", accountName(ctx, f.name))
			said := widgets.EmptyOpts{Compact: true, HeadingLevel: 3, Actions: []widgets.Action{{ID: "close", Label: kit.Msg("web.gone.close"), Variant: kit.Secondary, OnClick: p.close}}}
			first := func(action widgets.Action) { said.Actions = append([]widgets.Action{action}, said.Actions...) }
			switch f.became {
			case becameDeleted:
				return design.Gone(ctx, p.close)
			case becameArchived:
				said.Title, said.Text = kit.Msg("web.accounts.check.archived", account), kit.Msg("web.accounts.check.archived.text")
				first(widgets.Action{ID: "restore", Label: kit.Msg("web.accounts.restore"), OnClick: func() { p.setArchived(accountID, false) }})
			default:
				said.Title = kit.Msg("web.accounts.check.cannot", account)
				first(p.inPlace(panel{verb: openVerb, id: accountID}, widgets.Action{ID: "show", Label: kit.Msg("web.accounts.held.open", account)}))
			}
			return design.EmptyState(ctx, said)
		})
	}})
}

// leftOver is a line whose account has no balance to confirm any more, with the amount that somebody had typed there.
// It stays until they decide about it. When the account is back, so is the line.
func (l *line) leftOver(ctx context.Context) h.Node {
	p, now := l.round.page, l.round.page.fateOf(ctx, l.id)
	return h.If(now.Ready, func(ctx context.Context) h.Node {
		return widgets.Stack(ctx, widgets.StackOpts{Gap: widgets.GapSM, Items: []func(context.Context) h.Node{
			func(ctx context.Context) h.Node {
				return quiet(func(t *rx.Track) string {
					f, _ := now.Get(t)
					return i18n.T(ctx, "web.accounts.check.left."+string(f.became), design.Named("account", accountName(ctx, l.name)), i18n.Str("typed", l.field.text.Get(t)))
				})
			},
			func(ctx context.Context) h.Node {
				return widgets.Stack(ctx, widgets.StackOpts{Row: true, Wrap: true, Gap: widgets.GapSM, JustifyContent: widgets.JustifyEnd, Items: []func(context.Context) h.Node{
					func(context.Context) h.Node {
						return h.If(func(t *rx.Track) bool { f, _ := now.Get(t); return f.became == becameArchived }, func(ctx context.Context) h.Node {
							return design.Button(ctx, kit.ButtonOpts{
								Common: kit.Common{ID: "restore-" + l.id, Size: kit.SizeSm, AriaLabel: kit.Msg("web.accounts.check.restoreOf", design.Named("account", accountName(ctx, l.name)))},
								Label:  kit.Msg("web.accounts.restore"), Variant: kit.Secondary, OnClick: func() { p.setArchived(l.id, false) },
							})
						})
					},
					func(ctx context.Context) h.Node {
						return design.Button(ctx, kit.ButtonOpts{
							Common: kit.Common{ID: "discard-" + l.id, Size: kit.SizeSm, AriaLabel: kit.Msg("web.accounts.check.discardOf", design.Named("account", accountName(ctx, l.name)))},
							Label:  kit.Msg("web.accounts.check.discard"), Variant: kit.Ghost, OnClick: func() { l.field.set("") },
						})
					},
				}})
			},
		}})
	})
}
