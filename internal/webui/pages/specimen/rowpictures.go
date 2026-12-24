// SPDX-License-Identifier: MIT

package specimen

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strconv"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/GoWebFrameWidgets/kit"

	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// rowPicturesView is a long list of files: photos, one that is not a picture, one that cannot be read
// and one without a file.
func rowPicturesView(ctx context.Context, _ *router.Context) h.Node {
	rows := make([]design.Row, 60)
	for i := range rows {
		id := strconv.Itoa(i)
		rows[i] = design.Row{ID: id, Title: "Receipt " + id, Href: "?open=" + id, Facts: []design.Fact{{Text: "Dec 14"}, {Text: "1.2 MB"}},
			Picture: &design.RowPicture{ID: id, Icon: design.IconPicture, Load: shade}}
	}
	rows[1].Title, rows[2].Title, rows[3].Title, rows[4].Title = "A contract as PDF", "A file that cannot be read", "Without a file", "A table"
	rows[1].Picture.Icon, rows[3].Picture = design.IconFile, &design.RowPicture{Icon: design.IconFile}
	rows[4].Picture = &design.RowPicture{Icon: design.IconTable}
	return show(ctx, design.Rows(ctx, design.RowsOpts{Title: kit.Lit("Files"), Label: kit.Lit("Files"), Rows: rx.Const(rows)}))
}

// shade draws a photo of its own for every file.
func shade(_ context.Context, id string) (design.PickedFile, error) {
	n, err := strconv.Atoi(id)
	switch {
	case err != nil || n == 2:
		return design.PickedFile{}, errors.New("the file is gone")
	case n == 1:
		return design.PickedFile{Name: "contract.pdf", MIME: "application/pdf", Data: []byte("%PDF")}, nil
	}
	const width, height = 320, 240
	picture := image.NewGray(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			picture.SetGray(x, y, color.Gray{Y: uint8(x*(n%5+1)/4 + y/2)}) // #nosec G115 -- a made-up picture may wrap round
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		return design.PickedFile{}, err
	}
	return design.PickedFile{Name: id + ".png", MIME: "image/png", Data: out.Bytes()}, nil
}
