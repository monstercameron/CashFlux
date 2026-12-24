// SPDX-License-Identifier: MIT

package webui

import (
	"context"

	"github.com/monstercameron/GoWebFrameWerks/router"

	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	kernelpages "github.com/monstercameron/CashFlux/internal/kernel/pages"
	kernelstudio "github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/pages/custom"
	"github.com/monstercameron/CashFlux/internal/webui/pages/studio"
)

// studioPage gives Studio the household's pages and files besides what is made there.
func studioPage(host *apphost.Host) func(kernelstudio.API) router.PageFunc {
	return func(made kernelstudio.API) router.PageFunc {
		return studio.Page(studio.Areas{Made: made, Pages: host.Pages, Workflows: host.Workflows, Picture: pictures(host)})
	}
}

// customPage draws the pages people made with the tiles they made in Studio. The examples bring
// drawings of their own.
func customPage(host *apphost.Host) func(kernelpages.API) router.PageFunc {
	return func(area kernelpages.API) router.PageFunc {
		if page := custom.Page(area); page != nil || host.Studio == nil {
			return page
		}
		return custom.New(area, custom.Commands{
			CustomTile:  studio.Tile(host.Studio, pictures(host)),
			CustomTiles: studio.Tiles(host.Studio, pictures(host)),
		})
	}
}

// pictures reads the pictures on tiles from the household's files.
func pictures(host *apphost.Host) studio.Picture {
	if host.Artifacts == nil {
		return nil
	}
	return func(ctx context.Context, fileID string) (design.PickedFile, error) {
		found, err := host.Artifacts.Contents(ctx, fileID)
		return design.PickedFile{Name: found.Name, MIME: found.MIME, Data: found.Data}, err
	}
}
