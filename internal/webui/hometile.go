// SPDX-License-Identifier: MIT

package webui

import (
	"context"

	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	kernelstudio "github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/pages/studio"
)

// homeTile draws the tiles from Studio on Home, about the member whose figures Home shows.
func homeTile(host *apphost.Host) func(ctx context.Context, memberID, tileID string) design.Tile {
	if host.Studio == nil {
		return nil
	}
	return func(ctx context.Context, memberID, tileID string) design.Tile {
		return studio.Tile(ofMember{host.Studio, memberID}, pictures(host))(ctx, tileID)
	}
}

// ofMember is Studio with its tiles about one member, or the whole household for an empty id.
type ofMember struct {
	kernelstudio.API
	memberID string
}

func (m ofMember) Tile(ctx context.Context, tileID string, view kernelstudio.View) (kernelstudio.Shown, error) {
	view.MemberID = m.memberID
	return m.API.Tile(ctx, tileID, view)
}
