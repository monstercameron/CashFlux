// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	// minLocalPasswordLength is the least number of bytes of a new password.
	minLocalPasswordLength = 8
	// maxLocalPasswordLength is the most bytes that bcrypt looks at. It ignores what follows, so a longer password
	// would be worth less than it seems, and is refused.
	maxLocalPasswordLength = 72
)

// checkNewPassword says why the server does not take a new password, or nil. It counts bytes: a letter with an
// accent has two, and an emoji four or more.
func checkNewPassword(password string) error {
	switch {
	case len(password) < minLocalPasswordLength:
		return status.Errorf(codes.InvalidArgument, "password must be at least %d characters", minLocalPasswordLength)
	case len(password) > maxLocalPasswordLength:
		return RichErrorInfo(codes.InvalidArgument, ErrorReasonPasswordTooLong, "password must be at most 72 bytes. Letters with accents, other alphabets and emoji take two or more", nil)
	}
	return nil
}

// checkNewPasswordByOperator is checkNewPassword for the pages of an operator.
func checkNewPasswordByOperator(password string) *adminOpError {
	err := checkNewPassword(password)
	if err == nil {
		return nil
	}
	reason := ErrorReasonInvalidArgument
	if len(password) > maxLocalPasswordLength {
		reason = ErrorReasonPasswordTooLong
	}
	return newAdminOpErr(reason, status.Convert(err).Message())
}

// passwordFits reports whether password is the one that hash is of. bcrypt alone would also take the right password
// with something behind its 72nd byte. It always takes the time of a comparison.
func passwordFits(hash []byte, password string) bool {
	return bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil && len(password) <= maxLocalPasswordLength
}
