// SPDX-License-Identifier: MIT

package textutil

import "testing"

func TestNames(t *testing.T) {
	for _, c := range []struct {
		text, name string
		want       bool
	}{
		{"MAX", " max ", true},
		{"HBO MAX *US", "Max", true},
		{"CARMAX SUPERSTORE", "Max", false},
		{"TJ MAXX #12", "Max", false},
		{"Carmax and Max", "Max", true},
		{"maxmax", "max", false},
		{"APPLE.COM/BILL", "Apple", true},
		{"Applebee's", "Apple", false},
		{"SPOTIFYUSA 877-778", "Spotify", true},
		{"MYSPOTIFY", "Spotify", false},
		{"PAYPAL *SPOTIFY", "Spotify", true},
		{"Disney+ 07", "Disney+", true},
		{"Kärcher", "Kär", false},
		{"anything", " ", false},
		{"", "Max", false},
	} {
		if got := Names(c.text, c.name); got != c.want {
			t.Errorf("%q in %q: %v", c.name, c.text, got)
		}
	}
}
