// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/device"
	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestSayDismissesLingeringFailedToast(t *testing.T) {
	var p *page
	s := webuitest.New(t).Open(t, "/settings", "/settings", func(ctx context.Context, _ *router.Context) h.Node {
		p = &page{app: design.Use(ctx)}
		return h.Div(h.T("ok"))
	}, Copy)
	p.app.Toasts.Show(widgets.Toast{ID: "failed", Tone: widgets.ToneDanger, Text: kit.Lit("Something went wrong"), Duration: -1})
	s.WaitFor("failed toast shown", func() bool { return strings.Contains(s.Text(), "Something went wrong") })
	p.say(kit.Lit("Saved"), kit.Text{}, nil)
	s.WaitFor("outcome toast shown", func() bool { return strings.Contains(s.Text(), "Saved") })
	s.WaitFor("failed toast dismissed", func() bool { return !strings.Contains(s.Text(), "Something went wrong") })
}

type cancelPicker struct{}

func (cancelPicker) OpenFile(context.Context, device.OpenFileOptions) ([]device.PickedFile, error) {
	return nil, device.ErrPickerCancelled
}

func (cancelPicker) SaveFile(context.Context, []byte, device.SaveFileOptions) error {
	return device.ErrPickerCancelled
}

func TestTellUsesRequestedToneAndCancelledSaveIsNotSuccess(t *testing.T) {
	var p *page
	s := webuitest.New(t).Open(t, "/settings", "/settings", func(ctx context.Context, _ *router.Context) h.Node {
		p = &page{app: design.Use(ctx)}
		return h.Div(h.T("ok"))
	}, Copy)
	taken, err := p.deliver(device.WithFilePickerProvider(t.Context(), cancelPicker{}), settings.File{Name: "b.json"}, true)
	if err != nil || taken {
		t.Fatalf("cancelled deliver = (%v, %v), want (false, nil)", taken, err)
	}
	tone := widgets.ToneSuccess
	if !taken {
		tone = widgets.ToneInfo
	}
	p.tell(tone, fileOutcome(taken, "web.settings.backup.saved"), kit.Text{}, nil)
	s.WaitFor("nothing saved toast", func() bool { return strings.Contains(s.Text(), "Nothing was saved") })
	toasts := s.QueryAll(`[data-toast-level]`)
	if len(toasts) == 0 {
		t.Fatal("expected toast element with data-toast-level")
	}
	if lvl, _ := toasts[0].Attr("data-toast-level"); lvl != "info" {
		t.Errorf("data-toast-level = %q, want info", lvl)
	}
}
