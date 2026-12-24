// SPDX-License-Identifier: MIT

package wireclient

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/monstercameron/GoWebFrameWerks/rpc"
)

// Option configures a Base RPC client.
type Option func(*Base)

// WithHTTPClient sets the *http.Client used for outbound requests.
func WithHTTPClient(hc *http.Client) Option {
	return func(b *Base) {
		b.httpClient = hc
	}
}

// WithBuildVersion sets the X-FW-Build header sent on outgoing RPC requests.
func WithBuildVersion(build string) Option {
	return func(b *Base) {
		b.buildVersion = strings.TrimSpace(build)
	}
}

// WithHeaderFunc attaches extra request headers computed dynamically per call
// (for example, X-CashFlux-Device-ID on RefreshToken).
func WithHeaderFunc(fn func() map[string]string) Option {
	return func(b *Base) {
		b.extraHeadersFn = fn
	}
}

// WithOfflineError sets the sentinel error wrapped for network failures.
func WithOfflineError(err error) Option {
	return func(b *Base) {
		b.offlineErr = err
	}
}

// WithPathPrefix overrides the default "/_fw/rpc/" procedure path prefix.
// Werks v1.23.1 hardcodes "/_fw/rpc/" in rpc/transport_native.go:118,393,447,
// rpc/transport_wasm.go:28, rpc/transport_subscribe_wasm.go:50,95, and
// rpc/upload.go:245, so callers using another route (such as /v1/admin/rpc/)
// route through wireclient's shared HTTP transport.
func WithPathPrefix(prefix string) Option {
	return func(b *Base) {
		b.pathPrefix = strings.TrimSpace(prefix)
	}
}

// WithResponseHeaderFunc observes response headers on every HTTP RPC reply.
func WithResponseHeaderFunc(fn func(http.Header)) Option {
	return func(b *Base) {
		b.onRespHeaders = fn
	}
}

// WithUnauthorizedRetry installs a hook invoked once after an HTTP 401 reply.
// Returning true repeats that single call; network and read errors are never
// retried so mutations cannot be replayed after a lost connection.
func WithUnauthorizedRetry(fn func() bool) Option {
	return func(b *Base) {
		b.refreshOn401 = fn
	}
}

// Base holds the shared HTTP, auth, build-version, and error-mapping state for
// typed Werks/Wire RPC clients.
type Base struct {
	pkgName        string
	baseURL        string
	pathPrefix     string
	tokenFn        func() string
	httpClient     *http.Client
	buildVersion   string
	extraHeadersFn func() map[string]string
	onRespHeaders  func(http.Header)
	refreshOn401   func() bool
	offlineErr     error
	rpcClient      *rpc.Client
}

// NewBase builds a Base targeting baseURL and attaching the bearer token
// returned by tokenFn on each request. An empty baseURL uses same-origin
// requests on js/wasm.
func NewBase(pkgName, baseURL string, tokenFn func() string, opts ...Option) *Base {
	b := &Base{
		pkgName: pkgName,
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		tokenFn: tokenFn,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(b)
		}
	}
	rpcOpts := []rpc.ClientOption{
		rpc.WithClientInterceptor(rpc.AuthHeaderInterceptor(func(context.Context) string {
			if b.tokenFn == nil {
				return ""
			}
			return strings.TrimSpace(b.tokenFn())
		})),
	}
	if b.buildVersion != "" {
		rpcOpts = append(rpcOpts, rpc.WithClientBuildVersion(b.buildVersion))
	}
	if b.extraHeadersFn != nil {
		rpcOpts = append(rpcOpts, rpc.WithClientInterceptor(extraHeadersInterceptor(b.extraHeadersFn)))
	}
	b.rpcClient = rpc.NewClient(rpcOpts...)
	return b
}

func extraHeadersInterceptor(fn func() map[string]string) rpc.ClientInterceptor {
	return func(ctx context.Context, req *rpc.ClientRequest, next rpc.ClientInvoker) (*rpc.ClientResponse, error) {
		for k, v := range fn() {
			k = strings.TrimSpace(k)
			v = strings.TrimSpace(v)
			if k == "" || v == "" || req == nil {
				continue
			}
			if req.Headers == nil {
				req.Headers = make(map[string]string)
			}
			req.Headers[k] = v
		}
		return next(ctx, req)
	}
}

// BaseURL returns the normalized base URL (without trailing slash).
func (b *Base) BaseURL() string { return b.baseURL }

// PathPrefix returns the normalized RPC path prefix ending with "/".
func (b *Base) PathPrefix() string {
	p := strings.TrimSpace(b.pathPrefix)
	if p == "" {
		return "/_fw/rpc/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if !strings.HasSuffix(p, "/") {
		p += "/"
	}
	return p
}

func (b *Base) usesCustomTransport() bool {
	return b.pathPrefix != "" || b.onRespHeaders != nil || b.refreshOn401 != nil
}

// HTTPClient returns the configured *http.Client or http.DefaultClient.
func (b *Base) HTTPClient() *http.Client {
	if b.httpClient != nil {
		return b.httpClient
	}
	return http.DefaultClient
}

// Token returns the current trimmed bearer token, or "".
func (b *Base) Token() string {
	if b.tokenFn == nil {
		return ""
	}
	return strings.TrimSpace(b.tokenFn())
}

// BuildVersion returns the configured X-FW-Build header value.
func (b *Base) BuildVersion() string { return b.buildVersion }

// ExtraHeaders returns any dynamic extra headers configured via WithHeaderFunc.
func (b *Base) ExtraHeaders() map[string]string {
	if b.extraHeadersFn == nil {
		return nil
	}
	return b.extraHeadersFn()
}

// Classify maps err using ClassifyError and the configured offline sentinel.
func (b *Base) Classify(ctx context.Context, err error) error {
	return ClassifyError(ctx, err, b.offlineErr)
}

// Base64EncodedBytes returns the exact length of standard base64 encoding for
// n raw bytes: ceil(n/3) * 4. Non-positive values return 0.
func Base64EncodedBytes(n int64) int64 {
	if n <= 0 {
		return 0
	}
	return ((n + 2) / 3) * 4
}

// SubscribeOneAttempt opens a single-attempt typed stream, calls heard for each
// received event, and translates the final StreamResult into nil (clean end),
// ErrStreamLost (truncated), or a classified error.
func SubscribeOneAttempt[In, Out any](
	ctx context.Context,
	b *Base,
	proc *rpc.StreamDef[In, Out],
	req In,
	heard func(Out),
) error {
	ctx = b.PrepareContext(ctx)
	done := make(chan rpc.StreamResult, 1)
	proc.SubscribeWith(
		ctx,
		req,
		func(ev Out) {
			if heard != nil {
				heard(ev)
			}
		},
		nil,
		rpc.SingleAttempt(),
		rpc.OnDone(func(res rpc.StreamResult) {
			done <- res
		}),
	)
	res := <-done
	switch res.Outcome {
	case rpc.StreamCompleted:
		return nil
	case rpc.StreamTruncated:
		if res.Err == nil {
			return ErrStreamLost
		}
		return fmt.Errorf("%w: %w", ErrStreamLost, res.Err)
	default:
		return b.Classify(ctx, res.Err)
	}
}
