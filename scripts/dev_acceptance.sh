#!/usr/bin/env bash
set -Eeuo pipefail

OPS_ACCEPT_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OPS_ACCEPT_API_BASE="${OPS_ACCEPT_API_BASE:-http://127.0.0.1:8080/api/v1}"
OPS_ACCEPT_HEALTH_URL="${OPS_ACCEPT_HEALTH_URL:-http://127.0.0.1:8080/health}"
OPS_ACCEPT_TOKEN="${OPS_ACCEPT_TOKEN:-}"
OPS_ACCEPT_TMP="$(mktemp -d)"
OPS_ACCEPT_PASSED=0

cleanup() {
  rm -f "$OPS_ACCEPT_TMP"/*.json "$OPS_ACCEPT_TMP"/*.log 2>/dev/null || true
  rmdir "$OPS_ACCEPT_TMP" 2>/dev/null || true
}
trap cleanup EXIT

log() {
  printf '[dev-acceptance] %s\n' "$*"
}

require_command() {
  if ! command -v "$1" >/dev/null 2>&1; then
    log "FAIL missing command: $1"
    exit 1
  fi
}

pass() {
  OPS_ACCEPT_PASSED=$((OPS_ACCEPT_PASSED + 1))
  log "PASS $1"
}

run_command_check() {
  local name="$1"
  local workdir="$2"
  shift 2
  if (cd "$workdir" && "$@") >"$OPS_ACCEPT_TMP/$name.log" 2>&1; then
    pass "$name"
    return
  fi
  log "FAIL $name"
  tail -80 "$OPS_ACCEPT_TMP/$name.log" || true
  exit 1
}

fetch_json() {
  local name="$1"
  local path="$2"
  curl -fsS --max-time 60 -H "Authorization: Bearer $OPS_ACCEPT_TOKEN" \
    "$OPS_ACCEPT_API_BASE/$path" >"$OPS_ACCEPT_TMP/$name.json"
  jq empty "$OPS_ACCEPT_TMP/$name.json"
}

assert_json() {
  local name="$1"
  local expression="$2"
  local description="$3"
  if jq -e "$expression" "$OPS_ACCEPT_TMP/$name.json" >/dev/null; then
    pass "$description"
    return
  fi
  log "FAIL $description"
  jq . "$OPS_ACCEPT_TMP/$name.json"
  exit 1
}

require_command curl
require_command go
require_command jq
require_command pnpm

if [ -z "$OPS_ACCEPT_TOKEN" ]; then
  log "FAIL OPS_ACCEPT_TOKEN is required; provide a short-lived token with read permissions"
  exit 1
fi

run_command_check backend_tests "$OPS_ACCEPT_ROOT/backend" go test ./...
run_command_check frontend_tests "$OPS_ACCEPT_ROOT/frontend" pnpm test
run_command_check frontend_build "$OPS_ACCEPT_ROOT/frontend" pnpm build

curl -fsS --max-time 10 "$OPS_ACCEPT_HEALTH_URL" >"$OPS_ACCEPT_TMP/health.json"
assert_json health '.status == "ok" and .postgres.status == "ok" and .redis.status == "ok"' "backend, PostgreSQL, and Redis health"

fetch_json diagnostics system/config/diagnostics
assert_json diagnostics '.status == "ok" and (.errors | length) == 0 and (.warnings | length) == 0 and ([.projections[].status] | all(. == "ok"))' "configuration diagnostics and projections"

fetch_json migration monitor-definitions/migration-status
assert_json migration '.runtime_effect == "read_only" and .business_switches_open == 0 and .job_consumers.active_legacy_writers == 0 and .alert_consumers.requiring_switch == 0 and .node_health_consumers.requiring_switch == 0 and .duplicate_sources.consumer_migration_required == 0' "monitor migration status"

fetch_json node_impact metric-templates/node-health-impact
assert_json node_impact '.runtime_effect == "read_only" and .active_bindings > 0 and .total_columns > 0 and .invalid_columns == 0 and .columns_requiring_consumer_switch == 0' "node health consumer impact"

fetch_json alert_impact alert-rules/impact
assert_json alert_impact '.runtime_effect == "read_only" and .job_related_rules > 0 and .legacy_dependency_rules == 0 and .rules_requiring_consumer_switch == 0' "alert consumer impact"

fetch_json email_configs alert-notifications/user-email-sync/configs
assert_json email_configs '(.items | type) == "array" and .total == (.items | length)' "email configuration read-only smoke"

fetch_json tasks 'system/tasks?page_size=200'
assert_json tasks '([.items[] | select(.key == "alert_notification_dispatch" or .key == "alert_rule_evaluation" or .key == "job_monitoring_archive" or .key == "monitor_definition_collect_published" or .key == "monitor_definition_compare_job_array_info" or .key == "platform_variable_sampling")] | length) == 6' "required scheduled tasks present"
assert_json tasks '([.items[] | select(.key == "alert_notification_dispatch" or .key == "alert_rule_evaluation" or .key == "job_monitoring_archive" or .key == "monitor_definition_collect_published" or .key == "platform_variable_sampling") | select((.status != "success" and .status != "running") or (.last_error // "") != "")] | length) == 0' "operational scheduled tasks healthy"
assert_json tasks '([.items[] | select(.key == "monitor_definition_compare_job_array_info") | select((.last_error // "") == "" and (.status == "success" or .status == "running" or (.status == "degraded" and ((.last_message // "") | contains("gate=degraded")))))] | length) == 1' "dual-read task business status propagated"

fetch_json clusters 'assets/clusters?page_size=200'
assert_json clusters '.total > 0 and ([.items[] | select(.status != "active")] | length) == 0' "active cluster inventory"

while IFS= read -r cluster_id; do
  fetch_json "jobs_$cluster_id" "jobs/metrics?cluster_id=$cluster_id&page_size=1"
  assert_json "jobs_$cluster_id" ".cluster_id == $cluster_id and .config_status.configured == true and .total >= 0 and (.records | type) == \"array\"" "cluster $cluster_id current jobs"
  fetch_json "archive_$cluster_id" "jobs/archive/current?cluster_id=$cluster_id&page_size=1"
  assert_json "archive_$cluster_id" '.total >= 0 and (.items | type) == "array"' "cluster $cluster_id job archive"
done < <(jq -r '.items[].id' "$OPS_ACCEPT_TMP/clusters.json")

log "COMPLETE checks_passed=$OPS_ACCEPT_PASSED runtime_effect=read_only notification_dispatch=not_invoked"
