// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package artifacts_test

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func onPhone(api artifacts.API) router.PageFunc {
	window, build := observers.NewMocks(), page.Page(api)
	window.SetMediaQuery(ds.BelowMD, true)
	return func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}
}

func seedLargeArtifacts(tb testing.TB) (*webuitest.App, artifacts.API) {
	tb.Helper()
	app := webuitest.New(tb)
	files := artifactstore.NewMemoryFiles(app.Clock.Now)
	k, err := kernel.New(kernel.Config{Storage: app.Store, Clock: app.Clock, Identity: app.Identity, Files: files})
	if err != nil {
		tb.Fatal(err)
	}
	kerneltest.Seed(tb, app.Fixture, kernel.Accounts, domain.Account{ID: "bank", Name: "Checking", Currency: "USD"})
	today := time.Date(2026, time.March, 18, 0, 0, 0, 0, time.UTC)
	txns := make([]domain.Transaction, 3000)
	for i := range txns {
		txns[i] = domain.Transaction{
			ID: fmt.Sprintf("t-%04d", i), AccountID: "bank",
			Date:  today.AddDate(0, 0, -(i * 3650 / 3000)),
			Payee: fmt.Sprintf("Shop %02d", i%40), Amount: money.New(-int64(500+i%4000), "USD"),
		}
	}
	txns[0].Attachments = []domain.AttachmentRef{{ArtifactID: "f-00"}}
	kerneltest.Seed(tb, app.Fixture, kernel.Transactions, txns...)

	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 100, G: 150, B: 200, A: 255})
	_ = png.Encode(&pngBuf, img)
	pngBytes := pngBuf.Bytes()
	var arts []domain.Artifact
	for i := range 25 {
		id := fmt.Sprintf("f-%02d", i)
		name := fmt.Sprintf("receipt-%02d.png", i)
		if i == 0 {
			name = "shop-aov.png"
		}
		if err := files.Put(tb.Context(), kernel.FileContents{ID: id, MIME: "image/png", Data: pngBytes}); err != nil {
			tb.Fatal(err)
		}
		arts = append(arts, domain.Artifact{
			ID: id, Name: name, File: name, MIME: "image/png", Size: len(pngBytes),
			CreatedAt: today.AddDate(0, 0, -i),
		})
	}
	kerneltest.Seed(tb, app.Fixture, kernel.Artifacts, arts...)
	return app, artifacts.New(k)
}

func BenchmarkTapFileDrawer(b *testing.B) {
	app, api := seedLargeArtifacts(b)
	s := app.Open(b, "/artifacts", "/artifacts", onPhone(api), page.Copy)
	s.WaitFor("shop-aov.png row", has(s, "shop-aov.png"))

	tap := func() {
		s.Press("link", "shop-aov.png")
		s.WaitFor("file drawer", func() bool {
			return drawers(s) == 1 && has(s, "Details")()
		})
	}
	closeDrawer := func() {
		s.Press("button", "Close")
		s.WaitFor("drawer closed", func() bool { return drawers(s) == 0 })
	}
	tap()
	closeDrawer()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		tap()
		b.StopTimer()
		closeDrawer()
		b.StartTimer()
	}
}
