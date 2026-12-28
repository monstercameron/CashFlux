// SPDX-License-Identifier: MIT

package serverlink

import (
	"context"
	"errors"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
)

// nobody goes with a call before there is a credential, because the worker wants something there.
const nobody = "none"

// call makes a call of the RPC services.
func (l *Link) call(ctx context.Context, server connection.Server, short connection.Secret, method string, in, out any) error {
	if !safe(server) {
		return ErrUnsafe
	}
	if l.Caller == nil {
		return ErrNoAnswer
	}
	if server.Plain {
		ctx = withPlainConsent(ctx)
	}
	token := short.Open()
	if token == "" {
		token = nobody
	}
	err := l.Caller.Invoke(ctx, server.Address, token, method, in, out)
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return understood(err)
}

// reasonPasswordTooLong is why the server does not take a new password.
const reasonPasswordTooLong = "PASSWORD_TOO_LONG"

// understood is what an error of a call means. Without a code of the server there was no answer.
func understood(err error) error {
	var said *rpcprotocol.Error
	switch {
	case err == nil:
		return nil
	case !errors.As(err, &said):
		return ErrNoAnswer
	}
	if said.Reason == reasonPasswordTooLong {
		return connection.ErrPasswordLong
	}
	switch said.Code {
	case "Unauthenticated":
		return connection.ErrRefused
	case "AlreadyExists":
		return connection.ErrTaken
	case "NotFound":
		return kernel.ErrNotFound
	case "ResourceExhausted":
		return connection.ErrBusy
	case "PermissionDenied":
		return connection.ErrSuspended
	case "Unavailable", "DeadlineExceeded", "Canceled", "Unknown":
		return lost{said}
	}
	return codeError(said.Code)
}

// codeError is a code that means nothing to the sign-in.
type codeError string

func (e codeError) Error() string { return "serverlink: the server answered with " + string(e) }

// Is makes it an ErrAnswer.
func (codeError) Is(target error) bool { return target == ErrAnswer }

// lost is a call without an answer. What it wraps says whether the server may have done it.
type lost struct{ said *rpcprotocol.Error }

func (lost) Error() string { return ErrNoAnswer.Error() }

func (e lost) Unwrap() []error { return []error{ErrNoAnswer, e.said} }

// Devices are those that are signed in to the account.
func (l *Link) Devices(ctx context.Context, server connection.Server, short connection.Secret) ([]connection.Device, error) {
	var says backendrpc.ListDevicesResponse
	if err := l.call(ctx, server, short, backendrpc.MethodAuthListDevices, backendrpc.ListDevicesRequest{}, &says); err != nil {
		return nil, err
	}
	list := make([]connection.Device, 0, len(says.Devices))
	for _, d := range says.Devices {
		list = append(list, connection.Device{ID: d.FamilyID, Name: d.DeviceLabel, This: d.Current, Last: lastSeen(d.ExpiresAt)})
	}
	return list, nil
}

// SignOutDevice makes another device sign in again.
func (l *Link) SignOutDevice(ctx context.Context, server connection.Server, short connection.Secret, id string) error {
	var says backendrpc.RevokeDeviceResponse
	return l.call(ctx, server, short, backendrpc.MethodAuthRevokeDevice, backendrpc.RevokeDeviceRequest{FamilyID: id}, &says)
}
