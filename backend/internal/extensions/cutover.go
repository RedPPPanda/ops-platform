package extensions

// Cutover phases are persisted with the extension binding, not inferred from
// a task's last run. They make a handover auditable and prevent a partially
// switched state/notification owner from looking like a normal execution
// mode.
const (
	CutoverPhaseLegacyActive                        = "LEGACY_ACTIVE"
	CutoverPhaseBootstrapApplied                    = "BOOTSTRAP_APPLIED"
	CutoverPhaseExtensionStateActiveNotificationDry = "EXTENSION_STATE_ACTIVE_NOTIFICATION_DRY_RUN"
	CutoverPhaseExtensionFullActive                 = "EXTENSION_FULL_ACTIVE"
	CutoverPhaseRollbackReconciling                 = "ROLLBACK_RECONCILING"
)

const (
	CutoverOwnerLegacy    = "legacy"
	CutoverOwnerExtension = "extension"

	CutoverNotificationLegacy = "legacy"
	CutoverNotificationDryRun = "dry_run"
	CutoverNotificationActive = "active"
)
