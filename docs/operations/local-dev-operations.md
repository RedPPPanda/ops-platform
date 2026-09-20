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
- GPFS alert webhook mock: `http://127.0.0.1:38081/alerts/gpfs-storage-quota`
- GPFS webhook events: `http://127.0.0.1:38081/events`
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
email lookup mock, the loopback-only GPFS webhook collector, backend, and frontend. The mock source is expected at
`/root/ops/jiekou/local_email_api.py` and returns `jiahao@runyuchina.com` for
every account. It is a development-only simulator for the `ustc-email-lookup`
connector and binds only to `127.0.0.1`; production must use its real user
email service instead.

The GPFS webhook collector is expected at `/root/ops/jiekou/local_webhook_api.py`.
It also binds only to `127.0.0.1`, never forwards requests, and appends received
JSON payloads to `/root/ops/jiekou/local_webhook_events.jsonl`. Use `/events` to
inspect recent payloads. It is only for local observation; do not carry the
`gpfs-storage-quota-webhook` channel into production.

To check it independently:

```bash
curl -fsS 'http://127.0.0.1:38080/portal/api/email_by_account?account=healthcheck'
```

## GPFS 用户存储用量告警

`storage_quota_alert` 任务读取 `storage_quota_archive` 已归档的
`storage_quota_samples`，默认每 6 小时评估一次；阈值、7 天冷静期和数据最大时效均在
`configs/scheduled-tasks/storage_quota_alert.json` 中配置，状态持久化在
`storage_quota_alert_states`，按集群、文件系统、Fileset、用户分别保存。

开发机当前将告警通知出口切到现有的 `feishu-webhook`，用于观察实际飞书投递；告警状态机与邮件通路保持相同。此前的
`gpfs-storage-quota-webhook` 回环接收器仍可用于本地传输测试，但不再是当前任务的通知出口。切换开发通路前已经存在的
高使用率状态应先做一次基线抑制，避免首轮把历史高值全部推送；后续只有重新观察到低于
阈值并再次达到阈值的用户才进入新的投递周期。

当前开发配置不执行用户邮箱查询，GPFS 和 Slurm OOM 风险告警均通过 `feishu-webhook` 投递。
后续切换为邮件时，开发机仍必须使用回环邮箱接口并固定收件人为
`jiahao@runyuchina.com`；正式环境再由现有用户邮箱接口获取真实收件人。

## Slurm 作业内存耗尽风险告警

`slurm_oom_risk_alert` 任务默认每 5 分钟执行一次，使用
`configs/scheduled-tasks/slurm_oom_risk_alert.json` 中的 Grafana 同源 PromQL：最近 10 分钟趋势、未来 40 分钟预测、节点整体内存使用率大于 60%、节点可用内存不足预测，以及具体作业近期内存仍在增长。它不会把“节点内存使用率高”单独当作 OOM 风险。

告警状态持久化在 `slurm_oom_risk_alert_states`，以集群和展示语义的 JobID 为身份；数组作业使用 `array_display_id`，内部任务号仅保留在风险详情中。多节点按 JobID 合并，同一集群同一用户的一轮风险作业合并为一条通知，单个 JobID 的成功通知冷静期为 12 小时。查询结果必须覆盖最近 10 分钟（允许配置的 60 秒边界容差），失败通知也会持久化最小重试间隔。

开发机当前两条告警均直接使用 `feishu-webhook`，不会查询或使用真实用户邮箱。若切换 OOM
告警为邮件通道，邮箱连接器指向回环地址时仍固定发送到 `jiahao@runyuchina.com`；正式环境使用非回环连接器时，才通过现有用户邮箱接口按用户名查询，查询不到有效邮箱则跳过本轮发送。

Override the mock locations or ports for a custom local setup with `EMAIL_MOCK_DIR`,
`EMAIL_MOCK_PORT`, `EMAIL_MOCK_URL`, `WEBHOOK_MOCK_DIR`, `WEBHOOK_MOCK_PORT`,
`WEBHOOK_MOCK_URL`, or `WEBHOOK_MOCK_OUTPUT` before running `./scripts/dev.sh start`.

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
