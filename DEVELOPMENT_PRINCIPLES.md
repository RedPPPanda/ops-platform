# Development Principles

## Core Rule

The platform provides mechanisms. Business monitoring content is assembled by configuration.

Always prefer configuration-driven behavior over hardcoded business logic:

- Do not hardcode cluster names, metric names, PromQL, field labels, table columns, tooltip text, health rules, thresholds, or scheduler defaults in page or API code.
- Put reusable business semantics into platform variables.
- Put page layout, block order, table pagination, display mode, and binding scope into monitoring templates and bindings.
- Put deploy-specific defaults into files under `configs/`.
- Code should load, validate, normalize, cache, execute, and render configured content. It should not silently invent business content.
- If a new feature needs business-specific data, first ask which configuration object should own it. Add a new configurable mechanism only when the existing ones cannot express the requirement.
- When migrating old logic, do not keep parallel hardcoded fallback behavior once the config-driven path works.

## Current Ownership Split

- `configs/platform-variables/variable-patches.json`: platform variable definitions and business semantics.
- `configs/monitoring-templates/*.json`: reusable monitoring page blocks and display structure.
- `configs/scheduled-tasks/defaults.json`: configured default scheduler tasks.
- `MetricTemplate` / `MetricTemplateBinding`: where configured monitoring blocks are shown.
- `PlatformVariable`: what a metric or derived business value means and how it is queried, extracted, transformed, displayed, cached, and reused.

## Review Checklist

Before adding or changing code, check:

- Could this value differ between clusters, exporters, schedulers, filesystems, or deployments?
- Could an operator reasonably want to rename, hide, reorder, tune, or replace it?
- Is it a metric query, field mapping, health rule, threshold, display label, tooltip, table column, or default task config?

If the answer is yes, it should normally be configuration, not source code.
