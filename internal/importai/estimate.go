// SPDX-License-Identifier: MIT

package importai

import (
	"math"
	"strings"

	"github.com/monstercameron/CashFlux/internal/ai"
)

// A picture is sent in full detail, and an answer is rarely longer than a page of lines. Both are taken
// on the high side.
const (
	pictureTokens = 3000
	answerTokens  = 4000
)

// EstimateCents returns about what a request costs in cents, rounded up. It is not known for a model
// without a price, and for a file with pages, because their number is not known.
func EstimateCents(model, mime string, textBytes int) (int64, bool) {
	usage := ai.Usage{PromptTokens: textBytes/3 + 1, CompletionTokens: answerTokens}
	switch {
	case strings.HasPrefix(mime, "image/"):
		usage.PromptTokens += pictureTokens
	case mime != "":
		return 0, false
	}
	cost, known := ai.EstimateCostUSD(model, usage)
	return int64(math.Ceil(cost * 100)), known
}
