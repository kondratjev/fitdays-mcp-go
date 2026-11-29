#!/bin/sh
# Deploy the current branch to a VPS: push, then git sync + rebuild on the server.
# Config: VPS_SSH="user@host" VPS_DIR="/opt/fitdays-mcp-go" ./scripts/deploy.sh
# Shared Caddy: SHARED_PROXY=1 ... (uses docker-compose.edge.yml, network mcp-edge)
# First-time .env copy: VPS_SSH=... VPS_DIR=... SYNC_ENV=1 ./scripts/deploy.sh
set -eu

: "${VPS_SSH:?Set VPS_SSH, e.g. user@host}"
: "${VPS_DIR:?Set VPS_DIR, e.g. /opt/fitdays-mcp-go}"

BRANCH=$(git rev-parse --abbrev-ref HEAD)
COMPOSE_FILE=${COMPOSE_FILE:-docker-compose.yml}
if [ "${SHARED_PROXY:-0}" = "1" ]; then
	COMPOSE_FILE=docker-compose.edge.yml
fi
REPO_URL=$(git remote get-url origin) || { echo "missing git remote origin" >&2; exit 1; }
git push origin "$BRANCH"

# First deploy: clone the repository on the VPS. Later deploys reuse it.
ssh "$VPS_SSH" "if [ ! -d '$VPS_DIR/.git' ]; then mkdir -p '$(dirname "$VPS_DIR")' && git clone '$REPO_URL' '$VPS_DIR'; fi"

# Optional: copy local .env once, or when server-side values changed. scp is
# encrypted; chmod 600 keeps the file private on the server.
if [ "${SYNC_ENV:-0}" = "1" ]; then
	[ -f .env ] || { echo "missing local .env" >&2; exit 1; }
	scp .env "$VPS_SSH:$VPS_DIR/.env"
	ssh "$VPS_SSH" "chmod 600 '$VPS_DIR/.env'"
fi

# Server copy is a clean mirror: local edits there are discarded. `.env` is
# git-ignored and survives. Named volumes keep config/tokens and Caddy certs.
# Picks docker compose v2 or legacy docker-compose, whichever exists.
# DOCKER_BUILDKIT=1: the Dockerfile uses cache mounts, which need BuildKit.
ssh "$VPS_SSH" "docker network create mcp-edge >/dev/null 2>&1 || true; cd '$VPS_DIR' && test -f .env || { echo 'missing $VPS_DIR/.env; copy it with SYNC_ENV=1 or scp' >&2; exit 1; } && git fetch origin && git checkout '$BRANCH' && git reset --hard 'origin/$BRANCH' && export DOCKER_BUILDKIT=1 COMPOSE_DOCKER_CLI_BUILD=1 && if docker compose version >/dev/null 2>&1; then DC='docker compose'; else DC='docker-compose'; fi && \$DC -f '$COMPOSE_FILE' up -d --build --remove-orphans && \$DC -f '$COMPOSE_FILE' ps"
