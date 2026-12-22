// SPDX-License-Identifier: MIT

package networth

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
)

const (
	keyWindow = "cashflux:networth:config"
	keyView   = "cashflux:networth-view"
	viewFull  = "detail"
	viewShort = "glance"

	defaultMonths = 6
)

type service struct{ k *kernel.Kernel }

var (
	_ API    = service{}
	_ OldAPI = service{}
)

// New returns the networth area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) Page(ctx context.Context, view View) (Page, error) {
	if !slices.Contains(Windows(), view.Months) {
		return Page{}, unknownWindow()
	}
	now := s.k.Now()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		f, err := read(r, now, view)
		if err != nil {
			return Page{}, err
		}
		out, err := f.page()
		out.CanEdit = s.k.Allows(kernel.EditRecords)
		return out, err
	})
}

func (s service) Between(ctx context.Context, stretch Stretch) (Change, error) {
	now := s.k.Now()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Change, error) {
		f, err := read(r, now, View{Adjustment: stretch.Adjustment})
		if err != nil {
			return Change{}, err
		}
		return f.between(stretch)
	})
}

func (s service) OldPage(ctx context.Context, view View) (OldPage, error) {
	if !slices.Contains(Windows(), view.Months) {
		return OldPage{}, unknownWindow()
	}
	now := s.k.Now()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (OldPage, error) {
		f, err := read(r, now, view)
		if err != nil {
			return OldPage{}, err
		}
		return f.oldReport()
	})
}

func unknownWindow() error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: "months", Code: ProblemWindow}}}
}

// storedWindow is the shape in which the window has always been remembered.
type storedWindow struct {
	Months int `json:"trendMonths"`
}

func (s service) Choice(ctx context.Context) (Choice, error) {
	return kernel.Query(ctx, s.k, choice)
}

// choice reads what is remembered. Something unreadable counts as never chosen.
func choice(r kernel.Reader) (Choice, error) {
	out := Choice{Months: defaultMonths}
	raw, ok, err := kernel.Value(r, kernel.Values, keyWindow)
	if err != nil {
		return Choice{}, err
	}
	window := storedWindow{Months: defaultMonths}
	if ok && json.Unmarshal([]byte(raw), &window) == nil && slices.Contains(Windows(), window.Months) {
		out.Months = window.Months
	}
	view, _, err := kernel.Value(r, kernel.SettingValues, keyView)
	out.Full = view == viewFull
	return out, err
}

func (s service) Choose(ctx context.Context, wanted Choice) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "networth.choose", Needs: kernel.EditOwn, Plan: func(tx *kernel.Tx) error {
		if !slices.Contains(Windows(), wanted.Months) {
			return unknownWindow()
		}
		now, err := choice(tx)
		if err != nil {
			return err
		}
		if now.Months != wanted.Months {
			raw, err := json.Marshal(storedWindow{Months: wanted.Months})
			if err != nil {
				return fmt.Errorf("networth: encode window: %w", err)
			}
			if err := kernel.SetValue(tx, kernel.Values, keyWindow, string(raw)); err != nil {
				return err
			}
		}
		if now.Full == wanted.Full {
			return nil
		}
		view := viewShort
		if wanted.Full {
			view = viewFull
		}
		return kernel.SetValue(tx, kernel.SettingValues, keyView, view)
	}})
}
