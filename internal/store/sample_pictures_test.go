// SPDX-License-Identifier: MIT

package store

import (
	"bytes"
	"image/png"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Every page can show every picture of the example, and its record says what the file is.
func TestThePicturesOfTheSample(t *testing.T) {
	charts := 0
	for _, a := range SampleDatasetAt(time.Date(2027, time.March, 15, 0, 0, 0, 0, time.UTC)).Artifacts {
		if a.Kind != "image" {
			continue
		}
		picture, err := png.Decode(bytes.NewReader(a.Bytes))
		if err != nil {
			t.Errorf("%s cannot be opened: %v", a.Name, err)
			continue
		}
		if a.MIME != "image/png" || !strings.HasSuffix(a.Name, ".png") || http.DetectContentType(a.Bytes) != "image/png" {
			t.Errorf("%s is recorded as %s", a.Name, a.MIME)
		}
		if a.Size != len(a.Bytes) || a.Size >= 40_000 {
			t.Errorf("%s has %d bytes and is recorded with %d", a.Name, len(a.Bytes), a.Size)
		}
		if picture.Bounds().Dx() >= 720 {
			charts++
		}
	}
	if charts != 6 {
		t.Errorf("%d charts that are sharp on a phone, want 6", charts)
	}
}
