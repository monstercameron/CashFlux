// SPDX-License-Identifier: MIT

//go:build js && wasm

package syncrpc

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// prepareContext uses Werks's built-in relative fetch transport for same-origin
// calls (empty baseURL). Because Werks v1.23.1's js/wasm transports hardcode
// relative "/_fw/rpc/<name>" URLs (rpc/transport_wasm.go and
// rpc/transport_subscribe_wasm.go:50,96), cross-origin calls supply a custom
// rpc.Transport backed by net/http (which uses browser fetch and carries
// Authorization headers without placing tokens in URLs).
func (c *Client) prepareContext(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if c.baseURL == "" {
		return rpc.WithClient(ctx, c.rpcClient)
	}
	return rpc.WithTransport(ctx, c.doHTTPTransport)
}

func (c *Client) newRPCRequest(ctx context.Context, procName string, rawIn []byte, accept string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/_fw/rpc/"+procName, bytes.NewReader(rawIn))
	if err != nil {
		return nil, fmt.Errorf("syncrpc: build request for %s: %w", procName, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if c.tokenFn != nil {
		if tok := strings.TrimSpace(c.tokenFn()); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	if c.buildVersion != "" {
		req.Header.Set(rpc.HeaderFWBuild, c.buildVersion)
	}
	return req, nil
}

func (c *Client) doHTTPTransport(ctx context.Context, procName string, kind rpc.ProcedureKind, codec rpc.Codec, in any, outPtr any) error {
	rawIn, err := codec.Marshal(in)
	if err != nil {
		return fmt.Errorf("syncrpc: encode %s: %w", procName, err)
	}
	if kind == rpc.KindStream {
		feed, ok := outPtr.(*rpc.StreamFeed)
		if !ok || feed == nil {
			return fmt.Errorf("syncrpc: missing stream feed for %s", procName)
		}
		go c.runStreamTransport(feed, procName, rawIn)
		return nil
	}
	req, err := c.newRPCRequest(ctx, procName, rawIn, "")
	if err != nil {
		return err
	}
	hc := c.httpClient
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseStatusErrorBody(resp.StatusCode, body)
	}
	if outPtr == nil || len(body) == 0 {
		return nil
	}
	if err := codec.Unmarshal(body, outPtr); err != nil {
		return fmt.Errorf("syncrpc: decode %s: %w", procName, err)
	}
	return nil
}

func (c *Client) runStreamTransport(feed *rpc.StreamFeed, procName string, rawIn []byte) {
	ctx := feed.Context()
	req, err := c.newRPCRequest(ctx, procName, rawIn, "text/event-stream")
	if err != nil {
		feed.Fail(err)
		return
	}
	hc := c.httpClient
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		feed.Fail(err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		feed.Fail(parseStatusErrorBody(resp.StatusCode, body))
		return
	}
	ended, err := readSSEStream(resp.Body, feed.Message, feed.Error)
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
