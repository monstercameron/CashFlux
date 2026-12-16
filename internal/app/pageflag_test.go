// SPDX-License-Identifier: MIT

package app

import "testing"

func TestPageFlagProbesOnceAnswered(t *testing.T) {
	cases := []struct {
		name    string
		answers []struct{ value, ok bool }
		want    []bool
		probes  int
	}{
		{
			name:    "hosted page answers once",
			answers: []struct{ value, ok bool }{{true, true}},
			want:    []bool{true, true, true},
			probes:  1,
		},
		{
			name:    "plain page answers once",
			answers: []struct{ value, ok bool }{{false, true}},
			want:    []bool{false, false, false},
			probes:  1,
		},
		{
			name:    "no document yet, then hosted",
			answers: []struct{ value, ok bool }{{false, false}, {true, true}},
			want:    []bool{false, true, true},
			probes:  2,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var flag pageFlag
			calls := 0
			probe := func() (bool, bool) {
				answer := tc.answers[min(calls, len(tc.answers)-1)]
				calls++
				return answer.value, answer.ok
			}
			for i, want := range tc.want {
				if got := flag.get(probe); got != want {
					t.Fatalf("get #%d = %v, want %v", i+1, got, want)
				}
			}
			if calls != tc.probes {
				t.Fatalf("probed %d times, want %d", calls, tc.probes)
			}
		})
	}
}
