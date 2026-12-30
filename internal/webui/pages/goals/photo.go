// SPDX-License-Identifier: MIT

package goals

import (
	"context"
	"errors"
	"path"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/validate"

	"github.com/monstercameron/GoWebFrameWidgets/ds"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/stopgap"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// ReadPhoto reads a file the household keeps.
type ReadPhoto func(ctx context.Context, fileID string) (design.PickedFile, error)

// photoSide is how many pixels the longer side of a photo keeps. The drawer is never wider on a screen
// with two pixels to the point.
const photoSide = 1280

// photo shows the photo of a goal, and what it is of to those who do not see it.
func (p *page) photo(ctx context.Context, now rx.Getter[goals.Goal]) h.Node {
	return h.Key(func(t *rx.Track) string { return now(t).PhotoID }, func(ctx context.Context, fileID string) h.Node {
		if fileID == "" {
			return h.Fragment()
		}
		return design.Photo(ctx, design.PhotoOpts{
			ID: fileID, Load: p.read, Wide: true, Name: kit.Fn(func(t *rx.Track) string { return photoText(ctx, now(t)) }),
			Else: func(ctx context.Context) h.Node {
				return h.P(ds.Muted, kit.Msg("web.goals.photo.gone").Node(ctx), h.T(" "),
					kit.Link(ctx, kit.LinkOpts{Label: kit.Msg("web.goals.photo.file"), Href: linkTo("/artifacts", design.OpenKey, fileID)}))
			},
		})
	})
}

func photoText(ctx context.Context, g goals.Goal) string {
	if g.PhotoText != "" {
		return g.PhotoText
	}
	return i18n.T(ctx, "web.goals.photo.of", with("goal", g.Name))
}

// words describe a photo.
type words struct{ Text string }

// photographing adds a photo to a goal or puts another in its place. It stays open afterwards, for a
// second try and for the words.
func (p *page) photographing(ctx context.Context, open record) h.Node {
	follow, id := p.follow(ctx), open.goal.ID
	now := func(t *rx.Track) goals.Goal { return follow(t).goal }
	return h.Div(ds.ColStack,
		p.photo(ctx, now),
		design.PickFiles(ctx, design.PickFilesOpts{
			Label: kit.Msg("web.goals.photo.drop"), Accept: "image/*", Done: kit.Msg("web.goals.photo.saved"),
			Add: func(ctx context.Context, fileID string, file design.PickedFile) (kernel.Receipt, error) {
				small, err := smallPhoto(ctx, file)
				if err != nil {
					return kernel.Receipt{}, err
				}
				small.FileID = fileID
				return p.area.AddPhoto(ctx, id, small)
			},
		}),
		h.P(ds.Muted, kit.Msg("web.goals.photo.kept").Node(ctx)),
		h.If(func(t *rx.Track) bool { return now(t).PhotoID != "" }, func(ctx context.Context) h.Node { return p.describing(ctx, now) }),
		h.Div(design.Button(ctx, kit.ButtonOpts{Common: kit.Common{ID: "photo-done"}, Label: kit.Msg("web.goals.photo.done"), Variant: kit.Secondary, OnClick: p.done(ctx, open.panel)})))
}

// describing takes the words for a photo. They are optional: without them it is the photo of the goal.
func (p *page) describing(ctx context.Context, now rx.Getter[goals.Goal]) h.Node {
	id := now(rx.Untracked()).ID
	return design.Worksheet(ctx, design.WorksheetOpts[words]{
		Saved: func(t *rx.Track) words { return words{now(t).PhotoText} },
		Fields: func(m *validate.TypedForm[words]) []widgets.FormField[words] {
			return []widgets.FormField[words]{design.TextInput(m,
				widgets.Field{Name: "words", Label: kit.Msg("web.goals.photo.words"), Help: kit.Msg("web.goals.photo.wordsHelp")},
				func(d words) string { return d.Text }, func(d *words, v string) { d.Text = v })}
		},
		Save: func(ctx context.Context, d words) (kernel.Receipt, error) {
			return p.area.SetPhotoText(ctx, id, strings.TrimSpace(d.Text))
		},
		SaveLabel: kit.Msg("web.goals.photo.keepWords"), Done: kit.Msg("web.goals.photo.wordsKept"),
	})
}

// smallPhoto makes a photo small enough to keep, and says in the words of the kernel why it cannot.
func smallPhoto(ctx context.Context, file design.PickedFile) (goals.Photo, error) {
	data, err := stopgap.SmallerPicture(ctx, file.Data, photoSide)
	refused := func(code string, args ...any) error {
		return &kernel.InvalidError{Problems: []kernel.Problem{{Field: "photo", Code: code, Args: args}}}
	}
	switch {
	case errors.Is(err, stopgap.ErrPictureTooLarge):
		return goals.Photo{}, refused(goals.ProblemPhotoLarge, stopgap.MaxPicture/1_000_000)
	case errors.Is(err, stopgap.ErrPicture):
		return goals.Photo{}, refused(goals.ProblemPhoto)
	case err != nil:
		return goals.Photo{}, err
	}
	name := strings.TrimSuffix(file.Name, path.Ext(file.Name)) + ".jpg"
	return goals.Photo{Name: name, MIME: "image/jpeg", Data: data}, nil
}

func (p *page) dropPhoto(g goals.Goal) {
	p.run(func(ctx context.Context) (kernel.Receipt, error) { return p.area.SetPhoto(ctx, g.ID, "") }, kit.Msg("web.goals.photo.removed"))
}
