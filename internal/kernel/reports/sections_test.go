// SPDX-License-Identifier: MIT

package reports_test

import (
	"errors"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

func mergeSections(sum, chart, reasons reports.Page) reports.Page {
	out := sum
	out.Steps, out.StepKind, out.KeptIn, out.Finished, out.Rhythm = chart.Steps, chart.StepKind, chart.KeptIn, chart.Finished, chart.Rhythm
	out.Went, out.Came, out.Findings = reasons.Went, reasons.Came, reasons.Findings
	return out
}

func TestSummaryAndSectionsMatchFullPage(t *testing.T) {
	_, api := household(t)
	views := []struct {
		name string
		view reports.View
	}{
		{"default", march},
		{"shop_most_changed", reports.View{Time: march.Time, By: reports.ByShop, MostChanged: true}},
		{"all_days", reports.View{Time: reports.Time{Kind: reports.AllDays}}},
	}
	for _, tc := range views {
		t.Run(tc.name, func(t *testing.T) {
			full := must[reports.Page](t)(api.Page(t.Context(), tc.view))
			sum := must[reports.Page](t)(api.Summary(t.Context(), tc.view))

			if sum.Version == 0 || sum.Version != full.Version {
				t.Fatalf("version mismatch: summary=%d full=%d", sum.Version, full.Version)
			}
			if len(sum.Went.Lines) != 0 || len(sum.Came.Lines) != 0 || len(sum.Findings) != 0 || len(sum.Steps) != 0 || sum.Rhythm.Payments != 0 {
				t.Fatalf("Summary should leave deferred sections empty: went=%d came=%d findings=%d steps=%d rhythm=%d",
					len(sum.Went.Lines), len(sum.Came.Lines), len(sum.Findings), len(sum.Steps), sum.Rhythm.Payments)
			}

			chart := must[reports.Page](t)(api.Section(t.Context(), tc.view, sum.Version, reports.SectionChart))
			reasons := must[reports.Page](t)(api.Section(t.Context(), tc.view, sum.Version, reports.SectionReasons))
			if chart.Version != sum.Version || reasons.Version != sum.Version {
				t.Fatalf("section versions differ: sum=%d chart=%d reasons=%d", sum.Version, chart.Version, reasons.Version)
			}
			got := mergeSections(sum, chart, reasons)
			if !reflect.DeepEqual(got, full) {
				t.Fatalf("merged Summary+Chart+Reasons != Page\ngot:  %+v\nwant: %+v", got, full)
			}
		})
	}
}

func TestSectionRejectsStaleVersion(t *testing.T) {
	f, api := household(t)
	sum := must[reports.Page](t)(api.Summary(t.Context(), march))
	if sum.Version == 0 {
		t.Fatal("expected non-zero snapshot version")
	}

	// Commit a new transaction so the dataset moves forward.
	kerneltest.Seed(t, f, kernel.Transactions, paid("extra", on(3, 15), -2500, "food"))

	for _, sec := range []reports.Section{reports.SectionChart, reports.SectionReasons} {
		if _, err := api.Section(t.Context(), march, sum.Version, sec); !errors.Is(err, kernel.ErrStale) {
			t.Errorf("Section(%s) after commit: got %v, want ErrStale", sec, err)
		}
	}

	// A fresh Summary picks up the new version and its sections agree with Page.
	sum2 := must[reports.Page](t)(api.Summary(t.Context(), march))
	if sum2.Version <= sum.Version {
		t.Fatalf("version did not advance: %d -> %d", sum.Version, sum2.Version)
	}
	full2 := must[reports.Page](t)(api.Page(t.Context(), march))
	chart2 := must[reports.Page](t)(api.Section(t.Context(), march, sum2.Version, reports.SectionChart))
	reasons2 := must[reports.Page](t)(api.Section(t.Context(), march, sum2.Version, reports.SectionReasons))
	if got := mergeSections(sum2, chart2, reasons2); !reflect.DeepEqual(got, full2) {
		t.Fatalf("after commit, merged Summary+Sections != Page")
	}
}

func TestSectionHandlesDifferentViewAndUnknownSection(t *testing.T) {
	_, api := household(t)
	sum := must[reports.Page](t)(api.Summary(t.Context(), march))
	other := reports.View{Time: march.Time, By: reports.ByShop}
	fullOther := must[reports.Page](t)(api.Page(t.Context(), other))
	reasonsOther := must[reports.Page](t)(api.Section(t.Context(), other, sum.Version, reports.SectionReasons))
	if !reflect.DeepEqual(reasonsOther.Went, fullOther.Went) {
		t.Fatalf("different view Went mismatch:\ngot:  %+v\nwant: %+v", reasonsOther.Went, fullOther.Went)
	}
	if _, err := api.Section(t.Context(), march, sum.Version, reports.Section("bogus")); !errors.Is(err, kernel.ErrNotFound) {
		t.Fatalf("unknown section: got %v, want ErrNotFound", err)
	}
}

func TestFullAndFileStillContainEverything(t *testing.T) {
	_, api := household(t)
	_ = must[reports.Page](t)(api.Summary(t.Context(), march))
	full := must[reports.Full](t)(api.Full(t.Context(), march))
	if len(full.Table.Rows) == 0 || len(full.Lists) == 0 {
		t.Fatalf("Full missing content after Summary: rows=%d lists=%d", len(full.Table.Rows), len(full.Lists))
	}
	file := must[reports.File](t)(api.File(t.Context(), march, reports.FileRequest{Kind: reports.CategoriesFile}))
	if len(file.Data) == 0 {
		t.Fatal("File returned empty data after Summary")
	}
}
