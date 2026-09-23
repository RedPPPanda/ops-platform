#!/usr/bin/env bash
set -euo pipefail

repo_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
version=${1:-$(git -C "$repo_dir" describe --tags --always --dirty 2>/dev/null || date +%Y%m%d%H%M%S)}
goarch=${GOARCH:-amd64}
release_name="ops-platform-${version}-linux-${goarch}"
release_dir="$repo_dir/release/$release_name"
archive="$repo_dir/release/${release_name}.tar.gz"
docker_version=${DOCKER_VERSION:-29.3.1}
compose_version=${COMPOSE_VERSION:-5.1.4}
asset_cache="$repo_dir/.cache/release-assets"

rm -rf "$release_dir"
mkdir -p "$release_dir/bin" "$release_dir/frontend" "$release_dir/deploy" \
  "$release_dir/runtime" "$release_dir/images"

echo "[1/8] Running backend tests"
(
  cd "$repo_dir/backend"
  GOCACHE="${GOCACHE:-/tmp/ops-platform-go-build}" go test ./...
)

echo "[2/8] Running frontend tests"
(
  cd "$repo_dir/frontend"
  pnpm test
)

echo "[3/8] Building static backend for linux/$goarch"
(
  cd "$repo_dir/backend"
  CGO_ENABLED=0 GOOS=linux GOARCH="$goarch" \
    GOCACHE="${GOCACHE:-/tmp/ops-platform-go-build}" \
    go build -trimpath -ldflags='-s -w' -o "$release_dir/bin/ops-platform-server" ./cmd/server
)

echo "[4/8] Building frontend with /ops/ base path"
(
  cd "$repo_dir/frontend"
  VITE_BASE=/ops/ pnpm build
)
cp -a "$repo_dir/frontend/dist/." "$release_dir/frontend/"
cp -a "$repo_dir/configs" "$release_dir/configs"
# Source-controlled configs include deployment-specific notification endpoints
# and cluster bindings. Keep the reusable definitions, but do not make a fresh
# installation depend on clusters that only exist in the source environment.
rm -f "$release_dir/configs/alert-channels/email-example.json"
rm -f "$release_dir/configs/alert-channels/feishu-webhook.json"
# The loopback GPFS collector is a development-only channel. Do not ship the
# channel or leave the scheduled task pointing at it in a formal bundle.
rm -f "$release_dir/configs/alert-channels/gpfs-storage-quota-webhook.json"
if [[ -f "$release_dir/configs/scheduled-tasks/storage_quota_alert.json" ]]; then
  sed -i 's/"channel_key"[[:space:]]*:[[:space:]]*"gpfs-storage-quota-webhook"/"channel_key": "ops-email"/' \
    "$release_dir/configs/scheduled-tasks/storage_quota_alert.json"
fi
if [[ -f "$release_dir/configs/scheduled-tasks/slurm_oom_risk_alert.json" ]]; then
  sed -i 's/"channel_key"[[:space:]]*:[[:space:]]*"feishu-webhook"/"channel_key": "ops-email"/' \
    "$release_dir/configs/scheduled-tasks/slurm_oom_risk_alert.json"
fi
for config_file in "$release_dir"/configs/alert-rules/*.json; do
  [[ -f "$config_file" ]] || continue
  if grep -Eq '"cluster_code"[[:space:]]*:[[:space:]]*"[^[:space:]"]+' "$config_file"; then
    rm -f "$config_file"
  fi
done
for config_file in "$release_dir"/configs/metric-template-bindings/*.json; do
  [[ -f "$config_file" ]] || continue
  if grep -Eq '"cluster_code"[[:space:]]*:[[:space:]]*"[^[:space:]"]+' "$config_file"; then
    rm -f "$config_file"
  fi
done
for config_file in "$release_dir"/configs/datasources/*.json; do
  [[ -f "$config_file" ]] || continue
  sanitized_file="${config_file}.sanitized"
  awk '
    in_cluster_codes {
      if ($0 ~ /\]/) {
        suffix = ($0 ~ /,[[:space:]]*$/) ? "," : ""
        print "  \"cluster_codes\": []" suffix
        in_cluster_codes = 0
      }
      next
    }
    /"cluster_codes"[[:space:]]*:[[:space:]]*\[/ {
      if ($0 ~ /\]/) {
        suffix = ($0 ~ /,[[:space:]]*$/) ? "," : ""
        print "  \"cluster_codes\": []" suffix
      } else {
        in_cluster_codes = 1
      }
      next
    }
    { print }
  ' "$config_file" > "$sanitized_file"
  mv "$sanitized_file" "$config_file"
done

if command -v python3 >/dev/null 2>&1; then
  while IFS= read -r config_file; do
    python3 -m json.tool "$config_file" >/dev/null || {
      echo "Invalid JSON in release config: $config_file" >&2
      exit 1
    }
  done < <(find "$release_dir/configs" -type f -name '*.json' -print)
fi

if rg -n -i 'hanhai|瀚海' "$release_dir/configs" --glob '*.json' --glob '*.md'; then
  echo "Release configs still contain deployment-specific cluster bindings" >&2
  exit 1
fi
cp "$repo_dir/docs/operations/binary-deployment.md" "$release_dir/DEPLOYMENT.md"
cp "$repo_dir/deploy/binary/bundle.env.example" "$release_dir/deploy/"
cp "$repo_dir/deploy/binary/Dockerfile.backend" "$release_dir/deploy/"
cp "$repo_dir/deploy/binary/docker-compose.bundle.yml" "$release_dir/deploy/docker-compose.yml"
cp "$repo_dir/deploy/binary/nginx-container.conf" "$release_dir/deploy/"
cp "$repo_dir/deploy/binary/nginx-ops-platform.conf.example" "$release_dir/deploy/"
cp "$repo_dir/deploy/binary/nginx-caddy-stripped.conf.example" "$release_dir/deploy/"
cp "$repo_dir/deploy/binary/docker-static.service" "$release_dir/deploy/"
cp "$repo_dir/deploy/binary/docker-static-containerd.service" "$release_dir/deploy/"
cp "$repo_dir/deploy/binary/bundle.dockerignore" "$release_dir/.dockerignore"
cp "$repo_dir/scripts/install_bundle.sh" "$release_dir/install.sh"
chmod 0755 "$release_dir/install.sh"
printf 'linux/%s\n' "$goarch" > "$release_dir/RELEASE_ARCH"
cp /etc/ssl/certs/ca-certificates.crt "$release_dir/runtime/ca-certificates.crt"
cp /usr/share/zoneinfo/Asia/Shanghai "$release_dir/runtime/Shanghai"

case "$goarch" in
  amd64) docker_asset_arch=x86_64; compose_asset_arch=x86_64 ;;
  arm64) docker_asset_arch=aarch64; compose_asset_arch=aarch64 ;;
  *) echo "Unsupported release architecture: $goarch" >&2; exit 1 ;;
esac
mkdir -p "$asset_cache" "$release_dir/runtime/docker"
docker_asset="$asset_cache/docker-${docker_version}-${docker_asset_arch}.tgz"
compose_asset="$asset_cache/docker-compose-${compose_version}-linux-${compose_asset_arch}"
if [[ ! -s "$docker_asset" ]]; then
  echo "Downloading Docker Engine $docker_version static runtime"
  curl -fL --retry 3 -o "$docker_asset" \
    "https://download.docker.com/linux/static/stable/${docker_asset_arch}/docker-${docker_version}.tgz"
fi
if [[ ! -s "$compose_asset" ]]; then
  echo "Downloading Docker Compose $compose_version"
  curl -fL --retry 3 -o "$compose_asset" \
    "https://github.com/docker/compose/releases/download/v${compose_version}/docker-compose-linux-${compose_asset_arch}"
fi
cp "$docker_asset" "$release_dir/runtime/docker/docker-engine.tgz"
cp "$compose_asset" "$release_dir/runtime/docker/docker-compose"
chmod 0755 "$release_dir/runtime/docker/docker-compose"
printf 'Docker Engine %s\nDocker Compose %s\n' "$docker_version" "$compose_version" \
  > "$release_dir/runtime/docker/VERSIONS"

echo "[5/8] Checking bundled container images"
for image in postgres:16 redis:7 nginx:1.29-alpine; do
  image_arch=$(docker image inspect --format '{{.Architecture}}' "$image" 2>/dev/null || true)
  if [[ $image_arch != "$goarch" ]]; then
    echo "Pulling $image for linux/$goarch"
    docker pull --platform "linux/$goarch" "$image"
  fi
done

echo "[6/8] Exporting PostgreSQL, Redis and Nginx images"
docker image save postgres:16 redis:7 nginx:1.29-alpine | gzip -1 > "$release_dir/images/runtime-images.tar.gz"

echo "[7/8] Writing checksums"
(
  cd "$release_dir"
  find bin frontend configs deploy runtime images .dockerignore install.sh DEPLOYMENT.md RELEASE_ARCH \
    -type f -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS
)

echo "[8/8] Creating $archive"
tar -czf "$archive" -C "$repo_dir/release" "$release_name"
(
  cd "$(dirname "$archive")"
  sha256sum "$(basename "$archive")" > "$(basename "$archive").sha256"
)

echo "Release created: $archive"
echo "Checksum:       ${archive}.sha256"
