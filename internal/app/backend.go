// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall/js"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendauth"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncstate"
	"github.com/monstercameron/CashFlux/internal/uistate"
)

const defaultBackendURL = "http://127.0.0.1:8081"

type backendVersionResponse struct {
	APIVersion          string   `json:"apiVersion"`
	MinClientAPIVersion string   `json:"minClientApiVersion"`
	AuthMode            string   `json:"authMode"`
	AuthProviders       []string `json:"authProviders"`
	HostedApp           bool     `json:"hostedApp"`
	// CustomAuthEnabled/BillingEnabled/PaymentProviders mirror
	// server.VersionResponse's matching fields — previously the server sent
	// these but the client silently dropped them by never decoding into a
	// matching field.
	CustomAuthEnabled bool             `json:"customAuthEnabled"`
	BillingEnabled    bool             `json:"billingEnabled"`
	PaymentProviders  []string         `json:"paymentProviders"`
	Offer             *cloudoffer.Wire `json:"offer,omitempty"`
	// RegistrationOpen mirrors server.VersionResponse.RegistrationOpen — see
	// its doc comment.
	RegistrationOpen bool `json:"registrationOpen"`
}

type billingSessionResponse struct {
	URL string `json:"url"`
}

func normalizedBackendEndpoint(endpoint string) string {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if endpoint == "" {
		return defaultBackendURL
	}
	return endpoint
}

func validateBackendTransport(endpoint string) error {
	return backendauth.ValidateServerEndpoint(endpoint)
}

func backendOrigin(endpoint string) string {
	u, err := url.Parse(normalizedBackendEndpoint(endpoint))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// appOrigin returns the page's own origin (scheme://host:port), or "" off the browser.
func appOrigin() string {
	loc := js.Global().Get("location")
	if !loc.Truthy() {
		return ""
	}
	o := loc.Get("origin")
	if !o.Truthy() {
		return ""
	}
	return o.String()
}

// originMismatchHint explains the cross-origin requirement when the backend URL
// differs from the page's origin. A separately hosted backend must explicitly
// allow the app's origin in CORS and in the gRPC bridge's origin check.
func originMismatchHint(endpoint string) string {
	page := appOrigin()
	backend := backendOrigin(endpoint)
	if page == "" || backend == "" || strings.EqualFold(page, backend) {
		return ""
	}
	return fmt.Sprintf(" This app is loaded from %s, but the backend is %s. Configure the backend to allow this app's origin, or open the app from %s. Localhost and 127.0.0.1 count as different origins.",
		page, backend, backend)
}

// backendStatusHint turns a non-2xx discovery status into an actionable message. A 502/503/504 from
// the discovery probe is almost always the offline service worker masking a request that never
// reached a server (cross-origin, an extra path in the URL, or an unreachable host) rather than a
// real gateway timeout — so it points at those causes instead of the raw code.
func backendStatusHint(code int, endpoint string) string {
	switch code {
	case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return fmt.Sprintf("The connection to %s failed (HTTP %d). Check the server and its base address (for example, http://127.0.0.1:8095, with no /budget path).%s",
			endpoint, code, originMismatchHint(endpoint))
	case http.StatusNotFound:
		return fmt.Sprintf("No backend found at %s (HTTP 404). Use the server's base URL only — with no path like /budget.%s", endpoint, originMismatchHint(endpoint))
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Sprintf("The backend rejected the public connection check (HTTP %d). Check the address and server access policy.", code)
	default:
		return fmt.Sprintf("Backend returned HTTP %d.%s", code, originMismatchHint(endpoint))
	}
}

func testBackendConnection(endpoint string, onDone func(backendauth.Discovery), onError func(string)) {
	endpoint = normalizedBackendEndpoint(endpoint)
	if err := backendauth.ValidateServerEndpoint(endpoint); err != nil {
		onError(err.Error())
		return
	}
	go func() {
		req, err := http.NewRequest(http.MethodGet, endpoint+"/v1/version", nil)
		if err != nil {
			onError("Backend URL is invalid.")
			return
		}
		// Discovery is public. Never attach an account token to a user-entered
		// address, and do not let an unresponsive host hold setup indefinitely.
		resp, err := noRedirectClient(10 * time.Second).Do(req)
		if err != nil {
			onError("Couldn't reach a backend at " + endpoint + ". Check the server is running and the URL is its base address (e.g. http://127.0.0.1:8095) with no extra path." + originMismatchHint(endpoint))
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			onError(backendStatusHint(resp.StatusCode, endpoint))
			return
		}
		var version backendVersionResponse
		if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&version); err != nil {
			onError(endpoint + " responded, but not like a CashFlux backend. Make sure it's the sync server's base URL — no /budget or other path." + originMismatchHint(endpoint))
			return
		}
		if !backendauth.CompatibleVersion(version.APIVersion, version.MinClientAPIVersion) {
			onError("Backend API version is not compatible.")
			return
		}
		var offer *cloudoffer.Offer
		if version.Offer != nil {
			decoded := version.Offer.ToOffer()
			offer = &decoded
		}
		onDone(backendauth.Discovery{
			AuthMode:          version.AuthMode,
			AuthProviders:     version.AuthProviders,
			HostedApp:         version.HostedApp,
			CustomAuthEnabled: version.CustomAuthEnabled,
			RegistrationOpen:  version.RegistrationOpen,
			BillingEnabled:    version.BillingEnabled,
			PaymentProviders:  version.PaymentProviders,
			Offer:             offer,
		}.Normalize())
	}()
}

func uploadOpenAIKeyToBackend(endpoint, token, key string, onDone func(), onError func(string)) {
	endpoint = normalizedBackendEndpoint(endpoint)
	token = strings.TrimSpace(token)
	key = strings.TrimSpace(key)
	if token == "" {
		onError("Add a backend token before uploading the key.")
		return
	}
	if key == "" {
		onError("Add your OpenAI key before uploading it.")
		return
	}
	go func() {
		ctx := context.Background()
		var out backendrpc.SetKeyResponse
		err := invokeWorkerRPC(ctx, endpoint, token, backendrpc.MethodAISetKey,
			backendrpc.SetKeyRequest{Provider: "openai", Key: key}, &out)
		if err == nil && out.Stored {
			onDone()
			return
		}
		if err == nil {
			onError("Backend rejected the key upload.")
			return
		}
		onError(customSyncErrorMessage(err, "key upload failed"))
	}()
}

// removeOpenAIKeyFromBackend deletes the server-stored OpenAI key by sending an
// empty key to AISetKey — the server treats that as a remove (§7.11). onDone fires
// when the key is cleared (out.Stored == false).
func removeOpenAIKeyFromBackend(endpoint, token string, onDone func(), onError func(string)) {
	endpoint = normalizedBackendEndpoint(endpoint)
	token = strings.TrimSpace(token)
	if token == "" {
		onError("Sign in before removing the cloud key.")
		return
	}
	go func() {
		ctx := context.Background()
		var out backendrpc.SetKeyResponse
		err := invokeWorkerRPC(ctx, endpoint, token, backendrpc.MethodAISetKey,
			backendrpc.SetKeyRequest{Provider: "openai", Key: ""}, &out)
		if err == nil {
			onDone()
			return
		}
		onError(customSyncErrorMessage(err, "key removal failed"))
	}()
}

func startOAuthLogin(endpoint, provider string, onDone func(token, csrf, userID string), onError func(string)) {
	endpoint = normalizedBackendEndpoint(endpoint)
	if err := validateBackendTransport(endpoint); err != nil {
		onError(err.Error())
		return
	}
	provider = strings.TrimSpace(provider)
	origin := backendOrigin(endpoint)
	if provider == "" || origin == "" {
		onError("Backend OAuth configuration is invalid.")
		return
	}
	window := js.Global().Get("window")
	var listener js.Func
	cleanup := func() {
		window.Call("removeEventListener", "message", listener)
		listener.Release()
	}
	listener = js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) == 0 {
			return nil
		}
		event := args[0]
		if event.Get("origin").String() != origin {
			return nil
		}
		data := event.Get("data")
		if data.IsUndefined() || data.IsNull() || data.Get("type").String() != "cashflux.oauth" {
			return nil
		}
		cleanup()
		token := strings.TrimSpace(data.Get("accessToken").String())
		csrf := strings.TrimSpace(data.Get("csrf").String())
		userID := strings.TrimSpace(data.Get("userId").String())
		if token == "" {
			onError("Backend OAuth response did not include an access token.")
			return nil
		}
		onDone(token, csrf, userID)
		return nil
	})
	window.Call("addEventListener", "message", listener)
	returnTo := js.Global().Get("location").Get("href").String()
	loginURL := endpoint + "/v1/auth/" + url.PathEscape(provider) + "?returnTo=" + url.QueryEscape(returnTo)
	popup := window.Call("open", loginURL, "cashflux-oauth", "popup,width=520,height=720")
	if popup.IsUndefined() || popup.IsNull() {
		cleanup()
		onError("The browser blocked the OAuth sign-in window.")
	}
}

func signOutBackendOAuth(endpoint, token, csrf string, onDone func(error)) {
	csrf = strings.TrimSpace(csrf)
	if csrf == "" {
		onDone(fmt.Errorf("cookie sign-out requires the CSRF security cookie"))
		return
	}
	endpoint = normalizedBackendEndpoint(endpoint)
	if err := validateBackendTransport(endpoint); err != nil {
		onDone(err)
		return
	}
	headers := js.Global().Get("Headers").New()
	if strings.TrimSpace(token) != "" {
		headers.Call("set", "Authorization", "Bearer "+strings.TrimSpace(token))
	}
	headers.Call("set", "X-CashFlux-CSRF", csrf)
	opts := js.Global().Get("Object").New()
	opts.Set("method", "POST")
	opts.Set("credentials", "include")
	opts.Set("redirect", "error")
	opts.Set("headers", headers)
	go func() {
		err := fetchRequestStatus(endpoint+"/v1/auth/refresh/logout", opts, "cookie sign-out")
		onDone(err)
	}()
}

// signOutBackendSession revokes the credential family that actually backs the
// current client. Password/pairing sessions keep their refresh credential in
// browser storage and must use AuthService.Logout; OAuth sessions retain the
// existing cookie-backed HTTP logout path.
func signOutBackendSession(endpoint, token, csrf string, onDone func(error)) {
	refresh := strings.TrimSpace(lsGet(authRefreshTokenKey))
	if refresh == "" {
		signOutBackendOAuth(endpoint, token, csrf, onDone)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		dialToken := strings.TrimSpace(token)
		if dialToken == "" {
			dialToken = "refresh"
		}
		var out backendrpc.LogoutResponse
		err := invokeWorkerRPC(ctx, normalizedBackendEndpoint(endpoint), dialToken,
			backendrpc.MethodAuthLogout, backendrpc.LogoutRequest{RefreshToken: refresh}, &out)
		onDone(err)
	}()
}

// fetchRequestStatus awaits a browser fetch and returns only after the response
// status is known. Cookie-backed session changes must not be acknowledged before
// the server confirms the durable operation.
func noRedirectClient(timeout time.Duration) *http.Client {
	return serverClient(timeout)
}

// enforceNoRedirect ensures fetch options passed to shared helpers refuse
// redirects even if a future caller forgets. Callers still declare the
// redirect policy explicitly for TestNoRequestToTheServerMayBeSentOn.
func enforceNoRedirect(opts js.Value) js.Value {
	if !opts.Truthy() {
		opts = js.Global().Get("Object").New()
	}
	const redirectOpt = "redirect"
	opts.Set(redirectOpt, "error")
	return opts
}

func fetchRequestStatus(endpoint string, opts js.Value, operation string) error {
	type result struct {
		status int
		err    error
	}
	done := make(chan result, 1)
	var received, failed js.Func
	received = js.FuncOf(func(_ js.Value, args []js.Value) any {
		done <- result{status: args[0].Get("status").Int()}
		return nil
	})
	failed = js.FuncOf(func(_ js.Value, _ []js.Value) any {
		done <- result{err: fmt.Errorf("%s request could not reach the server", operation)}
		return nil
	})
	defer received.Release()
	defer failed.Release()
	js.Global().Call("fetch", endpoint, enforceNoRedirect(opts)).Call("then", received).Call("catch", failed)
	res := <-done
	if res.err != nil {
		return res.err
	}
	if res.status < 200 || res.status >= 300 {
		return fmt.Errorf("%s failed: HTTP %d", operation, res.status)
	}
	return nil
}

func startBillingCheckout(endpoint, token, interval, provider string, offer *cloudoffer.Offer, onError func(string)) {
	path := "/v1/billing/checkout"
	// Only append the selector for a non-default provider so existing Stripe
	// requests are byte-for-byte unchanged.
	if p := strings.ToLower(strings.TrimSpace(provider)); p != "" && p != "stripe" {
		path += "?provider=" + url.QueryEscape(p)
	}
	body := map[string]any{"interval": strings.TrimSpace(interval)}
	if offer != nil && offer.Valid() {
		body["offer"] = offer.ToWire()
	}
	createBillingSession(endpoint, token, path, body, onError)
}

func openBillingPortal(endpoint, token string, onError func(string)) {
	createBillingSession(endpoint, token, "/v1/billing/portal", map[string]string{}, onError)
}

func createBillingSession(endpoint, token, path string, body any, onError func(string)) {
	endpoint = normalizedBackendEndpoint(endpoint)
	if err := validateBackendTransport(endpoint); err != nil {
		onError(err.Error())
		return
	}
	token = strings.TrimSpace(token)
	if token == "" {
		onError("Add a backend token before opening billing.")
		return
	}
	go func() {
		data, err := json.Marshal(body)
		if err != nil {
			onError("Billing request could not be prepared.")
			return
		}
		req, err := http.NewRequest(http.MethodPost, endpoint+path, bytes.NewReader(data))
		if err != nil {
			onError("Backend URL is invalid.")
			return
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := noRedirectClient(15 * time.Second).Do(req)
		if err != nil {
			onError("Couldn't reach the backend server.")
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			onError(billingErrorMessage(resp.StatusCode, errBody))
			return
		}
		var out billingSessionResponse
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || strings.TrimSpace(out.URL) == "" {
			onError("Backend billing response was invalid.")
			return
		}
		js.Global().Get("location").Call("assign", strings.TrimSpace(out.URL))
	}()
}

// billingErrorMessage returns the server's plain error message when present,
// falling back to the HTTP status code.
func billingErrorMessage(status int, body []byte) string {
	var parsed struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &parsed) == nil {
		if msg := strings.TrimSpace(parsed.Error.Message); msg != "" {
			return msg
		}
		if msg := strings.TrimSpace(parsed.Message); msg != "" {
			return msg
		}
	}
	return fmt.Sprintf("Backend returned HTTP %d.", status)
}

func prepareBackendSyncDataset(ctx context.Context, endpoint, token, workspaceID string, data []byte) ([]byte, error) {
	defer timePhase("prepare.total")()
	if !datasetEncryptionActive() {
		return nil, fmt.Errorf("sync snapshot: %s", syncstate.DataProtectionMessage)
	}
	passcode := activePasscode
	done := timePhase("prepare.import")
	ds, err := store.Import(data)
	done()
	if err != nil {
		return nil, err
	}
	// The encrypted snapshot can be opened by another device with the same App
	// Lock passcode. Keep this browser's endpoint and bearer out of that shared
	// payload even though the server itself cannot decrypt it.
	changed := stripDatasetDeviceSecrets(&ds)
	for i := range ds.Artifacts {
		if len(ds.Artifacts[i].Bytes) == 0 {
			continue
		}
		maybeYield() // encrypting and uploading a blob is not worth a dropped frame
		ref, err := uploadBackendArtifactBlob(ctx, endpoint, token, workspaceID, ds.Artifacts[i])
		if err != nil {
			return nil, err
		}
		ds.Artifacts[i].BlobRef = &ref
		ds.Artifacts[i].Bytes = nil
		changed = true
	}
	out := data
	if changed {
		defer timePhase("prepare.export")()
		out, err = store.Export(ds)
		if err != nil {
			return nil, err
		}
	}
	// Zero-knowledge push: when at-rest encryption is active, the snapshot the server
	// stores is the cryptobox envelope, not plaintext JSON. The envelope embeds its
	// own salt, so any device with the same passcode decrypts it on pull — no salt
	// channel. Artifact blob bytes were already encrypted at upload time above.
	if datasetEncryptionActive() && activePasscode == passcode {
		doneEnc := timePhase("prepare.encrypt")
		env, err := encryptDatasetSync(out, passcode)
		doneEnc()
		if err != nil {
			return nil, err
		}
		// Guard: never push an empty or non-envelope result — that would clobber the
		// server snapshot with unusable bytes. Fail the push so it retries instead.
		if len(env) == 0 || !cryptobox.IsEnvelope(env) {
			return nil, errSyncEncryptEmpty
		}
		if !datasetEncryptionActive() || activePasscode != passcode {
			return nil, fmt.Errorf("sync snapshot: %s", syncstate.DataProtectionMessage)
		}
		return env, nil
	}
	return nil, fmt.Errorf("sync snapshot: %s", syncstate.DataProtectionMessage)
}

// uploadedBlobCache remembers content-addressed ciphertext hashes already
// confirmed linked to (endpoint, workspaceID) during this session so repeated
// pushes do not re-encrypt and re-upload unchanged attachments O(N) times.
var uploadedBlobCache = struct {
	sync.Mutex
	sizes map[string]int
}{sizes: make(map[string]int)}

func clearUploadedBlobCache() {
	uploadedBlobCache.Lock()
	uploadedBlobCache.sizes = make(map[string]int)
	uploadedBlobCache.Unlock()
}

func hydrateBackendSyncDataset(ctx context.Context, endpoint, token, workspaceID string, data []byte) ([]byte, error) {
	defer timePhase("hydrate.total")()
	// Zero-knowledge pull: a server snapshot may be a cryptobox envelope. Decrypt it
	// to plaintext JSON before importing. If the passcode is unknown (app locked),
	// signal the caller to defer — never drop it, and never try to import ciphertext.
	if cryptobox.IsEnvelope(data) {
		if activePasscode == "" {
			return nil, errSyncDatasetLocked
		}
		doneDec := timePhase("hydrate.decrypt")
		plain, err := decryptEnvelopeSync(data, activePasscode)
		doneDec()
		if err != nil {
			return nil, err
		}
		data = plain
	}
	doneImp := timePhase("hydrate.import")
	ds, err := store.Import(data)
	doneImp()
	if err != nil {
		if errors.Is(err, store.ErrNewer) {
			return nil, syncengine.ErrNewerApp
		}
		return nil, err
	}
	changed := false
	for i := range ds.Artifacts {
		if len(ds.Artifacts[i].Bytes) > 0 || ds.Artifacts[i].BlobRef == nil || strings.TrimSpace(ds.Artifacts[i].BlobRef.Hash) == "" {
			continue
		}
		// Incremental blob pull: consult local encrypted IndexedDB first before
		// downloading from the server. When local bytes already exist and match
		// the referenced ciphertext hash under the current install salt, reuse
		// them with zero network traffic.
		if cached, ok := cachedLocalArtifactBytes(ds.Artifacts[i].ID, ds.Artifacts[i].BlobRef.Hash); ok {
			ds.Artifacts[i].Bytes = cached
			if ds.Artifacts[i].Size == 0 {
				ds.Artifacts[i].Size = len(cached)
			}
			changed = true
			continue
		}
		maybeYield() // downloading and decrypting a blob is not worth a dropped frame
		bytes, err := downloadBackendArtifactBlob(ctx, endpoint, token, workspaceID, ds.Artifacts[i].BlobRef.Hash)
		if err != nil {
			return nil, err
		}
		ds.Artifacts[i].Bytes = bytes
		if ds.Artifacts[i].Size == 0 {
			ds.Artifacts[i].Size = len(bytes)
		}
		changed = true
	}
	if !changed {
		return data, nil
	}
	return store.Export(ds)
}

func cachedLocalArtifactBytes(artifactID, expectedHash string) ([]byte, bool) {
	if artifactID == "" || expectedHash == "" || localEncryptedArtifactStore.Raw == nil {
		return nil, false
	}
	_, raw, ok, err := localEncryptedArtifactStore.Get(artifactID)
	if err != nil || !ok || len(raw) == 0 {
		return nil, false
	}
	if !datasetEncryptionActive() {
		return nil, false
	}
	enc, err := encryptArtifactSync(raw)
	if err != nil {
		return nil, false
	}
	sum := sha256.Sum256(enc)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), strings.TrimSpace(expectedHash)) {
		return nil, false
	}
	return raw, true
}

// uploadBackendArtifactBlob uploads an artifact's bytes over the authenticated
// BlobService gRPC stream (TODOS.md C426), replacing the former REST
// PUT /v1/blobs/{hash}?workspaceId=... call. workspaceID IS sent to the
// server (as UploadBlobHeader.WorkspaceID): the server verifies the caller
// owns that workspace and links the committed blob to it — the same
// LinkWorkspaceBlob step blob_http.go's handlePutBlob performs. Without it,
// the blob is never attributed to anyone: BlobService's quota accounting
// (Store.UserBlobBytes) sums bytes reachable through workspace_blobs links,
// so an unlinked upload silently never counts against the account's storage
// cap, and DownloadBlob has nothing to scope tenant access by.
func uploadBackendArtifactBlob(ctx context.Context, endpoint, token, workspaceID string, art domain.Artifact) (domain.BlobRef, error) {
	if !datasetEncryptionActive() {
		decision := syncstate.DecideEncryptedUpload(false)
		setSyncStatus(syncStatus{
			State:   string(decision.Status),
			Pending: pendingSyncCount(),
			Message: decision.Message,
		})
		return domain.BlobRef{}, fmt.Errorf("blob upload: %s", decision.Message)
	}
	// When encryption is active the server stores ciphertext — it never sees the
	// plaintext bytes. The payload is the encrypted envelope; MIME is reported as
	// application/octet-stream so the real MIME is not leaked. The artifact's
	// MIME is preserved in the dataset record (which is itself encrypted at rest),
	// so the client can still render the blob correctly after decryption.
	payload := art.Bytes
	mime := strings.TrimSpace(art.MIME)
	if mime == "" {
		mime = "application/octet-stream"
	}
	enc, err := encryptArtifactSync(art.Bytes)
	if err != nil {
		return domain.BlobRef{}, fmt.Errorf("blob upload: encrypt artifact: %w", err)
	}
	if len(enc) == 0 || !cryptobox.IsEnvelope(enc) {
		return domain.BlobRef{}, fmt.Errorf("blob upload: encrypted artifact is not a valid envelope")
	}
	payload = enc
	mime = "application/octet-stream"

	sum := sha256.Sum256(payload)
	hash := hex.EncodeToString(sum[:])
	cacheKey := normalizedBackendEndpoint(endpoint) + "\x00" + workspaceID + "\x00" + hash
	uploadedBlobCache.Lock()
	cachedSize, alreadyUploaded := uploadedBlobCache.sizes[cacheKey]
	uploadedBlobCache.Unlock()
	if alreadyUploaded {
		return domain.BlobRef{Hash: hash, MIME: art.MIME, Size: cachedSize}, nil
	}
	pr := prefs.Prefs{ServerURL: endpoint, ServerToken: token}
	size, err := uploadBlobStream(ctx, pr, workspaceID, hash, payload, mime, true)
	if err != nil {
		return domain.BlobRef{}, err
	}
	uploadedBlobCache.Lock()
	uploadedBlobCache.sizes[cacheKey] = int(size)
	uploadedBlobCache.Unlock()
	// Store the real MIME in BlobRef so the client can render the artifact. Size
	// reflects the on-wire payload (ciphertext) for storage accounting; the
	// artifact domain record carries the unencrypted Size separately.
	return domain.BlobRef{Hash: hash, MIME: art.MIME, Size: int(size)}, nil
}

// uploadBlobStream drives one UploadBlob client stream: a header chunk
// (hash + declared size) followed by fixed-size data chunks, then reads the
// server's single UploadBlobResponse. On an Unauthenticated failure it
// performs the same C423 reactive fallback as the unary call sites — one
// RefreshToken attempt, then retries the whole stream exactly once with the
// refreshed token — since a half-sent client stream cannot be resumed
// in place; retrying from the top is the correct (and only) recovery.
func uploadBlobStream(ctx context.Context, pr prefs.Prefs, workspaceID, hash string, payload []byte, mime string, allowRetry bool) (int64, error) {
	var resp backendrpc.UploadBlobResponse
	err := uploadWorkerBlob(ctx, pr.ServerURL, effectiveServerToken(pr), backendrpc.MethodBlobUploadBlob,
		buildUploadBlobHeader(workspaceID, hash, int64(len(payload)), mime), &resp, payload)
	if err != nil {
		if allowRetry && isAuthError(err) && refreshAccessToken(ctx, pr) {
			return uploadBlobStream(ctx, uistate.LoadPrefs().Normalize(), workspaceID, hash, payload, mime, false)
		}
		return 0, err
	}
	return resp.Size, nil
}

// downloadBackendArtifactBlob downloads a content-addressed blob over the
// authenticated BlobService gRPC stream (TODOS.md C426), replacing the
// former REST GET /v1/blobs/{hash} call. workspaceID IS sent to the server
// (as DownloadBlobRequest.WorkspaceID): the server verifies the caller owns
// that workspace and that the blob is linked to it before streaming any
// bytes back — without it every request is rejected with InvalidArgument
// (the server fails closed on an empty workspace id, per blobservice.go),
// and dropping it silently here would have made every download impossible
// rather than a bypass, but it's still the same class of bug as the upload
// side: a required authorization-scoping parameter that must never be
// silently discarded between a client wrapper and the wire.
func downloadBackendArtifactBlob(ctx context.Context, endpoint, token, workspaceID, hash string) ([]byte, error) {
	pr := prefs.Prefs{ServerURL: endpoint, ServerToken: token}
	raw, err := downloadBlobStream(ctx, pr, workspaceID, hash, true)
	if err != nil {
		return nil, err
	}
	if err := verifyDownloadedBlob(hash, raw); err != nil {
		return nil, err
	}
	// Transparent decryption: if the server stored an encrypted envelope (EC2),
	// decrypt it now. Legacy plaintext blobs (IsEnvelope → false) pass through
	// unchanged, so old blobs uploaded before encryption was enabled still work.
	if cryptobox.IsEnvelope(raw) {
		plain, err := decryptArtifactSync(raw)
		if err != nil {
			return nil, fmt.Errorf("blob download: decrypt artifact: %w", err)
		}
		return plain, nil
	}
	return raw, nil
}

// downloadBlobStream drives one DownloadBlob server stream and concatenates
// its chunks. Retry semantics mirror uploadBlobStream: an Unauthenticated
// failure gets one refresh-then-retry-the-whole-stream attempt.
func downloadBlobStream(ctx context.Context, pr prefs.Prefs, workspaceID, hash string, allowRetry bool) ([]byte, error) {
	out, err := downloadWorkerBlob(ctx, pr.ServerURL, effectiveServerToken(pr), backendrpc.MethodBlobDownloadBlob,
		buildDownloadBlobRequest(workspaceID, strings.TrimSpace(hash)))
	if err != nil {
		if allowRetry && isAuthError(err) && refreshAccessToken(ctx, pr) {
			return downloadBlobStream(ctx, uistate.LoadPrefs().Normalize(), workspaceID, hash, false)
		}
		return nil, err
	}
	return out, nil
}
