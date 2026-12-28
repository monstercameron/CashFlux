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

// Standard is the menu as CashFlux has it. It needs no household, so the menu can be drawn before one is read,
// and the group of the pages that people made is empty.
func Standard() []Group {
	groups := apppages.Groups()
	out := make([]Group, len(groups))
	for i, group := range groups {
		out[i].ID = group.ID
		for _, page := range group.Pages {
			out[i].Entries = append(out[i].Entries, Entry{ID: page.ID, Group: group.ID, Address: page.Path, Page: true})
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
	for _, group := range apppages.Groups() {
		next := storedGroup{ID: group.ID}
		if group.ID == apppages.Made {
			for _, page := range pages.Visible(made) {
				add(&next, Entry{ID: "own-" + page.ID, Name: page.Name, Address: "/p/" + page.Slug, Made: true})
			}
		}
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

// moved gives the pages that CashFlux has in another group now to that group. A page that somebody hid, alone or
// with its whole group, stays hidden, and one that was marked stays marked.
func (s stored) moved(k known) (stored, map[string]bool) {
	home, hidden := map[string]string{}, map[string]bool{}
	for _, group := range k.groups {
		for _, page := range group.Entries {
			home[page.ID] = group.ID
		}
	}
	out := stored{Groups: slices.Clone(s.Groups), Favourites: slices.Clone(s.Favourites)}
	for i, group := range out.Groups {
		if group.Own {
			continue
		}
		out.Groups[i].Entries = slices.DeleteFunc(slices.Clone(group.Entries), func(e storedEntry) bool {
			now, page := home[e.ID]
			if !page || now == group.ID {
				return false
			}
			hidden[e.ID] = e.Hidden || group.Hidden
			if at := slices.Index(out.Favourites, Place{group.ID, e.ID}); at >= 0 {
				out.Favourites[at].Group = now
			}
			return true
		})
	}
	return out, hidden
}

// add puts a group that CashFlux has and the menu lacks before the next one of CashFlux that the menu has.
func (s *stored) add(id string, k known) *storedGroup {
	from := slices.IndexFunc(k.groups, func(g storedGroup) bool { return g.ID == id })
	at := len(s.Groups)
	for _, next := range k.groups[from+1:] {
		if found := slices.IndexFunc(s.Groups, func(g storedGroup) bool { return g.ID == next.ID }); found >= 0 {
			at = found
			break
		}
	}
	s.Groups = slices.Insert(s.Groups, at, storedGroup{ID: id})
	return &s.Groups[at]
}

// complete returns the menu with all pages there are now and none that is gone.
func (s stored) complete(k known) stored {
	s, hidden := s.moved(k)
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
			at = out.add(standard.ID, k)
		}
		for _, page := range standard.Entries {
			if !placed[page.ID] {
				page.Hidden = hidden[page.ID]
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
