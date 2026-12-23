// SPDX-License-Identifier: MIT

package jev

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Why Jev gave no answer.
var (
	ErrOffline = errors.New("jev: the server cannot be reached")
	// ErrNoServer is of a CashFlux without a server that passes requests on. TypeSafe takes none from a
	// web page.
	ErrNoServer = errors.New("jev: there is no server to ask through")
	ErrKey      = errors.New("jev: the key is refused")
	ErrCredit   = errors.New("jev: the account has no credit left")
	ErrBusy     = errors.New("jev: the service is busy or in trouble")
)

// answerWithin is how long one request may take. Jev needs about a second.
const answerWithin = 30 * time.Second

// Client asks Jev at an address, which is that of the relay on the app's own server.
type Client struct {
	HTTP    *http.Client
	Address string
}

// Try asks whether the service takes a key. It sends nothing else.
func (c Client) Try(ctx context.Context, key string) error {
	raw, err := c.do(ctx, http.MethodGet, "/models", key, nil)
	if err == nil && !json.Valid(raw) {
		return ErrNoServer // A server without a relay can answer any address with its own page.
	}
	return err
}

// Found is what Jev is sure of: categories by line.
type Found struct {
	Categories map[int]string
	Tokens     int64
}

// Categories asks about every line. When it fails on the way, Tokens is what was counted until then.
func (c Client) Categories(ctx context.Context, key string, lines, categories []string) (Found, error) {
	out := Found{Categories: map[int]string{}}
	parts, err := Parts(lines, categories)
	if err != nil {
		return out, err
	}
	for _, part := range parts {
		raw, err := c.do(ctx, http.MethodPost, "/systemone", key, part.Body)
		if err != nil {
			return out, err
		}
		tokens, err := part.Read(raw, categories, out.Categories)
		out.Tokens += tokens
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

func (c Client) do(ctx context.Context, method, path, key string, body []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, answerWithin)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, c.Address+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("jev: put the request together: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Content-Type", "application/json")
	quiet(request)
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	answer, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOffline, err)
	}
	defer answer.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(answer.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrOffline, err)
	}
	return raw, refusal(answer.StatusCode)
}

func refusal(status int) error {
	switch {
	case status < 300:
		return nil
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return ErrKey
	case status == http.StatusPaymentRequired:
		return ErrCredit
	case status == http.StatusNotFound || status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented:
		return ErrNoServer
	case status == http.StatusBadGateway:
		return ErrOffline
	case status == http.StatusTooManyRequests || status >= 500:
		return ErrBusy
	}
	return fmt.Errorf("%w: status %d", ErrAnswer, status)
}
