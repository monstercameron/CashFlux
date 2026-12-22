// SPDX-License-Identifier: MIT

package accounts

import (
	"context"
	"slices"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// held is the picture of the page: what is owned and what is owed as two bars, each made of its
// accounts. One account alone needs no picture.
func (p *page) held(s rx.Getter[sheet]) h.Node {
	return h.If(func(t *rx.Track) bool { return len(drawn(s(t).Own))+len(drawn(s(t).Owe)) > 1 }, func(ctx context.Context) h.Node {
		side := func(word string, pick func(sheet) ([]accounts.Share, kernel.Total)) rx.Getter[design.HeldSide] {
			return func(t *rx.Track) design.HeldSide {
				shares, total := pick(s(t))
				out := design.HeldSide{Says: i18n.T(ctx, "web.accounts.held."+word, i18n.Str("amount", design.AmountText(total.Amount)))}
				for _, share := range drawn(shares) {
					out.Parts = append(out.Parts, design.HeldPart{ID: share.AccountID, Name: share.Name, Amount: share.Amount, Note: portion(ctx, word, share)})
				}
				return out
			}
		}
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "held", Pointed: p.pointed,
			Title: kit.Fn(func(t *rx.Track) string { return largest(ctx, s(t)) }),
			Picture: design.HeldPicture(design.HeldOpts{
				Owned: side("own", func(now sheet) ([]accounts.Share, kernel.Total) { return now.Own, now.Opening.Owned }),
				Owed:  side("owe", func(now sheet) ([]accounts.Share, kernel.Total) { return now.Owe, now.Opening.Owed }),
			}),
			Choose:      func(id string) { p.open(panel{verb: openVerb, id: id}) },
			ChooseLabel: kit.Msg("web.accounts.held.open"),
			Note:        func(t *rx.Track) []design.Sentence { return notDrawn(ctx, s(t)) },
		})
	})
}

// drawn are the shares that can be compared. Those without an exchange rate are at the end.
func drawn(shares []accounts.Share) []accounts.Share {
	if i := slices.IndexFunc(shares, func(share accounts.Share) bool { return share.NoRate }); i >= 0 {
		return shares[:i]
	}
	return shares
}

// largest is the message of the picture: the account that matters most.
func largest(ctx context.Context, s sheet) string {
	word, shares := "own", drawn(s.Own)
	if len(shares) == 0 {
		word, shares = "owe", drawn(s.Owe)
	}
	if len(shares) == 0 {
		return ""
	}
	key := "web.accounts.held.most."
	if len(shares) == 1 {
		key = "web.accounts.held.all."
	}
	return i18n.T(ctx, key+word, i18n.Str("account", shares[0].Name), i18n.Str("percent", strconv.Itoa(shares[0].Percent)))
}

func portion(ctx context.Context, word string, share accounts.Share) string {
	if share.Percent == 0 {
		return i18n.T(ctx, "web.accounts.held.little."+word)
	}
	return i18n.T(ctx, "web.accounts.held.part."+word, i18n.Str("percent", strconv.Itoa(share.Percent)))
}

// notDrawn names the accounts that are missing in the picture, and why.
func notDrawn(ctx context.Context, s sheet) []design.Sentence {
	var rateless []string
	for _, share := range slices.Concat(s.Own, s.Owe) {
		if share.NoRate {
			rateless = append(rateless, share.Name)
		}
	}
	var out []design.Sentence
	for _, missing := range []struct {
		key   string
		names []string
	}{{"noRate", rateless}, {"leftOut", s.Opening.LeftOut}} {
		if len(missing.names) > 0 {
			out = append(out, design.Say("web.accounts.held."+missing.key, design.Word("accounts", listed(ctx, missing.names))))
		}
	}
	return out
}

// course is how a balance moved, for the small line of its row.
func course(past []accounts.DayBalance) []design.DayAmount {
	out := make([]design.DayAmount, len(past))
	for i, day := range past {
		out[i] = design.DayAmount(day)
	}
	return out
}
