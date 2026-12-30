// SPDX-License-Identifier: MIT

// genicons deterministically renders CashFlux's favicon and install icons from web/favicon.svg.
package main

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type icon struct {
	name string
	size int
	mode string
}

var icons = []icon{
	{name: "favicon-16.png", size: 16, mode: "rounded"},
	{name: "favicon-32.png", size: 32, mode: "rounded"},
	{name: "icon-192.png", size: 192, mode: "rounded"},
	{name: "icon-512.png", size: 512, mode: "rounded"},
	{name: "icon-maskable-192.png", size: 192, mode: "maskable"},
	{name: "icon-maskable-512.png", size: 512, mode: "maskable"},
	{name: "apple-touch-icon.png", size: 180, mode: "apple"},
	{name: "badge-72.png", size: 72, mode: "badge"},
}

type dialSVG struct {
	viewSize float64
	bgColor  color.NRGBA
	bgRadius float64
	ring     ringShape
	needle   lineShape
	hub      hubShape
}

type ringShape struct {
	cx, cy, r   float64
	strokeWidth float64
	color       color.NRGBA
}

type lineShape struct {
	x1, y1, x2, y2 float64
	strokeWidth    float64
	color          color.NRGBA
}

type hubShape struct {
	cx, cy, r float64
	color     color.NRGBA
}

type svgDoc struct {
	ViewBox string      `xml:"viewBox,attr"`
	Rects   []svgRect   `xml:"rect"`
	Circles []svgCircle `xml:"circle"`
	Lines   []svgLine   `xml:"line"`
}

type svgRect struct {
	Width  float64 `xml:"width,attr"`
	Height float64 `xml:"height,attr"`
	RX     float64 `xml:"rx,attr"`
	Fill   string  `xml:"fill,attr"`
}

type svgCircle struct {
	CX          float64 `xml:"cx,attr"`
	CY          float64 `xml:"cy,attr"`
	R           float64 `xml:"r,attr"`
	Fill        string  `xml:"fill,attr"`
	Stroke      string  `xml:"stroke,attr"`
	StrokeWidth float64 `xml:"stroke-width,attr"`
}

type svgLine struct {
	X1          float64 `xml:"x1,attr"`
	Y1          float64 `xml:"y1,attr"`
	X2          float64 `xml:"x2,attr"`
	Y2          float64 `xml:"y2,attr"`
	Stroke      string  `xml:"stroke,attr"`
	StrokeWidth float64 `xml:"stroke-width,attr"`
}

func main() {
	root := filepath.Join("web")
	dial, err := parseDialSVG(filepath.Join(root, "favicon.svg"))
	if err != nil {
		fail(fmt.Errorf("parse favicon.svg: %w", err))
	}
	for _, asset := range icons {
		data, err := renderPNG(dial, asset.size, asset.mode)
		if err != nil {
			fail(err)
		}
		if err := os.WriteFile(filepath.Join(root, asset.name), data, 0o644); err != nil {
			fail(fmt.Errorf("write %s: %w", asset.name, err))
		}
	}
	ico, err := renderICO(dial)
	if err != nil {
		fail(err)
	}
	if err := os.WriteFile(filepath.Join(root, "favicon.ico"), ico, 0o644); err != nil {
		fail(fmt.Errorf("write favicon.ico: %w", err))
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

func parseDialSVG(path string) (dialSVG, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return dialSVG{}, err
	}
	var doc svgDoc
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return dialSVG{}, err
	}
	fields := strings.Fields(doc.ViewBox)
	if len(fields) != 4 {
		return dialSVG{}, fmt.Errorf("invalid viewBox %q", doc.ViewBox)
	}
	w, err := strconv.ParseFloat(fields[2], 64)
	if err != nil || w <= 0 {
		return dialSVG{}, fmt.Errorf("invalid viewBox width %q", fields[2])
	}
	h, err := strconv.ParseFloat(fields[3], 64)
	if err != nil || h != w {
		return dialSVG{}, fmt.Errorf("non-square viewBox %q", doc.ViewBox)
	}
	if len(doc.Rects) != 1 {
		return dialSVG{}, fmt.Errorf("expected 1 background rect, got %d", len(doc.Rects))
	}
	bgColor, err := parseHexColor(doc.Rects[0].Fill)
	if err != nil {
		return dialSVG{}, fmt.Errorf("background fill: %w", err)
	}
	if len(doc.Lines) != 1 {
		return dialSVG{}, fmt.Errorf("expected 1 needle line, got %d", len(doc.Lines))
	}
	needleColor, err := parseHexColor(doc.Lines[0].Stroke)
	if err != nil {
		return dialSVG{}, fmt.Errorf("needle stroke: %w", err)
	}
	var dial dialSVG
	dial.viewSize = w
	dial.bgColor = bgColor
	dial.bgRadius = doc.Rects[0].RX
	dial.needle = lineShape{
		x1: doc.Lines[0].X1, y1: doc.Lines[0].Y1,
		x2: doc.Lines[0].X2, y2: doc.Lines[0].Y2,
		strokeWidth: doc.Lines[0].StrokeWidth, color: needleColor,
	}
	var hasRing, hasHub bool
	for _, c := range doc.Circles {
		if c.Fill == "none" && c.Stroke != "" {
			col, err := parseHexColor(c.Stroke)
			if err != nil {
				return dialSVG{}, fmt.Errorf("ring stroke: %w", err)
			}
			dial.ring = ringShape{cx: c.CX, cy: c.CY, r: c.R, strokeWidth: c.StrokeWidth, color: col}
			hasRing = true
		} else if c.Fill != "" && c.Fill != "none" {
			col, err := parseHexColor(c.Fill)
			if err != nil {
				return dialSVG{}, fmt.Errorf("hub fill: %w", err)
			}
			dial.hub = hubShape{cx: c.CX, cy: c.CY, r: c.R, color: col}
			hasHub = true
		}
	}
	if !hasRing || !hasHub {
		return dialSVG{}, fmt.Errorf("expected ring and center hub circles (hasRing=%t, hasHub=%t)", hasRing, hasHub)
	}
	return dial, nil
}

func parseHexColor(s string) (color.NRGBA, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return color.NRGBA{}, fmt.Errorf("unsupported color %q", s)
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return color.NRGBA{}, err
	}
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 255}, nil // #nosec G115 -- six hex digits; each part is one byte of them.
}

const (
	maskableScale = 0.8
	badgeScale    = 1.15
)

func renderPNG(dial dialSVG, size int, mode string) ([]byte, error) {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	const samples = 4
	half := dial.viewSize / 2
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a int
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					px := (float64(x) + (float64(sx)+0.5)/samples) / float64(size) * dial.viewSize
					py := (float64(y) + (float64(sy)+0.5)/samples) / float64(size) * dial.viewSize
					if mode == "badge" {
						gx := (px-half)/badgeScale + half
						gy := (py-half)/badgeScale + half
						if dialMarkContains(dial, gx, gy) {
							r += 255
							g += 255
							b += 255
							a += 255
						}
						continue
					}
					inside := mode != "rounded" || roundedRectContains(px, py, dial.viewSize, dial.viewSize, dial.bgRadius)
					if !inside {
						continue
					}
					gx, gy := px, py
					if mode == "maskable" {
						gx = (gx-half)/maskableScale + half
						gy = (gy-half)/maskableScale + half
					}
					c := sampleDial(dial, gx, gy)
					r += int(c.R)
					g += int(c.G)
					b += int(c.B)
					a += int(c.A)
				}
			}
			count := samples * samples
			if a == 0 {
				img.SetNRGBA(x, y, color.NRGBA{})
				continue
			}
			covered := a / 255
			// #nosec G115 -- covered averages of 8-bit channels stay in [0,255]; a/count is also in that range.
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(r / covered), G: uint8(g / covered), B: uint8(b / covered), A: uint8(a / count)})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("encode %dx%d PNG: %w", size, size, err)
	}
	return out.Bytes(), nil
}

// dialMarkContains reports whether (x, y) lies on the dial ring, needle or center hub.
func dialMarkContains(dial dialSVG, x, y float64) bool {
	if math.Hypot(x-dial.hub.cx, y-dial.hub.cy) <= dial.hub.r {
		return true
	}
	if segmentDistance(x, y, dial.needle.x1, dial.needle.y1, dial.needle.x2, dial.needle.y2) <= dial.needle.strokeWidth/2 {
		return true
	}
	return math.Abs(math.Hypot(x-dial.ring.cx, y-dial.ring.cy)-dial.ring.r) <= dial.ring.strokeWidth/2
}

// sampleDial evaluates painter's-order layers matching favicon.svg: paper, ring, red needle, center hub.
func sampleDial(dial dialSVG, x, y float64) color.NRGBA {
	if math.Hypot(x-dial.hub.cx, y-dial.hub.cy) <= dial.hub.r {
		return dial.hub.color
	}
	if segmentDistance(x, y, dial.needle.x1, dial.needle.y1, dial.needle.x2, dial.needle.y2) <= dial.needle.strokeWidth/2 {
		return dial.needle.color
	}
	if math.Abs(math.Hypot(x-dial.ring.cx, y-dial.ring.cy)-dial.ring.r) <= dial.ring.strokeWidth/2 {
		return dial.ring.color
	}
	return dial.bgColor
}

func segmentDistance(x, y, ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	length := dx*dx + dy*dy
	t := 0.0
	if length > 0 {
		t = math.Max(0, math.Min(1, ((x-ax)*dx+(y-ay)*dy)/length))
	}
	return math.Hypot(x-(ax+t*dx), y-(ay+t*dy))
}

func roundedRectContains(x, y, w, h, radius float64) bool {
	cx := math.Max(radius, math.Min(w-radius, x))
	cy := math.Max(radius, math.Min(h-radius, y))
	return math.Hypot(x-cx, y-cy) <= radius
}

func renderICO(dial dialSVG) ([]byte, error) {
	var entries [][]byte
	for _, size := range []int{16, 32, 48} {
		data, err := renderPNG(dial, size, "rounded")
		if err != nil {
			return nil, err
		}
		entries = append(entries, data)
	}
	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))
	// #nosec G115 -- entries is the fixed three-element set of 16, 32 and 48 px icons.
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(entries)))
	// #nosec G115 -- the fixed-size ICO directory is 6 + 16*3 bytes.
	offset := uint32(6 + 16*len(entries))
	for i, data := range entries {
		size := []byte{16, 32, 48}[i]
		_ = out.WriteByte(size)
		_ = out.WriteByte(size)
		_ = out.WriteByte(0)
		_ = out.WriteByte(0)
		_ = binary.Write(&out, binary.LittleEndian, uint16(1))
		_ = binary.Write(&out, binary.LittleEndian, uint16(32))
		// #nosec G115 -- each data slice is a PNG rendered at one of the fixed 16, 32 or 48 px sizes.
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(data)))
		_ = binary.Write(&out, binary.LittleEndian, offset)
		// #nosec G115 -- cumulative fixed-size icon PNG payloads fit in the ICO uint32 offset field.
		offset += uint32(len(data))
	}
	for _, data := range entries {
		_, _ = out.Write(data)
	}
	return out.Bytes(), nil
}
