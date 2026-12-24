// SPDX-License-Identifier: MIT

package keyring

// maxWrapIDBytes is how long the id of a wrap may be for IsSealed.
const maxWrapIDBytes = 200

// IsSealed reports whether data is exactly what Marshal writes for a v2
// keyring blob: canonical JSON with only the known fields, no duplicate or
// trailing data, valid versions and field sizes. It is for a caller that has no
// workspace key, such as the server, so it cannot verify MetadataMAC, KeyCheck
// or the wrapped keys.
//
// Everything but the wrapped keys stays readable in a keyring. That is by
// design and harmless, as long as the id of a wrap is an id. It must not carry
// a name such as "Marcus's phone", so ids take letters, digits and "-_.:" only.
func IsSealed(data []byte) bool {
	kr, err := parseUntrusted(data, 0)
	if err != nil {
		return false
	}
	for _, key := range kr.Keys {
		for _, wrap := range key.Wraps {
			if !isPlainID(wrap.ID) {
				return false
			}
		}
	}
	return true
}

// isPlainID takes the empty id too, which a wrap has when it is the only one of its kind.
func isPlainID(id string) bool {
	for _, c := range []byte(id) {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == ':':
		default:
			return false
		}
	}
	return len(id) <= maxWrapIDBytes
}
