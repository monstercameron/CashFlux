# CashFlux Self-Hosting

CashFlux can run as one same-origin service: the full server serves the local-first browser app at
`/`, the operator console at `/console/`, and sync/API traffic at `/grpc` and `/v1`. The server
stores sync snapshots, blobs, encrypted BYO OpenAI keys, and auth state.

## Quickstart

1. Copy the environment templates:

   ```sh
   cp deploy/cashflux-server.env.example deploy/cashflux-server.env
   cp deploy/caddy.env.example deploy/caddy.env
   ```

2. Edit `deploy/caddy.env` (read only by Caddy):
   - `CASHFLUX_DOMAIN`: the hostname pointed at this server.
   - `CASHFLUX_TLS_EMAIL`: email for Caddy ACME notices.

   Edit `deploy/cashflux-server.env` (read only by `cashflux-server`):
   - `CASHFLUX_SERVER_APP_ORIGIN`: the browser app origin, usually `https://<domain>`.
   - `CASHFLUX_SERVER_MASTER_KEY`: 16, 24, or 32 bytes. Keep it secret and stable.

3. Generate a self-host access token:

   ```sh
   docker compose -f docker-compose.selfhost.yml run --rm cashflux-server rotate-token
   ```

   Put the printed `CASHFLUX_SERVER_TOKEN_SHA256` value in `deploy/cashflux-server.env`. Save the printed `CASHFLUX_SERVER_TOKEN` somewhere private; users paste that token into CashFlux Settings for this server.

4. Start the stack:

   ```sh
   docker compose -f docker-compose.selfhost.yml up -d --build
   ```

5. Check the server:

   ```sh
   curl -i https://<domain>/healthz
   curl -i https://<domain>/readyz
   ```

Open `https://<domain>/` for CashFlux. The hosted client probes `/v1/version`, recognizes that its
own origin is the full server, and derives `wss://<domain>/grpc` without a manually entered backend
URL. Set `CASHFLUX_SERVER_APP_DIR` only when the browser bundle lives somewhere other than the
container default `/app/web` (source-tree runs default to `web`; build a v2 production bundle with
`go run ./tools/webrelease -build -wasm ./bin/app.wasm -loader <wasm_exec.js> -id <id> -out <dir>`).

## Connect CashFlux Settings

This manual connection path is for a separately hosted or offline CashFlux client:

1. Open **Settings → Sync** (`/settings?view=cloud`). Set the server URL to `https://<domain>`.
2. Paste the printed `CASHFLUX_SERVER_TOKEN`.
3. Use Test connection before saving.

The client verifies `/v1/version` and connects to `wss://<domain>/grpc`.

The server environment stores only `CASHFLUX_SERVER_TOKEN_SHA256`; never put the plaintext access
token in the environment file. The same-origin hosted client at `https://<domain>/` uses account
login instead and must not receive the static server token.

## Account Approval And Recovery

New-account self-registration is closed by default. A new CashFlux client shows **Request access**;
opening the Sync settings page alone does not submit a request. The account becomes usable only
after this sequence completes:

1. The client selects **Request access** and waits.
2. An owner opens `https://<domain>/console/`, signs in with their CashFlux username and password,
   and approves or rejects the request under **Access requests**.
3. After approval, the client confirms the matching verification code, chooses a username and
   password, and saves the one-time recovery code.
4. Only after the recovery code is acknowledged does CashFlux persist the session and begin sync.

Rejection or expiry creates no usable account or session. Existing users can still log in or use
their saved recovery code, and operators can create, edit, suspend, reinstate, revoke, or delete
accounts in the console.

Keep `CASHFLUX_SERVER_REGISTRATION_OPEN=false` for an approval-gated server. To deliberately allow
anyone who can reach the server to create an account, set
`CASHFLUX_SERVER_REGISTRATION_OPEN=true`; this removes the operator approval gate and should not be
used on a public endpoint unless open signup is intentional.

## Operator Console Login

The console's normal sign-in uses an account whose CashFlux role is `owner`. It creates a
same-origin browser session: the short-lived admin access cookie and rotating refresh cookie are
`HttpOnly`, `SameSite=Strict`, and `Secure` on HTTPS. Console mutations additionally require the
matching CSRF value and same-origin request proof. Signing out revokes the refresh family.

For the first owner only, open **Use a break-glass token**, enter the private
`CASHFLUX_SERVER_TOKEN`, and create or promote an owner account. Sign out, then use that owner's
username and password for routine administration. Keep the static token offline afterward; it is
an emergency/bootstrap credential, not the normal browser login. Existing
`CASHFLUX_SERVER_ADMIN_USER_IDS` entries remain compatible, but role-based `owner` accounts are the
preferred configuration.

If a server has no active `owner` (for example, its only owner account was suspended before an
upgrade, and the server runs with `CASHFLUX_SERVER_ADMIN_USER_IDS` and no static token), recover
access with a temporary break-glass token:

1. Generate a one-time token and its hash:

   ```sh
   docker compose -f docker-compose.selfhost.yml run --rm cashflux-server rotate-token
   ```

2. Add the printed `CASHFLUX_SERVER_TOKEN_SHA256` to `deploy/cashflux-server.env` and restart the
   server (`docker compose -f docker-compose.selfhost.yml up -d`).
3. Open `https://<domain>/console/`, choose **Use a break-glass token**, paste the printed
   `CASHFLUX_SERVER_TOKEN`, and reinstate the suspended owner (or promote an active account to
   `owner`).
4. Sign out of the break-glass session, remove `CASHFLUX_SERVER_TOKEN_SHA256` from
   `deploy/cashflux-server.env` if the server does not keep a static token, and restart the server.

## Hosted Client Login

Open `https://<domain>/` directly. The full server marks the HTML as a hosted CashFlux application;
the client selects its own origin automatically and does not render financial routes until it has
validated a rotating account session.

- Existing users sign in with username/password or use **Forgot password?** with their saved
  recovery code.
- New users select **Request access**. No account or sync session exists until an owner approves
  the request and the user finishes credentials plus recovery-code acknowledgement.
- Sign-out revokes the server refresh family, clears the local session, stops sync, and returns to
  the login gate.

Do not paste `CASHFLUX_SERVER_TOKEN` into the hosted client. Keep it private for first-owner
bootstrap and break-glass console access only. A separately hosted/offline CashFlux build can still
connect through **Settings → Sync** when that deployment model is intentional.

## Deploy Link Disclosure

CashFlux may offer a DigitalOcean referral deploy link from the app or install docs. If you use that link,
DigitalOcean may grant account credit that offsets CashFlux hosting costs. The plain self-host path in this
document always works without a referral link, and self-hosting remains free to run on any host.

## Deployment Surface

The backend ships as one `cashflux-server` binary with a configured data directory. The container image builds
that binary from `cmd/cashflux-server`, stores SQLite/blobs/backups under `CASHFLUX_SERVER_DATA_DIR`, and reads
runtime configuration from environment variables. The self-host Compose stack pairs the server with Caddy for
automatic TLS and mounts a single persistent `cashflux-data` volume for the database, blob store, and generated
backup directories.

## Local HTTP Development

For local development without TLS, run the server directly:

```sh
CASHFLUX_SERVER_ADDR=127.0.0.1:8081 \
CASHFLUX_SERVER_DATA_DIR=.tmp/server-dev \
CASHFLUX_SERVER_MASTER_KEY=0123456789abcdef0123456789abcdef \
CASHFLUX_SERVER_TOKEN=dev-token \
CASHFLUX_SERVER_APP_ORIGIN=http://127.0.0.1:8080 \
go run ./cmd/cashflux-server
```

Use `http://127.0.0.1:8081` and `dev-token` in Settings. The browser still uses the GoGRPCBridge tunnel; local `http://` is converted to `ws://.../grpc` by the client. Servers outside the device must use HTTPS so access tokens and encrypted financial data cannot travel over an unprotected connection. A LAN address also needs HTTPS; terminate TLS at a reverse proxy if necessary.

## OAuth Mode

Token mode is the default single-user self-host path. OAuth is optional and currently requires provider configuration:

```env
CASHFLUX_SERVER_AUTH_MODE=oauth
CASHFLUX_SERVER_OAUTH_GOOGLE_CLIENT_ID=...
CASHFLUX_SERVER_OAUTH_GOOGLE_CLIENT_SECRET=...
CASHFLUX_SERVER_OAUTH_GOOGLE_REDIRECT_URL=https://<domain>/v1/auth/google/callback
```

Google and GitHub provider variables are supported. OAuth callback/session completion is still tracked in `TODOS.md`; token mode is the working self-host path today.

## Backups

The server data volume contains:

- `cashflux-server.db`
- SQLite WAL/SHM files when active.
- Blob files under the configured data directory.

For a consistent manual backup:

1. Run the built-in backup command:

   ```sh
   docker compose -f docker-compose.selfhost.yml run --rm cashflux-server backup /data/backups
   ```

   The command opens the store, checkpoints SQLite WAL, copies `cashflux-server.db` and `blobs/` into a timestamped
   `cashflux-backup-YYYYMMDDTHHMMSSZ` directory, and writes `manifest.json` with file SHA-256 digests plus RPO/RTO notes.

2. Copy the generated backup directory off-box and encrypt it at rest. The repository includes
   `deploy/cashflux-backup.example.service` and `deploy/cashflux-backup.example.timer` as a nightly systemd example:

   ```sh
   sudo cp deploy/cashflux-backup.example.service /etc/systemd/system/cashflux-backup.service
   sudo cp deploy/cashflux-backup.example.timer /etc/systemd/system/cashflux-backup.timer
   sudo systemctl edit cashflux-backup.service
   sudo systemctl enable --now cashflux-backup.timer
   ```

   Set `WorkingDirectory`, `CASHFLUX_BACKUP_DIR`, and `CASHFLUX_OFFBOX_TARGET` for your host. The example uses `rclone`
   for off-box sync; leave `CASHFLUX_OFFBOX_TARGET` blank until the remote is tested.

Restore rehearsal should happen at least quarterly:

1. Stop the stack.
2. Copy `cashflux-server.db` and `blobs/` from a backup directory into an empty `cashflux-data` volume.
3. Start the stack.
4. Verify `https://<domain>/readyz` returns 204 and spot-check sync from a non-primary device.

Operational objective: RPO is the last successful scheduled backup; RTO is the time to restore the backup directory, start the server, and verify `/readyz`.

## Upgrades

```sh
git pull
docker compose -f docker-compose.selfhost.yml up -d --build
```

If you are upgrading an existing server that does not yet have `deploy/caddy.env`, `docker compose`
will not start until that file exists. Run the installer once from your checkout directory — it
creates `deploy/caddy.env` from your existing `CASHFLUX_DOMAIN` and `CASHFLUX_TLS_EMAIL`, leaves
`deploy/cashflux-server.env` untouched, and starts the stack:

```sh
sudo CASHFLUX_INSTALL_DIR="$PWD" sh deploy/install.sh
```

Migrations run on server startup. Back up the data volume before upgrading. The server rejects a database schema newer than it supports.
Before rebuilding, run `docker compose -f docker-compose.selfhost.yml run --rm cashflux-server migrate-check`
to apply migrations to a temporary database copy and confirm the target binary can migrate safely.

For recurring operations, use `docs/OPERATIONS_RUNBOOK.md` for deploy, rollback, restore, key rotation, session revocation, and past-due handling. Use `docs/OBSERVABILITY.md` for metrics/logs and `docs/INCIDENT_RESPONSE.md` during incidents.

For capacity planning, use `docs/SCALE_LIMITS.md`. The self-host backend intentionally starts with SQLite; do not expand hosted multi-tenant usage without measuring the single-writer ceiling and migration triggers.

## TLS And Proxy Notes

Caddy terminates TLS, redirects HTTP to HTTPS automatically, and proxies websocket upgrades to the server. Keep
ports `80` and `443` reachable for automatic certificates. The bundled `deploy/Caddyfile.selfhost` pins modern
TLS 1.2/1.3 protocols and AEAD cipher suites, keeps upstream HTTP connections alive, allows
long-lived `/grpc` websocket streams, and delays stream close during reloads so browser sync/watch streams can
survive normal proxy restarts. If you use another reverse proxy, preserve websocket upgrades, avoid short idle
timeouts on `/grpc`, and forward `Host`, `X-Forwarded-Host`, and `X-Forwarded-Proto`.

When running behind a reverse proxy, set `CASHFLUX_SERVER_TRUSTED_PROXIES` to the proxy's address(es)
(comma-separated CIDRs or bare IPs). IP-based rate limiting trusts `X-Forwarded-For` / `X-Real-IP` **only**
when the direct connection comes from a trusted proxy; otherwise those headers are attacker-controlled and are
ignored in favor of the socket peer address. Without this, a proxied deployment would rate-limit every client
under the proxy's single IP; a directly internet-facing deployment must leave it empty so clients cannot spoof
`X-Forwarded-For` to bypass the limiter. The server speaks plain HTTP and expects the proxy to terminate TLS —
never expose it directly without one.

In Docker, the proxy's requests arrive from the bridge network gateway (for example `172.20.0.1`), not from
`127.0.0.1`, even when nginx proxies to a port published on loopback. Include the Docker range
(`172.16.0.0/12`) in `CASHFLUX_SERVER_TRUSTED_PROXIES`, or the server treats every request as plain HTTP and
refuses session sign-in with "secure same-origin request is required" (403). The value lives in the host env
file, so changing it needs only a container restart, not a new release. `deploy/install.sh` sets the Docker range in a
new env file. In one that was made before, set it yourself.

Do not expose a default token or example master key in production. Generate real token material with `rotate-token`, set the SHA-256 digest in the env file, and store the plaintext token in a password manager.

Set `CASHFLUX_SERVER_MASTER_KEY` from a secret manager, KMS-backed secret, or password manager entry that is
available only to the deploy process. It must be exactly 16, 24, or 32 bytes; prefer 32 bytes. This key
encrypts stored BYO AI keys with AES-GCM and must not be committed to the repository, copied into tickets, or
stored beside backups.

Master-key rotation requires a maintenance window: back up the server, pause AI key writes, set the new
`CASHFLUX_SERVER_MASTER_KEY`, set `CASHFLUX_SERVER_OLD_MASTER_KEY` for one `cashflux-server rotate-ai-master-key`
run so stored BYO AI keys are re-encrypted under the new key, then remove the old-key environment variable
before restart. Use
`docs/OPERATIONS_RUNBOOK.md#rotate-master-key` for the step-by-step procedure.

## Container Runtime Hardening

The Compose stack runs the CashFlux server as the non-root `cashflux` user with a read-only root filesystem, a writable `/data` volume, a small hardened `/tmp` tmpfs, all Linux capabilities dropped, and `no-new-privileges` enabled. Caddy also runs with a read-only root filesystem and drops all capabilities except `NET_BIND_SERVICE` so it can bind ports 80/443.

The self-host Compose file also sets explicit runtime ceilings. The server is capped at 1 CPU, 512 MB memory, 256 PIDs, and 4096 open files; Caddy is capped at 0.5 CPU, 256 MB memory, 128 PIDs, and 2048 open files. Server-side backpressure is controlled by the env template's HTTP max-in-flight/rate-limit knobs and gRPC connection/stream caps, so excess work is rejected instead of growing unbounded queues.

If you add a volume or sidecar, keep writable paths explicit and prefer read-only mounts. Do not add broad capabilities or privileged mode for normal operation.

## Release Artifacts

Use `deploy/release-server.example.sh` as the starting point for backend releases. It builds the server with
deterministic Go flags (`CGO_ENABLED=0`, `-trimpath`, VCS stamping, and an empty Go build id), writes
`SHA256SUMS`, generates a CycloneDX JSON SBOM for `cmd/cashflux-server`, and signs both the binary and SBOM
with `cosign sign-blob`.

Keep the Go toolchain version, `GOOS`, `GOARCH`, source checkout, and dependency cache fixed when comparing
reproducible builds. Publish the checksum, `.cdx.json` SBOM, and `.sig` files beside the binary or container
image digest.

The repository also includes a native systemd/Nginx production layout under
`deploy/production/`. It is the concrete deployment used by
`budget.earlcameron.com`: an unprivileged loopback-only service, same-origin
client/admin/portal WASMs, a readiness watchdog, verified backup/retention/blob
GC timers, TLS proxy configuration, and an atomic build/backup/rollback updater.
See `deploy/production/README.md` for installation and deploy-hook wiring.

## Reliability Knobs

AI proxy calls use `CASHFLUX_SERVER_AI_UPSTREAM_TIMEOUT` and `CASHFLUX_SERVER_AI_UPSTREAM_RETRIES` to keep upstream OpenAI failures bounded. The first is how long the service may be silent, before an answer begins and while it is being written, and is 3 minutes unless you set it. The second is how often a transient `429`/`5xx` response or a transport error is tried again, and is 2. `CASHFLUX_SERVER_AI_ANSWER_TIMEOUT` ends a whole answer, however lively it is, after 15 minutes unless you set it. Redirects are not followed: requests go to `CASHFLUX_SERVER_OPENAI_BASE_URL` and nowhere else.

Blob disk reads and writes use `CASHFLUX_SERVER_BLOB_IO_TIMEOUT` so request cancellation and slow storage do not hang blob endpoints indefinitely. The default is 10 seconds.

Set `CASHFLUX_SERVER_OTLP_ENDPOINT` or standard `OTEL_EXPORTER_OTLP_ENDPOINT` to an OTLP/HTTP collector URL to
export OpenTelemetry traces from the server process. Leave it unset for the default no-op local/self-host setup.

Set `CASHFLUX_SERVER_STORAGE_WARN_BYTES` to emit `X-CashFlux-Storage-Warning` when a new distinct blob crosses
the per-user warning line. Set `CASHFLUX_SERVER_STORAGE_MAX_BYTES` to enforce a per-user fair-use cap for blob
storage. The default `0` is unlimited for self-hosting; when set, blob uploads that would exceed the user's
distinct linked blob bytes return HTTP 507 with `storage quota exceeded`.

Hosted billing deployments set `CASHFLUX_SERVER_BILLING=true`, `CASHFLUX_SERVER_STRIPE_SECRET_KEY`, the
annual/monthly Stripe price ids, Checkout return URLs, portal return URL, and
`CASHFLUX_SERVER_STRIPE_WEBHOOK_SECRET`. The server creates Checkout/customer-portal sessions and verifies
`/v1/billing/stripe/webhook` signatures before updating subscription state. Leave billing disabled for ordinary
self-hosting.

For status-page and incident handling, expose `/status` through the same TLS host and use `docs/INCIDENT_RESPONSE.md` for severity levels, update cadence, recovery, and postmortems.

## Data Retention

CashFlux backend data is stored in the configured data directory on the host that runs the server. No server data leaves that host unless you configure the off-box backup sync described above.

Retention defaults:

- Audit events: 365 days (`CASHFLUX_SERVER_AUDIT_RETENTION_DAYS`).
- Snapshot history: 180 days (`CASHFLUX_SERVER_SNAPSHOT_HISTORY_RETENTION_DAYS`).
- Local backup directories: 30 days (`CASHFLUX_SERVER_BACKUP_RETENTION_DAYS`).

Run retention manually:

```sh
docker compose -f docker-compose.selfhost.yml run --rm cashflux-server retention
```

The repository includes `deploy/cashflux-retention.example.service` and `deploy/cashflux-retention.example.timer` for weekly pruning. Keep off-box backup retention aligned with your legal/privacy requirements and test restore before deleting older backups.

Blob garbage collection removes unreferenced content-addressed blob files and metadata:

```sh
docker compose -f docker-compose.selfhost.yml run --rm cashflux-server gc-blobs
```

The repository includes `deploy/cashflux-blob-gc.example.service` and `deploy/cashflux-blob-gc.example.timer` for weekly blob GC. The job also reclaims content-addressed files older than 24 hours that have no database row, including files left by older failed sweeps. It logs metadata and rowless-file deletion counts separately. Monitor `cashflux_blob_gc_sweeps_total` and `cashflux_blob_gc_deleted_total`. Audit listing is capped at 500 rows per request and snapshot history is capped per write, so list/history growth stays bounded.

## Logging

Set `CASHFLUX_SERVER_LOG_FORMAT=json` for structured production logs, or `text` for local development. `CASHFLUX_SERVER_LOG_LEVEL` accepts `debug`, `info`, `warn`, and `error`. Sensitive attributes such as tokens, keys, secrets, cookies, passwords, and authorization values are redacted before logs are written.

Successful hot-path probes (`/livez`, `/healthz`, `/readyz`, and `/metrics`) are sampled with `CASHFLUX_SERVER_LOG_HOT_PATH_SAMPLE_RATE` to keep production logs useful under frequent health checks. Set it to `1` to log every probe.
