#!/usr/bin/env bash
set -Eeuo pipefail

script_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
source_dir=${OPS_BUNDLE_SOURCE:-$script_dir}
install_dir=${OPS_INSTALL_DIR:-/opt/ops-platform}
yes_mode=false
check_only=false

log() { printf '[ops-platform] %s\n' "$*"; }
warn() { printf '[ops-platform] WARN: %s\n' "$*" >&2; }
die() { printf '[ops-platform] ERROR: %s\n' "$*" >&2; exit 1; }

prepare_runtime_configs() {
  if [[ ! -d "$install_dir/configs" ]]; then
    log 'installing default runtime configs'
    cp -a "$source_dir/configs" "$install_dir/configs"
  else
    log 'preserving existing runtime configs and adding new default files'
    cp -a --update=none "$source_dir/configs/." "$install_dir/configs/"
  fi

  # The backend image runs as UID 65532 and writes datasource/template
  # definitions back to CONFIG_ROOT. Keep the runtime tree persistent and
  # writable without requiring a host-side named user.
  chown -R 65532:65532 "$install_dir/configs"
  find "$install_dir/configs" -type d -exec chmod 0755 {} +
  find "$install_dir/configs" -type f -exec chmod 0644 {} +
}

usage() {
  cat <<'EOF'
Usage: sudo ./install.sh [--yes] [--check-only] [--install-dir PATH]

  --yes               Non-interactive installation, including Docker when missing
  --check-only        Only validate the host; do not change it
  --install-dir PATH  Install root (default: /opt/ops-platform)
EOF
}

while (($#)); do
  case "$1" in
    --yes|-y) yes_mode=true ;;
    --check-only) check_only=true ;;
    --install-dir) shift; (($#)) || die '--install-dir requires a path'; install_dir=$1 ;;
    --help|-h) usage; exit 0 ;;
    *) die "unknown option: $1" ;;
  esac
  shift
done

[[ $EUID -eq 0 ]] || die 'run this installer as root (sudo)'
[[ -f /etc/os-release ]] || die '/etc/os-release not found'
. /etc/os-release
os_id=${ID:-unknown}
os_like=${ID_LIKE:-}
machine=$(uname -m)
case "$machine" in
  x86_64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) die "unsupported CPU architecture: $machine" ;;
esac

[[ -d /run/systemd/system ]] || die 'systemd is required'
mem_mb=$(awk '/MemTotal:/ {print int($2/1024)}' /proc/meminfo)
((mem_mb >= 4096)) || die "at least 4 GB RAM is required (detected ${mem_mb} MB)"
((mem_mb >= 8192)) || warn "8 GB RAM is recommended (detected ${mem_mb} MB)"
disk_path=$install_dir
while [[ ! -e "$disk_path" ]]; do
  parent_path=$(dirname "$disk_path")
  [[ $parent_path != "$disk_path" ]] || die "cannot resolve filesystem for $install_dir"
  disk_path=$parent_path
done
available_kb=$(df -Pk "$disk_path" | awk 'NR==2 {print $4}')
((available_kb >= 10485760)) || die 'at least 10 GB free disk space is required'

for required in RELEASE_ARCH bin/ops-platform-server frontend/index.html configs deploy/docker-compose.yml deploy/Dockerfile.backend deploy/nginx-container.conf; do
  [[ -e "$source_dir/$required" ]] || die "bundle file missing: $required"
done

release_arch=$(tr -d '[:space:]' < "$source_dir/RELEASE_ARCH")
[[ $release_arch == "linux/$arch" ]] || die "bundle architecture $release_arch does not match host linux/$arch"
if [[ -f "$source_dir/SHA256SUMS" ]]; then
  log 'verifying bundle file checksums'
  (cd "$source_dir" && sha256sum -c SHA256SUMS >/dev/null) || die 'bundle checksum verification failed'
fi

log "host check: OS=${PRETTY_NAME:-$os_id}, arch=$arch, memory=${mem_mb}MB"

install_docker() {
  if [[ -f "$source_dir/runtime/docker/docker-engine.tgz" && -f "$source_dir/runtime/docker/docker-compose" ]]; then
    if ! $yes_mode; then
      read -r -p 'Docker is missing. Install the bundled offline runtime now? [y/N] ' answer
      [[ $answer =~ ^[Yy]$ ]] || die 'Docker is required'
    fi
    command -v iptables >/dev/null 2>&1 || die 'offline Docker runtime requires iptables; install it with the OS package manager'
    temp_dir=$(mktemp -d)
    tar -xzf "$source_dir/runtime/docker/docker-engine.tgz" -C "$temp_dir"
    install -m 0755 "$temp_dir"/docker/* /usr/local/bin/
    install -d -m 0755 /usr/local/lib/docker/cli-plugins
    install -m 0755 "$source_dir/runtime/docker/docker-compose" /usr/local/lib/docker/cli-plugins/docker-compose
    install -m 0644 "$source_dir/deploy/docker-static-containerd.service" /etc/systemd/system/containerd.service
    install -m 0644 "$source_dir/deploy/docker-static.service" /etc/systemd/system/docker.service
    rm -rf "$temp_dir"
    getent group docker >/dev/null 2>&1 || groupadd --system docker
    systemctl daemon-reload
    systemctl enable --now containerd docker
    warn 'installed bundled static Docker runtime; schedule regular manual security upgrades'
    return
  fi

  if ! $yes_mode; then
    read -r -p 'Bundled Docker runtime is absent. Install Docker from the network now? [y/N] ' answer
    [[ $answer =~ ^[Yy]$ ]] || die 'Docker is required'
  fi

  case " $os_id $os_like " in
    *' debian '*|*' ubuntu '*)
      apt-get update
      DEBIAN_FRONTEND=noninteractive apt-get install -y docker.io docker-compose-v2 ca-certificates curl
      ;;
    *' rhel '*|*' centos '*|*' fedora '*)
      dnf -y install dnf-plugins-core ca-certificates curl
      dnf config-manager --add-repo https://download.docker.com/linux/centos/docker-ce.repo
      dnf -y install docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
      ;;
    *) die "automatic Docker installation is unsupported on $os_id; install Docker Engine and Compose manually" ;;
  esac
  systemctl enable --now docker
}

if ! command -v docker >/dev/null 2>&1; then
  $check_only && die 'Docker is not installed'
  install_docker
fi
systemctl is-active --quiet docker || {
  $check_only && die 'Docker service is not active'
  systemctl enable --now docker
}
docker info >/dev/null 2>&1 || die 'Docker daemon is unavailable'
docker compose version >/dev/null 2>&1 || die 'Docker Compose v2 is required'

requested_port=5173
if [[ -f "$install_dir/.env" ]]; then
  configured_port=$(awk -F= '$1=="PUBLIC_PORT" {print $2}' "$install_dir/.env" | tail -n1)
  requested_port=${configured_port:-5173}
fi
if ss -H -ltn "sport = :$requested_port" 2>/dev/null | grep -q . && ! docker ps --format '{{.Names}}' | grep -qx ops-platform-web; then
  die "public port $requested_port is already occupied"
fi

if $check_only; then
  log "preflight checks passed; public port $requested_port is available"
  exit 0
fi

log "installing files into $install_dir"
mkdir -p "$install_dir" "$install_dir/data/postgres" "$install_dir/data/redis" "$install_dir/data/archive"

# Releases built before 2026.08.04 resolved Compose bind mounts relative to the
# deploy directory. Move any legacy data into the documented install-root data
# directory before deploy/ is replaced. Never merge two non-empty data trees.
legacy_migration_required=false
for data_name in postgres redis archive; do
  legacy_data="$install_dir/deploy/data/$data_name"
  [[ -d "$legacy_data" ]] || continue
  if [[ -n $(find "$legacy_data" -mindepth 1 -print -quit 2>/dev/null || true) ]]; then
    legacy_migration_required=true
    break
  fi
done
if $legacy_migration_required && [[ -f "$install_dir/deploy/docker-compose.yml" && -f "$install_dir/.env" ]]; then
  log 'stopping legacy platform containers before data migration'
  docker compose -f "$install_dir/deploy/docker-compose.yml" --env-file "$install_dir/.env" down || \
    die 'failed to stop legacy platform containers before data migration'
fi

for data_name in postgres redis archive; do
  legacy_data="$install_dir/deploy/data/$data_name"
  target_data="$install_dir/data/$data_name"
  [[ -d "$legacy_data" ]] || continue
  legacy_has_data=$(find "$legacy_data" -mindepth 1 -print -quit 2>/dev/null || true)
  [[ -n "$legacy_has_data" ]] || continue
  target_has_data=$(find "$target_data" -mindepth 1 -print -quit 2>/dev/null || true)
  [[ -z "$target_has_data" ]] || die "both legacy and target $data_name data directories are non-empty; migrate them manually"
  rmdir "$target_data"
  mv "$legacy_data" "$target_data"
  log "migrated legacy $data_name data to $target_data"
done

for item in bin frontend deploy runtime images DEPLOYMENT.md SHA256SUMS RELEASE_ARCH .dockerignore; do
  [[ -e "$source_dir/$item" ]] || continue
  rm -rf "$install_dir/$item.new"
  cp -a "$source_dir/$item" "$install_dir/$item.new"
  rm -rf "$install_dir/$item"
  mv "$install_dir/$item.new" "$install_dir/$item"
done
prepare_runtime_configs
chmod 0755 "$install_dir/bin/ops-platform-server"

cd "$install_dir"
if [[ ! -f .env ]]; then
  random_hex() { od -An -N "$1" -tx1 /dev/urandom | tr -d ' \n'; }
  admin_password="Ops-$(random_hex 12)"
  umask 077
  cat > .env <<EOF
PUBLIC_BIND_ADDRESS=127.0.0.1
PUBLIC_PORT=5173
POSTGRES_PASSWORD=$(random_hex 24)
REDIS_PASSWORD=$(random_hex 24)
JWT_SECRET=$(random_hex 32)
BOOTSTRAP_ADMIN_PASSWORD=$admin_password
PROMETHEUS_MAIN_URL=http://host.docker.internal:19090
BACKEND_IMAGE=ops-platform-backend:local
EOF
  printf '%s\n' "$admin_password" > INITIAL_ADMIN_PASSWORD
  chmod 0600 .env INITIAL_ADMIN_PASSWORD
  log 'generated .env and INITIAL_ADMIN_PASSWORD'
else
  log 'preserving existing .env'
fi

if [[ -f images/runtime-images.tar.gz ]]; then
  log 'loading bundled PostgreSQL, Redis and Nginx images'
  docker load -i images/runtime-images.tar.gz
else
  warn 'offline image archive not found; Docker may pull images from the network'
fi

backend_image=$(awk -F= '$1=="BACKEND_IMAGE" {print substr($0,index($0,"=")+1)}' .env | tail -n1)
backend_image=${backend_image:-ops-platform-backend:local}
log "building backend runtime image $backend_image"
docker build --pull=false -t "$backend_image" -f deploy/Dockerfile.backend .

log 'starting platform containers'
docker compose -f deploy/docker-compose.yml --env-file .env up -d --remove-orphans
# The frontend directory is replaced atomically during upgrades. Recreate only
# Nginx so its bind mount points at the new directory inode without touching
# PostgreSQL, Redis, or the backend container.
docker compose -f deploy/docker-compose.yml --env-file .env up -d --no-deps --force-recreate web

public_port=$(awk -F= '$1=="PUBLIC_PORT" {print $2}' .env | tail -n1)
public_port=${public_port:-9094}
for attempt in $(seq 1 60); do
  if docker exec ops-platform-web wget -qO- http://127.0.0.1/health >/dev/null 2>&1; then
    log "installation succeeded: http://127.0.0.1:${public_port}/ops/"
    log "initial admin password: $install_dir/INITIAL_ADMIN_PASSWORD"
    docker compose -f deploy/docker-compose.yml --env-file .env ps
    exit 0
  fi
  sleep 2
done

docker compose -f deploy/docker-compose.yml --env-file .env ps >&2 || true
docker compose -f deploy/docker-compose.yml --env-file .env logs --tail=100 backend >&2 || true
die 'health check did not pass within 120 seconds'
