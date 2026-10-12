#!/usr/bin/env bash
set -euo pipefail

repo_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
version=${1:-$(git -C "$repo_dir" describe --tags --always --dirty 2>/dev/null || date +%Y%m%d%H%M%S)}
git_commit=$(git -C "$repo_dir" rev-parse HEAD 2>/dev/null || echo unknown)
build_time=${BUILD_TIME:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}
goarch=${GOARCH:-amd64}
release_name="ops-platform-${version}-linux-${goarch}"
release_dir="$repo_dir/release/$release_name"
archive="$repo_dir/release/${release_name}.tar.gz"
docker_version=${DOCKER_VERSION:-29.3.1}
compose_version=${COMPOSE_VERSION:-5.1.4}
asset_cache="$repo_dir/.cache/release-assets"

bash "$repo_dir/scripts/check_public_feature_manifest.sh" source "$repo_dir"

rm -rf "$release_dir"
mkdir -p "$release_dir/bin" "$release_dir/frontend" "$release_dir/deploy" \
  "$release_dir/scripts" \
  "$release_dir/runtime" "$release_dir/images"

echo "[1/7] Running backend tests"
(
  cd "$repo_dir/backend"
  GOCACHE="${GOCACHE:-/tmp/ops-platform-go-build}" go test ./...
)

echo "[2/7] Building static backend for linux/$goarch"
(
  cd "$repo_dir/backend"
  CGO_ENABLED=0 GOOS=linux GOARCH="$goarch" \
    GOCACHE="${GOCACHE:-/tmp/ops-platform-go-build}" \
    go build -buildvcs=false -trimpath \
      -ldflags="-s -w -X ops-platform/backend/internal/buildinfo.Version=$version -X ops-platform/backend/internal/buildinfo.GitCommit=$git_commit -X ops-platform/backend/internal/buildinfo.BuildTime=$build_time" \
      -o "$release_dir/bin/ops-platform-server" ./cmd/server
)

echo "[3/7] Building frontend with /ops/ base path"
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
  sed -i '/"cluster_codes"[[:space:]]*:[[:space:]]*\[/,/\]/c\  "cluster_codes": []' "$config_file"
done

if rg -n '"cluster_code(s)?"[[:space:]]*:[[:space:]]*("hanhai|\[[^]]*hanhai)' "$release_dir/configs" --glob '*.json'; then
  echo "Release configs still contain deployment-specific cluster bindings" >&2
  exit 1
fi
cp "$repo_dir/docs/operations/binary-deployment.md" "$release_dir/DEPLOYMENT.md"
cp "$repo_dir/docs/host-deployment.md" "$release_dir/HOST-BINARY-DEPLOYMENT.md"
cp "$repo_dir/scripts/public-feature-manifest.json" "$release_dir/PUBLIC_FEATURE_MANIFEST.json"
cp "$repo_dir/deploy/binary/bundle.env.example" "$release_dir/deploy/"
cp "$repo_dir/deploy/binary/Dockerfile.backend" "$release_dir/deploy/"
cp "$repo_dir/deploy/binary/docker-compose.bundle.yml" "$release_dir/deploy/docker-compose.yml"
cp "$repo_dir/deploy/binary/nginx-container.conf" "$release_dir/deploy/"
cp "$repo_dir/deploy/binary/docker-static.service" "$release_dir/deploy/"
cp "$repo_dir/deploy/binary/docker-static-containerd.service" "$release_dir/deploy/"
cp "$repo_dir/deploy/binary/bundle.dockerignore" "$release_dir/.dockerignore"
cp "$repo_dir/scripts/install_bundle.sh" "$release_dir/install.sh"
chmod 0755 "$release_dir/install.sh"
cp "$repo_dir/scripts/host_backend_launcher.py" "$release_dir/scripts/"
chmod 0755 "$release_dir/scripts/host_backend_launcher.py"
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

bash "$repo_dir/scripts/check_public_feature_manifest.sh" release "$release_dir"

echo "[4/7] Checking bundled container images"
for image in postgres:16 redis:7 nginx:1.29-alpine; do
  image_arch=$(docker image inspect --format '{{.Architecture}}' "$image" 2>/dev/null || true)
  if [[ $image_arch != "$goarch" ]]; then
    echo "Pulling $image for linux/$goarch"
    docker pull --platform "linux/$goarch" "$image"
  fi
done

echo "[5/7] Exporting PostgreSQL, Redis and Nginx images"
docker image save postgres:16 redis:7 nginx:1.29-alpine | gzip -1 > "$release_dir/images/runtime-images.tar.gz"

echo "[6/7] Writing checksums"
(
  cd "$release_dir"
  find bin frontend configs deploy scripts runtime images .dockerignore install.sh DEPLOYMENT.md HOST-BINARY-DEPLOYMENT.md RELEASE_ARCH PUBLIC_FEATURE_MANIFEST.json \
    -type f -print0 | sort -z | xargs -0 sha256sum > SHA256SUMS
)

echo "[7/7] Creating $archive"
tar -czf "$archive" -C "$repo_dir/release" "$release_name"
(
  cd "$(dirname "$archive")"
  sha256sum "$(basename "$archive")" > "$(basename "$archive").sha256"
)

echo "Release created: $archive"
echo "Checksum:       ${archive}.sha256"
