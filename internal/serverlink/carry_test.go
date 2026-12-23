// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package serverlink

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/backendrpc/grpccodec"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
)

// The services worker puts the file into the field of the message that is for it, and takes it out
// again. This does the same.
var fileField = map[string]string{
	backendrpc.MethodSyncPutWorkspace: "dataset", backendrpc.MethodSyncGetWorkspace: "dataset",
	backendrpc.MethodBlobSyncPutSnapshot: "blob", backendrpc.MethodBlobSyncGetSnapshot: "blob",
}

func (c *caller) InvokeWithBinaryRequest(ctx context.Context, endpoint, token, method string, request, response any, file []byte) error {
	var in map[string]any
	raw, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return err
	}
	in[fileField[method]] = file
	return c.Invoke(ctx, endpoint, token, method, in, response)
}

func (c *caller) InvokeWithBinaryResponse(ctx context.Context, endpoint, token, method string, request, response any) ([]byte, error) {
	var out map[string]json.RawMessage
	if err := c.Invoke(ctx, endpoint, token, method, request, &out); err != nil {
		return nil, err
	}
	var file []byte
	if raw := out[fileField[method]]; raw != nil {
		if err := json.Unmarshal(raw, &file); err != nil {
			return nil, err
		}
	}
	delete(out, fileField[method])
	rest, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	return file, json.Unmarshal(rest, response)
}

func (c *caller) open(ctx context.Context, endpoint, token, method string, about grpc.StreamDesc, messages ...any) (grpc.ClientStream, error) {
	ctx, conn, err := c.to(ctx, endpoint, token, method)
	if err != nil {
		return nil, err
	}
	stream, err := conn.NewStream(ctx, &about, method, grpccodec.CallOptions()...)
	for _, message := range messages {
		if err == nil {
			err = stream.SendMsg(message)
		}
	}
	if err == nil || err == io.EOF {
		err = stream.CloseSend()
	}
	return stream, said(err)
}

func (c *caller) UploadBlob(ctx context.Context, endpoint, token, method string, header, response any, file []byte) error {
	raw, err := json.Marshal(header)
	if err != nil {
		return err
	}
	var about backendrpc.UploadBlobHeader
	if err := json.Unmarshal(raw, &about); err != nil {
		return err
	}
	messages := []any{&backendrpc.UploadBlobChunk{Header: &about}}
	for piece := range bytes.SplitAfterSeq(file, []byte("\n")) {
		messages = append(messages, &backendrpc.UploadBlobChunk{Data: piece})
	}
	stream, err := c.open(ctx, endpoint, token, method, grpc.StreamDesc{ClientStreams: true}, messages...)
	if err != nil {
		return err
	}
	var out json.RawMessage
	if err := stream.RecvMsg(&out); err != nil {
		return said(err)
	}
	return json.Unmarshal(out, response)
}

func (c *caller) DownloadBlob(ctx context.Context, endpoint, token, method string, request any) ([]byte, error) {
	stream, err := c.open(ctx, endpoint, token, method, grpc.StreamDesc{ServerStreams: true}, request)
	if err != nil {
		return nil, err
	}
	var file []byte
	for {
		var piece backendrpc.DownloadBlobChunk
		if err := stream.RecvMsg(&piece); err == io.EOF {
			return file, nil
		} else if err != nil {
			return nil, said(err)
		}
		file = append(file, piece.Data...)
	}
}

func (c *caller) Stream(ctx context.Context, endpoint, token, method string, request any) (Events, error) {
	ctx, cancel := context.WithCancel(ctx)
	stream, err := c.open(ctx, endpoint, token, method, grpc.StreamDesc{ServerStreams: true}, request)
	if err != nil {
		cancel()
		return nil, err
	}
	return streaming{stream, cancel}, nil
}

type streaming struct {
	from  grpc.ClientStream
	close context.CancelFunc
}

func (s streaming) Next(context.Context) (json.RawMessage, error) {
	var raw json.RawMessage
	err := s.from.RecvMsg(&raw)
	return raw, said(err)
}

func (s streaming) Close() { s.close() }

func code(err error) string {
	var said *rpcprotocol.Error
	if errors.As(err, &said) {
		return said.Code
	}
	return ""
}

// signedIn is a device with an account that has one workspace.
func (w *world) signedIn() (*device, Calls) {
	w.t.Helper()
	d := w.device("https://app.example")
	if _, err := d.signIn(w.address, connection.Way{Kind: connection.WithNewAccount, Name: "ana", Password: password}); err != nil {
		w.t.Fatal(err)
	}
	return d, Calls{d}
}

const book = "a-workspace"

// Files go to the real server and come back as they were, also after the credential has run out.
func TestFilesWithTheRealServer(t *testing.T) {
	w := newWorld(t)
	d, calls := w.signedIn()
	ctx, who := t.Context(), d.Who()
	dataset := []byte(`{"accounts":[],"note":"three € and a line` + "\\n" + `"}`)
	var put backendrpc.PutWorkspaceResponse
	w.calls.stale = 1
	if err := calls.SendFile(ctx, who, backendrpc.MethodSyncPutWorkspace, backendrpc.PutWorkspaceRequest{Workspace: backendrpc.Workspace{ID: book, Name: "Home"}}, dataset, &put); err != nil {
		t.Fatal(err)
	}
	var got backendrpc.GetWorkspaceResponse
	w.calls.stale = 1
	back, err := calls.GetFile(ctx, who, backendrpc.MethodSyncGetWorkspace, backendrpc.GetWorkspaceRequest{ID: book}, &got)
	if err != nil || !bytes.Equal(back, dataset) || !got.Found || got.Workspace.Name != "Home" {
		t.Errorf("a workspace: %+v, %q, %v", got, back, err)
	}

	picture := bytes.Repeat([]byte("\x00\xff not text\n"), 9000)
	sum := sha256.Sum256(picture)
	hash := hex.EncodeToString(sum[:])
	var stored backendrpc.UploadBlobResponse
	header := backendrpc.UploadBlobHeader{Hash: hash, DeclaredSizeBytes: int64(len(picture)), Mime: "image/png", WorkspaceID: book}
	if err := calls.SendFile(ctx, who, backendrpc.MethodBlobUploadBlob, header, picture, &stored); err != nil || stored.Hash != hash {
		t.Fatalf("%+v, %v", stored, err)
	}
	w.calls.stale = 1
	if back, err := calls.GetFile(ctx, who, backendrpc.MethodBlobDownloadBlob, backendrpc.DownloadBlobRequest{Hash: hash, WorkspaceID: book}, nil); err != nil || !bytes.Equal(back, picture) {
		t.Errorf("a file: %d bytes, %v", len(back), err)
	}
	if _, err := calls.GetFile(ctx, who, backendrpc.MethodBlobDownloadBlob, backendrpc.DownloadBlobRequest{Hash: strings.Repeat("0", 64), WorkspaceID: book}, nil); code(err) != "NotFound" {
		t.Errorf("a file that is not there: %v", err)
	}
	header.WorkspaceID = "another"
	if err := calls.SendFile(ctx, who, backendrpc.MethodBlobUploadBlob, header, picture, &stored); code(err) != "NotFound" {
		t.Errorf("into a workspace that is not there: %v", err)
	}
	var list backendrpc.ListWorkspacesResponse
	if err := calls.Invoke(ctx, who, backendrpc.MethodSyncListWorkspaces, struct{}{}, &list); err != nil || len(list.Workspaces) != 1 {
		t.Errorf("a call: %+v, %v", list, err)
	}

	w.calls.stale = 2
	if err := calls.Invoke(ctx, who, backendrpc.MethodSyncListWorkspaces, struct{}{}, &list); code(err) != "Unauthenticated" {
		t.Errorf("refused twice: %v", err)
	}
	w.calls.stale = 0
	if err := calls.Invoke(ctx, connection.Who{Server: "s", Account: "a", SignIn: "x"}, backendrpc.MethodSyncListWorkspaces, struct{}{}, &list); !errors.Is(err, connection.ErrChanged) {
		t.Errorf("as somebody else: %v", err)
	}
}

// A stream of the real server brings what happens, and ends with the sign-in.
func TestAStreamWithTheRealServer(t *testing.T) {
	w := newWorld(t)
	d, calls := w.signedIn()
	d.link.patience = 50 * time.Millisecond
	ctx, who := t.Context(), d.Who()
	w.calls.stale = 1
	stream, err := calls.Open(ctx, who, backendrpc.MethodSyncWatchWorkspaces, backendrpc.WatchWorkspacesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if err := calls.SendFile(ctx, who, backendrpc.MethodSyncPutWorkspace, backendrpc.PutWorkspaceRequest{Workspace: backendrpc.Workspace{ID: book, Name: "Home"}}, []byte("{}"), nil); err != nil {
		t.Fatal(err)
	}
	for {
		var event json.RawMessage
		if err := stream.Next(&event); err != nil {
			t.Fatalf("before the news: %v", err)
		}
		if bytes.Contains(event, []byte(book)) {
			break
		}
	}
	quiet, err := calls.Open(ctx, who, backendrpc.MethodBlobSyncWatch, backendrpc.WatchRequest{Workspace: book})
	if err != nil {
		t.Fatal(err)
	}
	stopped, stop := context.WithCancel(ctx)
	mine, err := calls.Open(stopped, who, backendrpc.MethodBlobSyncWatch, backendrpc.WatchRequest{Workspace: book})
	if err != nil {
		t.Fatal(err)
	}
	stop()
	if err := mine.Next(nil); !errors.Is(err, context.Canceled) {
		t.Errorf("that nobody wants any more: %v", err)
	}
	if _, err := calls.Open(ctx, who, backendrpc.MethodBlobSyncWatch, backendrpc.WatchRequest{}); code(err) != "InvalidArgument" {
		t.Errorf("refused: %v", err)
	}
	if _, err := d.SignOut(ctx); err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]*Stream{"with events": stream, "without": quiet} {
		for err = nil; err == nil; {
			err = s.Next(nil)
		}
		if !errors.Is(err, connection.ErrChanged) {
			t.Errorf("%s, after signing out: %v", name, err)
		}
		_ = s.Close()
	}
	if _, err := calls.Open(ctx, who, backendrpc.MethodBlobSyncWatch, backendrpc.WatchRequest{Workspace: book}); !errors.Is(err, connection.ErrChanged) {
		t.Errorf("after signing out: %v", err)
	}
}

// told is a Caller whose stream brings what it is told, and a Door of its own.
type told struct {
	fails
	events []any // json.RawMessage or error
	closed chan struct{}
	link   *Link
}

func (s *told) Stream(context.Context, string, string, string, any) (Events, error) { return s, nil }

func (s *told) Next(ctx context.Context) (json.RawMessage, error) {
	if len(s.events) == 0 {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	next := s.events[0]
	s.events = s.events[1:]
	if err, ok := next.(error); ok {
		return nil, err
	}
	return next.(json.RawMessage), nil
}

func (s *told) Close() { close(s.closed) }

func (s *told) Who() connection.Who { return connection.Who{} }

func (s *told) Send(ctx context.Context, _ connection.Who, request connection.Request) (connection.Answer, error) {
	return s.link.Send(ctx, connection.Server{Address: "https://one.example"}, connection.NewSecret(secret), request)
}

func TestHowAStreamEnds(t *testing.T) {
	one := json.RawMessage("{\"a\":\n1}")
	refusal, silence := &rpcprotocol.Error{Code: "FailedPrecondition", Reason: "WHY"}, &rpcprotocol.Error{Code: "Unavailable", Message: "one.example " + secret}
	for name, tt := range map[string]struct {
		events []any
		open   func(error) bool // nil when it opens
		count  int
		end    func(error) bool
	}{
		"at its end":       {[]any{one, one, io.EOF}, nil, 2, func(err error) bool { return err == io.EOF }},
		"without anything": {[]any{io.EOF}, nil, 0, func(err error) bool { return err == io.EOF }},
		"with a refusal":   {[]any{one, refusal}, nil, 1, func(err error) bool { return err == error(refusal) }},
		"without an answer": {[]any{one, silence}, nil, 1, func(err error) bool {
			return errors.Is(err, ErrNoAnswer) && !mentions(err.Error(), secret, "one.example")
		}},
		"with something else": {[]any{one, json.RawMessage("{")}, nil, 1, func(err error) bool { return err == ErrAnswer }},
		"refused at once":     {[]any{refusal}, func(err error) bool { return code(err) == "FailedPrecondition" && !errors.Is(err, ErrNoAnswer) }, 0, nil},
		"not answered":        {[]any{silence}, func(err error) bool { return errors.Is(err, ErrNoAnswer) }, 0, nil},
	} {
		t.Run(name, func(t *testing.T) {
			s := &told{events: tt.events, closed: make(chan struct{})}
			s.link = New(Options{Caller: s})
			stream, err := Calls{s}.Open(t.Context(), connection.Who{}, backendrpc.MethodAIChatStream, struct{}{})
			if tt.open != nil {
				if !tt.open(err) {
					t.Errorf("opening: %v", err)
				}
				<-s.closed
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for range tt.count {
				var got struct{ A int }
				if err := stream.Next(&got); err != nil || got.A != 1 {
					t.Fatalf("%+v, %v", got, err)
				}
			}
			for range 2 {
				if err := stream.Next(nil); !tt.end(err) {
					t.Errorf("the end: %v", err)
				}
			}
			if stream.Close() != nil || stream.Close() != nil {
				t.Error("closing")
			}
			<-s.closed
		})
	}
	s := &told{closed: make(chan struct{})}
	s.link = New(Options{Caller: s})
	ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel()
	if _, err := (Calls{s}).Open(ctx, connection.Who{}, backendrpc.MethodAIChatStream, struct{}{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("without the patience for it: %v", err)
	}
}

func TestTheFormOfAFile(t *testing.T) {
	for _, file := range [][]byte{nil, {0}, []byte("a file")} {
		about, back, ok := unpack(pack(json.RawMessage(`{"a":1}`), file))
		if !ok || string(about) != `{"a":1}` || !bytes.Equal(back, file) {
			t.Errorf("%q: %q, %q, %v", file, about, back, ok)
		}
	}
	link := New(Options{Caller: fails{}})
	for _, body := range [][]byte{nil, {0, 0, 1}, {0, 0, 0, 3, 'a', 'b'}, {0xff, 0xff, 0xff, 0xff, 'a'}} {
		if _, _, ok := unpack(body); ok {
			t.Errorf("%v is a file", body)
		}
		_, err := link.Send(t.Context(), connection.Server{Address: "https://one.example"}, connection.NewSecret(secret), connection.Request{Method: "POST", Path: backendrpc.MethodBlobUploadBlob, Type: withFile, Body: body})
		if err != ErrCall {
			t.Errorf("%v: %v", body, err)
		}
	}
}
