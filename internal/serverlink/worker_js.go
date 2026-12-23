// SPDX-License-Identifier: MIT

//go:build js && wasm

package serverlink

import (
	"context"
	"encoding/json"

	"github.com/monstercameron/CashFlux/internal/rpcworker"
)

// Worker is the Caller of a browser: the services worker, started with the first call. Apart from this
// package nobody gives it an address or a credential.
func Worker() Caller { return worker{} }

type worker struct{}

func (worker) Invoke(ctx context.Context, endpoint, token, method string, request, response any) error {
	client, err := rpcworker.StartDefault()
	if err != nil {
		return err
	}
	return client.Invoke(ctx, endpoint, token, method, request, response)
}

func (worker) InvokeWithBinaryRequest(ctx context.Context, endpoint, token, method string, request, response any, file []byte) error {
	client, err := rpcworker.StartDefault()
	if err != nil {
		return err
	}
	return client.InvokeWithBinaryRequest(ctx, endpoint, token, method, request, response, file)
}

func (worker) InvokeWithBinaryResponse(ctx context.Context, endpoint, token, method string, request, response any) ([]byte, error) {
	client, err := rpcworker.StartDefault()
	if err != nil {
		return nil, err
	}
	return client.InvokeWithBinaryResponse(ctx, endpoint, token, method, request, response)
}

func (worker) UploadBlob(ctx context.Context, endpoint, token, method string, header, response any, file []byte) error {
	client, err := rpcworker.StartDefault()
	if err != nil {
		return err
	}
	return client.UploadBlob(ctx, endpoint, token, method, header, response, file)
}

func (worker) DownloadBlob(ctx context.Context, endpoint, token, method string, request any) ([]byte, error) {
	client, err := rpcworker.StartDefault()
	if err != nil {
		return nil, err
	}
	return client.DownloadBlob(ctx, endpoint, token, method, request)
}

func (worker) Stream(ctx context.Context, endpoint, token, method string, request any) (Events, error) {
	client, err := rpcworker.StartDefault()
	if err != nil {
		return nil, err
	}
	stream, err := client.OpenServerStream(ctx, endpoint, token, method, request)
	if err != nil {
		return nil, err
	}
	return workerStream{stream}, nil
}

type workerStream struct{ from *rpcworker.Stream }

// Next ends with ctx, because the stream was opened with it or with one that lives longer.
func (s workerStream) Next(ctx context.Context) (json.RawMessage, error) {
	stop := context.AfterFunc(ctx, s.from.Cancel)
	defer stop()
	var raw json.RawMessage
	err := s.from.Recv(&raw)
	return raw, err
}

func (s workerStream) Close() { s.from.Cancel() }
