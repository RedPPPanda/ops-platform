#!/usr/bin/env bash
set -Eeuo pipefail

# Public bootstrap: download and verify a GitHub Release, then delegate the
# actual installation and upgrade behavior to the release's install.sh.
repository=${OPS_GITHUB_REPOSITORY:-RedPPPanda/ops-platform}
release_tag=${OPS_RELEASE_TAG:-2026.09.28-public-initialization}
release_version=${OPS_RELEASE_VERSION:-${release_tag#v}}
install_dir=${OPS_INSTALL_DIR:-/opt/ops-platform}

log() { printf '[ops-platform-bootstrap] %s\n' "$*"; }
die() { printf '[ops-platform-bootstrap] ERROR: %s\n' "$*" >&2; exit 1; }

[[ $EUID -eq 0 ]] || die 'run with sudo, for example: curl -fsSL <url> | sudo bash'
command -v curl >/dev/null 2>&1 || die 'curl is required'
command -v tar >/dev/null 2>&1 || die 'tar is required'
command -v sha256sum >/dev/null 2>&1 || die 'sha256sum is required'

machine=$(uname -m)
case "$machine" in
  x86_64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) die "unsupported CPU architecture: $machine" ;;
esac

archive="ops-platform-${release_version}-linux-${arch}.tar.gz"
checksum="${archive}.sha256"
base_url=${OPS_RELEASE_BASE_URL:-"https://github.com/${repository}/releases/download/${release_tag}"}
work_dir=$(mktemp -d -t ops-platform-bootstrap.XXXXXX)
trap 'rm -rf "$work_dir"' EXIT

log "downloading release ${repository}@${release_tag} for linux/${arch}"
curl --fail --location --retry 3 --silent --show-error \
  "${base_url}/${archive}" -o "$work_dir/$archive"
curl --fail --location --retry 3 --silent --show-error \
  "${base_url}/${checksum}" -o "$work_dir/$checksum"

(cd "$work_dir" && sha256sum -c "$checksum") || die 'release checksum verification failed'

tar -xzf "$work_dir/$archive" -C "$work_dir"
source_dir="$work_dir/ops-platform-${release_version}-linux-${arch}"
[[ -x "$source_dir/install.sh" ]] || die 'release install.sh is missing or not executable'

log "delegating installation to release install.sh; existing .env, configs and data are preserved by that installer"
exec "$source_dir/install.sh" --yes --install-dir "$install_dir"
