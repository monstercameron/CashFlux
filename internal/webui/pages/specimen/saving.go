// SPDX-License-Identifier: MIT

package specimen

import (
	"context"
	"errors"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// saving has a switch that saves at once, one that is refused, and a place for files where a PDF is
// refused.
func saving(ctx context.Context, _ *router.Context) h.Node {
	return design.Page(ctx, design.PageOpts{Title: kit.Lit("Saving at once"), Body: func(ctx context.Context) h.Node {
		return h.Fragment(
			design.SettingList(ctx, kit.Text{}, savedSwitch(ctx, "Show cents", nil), savedSwitch(ctx, "Always refused", errors.New("no room"))),
			design.PickFiles(ctx, design.PickFilesOpts{Label: kit.Lit("Add receipts"), Accept: "image/*,.pdf", Multiple: true,
				Add: func(_ context.Context, _ string, file design.PickedFile) (kernel.Receipt, error) {
					if file.MIME == "application/pdf" {
						return kernel.Receipt{}, errors.New("no room")
					}
					return kernel.Receipt{}, nil
				},
				Line: func(string) *widgets.Action {
					return &widgets.Action{ID: "attach", Label: kit.Lit("Attach"), Variant: kit.Ghost}
				}}),
		)
	}})
}

func savedSwitch(ctx context.Context, label string, fail error) design.Setting {
	on := rx.New(true)
	saved := design.NewSaved(ctx, design.SavedOpts[bool]{Value: on.Get, Save: func(_ context.Context, want bool) (kernel.Receipt, error) {
		if fail == nil {
			on.Set(want)
		}
		return kernel.Receipt{}, fail
	}})
	return design.Setting{ID: label, Label: kit.Lit(label), Control: func(ctx context.Context) h.Node {
		return kit.Switch(ctx, kit.SwitchOpts{Common: kit.Common{AriaLabel: kit.Lit(label)}, On: saved.Signal(), OnChange: saved.Change, Pending: saved.IsBusy})
	}}
}
