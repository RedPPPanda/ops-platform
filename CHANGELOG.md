# Changelog

## v1.1.25 - Unreleased

### Fixed

- Distinguish alert-linked jobs whose accounting recovery was attempted but produced no persistable terminal record from cases with no retained evidence, so Analysis coverage diagnostics report the verified recovery outcome without hiding historical gaps; version this panel's cache namespace to replace stale aggregate reasons immediately.

## v1.1.24 - 2026-10-14

### Fixed

- Recover missing recent alert-linked job histories by querying only their exact Slurm job identities in bounded Prometheus batches, restoring Analysis coverage without a broad historical metric scan.
- Throttle retries for identities whose Prometheus accounting series are not yet available, while keeping the recovery idempotent and preserving the existing observation-time reconciliation cursor.

## v1.1.23 - 2026-10-14

### Fixed

- Group multi-node hostname alternatives before appending Prometheus instance-port matchers, so Job Node Context returns node metrics for every allocated node.

## v1.1.22 - 2026-10-14

### Fixed

- Reduce cold-cache latency in alert user-coverage diagnostics by classifying missing alert/job pairs through candidate-scoped evidence sets while preserving the existing reason priority and counts.
- Clarify Job Monitoring CPU semantics: job CPU shares are relative to job allocation, while node CPU utilization is whole-node load; compact empty Analysis panels to avoid oversized whitespace.

## v1.1.21 - 2026-10-14

### Fixed

- Prevent false Job CPU spikes when the Slurm CPU-seconds series drops to a non-zero baseline; restore reset-tolerant `deriv()` defaults for live, node-detail, cluster, and backfill queries, and migrate only exact shipped rate-based defaults while preserving custom queries.

## v1.1.20 - Unreleased

### Fixed

- Ignore aggregate Slurm array-summary identities when building task aliases, preventing valid concrete array tasks from conflicting with aggregate rows and blocking monitor-definition refresh and Job Monitoring archival.
- Treat only material per-job undercounts as an incomplete Job Monitoring archive source; Slurm array range-summary identities can legitimately make detailed identity counts exceed scheduler task aggregates.
- Calculate Slurm CPU-seconds counter rates with Prometheus `rate()` rather than regression-based `deriv()`, and label job CPU percentage as a share of allocated CPU to distinguish it from whole-node CPU utilization.
- Distinguish Login Node Governance history-window boundaries from gaps between recorded samples so a newly collected history window is not misreported as a prolonged internal outage.

## v1.1.19 - Unreleased

### Fixed

- Preserve the source-declared GPFS quota scope in stored quota samples, including when the scope label is present on a later metric series, so storage views and quota evaluation do not lose filesystem/fileset identity.

## v1.1.18 - Unreleased

### Fixed

- Accept the production Slurm exporter's observed five-minute refresh cadence while retaining a bounded stale-source guard; continue independent job archival for other clusters when one cluster's snapshot is stale, and report freshness from each cluster's own archived observations.
- Prevent transient Analysis panel query errors from being retained in the long-lived dashboard cache, and allow the user-coverage diagnostics query a bounded window appropriate for its measured workload.

## v1.1.17 - Unreleased

### Fixed

- Restore canonical allocated-node lists for array and multi-node jobs from scheduler node-allocation samples without treating allocation metadata as observed per-node resource coverage.
- Match per-node allocated CPU queries for array tasks using their canonical array job/task identity, and migrate only the exact known platform-default template fields in preserved runtime configuration.

## v1.1.16 - Unreleased

### Fixed

- Guard Job Monitoring archival against stale or incomplete Prometheus snapshots so missing jobs are not synthesized as completed; only reopen previously synthetic terminal records when fresh, identity-resolved scheduler and resource evidence agrees.
- Clarify CPU semantics across node monitoring, Job Monitoring, and CPU TOP: node CPU is whole-node busy cores, job CPU percentage is relative to requested CPUs, and TOP values are actual CPU cores; retain the validated node CPU metric.
- Bound Data Storage overview diagnostics and archive-progress work; preserve the authoritative archive-enabled setting when progress is unavailable, and show an explicit unknown state instead of a false disabled switch when configuration cannot load.
- Add time-bounded alert/user coverage diagnostics that identify missing job/user records and other unlocalizable causes without treating missing history as zero impact.
- Restore the public Login Node Governance monitoring tab, route, API, configuration, and user-facing status/history panels.
- Reconcile only the exact legacy job-archive cleanup defaults while preserving customized scheduled-task configuration.

## v1.1.15 - 2026-10-13

### Fixed

- Recognize timezone-offset legacy epoch archive cursors and verify the latest on-disk archive record matches the cursor before recovery; ambiguous boundaries now fail closed instead of replaying history.
- Resume archive export from the recovered `(time_column, id)` boundary using strict keyset ordering, preventing legacy cursor replay while preserving same-timestamp ID tie-breaking.

## v1.1.14 - Unreleased

### Fixed

- Added a validated host-backend launcher for binary deployments.
- Prevented invalid NUL-containing environment reconstruction from blocking backend exec.
- Added pre-stop preflight validation so deployment-environment errors are detected before production downtime.
- Included a sanitized host-binary deployment guide in the release bundle and linked it from the bundled deployment guide.

## v1.1.13 - Unreleased

### Fixed

- Prevent platform-variable reconciliation and edits from writing the entire effective variable set into `variable-patches.json`; preserve each definition's source file and only persist changed definitions.
- Preserve the narrow `scheduler.pending_jobs` latest-sampling migration without changing unrelated variables; history remains disabled unless explicitly customized.
- Report duplicate platform-variable keys with both source files, and remove only exact GPFS/Slurm copies materialized by the legacy whole-set write (including the v1.1.12 migration). Customized conflicting definitions fail closed for manual resolution.
- Retain the v1.1.12 archive cursor concurrency/legacy-cursor fixes and Analysis description cleanup.

## v1.1.12 - 2026-10-09

### Fixed

- Enabled latest-only sampling for `scheduler.pending_jobs` while leaving history sampling disabled, and safely reconciled only the exact legacy cache-only default during upgrade.
- Made data-file archive cursor initialization conflict-safe under concurrent workers and recovered legacy epoch cursors from their source row timestamp to avoid rescanning archived history; missing source rows fail safely.
- Removed an internal Slurm metric name from the user-facing Job Analysis program-distribution description, with exact legacy-default reconciliation that preserves user-authored descriptions.

## v1.1.11 - Unreleased

### Fixed

- BUG-016: Existing deployments now reconcile only known legacy platform monitoring descriptions before projection, preserving user-customized descriptions and other template fields.
- Removed exporter/metric implementation details from ordinary monitoring descriptions and removed Slurm parallel-communication attribution from GPFS storage monitoring while retaining GPFS/IB attribution.
- Clarified that current job status metrics are real-time and independent of the selected period; added completed-job status statistics filtered by the selected period.

## v1.1.10 - 2026-09-30

### Fixed

- Replaced the obsolete default Job CPU metric with the supported `node_ext_slurm_job_cpu_seconds_total` deriv-based query.
- Fresh installs and config projections now use the validated Job CPU query; known v1.1.9 defaults are reconciled idempotently while explicit runtime query overrides are preserved.

## v1.1.9 - 2026-09-30

### Fixed

- Corrected array-job resource matching across internal JobID and `array_display_id` representations while preserving per-task resource isolation.
- Unified canonical multi-node allocation node sets and refreshed persisted job labels during current-job upserts.
- Marked unresolved identity and partial node coverage as unknown/partial instead of observed zero, preventing false low-utilization classification caused by resource matching failures.
- Added regression coverage for historical false-zero array-job resource observations.

## v1.1.8 - 2026-09-30

### Fixed

- Job Health shadow validation now keeps the captured completed legacy snapshot when a later evaluator run starts or finishes during comparison, preventing safe cycles from being discarded by scheduler timing while preserving the fixed snapshot cutoff.

## v1.1.7 - 2026-09-30

### Fixed

- Job Health shadow validation now reuses the last completed legacy evaluation boundary while the next legacy evaluation is running, avoiding indefinite deferred cycles when both scheduled tasks share the same interval while retaining the boundary-change fail-closed check.

## v1.1.6 - 2026-09-30

### Fixed

- Job Health notification Shadow validation now retains a read-only job context for pure legacy projections when the mutable current-job row advances beyond the shared evaluation snapshot; this prevents intermittent shadow-phase failures without enabling notification delivery.

## v1.1.5 - 2026-09-30

### Fixed

- Job Health notification Shadow validation now compares current-observation legacy projections with the same pre-send notification eligibility as the extension side; dry-run execution still prevents sender calls.

## v1.1.4 - 2026-09-30

### Fixed

- Job Health Shadow validation now projects current observation rule matches onto the read-only legacy side even when an old alert-event row is absent, avoiding false object-set mismatches without creating notifications.
- Added regression coverage for missing legacy event history; the intentional `/asset-management` route remains the only public business route for asset management, while `/ops/assets/*` remains the static asset namespace.

## v1.1.3 - 2026-09-30

### Fixed

- Job Health Shadow validation now re-evaluates the legacy side from the same current observations in read-only mode, so stale persisted firing rows do not block a resolved/rearmed extension state or replay notifications.
- Runtime navigation upgrades normalize preserved legacy asset paths to `/asset-management` without changing API or static asset URLs; the public feature guard now rejects legacy business `/assets` routes.

## v1.1.2 - Unreleased

### Fixed

- Job Health cutover rollback now resolves missing legacy references by stable cluster, rule, canonical job identity, and fingerprint; ambiguous or unresolved matches remain blocked without guessing.
- Failed rollback reconciliation now restores the previous safe ownership phase instead of leaving the durable cutover permanently in `ROLLBACK_RECONCILING`.
- Added startup recovery for interrupted rollback, with rearmed/non-firing reconciliation and no replay of historical notifications or delivery.

## v1.1.1 - Unreleased

### Fixed

- Preserved the production `/asset-management` business routes for node-context links; they no longer collide with `/ops/assets/*` static assets.
- Restored archive-batch deduplication after canonical job identity normalization, keeping the newest observation while retaining separate Slurm array tasks.
- Restored `unknown` Job Health results and messages for either missing/zero CPU allocation paired with an incomplete GPU allocation, avoiding overloaded decisions without sufficient allocation data.
- Restored compatibility filtering for unsupported legacy scheduled-task definitions so they cannot block public scheduler projection or task APIs.

## v1.1.0 - 2026-09-29

### Added

- Reconstructed the public Job Monitoring baseline from the complete development implementation: normalized job and array-task identity, node context, allocation/resource aggregation, process data, data-quality/coverage semantics, archive/history pipeline, and Job Health integration.
- Restored public Alert Analysis capabilities for alert effects, node/user/job analysis, runtime coverage, abnormal duration, recovery rate, rule/state/event association, Shadow diagnostics, notification outcomes, and analysis KPIs.
- Restored the public Extension Platform runtime contract and OOM, Job Health, and optional GPFS instances, including configuration, runtime, Shadow, diagnostics, and notification-outcome surfaces.
- Added public monitoring definitions and field/source catalog UI/API, plus the related scheduled collection and dual-read task types.
- Added a public feature manifest and release-build check covering routes, navigation, frontend components, backend registrations, and required configuration assets.

### Changed

- Public notifications, platform variables, metric templates, scheduled tasks, and storage quota APIs now use the complete public-compatible implementations from the development baseline.
- Login rate limiting and public runtime version/build metadata remain part of the common release infrastructure.

### Excluded

- Lustre storage provider/UI and login-node governance remain excluded as company-specific capabilities; no company domain, private provider, registry, branding, or notification configuration was imported.

## v1.0.11 - 2026-09-29

### Added

- The left navigation now displays the version reported by the running backend.
- Release builds inject version, commit, and build time information into the backend health response.

## v1.0.10 - 2026-09-29

### Fixed

- BUG-014：Job Monitoring 归档写入前按 cluster/job identity 去重，避免重复输入触发 PostgreSQL `ON CONFLICT DO UPDATE` 21000，导致归档、历史采样和生命周期同步失败。
- BUG-015：Job Health 在 CPU 申请量无效且 GPU 申请量缺失时改为 `unknown`，不再把缺失分配数据误判为高利用率。
- legacy config reconciliation：首次执行平台变量 config projection 时，仅修正旧版 `job.health` 的 `history_enabled`、`cache_only` 和缺失的采样间隔；保留其他变量及用户自定义采样间隔，重复执行幂等。

### Known Issues

- AUDIT-016：旧部署机的大量历史积压可能使 `job_history_backfill` 超过 15 分钟运行上限；本版本暂不调整 backfill 策略，升级后观察归档恢复后的积压变化。

### Production Deployment

- Version/tag：`v1.0.10` / commit `1f9b593d2c79dbe64442f2640025703a3a270106`。
- Release：`ops-platform-v1.0.10-linux-amd64.tar.gz`；SHA256 `faa888beec2163c89403bf3e0bbc1d475c1a244ba3da1bfb8af97ebb6dd8357d`。
- Deployed：2026-09-29，生产主机 `192-168-79-3`（`114.214.240.90:10022`）。
- Backup/rollback：`/prometheus/ops-platform/ops-platform-main/deploy-backups/20260929-101518-pre-v1.0.10/`。
- Resolved in production：job monitoring archive PostgreSQL 21000、allocation 缺失导致的 overloaded 误判，以及 legacy `job.health` 配置兼容处理；数据库、运行期 configs、现有 Nginx/Caddy/Podman 数据服务均保留。
- AUDIT-016：升级后 backfill 自行完成，本次运行处理 5 个 jobs、31 个 samples、22 个 node samples，errors=0；保留为常规观察项，不阻塞其他 scheduled tasks。

## v1.0.9 - 2026-09-29

### Fixed

- BUG-014：Job Monitoring 归档写入前按 cluster/job identity 去重，避免重复输入触发 PostgreSQL `ON CONFLICT DO UPDATE` 21000，导致归档、历史采样和生命周期同步失败。
- BUG-015：Job Health 在 CPU 申请量无效且 GPU 申请量缺失时改为 `unknown`，不再把缺失分配数据误判为高利用率。

## v1.0.8 - 2026-09-28

### Fixed

- BUG-009：Job Health 的窗口低利用率评估现在执行配置中的 `min_elapsed_seconds` 门槛，避免运行时间不足的作业进入低利用率告警候选。
- BUG-010：归档更新作业时同步更新原始身份标签，并在状态字段为空时使用可靠的状态标签回退，避免数组任务身份/生命周期信息陈旧导致误判或漏判。
- BUG-011：公开运行时没有通知 sender 时强制关闭通知投递，兼容旧安装保留的 `enabled`/`dry_run` 配置，同时继续执行规则观察和状态记录。

### Known Issues

- 旧安装保留的 Job Health runtime 配置可能仍是 cache-only，且旧 Job Monitoring 模板可能不写入状态字段；升级不会在本次只读审计中修改部署机配置，需要按升级窗口进行配置投影/采样恢复。

## v1.0.7 - 2026-09-28

### Fixed

- BUG-008：集群管理侧 GPFS 用户配额表遇到历史模板缺少 `queries` 时为空。对 `gpfs_quota_usage` 恢复统一 exporter 的七条 quota 查询；不改变 filesystem/fileset 范围，也不影响用户侧 quota API。

## v1.0.6 - 2026-09-28

### Fixed

- BUG-006：OOM、Job Health 和 GPFS 之前只有公共注册和 UI，没有对应的公共调度任务/运行时适配，导致始终显示 `not_configured`。恢复统一 Extension Platform 调度、数据库数据源适配和状态持久化；OOM/Job Health 默认可评估但不发送通知，GPFS 在无 quota 数据时保持无数据状态。
- BUG-007：补充 GPFS quota 归档对 `user`/`username`/`uid` exporter 标签的兼容，避免用户身份字段为空导致用户配额行无法形成；保留现有 quota archive、数据库投影和用户 API 链路。

## v1.0.5 - 2026-09-28

### Fixed

- BUG-003 follow-up：恢复公开版 Extension Platform 的 OOM、Job Health 和 GPFS 扩展实例注册。OOM 与 Job Health 使用公共 Rule/State/Cooldown/Dedup/Shadow 契约；GPFS 作为可选扩展提供但默认 disabled。缺少 scheduler、metrics 或 GPFS provider 时显示未配置/不可用，不影响其他页面。

## v1.0.4 - 2026-09-28

### Fixed

- BUG-003：/ops/extensions 白屏。根因是 main 分支缺失 Extension Platform 公共前端/API 能力；恢复公共平台页面、扩展注册契约、配置/运行状态/Shadow/诊断/通知结果接口，并保留 company-only 扩展不注册、不启用。

## v1.0.3 - 2026-09-28

### Fixed

- BUG-005：Release 升级替换 frontend 目录后自动重建 Nginx，避免 bind mount 仍指向旧目录导致 `/ops/` 403 或深层路由 500。

## v1.0.2 - 2026-09-28

### Fixed

- BUG-003：未知前端路由显示明确的 NotFound 页面；Extension Platform 公共能力的恢复见 v1.0.4。
- BUG-004：运行时保留的其他版本 scheduled task 定义不再阻塞公开版任务列表、调度器和平台变量采样；不支持的定义保留在配置目录中并由当前版本忽略。

## v1.0.1 - 2026-09-28

### Fixed

- Prometheus 或其他外部数据源暂时不可用时，资产详情和监控页面仍保留数据库中的主体信息，监控区域显示不可用状态。
- 保持正式 `/ops/` 部署下的资产管理路由为 `/asset-management`，避免与 `/ops/assets` 静态资源路径冲突。

### Changed

- 修正公开 Release 的默认 Web 入口为 `127.0.0.1:5173`。

### Known Issues

- 数据源地址和容器到 Prometheus 的网络可达性仍取决于部署环境配置。

## v1.0.0 - 2026-09-28

### Fixed

- Monitoring template import 统一使用 `CONFIG_ROOT`。
- Prometheus job suffix 与 cluster identity 解耦，支持 `metadata.job_suffix` 并保留 code fallback。
- 修正 unified exporter 导入生成的 job monitoring 模板 contract。
- Prometheus datasource 绑定新 cluster 后自动初始化 unified exporter 通用监控。
- 正式部署 CONFIG_ROOT 支持持久化写入和升级保留运行期配置。

## v1.0.12 - 2026-09-29

### Fixed

- 恢复公开版原有的数据存储管理页面、API 和数据归档配置能力；该通用功能不再因公开版基线缺失而落到“不支持”页面。
