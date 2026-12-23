// SPDX-License-Identifier: MIT

package docfile

import "testing"

func TestPicturesAreKnownByTheirContents(t *testing.T) {
	for data, want := range map[string]string{
		"\x89PNG\r\n\x1a\n": "image/png", "\xff\xd8\xff\xe0": "image/jpeg", "GIF89a": "image/gif", "RIFF\x00\x00\x00\x00WEBPVP8 ": "image/webp",
		"\x00\x00\x00\x1cftypavif": "image/avif", "\x00\x00\x00\x1cftypavis": "image/avif",
		"": "", "hello": "", "BM0000000000000000": "", "\x00\x00\x00\x18ftypheic": "", "\x00\x00\x00\x18ftyp": "", "%PDF-1.7": "",
		`<svg xmlns="http://www.w3.org/2000/svg"/>`: "", `<?xml version="1.0"?><svg/>`: "",
	} {
		if got := Picture([]byte(data)); got != want {
			t.Errorf("%q is %q, want %q", data, got, want)
		}
	}
}
