// SPDX-License-Identifier: MIT

package categories

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/kernelread/caticon"
)

// spentOn names this feature in the AI cost record.
const spentOn = "category_icons"

// asked holds the job and the categories it proposes glyphs for.
type asked struct {
	aidesk.Job
	targets []target
}

type target struct {
	id, name, oldIcon string
	stamp             kernel.Stamp
}

func (a asked) what(terms aidesk.Terms) string {
	sum := sha256.New()
	for _, part := range append([]string{
		string(a.Kind), a.Instruction, a.Texts, string(a.Schema),
		string(terms.To), terms.Service, string(terms.Through),
	}, a.Lines...) {
		sum.Write([]byte(part))
		sum.Write([]byte{0})
	}
	return hex.EncodeToString(sum.Sum(nil))
}

// asking collects only categories whose icon no person chose. Empty ids covers all such categories.
func (b *books) asking(ids []string) (asked, error) {
	filter := len(ids) > 0
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	var out asked
	for _, id := range b.listed() {
		if filter && !wanted[id] {
			continue
		}
		if len(out.targets) >= aidesk.MostLines {
			break
		}
		c := b.byID[id]
		if caticon.Clean(c.Icon) != "" {
			continue // Never propose for a hand-chosen glyph.
		}
		name := strings.TrimSpace(c.Name)
		if name == "" {
			continue
		}
		stamp, err := kernel.StampOf(b.r, kernel.Categories, id)
		if err != nil {
			return asked{}, err
		}
		icon, _ := b.icon(id)
		out.targets = append(out.targets, target{id: id, name: c.Name, oldIcon: icon, stamp: stamp})
	}
	if len(out.targets) == 0 {
		return out, nil
	}
	lines := make([]string, len(out.targets))
	for i, t := range out.targets {
		lines[i] = t.name
	}
	job, err := aidesk.PickCategories(lines, caticon.Words())
	if err != nil {
		return asked{}, err
	}
	job.For = spentOn
	out.Job = job
	return out, nil
}

// canAsk reports whether an AI service is set up for proposing category glyphs.
func (s service) canAsk(ctx context.Context) bool {
	if s.desk == nil {
		return false
	}
	job, err := aidesk.PickCategories([]string{"Sample"}, caticon.Words())
	if err != nil {
		return false
	}
	terms, err := s.desk.Terms(ctx, job)
	return err == nil && terms.Blocked != BlockedOff && terms.Blocked != BlockedKey
}

func (s service) OfferIcons(ctx context.Context, ids []string) (Offer, error) {
	a, err := query(ctx, s, func(b *books) (asked, error) { return b.asking(ids) })
	if err != nil {
		return Offer{}, err
	}
	out := Offer{Lines: len(a.targets), Names: slices.Clone(a.Lines)}
	if len(a.targets) == 0 {
		return out, nil
	}
	terms, err := s.desk.Terms(ctx, a.Job)
	if err != nil {
		return Offer{}, err
	}
	out.Service, out.Through, out.Cost, out.Blocked = terms.Service, terms.Through, terms.Cost, terms.Blocked
	if out.Blocked == "" {
		out.Agreed = Agreed(s.agreed.Offer(a.what(terms), s.k.Now()))
	}
	return out, nil
}

func (s service) ProposeIcons(ctx context.Context, ids []string, agreed Agreed) ([]IconProposal, error) {
	if !s.k.Allows(kernel.EditRecords) {
		return nil, s.k.Actor().Refusal()
	}
	what, ok := s.agreed.Use(string(agreed), s.k.Now())
	if !ok {
		return nil, refuse("", ProblemAgreed)
	}
	a, err := query(ctx, s, func(b *books) (asked, error) { return b.asking(ids) })
	if err != nil {
		return nil, err
	}
	if len(a.targets) == 0 {
		return nil, refuse("", ProblemAgreed)
	}
	terms, err := s.desk.Terms(ctx, a.Job)
	if err != nil {
		return nil, err
	}
	if a.what(terms) != what {
		return nil, refuse("", ProblemAgreed)
	}
	answer, err := s.desk.Do(ctx, a.Job, terms)
	if err != nil {
		return nil, notProposed(ctx, err)
	}
	return proposalsFrom(a.targets, answer.Picks), nil
}

// proposalsFrom maps AI words back to glyph names, ignoring unknown words.
func proposalsFrom(targets []target, picks map[int]string) []IconProposal {
	var out []IconProposal
	for i, t := range targets {
		word, ok := picks[i]
		if !ok {
			continue
		}
		glyph, known := caticon.ByWord(word)
		if !known {
			continue // Ignore words not in the fixed list.
		}
		out = append(out, IconProposal{ID: t.id, Stamp: t.stamp, Name: t.name, OldIcon: t.oldIcon, NewIcon: glyph})
	}
	return out
}

// notProposed maps aidesk failures to categories problem codes.
func notProposed(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var refused *aidesk.Refused
	if errors.As(err, &refused) {
		return refuse("", whyBlocked(refused.Blocked))
	}
	for kind, code := range map[error]string{
		aidesk.ErrOffline: ProblemOffline, aidesk.ErrKey: ProblemKey, aidesk.ErrCredit: ProblemCredit,
		aidesk.ErrBusy: ProblemBusy, aidesk.ErrNotSent: ProblemSettings, aidesk.ErrStopped: ProblemSettings,
		aidesk.ErrModel: ProblemSettings, aidesk.ErrAnswer: ProblemAnswer,
	} {
		if errors.Is(err, kind) {
			return refuse("", code)
		}
	}
	if errors.Is(err, aidesk.ErrService) {
		return refuse("", ProblemService)
	}
	return err
}

func whyBlocked(b Blocked) string {
	switch b {
	case BlockedLimit:
		return ProblemLimit
	case BlockedCost:
		return ProblemCost
	case BlockedPrice:
		return ProblemPrice
	case BlockedOffline:
		return ProblemOffline
	case BlockedRefused:
		return ProblemKey
	}
	return ProblemSettings
}
