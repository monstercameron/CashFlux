// SPDX-License-Identifier: MIT

package pdftext_test

import "testing"

// Programs write a page in many ways. What a person sees as a line is one here (#759).
func TestThePlacesOnAPageMakeItsLines(t *testing.T) {
	const want = "06/15 RENT -900.00\n06/16 CAFE -5.50"
	for name, stream := range map[string]string{
		"moves":            "BT /F1 9 Tf 72 700 Td (06/15 RENT -900.00) Tj 0 -12 Td (06/16 CAFE -5.50) Tj ET",
		"columns":          "BT /F1 9 Tf 72 700 Td (06/15) Tj 50 0 Td (RENT) Tj 200 0 Td (-900.00) Tj -250 -12 Td (06/16) Tj 50 0 Td (CAFE) Tj 200 0 Td (-5.50) Tj ET",
		"leading":          "BT /F1 9 Tf 12 TL 72 700 Td (06/15 RENT -900.00) Tj T* (06/16 CAFE -5.50) Tj ET",
		"next line":        "BT /F1 9 Tf 12 TL 72 700 Td (06/15 RENT -900.00) Tj (06/16 CAFE -5.50) ' ET",
		"TD sets it":       "BT /F1 9 Tf 72 712 Td 0 -12 TD (06/15 RENT -900.00) Tj T* (06/16 CAFE -5.50) Tj ET",
		"a block a line":   "BT /F1 9 Tf 1 0 0 1 72 700 Tm (06/15 RENT -900.00) Tj ET BT 1 0 0 1 72 688 Tm (06/16 CAFE -5.50) Tj ET",
		"size in matrix":   "BT /F1 1 Tf 9 0 0 9 72 700 Tm (06/15 RENT -900.00) Tj 0 -1.3 Td (06/16 CAFE -5.50) Tj ET",
		"upside down":      "1 0 0 -1 0 792 cm BT /F1 9 Tf 1 0 0 -1 72 92 Tm (06/15 RENT -900.00) Tj 1 0 0 -1 72 104 Tm (06/16 CAFE -5.50) Tj ET",
		"moved as a whole": "q 1 0 0 1 72 700 cm BT /F1 9 Tf (06/15 RENT -900.00) Tj ET Q q 1 0 0 1 72 688 cm BT /F1 9 Tf (06/16 CAFE -5.50) Tj ET Q",
		"kerning":          "BT /F1 9 Tf 72 700 Td [(06/15) -300 (RE) 15 (NT) -278 (-9) 5 (00.00)] TJ 0 -12 Td [(06/16) -300 (C) 70 (AFE) -300 (-5.50)] TJ ET",
		"bold drawn twice": "BT /F1 9 Tf 72 700 Td (06/15 RENT -900.00) Tj 0.3 0 Td (06/15 RENT -900.00) Tj -0.3 -12 Td (06/16 CAFE -5.50) Tj ET",
		"pieces of words":  "BT /F1 9 Tf 72 700 Td (06/15 RE) Tj 37.4 0 Td (NT -900.00) Tj 36.3 -12 Td ET BT 72 688 Td (06/16 CAFE -5.50) Tj ET",
		"a picture before": "BI /W 1 /H 1 ID (((EI( EI BT /F1 9 Tf 72 700 Td (06/15 RENT -900.00) Tj 0 -12 Td (06/16 CAFE -5.50) Tj ET",
		"no block":         "/F1 9 Tf (06/15 RENT -900.00) Tj 0 -12 Td (06/16 CAFE -5.50) Tj",
	} {
		if got := inTime(t, name, stream); got != want {
			t.Errorf("%s: got %q", name, got)
		}
	}
}

func TestWhatAPieceOfAnAmountCanBe(t *testing.T) {
	for stream, want := range map[string]string{
		"(MARKET ET BT 12) Tj":        "MARKET ET BT 12",
		"[(a]b) -300 (c)] TJ":         "a]b c",
		"(-) Tj 3 0 Td (900.00) Tj":   "-900.00",       // right beside it
		"(-) Tj 40 0 Td (900.00) Tj":  "-\uFFFD900.00", // a minus or a dash
		"($) Tj 40 0 Td (900.00) Tj":  "$ 900.00",
		"(1) Tj 5 0 Td (234.50) Tj":   "1\uFFFD234.50", // one number or two
		"(12) Tj 60 0 Td (5.00) Tj":   "12 5.00",
		"(900.00) Tj 40 0 Td (CR) Tj": "900.00 CR",
		"[(-) -300 (900.00)] TJ":      "-\uFFFD900.00",
		"(50) Tj -30 0 Td (Rent) Tj":  "50\nRent",
	} {
		if got := inTime(t, stream, "BT /F1 9 Tf 300 700 Td "+stream+" ET"); got != want {
			t.Errorf("%s: got %q, want %q", stream, got, want)
		}
	}
}
