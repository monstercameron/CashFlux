// SPDX-License-Identifier: MIT

package pdftext

import (
	"bytes"
	"regexp"
)

var (
	// contents finds the streams that a page is drawn with: one, or a list of them.
	contents = regexp.MustCompile(`/Contents\s*(\[[^\]]*\]|\d+\s+\d+\s+R)`)
	refers   = regexp.MustCompile(`(\d+)\s+\d+\s+R`)
	begins   = regexp.MustCompile(`(\d+)\s+\d+\s+obj\b`)
	paints   = regexp.MustCompile(`(?:^|\s)Do(?:\s|$)`)
)

// Pictures returns how many pages show a picture and no text, like a page that was scanned. ExtractText
// has nothing of them. A page that cannot be told is not counted.
func Pictures(data []byte) int {
	if !bytes.HasPrefix(data, []byte("%PDF")) || bytes.Contains(data, []byte("/Encrypt")) {
		return 0
	}
	streams, objects := numbered(data)
	n := 0
	for _, object := range objects {
		if !pageObject.Match(object) {
			continue
		}
		found := contents.FindSubmatch(object)
		if found == nil {
			continue
		}
		text, picture, known := false, false, true
		for _, ref := range refers.FindAllSubmatch(found[1], -1) {
			drawn := extractStreams(streams[string(ref[1])])
			if len(drawn) != 1 {
				known = false
				break
			}
			text = text || readPage(string(drawn[0])) != ""
			picture = picture || paints.Match(drawn[0])
		}
		if known && picture && !text {
			n++
		}
	}
	return n
}

// numbered returns the objects of a PDF: those with a stream by their number, and the others. Newer files
// keep these packed together in a stream.
func numbered(data []byte) (streams map[string][]byte, objects [][]byte) {
	streams = map[string][]byte{}
	at := begins.FindAllSubmatchIndex(data, -1)
	for i, found := range at {
		end := len(data)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		if object := data[found[1]:end]; bytes.Contains(object, []byte("endstream")) {
			streams[string(data[found[2]:found[3]])] = object
		} else {
			objects = append(objects, object)
		}
	}
	for _, packed := range extractStreams(data) {
		if pageObject.Match(packed) {
			objects = append(objects, dictionaries(packed)...)
		}
	}
	return streams, objects
}

// dictionaries returns the outermost << … >> of a text.
func dictionaries(text []byte) [][]byte {
	var out [][]byte
	depth, from := 0, 0
	for i := 0; i+1 < len(text); i++ {
		switch {
		case text[i] == '<' && text[i+1] == '<':
			if depth == 0 {
				from = i
			}
			depth++
			i++
		case text[i] == '>' && text[i+1] == '>' && depth > 0:
			i++
			if depth--; depth == 0 {
				out = append(out, text[from:i+1])
			}
		}
	}
	return out
}
