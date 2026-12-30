// SPDX-License-Identifier: MIT

package menu

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/plainname"
)

// limits are the most there may be, in characters and in number.
var limits = struct{ name, address, groups, entries int }{name: 40, address: 500, groups: 20, entries: 40}

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the menu area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) Menu(ctx context.Context) (Menu, error) {
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Menu, error) {
		k, err := readKnown(r)
		if err != nil {
			return Menu{}, err
		}
		kept, err := read(r, s.k.Actor().MemberID)
		if err != nil {
			return Menu{}, err
		}
		return kept.complete(k).menu(k), nil
	})
	out.CanEdit = s.k.Allows(kernel.EditOwn)
	return out, err
}

// menu is what the pages see.
func (s stored) menu(k known) Menu {
	out := Menu{Arranged: !s.standard(k)}
	for _, id := range k.order {
		out.Pages = append(out.Pages, k.pages[id])
	}
	for _, group := range s.Groups {
		g := Group{ID: group.ID, Name: group.Name, Own: group.Own, Hidden: group.Hidden, Favourite: group.Favourite, Layout: group.Layout}
		for _, e := range group.Entries {
			entry, page := k.pages[e.ID]
			if !page {
				entry = Entry{ID: e.ID, Name: e.Name, Address: e.Address}
			}
			entry.Group, entry.Hidden = group.ID, e.Hidden
			entry.Favourite = slices.Contains(s.Favourites, Place{group.ID, e.ID})
			if e.Hidden || group.Hidden {
				out.Hidden++
			}
			g.Entries = append(g.Entries, entry)
		}
		out.Groups = append(out.Groups, g)
	}
	for _, at := range s.Favourites {
		for _, group := range out.Groups {
			for _, entry := range group.Entries {
				if group.ID == at.Group && entry.ID == at.Entry {
					out.Favourites = append(out.Favourites, entry)
				}
			}
		}
	}
	slices.SortStableFunc(out.Groups, func(a, b Group) int {
		switch {
		case a.Favourite == b.Favourite:
			return 0
		case a.Favourite:
			return -1
		}
		return 1
	})
	return out
}

// do changes the menu of the member who is using the app.
func (s service) do(ctx context.Context, name string, change func(menu *stored, k known) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "menu." + name, Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		member := s.k.Actor().MemberID
		k, err := readKnown(tx)
		if err != nil {
			return err
		}
		kept, err := read(tx, member)
		if err != nil {
			return err
		}
		now := kept.complete(k)
		if err := change(&now, k); err != nil {
			return err
		}
		return now.write(tx, member, k)
	}})
}

// at changes a group, or the entry of it that at names.
func (s service) at(ctx context.Context, name string, at Place, group func(*stored, *storedGroup), entry func(*stored, *storedEntry)) (kernel.Receipt, error) {
	return s.do(ctx, name, func(menu *stored, _ known) error {
		if at.Entry != "" {
			found := menu.entry(at)
			if found == nil {
				return missing(at)
			}
			entry(menu, found)
			return nil
		}
		found := menu.group(at.Group)
		if found == nil {
			return missing(at)
		}
		group(menu, found)
		return nil
	})
}

func missing(at Place) error {
	return fmt.Errorf("menu: %q in %q: %w", at.Entry, at.Group, kernel.ErrNotFound)
}

func (s service) Hide(ctx context.Context, at Place, hidden bool) (kernel.Receipt, error) {
	return s.at(ctx, "hide", at, func(_ *stored, g *storedGroup) { g.Hidden = hidden }, func(_ *stored, e *storedEntry) { e.Hidden = hidden })
}

func (s service) ShowAll(ctx context.Context, groupID string) (kernel.Receipt, error) {
	return s.do(ctx, "showAll", func(menu *stored, _ known) error {
		if groupID != "" && menu.group(groupID) == nil {
			return missing(Place{Group: groupID})
		}
		for i := range menu.Groups {
			if groupID != "" && menu.Groups[i].ID != groupID {
				continue
			}
			menu.Groups[i].Hidden = false
			for j := range menu.Groups[i].Entries {
				menu.Groups[i].Entries[j].Hidden = false
			}
		}
		return nil
	})
}

func (s service) Favourite(ctx context.Context, at Place, on bool) (kernel.Receipt, error) {
	return s.at(ctx, "favourite", at, func(_ *stored, g *storedGroup) { g.Favourite = on }, func(menu *stored, _ *storedEntry) {
		if there := slices.Contains(menu.Favourites, at); on && !there {
			menu.Favourites = append(menu.Favourites, at)
		} else if !on {
			menu.Favourites = slices.DeleteFunc(menu.Favourites, func(other Place) bool { return other == at })
		}
	})
}

const favouritesGroup = "favourites"

func (s service) Move(ctx context.Context, at Place, neighbourID string) (kernel.Receipt, error) {
	return s.do(ctx, "move", func(menu *stored, _ known) error {
		if at.Group == favouritesGroup && menu.group(at.Group) == nil {
			return shift(menu.Favourites, func(p Place) string { return p.Group + "." + p.Entry }, at.Entry, neighbourID)
		}
		group := menu.group(at.Group)
		if group == nil {
			return missing(at)
		}
		if at.Entry == "" {
			// Favourites stand first, so a place among them is one of the list that people see.
			slices.SortStableFunc(menu.Groups, func(a, b storedGroup) int { return first(b.Favourite) - first(a.Favourite) })
			return shift(menu.Groups, func(g storedGroup) string { return g.ID }, at.Group, neighbourID)
		}
		return shift(group.Entries, func(e storedEntry) string { return e.ID }, at.Entry, neighbourID)
	})
}

func first(yes bool) int {
	if yes {
		return 1
	}
	return 0
}

// shift gives one element the place of another one and closes the gap it leaves.
func shift[T any](all []T, id func(T) string, moved, neighbour string) error {
	from := slices.IndexFunc(all, func(one T) bool { return id(one) == moved })
	to := slices.IndexFunc(all, func(one T) bool { return id(one) == neighbour })
	if from < 0 || to < 0 {
		return missing(Place{Entry: neighbour})
	}
	one := all[from]
	if from < to {
		copy(all[from:to], all[from+1:to+1])
	} else {
		copy(all[to+1:from+1], all[to:from])
	}
	all[to] = one
	return nil
}

func (s service) Arrange(ctx context.Context, groupID string, layout Layout) (kernel.Receipt, error) {
	return s.do(ctx, "arrange", func(menu *stored, _ known) error {
		group := menu.group(groupID)
		if group == nil {
			return missing(Place{Group: groupID})
		}
		if !slices.Contains(Layouts(), layout) {
			return &kernel.InvalidError{Problems: []kernel.Problem{{Field: "layout", Code: ProblemLayout}}}
		}
		group.Layout = layout
		return nil
	})
}

func (s service) AddGroup(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return s.do(ctx, "addGroup", func(menu *stored, k known) error {
		if draft.ID == "" {
			return kernel.ErrInvalid
		}
		if menu.group(draft.ID) != nil {
			return fmt.Errorf("menu: group %q: %w", draft.ID, kernel.ErrConflict)
		}
		group, err := draft.group(menu, k)
		if err != nil {
			return err
		}
		menu.Groups = slices.Insert(menu.Groups, 0, group)
		return nil
	})
}

func (s service) EditGroup(ctx context.Context, draft Draft) (kernel.Receipt, error) {
	return s.do(ctx, "editGroup", func(menu *stored, k known) error {
		before := menu.group(draft.ID)
		if before == nil || !before.Own {
			return missing(Place{Group: draft.ID})
		}
		group, err := draft.group(menu, k)
		if err != nil {
			return err
		}
		group.Hidden, group.Favourite = before.Hidden, before.Favourite
		for i, entry := range group.Entries {
			if old := menu.entry(Place{draft.ID, entry.ID}); old != nil {
				group.Entries[i].Hidden = old.Hidden
			}
		}
		*before = group
		return nil
	})
}

func (s service) RemoveGroup(ctx context.Context, groupID string) (kernel.Receipt, error) {
	return s.do(ctx, "removeGroup", func(menu *stored, _ known) error {
		if group := menu.group(groupID); group == nil || !group.Own {
			return missing(Place{Group: groupID})
		}
		menu.Groups = slices.DeleteFunc(menu.Groups, func(g storedGroup) bool { return g.ID == groupID })
		menu.Favourites = slices.DeleteFunc(menu.Favourites, func(at Place) bool { return at.Group == groupID })
		return nil
	})
}

func (s service) Reset(ctx context.Context) (kernel.Receipt, error) {
	return s.do(ctx, "reset", func(menu *stored, k known) error {
		*menu = stored{Groups: k.groups}
		return nil
	})
}

// group checks a draft and returns what is stored of it.
func (d Draft) group(menu *stored, k known) (storedGroup, error) {
	var problems kernel.Problems
	out := storedGroup{ID: d.ID, Name: strings.TrimSpace(plainname.Clean(d.Name)), Own: true, Layout: d.Layout}
	taken, own := false, 0
	for _, group := range menu.Groups {
		if group.Own && group.ID != d.ID {
			own++
			taken = taken || strings.EqualFold(group.Name, out.Name)
		}
	}
	switch {
	case !kernel.Seen(out.Name) || taken:
		problems.Add("name", ProblemName)
	case utf8.RuneCountInString(out.Name) > limits.name:
		problems.Add("name", ProblemLong, limits.name)
	}
	if own >= limits.groups {
		problems.Add("name", ProblemMany, limits.groups)
	}
	if !slices.Contains(Layouts(), d.Layout) {
		problems.Add("layout", ProblemLayout)
	}
	seen := map[string]bool{}
	for i, entry := range d.Entries {
		if seen[entry.ID] {
			continue
		}
		seen[entry.ID] = true
		if _, page := k.pages[entry.ID]; page {
			out.Entries = append(out.Entries, storedEntry{ID: entry.ID})
			continue
		}
		next := storedEntry{ID: entry.ID, Name: strings.TrimSpace(plainname.Clean(entry.Name)), Address: whole(strings.TrimSpace(entry.Address))}
		check(&problems, fmt.Sprintf("entries.%d.", i), next)
		out.Entries = append(out.Entries, next)
	}
	switch {
	case len(out.Entries) == 0:
		problems.Add("entries", ProblemEmpty)
	case len(out.Entries) > limits.entries:
		problems.Add("entries", ProblemMany, limits.entries)
	}
	return out, problems.Err()
}

func check(problems *kernel.Problems, field string, entry storedEntry) {
	switch {
	case !kernel.Seen(entry.Name):
		problems.Add(field+"name", ProblemName)
	case utf8.RuneCountInString(entry.Name) > limits.name:
		problems.Add(field+"name", ProblemLong, limits.name)
	}
	switch {
	case utf8.RuneCountInString(entry.Address) > limits.address:
		problems.Add(field+"address", ProblemLong, limits.address)
	case entry.ID == "" || !leads(entry.Address):
		problems.Add(field+"address", ProblemAddress)
	}
}

// whole completes the name of a site as people type it, such as bank.com.
func whole(address string) string {
	if strings.HasPrefix(address, "/") || strings.ContainsAny(address, ": \\") || !strings.Contains(address, ".") {
		return address
	}
	return "https://" + address
}

// leads reports whether an address is a path of the app or one of the web. Nothing else is let into a link: an
// address such as javascript: would run, and two slashes lead to another site.
func leads(address string) bool {
	at, err := url.Parse(address)
	if err != nil || strings.ContainsAny(address, "\\ \t\r\n") {
		return false
	}
	if at.Scheme == "" {
		return at.Host == "" && strings.HasPrefix(address, "/") && !strings.HasPrefix(address, "//")
	}
	return at.Scheme == "https" && at.Host != "" && at.User == nil
}
