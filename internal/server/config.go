// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/cloudoffer"
	"github.com/monstercameron/CashFlux/internal/currency"
)

const (
	DefaultAddr         = ":8081"
	DefaultDataDir      = "data"
	DefaultAuthMode     = "token"
	APIVersion          = "2"
	MinClientAPIVersion = "1"
)

// Config contains the runtime settings for the optional CashFlux backend.
type Config struct {
	Addr      string
	DataDir   string
	AuthMode  string
	Billing   bool
	AppOrigin string
	MasterKey string
	// RegistrationOpen enables unauthenticated username/password self-signup.
	// It is deliberately false by default: new people request access and wait
	// for an operator, while existing users and operator-created accounts keep
	// using normal password login.
	RegistrationOpen bool
	// SessionKey is the dedicated HMAC secret for signing session (access/refresh)
	// JWTs. Separating it from MasterKey means an AES master-key rotation
	// (rotate-ai-master-key) doesn't invalidate every session, and a leak of one
	// secret doesn't compromise the other. When empty, signing falls back to
	// MasterKey/Token (legacy behaviour) so existing deployments keep working.
	SessionKey string
	// SessionKeyPrevious is an optional prior SessionKey accepted on VERIFY only
	// (never used to sign), so a SessionKey rotation doesn't log every user out —
	// set it to the old key for one refresh window, then remove it.
	SessionKeyPrevious    string
	Token                 string
	TokenSHA256           string
	GeneratedToken        bool
	StripeAPIBaseURL      string
	StripeSecretKey       string
	StripeWebhookSecret   string
	StripePriceAnnual     string
	StripePriceMonthly    string
	StripeSuccessURL      string
	StripeCancelURL       string
	StripePortalReturnURL string
	PayPalClientID        string
	PayPalClientSecret    string
	PayPalAPIBaseURL      string
	PayPalWebhookID       string
	PayPalPlanAnnual      string
	PayPalPlanMonthly     string
	PayPalReturnURL       string
	PayPalCancelURL       string
	// CloudOffer is the single source of truth for Cloud prices, currency, and
	// trial length advertised by /v1/version and /v1/me, verified against
	// payment providers, sent on checkout, and used by subscription income
	// metrics. Zero falls back to cloudoffer.Current().
	CloudOffer cloudoffer.Offer
	// BillingOfferErrors maps payment provider names ("stripe", "paypal") to any
	// mismatch found when startup verification compares the provider's price or
	// plan objects against EffectiveCloudOffer(). Providers listed here are
	// refused at checkout and omitted from ConfiguredPaymentProviders.
	BillingOfferErrors map[string]string
	// BillingOfferGate tracks live offer verification state per provider,
	// distinguishing transient lookup failures ("could not be checked", retried
	// with growing pauses at checkout) from true offer mismatches ("does not match").
	BillingOfferGate *BillingOfferGate
	// AppDir contains the primary CashFlux browser application. When non-empty,
	// the full server serves it at / while retaining every API, gRPC, console,
	// portal, health, and legal route on the same origin. An empty value keeps
	// the legacy backend-only root behavior for embedded/test configurations.
	AppDir                string
	ConsoleDir            string
	PortalDir             string
	OAuthProviders        map[string]OAuthProviderConfig
	OpenAIBaseURL         string
	AIProxyDisabled       bool
	AIAllowedModels       []string
	AIUpstreamTimeout     time.Duration
	AIAnswerTimeout       time.Duration
	AIUpstreamRetries     int
	AIRequestMaxBytes     int64
	AIRequestsPerDay      int64
	AITokensPerDay        int64
	AIAlertRequestsPerDay int64
	AIAlertTokensPerDay   int64
	AIBlockedUserIDs      []string
	AdminUserIDs          []string
	BlobMaxBytes          int64
	BlobIOTimeout         time.Duration
	StorageMaxBytes       int64
	StorageWarnBytes      int64
	// StoragePlanBytesOverride is an optional per-plan-tier override of
	// StorageMaxBytes (TODOS.md C431/C439 — AccountService.GetEntitlement and the
	// admin usage view need a bytes_limit that can vary by plan). Storage limits
	// are otherwise a single global constant (StorageMaxBytes); this is
	// deliberately a small additive map rather than a schema change — see
	// StorageLimitForPlan.
	StoragePlanBytesOverride          map[string]int64
	GRPCReadLimitBytes                int64
	GRPCKeepaliveInterval             time.Duration
	GRPCIdleTimeout                   time.Duration
	GRPCMaxActiveConnections          int
	GRPCMaxConnectionsPerClient       int
	GRPCMaxUpgradesPerClientPerMinute int
	GRPCMaxStreamsPerUser             int
	HTTPReadTimeout                   time.Duration
	HTTPWriteTimeout                  time.Duration
	HTTPMaxInFlight                   int
	HTTPRateLimitPerMinute            int
	HTTPUserRateLimitPerMinute        int
	AuthRateLimitPerMinute            int
	BlobSyncChangeMaxBytes            int64
	BlobSyncSnapshotMaxBytes          int64
	BlobSyncPairingMaxBytes           int64
	BlobSyncRetentionDays             int
	BlobSyncRatePerSecond             int
	BlobSyncRateBurst                 int
	MinClientAPIVersion               string
	// TrustedProxies is the set of networks whose requests may carry a trustworthy
	// X-Forwarded-For / X-Real-IP header. IP-based rate limiting honors those
	// forwarding headers ONLY when the direct peer (RemoteAddr) falls inside one of
	// these networks; for any other peer the headers are attacker-controlled and are
	// ignored, so a client cannot spoof X-Forwarded-For to bypass the limiter or
	// exhaust its bucket map. Empty means "trust no forwarding headers" (use the
	// socket peer address directly) — the safe default when no reverse proxy is set.
	TrustedProxies               []*net.IPNet
	AuditRetentionDays           int
	SnapshotHistoryRetentionDays int
	BackupRetentionDays          int
	OTLPEndpoint                 string
	LogFormat                    string
	LogLevel                     string
	LogHotPathSampleRate         int
	// DevMode enables developer-only features such as the /console/devcreds
	// endpoint. Must never be set to true in production deployments.
	DevMode bool
	Logger  *slog.Logger
	Metrics *Metrics
}

type OAuthProviderConfig struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
	AuthURL      string
	TokenURL     string
	UserURL      string
}

// FromEnv builds server config from CASHFLUX_SERVER_* environment variables.
func FromEnv() (Config, error) {
	cfg := Config{
		Addr:             envOr("CASHFLUX_SERVER_ADDR", DefaultAddr),
		DataDir:          envOr("CASHFLUX_SERVER_DATA_DIR", DefaultDataDir),
		AuthMode:         envOr("CASHFLUX_SERVER_AUTH_MODE", DefaultAuthMode),
		Billing:          envBool("CASHFLUX_SERVER_BILLING", false),
		RegistrationOpen: envBool("CASHFLUX_SERVER_REGISTRATION_OPEN", false),
	}
	cfg.AppOrigin = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_APP_ORIGIN"))
	cfg.MasterKey = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_MASTER_KEY"))
	cfg.SessionKey = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_SESSION_KEY"))
	cfg.SessionKeyPrevious = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_SESSION_KEY_PREVIOUS"))
	cfg.Token = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_TOKEN"))
	cfg.TokenSHA256 = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_TOKEN_SHA256"))
	cfg.StripeAPIBaseURL = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_STRIPE_API_BASE_URL"))
	cfg.StripeSecretKey = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_STRIPE_SECRET_KEY"))
	cfg.StripeWebhookSecret = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_STRIPE_WEBHOOK_SECRET"))
	cfg.StripePriceAnnual = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_STRIPE_PRICE_ANNUAL"))
	cfg.StripePriceMonthly = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_STRIPE_PRICE_MONTHLY"))
	cfg.StripeSuccessURL = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_STRIPE_SUCCESS_URL"))
	cfg.StripeCancelURL = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_STRIPE_CANCEL_URL"))
	cfg.StripePortalReturnURL = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_STRIPE_PORTAL_RETURN_URL"))
	cfg.PayPalClientID = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_PAYPAL_CLIENT_ID"))
	cfg.PayPalClientSecret = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_PAYPAL_CLIENT_SECRET"))
	cfg.PayPalAPIBaseURL = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_PAYPAL_API_BASE_URL"))
	cfg.PayPalWebhookID = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_PAYPAL_WEBHOOK_ID"))
	cfg.PayPalPlanAnnual = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_PAYPAL_PLAN_ANNUAL"))
	cfg.PayPalPlanMonthly = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_PAYPAL_PLAN_MONTHLY"))
	cfg.PayPalReturnURL = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_PAYPAL_RETURN_URL"))
	cfg.PayPalCancelURL = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_PAYPAL_CANCEL_URL"))
	cloudOffer, err := cloudOfferFromEnv()
	if err != nil {
		return Config{}, err
	}
	cfg.CloudOffer = cloudOffer
	cfg.DevMode = envBool("CASHFLUX_SERVER_DEV_MODE", false)
	cfg.AppDir = envOr("CASHFLUX_SERVER_APP_DIR", "web")
	cfg.ConsoleDir = envOr("CASHFLUX_SERVER_CONSOLE_DIR", "web/admin")
	cfg.PortalDir = envOr("CASHFLUX_SERVER_PORTAL_DIR", "web/portal")
	cfg.OAuthProviders = oauthProvidersFromEnv()
	cfg.OpenAIBaseURL = strings.TrimSpace(os.Getenv("CASHFLUX_SERVER_OPENAI_BASE_URL"))
	cfg.AIProxyDisabled = !envBool("CASHFLUX_SERVER_AI_PROXY_ENABLED", true)
	cfg.AIAllowedModels = envCSV("CASHFLUX_SERVER_AI_MODELS")
	cfg.AIUpstreamTimeout = envDuration("CASHFLUX_SERVER_AI_UPSTREAM_TIMEOUT", defaultAIUpstreamTimeout)
	cfg.AIAnswerTimeout = envDuration("CASHFLUX_SERVER_AI_ANSWER_TIMEOUT", defaultAIAnswerTimeout)
	cfg.AIUpstreamRetries = int(envInt64("CASHFLUX_SERVER_AI_UPSTREAM_RETRIES", 2))
	cfg.AIRequestMaxBytes = envInt64("CASHFLUX_SERVER_AI_REQUEST_MAX_BYTES", 4<<20)
	cfg.AIRequestsPerDay = envInt64("CASHFLUX_SERVER_AI_REQUESTS_PER_DAY", 0)
	cfg.AITokensPerDay = envInt64("CASHFLUX_SERVER_AI_TOKENS_PER_DAY", 0)
	cfg.AIAlertRequestsPerDay = envInt64("CASHFLUX_SERVER_AI_ALERT_REQUESTS_PER_DAY", 0)
	cfg.AIAlertTokensPerDay = envInt64("CASHFLUX_SERVER_AI_ALERT_TOKENS_PER_DAY", 0)
	cfg.AIBlockedUserIDs = envCSV("CASHFLUX_SERVER_AI_BLOCKED_USER_IDS")
	cfg.AdminUserIDs = envCSV("CASHFLUX_SERVER_ADMIN_USER_IDS")
	cfg.BlobMaxBytes = envInt64("CASHFLUX_SERVER_BLOB_MAX_BYTES", 32<<20)
	cfg.BlobIOTimeout = envDuration("CASHFLUX_SERVER_BLOB_IO_TIMEOUT", 10*time.Second)
	cfg.StorageMaxBytes = envInt64("CASHFLUX_SERVER_STORAGE_MAX_BYTES", 0)
	cfg.StorageWarnBytes = envInt64("CASHFLUX_SERVER_STORAGE_WARN_BYTES", 0)
	cfg.StoragePlanBytesOverride = envPlanBytesMap("CASHFLUX_SERVER_STORAGE_PLAN_BYTES")
	cfg.GRPCReadLimitBytes = envInt64("CASHFLUX_SERVER_GRPC_READ_LIMIT_BYTES", 48<<20)
	cfg.GRPCKeepaliveInterval = envDuration("CASHFLUX_SERVER_GRPC_KEEPALIVE_INTERVAL", 30*time.Second)
	cfg.GRPCIdleTimeout = envDuration("CASHFLUX_SERVER_GRPC_IDLE_TIMEOUT", 90*time.Second)
	cfg.GRPCMaxActiveConnections = int(envInt64("CASHFLUX_SERVER_GRPC_MAX_ACTIVE_CONNECTIONS", 128))
	cfg.GRPCMaxConnectionsPerClient = int(envInt64("CASHFLUX_SERVER_GRPC_MAX_CONNECTIONS_PER_CLIENT", 8))
	cfg.GRPCMaxUpgradesPerClientPerMinute = int(envInt64("CASHFLUX_SERVER_GRPC_MAX_UPGRADES_PER_CLIENT_PER_MINUTE", 60))
	cfg.GRPCMaxStreamsPerUser = int(envInt64("CASHFLUX_SERVER_GRPC_MAX_STREAMS_PER_USER", 8))
	cfg.HTTPReadTimeout = envDuration("CASHFLUX_SERVER_HTTP_READ_TIMEOUT", 15*time.Second)
	cfg.HTTPWriteTimeout = envDuration("CASHFLUX_SERVER_HTTP_WRITE_TIMEOUT", 60*time.Second)
	cfg.HTTPMaxInFlight = int(envInt64("CASHFLUX_SERVER_HTTP_MAX_IN_FLIGHT", 256))
	cfg.HTTPRateLimitPerMinute = int(envInt64("CASHFLUX_SERVER_HTTP_RATE_LIMIT_PER_MINUTE", 0))
	cfg.HTTPUserRateLimitPerMinute = int(envInt64("CASHFLUX_SERVER_HTTP_USER_RATE_LIMIT_PER_MINUTE", 0))
	cfg.AuthRateLimitPerMinute = int(envInt64("CASHFLUX_SERVER_AUTH_RATE_LIMIT_PER_MINUTE", 20))
	cfg.BlobSyncChangeMaxBytes = envInt64("CASHFLUX_SERVER_V2_CHANGE_MAX_BYTES", 1<<20)
	cfg.BlobSyncSnapshotMaxBytes = envInt64("CASHFLUX_SERVER_V2_SNAPSHOT_MAX_BYTES", 32<<20)
	cfg.BlobSyncPairingMaxBytes = envInt64("CASHFLUX_SERVER_V2_PAIRING_MAX_BYTES", defaultBlobSyncPairingMaxBytes)
	cfg.BlobSyncRetentionDays = int(envInt64("CASHFLUX_SERVER_V2_RETENTION_DAYS", 30))
	cfg.BlobSyncRatePerSecond = int(envInt64("CASHFLUX_SERVER_V2_RATE_PER_SECOND", 20))
	cfg.BlobSyncRateBurst = int(envInt64("CASHFLUX_SERVER_V2_RATE_BURST", 60))
	cfg.MinClientAPIVersion = envOr("CASHFLUX_SERVER_MIN_CLIENT_API_VERSION", "1")
	trustedProxies, err := parseTrustedProxies(os.Getenv("CASHFLUX_SERVER_TRUSTED_PROXIES"))
	if err != nil {
		return Config{}, err
	}
	cfg.TrustedProxies = trustedProxies
	cfg.AuditRetentionDays = int(envInt64("CASHFLUX_SERVER_AUDIT_RETENTION_DAYS", 365))
	cfg.SnapshotHistoryRetentionDays = int(envInt64("CASHFLUX_SERVER_SNAPSHOT_HISTORY_RETENTION_DAYS", 180))
	cfg.BackupRetentionDays = int(envInt64("CASHFLUX_SERVER_BACKUP_RETENTION_DAYS", 30))
	cfg.OTLPEndpoint = strings.TrimSpace(envOr("CASHFLUX_SERVER_OTLP_ENDPOINT", os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")))
	cfg.LogFormat = strings.ToLower(envOr("CASHFLUX_SERVER_LOG_FORMAT", "text"))
	cfg.LogLevel = strings.ToLower(envOr("CASHFLUX_SERVER_LOG_LEVEL", "info"))
	cfg.LogHotPathSampleRate = int(envInt64("CASHFLUX_SERVER_LOG_HOT_PATH_SAMPLE_RATE", 100))
	if cfg.AuthMode == "token" && cfg.Token == "" && cfg.TokenSHA256 == "" {
		token, err := randomURLToken(32)
		if err != nil {
			return Config{}, fmt.Errorf("server: generate token: %w", err)
		}
		cfg.Token = token
		cfg.GeneratedToken = true
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate rejects unsupported server modes before the HTTP server starts.
func (c Config) Validate() error {
	if strings.TrimSpace(c.Addr) == "" {
		return fmt.Errorf("server: addr is required")
	}
	if strings.TrimSpace(c.DataDir) == "" {
		return fmt.Errorf("server: data dir is required")
	}
	if !validAppOrigin(c.AppOrigin) {
		return fmt.Errorf("server: app origin must be an https origin, or http loopback for local development")
	}
	if err := rejectPlaceholderSecrets(c); err != nil {
		return err
	}
	if c.MasterKey != "" && !validAESKeyLength(len(c.MasterKey)) {
		return fmt.Errorf("server: master key must be 16, 24, or 32 bytes")
	}
	if c.CloudOffer != (cloudoffer.Offer{}) && !c.CloudOffer.Valid() {
		return fmt.Errorf("server: cloud offer requires positive annual and monthly prices in one valid currency and non-negative trial days")
	}
	if strings.TrimSpace(c.PayPalAPIBaseURL) != "" {
		if _, err := paypalAPIURL(c, "/v1/oauth2/token"); err != nil {
			return fmt.Errorf("server: %w", err)
		}
	}
	if strings.TrimSpace(c.StripeAPIBaseURL) != "" {
		if _, err := stripeAPIURL(c, "/subscriptions", nil); err != nil {
			return fmt.Errorf("server: %w", err)
		}
	}
	if c.AIRequestMaxBytes < 0 || c.AIRequestsPerDay < 0 || c.AITokensPerDay < 0 ||
		c.AIAlertRequestsPerDay < 0 || c.AIAlertTokensPerDay < 0 || c.AIUpstreamRetries < 0 {
		return fmt.Errorf("server: ai limits must be non-negative")
	}
	if c.AIUpstreamTimeout < 0 {
		return fmt.Errorf("server: ai upstream timeout must be non-negative")
	}
	if c.AIAnswerTimeout < 0 {
		return fmt.Errorf("server: ai answer timeout must be non-negative")
	}
	if c.BlobMaxBytes < 0 || c.BlobIOTimeout < 0 || c.StorageMaxBytes < 0 || c.StorageWarnBytes < 0 {
		return fmt.Errorf("server: blob limits must be non-negative")
	}
	if c.TokenSHA256 != "" {
		decoded, err := hex.DecodeString(c.TokenSHA256)
		if err != nil || len(decoded) != sha256.Size {
			return fmt.Errorf("server: token sha256 must be a hex-encoded sha256 digest")
		}
	}
	if c.GRPCReadLimitBytes < 0 || c.GRPCKeepaliveInterval < 0 || c.GRPCIdleTimeout < 0 ||
		c.GRPCMaxActiveConnections < 0 || c.GRPCMaxConnectionsPerClient < 0 || c.GRPCMaxUpgradesPerClientPerMinute < 0 {
		return fmt.Errorf("server: grpc bridge limits must be non-negative")
	}
	if c.GRPCMaxStreamsPerUser < 0 {
		return fmt.Errorf("server: grpc stream limits must be non-negative")
	}
	if c.HTTPReadTimeout < 0 || c.HTTPWriteTimeout < 0 || c.HTTPMaxInFlight < 0 ||
		c.HTTPRateLimitPerMinute < 0 || c.HTTPUserRateLimitPerMinute < 0 || c.AuthRateLimitPerMinute < 0 {
		return fmt.Errorf("server: http limits must be non-negative")
	}
	if c.AuditRetentionDays < 0 || c.SnapshotHistoryRetentionDays < 0 || c.BackupRetentionDays < 0 {
		return fmt.Errorf("server: retention days must be non-negative")
	}
	if c.LogHotPathSampleRate < 0 {
		return fmt.Errorf("server: log hot path sample rate must be non-negative")
	}
	if c.BlobSyncChangeMaxBytes < 0 || c.BlobSyncSnapshotMaxBytes < 0 || c.BlobSyncPairingMaxBytes < 0 || c.BlobSyncRetentionDays < 0 || c.BlobSyncRatePerSecond < 0 || c.BlobSyncRateBurst < 0 {
		return fmt.Errorf("server: blob sync limits must be non-negative")
	}
	if c.GRPCIdleTimeout > 0 && c.GRPCKeepaliveInterval <= 0 {
		return fmt.Errorf("server: grpc keepalive interval is required when idle timeout is set")
	}
	if c.GRPCIdleTimeout > 0 && c.GRPCKeepaliveInterval >= c.GRPCIdleTimeout {
		return fmt.Errorf("server: grpc keepalive interval must be less than idle timeout")
	}
	if c.LogFormat != "" && c.LogFormat != "text" && c.LogFormat != "json" {
		return fmt.Errorf("server: log format must be text or json")
	}
	switch c.LogLevel {
	case "", "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("server: log level must be debug, info, warn, or error")
	}
	for name, provider := range c.OAuthProviders {
		if strings.TrimSpace(name) == "" {
			return fmt.Errorf("server: oauth provider name is required")
		}
		if strings.TrimSpace(provider.ClientID) == "" || strings.TrimSpace(provider.ClientSecret) == "" || strings.TrimSpace(provider.RedirectURL) == "" {
			return fmt.Errorf("server: oauth provider %q requires client id, client secret, and redirect url", name)
		}
		if !validOAuthRedirectURL(name, provider.RedirectURL) {
			return fmt.Errorf("server: oauth provider %q redirect url must use /v1/auth/%s/callback", name, name)
		}
	}
	switch c.AuthMode {
	case "token", "oauth":
		if c.AuthMode == "oauth" && len(c.OAuthProviders) == 0 {
			return fmt.Errorf("server: oauth auth mode requires at least one provider")
		}
		return nil
	default:
		return fmt.Errorf("server: unsupported auth mode %q", c.AuthMode)
	}
}

func (c Config) OAuthProviderNames() []string {
	names := make([]string, 0, len(c.OAuthProviders))
	for name := range c.OAuthProviders {
		name = strings.TrimSpace(name)
		if name != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// IsAdmin reports whether userID is an operator-designated admin. An empty
// AdminUserIDs list means nobody is an admin (deny by default). The check
// iterates the list rather than building a map so the allocation cost is
// incurred only on admin requests, keeping the hot path allocation-free.
func (c Config) IsAdmin(userID string) bool {
	userID = strings.TrimSpace(userID)
	if userID == "" || len(c.AdminUserIDs) == 0 {
		return false
	}
	for _, id := range c.AdminUserIDs {
		if id == userID {
			return true
		}
	}
	return false
}

// EffectiveCloudOffer returns c.CloudOffer normalized, or cloudoffer.Current()
// when c.CloudOffer is the zero value.
func (c Config) EffectiveCloudOffer() cloudoffer.Offer {
	if c.CloudOffer == (cloudoffer.Offer{}) {
		return cloudoffer.Current()
	}
	return c.CloudOffer.Normalize()
}

// AdvertisedCloudOffer returns the server's Cloud offer for /v1/version and
// /v1/me when billing is enabled and at least one payment provider is ready to
// sell, or nil otherwise.
func (c Config) AdvertisedCloudOffer() *cloudoffer.Wire {
	if len(c.ConfiguredPaymentProviders()) == 0 {
		return nil
	}
	w := c.EffectiveCloudOffer().ToWire()
	return &w
}

func cloudOfferFromEnv() (cloudoffer.Offer, error) {
	offer := cloudoffer.Current()
	if raw, ok := os.LookupEnv("CASHFLUX_SERVER_CLOUD_OFFER_CURRENCY"); ok && strings.TrimSpace(raw) != "" {
		code := strings.ToUpper(strings.TrimSpace(raw))
		if !currency.Valid(code) {
			return cloudoffer.Offer{}, fmt.Errorf("server: CASHFLUX_SERVER_CLOUD_OFFER_CURRENCY %q is not a recognized currency", raw)
		}
		offer.Year.Currency = code
		offer.Month.Currency = code
	}
	if raw, ok := os.LookupEnv("CASHFLUX_SERVER_CLOUD_OFFER_ANNUAL_AMOUNT"); ok && strings.TrimSpace(raw) != "" {
		n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || n <= 0 {
			return cloudoffer.Offer{}, fmt.Errorf("server: CASHFLUX_SERVER_CLOUD_OFFER_ANNUAL_AMOUNT must be a positive integer in minor units")
		}
		offer.Year.Amount = n
	}
	if raw, ok := os.LookupEnv("CASHFLUX_SERVER_CLOUD_OFFER_MONTHLY_AMOUNT"); ok && strings.TrimSpace(raw) != "" {
		n, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || n <= 0 {
			return cloudoffer.Offer{}, fmt.Errorf("server: CASHFLUX_SERVER_CLOUD_OFFER_MONTHLY_AMOUNT must be a positive integer in minor units")
		}
		offer.Month.Amount = n
	}
	if raw, ok := os.LookupEnv("CASHFLUX_SERVER_CLOUD_OFFER_TRIAL_DAYS"); ok && strings.TrimSpace(raw) != "" {
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil || n < 0 {
			return cloudoffer.Offer{}, fmt.Errorf("server: CASHFLUX_SERVER_CLOUD_OFFER_TRIAL_DAYS must be a non-negative integer")
		}
		offer.TrialDays = n
	}
	return offer.Normalize(), nil
}

// StorageLimitForPlan returns the storage quota (bytes) that applies to a
// subscription plan, preferring a per-plan override (StoragePlanBytesOverride)
// over the global StorageMaxBytes. Zero means "no limit" (matching
// StorageMaxBytes's existing convention in withinStorageQuota).
func (c Config) StorageLimitForPlan(plan string) int64 {
	if limit, ok := c.StoragePlanBytesOverride[strings.TrimSpace(plan)]; ok {
		return limit
	}
	return c.StorageMaxBytes
}

func validAESKeyLength(n int) bool { return n == 16 || n == 24 || n == 32 }

// placeholderSecretPrefix marks the sample values in deploy/cashflux-server.env.example.
// Those samples are public, so a deployment that keeps one is signing or encrypting
// with a secret every reader of the repository knows.
const placeholderSecretPrefix = "replace-with-"

// rejectPlaceholderSecrets refuses to start with any secret still set to its
// published sample value. A sample CASHFLUX_SERVER_SESSION_KEY in particular lets
// anyone mint a valid session for any user, because session tokens are verified
// by HMAC alone.
func rejectPlaceholderSecrets(c Config) error {
	secrets := []struct{ env, value string }{
		{"CASHFLUX_SERVER_SESSION_KEY", c.SessionKey},
		{"CASHFLUX_SERVER_SESSION_KEY_PREVIOUS", c.SessionKeyPrevious},
		{"CASHFLUX_SERVER_MASTER_KEY", c.MasterKey},
		{"CASHFLUX_SERVER_TOKEN", c.Token},
	}
	for _, s := range secrets {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(s.value)), placeholderSecretPrefix) {
			return fmt.Errorf("server: %s is still the sample value from the example env file; set it to a long random secret", s.env)
		}
	}
	return nil
}

func validOAuthRedirectURL(provider, redirect string) bool {
	u, err := url.Parse(strings.TrimSpace(redirect))
	if err != nil || u.Scheme == "" || u.Host == "" || u.Fragment != "" {
		return false
	}
	if !secureBrowserURL(u) {
		return false
	}
	return u.Path == "/v1/auth/"+strings.TrimSpace(provider)+"/callback"
}

func validAppOrigin(origin string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme == "" || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return secureBrowserURL(u)
}

func secureBrowserURL(u *url.URL) bool {
	switch u.Scheme {
	case "https":
		return true
	case "http":
		return isLoopbackHost(u.Hostname())
	default:
		return false
	}
}

func isLoopbackHost(host string) bool {
	host = strings.TrimSpace(strings.ToLower(host))
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return fallback
	}
	return b
}

func envInt64(key string, fallback int64) int64 {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		return fallback
	}
	return n
}

// envPlanBytesMap parses a "plan=bytes,plan=bytes" env var into a per-plan
// storage override map. Malformed entries are skipped rather than failing
// startup, so a typo degrades to the global StorageMaxBytes instead of
// refusing to boot.
func envPlanBytesMap(key string) map[string]int64 {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	out := make(map[string]int64)
	for _, entry := range strings.Split(raw, ",") {
		plan, value, ok := strings.Cut(strings.TrimSpace(entry), "=")
		plan = strings.TrimSpace(plan)
		if !ok || plan == "" {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil || n < 0 {
			continue
		}
		out[plan] = n
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func envCSV(key string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// parseTrustedProxies parses a comma-separated list of trusted-proxy networks from
// an env value. Each entry is a CIDR ("10.0.0.0/8", "::1/128") or a bare IP
// ("203.0.113.9", which is treated as a /32 or /128). An unparsable entry is a
// hard config error rather than a silent skip — a typo here must not quietly widen
// or narrow who the server trusts to set forwarding headers.
func parseTrustedProxies(raw string) ([]*net.IPNet, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var nets []*net.IPNet
	for _, part := range strings.Split(raw, ",") {
		entry := strings.TrimSpace(part)
		if entry == "" {
			continue
		}
		if _, network, err := net.ParseCIDR(entry); err == nil {
			nets = append(nets, network)
			continue
		}
		ip := net.ParseIP(entry)
		if ip == nil {
			return nil, fmt.Errorf("server: trusted proxy %q is not a valid IP or CIDR", entry)
		}
		bits := 32
		if ip.To4() == nil {
			bits = 128
		}
		nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
	}
	return nets, nil
}

func oauthProvidersFromEnv() map[string]OAuthProviderConfig {
	providers := map[string]OAuthProviderConfig{}
	for _, name := range []string{"google", "github"} {
		prefix := "CASHFLUX_SERVER_OAUTH_" + strings.ToUpper(name) + "_"
		cfg := OAuthProviderConfig{
			ClientID:     strings.TrimSpace(os.Getenv(prefix + "CLIENT_ID")),
			ClientSecret: strings.TrimSpace(os.Getenv(prefix + "CLIENT_SECRET")),
			RedirectURL:  strings.TrimSpace(os.Getenv(prefix + "REDIRECT_URL")),
		}
		if cfg.ClientID != "" || cfg.ClientSecret != "" || cfg.RedirectURL != "" {
			providers[name] = cfg
		}
	}
	return providers
}

func envDuration(key string, fallback time.Duration) time.Duration {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return fallback
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return fallback
	}
	return d
}
