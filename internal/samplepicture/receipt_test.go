// SPDX-License-Identifier: MIT

package samplepicture

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func TestReceipt(t *testing.T) {
	slip := Slip{Shop: "Greenfield Market", When: "Jun 22, 2026", Total: "$142.80"}
	for i := range 8 {
		slip.Items = append(slip.Items, Item{"Rice and pasta", fmt.Sprintf("$1%d.30", i)})
	}
	for name, s := range map[string]Slip{"receipt": slip, "receipt-empty": {Shop: "Shop", Total: "$0.00"}} {
		picture := opened(t, name, Receipt(s), image.Pt(SlipWidth, SlipHeight))
		if _, _, _, a := picture.At(0, 0).RGBA(); a != 0 {
			t.Error("the corner is not clear")
		}
		// Nothing runs over the edge of the paper.
		for y := 40; y < SlipHeight-40; y++ {
			for _, x := range []int{slipEdge / 2, SlipWidth - slipEdge/2} {
				if !is(picture, x, y, 0xfaf8f2) {
					t.Fatalf("%s: something stands at %d, %d", name, x, y)
				}
			}
		}
	}
	if small.width("Rice and pasta")+small.width("$142.80") > SlipWidth-2*slipEdge-apart {
		t.Error("a name touches its amount")
	}
}

// Every part of the file stands where its table says, and the page is as long as it says: a reader
// that has to guess shows a warning.
func TestLetter(t *testing.T) {
	file := Letter(`Bab(y)list \ Co`, []string{"Thank you.", "", "Dresser\t$420.00"})
	if dir := os.Getenv("SAMPLE_PICTURES"); dir != "" {
		if err := os.WriteFile(filepath.Join(dir, "letter.pdf"), file, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	number := func(pattern string) int {
		found := regexp.MustCompile(pattern).FindSubmatch(file)
		if found == nil {
			t.Fatalf("no %s in\n%s", pattern, file)
		}
		n, _ := strconv.Atoi(string(found[1]))
		return n
	}
	if table := number(`startxref\n(\d+)\n%%EOF\n$`); !bytes.HasPrefix(file[table:], []byte("xref\n0 7\n")) {
		t.Errorf("no table at %d", table)
	}
	for i, row := range regexp.MustCompile(`(\d{10}) 00000 n \n`).FindAllSubmatch(file, -1) {
		at, _ := strconv.Atoi(string(row[1]))
		if !bytes.HasPrefix(file[at:], fmt.Appendf(nil, "%d 0 obj\n", i+1)) {
			t.Errorf("part %d is not at %d", i+1, at)
		}
	}
	_, page, _ := strings.Cut(string(file), "stream\n")
	page, _, _ = strings.Cut(page, "endstream")
	if len(page) != number(`/Length (\d+)`) {
		t.Errorf("the page has %d bytes", len(page))
	}
	if !strings.Contains(page, `(Bab\(y\)list \\ Co)`) || !strings.Contains(page, "460 620 Td ($420.00)") {
		t.Error(page)
	}
}
