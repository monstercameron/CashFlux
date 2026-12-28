// SPDX-License-Identifier: MIT

package settings

// RecoveryCode gives the account another password when nobody knows the one it has.
type RecoveryCode struct {
	// Server is its address without "https://", and Account the user name.
	Server, Account string
	// Code is empty when the server's answer with it was lost. Then only another password brings a new one.
	Code string
}

// String leaves out what is secret.
func (RecoveryCode) String() string { return "a recovery code" }

// GoString is the same for %#v.
func (c RecoveryCode) GoString() string { return c.String() }
