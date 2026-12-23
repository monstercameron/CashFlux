// SPDX-License-Identifier: MIT

package connection

import "fmt"

// Secret is a credential. As text, as JSON and in a log it says "(hidden)".
type Secret struct{ value string }

// NewSecret and Open are for the adapters of Server and Keeper, and for nobody else.
func NewSecret(value string) Secret { return Secret{value} }

// Open returns the credential itself.
func (s Secret) Open() string { return s.value }

// Empty reports whether there is none.
func (s Secret) Empty() bool { return s.value == "" }

const hidden = "(hidden)"

// String hides it.
func (Secret) String() string { return hidden }

// Format covers every verb, %#v and %x too.
func (Secret) Format(f fmt.State, _ rune) { _, _ = f.Write([]byte(hidden)) }

// MarshalText also covers JSON.
func (Secret) MarshalText() ([]byte, error) { return []byte(hidden), nil }
