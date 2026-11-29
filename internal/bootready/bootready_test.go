// SPDX-License-Identifier: MIT

package bootready

import "testing"

func TestWhenAnnouncesOnlyOnceTheAppIsMounted(t *testing.T) {
	cases := []struct {
		name         string
		framesNeeded int
	}{
		{"already mounted", 0},
		{"mounts on the next frame", 1},
		{"mounts after several frames", 4},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var queue []func()
			frames, announced := 0, 0
			When(
				func() bool { return frames >= tc.framesNeeded },
				func(next func()) { queue = append(queue, next) },
				func() { announced++ },
			)
			for len(queue) > 0 {
				if announced != 0 {
					t.Fatalf("announced before frame %d was drawn", frames)
				}
				next := queue[0]
				queue = queue[1:]
				frames++
				next()
			}
			if announced != 1 || frames != tc.framesNeeded {
				t.Fatalf("announced %d times after %d frames, want once after %d", announced, frames, tc.framesNeeded)
			}
		})
	}
}
