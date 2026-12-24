// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
)

// endedStream is a call that the server ends after some messages, as gRPC reports it: sending fails
// with io.EOF, and the reason comes with the answer.
type endedStream struct {
	grpc.ClientStream
	takes  int
	broken error // the connection itself fails
	reason error
	got    []*backendrpc.UploadBlobChunk
	closed bool
}

func (s *endedStream) SendMsg(m any) error {
	if s.broken != nil {
		return s.broken
	}
	if s.takes == 0 {
		return io.EOF
	}
	s.takes--
	if chunk, ok := m.(*backendrpc.UploadBlobChunk); ok {
		s.got = append(s.got, chunk)
	}
	return nil
}

func (s *endedStream) CloseSend() error { s.closed = true; return nil }

func (s *endedStream) RecvMsg(m any) error {
	if out, ok := m.(*backendrpc.UploadBlobResponse); ok && s.reason == nil {
		out.Size = 7
	}
	return s.reason
}

func TestSendBlob(t *testing.T) {
	data := bytes.Repeat([]byte("abc"), blobStreamChunkBytes)
	header := backendrpc.UploadBlobHeader{Hash: "h"}
	full := status.Error(codes.ResourceExhausted, "the storage is full")

	all := &endedStream{takes: 100}
	out, err := sendBlob(all, header, data)
	if err != nil || out.Size != 7 || !all.closed || len(all.got) != 4 || all.got[0].Header == nil || all.got[0].Header.Hash != "h" {
		t.Fatalf("got %+v, %v after %d messages", out, err, len(all.got))
	}
	var sent []byte
	for _, chunk := range all.got[1:] {
		sent = append(sent, chunk.Data...)
	}
	if !bytes.Equal(sent, data) {
		t.Errorf("%d bytes arrived of %d", len(sent), len(data))
	}
	// Whenever the server ends the call, its reason is what counts.
	for takes := range 4 {
		if _, err := sendBlob(&endedStream{takes: takes, reason: full}, header, data); status.Code(err) != codes.ResourceExhausted {
			t.Errorf("ended after %d: %v", takes, err)
		}
	}
	gone := errors.New("no connection")
	if _, err := sendBlob(&endedStream{broken: gone, reason: full}, header, data); err != gone {
		t.Errorf("got %v", err)
	}
}

func TestAsk(t *testing.T) {
	for name, s := range map[string]*endedStream{"taken": {takes: 1}, "ended": {}} {
		if err := ask(s, nil); err != nil || !s.closed {
			t.Errorf("%s: %v, closed %v", name, err, s.closed)
		}
	}
	gone := errors.New("no connection")
	if err := ask(&endedStream{broken: gone}, nil); err != gone {
		t.Errorf("got %v", err)
	}
}
