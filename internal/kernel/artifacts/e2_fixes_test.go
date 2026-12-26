// SPDX-License-Identifier: MIT

package artifacts_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
)

func TestDamagedPictureDistinguishedFromScript(t *testing.T) {
	_, _, api := start(t)
	_, err := api.Add(t.Context(), artifacts.Draft{
		FileID: "bad-img",
		Upload: artifacts.Upload{Name: "fake.png", MIME: "image/png", Data: []byte("not really a png")},
	})
	wantProblem(t, err, "artifacts.problem.picture")

	_, err = api.Add(t.Context(), artifacts.Draft{
		FileID: "xss-img",
		Upload: artifacts.Upload{Name: "fake.png", MIME: "image/png", Data: []byte("<script>alert(1)</script>")},
	})
	wantProblem(t, err, artifacts.ProblemType)
}
