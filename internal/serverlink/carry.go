// SPDX-License-Identifier: MIT

package serverlink

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
)

// Some calls of the RPC services carry a file beside their JSON, and some answer little by little. A
// connection.Request and an Answer have one body, so this file says how both fit into it. Calls puts it
// together and takes it apart again; nobody else has to know.

// The content types of such bodies.
const (
	// withFile is the length of the JSON in four bytes, the JSON, and then the file.
	withFile = "application/vnd.cashflux.file"
	// events is one JSON value on each line.
	events = "application/x-ndjson"
)

// Events are what a stream brings.
type Events interface {
	// Next waits for the next one. It returns io.EOF after the last.
	Next(ctx context.Context) (json.RawMessage, error)
	// Close ends the stream. The server hears of it.
	Close()
}

// carried is how a call goes that is more than a question and an answer in JSON.
type carried int

const (
	plainly  carried = iota
	fileUp           // the request has a file
	fileDown         // the answer has one
	upload           // as fileUp, sent in pieces
	download         // as fileDown, sent in pieces
	stream
)

var howCarried = map[string]carried{
	backendrpc.MethodSyncPutWorkspace: fileUp, backendrpc.MethodBlobSyncPutSnapshot: fileUp,
	backendrpc.MethodSyncGetWorkspace: fileDown, backendrpc.MethodBlobSyncGetSnapshot: fileDown,
	backendrpc.MethodBlobUploadBlob: upload, backendrpc.MethodBlobDownloadBlob: download,
	backendrpc.MethodSyncWatchWorkspaces: stream, backendrpc.MethodBlobSyncWatch: stream,
	backendrpc.MethodAIChatStream: stream, backendrpc.MethodAIVisionStream: stream,
}

func pack(about json.RawMessage, file []byte) []byte {
	out := make([]byte, 4+len(about)+len(file))
	binary.BigEndian.PutUint32(out, uint32(len(about))) // #nosec G115 -- what goes with a file is far below 4 GiB
	copy(out[4:], about)
	copy(out[4+len(about):], file)
	return out
}

// rawBytesBody wraps a pre-built response slice so Calls.send can hand it back
// without copying a 20+ MB snapshot through io.ReadAll.
type rawBytesBody struct {
	data []byte
	pos  int
}

func (r *rawBytesBody) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	return n, nil
}

func (r *rawBytesBody) Close() error { return nil }

func unpack(body []byte) (about json.RawMessage, file []byte, ok bool) {
	if len(body) < 4 {
		return nil, nil, false
	}
	size := uint64(binary.BigEndian.Uint32(body))
	if size > uint64(len(body)-4) { // #nosec G115 -- at least four bytes, checked above
		return nil, nil, false
	}
	return body[4 : 4+size : 4+size], body[4+size:], true
}

// carry makes a call that howCarried knows. The error is that of the Caller.
func (l *Link) carry(ctx context.Context, how carried, address, token string, request connection.Request) (connection.Answer, error) {
	in, file := json.RawMessage(request.Body), []byte(nil)
	if how == fileUp || how == upload {
		var ok bool
		if in, file, ok = unpack(request.Body); !ok || request.Type != withFile {
			return connection.Answer{}, ErrCall
		}
	}
	if len(in) == 0 {
		in = json.RawMessage("{}")
	}
	var out json.RawMessage
	var err error
	switch how {
	case fileUp:
		err = l.Caller.InvokeWithBinaryRequest(ctx, address, token, request.Path, in, &out, file)
	case upload:
		err = l.Caller.UploadBlob(ctx, address, token, request.Path, in, &out, file)
	case fileDown:
		file, err = l.Caller.InvokeWithBinaryResponse(ctx, address, token, request.Path, in, &out)
	case download:
		file, err = l.Caller.DownloadBlob(ctx, address, token, request.Path, in)
	case stream:
		return l.stream(ctx, address, token, request.Path, in)
	default:
		err = l.Caller.Invoke(ctx, address, token, request.Path, in, &out)
	}
	if err != nil {
		return connection.Answer{}, err
	}
	if how == fileDown || how == download {
		return answered(http.StatusOK, withFile, &rawBytesBody{data: pack(out, file)}), nil
	}
	return answered(http.StatusOK, jsonKind, &rawBytesBody{data: out}), nil
}

func answered(status int, kind string, body io.ReadCloser) connection.Answer {
	return connection.Answer{Status: status, Header: map[string]string{"Content-Type": kind}, Body: body}
}

// stream opens a stream. A server that refuses says so before the first event, so it waits a moment for
// that: only an answer that has not begun can have a status. Many streams have nothing to say for hours.
func (l *Link) stream(ctx context.Context, address, token, method string, in json.RawMessage) (connection.Answer, error) {
	ctx, cancel := context.WithCancel(ctx)
	from, err := l.Caller.Stream(ctx, address, token, method, in)
	if err != nil {
		cancel()
		return connection.Answer{}, err
	}
	s := &streamed{ctx: ctx, cancel: cancel, from: from, first: make(chan event, 1)}
	go func() {
		raw, err := from.Next(ctx)
		s.first <- event{raw, err}
	}()
	wait := time.NewTimer(l.patience)
	defer wait.Stop()
	select {
	case first := <-s.first:
		if first.err != nil && first.err != io.EOF {
			_ = s.Close()
			return connection.Answer{}, first.err
		}
		s.first <- first
	case <-wait.C:
	case <-ctx.Done():
		err := ctx.Err()
		_ = s.Close()
		return connection.Answer{}, err
	}
	return answered(http.StatusOK, events, s), nil
}

type event struct {
	raw json.RawMessage
	err error
}

// streamed is the body of a stream.
type streamed struct {
	ctx    context.Context
	cancel context.CancelFunc
	from   Events
	first  chan event // the one that stream waited for
	begun  bool
	left   []byte
	over   error
	once   sync.Once
}

func (s *streamed) Read(p []byte) (int, error) {
	for len(s.left) == 0 {
		if s.over != nil {
			return 0, s.over
		}
		if s.over = s.next(); s.over != nil && s.ctx.Err() != nil {
			s.over = s.ctx.Err()
		}
	}
	n := copy(p, s.left)
	s.left = s.left[n:]
	return n, nil
}

func (s *streamed) next() error {
	var e event
	if s.begun {
		e.raw, e.err = s.from.Next(s.ctx)
	} else {
		s.begun = true
		select {
		case e = <-s.first:
		case <-s.ctx.Done():
			return s.ctx.Err()
		}
	}
	if e.err != nil {
		return brokenOff(e.err)
	}
	var line bytes.Buffer
	if json.Compact(&line, e.raw) != nil {
		return ErrAnswer
	}
	s.left = append(line.Bytes(), '\n')
	return nil
}

// brokenOff is how reading a stream ends. What the server said stays as it is.
func brokenOff(err error) error {
	var said *rpcprotocol.Error
	if err == io.EOF || errors.As(err, &said) && statusOf[said.Code] != 0 {
		return err
	}
	return understood(err)
}

func (s *streamed) Close() error {
	s.once.Do(func() { s.cancel(); s.from.Close() })
	return nil
}
