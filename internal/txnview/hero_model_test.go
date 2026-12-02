// SPDX-License-Identifier: MIT

package txnview

import "testing"

func TestBuildHeroSummary(t *testing.T) {
	tests := []struct {
		name           string
		view           View
		reviewCount    int
		wantTone       HeroTone
		wantSavings    int
		wantHasSavings bool
		wantSegCount   int
	}{
		{
			name:     "empty view is neutral",
			view:     View{},
			wantTone: HeroToneNeutral,
		},
		{
			name: "positive net with income computes savings rate and positive tone",
			view: View{
				Count:  54,
				Spent:  438633,
				Income: 807400,
				Net:    368767,
				Categories: []CategoryTotal{
					{ID: "ins", Minor: 140000},
					{ID: "din", Minor: 58027},
					{ID: "gro", Minor: 57466},
				},
			},
			reviewCount:    12,
			wantTone:       HeroTonePositive,
			wantSavings:    46,
			wantHasSavings: true,
			wantSegCount:   3,
		},
		{
			name: "negative net yields negative tone",
			view: View{
				Count:  10,
				Spent:  50000,
				Income: 20000,
				Net:    -30000,
			},
			wantTone:       HeroToneNegative,
			wantSavings:    -150,
			wantHasSavings: true,
		},
		{
			name: "unconverted rows with non-negative net yields attention tone",
			view: View{
				Count:       4,
				Spent:       1000,
				Income:      5000,
				Net:         4000,
				Unconverted: 1,
			},
			wantTone:       HeroToneAttention,
			wantSavings:    80,
			wantHasSavings: true,
		},
		{
			name: "unpaired transfers with non-negative net yields attention tone",
			view: View{
				Count:        3,
				Transferred:  25000,
				MovedRows:    1,
				UnpairedRows: 1,
			},
			wantTone: HeroToneAttention,
		},
		{
			name: "transfers only without issues is neutral",
			view: View{
				Count:       2,
				Transferred: 50000,
				MovedRows:   1,
			},
			wantTone: HeroToneNeutral,
		},
		{
			name: "negative review count is clamped to zero",
			view: View{
				Count:  2,
				Income: 10000,
				Net:    10000,
			},
			reviewCount:    -5,
			wantTone:       HeroTonePositive,
			wantSavings:    100,
			wantHasSavings: true,
		},
		{
			name: "extreme int64 values compute exact percentage without overflow",
			view: View{
				Count:  2,
				Spent:  1_000_000_000_000_000_000,
				Income: 2_000_000_000_000_000_000,
				Net:    1_000_000_000_000_000_000,
				Categories: []CategoryTotal{
					{ID: "a", Minor: 3_000_000_000_000_000_000},
					{ID: "b", Minor: 1_000_000_000_000_000_000},
				},
			},
			wantTone:       HeroTonePositive,
			wantSavings:    50,
			wantHasSavings: true,
			wantSegCount:   2,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := BuildHeroSummary(tc.view, tc.reviewCount)
			if got.Tone != tc.wantTone {
				t.Fatalf("Tone = %q, want %q", got.Tone, tc.wantTone)
			}
			if got.HasSavingsRate != tc.wantHasSavings {
				t.Fatalf("HasSavingsRate = %v, want %v", got.HasSavingsRate, tc.wantHasSavings)
			}
			if got.SavingsRatePct != tc.wantSavings {
				t.Fatalf("SavingsRatePct = %d, want %d", got.SavingsRatePct, tc.wantSavings)
			}
			if got.ReviewCount < 0 {
				t.Fatalf("ReviewCount = %d, want >= 0", got.ReviewCount)
			}
			if len(got.CategorySegments) != tc.wantSegCount {
				t.Fatalf("len(CategorySegments) = %d, want %d", len(got.CategorySegments), tc.wantSegCount)
			}
			if tc.wantSegCount > 0 {
				sum := 0
				for _, seg := range got.CategorySegments {
					if seg.Percent < 1 {
						t.Fatalf("segment %q has non-positive percent %d", seg.ID, seg.Percent)
					}
					sum += seg.Percent
				}
				if sum != 100 {
					t.Fatalf("segment percentages sum to %d, want 100", sum)
				}
			}
		})
	}
}
