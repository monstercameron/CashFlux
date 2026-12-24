// SPDX-License-Identifier: MIT

package aiprovider

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

// Service stands for whoever gets what is sent to AI: for an address, and whether the household's server is in
// between. A person agrees to one of them, and what they agreed to holds for no other. The address cannot be
// read from it, so it can be kept with the household. The empty one stands for nobody.
type Service string

// ServiceAt is the service at an address. An address that cannot be used is nobody's.
func ServiceAt(address string, byServer bool) Service {
	address = strings.TrimRight(strings.TrimSpace(address), "/")
	if address == "" {
		return ""
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%t %s", byServer, address))
	return Service(hex.EncodeToString(sum[:16]))
}
