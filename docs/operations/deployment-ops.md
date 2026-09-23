# Deployment Notes

> 文档状态：现行部署机运维说明。

This document records the current deployment path for the ops platform and the
pitfalls that should be checked before updating the deployment host.

## Hosts and Paths

- Jump host: `root@129.211.212.18`, SSH port `32133`
- Deploy host from the jump host: `root@114.214.240.90`, SSH port `10022`
- Deploy root: `/prometheus/ops-platform/ops-platform-main`
- Backend binary: `/prometheus/ops-platform/ops-platform-main/backend/ops-platform-server`
- Frontend dist: `/prometheus/ops-platform/ops-platform-main/frontend/dist`
- Public entry: `http://114.214.240.90:9094/ops/admin/login`
- Local SSH config: `/root/ops/ssh_config.ops-platform`
- Current SSH key: `/root/.ssh/id_ed25519_ops_tunnel`

The jump host starts an interactive shell and may ignore ordinary non-TTY
remote commands. Use `ssh -tt` or the existing deployment script pattern when
running commands through it.

When the local `ssh_config.ops-platform` file is present, direct ProxyJump
commands to the deploy host are preferred:

```bash
ssh -F /root/ops/ssh_config.ops-platform ops-prometheus-c 'hostname'
scp -F /root/ops/ssh_config.ops-platform /tmp/ops-platform-server ops-prometheus-c:/tmp/
```

## Required Frontend Base Path

The public port `9094` is served by Caddy with an `/ops/*` prefix:

```caddy
handle_path /ops/* {
    reverse_proxy ...
}
```

Because of this, production frontend builds must use:

```bash
VITE_BASE=/ops/ pnpm build
```

If the frontend is built with the default `/` base, `index.html` references
assets like `/assets/index-*.css`. Those paths return 404 through Caddy on
`:9094`; the correct paths are `/ops/assets/index-*.css`.

Quick verification after deploying frontend:

```bash
curl -I http://127.0.0.1:9094/ops/assets/index-D1nRi0az.css
curl -s http://127.0.0.1:9094/ops/jobs | sed -n '1,20p'
```

The rendered `index.html` must reference `/ops/assets/...`, not `/assets/...`.

### SPA route and static asset paths

The asset management page uses `/asset-management`, while Vite static files
remain under `/ops/assets/`. This keeps the business route separate from the
static asset directory in both supported deployment topologies:

```text
/ops/asset-management             Vue history route
/ops/asset-management/clusters/1  Vue history route
/ops/asset-management/nodes/1     Vue history route
/ops/assets/index-*.js            Vite static file
/ops/assets/index-*.css           Vite static file
```

With the production Caddy `handle_path /ops/*` prefix removal, Nginx receives
`/asset-management` and can use the ordinary SPA fallback. Static files still
arrive as `/assets/*` and continue to use the ordinary static-file location.

For the Caddy-to-host-Nginx topology, use
`deploy/binary/nginx-caddy-stripped.conf.example`. For the standalone Release
container topology, `deploy/binary/nginx-container.conf` keeps the `/ops/`
prefix and uses the same generic SPA fallback. Neither configuration contains
business-page-specific routing rules.

## Fast Frontend Deploy

Prefer the existing helper for frontend-only deploys:

```bash
VITE_BASE=/ops/ scripts/deploy_frontend_ops.sh
```

The script defaults to the current jump host, deploy host, and dist path. It
also handles the interactive jump host behavior.

Manual frontend deploy, if needed:

```bash
cd frontend
VITE_BASE=/ops/ pnpm build
tar -czf /tmp/ops-frontend-dist.tgz -C dist .

scp -i /root/.ssh/id_ed25519_ops_tunnel \
  -o IdentitiesOnly=yes \
  -o StrictHostKeyChecking=accept-new \
  -P 32133 \
  /tmp/ops-frontend-dist.tgz \
  root@129.211.212.18:/tmp/ops-frontend-dist.tgz

ssh -tt -i /root/.ssh/id_ed25519_ops_tunnel \
  -o IdentitiesOnly=yes \
  -o StrictHostKeyChecking=accept-new \
  -p 32133 \
  root@129.211.212.18
```

Then on the jump host:

```bash
scp -P 10022 /tmp/ops-frontend-dist.tgz root@114.214.240.90:/tmp/ops-frontend-dist.tgz
ssh -p 10022 root@114.214.240.90 '
  set -e
  cd /prometheus/ops-platform/ops-platform-main
  ts=$(date +%Y%m%d-%H%M%S)
  tar -czf frontend/dist.bak.$ts.tgz -C frontend/dist .
  rm -rf frontend/dist.new
  mkdir -p frontend/dist.new
  tar -xzf /tmp/ops-frontend-dist.tgz -C frontend/dist.new
  rm -rf frontend/dist
  mv frontend/dist.new frontend/dist
  sed -n "1,20p" frontend/dist/index.html
'
```

## Fast Backend Deploy

Always build the backend statically. A dynamically linked build failed on the
deploy host with missing `GLIBC_2.32` / `GLIBC_2.34`.

```bash
cd backend
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 GOCACHE=/tmp/go-build \
  go build -o /tmp/ops-platform-server ./cmd/server
```

Copy it to the jump host:

```bash
scp -i /root/.ssh/id_ed25519_ops_tunnel \
  -o IdentitiesOnly=yes \
  -o StrictHostKeyChecking=accept-new \
  -P 32133 \
  /tmp/ops-platform-server \
  root@129.211.212.18:/tmp/ops-platform-server.deploy
```

Then on the jump host, stop the running backend before overwriting the binary.
Otherwise `scp` may fail with `Text file busy`.

```bash
ssh -p 10022 root@114.214.240.90 '
  cd /prometheus/ops-platform/ops-platform-main/backend
  pid=$(ss -ltnp 2>/dev/null | sed -n "s/.*:8080 .*pid=\([0-9][0-9]*\).*/\1/p" | head -n1)
  echo old_pid=$pid
  if [ -n "$pid" ]; then kill "$pid"; sleep 3; fi
'

scp -P 10022 /tmp/ops-platform-server.deploy \
  root@114.214.240.90:/prometheus/ops-platform/ops-platform-main/backend/ops-platform-server

ssh -p 10022 root@114.214.240.90 '
  set -e
  cd /prometheus/ops-platform/ops-platform-main/backend
  chmod +x ./ops-platform-server
  nohup ./ops-platform-server > ops-platform-server.log 2>&1 &
  echo $! > ops-platform-server.pid
  sleep 3
  echo new_pid=$(cat ops-platform-server.pid)
  curl -sS http://127.0.0.1:8080/health
  echo
  ps -eo pid,cmd | grep ops-platform-server | grep -v grep
'
```

Expected health response:

```json
{"postgres":{"status":"ok"},"redis":{"status":"ok"},"service":"ops-platform-backend","status":"ok"}
```

## Config-Only Deploy

Only copy the config files that were intentionally changed. Do not copy
`configs/datasources/*` unless the change explicitly involves data sources.

Common job monitoring files:

- `configs/metric-templates/job-monitoring-default.json`
- `configs/scheduled-tasks/job_history_backfill.json`
- `configs/platform-variables/variable-patches.json`, only when platform
  variables changed

After copying config files and restarting the backend, confirm the database
projection was updated:

```bash
docker exec ops-postgres psql -U ops -d ops_platform -c \
  "select config #>> '{job_monitoring,node_detail,queries,2,query}' as memory_query,
          config #>> '{job_monitoring,node_detail,queries,3,query}' as estimated_query
   from metric_templates
   where definition_key='job-monitoring-default' or id=36
   order by id
   limit 1;"
```

If the projection has not updated, trigger config projection sync from the API
or restart the backend and check again.

## Cache Cleanup

After job monitoring or analysis changes, clear related Redis cache keys on the
deploy host. Redis requires the password from backend `.env`.

```bash
grep -E '^REDIS_' /prometheus/ops-platform/ops-platform-main/backend/.env
```

Then:

```bash
docker exec ops-redis redis-cli -a "$REDIS_PASSWORD" --scan --pattern 'ops:jobs:*' \
  | xargs -r -I{} docker exec ops-redis redis-cli -a "$REDIS_PASSWORD" del '{}'

docker exec ops-redis redis-cli -a "$REDIS_PASSWORD" --scan --pattern 'ops:analysis:dashboard:job-analysis-default:*' \
  | xargs -r -I{} docker exec ops-redis redis-cli -a "$REDIS_PASSWORD" del '{}'

docker exec ops-redis redis-cli -a "$REDIS_PASSWORD" --scan --pattern 'ops:refresh-ahead-lock:ops:analysis:dashboard:job-analysis-default:*' \
  | xargs -r -I{} docker exec ops-redis redis-cli -a "$REDIS_PASSWORD" del '{}'
```

## Pre-Deployment Checks

Run locally before deploying:

```bash
cd backend
GOCACHE=/tmp/go-build go test ./...

cd ../frontend
VITE_BASE=/ops/ pnpm build
```

Check the frontend build output:

```bash
sed -n '1,20p' frontend/dist/index.html
```

Every production asset URL should start with `/ops/assets/`.

## Post-Deployment Checks

On the deploy host:

```bash
curl -sS http://127.0.0.1:8080/health
curl -sS -I http://127.0.0.1:9094/ops/assets/index-D1nRi0az.css
curl -sS http://127.0.0.1:9094/ops/jobs | sed -n '1,20p'
```

If a browser reports an asset 404:

1. Check whether the failing URL starts with `/assets/`.
2. If yes, the frontend was built with the wrong base path. Rebuild with
   `VITE_BASE=/ops/`.
3. If the URL starts with `/ops/assets/`, check whether the file exists under
   `frontend/dist/assets` and inspect Caddy/Nginx logs.
