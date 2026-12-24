// SPDX-License-Identifier: MIT

package pdftext

import (
	"bytes"
	"regexp"
	"strconv"
)

var (
	// pageObject finds the object of one page, and not that of a list of pages.
	pageObject = regexp.MustCompile(`/Type\s*/Page[^A-Za-z]`)
	// counted finds how many pages such a list says it has. Other lists count too, so it can be more.
	counted = regexp.MustCompile(`/Count\s+(\d{1,6})\b`)
)

// Pages returns how many pages a PDF has, or a little more: a page that was changed later is in the file
// twice. 0 means that they cannot be counted, because the file is encrypted or damaged.
func Pages(data []byte) int {
	if !bytes.HasPrefix(data, []byte("%PDF")) || bytes.Contains(data, []byte("/Encrypt")) {
		return 0
	}
	objects, said := 0, 0
	look := func(part []byte) {
		objects += len(pageObject.FindAll(part, -1))
		for _, found := range counted.FindAllSubmatch(part, -1) {
			if n, err := strconv.Atoi(string(found[1])); err == nil {
				said = max(said, n)
			}
		}
	}
	for _, packed := range extractStreams(data) {
		look(packed) // newer files keep their objects packed together
	}
	for { // The rest is what lies between the streams, so that nothing is counted twice.
		before, after, found := bytes.Cut(data, []byte("stream"))
		_, rest, closed := bytes.Cut(after, []byte("endstream"))
		if !found || !closed {
			look(data)
			break
		}
		look(before)
		data = rest
	}
	return max(objects, said)
}
