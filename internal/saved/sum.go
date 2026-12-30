// SPDX-License-Identifier: MIT

package saved

import (
	"errors"
	"fmt"
	"hash/crc32"
	"strings"
)

// errDamaged is why a record of the journal counts as missing although it is there.
var errDamaged = errors.New("saved: a record of the journal is not what was written")

// The checksum of a record stands before everything else in it: {"sum":"1c291ca3","table":…}. It is that of the
// record without it. Versions from before it pass over the name, and a record without one is from such a version.
const (
	sumBegins = `{"sum":"`
	sumEnds   = `",`
	sumLength = len(sumBegins) + 8 + len(sumEnds)
)

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// withSum returns record, a JSON object with at least one name, with its checksum.
func withSum(record []byte) string {
	var out strings.Builder
	out.Grow(sumLength + len(record))
	fmt.Fprintf(&out, "%s%08x%s", sumBegins, crc32.Checksum(record, castagnoli), sumEnds)
	out.Write(record[1:])
	return out.String()
}

// checkSum fails when raw has a checksum that is not its own.
func checkSum(raw string) error {
	if len(raw) < sumLength || !strings.HasPrefix(raw, sumBegins) {
		return nil
	}
	sum := crc32.Checksum([]byte{'{'}, castagnoli)
	if sum = crc32.Update(sum, castagnoli, []byte(raw[sumLength:])); fmt.Sprintf("%08x", sum) != raw[len(sumBegins):sumLength-len(sumEnds)] {
		return errDamaged
	}
	return nil
}

// checked is s in which a record of the journal with a wrong checksum cannot be read.
func (s Snapshot) checked() Snapshot {
	wrong, prefix := map[string]error{}, WorkspacePrefix(s.Workspace)
	for key, raw := range s.Values {
		if strings.HasPrefix(key, prefix) {
			if err := checkSum(raw); err != nil {
				wrong[key] = err
			}
		}
	}
	if len(wrong) == 0 {
		return s
	}
	values, errs := make(map[string]string, len(s.Values)), make(map[string]error, len(s.Errors)+len(wrong))
	for key, raw := range s.Values {
		if wrong[key] == nil {
			values[key] = raw
		}
	}
	for key, err := range s.Errors {
		errs[key] = err
	}
	for key, err := range wrong {
		errs[key] = err
	}
	s.Values, s.Errors = values, errs
	return s
}
