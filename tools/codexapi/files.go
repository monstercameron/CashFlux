// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

type fileAttachment struct {
	Filename string `json:"filename"`
	FileData string `json:"file_data"`
}

type preparedRequest struct {
	prompt   string
	imgPaths []string
	addDir   bool
}

type partCollector struct {
	dir    string
	imgIdx int
	texts  []string
	imgs   []string
	addDir bool
}

func (c *partCollector) addFile(f *fileAttachment) error {
	if f == nil || strings.TrimSpace(f.FileData) == "" {
		return errors.New("file part missing file_data")
	}
	data, mimeType, err := decodeFileData(f.FileData)
	if err != nil {
		return err
	}
	name := safeFilename(f.Filename, mimeType)
	if mimeType == "" {
		mimeType = baseMIME(http.DetectContentType(data))
	}
	if strings.HasPrefix(mimeType, "image/") {
		ext := imageExtension(strings.TrimPrefix(mimeType, "image/"))
		return c.writeImage(data, ext)
	}
	if isTextPayload(mimeType, name, data) {
		body := strings.TrimRight(string(data), "\r\n")
		c.texts = append(c.texts, fmt.Sprintf("--- File: %s ---\n%s\n--- End file ---", name, body))
		return nil
	}
	c.imgIdx++
	path := filepath.Join(c.dir, fmt.Sprintf("file-%d-%s", c.imgIdx, name))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write attachment temp file: %w", err)
	}
	c.addDir = true
	c.texts = append(c.texts, fmt.Sprintf("Attached file: %s (saved at %s). Inspect this file to answer the request.", name, path))
	return nil
}

func (c *partCollector) writeImage(data []byte, ext string) error {
	c.imgIdx++
	path := filepath.Join(c.dir, fmt.Sprintf("image-%d%s", c.imgIdx, ext))
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write image temp file: %w", err)
	}
	c.imgs = append(c.imgs, path)
	return nil
}

func decodeFileData(raw string) ([]byte, string, error) {
	if strings.HasPrefix(raw, "data:") {
		meta, payload, ok := strings.Cut(strings.TrimPrefix(raw, "data:"), ",")
		if !ok {
			return nil, "", errors.New("malformed data URL in file_data")
		}
		if strings.HasSuffix(strings.ToLower(meta), ";base64") {
			mimePart := meta[:len(meta)-len(";base64")]
			data, err := base64.StdEncoding.DecodeString(payload)
			if err != nil {
				return nil, "", fmt.Errorf("decode base64 file_data: %w", err)
			}
			return data, baseMIME(mimePart), nil
		}
		return []byte(payload), baseMIME(meta), nil
	}
	trimmed := strings.TrimSpace(raw)
	if dec, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(dec) > 0 && looksDecodedFile(dec) {
		return dec, "", nil
	}
	return []byte(raw), "", nil
}

func baseMIME(meta string) string {
	mimeType, _, _ := strings.Cut(meta, ";")
	return strings.ToLower(strings.TrimSpace(mimeType))
}

func looksDecodedFile(data []byte) bool {
	if bytes.HasPrefix(data, []byte("%PDF-")) {
		return true
	}
	if strings.HasPrefix(http.DetectContentType(data), "image/") {
		return true
	}
	if bytes.Contains(data, []byte{0}) || !utf8.Valid(data) {
		return false
	}
	for _, b := range data {
		if b < 0x20 && b != '\t' && b != '\n' && b != '\r' {
			return false
		}
	}
	return true
}

func isTextPayload(mimeType, filename string, data []byte) bool {
	ext := strings.ToLower(filepath.Ext(filename))
	if mimeType == "application/pdf" || ext == ".pdf" {
		return false
	}
	if bytes.Contains(data, []byte{0}) || !utf8.Valid(data) {
		return false
	}
	if strings.HasPrefix(mimeType, "text/") || mimeType == "application/json" || mimeType == "application/csv" || mimeType == "application/xml" {
		return true
	}
	switch ext {
	case ".csv", ".txt", ".tsv", ".ofx", ".qfx", ".json", ".xml", ".md":
		return true
	}
	return true
}

func safeFilename(name, mimeType string) string {
	base := filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	var b strings.Builder
	for _, r := range base {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	clean := strings.Trim(b.String(), ".")
	if clean == "" {
		if mimeType == "application/pdf" {
			return "attachment.pdf"
		}
		return "attachment"
	}
	return clean
}
