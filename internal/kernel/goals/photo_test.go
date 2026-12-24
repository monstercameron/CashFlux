// SPDX-License-Identifier: MIT

package goals

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// picture is a PNG of some width, so that two of them differ.
func picture(t *testing.T, width int) []byte {
	t.Helper()
	var out bytes.Buffer
	ok(t, png.Encode(&out, image.NewGray(image.Rect(0, 0, width, 1))))
	return out.Bytes()
}

func withFiles(t *testing.T, all ...domain.Goal) (*kerneltest.Fixture, *kerneltest.Files, service) {
	t.Helper()
	files := &kerneltest.Files{}
	f := kerneltest.New(t, kerneltest.WithFiles(files))
	kerneltest.Seed(t, f, kernel.Goals, all...)
	return f, files, service{f.Kernel}
}

func codeOf(err error) string {
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || len(invalid.Problems) == 0 {
		return ""
	}
	return invalid.Problems[0].Code
}

func TestAPhotoIsOneStep(t *testing.T) {
	f, files, area := withFiles(t, wish("trip", time.Time{}))
	receipt, err := area.AddPhoto(t.Context(), "trip", Photo{FileID: "beach", Name: "beach.png", MIME: "text/plain", Data: picture(t, 1), Text: " Our beach "})
	ok(t, err)
	got, err := area.Goal(t.Context(), "trip")
	ok(t, err)
	if got.PhotoID != "beach" || got.PhotoText != "Our beach" {
		t.Errorf("got %q and %q", got.PhotoID, got.PhotoText)
	}
	page, err := area.Page(t.Context(), View{})
	ok(t, err)
	if row := rowsOf(page)["trip"]; row.PhotoID != "beach" || row.PhotoText != "Our beach" {
		t.Errorf("the list has %q and %q", row.PhotoID, row.PhotoText)
	}
	all := kerneltest.All(t, f, kernel.Artifacts)
	if len(all) != 1 || all[0].MIME != "image/png" || all[0].Name != "beach" || len(all[0].Bytes) != 0 || !all[0].CreatedAt.Equal(f.Kernel.Now()) {
		t.Errorf("the file is noted as %+v", all)
	}
	if kept, err := files.Get(t.Context(), "beach"); err != nil || !bytes.Equal(kept.Data, picture(t, 1)) {
		t.Errorf("kept %+v, %v", kept, err)
	}

	again, err := area.AddPhoto(t.Context(), "trip", Photo{FileID: "beach", Name: "beach.png", Data: picture(t, 1), Text: "Our beach"})
	if err != nil || again.Changed() {
		t.Errorf("sent twice it changed %+v, %v", again, err)
	}
	if _, err := area.AddPhoto(t.Context(), "trip", Photo{FileID: "beach", Name: "x.png", Data: picture(t, 2)}); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("another picture under the same id: %v", err)
	}

	_, err = f.Kernel.Undo(t.Context(), receipt)
	ok(t, err)
	if left := kerneltest.All(t, f, kernel.Artifacts); len(left) != 0 || kerneltest.All(t, f, kernel.Goals)[0].GoalImageArtifactID != "" {
		t.Errorf("one undo leaves %+v", left)
	}
}

func TestOnlyPicturesOfFiveMegabytesAreTaken(t *testing.T) {
	f, files, area := withFiles(t, wish("trip", time.Time{}))
	drawing := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`)
	if MaxPhotoBytes != 5_000_000 {
		t.Fatalf("MaxPhotoBytes = %d, want 5000000", MaxPhotoBytes)
	}
	small := picture(t, 1)
	most := append(slices.Clone(small), make([]byte, MaxPhotoBytes-len(small))...)
	for name, c := range map[string]struct {
		photo Photo
		code  string
	}{
		"nothing":                       {Photo{Name: "a.png", MIME: "image/png"}, ProblemPhoto},
		"a text that says it is one":    {Photo{Name: "a.png", MIME: "image/png", Data: []byte("hello")}, ProblemPhoto},
		"a drawing":                     {Photo{Name: "a.svg", MIME: "image/svg+xml", Data: drawing}, ProblemPhoto},
		"a drawing that says it is not": {Photo{Name: "a.png", MIME: "image/png", Data: drawing}, ProblemPhoto},
		"a picture named as a page":     {Photo{Name: "a.html", Data: small}, ProblemPhoto},
		"a bitmap":                      {Photo{Name: "a.bmp", MIME: "image/bmp", Data: []byte("BM0000000000000000")}, ProblemPhoto},
		"a byte too many":               {Photo{Name: "a.png", Data: append(slices.Clone(most), 0)}, ProblemPhotoLarge},
		"as large as can be":            {Photo{Name: "a.png", Data: most}, ""},
		"without a name":                {Photo{Data: small}, ""},
		"a jpeg":                        {Photo{Data: []byte("\xff\xd8\xff\xe0 and more")}, ""},
		"a gif":                         {Photo{Data: []byte("GIF89a and more")}, ""},
		"a webp":                        {Photo{Data: []byte("RIFF0000WEBPVP8 ")}, ""},
		"an avif":                       {Photo{Data: []byte("\x00\x00\x00\x20ftypavif\x00\x00\x00\x00")}, ""},
	} {
		c.photo.FileID = strings.ReplaceAll(name, " ", "-")
		_, err := area.AddPhoto(t.Context(), "trip", c.photo)
		if codeOf(err) != c.code || c.code == "" && err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if _, err := files.Get(t.Context(), c.photo.FileID); (err == nil) != (c.code == "") {
			t.Errorf("%s: its contents: %v", name, err)
		}
	}

	files.Fail("Put", &kernel.NoRoomError{Missing: 1})
	if _, err := area.AddPhoto(t.Context(), "trip", Photo{FileID: "late", Data: small}); codeOf(err) != ProblemPhotoNoRoom {
		t.Errorf("a full device: %v", err)
	}
	if _, err := area.AddPhoto(t.Context(), "gone", Photo{FileID: "late", Data: small}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a goal that is gone: %v", err)
	}
	f.Identity.Become(domain.RoleViewer)
	files.Fail("Put", nil)
	if _, err := area.AddPhoto(t.Context(), "trip", Photo{FileID: "late", Data: small}); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("somebody who may only look: %v", err)
	}
}

func TestTheWordsBelongToThePicture(t *testing.T) {
	f, _, area := withFiles(t, wish("trip", time.Time{}))
	if _, err := area.SetPhotoText(t.Context(), "trip", "What?"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("words without a photo: %v", err)
	}
	_, err := area.AddPhoto(t.Context(), "trip", Photo{FileID: "beach", Data: picture(t, 1)})
	ok(t, err)
	kerneltest.Seed(t, f, kernel.Artifacts,
		domain.Artifact{ID: "old", Name: "Hills", Kind: "image", MIME: "image/jpg", Size: 10},
		domain.Artifact{ID: "paper", Name: "Paper", Kind: "pdf", MIME: "application/pdf", Size: 10},
		domain.Artifact{ID: "drawing", Name: "Drawing", Kind: "image", MIME: "image/svg+xml", Size: 10},
		domain.Artifact{ID: "huge", Name: "Huge", Kind: "image", MIME: "image/png", Size: MaxPhotoBytes + 1})
	text := func() (string, string) {
		goal := kerneltest.All(t, f, kernel.Goals)[0]
		return goal.GoalImageArtifactID, goal.GoalImageText
	}
	_, err = area.SetPhotoText(t.Context(), "trip", " The beach\n")
	ok(t, err)
	for _, c := range []struct{ file, code, id, text string }{
		{"beach", "", "beach", "The beach"}, // the same one keeps its words
		{"paper", ProblemPhoto, "beach", "The beach"},
		{"drawing", ProblemPhoto, "beach", "The beach"},
		{"huge", ProblemPhotoLarge, "beach", "The beach"},
		{"old", "", "old", ""},
		{"", "", "", ""},
	} {
		if _, err := area.SetPhoto(t.Context(), "trip", c.file); codeOf(err) != c.code || c.code == "" && err != nil {
			t.Errorf("%q: %v", c.file, err)
		}
		if id, words := text(); id != c.id || words != c.text {
			t.Errorf("after %q it is %q with %q", c.file, id, words)
		}
	}
}
