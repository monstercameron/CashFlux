// SPDX-License-Identifier: MIT

package reports

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

// keyReports is where, in Values, it is stored what every member chose and saved.
const keyReports = "cashflux:reports"

// kept is what one member chose and saved.
type kept struct {
	Time    keptTime   `json:"time"`
	Against Against    `json:"against,omitempty"`
	Views   []keptView `json:"views,omitempty"`
}

type keptTime struct {
	Kind   TimeKind `json:"kind,omitempty"`
	Months int      `json:"months,omitempty"`
	From   string   `json:"from,omitempty"`
	To     string   `json:"to,omitempty"`
}

type keptView struct {
	ID          string      `json:"id"`
	Name        string      `json:"name"`
	Time        keptTime    `json:"time"`
	Against     Against     `json:"against,omitempty"`
	AccountIDs  []string    `json:"accountIds,omitempty"`
	BankID      string      `json:"bankId,omitempty"`
	Kind        AccountKind `json:"kind,omitempty"`
	MemberIDs   []string    `json:"memberIds,omitempty"`
	By          By          `json:"by,omitempty"`
	MostChanged bool        `json:"mostChanged,omitempty"`
}

func keep(t Time) keptTime {
	return keptTime{Kind: t.Kind, Months: t.Months, From: keepDay(t.From), To: keepDay(t.To)}
}

// check refuses a time that there is not, and days that cannot be read again.
func (t Time) check() error {
	if !slices.Contains([]TimeKind{LastUsed, Month, Year, Months, AllDays, Days}, t.Kind) || t.Months < 0 || t.Months > mostMonths {
		return kernel.ErrInvalid
	}
	var problems kernel.Problems
	problems.CheckDay("from", t.From)
	problems.CheckDay("to", t.To)
	return problems.Err()
}

func (a Against) known() bool {
	return slices.Contains([]Against{AsUsual, TimeBefore, YearBefore, Nothing}, a)
}

func keepDay(day time.Time) string {
	if day.IsZero() {
		return ""
	}
	return day.Format(time.DateOnly)
}

func (t keptTime) time() (Time, error) {
	from, err := keptDay(t.From)
	if err != nil {
		return Time{}, err
	}
	to, err := keptDay(t.To)
	return Time{Kind: t.Kind, Months: t.Months, From: from, To: to}, err
}

func keptDay(written string) (time.Time, error) {
	if written == "" {
		return time.Time{}, nil
	}
	day, err := time.Parse(time.DateOnly, written)
	if err != nil {
		return time.Time{}, fmt.Errorf("reports: a saved day: %w", err)
	}
	return day, nil
}

func (v keptView) saved() (SavedView, error) {
	t, err := v.Time.time()
	return SavedView{ID: v.ID, Name: v.Name, View: View{
		Time: t, Against: v.Against, AccountIDs: v.AccountIDs, BankID: v.BankID, Kind: v.Kind,
		MemberIDs: v.MemberIDs, By: v.By, MostChanged: v.MostChanged,
	}}, err
}

func keepView(viewID, name string, view View) keptView {
	return keptView{
		ID: viewID, Name: strings.TrimSpace(name), Time: keep(view.Time), Against: view.Against,
		AccountIDs: view.AccountIDs, BankID: view.BankID, Kind: view.Kind,
		MemberIDs: view.MemberIDs, By: view.By, MostChanged: view.MostChanged,
	}
}

// stored reads a value that is saved as JSON, and the zero value when there is none or nobody can read it.
func stored[T any](r kernel.Reader, space kernel.Keyspace, key string) (T, error) {
	return storedAs[T](r, space, key, kernel.Value)
}

func storedAs[T any](r kernel.Reader, space kernel.Keyspace, key string, read func(kernel.Reader, kernel.Keyspace, string) (string, bool, error)) (T, error) {
	var out T
	raw, ok, err := read(r, space, key)
	if err == nil && ok {
		_, err = kernel.ReadText(r, key, raw, &out)
	}
	return out, err
}

func store(tx *kernel.Tx, space kernel.Keyspace, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("reports: save %s: %w", key, err)
	}
	return kernel.SetValue(tx, space, key, string(raw))
}

// kept returns what the member chose. Somebody who never chose anything here has what the household
// had in earlier versions.
func (f *facts) kept() (kept, error) {
	all, err := stored[map[string]kept](f.r, kernel.Values, keyReports)
	if err != nil {
		return kept{}, err
	}
	if own, ok := all[f.memberID]; ok {
		return own, nil
	}
	return f.old()
}

// change saves another choice of the member. What it leaves alone stays as it is stored, with the ids of
// records that are gone, because an Undo can bring those back.
func (f *facts) change(tx *kernel.Tx, change func(kept) (kept, error)) error {
	all, err := storedAs[map[string]kept](tx, kernel.Values, keyReports, kernel.Stored)
	if err != nil {
		return err
	}
	own, ok := all[f.memberID]
	if !ok {
		if own, err = f.old(); err != nil {
			return err
		}
	}
	if own, err = change(own); err != nil {
		return err
	}
	if all == nil {
		all = map[string]kept{}
	}
	all[f.memberID] = own
	return store(tx, kernel.Values, keyReports, all)
}

// with returns k with a view in it. A view that has the name already gives way and leaves its id.
func (k kept) with(viewID, name string, view View) (kept, error) {
	next := keepView(viewID, name, view)
	k.Views = slices.Clone(k.Views)
	if at := slices.IndexFunc(k.Views, func(v keptView) bool { return strings.EqualFold(strings.TrimSpace(v.Name), next.Name) }); at >= 0 {
		next.ID = k.Views[at].ID
		k.Views[at] = next
		return k, nil
	}
	if viewID == "" || slices.ContainsFunc(k.Views, func(v keptView) bool { return v.ID == viewID }) {
		return k, fmt.Errorf("%w (saved view %q)", kernel.ErrExists, viewID)
	}
	k.Views = append(k.Views, next)
	return k, nil
}

// without returns k without a view.
func (k kept) without(viewID string) (kept, error) {
	at := slices.IndexFunc(k.Views, func(v keptView) bool { return v.ID == viewID })
	if at < 0 {
		return k, fmt.Errorf("%w (saved view %q)", kernel.ErrNotFound, viewID)
	}
	k.Views = slices.Delete(slices.Clone(k.Views), at, at+1)
	return k, nil
}

// views returns the saved views by name. One whose days nobody can read is left out, and stays as it is stored.
func (k kept) views() []SavedView {
	var out []SavedView
	for _, view := range k.Views {
		if saved, err := view.saved(); err == nil {
			out = append(out, saved)
		}
	}
	return byName(out, func(v SavedView) (string, string) { return v.Name, v.ID })
}

// about is the days, the comparison and the filters of a report, but not how it is listed.
type about struct {
	from, to          time.Time
	against           Against
	accounts, members string
	bankID            string
	kind              AccountKind
}

func (f *facts) about(view View) about {
	ids := func(ids []string) string {
		return strings.Join(slices.Compact(slices.Sorted(slices.Values(ids))), "\n")
	}
	span := spanOf(view.Time, f.today, f.first)
	return about{
		from: span.From, to: span.To, against: span.comparison(view.Against),
		accounts: ids(view.AccountIDs), members: ids(view.MemberIDs), bankID: view.BankID, kind: view.Kind,
	}
}

// active returns the id of the saved view that shows what the report shows.
func (r *report) active(views []SavedView) (string, error) {
	mine := r.about(r.view)
	for _, saved := range views {
		view, err := r.settle(saved.View)
		if err != nil {
			return "", err
		}
		if r.about(view) == mine {
			return saved.ID, nil
		}
	}
	return "", nil
}
