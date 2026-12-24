// SPDX-License-Identifier: MIT

//go:build js && wasm

package syncrpc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// prepareContext uses Werks's built-in relative fetch transport for same-origin
// calls (empty baseURL). Because Werks v1.23.1's js/wasm transport hardcodes
// relative "/_fw/rpc/<name>" URLs and omits WithBaseURL, cross-origin calls
// supply a custom rpc.Transport backed by net/http (which uses browser fetch).
func (c *Client) prepareContext(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if c.baseURL == "" {
		return rpc.WithClient(ctx, c.rpcClient)
	}
	return rpc.WithTransport(ctx, c.doHTTPTransport)
}

func (c *Client) doHTTPTransport(ctx context.Context, procName string, _ rpc.ProcedureKind, codec rpc.Codec, in any, outPtr any) error {
	rawIn, err := codec.Marshal(in)
	if err != nil {
		return fmt.Errorf("syncrpc: encode %s: %w", procName, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/_fw/rpc/"+procName, bytes.NewReader(rawIn))
	if err != nil {
		return fmt.Errorf("syncrpc: build request for %s: %w", procName, err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.tokenFn != nil {
		if tok := strings.TrimSpace(c.tokenFn()); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
	}
	if c.buildVersion != "" {
		req.Header.Set(rpc.HeaderFWBuild, c.buildVersion)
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
		var se rpc.StatusError
		if len(body) > 0 && json.Unmarshal(body, &se) == nil && (se.Code != "" || se.Message != "") {
			if se.Status == 0 {
				se.Status = resp.StatusCode
			}
			return &se
		}
		return &rpc.StatusError{
			Status:  resp.StatusCode,
			Code:    "request_failed",
			Message: http.StatusText(resp.StatusCode),
		}
	}
	if outPtr == nil || len(body) == 0 {
		return nil
	}
	if err := codec.Unmarshal(body, outPtr); err != nil {
		return fmt.Errorf("syncrpc: decode %s: %w", procName, err)
	}
	return nil
}
