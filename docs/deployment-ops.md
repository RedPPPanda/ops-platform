# Deployment Notes

This document records the current deployment path for the ops platform and the
pitfalls that should be checked before updating the deployment host.

## Hosts and Paths

- Jump host: `root@47.109.177.47`, SSH port `32133`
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
  root@47.109.177.47:/tmp/ops-frontend-dist.tgz

ssh -tt -i /root/.ssh/id_ed25519_ops_tunnel \
  -o IdentitiesOnly=yes \
  -o StrictHostKeyChecking=accept-new \
  -p 32133 \
  root@47.109.177.47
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
  root@47.109.177.47:/tmp/ops-platform-server.deploy
```

Upload to a staging name while the service is still running. Before sending
SIGTERM, run the host launcher preflight against that staged binary. The
launcher passes only a small validated base environment; the backend reads
`backend/.env` itself from its working directory. Never copy the raw,
NUL-separated `/proc/<pid>/environ` blob into a Python `env` mapping.
Verify the Release checksum and embedded metadata before staging. Never use a
temporary inline Python wrapper. Do not stop the old backend unless preflight
passes.

```bash
scp -P 10022 /tmp/ops-platform-server.deploy \
  root@114.214.240.90:/prometheus/ops-platform/ops-platform-main/backend/ops-platform-server.next

ssh -p 10022 root@114.214.240.90 '
  set -e
  root=/prometheus/ops-platform/ops-platform-main
  cd "$root/backend"
  attempt="$root/deploy-attempts/$(date -u +%Y%m%d-%H%M%S)-vX.Y.Z"
  install -d -m 0700 "$attempt"
  release_dir="$root/release-staging/ops-platform-vX.Y.Z-linux-amd64"
  # release_dir must be extracted from the SHA-verified official bundle.
  cp "$release_dir/scripts/host_backend_launcher.py" "$attempt/"
  chmod 0700 "$attempt/host_backend_launcher.py"
  launcher="$attempt/host_backend_launcher.py"
  expected_sha256="REPLACE_WITH_RELEASE_BACKEND_SHA256"
  expected_version="vX.Y.Z"
  expected_commit="REPLACE_WITH_40_HEX_RELEASE_COMMIT"
  chmod 0755 ./ops-platform-server.next

  # This must PASS before the old backend receives SIGTERM.
  python3 "$launcher" preflight \
    --binary "$PWD/ops-platform-server.next" --cwd "$PWD" \
    --env-file "$PWD/.env" \
    --log "$attempt/backend-<version>-<timestamp>.log" \
    --health-url http://127.0.0.1:8080/health \
    --expected-version "$expected_version" --expected-commit "$expected_commit" \
    --expected-sha256 "$expected_sha256"

  old_pid=REPLACE_WITH_VERIFIED_LISTENER_PID
  kill -TERM "$old_pid"
  for _ in $(seq 1 60); do
    old_alive=0; kill -0 "$old_pid" 2>/dev/null && old_alive=1
    listener=$(ss -lntp "sport = :8080" | sed -n "s/.*pid=\([0-9][0-9]*\).*/\1/p" | head -n1)
    if [ "$old_alive" = 0 ] && [ -z "$listener" ]; then break; fi
    sleep 1
  done
  ! kill -0 "$old_pid" 2>/dev/null
  test -z "$(ss -lntp "sport = :8080" | sed -n "s/.*pid=\([0-9][0-9]*\).*/\1/p" | head -n1)"

  # Same-filesystem atomic replacement, then exec in-place so $! is backend PID.
  mv -f ./ops-platform-server.next ./ops-platform-server
  nohup python3 "$launcher" exec \
    --binary "$PWD/ops-platform-server" --cwd "$PWD" --env-file "$PWD/.env" \
    --log "$attempt/backend-<version>-<timestamp>.log" \
    --health-url http://127.0.0.1:8080/health \
    --expected-version "$expected_version" --expected-commit "$expected_commit" \
    --expected-sha256 "$expected_sha256" >/dev/null 2>&1 &
  new_pid=$!
  printf "%s\\n" "$new_pid" > ops-platform-server.pid
  echo "new_pid=$new_pid"
'
```

After launch, poll until the process is alive, `/proc/$new_pid/exe` resolves to
the installed binary, and the `:8080` listener PID equals `new_pid`. Then probe
`http://127.0.0.1:8080/health` directly (not through Nginx/Caddy) until HTTP 200
reports the expected version, commit, PostgreSQL, and Redis status. Preserve
the per-attempt log and every probe result on failure before deciding whether
to restore the previous binary.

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
