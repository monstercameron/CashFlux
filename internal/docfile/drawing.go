// SPDX-License-Identifier: MIT

package docfile

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"io"
	"regexp"
	"strings"
)

// SVG is the media type of drawings that can hold scripts and links. Check refuses them. Earlier
// versions kept them, and those are still shown, as Framed makes them.
const SVG = "image/svg+xml"

const svgSpace = "http://www.w3.org/2000/svg"

// IsSVG reports whether the contents are an SVG drawing, whatever their name and type say. A page that
// holds a drawing is none.
func IsSVG(data []byte) bool {
	_, ok := svgRoot(data)
	return ok
}

// svgRoot returns the outermost element of an SVG drawing.
func svgRoot(data []byte) (xml.StartElement, bool) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = false // drawing programs write names of their own for the namespace: xmlns="&ns_svg;"
	decoder.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	for {
		token, err := decoder.Token()
		if err != nil {
			return xml.StartElement{}, false
		}
		if root, ok := token.(xml.StartElement); ok {
			known := root.Name.Space == svgSpace || strings.HasPrefix(root.Name.Space, "&")
			return root, known && root.Name.Local == "svg"
		}
	}
}

var (
	svgLength  = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,6})?(px|pt|pc|mm|cm|in)?$`)
	svgViewBox = regexp.MustCompile(`^\s*-?[0-9.]+[\s,]+-?[0-9.]+[\s,]+([0-9]{1,6}(?:\.[0-9]+)?)[\s,]+([0-9]{1,6}(?:\.[0-9]+)?)\s*$`)
)

// Framed returns a drawing of the same size that shows this one as a picture inside it, or nil when the
// contents are no SVG drawing. A browser runs no script in such a picture and loads nothing for it, and
// that stays so when a person opens the address of the frame by itself, which runs what is in a drawing.
func Framed(data []byte) []byte {
	root, ok := svgRoot(data)
	if !ok {
		return nil
	}
	var width, height, size string
	for _, attr := range root.Attr {
		value := strings.TrimSpace(attr.Value)
		switch {
		case attr.Name.Space != "":
		case attr.Name.Local == "width" && svgLength.MatchString(value):
			width = value
		case attr.Name.Local == "height" && svgLength.MatchString(value):
			height = value
		case attr.Name.Local == "viewBox":
			if box := svgViewBox.FindStringSubmatch(value); box != nil {
				size = ` viewBox="0 0 ` + box[1] + ` ` + box[2] + `"`
			}
		}
	}
	if width != "" && height != "" {
		size = ` width="` + width + `" height="` + height + `"`
	}
	return []byte(`<svg xmlns="` + svgSpace + `"` + size + `><image width="100%" height="100%" href="data:` + SVG + `;base64,` +
		base64.StdEncoding.EncodeToString(data) + `"/></svg>`)
}
