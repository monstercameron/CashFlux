// SPDX-License-Identifier: MIT

package docfile

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"io"
	"strings"
	"testing"
)

const liveSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="40" height="30" onload="alert(1)">` +
	`<script>alert(2)</script><image href="https://elsewhere.example/a.png"/><rect width="40" height="30"/></svg>`

func TestIsSVG(t *testing.T) {
	for name, c := range map[string]struct {
		data string
		want bool
	}{
		"a drawing":       {liveSVG, true},
		"with a prolog":   {"\xef\xbb\xbf<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?>\n<!-- made by hand -->\n<svg xmlns='http://www.w3.org/2000/svg'/>", true},
		"with a prefix":   {`<s:svg xmlns:s="http://www.w3.org/2000/svg"/>`, true},
		"of a program":    {`<!DOCTYPE svg PUBLIC "a" "b" [ <!ENTITY ns_svg "http://www.w3.org/2000/svg"> ]><svg xmlns="&ns_svg;" viewBox="0 0 1 1"/>`, true},
		"no namespace":    {`<svg/>`, false}, // browsers draw nothing for it
		"a page":          {`<html><body>` + liveSVG + `</body></html>`, false},
		"a page of XML":   {`<html xmlns="http://www.w3.org/1999/xhtml">` + liveSVG + `</html>`, false},
		"another element": {`<svg xmlns="http://www.w3.org/1999/xhtml"><script>1</script></svg>`, false},
		"other XML":       {`<?xml version="1.0"?><note/>`, false},
		"a picture":       {"\x89PNG\r\n\x1a\n", false},
		"nothing":         {"", false},
	} {
		if got := IsSVG([]byte(c.data)); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
		if (Framed([]byte(c.data)) != nil) != c.want {
			t.Errorf("%s: framed %q", name, Framed([]byte(c.data)))
		}
	}
}

// The frame is all that has an address of its own (#742). It is one picture and nothing else, and what
// it shows is the file as it is.
func TestFramedHoldsNothingThatRuns(t *testing.T) {
	framed := Framed([]byte(liveSVG))
	decoder, elements := xml.NewDecoder(bytes.NewReader(framed)), []string(nil)
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("%v in %s", err, framed)
		}
		element, ok := token.(xml.StartElement)
		if !ok {
			continue
		}
		elements = append(elements, element.Name.Local)
		for _, attr := range element.Attr {
			switch attr.Name.Local {
			case "xmlns", "width", "height":
			case "href":
				encoded, ok := strings.CutPrefix(attr.Value, "data:image/svg+xml;base64,")
				if data, err := base64.StdEncoding.DecodeString(encoded); !ok || err != nil || string(data) != liveSVG {
					t.Errorf("it shows %q, %v", data, err)
				}
			default:
				t.Errorf("the frame has %s=%q", attr.Name.Local, attr.Value)
			}
		}
	}
	if strings.Join(elements, " ") != "svg image" {
		t.Errorf("the frame has %q", elements)
	}
}

func TestFramedKeepsTheSize(t *testing.T) {
	for size, want := range map[string]string{
		`width="40" height="30"`:                        `width="40" height="30">`,
		`width="4cm" height="30.5mm" viewBox="0 0 1 1"`: `width="4cm" height="30.5mm">`,
		`viewBox="-5 0 120,80.5"`:                       `viewBox="0 0 120 80.5">`,
		`width="100%" height="100%" viewBox="0 0 9 8"`:  `viewBox="0 0 9 8">`,
		`width="40"`: `svg">`,
		`width="1&quot; onload=&quot;alert(1)" height="1"`: `svg">`,
		``: `svg">`,
	} {
		framed := string(Framed([]byte(`<svg xmlns="http://www.w3.org/2000/svg" ` + size + `/>`)))
		if head, _, _ := strings.Cut(framed, "<image"); !strings.HasSuffix(head, want) {
			t.Errorf("%s: %s", size, head)
		}
	}
}
