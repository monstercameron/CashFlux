// SPDX-License-Identifier: MIT

package tasks

import (
	"cmp"
	"context"
	"fmt"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/plainname"
	"github.com/monstercameron/CashFlux/internal/todoview"
)

// savedViewsKey names the setting that holds the household's saved views.
const savedViewsKey = "cashflux:todo-views"

func (s service) SaveView(ctx context.Context, name string, view View) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "tasks.saveView", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		name := strings.TrimSpace(plainname.Clean(name))
		var problems kernel.Problems
		if !kernel.Seen(name) || utf8.RuneCountInString(name) > todoview.MaxNameLen {
			problems.Add("name", ProblemViewName, todoview.MaxNameLen)
			return problems.Err()
		}
		saved, err := storedViews(tx)
		if err != nil {
			return err
		}
		stored := view.stored()
		stored.Name = name
		if saved.Save(stored) != nil {
			problems.Add("name", ProblemViewsFull, todoview.MaxViews)
			return problems.Err()
		}
		return kernel.SetValue(tx, kernel.SettingValues, savedViewsKey, saved.Marshal())
	}})
}

func (s service) RemoveView(ctx context.Context, name string) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "tasks.removeView", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		saved, err := storedViews(tx)
		if err != nil {
			return err
		}
		if !saved.Delete(name) {
			return fmt.Errorf("%w: saved view", kernel.ErrNotFound)
		}
		if len(saved.Views) == 0 {
			return kernel.ClearValue(tx, kernel.SettingValues, savedViewsKey)
		}
		return kernel.SetValue(tx, kernel.SettingValues, savedViewsKey, saved.Marshal())
	}})
}

// storedViews are the saved views as they are stored, to change one of them. The others keep the id of
// somebody who is gone, because an Undo can bring that person back.
func storedViews(r kernel.Reader) (todoview.Store, error) {
	raw, _, err := kernel.Stored(r, kernel.SettingValues, savedViewsKey)
	return todoview.Unmarshal(raw), err
}

func savedViews(r kernel.Reader) (todoview.Store, error) {
	raw, _, err := kernel.Value(r, kernel.SettingValues, savedViewsKey)
	return todoview.Unmarshal(raw), err
}

// stored turns the lasting part of a view into the form it is saved in. Which page is open,
// which tasks are collapsed and which month is shown are not part of a saved view.
func (v View) stored() todoview.View {
	sort, group := cmp.Or(v.Sort, Smart), cmp.Or(v.Group, ByStatus)
	if v.Sort == "" {
		v = v.translated()
		switch group = ByStatus; v.Group {
		case ByLevel:
			sort, group = ByPriority, ByLevel
		case InOrder:
			sort = ByHand
		}
	}
	return todoview.View{
		Display:    string(cmp.Or(v.Layout, List)),
		Quick:      string(cmp.Or(v.Lens, All)),
		Sort:       string(sort),
		Priority:   string(v.Priority),
		Link:       string(v.Link),
		BoardGroup: string(group),
		HideDone:   v.HideDone,
		Search:     v.Search,
		Member:     v.MemberID,
	}
}

func fromStored(v todoview.View) SavedView {
	return SavedView{Name: v.Name, View: View{
		Layout: Layout(v.Display), Lens: Lens(v.Quick), Sort: Sort(v.Sort), Priority: Priority(v.Priority),
		Link: LinkKind(v.Link), Group: Group(v.BoardGroup), HideDone: v.HideDone, Search: v.Search, MemberID: v.Member,
	}}
}

// views lists the saved views and says which of them is on screen. A request without a Sort
// comes from the new page and gets every view translated.
func (p *Page) views(saved todoview.Store, view View) {
	for _, v := range saved.Views {
		kept := fromStored(v)
		if view.Sort == "" {
			kept.View = kept.View.translated()
			if p.ActiveView == "" && view.LinkID == "" && reflect.DeepEqual(kept.View, view.translated()) {
				p.ActiveView = kept.Name
			}
		}
		p.SavedViews = append(p.SavedViews, kept)
	}
	if view.Sort != "" && view.LinkID == "" {
		p.ActiveView = saved.ActiveName(view.stored())
	}
}
