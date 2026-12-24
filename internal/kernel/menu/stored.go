// SPDX-License-Identifier: MIT

package menu

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/apppages"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/pages"
)

// menuKey and the ID of a member name the menu that is stored for them.
const menuKey = "cashflux:nav-menu:"

// madeGroup is the group of the pages that somebody made in Studio.
const madeGroup = "own"

// stored is a menu as it is kept. Only what somebody changed counts: a page that is not in it, because it is
// new, stands last in the group that CashFlux has it in.
type stored struct {
	Groups []storedGroup `json:"groups,omitempty"`
	// Favourites are entries by their place.
	Favourites []Place `json:"favourites,omitempty"`
}

type storedGroup struct {
	ID        string        `json:"id"`
	Name      string        `json:"name,omitempty"`
	Own       bool          `json:"own,omitempty"`
	Hidden    bool          `json:"hidden,omitempty"`
	Favourite bool          `json:"favourite,omitempty"`
	Layout    Layout        `json:"layout,omitempty"`
	Entries   []storedEntry `json:"entries,omitempty"`
}

// storedEntry is a page by its ID, or an address with a name.
type storedEntry struct {
	ID      string `json:"id"`
	Name    string `json:"name,omitempty"`
	Address string `json:"address,omitempty"`
	Hidden  bool   `json:"hidden,omitempty"`
}

// known are the pages there are now.
type known struct {
	groups []storedGroup // as CashFlux has them
	pages  map[string]Entry
	order  []string
}

// Standard is the menu as CashFlux has it, without the pages that people made. It needs no household, so the
// menu can be drawn before one is read.
func Standard() []Group {
	groups := apppages.Groups()
	out := make([]Group, len(groups))
	for i, group := range groups {
		out[i] = Group{ID: group.ID, Entries: make([]Entry, len(group.Pages))}
		for j, page := range group.Pages {
			out[i].Entries[j] = Entry{ID: page.ID, Group: group.ID, Address: page.Path, Page: true}
		}
	}
	return out
}

func readKnown(r kernel.Reader) (known, error) {
	out := known{pages: map[string]Entry{}}
	add := func(group *storedGroup, page Entry) {
		page.Page = true
		out.pages[page.ID], out.order = page, append(out.order, page.ID)
		group.Entries = append(group.Entries, storedEntry{ID: page.ID})
	}
	made, err := kernel.List(r, kernel.CustomPages)
	if err != nil {
		return out, err
	}
	for i, group := range apppages.Groups() {
		if i == len(apppages.Groups())-1 { // before the pages that set up the app
			own := storedGroup{ID: madeGroup}
			for _, page := range pages.Visible(made) {
				add(&own, Entry{ID: "own-" + page.ID, Name: page.Name, Address: "/p/" + page.Slug, Made: true})
			}
			out.groups = append(out.groups, own)
		}
		next := storedGroup{ID: group.ID}
		for _, page := range group.Pages {
			add(&next, Entry{ID: page.ID, Address: page.Path})
		}
		out.groups = append(out.groups, next)
	}
	return out, nil
}

func read(r kernel.Reader, memberID string) (stored, error) {
	var out stored
	raw, there, err := kernel.Value(r, kernel.Values, menuKey+memberID)
	if err != nil || !there || strings.TrimSpace(raw) == "" {
		return out, err
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return out, fmt.Errorf("menu: read the menu: %w", err)
	}
	return out, nil
}

// write keeps a menu, or nothing when it is as CashFlux has it.
func (s stored) write(tx *kernel.Tx, memberID string, k known) error {
	if s.standard(k) {
		return kernel.ClearValue(tx, kernel.Values, menuKey+memberID)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("menu: write the menu: %w", err)
	}
	return kernel.SetValue(tx, kernel.Values, menuKey+memberID, string(raw))
}

func (s stored) standard(k known) bool {
	return len(s.Favourites) == 0 && reflect.DeepEqual(s.Groups, k.groups)
}

// complete returns the menu with all pages there are now and none that is gone.
func (s stored) complete(k known) stored {
	out := stored{}
	placed, groups := map[string]bool{}, map[string]bool{}
	for _, group := range s.Groups {
		standard := slices.IndexFunc(k.groups, func(g storedGroup) bool { return g.ID == group.ID })
		if groups[group.ID] || standard < 0 && !group.Own {
			continue
		}
		groups[group.ID] = true
		group.Entries = slices.DeleteFunc(slices.Clone(group.Entries), func(e storedEntry) bool {
			_, there := k.pages[e.ID]
			if group.Own {
				return !there && e.Address == ""
			}
			again := placed[e.ID]
			placed[e.ID] = true
			return again || !slices.ContainsFunc(k.groups[standard].Entries, func(page storedEntry) bool { return page.ID == e.ID })
		})
		out.Groups = append(out.Groups, group)
	}
	for _, standard := range k.groups {
		at := out.group(standard.ID)
		if at == nil {
			out.Groups = append(out.Groups, storedGroup{ID: standard.ID})
			at = &out.Groups[len(out.Groups)-1]
		}
		for _, page := range standard.Entries {
			if !placed[page.ID] {
				at.Entries = append(at.Entries, page)
			}
		}
	}
	out.Favourites = slices.DeleteFunc(slices.Clone(s.Favourites), func(at Place) bool { return out.entry(at) == nil })
	return out
}

func (s *stored) group(id string) *storedGroup {
	for i := range s.Groups {
		if s.Groups[i].ID == id {
			return &s.Groups[i]
		}
	}
	return nil
}

func (s *stored) entry(at Place) *storedEntry {
	group := s.group(at.Group)
	if group == nil {
		return nil
	}
	for i := range group.Entries {
		if group.Entries[i].ID == at.Entry {
			return &group.Entries[i]
		}
	}
	return nil
}
