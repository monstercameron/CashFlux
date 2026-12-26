// SPDX-License-Identifier: MIT

package importai

import (
	"bytes"
	"image"
	_ "image/gif" // DecodeConfig reads how large pictures of these kinds are
	_ "image/jpeg"
	_ "image/png"
	"strings"

	"github.com/monstercameron/CashFlux/internal/aicost"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/pdftext"
)

const (
	// answerTokens is a page of lines. An answer is rarely longer.
	answerTokens = 4000
	// mostAnswer and mostFileAnswer are what a request allows for the answer and the thinking before it,
	// to a picture or a list of texts, and to a file with pages. Every model with a known price can write
	// that much.
	mostAnswer, mostFileAnswer = 16_000, 64_000
	// framing is what the service adds to the texts of a request.
	framing = 1000
)

// A service sees a picture as squares and counts a little more than one token for each. The numbers are
// those of OpenAI's guide to pictures, of December 2026.
const (
	square = 32
	// mostSquares is what one picture can have. The service refuses more.
	mostSquares = 30_000
	// fewSquares is what the smaller models make a picture fit into.
	fewSquares = 2500
	// perSquare and mostPerSquare are hundredths of a token.
	perSquare, mostPerSquare = 120, 172
)

const (
	// pageTokens is more than one page of a file takes, as text and as a picture.
	pageTokens = 26_000
	// mostPages stands for a file whose pages cannot be counted.
	mostPages = 100
	// roomTokens is what fits into a request to the largest model.
	roomTokens = 1_050_000
	// longTokens is where a request begins to be a long one, which costs twice as much for what is sent and
	// half as much again for the answer.
	longTokens = 272_000
)

// Size is how many tokens a request takes.
type Size struct {
	// In and Out are about what is sent and answered. In is 0 for a file with pages, because what they take
	// depends on what is on them.
	In, Out int64
	// MostIn and MostOut are never exceeded, if the request holds the answer to MostOut.
	MostIn, MostOut int64
}

// SizeOf returns how large a request with a file, or with none, and so many bytes of text is.
func SizeOf(model, mime string, file []byte, textBytes int) Size {
	text := int64(textBytes)
	// A token is at least one byte, and about three.
	out := Size{In: text/3 + 1, Out: answerTokens, MostIn: text + framing, MostOut: mostAnswer}
	switch {
	case isTextMIME(mime):
		total := text + int64(len(file))
		out.In, out.MostIn = total/3+1, total+framing
	case strings.HasPrefix(mime, "image/"):
		squares := squaresOf(file)
		out.MostIn += squares * mostPerSquare / 100
		if smaller(model) {
			squares = min(squares, fewSquares)
		}
		out.In += squares * perSquare / 100
	case mime != "":
		pages := pdftext.Pages(file)
		if pages == 0 || pages > mostPages {
			pages = mostPages
		}
		out.In, out.MostIn, out.MostOut = 0, out.MostIn+int64(pages)*pageTokens, mostFileAnswer
	}
	out.MostIn = min(out.MostIn, roomTokens)
	return out
}

func isTextMIME(mime string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(mime)), "text/")
}

// squaresOf returns how many squares cover a picture. One of a kind that cannot be read here has as many as
// there can be.
func squaresOf(file []byte) int64 {
	c, _, err := image.DecodeConfig(bytes.NewReader(file))
	if err != nil || c.Width <= 0 || c.Height <= 0 || c.Width > square*mostSquares || c.Height > square*mostSquares {
		return mostSquares
	}
	across, down := int64((c.Width+square-1)/square), int64((c.Height+square-1)/square)
	return min(across*down, mostSquares)
}

// smaller reports whether a model makes large pictures smaller.
func smaller(model string) bool {
	return strings.HasPrefix(model, "gpt-5.4") || strings.HasPrefix(model, "o4-")
}

// Cost is what a request costs in billionths of a dollar, with these prices for one token.
func Cost(inPrice, outPrice, in, out int64) (int64, error) {
	if in > longTokens {
		var err error
		if inPrice, err = money.Mul(inPrice, 2); err != nil {
			return 0, err
		}
		half := outPrice/2 + outPrice%2
		if outPrice, err = money.Add(outPrice, half); err != nil {
			return 0, err
		}
	}
	return aicost.Tokens(inPrice, outPrice, in, out)
}
