#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

FRONTEND_DIR="${FRONTEND_DIR:-$ROOT_DIR/frontend}"
VITE_BASE="${VITE_BASE:-/ops/}"
SSH_KEY="${SSH_KEY:-/root/.ssh/id_ed25519_ops_tunnel}"
JUMP_HOST="${JUMP_HOST:-root@129.211.212.18}"
JUMP_PORT="${JUMP_PORT:-32133}"
DEPLOY_HOST="${DEPLOY_HOST:-root@114.214.240.90}"
DEPLOY_PORT="${DEPLOY_PORT:-10022}"
DEPLOY_DIST="${DEPLOY_DIST:-/prometheus/ops-platform/ops-platform-main/frontend/dist/}"
JUMP_TMP="${JUMP_TMP:-/tmp/ops-platform-frontend-dist/}"
ARCHIVE_NAME="${ARCHIVE_NAME:-ops-platform-frontend-dist.tar.gz}"
SKIP_BUILD="${SKIP_BUILD:-0}"

JUMP_SSH_OPTS=(
  -i "$SSH_KEY"
  -o IdentitiesOnly=yes
  -o StrictHostKeyChecking=accept-new
  -o ServerAliveInterval=15
  -o ServerAliveCountMax=3
  -p "$JUMP_PORT"
)

run_on_jump_tty() {
  local command_file="$1"
  {
    # This jump host starts an interactive shell and ignores ordinary remote
    # commands. Wait for the login banner/prompt before sending commands.
    sleep "${JUMP_COMMAND_DELAY_SECONDS:-2}"
    cat "$command_file"
  } | ssh -tt "${JUMP_SSH_OPTS[@]}" "$JUMP_HOST"
}

if [[ ! -f "$SSH_KEY" ]]; then
  echo "SSH key not found: $SSH_KEY" >&2
  exit 1
fi

if [[ "$SKIP_BUILD" != "1" ]]; then
  echo "Building frontend with VITE_BASE=$VITE_BASE"
  (
    cd "$FRONTEND_DIR"
    VITE_BASE="$VITE_BASE" pnpm build
  )
fi

LOCAL_ARCHIVE="/tmp/$ARCHIVE_NAME"
JUMP_ARCHIVE="/tmp/$ARCHIVE_NAME"
DEPLOY_ARCHIVE="/tmp/$ARCHIVE_NAME"

echo "Packing frontend dist to $LOCAL_ARCHIVE"
tar -C "$FRONTEND_DIR/dist" -czf "$LOCAL_ARCHIVE" .

echo "Copying archive to jump host: $JUMP_HOST:$JUMP_ARCHIVE"
scp -i "$SSH_KEY" \
  -o IdentitiesOnly=yes \
  -o StrictHostKeyChecking=accept-new \
  -o ServerAliveInterval=15 \
  -o ServerAliveCountMax=3 \
  -P "$JUMP_PORT" \
  "$LOCAL_ARCHIVE" \
  "$JUMP_HOST:$JUMP_ARCHIVE"

echo "Copying and extracting archive through jump host"
JUMP_COMMAND_FILE="$(mktemp)"
cat > "$JUMP_COMMAND_FILE" <<REMOTE
set -e
ssh -p "$DEPLOY_PORT" -o BatchMode=yes -o StrictHostKeyChecking=accept-new "$DEPLOY_HOST" 'mkdir -p "$DEPLOY_DIST"'
scp -P "$DEPLOY_PORT" -o StrictHostKeyChecking=accept-new "$JUMP_ARCHIVE" "$DEPLOY_HOST:$DEPLOY_ARCHIVE"
ssh -p "$DEPLOY_PORT" -o StrictHostKeyChecking=accept-new "$DEPLOY_HOST" 'mkdir -p "$DEPLOY_DIST" && find "$DEPLOY_DIST" -mindepth 1 -maxdepth 1 -exec rm -rf {} + && tar -xzf "$DEPLOY_ARCHIVE" -C "$DEPLOY_DIST" && rm -f "$DEPLOY_ARCHIVE"'
rm -f "$JUMP_ARCHIVE"
exit
REMOTE
run_on_jump_tty "$JUMP_COMMAND_FILE"
rm -f "$JUMP_COMMAND_FILE"

rm -f "$LOCAL_ARCHIVE"

echo "Done. Open: http://114.214.240.90:9094/ops/admin/login"
