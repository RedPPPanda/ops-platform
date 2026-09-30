#!/usr/bin/env bash
set -euo pipefail

mode=${1:?usage: check_public_feature_manifest.sh source|release ROOT}
root=${2:?usage: check_public_feature_manifest.sh source|release ROOT}
manifest=${3:-$root/scripts/public-feature-manifest.json}

case "$mode" in
  source) [[ -f "$manifest" ]] || { echo "missing feature manifest: $manifest" >&2; exit 1; } ;;
  release) manifest="$root/PUBLIC_FEATURE_MANIFEST.json"; [[ -f "$manifest" ]] || { echo "missing bundled feature manifest: $manifest" >&2; exit 1; } ;;
  *) echo "unsupported mode: $mode" >&2; exit 2 ;;
esac

python3 - "$mode" "$root" "$manifest" <<'PY'
import json
import pathlib
import re
import sys

mode, root_arg, manifest_arg = sys.argv[1:]
root = pathlib.Path(root_arg)
manifest = pathlib.Path(manifest_arg)
data = json.loads(manifest.read_text())

def fail(feature, kind, value):
    print(f"public feature manifest: {feature}: missing {kind}: {value}", file=sys.stderr)
    raise SystemExit(1)

def walk_paths(value, paths):
    if isinstance(value, dict):
        if "path" in value:
            paths.append(value["path"])
        for child in value.values():
            walk_paths(child, paths)
    elif isinstance(value, list):
        for child in value:
            walk_paths(child, paths)

navigation = None
if mode == "source":
    routes_text = (root / "frontend/src/router/routes.ts").read_text(errors="replace")
    navigation = json.loads((root / "configs/ui-navigation/admin.json").read_text())
    navigation_paths = []
    walk_paths(navigation, navigation_paths)
    legacy_navigation_paths = [
        path for path in navigation_paths
        if path == "/assets" or path.startswith("/assets/")
    ]
    if legacy_navigation_paths:
        fail("Assets", "legacy business navigation path", legacy_navigation_paths)
    if "/asset-management" not in routes_text:
        fail("Assets", "frontend route", "/asset-management")
    for relative in (
        "frontend/src/router/routes.ts",
        "frontend/src/views/Assets.vue",
        "frontend/src/views/ClusterDetail.vue",
        "frontend/src/views/NodeDetail.vue",
        "frontend/src/components/jobMonitoring/JobNodeContext.vue",
    ):
        source_text = (root / relative).read_text(errors="replace")
        if re.search(r"(?:['\"`])/assets(?:['\"`/])", source_text):
            fail("Assets", "legacy business route reference", relative)
else:
    if not (root / "frontend/index.html").exists():
        fail("release", "frontend production entry", "frontend/index.html")
    if not (root / "bin/ops-platform-server").exists():
        fail("release", "backend binary", "bin/ops-platform-server")

for feature in data.get("features", []):
    name = feature["name"]
    if mode == "source":
        if feature.get("route") not in routes_text:
            fail(name, "frontend route", feature.get("route"))
        if feature.get("navigation_path") not in navigation_paths:
            fail(name, "navigation path", feature.get("navigation_path"))
    kinds = ("frontend", "backend", "configs") if mode == "source" else ("configs",)
    for kind in kinds:
        for item in feature.get(kind, []):
            if not (root / item).exists():
                fail(name, kind, item)

print(f"public feature manifest: PASS ({len(data.get('features', []))} features, mode={mode})")
PY
