// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode"

	"github.com/monstercameron/GoWebFrameWerks/css"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

type fontFaceRule struct {
	family string
	file   string
	ranges [][2]rune
	glyphs map[rune]bool
}

// TestBundledFontsCoverEveryCurrencySymbol checks that every symbol and name internal/currency uses is
// covered by both bundled font families (CSS unicode-range and actual glyphs in the .woff2 files),
// and that the extra symbol subsets are not triggered by ordinary ASCII/Latin-1 text at startup.
func TestBundledFontsCoverEveryCurrencySymbol(t *testing.T) {
	faces := parseBundledFontFaces(t)
	byFamily := map[string][]fontFaceRule{}
	for _, f := range faces {
		byFamily[f.family] = append(byFamily[f.family], f)
	}
	for _, family := range []string{"Besley", "Libre Franklin"} {
		list := byFamily[family]
		if len(list) == 0 {
			t.Fatalf("no @font-face rules found for %q", family)
		}
		for _, c := range currency.List() {
			for _, r := range c.Symbol + c.Name {
				if unicode.IsSpace(r) {
					continue
				}
				if !familyCoversRune(list, r) {
					t.Errorf("%s lacks glyph %q (U+%04X) needed for %s (%s, %s)", family, r, r, c.Code, c.Symbol, c.Name)
				}
			}
		}
	}
	// Startup pages show Latin/USD/EUR/GBP/JPY text; the extra symbol subsets must stay unloaded
	// until one of their own codepoints appears.
	for _, f := range faces {
		if !strings.HasSuffix(f.file, "-symbols.woff2") {
			continue
		}
		for _, r := range []rune{'A', '0', '$', '€', '£', '¥'} {
			if rangesContain(f.ranges, r) {
				t.Errorf("%s unicode-range matches startup rune %q (U+%04X)", f.file, r, r)
			}
		}
	}
	for _, licence := range []string{"OFL-besley.txt", "OFL-librefranklin.txt", "OFL-merriweather.txt", "OFL-inter.txt"} {
		path := filepath.Join("..", "..", "..", "web", "fonts", "ledger", licence)
		if info, err := os.Stat(path); err != nil || info.Size() == 0 {
			t.Errorf("missing or empty font licence %s: %v", licence, err)
		}
	}
}

// TestBundledFontsCoverOwnInterfaceArrows checks that arrow glyphs rendered by CashFlux itself
// (→ in categorysign_picker, figure_ways, settings copy; ← ↑ ↓ → in help shortcuts) are present in
// both bundled font families rather than falling back to device fonts.
func TestBundledFontsCoverOwnInterfaceArrows(t *testing.T) {
	faces := parseBundledFontFaces(t)
	byFamily := map[string][]fontFaceRule{}
	for _, f := range faces {
		byFamily[f.family] = append(byFamily[f.family], f)
	}
	for _, family := range []string{"Besley", "Libre Franklin"} {
		for _, r := range []rune{'←', '↑', '→', '↓'} {
			if !familyCoversRune(byFamily[family], r) {
				t.Errorf("%s lacks CashFlux interface arrow %q (U+%04X)", family, r, r)
			}
		}
	}
}

func familyCoversRune(faces []fontFaceRule, r rune) bool {
	// CSS Fonts matches @font-face rules in reverse declaration order.
	for i := len(faces) - 1; i >= 0; i-- {
		if rangesContain(faces[i].ranges, r) && faces[i].glyphs[r] {
			return true
		}
	}
	return false
}

var (
	bundledFontsOnce sync.Once
	bundledFontsData []fontFaceRule
	bundledFontsErr  error
)

func parseBundledFontFaces(t *testing.T) []fontFaceRule {
	t.Helper()
	bundledFontsOnce.Do(func() {
		bundledFontsData, bundledFontsErr = loadBundledFontFaces()
	})
	if bundledFontsErr != nil {
		t.Fatal(bundledFontsErr)
	}
	return bundledFontsData
}

func loadBundledFontFaces() ([]fontFaceRule, error) {
	rendered := css.RenderGlobalCSS(design.GlobalCSS(design.Theme()))
	reBlock := regexp.MustCompile(`@font-face\s*\{([^}]+)\}`)
	reFamily := regexp.MustCompile(`font-family:\s*"?([^";]+?)"?\s*;`)
	reSrc := regexp.MustCompile(`url\("/fonts/ledger/([^"]+\.woff2)"\)`)
	reRange := regexp.MustCompile(`unicode-range:\s*([^;]+)`)
	var out []fontFaceRule
	for _, m := range reBlock.FindAllStringSubmatch(rendered, -1) {
		body := m[1]
		fm, sm, rm := reFamily.FindStringSubmatch(body), reSrc.FindStringSubmatch(body), reRange.FindStringSubmatch(body)
		if fm == nil || sm == nil || rm == nil {
			return nil, fmt.Errorf("incomplete @font-face block: %s", body)
		}
		path := filepath.Join("..", "..", "..", "web", "fonts", "ledger", sm[1])
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", path, err)
		}
		glyphs, err := woff2Codepoints(raw)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", path, err)
		}
		ranges, err := parseUnicodeRanges(rm[1])
		if err != nil {
			return nil, err
		}
		out = append(out, fontFaceRule{
			family: fm[1],
			file:   sm[1],
			ranges: ranges,
			glyphs: glyphs,
		})
	}
	return out, nil
}

func parseUnicodeRanges(spec string) ([][2]rune, error) {
	var out [][2]rune
	for part := range strings.SplitSeq(spec, ",") {
		s := strings.TrimSpace(part)
		s = strings.TrimPrefix(strings.ToUpper(s), "U+")
		if s == "" {
			continue
		}
		loStr, hiStr, hasDash := strings.Cut(s, "-")
		if !hasDash {
			hiStr = loStr
		}
		lo, err := strconv.ParseInt(loStr, 16, 32)
		if err != nil {
			return nil, fmt.Errorf("invalid unicode-range %q: %w", part, err)
		}
		hi, err := strconv.ParseInt(hiStr, 16, 32)
		if err != nil {
			return nil, fmt.Errorf("invalid unicode-range %q: %w", part, err)
		}
		out = append(out, [2]rune{rune(lo), rune(hi)})
	}
	return out, nil
}

func rangesContain(ranges [][2]rune, r rune) bool {
	return slices.ContainsFunc(ranges, func(span [2]rune) bool { return r >= span[0] && r <= span[1] })
}

func woff2Codepoints(raw []byte) (map[rune]bool, error) {
	if len(raw) < 48 || string(raw[:4]) != "wOF2" {
		return nil, fmt.Errorf("not a WOFF2 file")
	}
	numTables := int(binary.BigEndian.Uint16(raw[12:14]))
	compSize := int(binary.BigEndian.Uint32(raw[20:24]))
	pos, streamOff := 48, 0
	cmapOff, cmapLen := -1, 0
	for range numTables {
		if pos >= len(raw) {
			return nil, fmt.Errorf("truncated table directory")
		}
		flags := raw[pos]
		pos++
		tagIdx, xform := flags&0x3F, (flags>>6)&0x03
		if tagIdx == 63 {
			pos += 4
		}
		origLen, n, err := readBase128(raw[pos:])
		if err != nil {
			return nil, err
		}
		pos += n
		storedLen := origLen
		transformed := ((tagIdx == 10 || tagIdx == 11) && xform == 0) || (tagIdx != 10 && tagIdx != 11 && xform != 0)
		if transformed {
			storedLen, n, err = readBase128(raw[pos:])
			if err != nil {
				return nil, err
			}
			pos += n
		}
		if tagIdx == 0 {
			cmapOff, cmapLen = streamOff, storedLen
		}
		streamOff += storedLen
	}
	if cmapOff < 0 || pos+compSize > len(raw) {
		return nil, fmt.Errorf("missing cmap or truncated compressed stream")
	}
	decomp, err := brotliDecompress(raw[pos : pos+compSize])
	if err != nil {
		return nil, err
	}
	if cmapOff+cmapLen > len(decomp) {
		return nil, fmt.Errorf("cmap out of bounds (%d+%d > %d)", cmapOff, cmapLen, len(decomp))
	}
	return parseCmap(decomp[cmapOff : cmapOff+cmapLen])
}

func readBase128(b []byte) (int, int, error) {
	var val uint32
	for i := range min(len(b), 5) {
		c := b[i]
		if i == 0 && c == 0x80 {
			return 0, 0, fmt.Errorf("leading zero in UIntBase128")
		}
		val = (val << 7) | uint32(c&0x7F)
		if c&0x80 == 0 {
			return int(val), i + 1, nil
		}
	}
	return 0, 0, fmt.Errorf("unterminated UIntBase128")
}

func brotliDecompress(comp []byte) ([]byte, error) {
	if bin, err := exec.LookPath("brotli"); err == nil {
		cmd := exec.Command(bin, "-d", "-c")
		cmd.Stdin = bytes.NewReader(comp)
		var out, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("brotli -d: %w: %s", err, stderr.String())
		}
		return out.Bytes(), nil
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return nil, fmt.Errorf("neither brotli nor node is on PATH")
	}
	tmp, err := os.CreateTemp("", "woff2-*.br")
	if err != nil {
		return nil, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if _, err := tmp.Write(comp); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	cmd := exec.Command(node, "-e", `const fs=require("node:fs"),zlib=require("node:zlib");process.stdout.write(zlib.brotliDecompressSync(fs.readFileSync(process.argv[1])));`, tmpPath)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("node brotli: %w: %s", err, stderr.String())
	}
	return out.Bytes(), nil
}

func parseCmap(cmap []byte) (map[rune]bool, error) {
	if len(cmap) < 4 {
		return nil, fmt.Errorf("short cmap header")
	}
	numSub := int(binary.BigEndian.Uint16(cmap[2:4]))
	out := make(map[rune]bool)
	for i := range numSub {
		rec := 4 + i*8
		if rec+8 > len(cmap) {
			break
		}
		platform := binary.BigEndian.Uint16(cmap[rec : rec+2])
		encoding := binary.BigEndian.Uint16(cmap[rec+2 : rec+4])
		off := int(binary.BigEndian.Uint32(cmap[rec+4 : rec+8]))
		if platform != 0 && !(platform == 3 && (encoding == 1 || encoding == 10)) {
			continue
		}
		if off+2 > len(cmap) {
			continue
		}
		switch binary.BigEndian.Uint16(cmap[off : off+2]) {
		case 4:
			parseCmapFormat4(cmap[off:], out)
		case 12:
			parseCmapFormat12(cmap[off:], out)
		}
	}
	return out, nil
}

func parseCmapFormat4(sub []byte, out map[rune]bool) {
	if len(sub) < 14 {
		return
	}
	segCount := int(binary.BigEndian.Uint16(sub[6:8])) / 2
	endOff := 14
	startOff := endOff + segCount*2 + 2
	deltaOff := startOff + segCount*2
	rangeOff := deltaOff + segCount*2
	if rangeOff+segCount*2 > len(sub) {
		return
	}
	for i := range segCount {
		end := binary.BigEndian.Uint16(sub[endOff+i*2 : endOff+i*2+2])
		start := binary.BigEndian.Uint16(sub[startOff+i*2 : startOff+i*2+2])
		delta := binary.BigEndian.Uint16(sub[deltaOff+i*2 : deltaOff+i*2+2])
		ro := binary.BigEndian.Uint16(sub[rangeOff+i*2 : rangeOff+i*2+2])
		if start == 0xFFFF && end == 0xFFFF {
			continue
		}
		for cp := uint32(start); cp <= uint32(end); cp++ {
			var gid uint16
			if ro == 0 {
				gid = uint16(cp) + delta
			} else {
				idx := rangeOff + i*2 + int(ro) + int(cp-uint32(start))*2
				if idx+2 <= len(sub) {
					gid = binary.BigEndian.Uint16(sub[idx : idx+2])
					if gid != 0 {
						gid += delta
					}
				}
			}
			if gid != 0 {
				out[rune(cp)] = true
			}
		}
	}
}

func parseCmapFormat12(sub []byte, out map[rune]bool) {
	if len(sub) < 16 {
		return
	}
	nGroups := int(binary.BigEndian.Uint32(sub[12:16]))
	for i := range nGroups {
		off := 16 + i*12
		if off+12 > len(sub) {
			break
		}
		start := binary.BigEndian.Uint32(sub[off : off+4])
		end := binary.BigEndian.Uint32(sub[off+4 : off+8])
		for cp := start; cp <= end; cp++ {
			out[rune(cp)] = true
		}
	}
}
