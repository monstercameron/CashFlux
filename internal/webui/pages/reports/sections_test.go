// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package reports_test

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

type staleOnceAPI struct {
	reports.API
	summaries atomic.Int32
	staleSent atomic.Bool
	v1, v2    reports.Page
}

func (s *staleOnceAPI) Page(context.Context, reports.View) (reports.Page, error) {
	return s.v2, nil
}

func (s *staleOnceAPI) Summary(context.Context, reports.View) (reports.Page, error) {
	if s.summaries.Add(1) == 1 {
		out := s.v1
		out.Went, out.Came, out.Findings, out.Steps = reports.List{}, reports.List{}, nil, nil
		return out, nil
	}
	out := s.v2
	out.Went, out.Came, out.Findings, out.Steps = reports.List{}, reports.List{}, nil, nil
	return out, nil
}

func (s *staleOnceAPI) Section(_ context.Context, _ reports.View, version kernel.Version, _ reports.Section) (reports.Page, error) {
	if version == s.v1.Version && s.staleSent.CompareAndSwap(false, true) {
		return reports.Page{}, kernel.ErrStale
	}
	if version == s.v2.Version {
		return s.v2, nil
	}
	return s.v1, nil
}

func TestStaleSectionReloadsSummarySoVersionsNeverMix(t *testing.T) {
	v1 := december()
	v1.Version = 1
	v1.Out = total(214000)
	v1.Answer.Amount = usd(214000)
	v1.Went = reports.List{Total: total(214000), Lines: []reports.Line{{ID: "old", Name: "OldCategory", Amount: usd(214000)}}}

	v2 := december()
	v2.Version = 2
	v2.Out = total(350000)
	v2.Answer.Amount = usd(350000)
	v2.Went = reports.List{Total: total(350000), Lines: []reports.Line{{ID: "new", Name: "NewCategory", Amount: usd(350000)}}}

	api := &staleOnceAPI{v1: v1, v2: v2}
	s := open(t, api, "/reports?month=2026-12")
	sees(t, s, "$3,500", "NewCategory")
	lacks(t, s, "OldCategory")
}
