// SPDX-License-Identifier: MIT

package studio

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/made"
	"github.com/monstercameron/CashFlux/internal/tiles"
)

func (s service) Form(ctx context.Context, seed Seed) (Form, error) {
	form, err := ask(ctx, s, "", func(m *moment) (Form, error) {
		var out Form
		var err error
		if seed.TileID != "" {
			tile, err := m.saved(seed.TileID)
			if err != nil {
				return out, err
			}
			out.Draft = fromTile(tile)
			out.Draft.Places = m.made.Boards(tile.ID)
			if out.Stamp, err = editStampOf(tile, out.Draft.Places); err != nil {
				return out, err
			}
		} else if out.Draft, err = m.start(seed); err != nil {
			return out, err
		}
		return out, m.choices(&out)
	})
	form.CanEdit = s.k.Allows(kernel.EditRecords)
	return form, err
}

// stampOf covers what a tile shows and its title.
func stampOf(t tiles.Tile) (kernel.Stamp, error) {
	return made.StampOf(struct {
		Title string
		Tile  tiles.Tile
	}{t.Title, t})
}

// editStampOf covers what a tile shows, its title, and the sorted set of boards it stands on (not
// its order or width on those boards).
func editStampOf(t tiles.Tile, places []string) (kernel.Stamp, error) {
	boards := slices.Compact(slices.Sorted(slices.Values(places)))
	return made.StampOf(struct {
		Title  string
		Tile   tiles.Tile
		Places []string
	}{t.Title, t, boards})
}

// start returns a new tile.
func (m *moment) start(seed Seed) (Draft, error) {
	out, err := m.startFrom(seed.From)
	if err != nil {
		return Draft{}, err
	}
	out.ID = "us:" + kernel.NewID()
	if name := strings.TrimSpace(seed.Figure); name != "" {
		if !m.exists(name) {
			return Draft{}, fmt.Errorf("studio: figure %q: %w", name, kernel.ErrNotFound)
		}
		out.Kind, out.Lines = Figure, []Line{{Formula: name, Shown: m.shownAs(name)}}
	}
	if seed.PlaceID != "" {
		if !m.isBoard(seed.PlaceID) {
			return Draft{}, missingBoard(seed.PlaceID)
		}
		out.Places = []string{seed.PlaceID}
	}
	return out, nil
}

func (m *moment) startFrom(from string) (Draft, error) {
	blank := Draft{
		Kind: Kind(cmp.Or(from, string(Figure))), Time: OnPage, Width: Half, Lines: []Line{{Shown: Number}},
		List: List{Of: Transactions, Rows: 5}, Chart: ChartOf{Over: Spending, Months: 6},
	}
	switch blank.Kind {
	case Figure, Records, Chart, Note, Picture, Table:
		return blank, nil
	case Steps:
		return Draft{Kind: Steps, Time: OnPage, Width: Half, Steps: []Step{{ID: "s1", Kind: Take, Of: Transactions}, {ID: "s2", Kind: Show, As: Records, List: List{Rows: 5}}}}, nil
	}
	if ready, ok, err := m.readyTile(from); ok || err != nil {
		return ready, err
	}
	tile, err := m.saved(from)
	if err != nil {
		return Draft{}, err
	}
	return copied(fromTile(tile)), nil
}

// copied returns a draft whose steps of earlier versions say which tile they come from. Commands take
// them from there.
func copied(d Draft) Draft {
	long := map[string]string{}
	for _, step := range d.Steps {
		if step.Kind == Former {
			long[step.ID] = d.ID + "/" + step.ID
		}
	}
	for i := range d.Steps {
		step := &d.Steps[i]
		step.ID = cmp.Or(long[step.ID], step.ID)
		step.From = slices.Clone(step.From)
		for n, id := range step.From {
			step.From[n] = cmp.Or(long[id], id)
		}
	}
	return d
}

// exists reports whether a figure has a name.
func (m *moment) exists(name string) bool {
	_, own := m.own[name]
	return own || m.builtIn[name].Name != ""
}

// isBoard reports whether tiles can stand on a board.
func (m *moment) isBoard(id string) bool {
	_, ok := m.made.Page(id)
	return ok || id == HomeID
}

func missingBoard(id string) error { return fmt.Errorf("studio: board %q: %w", id, kernel.ErrNotFound) }

// choices fills in what the fields can choose from.
func (m *moment) choices(form *Form) error {
	d := m.records.Data
	form.Places = []Place{{ID: HomeID}}
	for _, page := range m.made.Pages {
		form.Places = append(form.Places, Place{ID: page.ID, Name: page.Name})
	}
	for _, account := range d.Accounts {
		if !account.Archived || form.Draft.names(account.ID) {
			form.Accounts = append(form.Accounts, Choice{ID: account.ID, Name: account.Name})
		}
	}
	for _, flat := range categorytree.Flatten(d.Categories) {
		form.Categories = append(form.Categories, Choice{ID: flat.Category.ID, Name: flat.Category.Name})
	}
	for _, member := range d.Members {
		form.Members = append(form.Members, Choice{ID: member.ID, Name: member.Name})
	}
	files, err := kernel.List(m.r, kernel.Artifacts)
	if err != nil {
		return err
	}
	for _, file := range files {
		picture := file.Kind == artifacts.KindImage
		if picture || !artifacts.IsBinaryKind(file.Kind) {
			form.Files = append(form.Files, File{ID: file.ID, Name: file.Name, Picture: picture})
		}
		if file.ID == form.Draft.File.ID {
			form.Draft.File.Name, form.Draft.File.Picture = file.Name, picture
		}
	}
	slices.SortFunc(form.Files, func(a, b File) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	form.Tags = tags(d.Transactions)
	for _, field := range d.CustomDefs {
		if field.EntityType == "transaction" {
			form.Fields = append(form.Fields, Field{Key: field.Key, Label: field.Label, Values: values(d.Transactions, field)})
		}
	}
	for _, name := range m.byTitle() {
		form.Figures = append(form.Figures, Choice{ID: name, Name: m.own[name].Title, Label: m.label(name)})
	}
	return nil
}

// names reports whether a draft is limited to an account.
func (d Draft) names(id string) bool {
	return d.List.AccountID == id || slices.ContainsFunc(d.Steps, func(s Step) bool { return s.List.AccountID == id })
}

// tags returns the tags that are in use, each in the way it was first written.
func tags(transactions []domain.Transaction) []string {
	seen := map[string]string{}
	for _, t := range transactions {
		for _, tag := range domain.PersonTags(t.Tags) {
			tag = strings.TrimSpace(tag)
			if key := strings.ToLower(tag); key != "" && seen[key] == "" {
				seen[key] = tag
			}
		}
	}
	return sorted(seen)
}

// values returns what is filled in in a field.
func values(transactions []domain.Transaction, field customfields.Def) []string {
	seen := map[string]string{}
	for _, t := range transactions {
		if value := fieldValue(t, field.Key); value != "" {
			seen[value] = value
		}
	}
	return sorted(seen)
}

// sorted returns the values of a map by their keys.
func sorted(values map[string]string) []string {
	var out []string
	for _, key := range slices.Sorted(maps.Keys(values)) {
		out = append(out, values[key])
	}
	return out
}
