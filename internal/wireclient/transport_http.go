// SPDX-License-Identifier: MIT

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

func (b *Base) newRPCRequest(ctx context.Context, procName string, rawIn []byte, accept string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.baseURL+b.PathPrefix()+procName, bytes.NewReader(rawIn))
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
	for attempt := 0; attempt < 2; attempt++ {
		req, err := b.newRPCRequest(ctx, procName, rawIn, "")
		if err != nil {
			return err
		}
		resp, err := b.HTTPClient().Do(req)
		if err != nil {
			// Never retry after a lost connection: a mutation may already have run.
			return err
		}
		if b.onRespHeaders != nil {
			b.onRespHeaders(resp.Header)
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			// Never retry after a truncated response: the server may have committed it.
			return readErr
		}
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 && b.refreshOn401 != nil && b.refreshOn401() {
			continue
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
	return ParseStatusErrorBody(http.StatusUnauthorized, nil)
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
