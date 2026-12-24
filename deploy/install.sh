#!/usr/bin/env sh
# CashFlux self-host installer — one command, any fresh Debian/Ubuntu VPS.
#
#   curl -fsSL https://raw.githubusercontent.com/monstercameron/CashFlux/main/deploy/install.sh | sh
#
# Installs Docker (if missing), fetches the repo, generates server token material +
# a master key, writes deploy/cashflux-server.env, and brings up the self-host
# compose stack (cashflux-server + Caddy TLS). Host-agnostic: no DigitalOcean or
# any vendor dependency — this is the unconditional, referral-free deploy path.
set -eu

REPO_URL="${CASHFLUX_REPO_URL:-https://github.com/monstercameron/CashFlux.git}"
INSTALL_DIR="${CASHFLUX_INSTALL_DIR:-/opt/cashflux}"
COMPOSE_FILE="docker-compose.selfhost.yml"

log() { printf '\033[1;32m[cashflux]\033[0m %s\n' "$1"; }

need_root() {
  if [ "$(id -u)" -ne 0 ]; then
    echo "Please run as root (or via sudo): the installer manages Docker + /opt." >&2
    exit 1
  fi
}

install_docker() {
  if command -v docker >/dev/null 2>&1; then
    log "Docker already present."
    return
  fi
  log "Installing Docker via get.docker.com ..."
  curl -fsSL https://get.docker.com | sh
}

fetch_repo() {
  if [ -d "$INSTALL_DIR/.git" ]; then
    log "Updating existing checkout in $INSTALL_DIR ..."
    git -C "$INSTALL_DIR" pull --ff-only
  else
    log "Cloning CashFlux into $INSTALL_DIR ..."
    git clone --depth 1 "$REPO_URL" "$INSTALL_DIR"
  fi
}

gen_secret() { head -c 32 /dev/urandom | base64 | tr -d '\n'; }
# The master key is an AES key: the server accepts exactly 16, 24 or 32 bytes.
# 24 random bytes encode to exactly 32 base64 characters.
gen_master_key() { head -c 24 /dev/urandom | base64 | tr -d '\n'; }

write_env() {
  ENV_FILE="$INSTALL_DIR/deploy/cashflux-server.env"
  if [ -f "$ENV_FILE" ]; then
    log "Env file already exists — leaving it untouched."
    if [ -n "$(find "$ENV_FILE" -perm /077)" ]; then
      log "It holds the keys of the server, and other accounts of this machine can read it."
      log "To keep it to root, run: chmod 600 $ENV_FILE"
    fi
    if grep -q '^CASHFLUX_SERVER_TRUSTED_PROXIES=[[:space:]]*$' "$ENV_FILE"; then
      log "CASHFLUX_SERVER_TRUSTED_PROXIES is empty: set it to the value in deploy/cashflux-server.env.example so that the server knows the bundled Caddy proxy."
    fi
    return
  fi
  log "Generating server token, master key and session key ..."
  # It holds the keys of the server, so only root may read it, from the first moment on.
  (umask 077 && cp "$INSTALL_DIR/deploy/cashflux-server.env.example" "$ENV_FILE")
  chmod 600 "$ENV_FILE"
  MASTER_KEY="$(gen_master_key)"
  SESSION_KEY="$(gen_secret)"
  # rotate-token derives + prints the token and its sha256; capture the sha for the env.
  TOKEN_OUT="$(cd "$INSTALL_DIR" && docker compose -f "$COMPOSE_FILE" run --rm \
    -e CASHFLUX_SERVER_MASTER_KEY="$MASTER_KEY" cashflux-server rotate-token 2>/dev/null || true)"
  SHA="$(printf '%s' "$TOKEN_OUT" | grep -iEo '[a-f0-9]{64}' | head -n1 || true)"
  sed -i "s|^CASHFLUX_SERVER_MASTER_KEY=.*|CASHFLUX_SERVER_MASTER_KEY=$MASTER_KEY|" "$ENV_FILE"
  sed -i "s|^CASHFLUX_SERVER_SESSION_KEY=.*|CASHFLUX_SERVER_SESSION_KEY=$SESSION_KEY|" "$ENV_FILE"
  # Caddy asks the server from the Docker network, and nothing else can reach it there.
  sed -i "s|^CASHFLUX_SERVER_TRUSTED_PROXIES=.*|CASHFLUX_SERVER_TRUSTED_PROXIES=172.16.0.0/12|" "$ENV_FILE"
  [ -n "$SHA" ] && sed -i "s|^CASHFLUX_SERVER_TOKEN_SHA256=.*|CASHFLUX_SERVER_TOKEN_SHA256=$SHA|" "$ENV_FILE"
  log "Wrote $ENV_FILE."
  if [ -n "$TOKEN_OUT" ]; then
    TOKEN_FILE="$INSTALL_DIR/deploy/cashflux-initial-token.txt"
    (umask 077 && printf '%s\n' "$TOKEN_OUT" > "$TOKEN_FILE")
    chmod 600 "$TOKEN_FILE"
    log "Saved the one-time access token to $TOKEN_FILE (readable by root only). Save it somewhere private and delete that file."
  fi
}

write_caddy_env() {
  CADDY_ENV_FILE="$INSTALL_DIR/deploy/caddy.env"
  if [ -f "$CADDY_ENV_FILE" ]; then
    log "Caddy env file already exists — leaving it untouched."
    return
  fi
  ENV_FILE="$INSTALL_DIR/deploy/cashflux-server.env"
  DOMAIN="CASHFLUX_DOMAIN=cashflux.example.com"
  TLS_EMAIL="CASHFLUX_TLS_EMAIL=admin@example.com"
  if [ -f "$ENV_FILE" ]; then
    EXISTING_DOMAIN="$(grep -E '^CASHFLUX_DOMAIN=' "$ENV_FILE" | head -n1 || true)"
    EXISTING_TLS_EMAIL="$(grep -E '^CASHFLUX_TLS_EMAIL=' "$ENV_FILE" | head -n1 || true)"
    [ -n "$EXISTING_DOMAIN" ] && DOMAIN="$EXISTING_DOMAIN"
    [ -n "$EXISTING_TLS_EMAIL" ] && TLS_EMAIL="$EXISTING_TLS_EMAIL"
  fi
  printf '%s\n%s\n' "$DOMAIN" "$TLS_EMAIL" > "$CADDY_ENV_FILE"
  log "Wrote $CADDY_ENV_FILE — edit CASHFLUX_DOMAIN / CASHFLUX_TLS_EMAIL there before going live."
}

up() {
  log "Starting the self-host stack ..."
  (cd "$INSTALL_DIR" && docker compose -f "$COMPOSE_FILE" up -d)
  log "Done. Set your DNS A record to this host, then browse to https://<CASHFLUX_DOMAIN>."
}

need_root
install_docker
fetch_repo
write_env
write_caddy_env
up
