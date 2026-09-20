#!/usr/bin/env bash
set -euo pipefail

# Local Prometheus tunnel:
#   127.0.0.1:${LOCAL_PORT} -> target host 127.0.0.1:${REMOTE_PROM_PORT}
#
# This uses the jump host only as a ProxyJump transport, then opens the port
# forward from the target host itself. That matters when Prometheus only listens
# on 127.0.0.1 on the target host.

LOCAL_HOST="${LOCAL_HOST:-127.0.0.1}"
LOCAL_PORT="${LOCAL_PORT:-19090}"

JUMP_USER="${JUMP_USER:-root}"
JUMP_HOST="${JUMP_HOST:-129.211.212.18}"
JUMP_PORT="${JUMP_PORT:-32133}"

TARGET_USER="${TARGET_USER:-root}"
TARGET_HOST="${TARGET_HOST:-114.214.240.90}"
TARGET_PORT="${TARGET_PORT:-10022}"
REMOTE_PROM_HOST="${REMOTE_PROM_HOST:-127.0.0.1}"
REMOTE_PROM_PORT="${REMOTE_PROM_PORT:-9090}"

SSH_KEY="${SSH_KEY:-$HOME/.ssh/tunnel_9090_ed25519}"

if [[ ! -f "$SSH_KEY" ]]; then
  cat >&2 <<EOF
SSH key not found: $SSH_KEY

Put the private key on this machine, for example:
  mkdir -p ~/.ssh
  chmod 700 ~/.ssh
  install -m 600 /path/to/tunnel_9090_ed25519 ~/.ssh/tunnel_9090_ed25519

Or run with:
  SSH_KEY=/path/to/private_key $0
EOF
  exit 1
fi

echo "Opening tunnel:"
echo "  http://${LOCAL_HOST}:${LOCAL_PORT} -> ${TARGET_USER}@${TARGET_HOST}:${TARGET_PORT} -> ${REMOTE_PROM_HOST}:${REMOTE_PROM_PORT}"
echo "  jump: ${JUMP_USER}@${JUMP_HOST}:${JUMP_PORT}"
echo "  key:  ${SSH_KEY}"
echo
echo "Keep this process running while using the tunnel. Press Ctrl-C to stop."

exec ssh -N \
  -i "$SSH_KEY" \
  -o IdentitiesOnly=yes \
  -o StrictHostKeyChecking=accept-new \
  -o ExitOnForwardFailure=yes \
  -o ServerAliveInterval=15 \
  -o ServerAliveCountMax=3 \
  -o "ProxyCommand=ssh -i '$SSH_KEY' -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -o ServerAliveInterval=15 -o ServerAliveCountMax=3 -p '$JUMP_PORT' -W %h:%p '${JUMP_USER}@${JUMP_HOST}'" \
  -p "$TARGET_PORT" \
  -L "${LOCAL_HOST}:${LOCAL_PORT}:${REMOTE_PROM_HOST}:${REMOTE_PROM_PORT}" \
  "${TARGET_USER}@${TARGET_HOST}"
