// SPDX-License-Identifier: MIT

package serverlink

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
)

// Calls are the calls of the RPC services through the Door of the sign-in area. Whoever makes them never
// has the address or a credential.
//
// What the server refuses comes back as a *rpcprotocol.Error with its code and reason. The other errors
// are those of connection.Door; one that wraps a *rpcprotocol.Error with MayHaveApplied can have done
// something on the server although no answer came.
type Calls struct{ Door connection.Door }

// Invoke makes a call. out can be nil.
func (c Calls) Invoke(ctx context.Context, who connection.Who, method string, in, out any) error {
	about, err := json.Marshal(in)
	if err != nil {
		return ErrCall
	}
	raw, err := c.send(ctx, who, method, jsonKind, about)
	if err != nil {
		return err
	}
	return decoded(raw, out)
}

// SendFile makes a call with a file.
func (c Calls) SendFile(ctx context.Context, who connection.Who, method string, in any, file []byte, out any) error {
	about, err := json.Marshal(in)
	if err != nil {
		return ErrCall
	}
	raw, err := c.send(ctx, who, method, withFile, pack(about, file))
	if err != nil {
		return err
	}
	return decoded(raw, out)
}

// GetFile makes a call that a file comes back from. out can be nil.
func (c Calls) GetFile(ctx context.Context, who connection.Who, method string, in, out any) ([]byte, error) {
	about, err := json.Marshal(in)
	if err != nil {
		return nil, ErrCall
	}
	raw, err := c.send(ctx, who, method, jsonKind, about)
	if err != nil {
		return nil, err
	}
	about, file, ok := unpack(raw)
	if !ok {
		return nil, ErrAnswer
	}
	return file, decoded(about, out)
}

func (c Calls) send(ctx context.Context, who connection.Who, method, kind string, body []byte) ([]byte, error) {
	answer, err := c.ask(ctx, who, method, kind, body)
	if err != nil {
		return nil, err
	}
	defer func() { _ = answer.Body.Close() }()
	if rb, ok := answer.Body.(*rawBytesBody); ok && rb.pos == 0 {
		return rb.data, nil
	}
	return io.ReadAll(answer.Body)
}

func (c Calls) ask(ctx context.Context, who connection.Who, method, kind string, body []byte) (connection.Answer, error) {
	answer, err := c.Door.Send(ctx, who, connection.Request{Method: http.MethodPost, Path: method, Type: kind, Body: body})
	if err != nil || answer.Status < 400 {
		return answer, err
	}
	defer func() { _ = answer.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(answer.Body, maxAnswer))
	if err != nil {
		return connection.Answer{}, err
	}
	said := &rpcprotocol.Error{}
	if json.Unmarshal(raw, said) != nil || said.Code == "" {
		return connection.Answer{}, ErrAnswer
	}
	return connection.Answer{}, said
}

func decoded(raw json.RawMessage, out any) error {
	if out == nil || len(raw) == 0 {
		return nil
	}
	if json.Unmarshal(raw, out) != nil {
		return ErrAnswer
	}
	return nil
}

// Stream is an answer that comes little by little.
type Stream struct {
	ctx  context.Context
	body io.ReadCloser
	from *bufio.Reader
}

// Open makes a call that answers so. The caller closes the Stream.
func (c Calls) Open(ctx context.Context, who connection.Who, method string, in any) (*Stream, error) {
	about, err := json.Marshal(in)
	if err != nil {
		return nil, ErrCall
	}
	answer, err := c.ask(ctx, who, method, jsonKind, about)
	if err != nil {
		return nil, err
	}
	return &Stream{ctx: ctx, body: answer.Body, from: bufio.NewReader(answer.Body)}, nil
}

// Next waits for the next event. It returns io.EOF after the last one, and connection.ErrChanged when
// the sign-in has ended: whoever still wants the news asks again as the one that is signed in then.
func (s *Stream) Next(out any) error {
	line, err := s.from.ReadBytes('\n')
	switch {
	case err == nil:
		return decoded(line, out)
	case errors.Is(err, context.Canceled) && s.ctx.Err() == nil:
		return connection.ErrChanged
	}
	return err
}

// Close ends the stream, on the server too.
func (s *Stream) Close() error { return s.body.Close() }
