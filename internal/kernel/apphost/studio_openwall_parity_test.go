// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package apphost

import (
	"context"
	"reflect"
	"runtime"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/studio"
)

func TestOpenWallSampleHousehold26TilesParityAndBench(t *testing.T) {
	_, host := emptyHost(t)
	ctx := t.Context()
	if _, err := host.Setup.LoadSample(ctx); err != nil {
		t.Fatal(err)
	}
	type wallOpener interface {
		OpenWall(context.Context, studio.TilesQuery) (studio.WallOpen, error)
		ShowTiles(context.Context, []string, studio.View) (map[string]studio.Shown, error)
	}
	ext := host.Studio.(wallOpener)

	wantPage, err := host.Studio.Page(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(wantPage.Tiles) != 26 {
		t.Fatalf("expected 26 tiles in sample household, got %d", len(wantPage.Tiles))
	}
	wantTiles, err := host.Studio.Tiles(ctx, studio.TilesQuery{})
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, len(wantPage.Tiles))
	for i, row := range wantPage.Tiles {
		ids[i] = row.ID
	}
	wantShown, err := ext.ShowTiles(ctx, ids, studio.View{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := ext.OpenWall(ctx, studio.TilesQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Page, wantPage) {
		t.Fatalf("Page mismatch across %d tiles", len(wantPage.Tiles))
	}
	if !reflect.DeepEqual(got.Tiles, wantTiles) {
		t.Fatalf("Tiles mismatch across %d boards", len(wantTiles.Boards))
	}
	if len(got.Shown) != len(wantShown) {
		t.Fatalf("Shown len=%d want %d", len(got.Shown), len(wantShown))
	}
	for id, want := range wantShown {
		if !reflect.DeepEqual(got.Shown[id], want) {
			t.Errorf("tile %q Shown mismatch", id)
		}
	}

	// Benchmark native Page+Tiles+ShowTiles vs OpenWall on the same warm household.
	const runs = 5
	measure := func(fn func() error) (ms, mb float64, mallocs uint64) {
		runtime.GC()
		var m0, m1 runtime.MemStats
		runtime.ReadMemStats(&m0)
		start := time.Now()
		for range runs {
			if err := fn(); err != nil {
				t.Fatal(err)
			}
		}
		el := time.Since(start)
		runtime.ReadMemStats(&m1)
		return float64(el.Microseconds()) / float64(runs*1000),
			float64(m1.TotalAlloc-m0.TotalAlloc) / float64(runs*1024*1024),
			(m1.Mallocs - m0.Mallocs) / runs
	}
	oldMS, oldMB, oldM := measure(func() error {
		if _, err := host.Studio.Page(ctx); err != nil {
			return err
		}
		if _, err := host.Studio.Tiles(ctx, studio.TilesQuery{}); err != nil {
			return err
		}
		_, err := ext.ShowTiles(ctx, ids, studio.View{})
		return err
	})
	newMS, newMB, newM := measure(func() error {
		_, err := ext.OpenWall(ctx, studio.TilesQuery{})
		return err
	})
	readyMS, readyMB, readyM := measure(func() error {
		_, err := host.Studio.Ready(ctx)
		return err
	})
	t.Logf("OLD (Page + Tiles + ShowTiles(26)): %.2f ms/op, %.2f MB/op, %d mallocs/op", oldMS, oldMB, oldM)
	t.Logf("NEW (OpenWall):                     %.2f ms/op, %.2f MB/op, %d mallocs/op", newMS, newMB, newM)
	t.Logf("Studio.Ready (deferred post-paint): %.2f ms/op, %.2f MB/op, %d mallocs/op", readyMS, readyMB, readyM)
}
