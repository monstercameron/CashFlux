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
				out := design.HeldSide{Says: i18n.T(ctx, "web.accounts.held."+word+whose(s(t)), i18n.Str("amount", design.AmountText(total.Amount)))}
				for _, share := range drawn(shares) {
					out.Parts = append(out.Parts, design.HeldPart{ID: share.AccountID, Name: share.Name, Amount: share.Amount, Note: portion(ctx, word+whose(s(t)), share), Doubt: share.Old})
				}
				return out
			}
		}
		return design.Showpiece(ctx, design.ShowpieceOpts{
			ID: "held", Pointed: p.pointed, TitleTells: true,
			Title: kit.Fn(func(t *rx.Track) string { return largest(ctx, s(t)) }),
			Picture: design.HeldPicture(design.HeldOpts{
				Owned: side("own", func(now sheet) ([]accounts.Share, kernel.Total) { return now.Own, now.Opening.Owned }),
				Owed:  side("owe", func(now sheet) ([]accounts.Share, kernel.Total) { return now.Owe, now.Opening.Owed }),
			}),
			Choose: func(id string) { p.open(panel{verb: openVerb, id: id}) },
			ChooseLabel: kit.Fn(func(t *rx.Track) string {
				return i18n.T(ctx, "web.accounts.held.open", design.Named("account", readOut(s(t), p.pointed.Get(t)).Name))
			}),
			Note: func(t *rx.Track) []design.Sentence { return legend(ctx, s(t)) },
		})
	})
}

// whose ends the keys of texts that speak of "you": with one member chosen the page is not about the person who
// reads it, and it lists what is shared as well, so those texts name nobody.
func whose(s sheet) string {
	if s.look.member == "" {
		return ""
	}
	return ".member"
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
	return i18n.T(ctx, key+word+whose(s), design.Named("account", shares[0].Name), i18n.Str("percent", strconv.Itoa(shares[0].Percent)))
}

// readOut is the account the picture speaks of: the one that is pointed at, or the one its title is about.
func readOut(s sheet, pointed string) accounts.Share {
	all := slices.Concat(drawn(s.Own), drawn(s.Owe))
	if i := slices.IndexFunc(all, func(share accounts.Share) bool { return share.AccountID == pointed }); i >= 0 {
		return all[i]
	}
	if len(all) == 0 {
		return accounts.Share{}
	}
	return all[0]
}

func portion(ctx context.Context, word string, share accounts.Share) string {
	part := i18n.T(ctx, "web.accounts.held.part."+word, i18n.Str("percent", strconv.Itoa(share.Percent)))
	if share.Percent == 0 {
		part = i18n.T(ctx, "web.accounts.held.little."+word)
	}
	if share.Old {
		return i18n.T(ctx, "web.accounts.held.old", i18n.Str("part", part))
	}
	return part
}

// maxNamed is how many accounts a line under the picture names. The lists below name them all.
const maxNamed = 3

// legend says which balances are striped, and which accounts are missing in the picture and why.
func legend(ctx context.Context, s sheet) []design.Sentence {
	var doubtful, rateless []string
	for _, share := range slices.Concat(s.Own, s.Owe) {
		switch {
		case share.NoRate:
			rateless = append(rateless, share.Name)
		case share.Old:
			doubtful = append(doubtful, share.Name)
		}
	}
	var out []design.Sentence
	switch {
	case len(doubtful) > maxNamed:
		out = append(out, design.Say("web.accounts.held.doubts"))
	case len(doubtful) > 0:
		out = append(out, design.Say("web.accounts.held.doubt", design.Word("accounts", design.Listed(ctx, doubtful))))
	}
	noRate := "noRate"
	if s.saysRates(ctx) {
		noRate += ".short"
	}
	for _, missing := range []struct {
		key   string
		names []string
	}{{noRate, rateless}, {"leftOut", s.Opening.LeftOut}} {
		if len(missing.names) > 0 {
			out = append(out, design.Say("web.accounts.held."+missing.key, design.Word("accounts", design.Listed(ctx, missing.names))))
		}
	}
	return out
}
