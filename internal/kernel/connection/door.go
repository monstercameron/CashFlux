// SPDX-License-Identifier: MIT

package connection

import (
	"context"
	"errors"
	"io"
	"net/url"
	"slices"
	"strings"
)

// Door is the only way to ask the server something with the sign-in of this device. Everything goes
// through Send, whatever carries it:
//   - A stored file is one request with the file as its Body, or an answer with it.
//   - A call of the server's RPC services has the method as its Path, such as
//     "/cashflux.v2.BlobSync/ListChanges". The Backend keeps the connection for them and opens it with
//     the address and the short credential that it is given. No caller has a connection of its own.
//   - A stream, such as the news of changes, is an answer that is read little by little. Reading ends
//     with an error when the sign-in does, and the caller asks again as whoever is signed in then.
type Door interface {
	// Who names the sign-in without anything secret. It is zero while there is none to use.
	Who() Who
	// Send asks the server of who. It fails with ErrChanged, also after the server has answered, when
	// that is not the present sign-in any more. A sign-in that ran out is renewed once.
	Send(ctx context.Context, who Who, request Request) (Answer, error)
}

// Errors of Send. Any other error means that there was no answer.
var (
	ErrChanged = errors.New("connection: somebody else is signed in now, or nobody")
	ErrExpired = errors.New("connection: the server does not accept the sign-in any more")
	// ErrPath: the path is none on the server, or one that signs in or out. Those are for API alone,
	// because their answers have credentials.
	ErrPath = errors.New("connection: not a path to ask for")
)

// Who is a server, an account and one sign-in.
type Who struct{ Server, Account, SignIn string }

// Request is a question to the server. It has no address.
type Request struct {
	Method string
	// Path starts with one slash and may have a query, such as "/v1/files?after=3".
	Path string
	// Type is the content type of Body.
	Type string
	Body []byte
	// Header are other headers. One that carries a credential, a cookie or the address is refused.
	Header map[string]string
}

// Answer is what the server said, whatever the status. The caller closes Body. A long body can be read
// little by little, and reading it fails when the sign-in ends.
type Answer struct {
	Status int
	Header map[string]string
	Body   io.ReadCloser
}

// ownHeaders are set by the Server port and by nobody else.
var ownHeaders = map[string]bool{"authorization": true, "proxy-authorization": true, "cookie": true, "host": true, "origin": true, "referer": true}

func (r Request) check() error {
	if !pathOK(r.Path) || r.Method == "" || strings.Trim(r.Method, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
		return ErrPath
	}
	for name, value := range r.Header {
		if ownHeaders[strings.ToLower(strings.TrimSpace(name))] || strings.ContainsAny(name+value, "\r\n\x00") {
			return ErrPath
		}
	}
	return nil
}

// ownPaths are what the server signs in and out with.
var ownPaths = []string{"/v1/auth", "/v1/admin/session", "/cashflux.v1.authservice"}

// pathOK reports whether a path stays on the server it is appended to and is none of ownPaths, however
// often it is decoded.
func pathOK(path string) bool {
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "#") {
		return false
	}
	path, query, _ := strings.Cut(path, "?")
	for _, c := range path + query {
		if c <= ' ' || c == 0x7f {
			return false
		}
	}
	for range 4 {
		if strings.Contains(path, "//") || strings.ContainsAny(path, "\\\r\n\x00") {
			return false
		}
		for part := range strings.SplitSeq(path, "/") {
			if part == ".." || part == "." {
				return false
			}
		}
		decoded, err := url.PathUnescape(path)
		if err != nil {
			return false
		}
		if decoded == path {
			path = strings.ToLower(path)
			return !slices.ContainsFunc(ownPaths, func(own string) bool { return path == own || strings.HasPrefix(path, own+"/") })
		}
		path = decoded
	}
	return false
}
