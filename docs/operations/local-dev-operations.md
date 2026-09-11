# Local Development Operations

> 文档状态：现行开发机运维说明。

This note records the local startup and restart flow used in `/root/ops/ops-platform`.
Use it when changing backend code, analysis logic, job monitoring logic, or Redis-backed
responses.

## Ports and Processes

- Frontend: `http://127.0.0.1:5173`
- Backend: `http://127.0.0.1:8080`
- Backend health: `http://127.0.0.1:8080/health`
- Email lookup mock: `http://127.0.0.1:38080/portal/api/email_by_account`
- PostgreSQL container: `ops-postgres`
- Redis container: `ops-redis`

Check what is actually listening before assuming a restart worked:

```bash
ss -ltnp | rg ':8080|:5173'
ps -ef | rg 'ops-platform-backend|vite|pnpm dev'
```

The PID in `.run/backend.pid` is only a helper. If it disagrees with `ss -ltnp`,
trust the listener shown by `ss`.

## Normal Startup

Use the helper when starting from a stopped local environment:

```bash
./scripts/dev.sh start
./scripts/dev.sh status
```

This starts Docker dependencies, the Prometheus tunnel if available, the local
email lookup mock, backend, and frontend. The mock source is expected at
`/root/ops/jiekou/local_email_api.py` and returns `jiahao@runyuchina.com` for
every account. It is a development-only simulator for the `ustc-email-lookup`
connector and binds only to `127.0.0.1`; production must use its real user
email service instead.

To check it independently:

```bash
curl -fsS 'http://127.0.0.1:38080/portal/api/email_by_account?account=healthcheck'
```

Override its location or port for a custom local setup with `EMAIL_MOCK_DIR`,
`EMAIL_MOCK_PORT`, or `EMAIL_MOCK_URL` before running `./scripts/dev.sh start`.

## Restart Backend After Code Changes

When backend code changes, rebuild the local binary and restart the backend
transient systemd service. This is the preferred local flow because the backend
is expected to be managed as `ops-platform-backend-dev.service`.

```bash
cd /root/ops/ops-platform/backend
go build -o ../.run/ops-platform-backend ./cmd/server

cd /root/ops/ops-platform
systemctl stop ops-platform-backend-dev.service 2>/dev/null || true
systemd-run \
  --unit=ops-platform-backend-dev \
  --property=WorkingDirectory=/root/ops/ops-platform/backend \
  /root/ops/ops-platform/.run/ops-platform-backend

curl -sS http://127.0.0.1:8080/health
systemctl status ops-platform-backend-dev.service --no-pager
```

Do not rely on only editing `.run/backend.pid`, and do not assume `nohup` has
replaced the old backend. Always verify that port `8080` is held by the new
service:

```bash
ss -ltnp | rg ':8080'
systemctl is-active ops-platform-backend-dev.service
```

## Redis Cache Cleanup

After changing analysis aggregation, job monitoring health logic, archive
detail loading, or config templates that affect API responses, clear related
Redis caches. Redis requires the password from `backend/.env`.

```bash
cd /root/ops/ops-platform
set -a
. backend/.env
set +a

for pattern in 'ops:analysis:*' 'ops:jobs:monitoring:*'; do
  keys=$(docker exec ops-redis redis-cli -a "$REDIS_PASSWORD" --no-auth-warning --scan --pattern "$pattern" || true)
  if [ -n "$keys" ]; then
    printf '%s\n' "$keys" |
      xargs -r -n 100 docker exec ops-redis redis-cli -a "$REDIS_PASSWORD" --no-auth-warning del >/dev/null
  fi
done
```

If Redis reports `NOAUTH Authentication required`, the command did not load
`REDIS_PASSWORD` from `backend/.env`.

## Alert Notification Lifecycle

Alert notifications use `firing` as the only push action for platform messages
and external channels such as Feishu. The default `repeat_interval_seconds` is
`0`, which means the same active alert event is pushed once and is not repeated
while it stays firing. A later `resolved` event means the alert has recovered;
it should not create a second notification. The backend updates the original
platform message for the same `alert_event_id` and firing `source_key`, adding
the recovered marker in the title, content, and context while preserving the
message read/unread state.

The default policy files should therefore keep `match.status` and route `on`
limited to `firing`, with `repeat_interval_seconds` set to `0` unless repeated
reminders are explicitly wanted:

```text
configs/alert-notification-policies/all-alerts-platform.json
configs/alert-notification-policies/all-alerts-feishu.json
```

Feishu webhook payloads must stay in Feishu robot format:

```json
{"msg_type":"text","content":{"text":"..."}}
```

## Quick Verification

```bash
curl -sS http://127.0.0.1:8080/health
curl -i -sS 'http://127.0.0.1:8080/api/v1/analysis/dashboards/job-analysis-default?cluster_id=1&range=7d' | head
```

Without an auth token, the analysis endpoint should return `401 Unauthorized`.
That is enough to verify the route is served by the backend. A page-level test
should be done through the logged-in frontend.

For a specific job, check the raw archive data directly:

```bash
docker exec ops-postgres psql -U ops -d ops_platform -P pager=off -c \
  "select job_id, state, health, health_message, cpu, allocated_cpu, allocated_gpu,
          gpu_usage_percent, last_observed_at
   from job_currents
   where job_id='1003819';"
```

## Common Pitfalls

- `unsupported group field` after adding an analysis panel usually means the
  template/config was updated but the backend binary was not restarted.
- A stale API response after a backend restart is often Redis cache. Clear
  `ops:analysis:*` and relevant `ops:jobs:monitoring:*` keys.
- If `curl /health` succeeds but the feature still behaves like old code, check
  `ss -ltnp | rg ':8080'`; the old process may still be listening.
- If a manual backend start exits immediately with no panic in logs, use the
  `systemd-run` flow above so the service owns the process.
