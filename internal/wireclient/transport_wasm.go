// SPDX-License-Identifier: MIT

//go:build js && wasm

package wireclient

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// PrepareContext uses Werks's built-in relative fetch transport for same-origin
// calls (empty baseURL) when no extra dynamic headers are configured. Cross-
// origin calls (or calls with dynamic headers) supply a custom rpc.Transport
// backed by net/http because Werks v1.23.1's js/wasm transports hardcode
// relative "/_fw/rpc/<name>" URLs (rpc/transport_wasm.go and
// rpc/transport_subscribe_wasm.go:50,96).
func (b *Base) PrepareContext(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if b.baseURL == "" && b.extraHeadersFn == nil {
		return rpc.WithClient(ctx, b.rpcClient)
	}
	return rpc.WithTransport(ctx, b.doHTTPTransport)
}

func (b *Base) newRPCRequest(ctx context.Context, procName string, rawIn []byte, accept string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+"/_fw/rpc/"+procName, bytes.NewReader(rawIn))
	if err != nil {
		return nil, fmt.Errorf("%s: build request for %s: %w", b.pkgName, procName, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if tok := b.Token(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	if b.buildVersion != "" {
		req.Header.Set(rpc.HeaderFWBuild, b.buildVersion)
	}
	for k, v := range b.ExtraHeaders() {
		if k = strings.TrimSpace(k); k != "" {
			if v = strings.TrimSpace(v); v != "" {
				req.Header.Set(k, v)
			}
		}
	}
	return req, nil
}

func (b *Base) doHTTPTransport(ctx context.Context, procName string, kind rpc.ProcedureKind, codec rpc.Codec, in any, outPtr any) error {
	rawIn, err := codec.Marshal(in)
	if err != nil {
		return fmt.Errorf("%s: encode %s: %w", b.pkgName, procName, err)
	}
	if kind == rpc.KindStream {
		feed, ok := outPtr.(*rpc.StreamFeed)
		if !ok || feed == nil {
			return fmt.Errorf("%s: missing stream feed for %s", b.pkgName, procName)
		}
		go b.runStreamTransport(feed, procName, rawIn)
		return nil
	}
	req, err := b.newRPCRequest(ctx, procName, rawIn, "")
	if err != nil {
		return err
	}
	resp, err := b.HTTPClient().Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ParseStatusErrorBody(resp.StatusCode, body)
	}
	if outPtr == nil || len(body) == 0 {
		return nil
	}
	if err := codec.Unmarshal(body, outPtr); err != nil {
		return fmt.Errorf("%s: decode %s: %w", b.pkgName, procName, err)
	}
	return nil
}

func (b *Base) runStreamTransport(feed *rpc.StreamFeed, procName string, rawIn []byte) {
	ctx := feed.Context()
	req, err := b.newRPCRequest(ctx, procName, rawIn, "text/event-stream")
	if err != nil {
		feed.Fail(err)
		return
	}
	resp, err := b.HTTPClient().Do(req)
	if err != nil {
		feed.Fail(err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		feed.Fail(ParseStatusErrorBody(resp.StatusCode, body))
		return
	}
	ended, err := ReadSSEStream(resp.Body, feed.Message, feed.Error)
	if err != nil {
		feed.Truncate(err)
		return
	}
	if ended {
		feed.End()
		return
	}
	feed.Truncate(nil)
}
