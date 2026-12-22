// SPDX-License-Identifier: MIT

package tasks

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/todoview"
)

// savedViewsKey names the setting that holds the household's saved views.
const savedViewsKey = "cashflux:todo-views"

func (s service) SaveView(ctx context.Context, name string, view View) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "tasks.saveView", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		name := strings.TrimSpace(name)
		var problems kernel.Problems
		if name == "" || utf8.RuneCountInString(name) > todoview.MaxNameLen {
			problems.Add("name", ProblemViewName, todoview.MaxNameLen)
			return problems.Err()
		}
		saved, err := savedViews(tx)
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
		saved, err := savedViews(tx)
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

func savedViews(r kernel.Reader) (todoview.Store, error) {
	raw, _, err := kernel.Value(r, kernel.SettingValues, savedViewsKey)
	return todoview.Unmarshal(raw), err
}

// stored turns the lasting part of a view into the form it is saved in. Which page is open,
// which tasks are collapsed and which month is shown are not part of a saved view.
func (v View) stored() todoview.View {
	return todoview.View{
		Display:    string(cmp.Or(v.Layout, List)),
		Quick:      string(cmp.Or(v.Lens, All)),
		Sort:       string(cmp.Or(v.Sort, Smart)),
		Priority:   string(v.Priority),
		Link:       string(v.Link),
		BoardGroup: string(cmp.Or(v.Group, ByStatus)),
		HideDone:   v.HideDone,
		Search:     v.Search,
	}
}

func fromStored(v todoview.View) SavedView {
	return SavedView{Name: v.Name, View: View{
		Layout: Layout(v.Display), Lens: Lens(v.Quick), Sort: Sort(v.Sort), Priority: Priority(v.Priority),
		Link: LinkKind(v.Link), Group: Group(v.BoardGroup), HideDone: v.HideDone, Search: v.Search,
	}}
}
