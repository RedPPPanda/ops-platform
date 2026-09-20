#!/usr/bin/env bash
set -Eeuo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
RUN_DIR="$ROOT_DIR/.run"
LOG_DIR="$RUN_DIR/logs"
CACHE_DIR="$ROOT_DIR/.cache"
BACKEND_PID="$RUN_DIR/backend.pid"
FRONTEND_PID="$RUN_DIR/frontend.pid"
BACKEND_URL="${BACKEND_URL:-http://127.0.0.1:8080/health}"
FRONTEND_URL="${FRONTEND_URL:-http://127.0.0.1:5173/}"
PROMETHEUS_URL="${PROMETHEUS_URL:-http://127.0.0.1:19090/-/ready}"
EMAIL_MOCK_DIR="${EMAIL_MOCK_DIR:-$ROOT_DIR/../jiekou}"
EMAIL_MOCK_PORT="${EMAIL_MOCK_PORT:-38080}"
EMAIL_MOCK_URL="${EMAIL_MOCK_URL:-http://127.0.0.1:${EMAIL_MOCK_PORT}/portal/api/email_by_account?account=healthcheck}"
EMAIL_MOCK_PID="$RUN_DIR/email-mock.pid"
WEBHOOK_MOCK_DIR="${WEBHOOK_MOCK_DIR:-$ROOT_DIR/../jiekou}"
WEBHOOK_MOCK_PORT="${WEBHOOK_MOCK_PORT:-38081}"
WEBHOOK_MOCK_URL="${WEBHOOK_MOCK_URL:-http://127.0.0.1:${WEBHOOK_MOCK_PORT}/health}"
WEBHOOK_MOCK_OUTPUT="${WEBHOOK_MOCK_OUTPUT:-$WEBHOOK_MOCK_DIR/local_webhook_events.jsonl}"
WEBHOOK_MOCK_PID="$RUN_DIR/webhook-mock.pid"
TUNNEL_SERVICE="${TUNNEL_SERVICE:-ops-prometheus-tunnel.service}"

mkdir -p "$RUN_DIR" "$LOG_DIR" "$CACHE_DIR/go-build" "$CACHE_DIR/gomod" "$CACHE_DIR/gopath"

log() {
  printf '[ops-dev] %s\n' "$*"
}

need_command() {
  if ! command -v "$1" >/dev/null 2>&1; then
    log "missing command: $1"
    exit 1
  fi
}

url_ok() {
  curl -fsS --max-time 2 "$1" >/dev/null 2>&1
}

pid_alive() {
  local pid_file="$1"
  test -f "$pid_file" && kill -0 "$(cat "$pid_file")" >/dev/null 2>&1
}

webhook_mock_pid() {
  local pid
  pid="$(fuser -n tcp "$WEBHOOK_MOCK_PORT" 2>/dev/null | awk '{print $1}' || true)"
  if [ -n "$pid" ] && ps -p "$pid" -o args= | grep -q 'local_webhook_api.py'; then
    printf '%s\n' "$pid"
  fi
}

wait_url() {
  local name="$1"
  local url="$2"
  local timeout="${3:-60}"
  local start
  start="$(date +%s)"
  while true; do
    if url_ok "$url"; then
      log "$name ready: $url"
      return 0
    fi
    if [ "$(($(date +%s) - start))" -ge "$timeout" ]; then
      log "$name not ready after ${timeout}s: $url"
      return 1
    fi
    sleep 1
  done
}

start_deps() {
  need_command docker
  log "starting docker dependencies"
  (cd "$ROOT_DIR/deploy" && docker compose up -d)
}

start_tunnel() {
  need_command curl
  if url_ok "$PROMETHEUS_URL"; then
    log "prometheus tunnel already ready: $PROMETHEUS_URL"
    return 0
  fi

  if command -v systemctl >/dev/null 2>&1 && systemctl list-unit-files "$TUNNEL_SERVICE" >/dev/null 2>&1; then
    log "starting prometheus tunnel service: $TUNNEL_SERVICE"
    systemctl enable --now "$TUNNEL_SERVICE"
    wait_url "prometheus tunnel" "$PROMETHEUS_URL" 30 || {
      log "check tunnel logs with: journalctl -u $TUNNEL_SERVICE -n 80 --no-pager"
      return 1
    }
    return 0
  fi

  log "prometheus tunnel service not found; skip tunnel startup"
  log "expected service: $TUNNEL_SERVICE"
}

start_email_mock() {
  need_command python3
  need_command curl
  if url_ok "$EMAIL_MOCK_URL"; then
    log "email mock already ready: $EMAIL_MOCK_URL"
    return 0
  fi
  if [ ! -f "$EMAIL_MOCK_DIR/local_email_api.py" ]; then
    log "email mock entrypoint not found: $EMAIL_MOCK_DIR/local_email_api.py"
    return 1
  fi
  if pid_alive "$EMAIL_MOCK_PID"; then
    log "email mock pid exists but health check failed; stop it first: ./scripts/dev.sh stop"
    return 1
  fi

  log "starting email mock"
  (
    cd "$EMAIL_MOCK_DIR"
    python3 local_email_api.py --port "$EMAIL_MOCK_PORT"
  ) >"$LOG_DIR/email-mock.log" 2>&1 &
  echo $! >"$EMAIL_MOCK_PID"
  wait_url "email mock" "$EMAIL_MOCK_URL" 30 || {
    log "email mock log: $LOG_DIR/email-mock.log"
    return 1
  }
}

start_webhook_mock() {
  need_command python3
  need_command curl
  need_command fuser
  need_command ps
  need_command setsid
  if url_ok "$WEBHOOK_MOCK_URL"; then
    webhook_mock_pid >"$WEBHOOK_MOCK_PID" || true
    log "webhook mock already ready: $WEBHOOK_MOCK_URL"
    return 0
  fi
  if [ ! -f "$WEBHOOK_MOCK_DIR/local_webhook_api.py" ]; then
    log "webhook mock entrypoint not found: $WEBHOOK_MOCK_DIR/local_webhook_api.py"
    return 1
  fi
  if [ -n "$(webhook_mock_pid)" ] || pid_alive "$WEBHOOK_MOCK_PID"; then
    log "webhook mock pid exists but health check failed; stop it first: ./scripts/dev.sh stop"
    return 1
  fi

  log "starting webhook mock"
  setsid -f python3 "$WEBHOOK_MOCK_DIR/local_webhook_api.py" \
    --host 127.0.0.1 --port "$WEBHOOK_MOCK_PORT" --output "$WEBHOOK_MOCK_OUTPUT" \
    >"$LOG_DIR/webhook-mock.log" 2>&1
  wait_url "webhook mock" "$WEBHOOK_MOCK_URL" 30 || {
    log "webhook mock log: $LOG_DIR/webhook-mock.log"
    return 1
  }
  webhook_mock_pid >"$WEBHOOK_MOCK_PID"
}

start_backend() {
  need_command go
  need_command curl
  if url_ok "$BACKEND_URL"; then
    log "backend already ready: $BACKEND_URL"
    return 0
  fi
  if pid_alive "$BACKEND_PID"; then
    log "backend pid exists but health check failed; stop it first: ./scripts/dev.sh stop"
    return 1
  fi

  log "starting backend"
  (
    cd "$ROOT_DIR/backend"
    env \
      GOCACHE="$CACHE_DIR/go-build" \
      GOMODCACHE="$CACHE_DIR/gomod" \
      GOPATH="$CACHE_DIR/gopath" \
      go run cmd/server/main.go
  ) >"$LOG_DIR/backend.log" 2>&1 &
  echo $! >"$BACKEND_PID"
  wait_url "backend" "$BACKEND_URL" 90 || {
    log "backend log: $LOG_DIR/backend.log"
    return 1
  }
}

start_frontend() {
  need_command pnpm
  need_command curl
  if url_ok "$FRONTEND_URL"; then
    log "frontend already ready: $FRONTEND_URL"
    return 0
  fi
  if pid_alive "$FRONTEND_PID"; then
    log "frontend pid exists but health check failed; stop it first: ./scripts/dev.sh stop"
    return 1
  fi

  if [ ! -d "$ROOT_DIR/frontend/node_modules" ]; then
    log "installing frontend dependencies"
    (cd "$ROOT_DIR/frontend" && pnpm install)
  fi

  log "starting frontend"
  (
    cd "$ROOT_DIR/frontend"
    pnpm dev --host 0.0.0.0
  ) >"$LOG_DIR/frontend.log" 2>&1 &
  echo $! >"$FRONTEND_PID"
  wait_url "frontend" "$FRONTEND_URL" 60 || {
    log "frontend log: $LOG_DIR/frontend.log"
    return 1
  }
}

stop_pid() {
  local name="$1"
  local pid_file="$2"
  if ! test -f "$pid_file"; then
    log "$name pid file not found"
    return 0
  fi
  local pid
  pid="$(cat "$pid_file")"
  if kill -0 "$pid" >/dev/null 2>&1; then
    log "stopping $name pid $pid"
    kill "$pid" >/dev/null 2>&1 || true
  fi
  rm -f "$pid_file"
}

status() {
  log "docker dependencies:"
  (cd "$ROOT_DIR/deploy" && docker compose ps) || true
  if command -v systemctl >/dev/null 2>&1 && systemctl list-unit-files "$TUNNEL_SERVICE" >/dev/null 2>&1; then
    log "tunnel: $(systemctl is-active "$TUNNEL_SERVICE" 2>/dev/null || true), $(systemctl is-enabled "$TUNNEL_SERVICE" 2>/dev/null || true)"
  fi
  url_ok "$PROMETHEUS_URL" && log "prometheus ready: $PROMETHEUS_URL" || log "prometheus not ready: $PROMETHEUS_URL"
  url_ok "$EMAIL_MOCK_URL" && log "email mock ready: $EMAIL_MOCK_URL" || log "email mock not ready: $EMAIL_MOCK_URL"
  url_ok "$WEBHOOK_MOCK_URL" && log "webhook mock ready: $WEBHOOK_MOCK_URL" || log "webhook mock not ready: $WEBHOOK_MOCK_URL"
  url_ok "$BACKEND_URL" && log "backend ready: $BACKEND_URL" || log "backend not ready: $BACKEND_URL"
  url_ok "$FRONTEND_URL" && log "frontend ready: $FRONTEND_URL" || log "frontend not ready: $FRONTEND_URL"
  log "logs: $LOG_DIR"
}

start_all() {
  start_deps
  start_tunnel
  start_email_mock
  start_webhook_mock
  start_backend
  start_frontend
  status
}

stop_all() {
  stop_pid frontend "$FRONTEND_PID"
  stop_pid backend "$BACKEND_PID"
  stop_pid "webhook mock" "$WEBHOOK_MOCK_PID"
  local webhook_pid
  webhook_pid="$(webhook_mock_pid)"
  if [ -n "$webhook_pid" ]; then
    log "stopping webhook mock pid $webhook_pid"
    kill "$webhook_pid" >/dev/null 2>&1 || true
  fi
  stop_pid "email mock" "$EMAIL_MOCK_PID"
}

case "${1:-start}" in
  start)
    start_all
    ;;
  stop)
    stop_all
    ;;
  restart)
    stop_all
    start_all
    ;;
  status)
    status
    ;;
  *)
    printf 'Usage: %s [start|stop|restart|status]\n' "$0" >&2
    exit 2
    ;;
esac
