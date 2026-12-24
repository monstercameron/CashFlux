// SPDX-License-Identifier: MIT

package docfile

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"path"
	"strings"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/domain"
)

// Record checks a file as Check does and returns what the household notes about it: its name, kind,
// type, size and digest, and the rows of a table. Whose file it is, its id and the day are left to the
// caller.
func Record(name, declared string, data []byte) (domain.Artifact, error) {
	return record(name, declared, data, Check)
}

// RecordAgain is Record for a file that takes the place of one that was kept before.
func RecordAgain(name, declared string, data []byte) (domain.Artifact, error) {
	return record(name, declared, data, CheckAgain)
}

func record(name, declared string, data []byte, check func(string, string, []byte) (File, error)) (domain.Artifact, error) {
	checked, err := check(name, declared, data)
	if err != nil {
		return domain.Artifact{}, err
	}
	sum := sha256.Sum256(data)
	name = strings.TrimSpace(name)
	out := domain.Artifact{Kind: checked.Kind, MIME: checked.MIME, Size: len(data), File: name, Digest: hex.EncodeToString(sum[:]), Name: name}
	if Ending(name) != "" {
		out.Name = cmp.Or(strings.TrimSpace(strings.TrimSuffix(name, path.Ext(name))), name)
	}
	switch {
	case checked.Kind == artifacts.KindImage:
	case bytes.HasPrefix(data, []byte("%PDF-")):
		out.Kind, out.MIME = artifacts.KindPDF, "application/pdf"
	case isTable(name, checked.MIME):
		// One that cannot be read as a table is kept all the same, as a paper.
		if columns, rows, err := artifacts.ParseCSV(data); err == nil {
			out.Kind, out.Columns, out.Rows = artifacts.KindCSV, columns, rows
		}
	}
	return out, nil
}

// Ending returns the ending of a name in small letters, or "" when what follows the last dot is none.
func Ending(name string) string {
	ext := strings.ToLower(path.Ext(strings.TrimSpace(name)))
	if len(ext) < 2 || len(ext) > 6 || strings.ContainsAny(ext, " ,;()") {
		return ""
	}
	return ext
}

func isTable(name, mime string) bool {
	switch Ending(name) {
	case ".csv", ".tsv":
		return true
	}
	return mime == "text/csv" || mime == "text/tab-separated-values"
}
