// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/graphics"
)

// The scheduler draws no frame here at all, as in a hidden window. The numbers still have to arrive.
func TestAGlideArrivesWithoutFrames(t *testing.T) {
	ctx, owner := rx.NewRootContext(t.Context())
	defer owner.Dispose()
	m := &motions{frames: graphics.NewFrameScheduler()}
	target := rx.NewEqual([]float64{0, 1}, slices.Equal[[]float64])
	moving := true
	shown := m.glide(ctx, func() bool { return moving }, target.Get)
	now := func() []float64 { return shown(rx.Untracked()) }

	target.Set([]float64{1, 0})
	if !slices.Equal(now(), []float64{0, 1}) {
		t.Fatalf("it starts from %v", now())
	}
	for limit := time.Now().Add(20 * time.Second); !slices.Equal(now(), []float64{1, 0}); {
		if time.Now().After(limit) {
			t.Fatalf("it stands at %v", now())
		}
		time.Sleep(10 * time.Millisecond)
	}

	moving = false
	if target.Set([]float64{0.5, 0.5}); !slices.Equal(now(), []float64{0.5, 0.5}) {
		t.Errorf("without motion it stands at %v right after the change", now())
	}
}

// What stands in another place on a wide screen must not have a transition of its place: turning the
// screen would carry it there slowly, bent on its way, and away from what it belongs to.
func TestNothingTravelsBetweenArrangements(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatal("no files", err)
	}
	moves := regexp.MustCompile(`css\.Transition\("[^"]*\b(translate|scale|transform)\b`)
	places := regexp.MustCompile(`css\.Container\([^"]*("[^"]*", )?css\.Decls\("[^"]*\b(translate|scale|transform):`)
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, style := range strings.Split(string(text), "ds.Lazy{")[1:] {
			if moves.MatchString(style) && places.MatchString(style) {
				t.Errorf("%s: this style travels when the screen is turned:\n%s", file, strings.SplitN(style, "\n", 3)[1])
			}
		}
	}
}
