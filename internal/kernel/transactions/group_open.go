// SPDX-License-Identifier: MIT

package transactions

func (f *filter) groupOpenCount(g bunch) (int, error) {
	sub, ok := groupView(f.view, f.view.By, g.id, g.name)
	if !ok {
		return 0, nil
	}
	sf, err := f.b.filterOf(sub)
	if err != nil {
		return 0, err
	}
	subHits, err := sf.find(sf.days.has)
	return len(subHits), err
}

// groupView returns the view that opening a group shows, or false when the group has no filter.
func groupView(v View, by By, id, name string) (View, bool) {
	v.By = ""
	v.Table = false
	switch {
	case id == GroupTransfers:
		v.Flow = Moved
	case id == GroupCorrections:
		v.Flow = Correction
	case by == ByCategory:
		v.CategoryIDs = []string{id}
	case by == ByAccount:
		v.AccountIDs = []string{id}
	case by == ByShop && name != "":
		v.Shop = id
	default:
		return View{}, false
	}
	return v, true
}
