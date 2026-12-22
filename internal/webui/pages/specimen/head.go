// SPDX-License-Identifier: MIT

package specimen

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"
	"github.com/monstercameron/GoWebFrameWidgets/widgets"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func pageParts() []part {
	return []part{{"page", "The head of a page", pageHead}}
}

func pageHead(ctx context.Context, _ *router.Context) h.Node {
	return design.Page(ctx, design.PageOpts{
		Title:    kit.Msg("web.specimen.title"),
		ViewOnly: rx.Const(true),
		More:     []widgets.MenuEntry{{ID: "print", Label: kit.Lit("Print")}, {ID: "export", Label: kit.Lit("Export")}},
		Main:     &widgets.Action{ID: "add", Label: kit.Lit("Add something")},
		Opening: rx.Const(&design.Opening{Answer: []design.Sentence{design.Say("web.specimen.answer",
			design.Figure("amount", "$1,412.60", design.Plain), design.Word("day", "Friday"))}}),
	})
}
