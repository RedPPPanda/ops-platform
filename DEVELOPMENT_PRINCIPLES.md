# Development Principles

## Core Rule

The platform provides mechanisms. Business monitoring content is assembled by configuration.

Always prefer configuration-driven behavior over hardcoded business logic:

- Do not hardcode cluster names, metric names, PromQL, field labels, table columns, tooltip text, health rules, thresholds, or scheduler defaults in page or API code.
- Put reusable business semantics into platform variables.
- Put page layout, block order, table pagination, display mode, and binding scope into monitoring templates and bindings.
- Put deploy-specific defaults into files under `configs/`.
- When default variables, templates, rules, mappings, labels, or scheduler behavior need to change, update the relevant configuration file first. Do not add one-off API endpoints, command-line migrations, startup rewrites, or hardcoded compatibility code just to patch existing data.
- Code should load, validate, normalize, cache, execute, and render configured content. It should not silently invent business content.
- If a new feature needs business-specific data, first ask which configuration object should own it. Add a new configurable mechanism only when the existing ones cannot express the requirement.
- When migrating old logic, do not keep parallel hardcoded fallback behavior once the config-driven path works.

## Configuration Change Policy

Normal platform operation should require only the frontend, backend, and database. Avoid introducing extra operational steps for ordinary deployments.

- Prefer changing versioned files under `configs/` over adding migration-only code.
- Do not create a backend API, CLI command, scheduled task, or startup hook whose only purpose is to repair a one-time local data shape.
- If existing default content is wrong, correct the default content file. The code may validate and reject invalid content, but it should not secretly rewrite business content on startup.
- If a schema change is unavoidable, it should be a durable product mechanism with clear ownership and documentation, not a temporary path tailored to one environment.

## Platform Variable Direction

Platform variables must be managed as a full lifecycle, not as raw JSON snippets exposed to ordinary users.

- A user creates a variable by defining what it means, where it comes from, how samples are extracted or transformed, how it is identified, and where it can be referenced.
- PromQL, labels, extracted values, object identity, dimensions, transforms, display usage, cache policy, and alert usage are parts of the variable lifecycle.
- JSON/YAML is only the serialized advanced form for import, export, review, migration, and debugging. It must not become the primary product interaction.
- Avoid designing screens where users must understand internal fields like `display_section`, `field`, or `formatter` before they can safely create a variable.
- Prefer guided flows based on sample data: run a query, show returned labels/value/timestamp, let the user map them into variable identity, dimensions, value, and usage.
- Existing fields such as `source_type` and `config` are implementation storage details until the lifecycle model is fully normalized. New work should move toward lifecycle concepts: `identity`, `source`, `extract`, `transform`, `dimensions`, `relations`, `usage`, `display`, and `cache`.
- Job monitoring is a key migration target. The preceding redesign record is retained as `docs/archive/2026-07/HISTORICAL-platform-variable-job-monitoring-redesign-2026-07.md`; use it only for migration context before changing job monitoring variables, query variables, aggregation rules, derived fields, or job monitoring template configuration.

## Current Ownership Split

- `configs/platform-variables/variable-patches.json`: platform variable definitions and business semantics.
- `configs/monitoring-templates/*.json`: reusable monitoring page blocks and display structure.
- `configs/scheduled-tasks/*.json`: configured scheduler tasks and retention policy.
- `MetricTemplate` / `MetricTemplateBinding`: where configured monitoring blocks are shown.
- `PlatformVariable`: what a metric or derived business value means and how it is queried, extracted, transformed, displayed, cached, and reused.

## Data Product Contract

Every logical value must have an explicit data contract before it is consumed by a page, alert, report, or scheduled task.

- One logical value has exactly one authoritative key and one persistent writer. Compatibility aliases may reference that key, but must be `cache_only` and must not write their own latest or history copies.
- Prometheus is an upstream collection source. Scheduled collectors may query it; ordinary product pages, alerts, and reports consume the database read model. Redis may cache a response, but it is never an independent source of truth.
- Do not combine database values and live Prometheus values in one response. Missing or stale database samples must be exposed as `no_data` or a degraded source, not silently replaced.
- Current membership, latest value, event history, and time-series history are separate semantics. A latest-value row must not be used to infer that an object still exists; disappearance must not be used to infer that an action succeeded.
- Limits used for pagination or presentation must never limit collection, archiving, or alert evaluation. A bounded complete-snapshot operation must fail explicitly when the bound is exceeded; it must not persist or evaluate a truncated prefix.
- A collector must read its upstream and write its projection. It must never read the projection it is responsible for writing, because that creates self-refreshing stale data.
- A metric suffix is not a data type contract. Before applying `rate`/`increase`, verify from sampled values that the series is monotonic across ordinary object lifecycle changes; a decreasing cumulative gauge must use gauge-safe derivation and must be tested across process/job disappearance.
- Failure and incompleteness fail closed: do not clear alerts, overwrite fresh projections, or publish partial snapshots when an authoritative read fails or is known to be incomplete.
- A new persistent table, field, metric key, or serialized format requires a named owner, authoritative source, identity/uniqueness rule, retention rule, cleanup path, consumers, and migration plan. If an existing contract can represent the data, reuse it instead.
- Each consumer must reference the authoritative variable key. Identical active queries with independent history policies require an explicit documented reason and review.

These rules must be backed by tests or configuration diagnostics when mechanically checkable; documentation alone is not considered enforcement.

## Review Checklist

Before adding or changing code, check:

- Could this value differ between clusters, exporters, schedulers, filesystems, or deployments?
- Could an operator reasonably want to rename, hide, reorder, tune, or replace it?
- Is it a metric query, field mapping, health rule, threshold, display label, tooltip, table column, or default task config?

If the answer is yes, it should normally be configuration, not source code.
