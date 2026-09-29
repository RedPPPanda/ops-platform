package runtime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	JobHealthCutoverExtensionKey = "job-health-alert"
	JobHealthBootstrapVersion    = "job-health-state-bootstrap-v1"
	jobHealthObjectType          = "slurm_job"

	JobHealthNotificationProvenanceConfirmedSent    = "confirmed_sent"
	JobHealthNotificationProvenanceConfirmedNotSent = "confirmed_not_sent"
	JobHealthNotificationProvenanceUnknown          = "unknown"
)

// ValidateExtensionCutoverOwnership is called immediately before an
// extension evaluation. An absent control row preserves compatibility for
// extensions that have not opted into the cutover workflow yet; once a
// bootstrap record exists, the persisted owner becomes a hard fence.
func ValidateExtensionCutoverOwnership(ctx context.Context, db *gorm.DB, extensionKey string, mode extensions.ExecutionMode) error {
	return ValidateExtensionCutoverExecution(ctx, db, extensionKey, mode, false)
}

// ValidateExtensionCutoverExecution is the execution fence used by the
// scheduler. Stage A may run only with notification dry-run enabled; this
// closes the otherwise unsafe window in which a task config could be changed
// to active delivery before the durable cutover phase was committed.
func ValidateExtensionCutoverExecution(ctx context.Context, db *gorm.DB, extensionKey string, mode extensions.ExecutionMode, notificationDryRun bool) error {
	extensionKey = strings.TrimSpace(extensionKey)
	if extensionKey == "" || mode == extensions.ExecutionModeShadow {
		return nil
	}
	if db == nil {
		if extensionKey == JobHealthCutoverExtensionKey && mode == extensions.ExecutionModeActive {
			return fmt.Errorf("extension %s active execution requires a durable cutover owner", extensionKey)
		}
		return nil
	}
	var control models.ExtensionCutover
	err := db.WithContext(ctx).Where("extension_key = ?", extensionKey).First(&control).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if extensionKey == JobHealthCutoverExtensionKey && mode == extensions.ExecutionModeActive {
			return fmt.Errorf("extension %s active execution requires a completed state bootstrap and owner claim", extensionKey)
		}
		return nil
	}
	if err != nil {
		return err
	}
	return validateCutoverOwnershipRecord(control, true, mode, notificationDryRun, extensionKey)
}

func validateCutoverOwnershipRecord(control models.ExtensionCutover, found bool, mode extensions.ExecutionMode, notificationDryRun bool, extensionKey string) error {
	if mode == extensions.ExecutionModeShadow {
		return nil
	}
	if !found {
		if extensionKey == JobHealthCutoverExtensionKey && mode == extensions.ExecutionModeActive {
			return fmt.Errorf("extension %s active execution requires a completed state bootstrap and owner claim", extensionKey)
		}
		return nil
	}
	switch mode {
	case extensions.ExecutionModeLegacy:
		if control.StateOwner == extensions.CutoverOwnerExtension {
			return fmt.Errorf("extension %s is owned by extension runtime during cutover phase %s", extensionKey, control.Phase)
		}
	case extensions.ExecutionModeActive:
		if control.StateOwner != extensions.CutoverOwnerExtension {
			return fmt.Errorf("extension %s has no extension state ownership claim", extensionKey)
		}
		if control.Phase != extensions.CutoverPhaseExtensionStateActiveNotificationDry && control.Phase != extensions.CutoverPhaseExtensionFullActive {
			return fmt.Errorf("extension %s active claim is not in an executable phase: %s", extensionKey, control.Phase)
		}
		if control.Phase == extensions.CutoverPhaseExtensionStateActiveNotificationDry && !notificationDryRun {
			return fmt.Errorf("extension %s notification delivery is not enabled in State-only cutover phase", extensionKey)
		}
	}
	return nil
}

// CutoverControl returns the current durable ownership/phase record. It is a
// diagnostic helper and never infers ownership from a scheduled task mode.
func CutoverControl(ctx context.Context, db *gorm.DB, extensionKey string) (models.ExtensionCutover, bool, error) {
	if db == nil {
		return models.ExtensionCutover{}, false, fmt.Errorf("cutover database is required")
	}
	var control models.ExtensionCutover
	err := db.WithContext(ctx).Where("extension_key = ?", strings.TrimSpace(extensionKey)).First(&control).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return models.ExtensionCutover{}, false, nil
	}
	if err != nil {
		return models.ExtensionCutover{}, false, err
	}
	return control, true, nil
}

// JobHealthLegacyStateMapping is the auditable, field-level mapping used by
// bootstrap dry-run. It intentionally keeps event/state timestamps separate
// from notification timestamps: AlertEvent.LastFiredAt is not a delivery
// timestamp.
type JobHealthLegacyStateMapping struct {
	ExtensionKey                 string       `json:"extension_key"`
	RuleKey                      string       `json:"rule_key"`
	ClusterID                    uint         `json:"cluster_id"`
	ClusterCode                  string       `json:"cluster_code"`
	ObjectType                   string       `json:"object_type"`
	DisplayJobID                 string       `json:"display_job_id"`
	InternalJobID                string       `json:"internal_job_id,omitempty"`
	ObjectKey                    string       `json:"object_key"`
	LegacyState                  string       `json:"legacy_state"`
	ProjectedState               string       `json:"projected_extension_state"`
	LegacyAlertEventID           uint         `json:"legacy_alert_event_id,omitempty"`
	LegacyAlertRuleStateID       uint         `json:"legacy_alert_rule_state_id,omitempty"`
	LegacyFingerprint            string       `json:"legacy_fingerprint,omitempty"`
	LegacyStateReference         string       `json:"legacy_state_reference"`
	LegacyEventStatus            string       `json:"legacy_event_status,omitempty"`
	LastMatchedAt                *time.Time   `json:"last_matched_at,omitempty"`
	LegacyPendingSince           *time.Time   `json:"legacy_pending_since,omitempty"`
	LegacyFirstMatchedAt         *time.Time   `json:"legacy_first_matched_at,omitempty"`
	LegacyLastEvaluatedAt        *time.Time   `json:"legacy_last_evaluated_at,omitempty"`
	LegacyFiredAt                *time.Time   `json:"legacy_fired_at,omitempty"`
	LegacyRuleStateResolvedAt    *time.Time   `json:"legacy_rule_state_resolved_at,omitempty"`
	LegacyLastFiredAt            *time.Time   `json:"legacy_last_fired_at,omitempty"`
	LegacyResolvedAt             *time.Time   `json:"legacy_resolved_at,omitempty"`
	LastNotificationAt           *time.Time   `json:"last_notification_at,omitempty"`
	CooldownUntil                *time.Time   `json:"cooldown_until,omitempty"`
	PendingRetryAt               *time.Time   `json:"pending_retry_at,omitempty"`
	PendingRetry                 bool         `json:"pending_retry"`
	CooldownSeconds              int64        `json:"cooldown_seconds"`
	NotificationSequence         int64        `json:"notification_sequence"`
	LegacyDedupKey               string       `json:"legacy_dedup_key"`
	ExtensionStateKey            string       `json:"extension_state_key"`
	LegacyNotificationAllowed    bool         `json:"legacy_notification_allowed"`
	ProjectedNotificationOK      bool         `json:"projected_notification_eligible"`
	NotificationProvenance       string       `json:"notification_provenance"`
	NotificationProvenanceReason string       `json:"notification_provenance_reason,omitempty"`
	NotificationEvidence         models.JSONB `json:"notification_evidence,omitempty"`
	LegacyStateEvidenceConflict  string       `json:"legacy_state_evidence_conflict,omitempty"`
	Ambiguities                  []string     `json:"ambiguities,omitempty"`
}

type JobHealthBootstrapReport struct {
	ExtensionKey                         string                        `json:"extension_key"`
	BootstrapVersion                     string                        `json:"bootstrap_version"`
	StateGeneration                      string                        `json:"state_generation,omitempty"`
	BaselineHash                         string                        `json:"baseline_hash,omitempty"`
	GeneratedAt                          time.Time                     `json:"generated_at"`
	CutoverID                            string                        `json:"cutover_id"`
	LegacyActiveCount                    int                           `json:"legacy_active_count"`
	LegacyResolvedCount                  int                           `json:"legacy_resolved_count"`
	LegacyCooldownCount                  int                           `json:"legacy_cooldown_count"`
	LegacyPendingRetryCount              int                           `json:"legacy_pending_retry_count"`
	CooldownSeconds                      int64                         `json:"cooldown_seconds"`
	ProjectedActiveCount                 int                           `json:"projected_active_count"`
	ProjectedResolvedCount               int                           `json:"projected_resolved_count"`
	ProjectedCooldownCount               int                           `json:"projected_cooldown_count"`
	MappedObjectCount                    int                           `json:"mapped_object_count"`
	AppliedObjectCount                   int                           `json:"applied_object_count"`
	IdempotentObjectCount                int                           `json:"idempotent_object_count"`
	ExistingStateCount                   int                           `json:"existing_state_count"`
	AdoptableExistingStateCount          int                           `json:"adoptable_existing_state_count"`
	AdoptedExistingStateCount            int                           `json:"adopted_existing_state_count"`
	ExistingStateConflictCount           int                           `json:"existing_state_conflict_count"`
	ExistingStateConflicts               []models.JSONB                `json:"existing_state_conflicts,omitempty"`
	IdentityMismatchCount                int                           `json:"identity_mismatch_count"`
	StateMismatchCount                   int                           `json:"state_mismatch_count"`
	LegacyStateEvidenceConflictCount     int                           `json:"legacy_state_evidence_conflict_count"`
	LegacyStateEvidenceConflicts         []models.JSONB                `json:"legacy_state_evidence_conflicts,omitempty"`
	CooldownMismatchCount                int                           `json:"cooldown_mismatch_count"`
	DedupMismatchCount                   int                           `json:"dedup_mismatch_count"`
	UnmappedObjects                      []models.JSONB                `json:"unmapped_objects,omitempty"`
	UnexpectedNotificationEligible       int                           `json:"unexpected_notification_eligible"`
	ActiveConfirmedSentCount             int                           `json:"active_confirmed_sent_count"`
	ActiveConfirmedNotSentCount          int                           `json:"active_confirmed_not_sent_count"`
	ActiveUnknownProvenanceCount         int                           `json:"active_unknown_notification_provenance_count"`
	UnknownNotificationProvenanceObjects []models.JSONB                `json:"unknown_notification_provenance_objects,omitempty"`
	Mappings                             []JobHealthLegacyStateMapping `json:"mappings"`
	ApplyBlocked                         bool                          `json:"apply_blocked"`
	ApplyError                           string                        `json:"apply_error,omitempty"`
}

type jobHealthLegacyCandidate struct {
	rule  models.AlertRule
	event *models.AlertEvent
	state *models.AlertRuleState
	key   string
}

// classifyJobHealthNotificationProvenance deliberately uses delivery evidence
// rather than LastNotificationAt alone. A firing event without a successful
// delivery row is not proof that a notification was never sent: the old
// workflow may have been interrupted before its outcome was persisted.
// Unknown is therefore a first-class migration risk state.
func classifyJobHealthNotificationProvenance(rows []models.AlertNotificationDelivery, cooldownPresent bool, pending bool) (string, string, models.JSONB) {
	evidence := models.JSONB{
		"delivery_rows":           len(rows),
		"cooldown_record_present": cooldownPresent,
		"pending_workflow":        pending,
	}
	if cooldownPresent {
		// The legacy workflow only persists AutomationNotificationCooldown after
		// a successful delivery. This is an indirect but durable success proof.
		evidence["source"] = "durable_cooldown"
		return JobHealthNotificationProvenanceConfirmedSent, "durable_cooldown_after_successful_delivery", evidence
	}
	if pending {
		evidence["source"] = "pending_workflow"
		return JobHealthNotificationProvenanceUnknown, "notification_workflow_not_terminal", evidence
	}
	if len(rows) == 0 {
		evidence["source"] = "no_delivery_or_workflow_evidence"
		return JobHealthNotificationProvenanceUnknown, "no_success_delivery_or_terminal_attempt_evidence", evidence
	}

	hasSuccess := false
	hasInFlight := false
	successCount := 0
	inFlightCount := 0
	terminalFailureCount := 0
	terminalNonSuccessCount := 0
	unknownStatusCount := 0
	for _, row := range rows {
		status := strings.ToLower(strings.TrimSpace(row.Status))
		switch status {
		case "success":
			hasSuccess = true
			successCount++
		case "pending", "processing", "in_flight", "queued":
			hasInFlight = true
			inFlightCount++
		case "failed", "error":
			terminalFailureCount++
		case "":
			// An attempt row without a terminal status is not proof that the
			// message was not sent. Keep provenance unknown until the legacy
			// workflow has a terminal outcome.
			unknownStatusCount++
		default:
			terminalNonSuccessCount++
		}
	}
	evidence["successful_delivery_count"] = successCount
	evidence["in_flight_delivery_count"] = inFlightCount
	evidence["terminal_failure_count"] = terminalFailureCount
	evidence["terminal_non_success_count"] = terminalNonSuccessCount
	evidence["unknown_status_count"] = unknownStatusCount
	if hasSuccess {
		return JobHealthNotificationProvenanceConfirmedSent, "successful_legacy_delivery", evidence
	}
	if hasInFlight {
		return JobHealthNotificationProvenanceUnknown, "legacy_delivery_not_terminal", evidence
	}
	if unknownStatusCount > 0 {
		return JobHealthNotificationProvenanceUnknown, "legacy_delivery_status_missing", evidence
	}
	if terminalFailureCount+terminalNonSuccessCount == len(rows) {
		// A terminal failed/skipped attempt proves only that no successful
		// delivery exists in the recorded attempts; it does not create a new
		// notification eligibility rule.
		return JobHealthNotificationProvenanceConfirmedNotSent, "terminal_legacy_attempt_without_success", evidence
	}
	return JobHealthNotificationProvenanceUnknown, "conflicting_legacy_delivery_evidence", evidence
}

type jobHealthIdentityWithCluster struct {
	ClusterID uint
	jobmonitoring.JobIdentity
}

// BuildJobHealthBootstrapReport reads only the legacy read/state tables and
// produces the exact extension state that would be bootstrapped. It does not
// write extension_states, change a scheduled task, or create a notification.
func BuildJobHealthBootstrapReport(ctx context.Context, db *gorm.DB, config models.JSONB, now time.Time) (JobHealthBootstrapReport, error) {
	if db == nil {
		return JobHealthBootstrapReport{}, fmt.Errorf("job health bootstrap database is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	report := JobHealthBootstrapReport{
		ExtensionKey:     JobHealthCutoverExtensionKey,
		BootstrapVersion: JobHealthBootstrapVersion,
		GeneratedAt:      now,
		CutoverID:        newCutoverID(now),
		Mappings:         []JobHealthLegacyStateMapping{},
		UnmappedObjects:  []models.JSONB{},
	}

	ruleKeys := jobHealthBootstrapRuleKeys(config)
	var rules []models.AlertRule
	if err := db.WithContext(ctx).Where("key IN ? OR definition_key IN ?", ruleKeys, ruleKeys).Find(&rules).Error; err != nil {
		return report, err
	}
	if len(rules) == 0 {
		return report, nil
	}
	ruleByID := make(map[uint]models.AlertRule, len(rules))
	ruleIDs := make([]uint, 0, len(rules))
	for _, rule := range rules {
		ruleByID[rule.ID] = rule
		ruleIDs = append(ruleIDs, rule.ID)
	}

	var events []models.AlertEvent
	if err := db.WithContext(ctx).Where("alert_rule_id IN ?", ruleIDs).Find(&events).Error; err != nil {
		return report, err
	}
	var states []models.AlertRuleState
	if err := db.WithContext(ctx).Where("alert_rule_id IN ?", ruleIDs).Find(&states).Error; err != nil {
		return report, err
	}
	var clusters []models.Cluster
	if err := db.WithContext(ctx).Find(&clusters).Error; err != nil {
		return report, err
	}
	clusterCodes := make(map[uint]string, len(clusters))
	for _, cluster := range clusters {
		clusterCodes[cluster.ID] = strings.TrimSpace(cluster.Code)
	}

	byKey := map[string]*jobHealthLegacyCandidate{}
	for index := range events {
		event := &events[index]
		rule, ok := ruleByID[event.AlertRuleID]
		if !ok {
			continue
		}
		identity := legacyJobIdentity(event.ClusterID, event.Labels, event.Hostname)
		key := jobHealthCutoverObjectKey(event.ClusterID, rule, identity.DisplayJobID)
		if key == "" {
			report.UnmappedObjects = append(report.UnmappedObjects, models.JSONB{"reason": "identity_missing", "alert_event_id": event.ID, "cluster_id": event.ClusterID, "rule_id": event.AlertRuleID})
			report.IdentityMismatchCount++
			continue
		}
		candidate := byKey[key]
		if candidate == nil {
			candidate = &jobHealthLegacyCandidate{rule: rule, key: key}
			byKey[key] = candidate
		}
		if candidate.event == nil || event.UpdatedAt.After(candidate.event.UpdatedAt) || candidate.event.ID == 0 {
			candidate.event = event
		}
	}
	for index := range states {
		state := &states[index]
		rule, ok := ruleByID[state.AlertRuleID]
		if !ok {
			continue
		}
		identity := legacyJobIdentity(pointerUintValue(state.ClusterID), state.Labels, state.SubjectKey)
		clusterID := pointerUintValue(state.ClusterID)
		key := jobHealthCutoverObjectKey(clusterID, rule, identity.DisplayJobID)
		if key == "" {
			report.UnmappedObjects = append(report.UnmappedObjects, models.JSONB{"reason": "identity_missing", "alert_rule_state_id": state.ID, "cluster_id": clusterID, "rule_id": state.AlertRuleID})
			report.IdentityMismatchCount++
			continue
		}
		candidate := byKey[key]
		if candidate == nil {
			candidate = &jobHealthLegacyCandidate{rule: rule, key: key}
			byKey[key] = candidate
		}
		if candidate.state == nil || state.UpdatedAt.After(candidate.state.UpdatedAt) || candidate.state.ID == 0 {
			candidate.state = state
		}
	}

	ordered := make([]*jobHealthLegacyCandidate, 0, len(byKey))
	for _, candidate := range byKey {
		ordered = append(ordered, candidate)
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].key < ordered[j].key })

	legacyDedupKeys := make([]string, 0, len(ordered))
	for _, candidate := range ordered {
		identity := candidateIdentity(candidate)
		clusterCode := clusterCodes[identity.ClusterID]
		if clusterCode == "" {
			clusterCode = fmt.Sprintf("cluster-%d", identity.ClusterID)
		}
		legacyDedupKeys = append(legacyDedupKeys, jobHealthLegacyDedupKey(clusterCode, identity.DisplayJobID, ruleKey(candidate.rule)))
	}

	cooldowns := map[string]models.AutomationNotificationCooldown{}
	if len(legacyDedupKeys) > 0 {
		var rows []models.AutomationNotificationCooldown
		if err := db.WithContext(ctx).Where("cooldown_key IN ?", legacyDedupKeys).Find(&rows).Error; err != nil {
			return report, err
		}
		for _, row := range rows {
			cooldowns[row.CooldownKey] = row
		}
	}
	deliveries := map[string][]models.AlertNotificationDelivery{}
	if len(legacyDedupKeys) > 0 {
		var rows []models.AlertNotificationDelivery
		if err := db.WithContext(ctx).Where("fingerprint IN ?", legacyDedupKeys).Order("COALESCE(sent_at, created_at) ASC, id ASC").Find(&rows).Error; err != nil {
			return report, err
		}
		for _, row := range rows {
			deliveries[row.Fingerprint] = append(deliveries[row.Fingerprint], row)
		}
	}
	pendingRuns, err := loadPendingJobHealthRuns(ctx, db)
	if err != nil {
		return report, err
	}
	cooldown := jobHealthBootstrapCooldown(config)
	report.CooldownSeconds = int64(cooldown / time.Second)
	for _, candidate := range ordered {
		mapping := buildJobHealthStateMapping(candidate, clusterCodes, cooldowns, deliveries, pendingRuns, now, cooldown)
		report.Mappings = append(report.Mappings, mapping)
		report.MappedObjectCount++
		if mapping.LegacyState == "firing" {
			report.LegacyActiveCount++
			report.ProjectedActiveCount++
		} else {
			report.LegacyResolvedCount++
			report.ProjectedResolvedCount++
		}
		if mapping.CooldownUntil != nil && mapping.CooldownUntil.After(now) {
			report.LegacyCooldownCount++
			report.ProjectedCooldownCount++
		}
		if mapping.PendingRetry {
			report.LegacyPendingRetryCount++
		}
		if mapping.LegacyNotificationAllowed != mapping.ProjectedNotificationOK {
			report.CooldownMismatchCount++
		}
		if mapping.LegacyState == "firing" {
			switch mapping.NotificationProvenance {
			case JobHealthNotificationProvenanceConfirmedSent:
				report.ActiveConfirmedSentCount++
			case JobHealthNotificationProvenanceConfirmedNotSent:
				report.ActiveConfirmedNotSentCount++
			default:
				report.ActiveUnknownProvenanceCount++
				if len(report.UnknownNotificationProvenanceObjects) < 100 {
					report.UnknownNotificationProvenanceObjects = append(report.UnknownNotificationProvenanceObjects, models.JSONB{
						"cluster":        mapping.ClusterCode,
						"cluster_id":     mapping.ClusterID,
						"display_job_id": mapping.DisplayJobID,
						"rule_key":       mapping.RuleKey,
						"reason":         mapping.NotificationProvenanceReason,
						"evidence":       mapping.NotificationEvidence,
					})
				}
			}
		}
		if mapping.LegacyDedupKey == "" {
			report.DedupMismatchCount++
		}
		if mapping.LegacyStateEvidenceConflict != "" {
			report.LegacyStateEvidenceConflictCount++
			if len(report.LegacyStateEvidenceConflicts) < 100 {
				report.LegacyStateEvidenceConflicts = append(report.LegacyStateEvidenceConflicts, models.JSONB{
					"cluster":          mapping.ClusterCode,
					"display_job_id":   mapping.DisplayJobID,
					"event_id":         mapping.LegacyAlertEventID,
					"rule_state_id":    mapping.LegacyAlertRuleStateID,
					"event_status":     mapping.LegacyEventStatus,
					"conflict":         mapping.LegacyStateEvidenceConflict,
					"mapped_state":     mapping.LegacyState,
					"mapped_reference": mapping.LegacyStateReference,
				})
			}
		}
		if len(mapping.Ambiguities) > 0 {
			report.StateMismatchCount++
		}
	}
	report.BaselineHash, report.StateGeneration = jobHealthBaselineGeneration(report.Mappings)
	if err := annotateExistingJobHealthStates(ctx, db, &report); err != nil {
		return report, err
	}
	return report, nil
}

// ApplyJobHealthBootstrap writes only the canonical extension state rows. It
// refuses a report containing an unmapped/ambiguous object and is idempotent:
// an already bootstrapped row with the same legacy reference is left intact.
func ApplyJobHealthBootstrap(ctx context.Context, db *gorm.DB, report JobHealthBootstrapReport, now time.Time) (JobHealthBootstrapReport, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if len(report.UnmappedObjects) > 0 || report.IdentityMismatchCount > 0 || report.StateMismatchCount > 0 || report.CooldownMismatchCount > 0 || report.DedupMismatchCount > 0 || report.LegacyPendingRetryCount > 0 || report.ExistingStateConflictCount > 0 {
		report.ApplyBlocked = true
		report.ApplyError = "bootstrap contains unmapped, ambiguous, pending legacy state, or non-adoptable extension state"
		return report, fmt.Errorf("job health bootstrap is blocked: %s", report.ApplyError)
	}
	if db == nil {
		return report, fmt.Errorf("job health bootstrap database is required")
	}
	if report.CutoverID == "" {
		report.CutoverID = newCutoverID(now)
	}
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, mapping := range report.Mappings {
			key := extensions.StateKey{ExtensionKey: JobHealthCutoverExtensionKey, RuleKey: mapping.RuleKey, ClusterID: mapping.ClusterID, ObjectType: jobHealthObjectType, ObjectKey: mapping.DisplayJobID}
			if err := key.Validate(); err != nil {
				return err
			}
			stateKey := canonicalStateKey(key)
			var existing models.ExtensionState
			err := tx.Where("state_key = ?", stateKey).First(&existing).Error
			if err == nil {
				if bootstrapStateMatches(existing, mapping) {
					changed, refreshErr := refreshBootstrapNotificationMetadata(&existing, mapping)
					if refreshErr != nil {
						return refreshErr
					}
					if changed {
						if err := tx.Save(&existing).Error; err != nil {
							return err
						}
					}
					report.IdempotentObjectCount++
					continue
				}
				if !adoptablePreBootstrapState(existing, mapping, report.CutoverID) {
					return fmt.Errorf("extension state %s exists and is not the same bootstrap baseline", mapping.DisplayJobID)
				}
				if err := adoptPreBootstrapState(&existing, mapping, report.CutoverID, now); err != nil {
					return err
				}
				if err := tx.Save(&existing).Error; err != nil {
					return err
				}
				report.AdoptedExistingStateCount++
				continue
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			data := bootstrapStateDataWithGeneration(mapping, report.CutoverID, now, report.StateGeneration, report.BaselineHash)
			row := models.ExtensionState{
				StateKey: stateKey, ExtensionKey: key.ExtensionKey, RuleKey: key.RuleKey, ClusterID: key.ClusterID,
				ObjectType: key.ObjectType, ObjectKey: key.ObjectKey, SchemaVersion: 1,
				NotificationSequence: mapping.NotificationSequence, Data: data,
				LastObservedAt: mapping.LastMatchedAt, LastNotificationAt: mapping.LastNotificationAt,
				NextRetryAt: mapping.PendingRetryAt,
			}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
				return err
			}
			report.AppliedObjectCount++
		}
		return nil
	})
	if err != nil {
		report.ApplyBlocked = true
		report.ApplyError = err.Error()
		return report, err
	}
	return report, nil
}

// JobHealthRebaseObjectDelta explains why a new bootstrap generation differs
// from the frozen/current extension generation. It is intentionally compact:
// the full legacy mapping remains in the bootstrap snapshot and audit event.
type JobHealthRebaseObjectDelta struct {
	ObjectKey     string   `json:"object_key"`
	ClusterID     uint     `json:"cluster_id"`
	StateKey      string   `json:"state_key"`
	Change        string   `json:"change"`
	OldState      string   `json:"old_state,omitempty"`
	NewState      string   `json:"new_state,omitempty"`
	ChangedFields []string `json:"changed_fields,omitempty"`
}

// JobHealthRebaseReport is a read-only projection of a new state generation.
// Rebase never mutates AlertEvent/AlertRuleState or the legacy task; it only
// prepares a replacement Extension State namespace after the old rows have
// been archived transactionally.
type JobHealthRebaseReport struct {
	ExtensionKey                  string                       `json:"extension_key"`
	CurrentCutoverID              string                       `json:"current_cutover_id,omitempty"`
	ProjectedCutoverID            string                       `json:"projected_cutover_id"`
	OldGeneration                 string                       `json:"old_generation,omitempty"`
	ProjectedGeneration           string                       `json:"projected_generation"`
	BaselineHash                  string                       `json:"baseline_hash"`
	GeneratedAt                   time.Time                    `json:"generated_at"`
	CurrentLegacyObjectCount      int                          `json:"current_legacy_object_count"`
	ExistingFrozenStateCount      int                          `json:"existing_frozen_state_count"`
	ExistingStateCount            int                          `json:"existing_state_count"`
	UnchangedCount                int                          `json:"unchanged_count"`
	ChangedCount                  int                          `json:"changed_count"`
	NewCount                      int                          `json:"new_count"`
	RemovedCount                  int                          `json:"removed_count"`
	ActiveCount                   int                          `json:"active_count"`
	ResolvedCount                 int                          `json:"resolved_count"`
	CooldownCount                 int                          `json:"cooldown_count"`
	DedupChanges                  int                          `json:"dedup_changes"`
	NotificationProvenanceChanges int                          `json:"notification_provenance_changes"`
	ChangedObjects                []JobHealthRebaseObjectDelta `json:"changed_objects,omitempty"`
	NewObjects                    []JobHealthRebaseObjectDelta `json:"new_objects,omitempty"`
	RemovedObjects                []JobHealthRebaseObjectDelta `json:"removed_objects,omitempty"`
	Conflicts                     []models.JSONB               `json:"conflicts,omitempty"`
	PendingClaimCount             int64                        `json:"pending_claim_count"`
	PendingRetryCount             int64                        `json:"pending_retry_count"`
	AlreadyApplied                bool                         `json:"already_applied"`
	ApplyBlocked                  bool                         `json:"apply_blocked"`
	ApplyError                    string                       `json:"apply_error,omitempty"`
	Bootstrap                     JobHealthBootstrapReport     `json:"bootstrap"`
}

// BuildJobHealthRebaseReport compares the current Legacy baseline with the
// active/frozen extension rows. It never changes either side.
func BuildJobHealthRebaseReport(ctx context.Context, db *gorm.DB, config models.JSONB, now time.Time) (JobHealthRebaseReport, error) {
	if db == nil {
		return JobHealthRebaseReport{}, fmt.Errorf("job health rebase database is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	bootstrap, err := BuildJobHealthBootstrapReport(ctx, db, config, now)
	if err != nil {
		return JobHealthRebaseReport{}, err
	}
	report := JobHealthRebaseReport{
		ExtensionKey:             JobHealthCutoverExtensionKey,
		GeneratedAt:              now,
		ProjectedGeneration:      bootstrap.StateGeneration,
		BaselineHash:             bootstrap.BaselineHash,
		CurrentLegacyObjectCount: bootstrap.MappedObjectCount,
		Bootstrap:                bootstrap,
		ChangedObjects:           []JobHealthRebaseObjectDelta{},
		NewObjects:               []JobHealthRebaseObjectDelta{},
		RemovedObjects:           []JobHealthRebaseObjectDelta{},
		Conflicts:                []models.JSONB{},
	}
	if report.ProjectedGeneration == "" {
		return report, fmt.Errorf("job health baseline generation could not be calculated")
	}
	report.ProjectedCutoverID = "rebase-" + strings.TrimPrefix(report.ProjectedGeneration, "job-health-generation-")

	var control models.ExtensionCutover
	if err := db.WithContext(ctx).Where("extension_key = ?", JobHealthCutoverExtensionKey).First(&control).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			report.ApplyBlocked = true
			report.ApplyError = "job health cutover control is not initialized"
			return report, nil
		}
		return report, err
	}
	report.CurrentCutoverID = control.CutoverID
	report.OldGeneration = strings.TrimSpace(control.StateGeneration)
	if report.OldGeneration == "" {
		report.OldGeneration = "legacy-frozen-unknown"
	}
	if control.StateOwner != extensions.CutoverOwnerLegacy || control.Phase != extensions.CutoverPhaseLegacyActive {
		report.ApplyBlocked = true
		report.ApplyError = fmt.Sprintf("rebase requires LEGACY_ACTIVE with legacy ownership, got phase=%s owner=%s", control.Phase, control.StateOwner)
	}

	var states []models.ExtensionState
	if err := db.WithContext(ctx).Where("extension_key = ? AND object_type = ?", JobHealthCutoverExtensionKey, jobHealthObjectType).Find(&states).Error; err != nil {
		return report, err
	}
	report.ExistingStateCount = len(states)
	stateByKey := make(map[string]models.ExtensionState, len(states))
	for _, state := range states {
		stateByKey[state.StateKey] = state
		if shadowBoolValue(state.Data["cutover_state_frozen"]) {
			report.ExistingFrozenStateCount++
		}
	}
	mappingByKey := make(map[string]JobHealthLegacyStateMapping, len(bootstrap.Mappings))
	for _, mapping := range bootstrap.Mappings {
		mappingByKey[mapping.ExtensionStateKey] = mapping
		if mapping.ProjectedState == "firing" {
			report.ActiveCount++
		} else {
			report.ResolvedCount++
		}
		if mapping.CooldownUntil != nil && mapping.CooldownUntil.After(now) {
			report.CooldownCount++
		}
		state, exists := stateByKey[mapping.ExtensionStateKey]
		if !exists {
			report.NewCount++
			report.NewObjects = append(report.NewObjects, JobHealthRebaseObjectDelta{ObjectKey: mapping.DisplayJobID, ClusterID: mapping.ClusterID, StateKey: mapping.ExtensionStateKey, Change: "new", NewState: mapping.ProjectedState})
			continue
		}
		changedFields := jobHealthStateChangedFields(state, mapping)
		if len(changedFields) == 0 {
			report.UnchangedCount++
			continue
		}
		report.ChangedCount++
		if containsString(changedFields, "legacy_dedup_key") {
			report.DedupChanges++
		}
		if containsString(changedFields, "notification_provenance") {
			report.NotificationProvenanceChanges++
		}
		if len(report.ChangedObjects) < 500 {
			report.ChangedObjects = append(report.ChangedObjects, JobHealthRebaseObjectDelta{ObjectKey: mapping.DisplayJobID, ClusterID: mapping.ClusterID, StateKey: mapping.ExtensionStateKey, Change: "changed", OldState: firstJSONText(state.Data, "state"), NewState: mapping.ProjectedState, ChangedFields: changedFields})
		}
	}
	for _, state := range states {
		if _, exists := mappingByKey[state.StateKey]; exists {
			continue
		}
		report.RemovedCount++
		if len(report.RemovedObjects) < 500 {
			report.RemovedObjects = append(report.RemovedObjects, JobHealthRebaseObjectDelta{ObjectKey: state.ObjectKey, ClusterID: state.ClusterID, StateKey: state.StateKey, Change: "removed", OldState: firstJSONText(state.Data, "state")})
		}
	}
	var pendingClaims int64
	if err := db.WithContext(ctx).Model(&models.ExtensionState{}).Where("extension_key = ? AND COALESCE(pending_claim_id, '') <> ''", JobHealthCutoverExtensionKey).Count(&pendingClaims).Error; err != nil {
		return report, err
	}
	var pendingRetries int64
	if err := db.WithContext(ctx).Model(&models.ExtensionState{}).Where("extension_key = ? AND next_retry_at IS NOT NULL", JobHealthCutoverExtensionKey).Count(&pendingRetries).Error; err != nil {
		return report, err
	}
	report.PendingClaimCount = pendingClaims
	report.PendingRetryCount = pendingRetries
	if pendingClaims > 0 || pendingRetries > 0 || bootstrap.LegacyPendingRetryCount > 0 {
		report.ApplyBlocked = true
		if report.ApplyError == "" {
			report.ApplyError = "rebase requires no active claim or pending retry"
		}
	}
	if bootstrap.IdentityMismatchCount > 0 || len(bootstrap.UnmappedObjects) > 0 || bootstrap.StateMismatchCount > 0 || bootstrap.CooldownMismatchCount > 0 || bootstrap.DedupMismatchCount > 0 {
		report.ApplyBlocked = true
		if report.ApplyError == "" {
			report.ApplyError = "legacy baseline contains unmapped or ambiguous objects"
		}
	}
	report.AlreadyApplied = control.StateGeneration == report.ProjectedGeneration && control.BaselineHash == report.BaselineHash && report.RemovedCount == 0 && report.ChangedCount == 0 && report.NewCount == 0
	return report, nil
}

// ApplyJobHealthRebase archives the existing generation and creates a new
// baseline in one transaction. It is idempotent when the same baseline hash is
// applied again and rejects a changed Legacy baseline instead of overwriting
// it silently.
func ApplyJobHealthRebase(ctx context.Context, db *gorm.DB, report JobHealthRebaseReport, now time.Time, actor string) (JobHealthRebaseReport, error) {
	if db == nil {
		return report, fmt.Errorf("job health rebase database is required")
	}
	if report.ApplyBlocked {
		return report, fmt.Errorf("job health rebase is blocked: %s", report.ApplyError)
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	now = now.UTC()
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var control models.ExtensionCutover
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("extension_key = ?", JobHealthCutoverExtensionKey).First(&control).Error; err != nil {
			return err
		}
		if control.StateOwner != extensions.CutoverOwnerLegacy || control.Phase != extensions.CutoverPhaseLegacyActive {
			return fmt.Errorf("rebase requires LEGACY_ACTIVE with legacy ownership")
		}
		if control.StateGeneration != report.OldGeneration && !(control.StateGeneration == "" && report.OldGeneration == "legacy-frozen-unknown") {
			return fmt.Errorf("legacy baseline changed since rebase dry-run")
		}
		if report.AlreadyApplied && control.StateGeneration == report.ProjectedGeneration && control.BaselineHash == report.BaselineHash {
			return nil
		}
		var states []models.ExtensionState
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("extension_key = ? AND object_type = ?", JobHealthCutoverExtensionKey, jobHealthObjectType).Find(&states).Error; err != nil {
			return err
		}
		oldGeneration := strings.TrimSpace(control.StateGeneration)
		if oldGeneration == "" {
			oldGeneration = report.OldGeneration
		}
		for _, state := range states {
			archive := extensionStateArchive(state, oldGeneration, report.ProjectedCutoverID, now)
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&archive).Error; err != nil {
				return err
			}
		}
		if err := tx.Where("extension_key = ? AND object_type = ?", JobHealthCutoverExtensionKey, jobHealthObjectType).Delete(&models.ExtensionState{}).Error; err != nil {
			return err
		}
		for _, mapping := range report.Bootstrap.Mappings {
			key := extensions.StateKey{ExtensionKey: JobHealthCutoverExtensionKey, RuleKey: mapping.RuleKey, ClusterID: mapping.ClusterID, ObjectType: jobHealthObjectType, ObjectKey: mapping.DisplayJobID}
			data := bootstrapStateDataWithGeneration(mapping, report.ProjectedCutoverID, now, report.ProjectedGeneration, report.BaselineHash)
			row := models.ExtensionState{StateKey: canonicalStateKey(key), ExtensionKey: key.ExtensionKey, RuleKey: key.RuleKey, ClusterID: key.ClusterID, ObjectType: key.ObjectType, ObjectKey: key.ObjectKey, SchemaVersion: 1, NotificationSequence: mapping.NotificationSequence, Data: data, LastObservedAt: mapping.LastMatchedAt, LastNotificationAt: mapping.LastNotificationAt, NextRetryAt: mapping.PendingRetryAt}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		startedAt := now
		updates := map[string]any{
			"cutover_id": report.ProjectedCutoverID, "state_generation": report.ProjectedGeneration,
			"baseline_hash": report.BaselineHash, "generation_started_at": &startedAt,
			"legacy_state_snapshot":    reportJSON(report.Bootstrap),
			"extension_state_snapshot": models.JSONB{"generation": report.ProjectedGeneration, "baseline_hash": report.BaselineHash, "active": report.ActiveCount, "resolved": report.ResolvedCount, "cooldown": report.CooldownCount, "objects": len(report.Bootstrap.Mappings)},
			"gate_snapshot":            models.JSONB{}, "last_error": "", "version": gorm.Expr("version + 1"), "updated_at": now,
		}
		updated := tx.Model(&models.ExtensionCutover{}).Where("extension_key = ? AND phase = ? AND state_owner = ?", JobHealthCutoverExtensionKey, extensions.CutoverPhaseLegacyActive, extensions.CutoverOwnerLegacy).Updates(updates)
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return fmt.Errorf("cutover control changed while applying rebase")
		}
		if strings.TrimSpace(actor) == "" {
			actor = "cutover-rebase"
		}
		return tx.Create(&models.ExtensionCutoverEvent{ExtensionKey: JobHealthCutoverExtensionKey, CutoverID: report.ProjectedCutoverID, Action: "state_rebase", FromPhase: extensions.CutoverPhaseLegacyActive, ToPhase: extensions.CutoverPhaseLegacyActive, Actor: actor, Details: models.JSONB{"old_generation": oldGeneration, "new_generation": report.ProjectedGeneration, "baseline_hash": report.BaselineHash, "archived": len(states), "active": report.ActiveCount, "resolved": report.ResolvedCount, "changed": report.ChangedCount, "new": report.NewCount, "removed": report.RemovedCount}}).Error
	})
	if err != nil {
		report.ApplyBlocked = true
		report.ApplyError = err.Error()
		return report, err
	}
	report.AlreadyApplied = true
	return report, nil
}

func jobHealthStateChangedFields(row models.ExtensionState, mapping JobHealthLegacyStateMapping) []string {
	changed := []string{}
	if row.ObjectKey != mapping.DisplayJobID || row.ClusterID != mapping.ClusterID || row.RuleKey != mapping.RuleKey {
		changed = append(changed, "identity")
	}
	if firstJSONText(row.Data, "state") != mapping.ProjectedState {
		changed = append(changed, "state")
	}
	if firstJSONText(row.Data, "legacy_state_reference") != mapping.LegacyStateReference {
		changed = append(changed, "legacy_state_reference")
	}
	if firstJSONText(row.Data, "legacy_fingerprint") != mapping.LegacyFingerprint {
		changed = append(changed, "legacy_fingerprint")
	}
	if firstJSONText(row.Data, "legacy_dedup_key", "dedup_key") != mapping.LegacyDedupKey {
		changed = append(changed, "legacy_dedup_key")
	}
	if int64FromJSON(row.Data["cooldown_seconds"]) != mapping.CooldownSeconds || !bootstrapTimeEqual(row.Data["bootstrap_cooldown_until"], mapping.CooldownUntil) {
		changed = append(changed, "cooldown")
	}
	if row.NotificationSequence < mapping.NotificationSequence || !bootstrapTimeCompatible(row.LastNotificationAt, mapping.LastNotificationAt) || !bootstrapTimeCompatible(row.NextRetryAt, mapping.PendingRetryAt) {
		changed = append(changed, "notification_history")
	}
	if firstJSONText(row.Data, "notification_provenance") != mapping.NotificationProvenance {
		changed = append(changed, "notification_provenance")
	}
	return changed
}

func extensionStateArchive(state models.ExtensionState, generation, rebaseID string, archivedAt time.Time) models.ExtensionStateArchive {
	if strings.TrimSpace(generation) == "" {
		generation = firstJSONText(state.Data, "state_generation", "cutover_id")
	}
	if generation == "" {
		generation = fmt.Sprintf("legacy-state-%d", state.ID)
	}
	return models.ExtensionStateArchive{
		SourceStateID: state.ID, StateGeneration: generation, RebaseID: rebaseID, ArchiveReason: "cutover_rebase", ArchivedAt: archivedAt,
		StateKey: state.StateKey, ExtensionKey: state.ExtensionKey, RuleKey: state.RuleKey, ClusterID: state.ClusterID, ObjectType: state.ObjectType, ObjectKey: state.ObjectKey,
		SchemaVersion: state.SchemaVersion, Version: state.Version, NotificationSequence: state.NotificationSequence, Data: cloneJSONB(state.Data), LastObservedAt: state.LastObservedAt, LastNotificationAt: state.LastNotificationAt, NextRetryAt: state.NextRetryAt, LastError: state.LastError, PendingClaimID: state.PendingClaimID, PendingClaimExpiresAt: state.PendingClaimExpiresAt, CreatedAt: state.CreatedAt, UpdatedAt: state.UpdatedAt,
	}
}

func reportJSON(value any) models.JSONB {
	data, err := json.Marshal(value)
	if err != nil {
		return models.JSONB{"serialization_error": err.Error()}
	}
	var result models.JSONB
	if err := json.Unmarshal(data, &result); err != nil {
		return models.JSONB{"serialization_error": err.Error()}
	}
	return result
}

func shadowBoolValue(raw any) bool {
	switch value := raw.(type) {
	case bool:
		return value
	case string:
		return strings.EqualFold(strings.TrimSpace(value), "true") || strings.TrimSpace(value) == "1"
	default:
		return false
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// refreshBootstrapNotificationMetadata updates only cutover metadata on an
// already compatible bootstrap row. This lets a repeated dry-run/apply record
// newly discovered provenance without rebuilding State or changing runtime
// notification semantics.
func refreshBootstrapNotificationMetadata(row *models.ExtensionState, mapping JobHealthLegacyStateMapping) (bool, error) {
	if row == nil {
		return false, fmt.Errorf("bootstrap state row is nil")
	}
	data := cloneJSONB(row.Data)
	changed := false
	set := func(key string, value any) {
		if !sameJSONValue(data[key], value) {
			data[key] = value
			changed = true
		}
	}
	set("notification_provenance", mapping.NotificationProvenance)
	set("notification_provenance_reason", mapping.NotificationProvenanceReason)
	set("notification_evidence", mapping.NotificationEvidence)
	set("armed", mapping.ProjectedState != "firing" || mapping.LastNotificationAt == nil)
	if mapping.LastNotificationAt != nil && !bootstrapTimeEqual(row.LastNotificationAt, mapping.LastNotificationAt) {
		row.LastNotificationAt = mapping.LastNotificationAt
		changed = true
	}
	if mapping.PendingRetryAt != nil && !bootstrapTimeEqual(row.NextRetryAt, mapping.PendingRetryAt) {
		row.NextRetryAt = mapping.PendingRetryAt
		changed = true
	}
	if mapping.NotificationSequence > row.NotificationSequence {
		row.NotificationSequence = mapping.NotificationSequence
		changed = true
	}
	if changed {
		row.Data = data
		row.Version++
	}
	return changed, nil
}

func sameJSONValue(left, right any) bool {
	leftBytes, _ := json.Marshal(left)
	rightBytes, _ := json.Marshal(right)
	return string(leftBytes) == string(rightBytes)
}

func bootstrapStateMatches(row models.ExtensionState, mapping JobHealthLegacyStateMapping) bool {
	if fmt.Sprint(row.Data["bootstrap_version"]) != JobHealthBootstrapVersion {
		return false
	}
	if fmt.Sprint(row.Data["legacy_state_reference"]) != mapping.LegacyStateReference ||
		row.ObjectKey != mapping.DisplayJobID || row.RuleKey != mapping.RuleKey || row.ClusterID != mapping.ClusterID {
		return false
	}
	if fmt.Sprint(row.Data["state"]) != mapping.ProjectedState ||
		fmt.Sprint(row.Data["legacy_fingerprint"]) != mapping.LegacyFingerprint ||
		fmt.Sprint(row.Data["legacy_dedup_key"]) != mapping.LegacyDedupKey ||
		int64FromJSON(row.Data["cooldown_seconds"]) != mapping.CooldownSeconds ||
		row.NotificationSequence < mapping.NotificationSequence ||
		!bootstrapTimeCompatible(row.LastNotificationAt, mapping.LastNotificationAt) ||
		!bootstrapTimeCompatible(row.NextRetryAt, mapping.PendingRetryAt) ||
		!bootstrapTimeEqual(row.Data["bootstrap_cooldown_until"], mapping.CooldownUntil) {
		return false
	}
	return true
}

// annotateExistingJobHealthStates separates a safe rebase of old shadow rows
// from an unexplained pre-existing extension state. Shadow evaluations before
// cutover may have written common states, but they are adoptable only when the
// embedded legacy event reference proves their origin and no delivery side
// effect is present.
func annotateExistingJobHealthStates(ctx context.Context, db *gorm.DB, report *JobHealthBootstrapReport) error {
	if db == nil || report == nil || len(report.Mappings) == 0 {
		return nil
	}
	stateKeys := make([]string, 0, len(report.Mappings))
	for _, mapping := range report.Mappings {
		stateKeys = append(stateKeys, mapping.ExtensionStateKey)
	}
	var rows []models.ExtensionState
	if err := db.WithContext(ctx).Where("state_key IN ?", stateKeys).Find(&rows).Error; err != nil {
		return err
	}
	byKey := make(map[string]models.ExtensionState, len(rows))
	for _, row := range rows {
		byKey[row.StateKey] = row
	}
	for _, mapping := range report.Mappings {
		row, ok := byKey[mapping.ExtensionStateKey]
		if !ok {
			continue
		}
		report.ExistingStateCount++
		if bootstrapStateMatches(row, mapping) || adoptablePreBootstrapState(row, mapping, report.CutoverID) {
			if !bootstrapStateMatches(row, mapping) {
				report.AdoptableExistingStateCount++
			}
			continue
		}
		report.ExistingStateConflictCount++
		if len(report.ExistingStateConflicts) < 100 {
			report.ExistingStateConflicts = append(report.ExistingStateConflicts, models.JSONB{
				"display_job_id": mapping.DisplayJobID,
				"state_key":      mapping.ExtensionStateKey,
				"reason":         preBootstrapStateConflictReason(row, mapping),
			})
		}
	}
	return nil
}

func adoptablePreBootstrapState(row models.ExtensionState, mapping JobHealthLegacyStateMapping, currentCutoverID string) bool {
	if row.ExtensionKey != JobHealthCutoverExtensionKey || row.RuleKey != mapping.RuleKey ||
		row.ClusterID != mapping.ClusterID || row.ObjectType != mapping.ObjectType || row.ObjectKey != mapping.DisplayJobID {
		return false
	}
	if firstJSONText(row.Data, "bootstrap_version") != "" {
		// A previous rehearsal may have returned the owner to LEGACY_ACTIVE
		// before the freeze marker was introduced. Such a row is a stale
		// bootstrap baseline only when it has no live claim/retry or delivery
		// timestamp and belongs to a different cutover. It may be rebased to
		// the new read-only legacy baseline; it is never deleted.
		previousCutoverID := firstJSONText(row.Data, "cutover_id")
		if previousCutoverID == "" || previousCutoverID == currentCutoverID ||
			(row.LastNotificationAt != nil || row.NextRetryAt != nil || strings.TrimSpace(row.PendingClaimID) != "" || row.PendingClaimExpiresAt != nil) {
			return false
		}
		return true
	}
	if row.LastNotificationAt != nil || row.NextRetryAt != nil || strings.TrimSpace(row.PendingClaimID) != "" {
		return false
	}
	if existingDedup := firstJSONText(row.Data, "legacy_dedup_key", "dedup_key"); existingDedup != "" && existingDedup != mapping.LegacyDedupKey {
		return false
	}
	evidence := cutoverJSON(row.Data["evidence"])
	if mapping.LegacyAlertEventID == 0 || uintFromJSON(evidence["event_id"]) != mapping.LegacyAlertEventID {
		return false
	}
	return true
}

func preBootstrapStateConflictReason(row models.ExtensionState, mapping JobHealthLegacyStateMapping) string {
	if firstJSONText(row.Data, "bootstrap_version") != "" {
		return "existing_bootstrap_state_differs"
	}
	if row.LastNotificationAt != nil || row.NextRetryAt != nil || strings.TrimSpace(row.PendingClaimID) != "" {
		return "existing_delivery_or_claim_state"
	}
	if mapping.LegacyAlertEventID == 0 || uintFromJSON(cutoverJSON(row.Data["evidence"])["event_id"]) != mapping.LegacyAlertEventID {
		return "legacy_event_reference_mismatch"
	}
	if existingDedup := firstJSONText(row.Data, "legacy_dedup_key", "dedup_key"); existingDedup != "" && existingDedup != mapping.LegacyDedupKey {
		return "dedup_key_mismatch"
	}
	return "identity_or_rule_mismatch"
}

func adoptPreBootstrapState(row *models.ExtensionState, mapping JobHealthLegacyStateMapping, cutoverID string, at time.Time) error {
	if row == nil {
		return fmt.Errorf("pre-bootstrap extension state is nil")
	}
	data := bootstrapStateData(mapping, cutoverID, at)
	for key, value := range row.Data {
		if _, exists := data[key]; !exists {
			data[key] = value
		}
	}
	if firstJSONText(row.Data, "bootstrap_version") != "" {
		data["bootstrap_rebased_from_previous_cutover"] = true
	} else {
		data["bootstrap_adopted_from_shadow_state"] = true
	}
	row.Data = data
	row.ExtensionKey = mapping.ExtensionKey
	row.RuleKey = mapping.RuleKey
	row.ClusterID = mapping.ClusterID
	row.ObjectType = mapping.ObjectType
	row.ObjectKey = mapping.DisplayJobID
	row.LastObservedAt = mapping.LastMatchedAt
	if row.LastNotificationAt == nil {
		row.LastNotificationAt = mapping.LastNotificationAt
	}
	if row.NextRetryAt == nil {
		row.NextRetryAt = mapping.PendingRetryAt
	}
	if row.NotificationSequence < mapping.NotificationSequence {
		row.NotificationSequence = mapping.NotificationSequence
	}
	row.Version++
	row.LastError = ""
	return nil
}

func bootstrapTimeCompatible(got *time.Time, want *time.Time) bool {
	if want == nil {
		return true
	}
	return bootstrapTimeEqual(got, want)
}

func bootstrapTimeEqual(raw any, want *time.Time) bool {
	if want == nil {
		return raw == nil || strings.TrimSpace(fmt.Sprint(raw)) == "" || strings.TrimSpace(fmt.Sprint(raw)) == "<nil>"
	}
	var got *time.Time
	switch value := raw.(type) {
	case time.Time:
		got = timePointer(value)
	case *time.Time:
		if value != nil {
			got = timePointer(*value)
		}
	case string:
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
			if parsed, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
				got = timePointer(parsed)
				break
			}
		}
	case json.Number:
		if seconds, err := value.Int64(); err == nil {
			got = timePointer(time.Unix(seconds, 0))
		}
	case float64:
		got = timePointer(time.Unix(int64(value), 0))
	}
	return got != nil && got.UTC().Equal(want.UTC())
}

func bootstrapStateData(mapping JobHealthLegacyStateMapping, cutoverID string, at time.Time) models.JSONB {
	return bootstrapStateDataWithGeneration(mapping, cutoverID, at, "", "")
}

func bootstrapStateDataWithGeneration(mapping JobHealthLegacyStateMapping, cutoverID string, at time.Time, stateGeneration, baselineHash string) models.JSONB {
	data := models.JSONB{
		"state": mapping.ProjectedState,
		// armed is a lifecycle/rearm marker, not a delivery-provenance marker.
		// An active legacy event with no confirmed successful delivery must remain
		// eligible in Stage A dry-run; otherwise cutover safety would alter the
		// common Runtime decision and manufacture a Shadow mismatch.
		"armed":                          mapping.ProjectedState != "firing" || mapping.LastNotificationAt == nil,
		"bootstrap_source":               "legacy_alert_event",
		"bootstrap_version":              JobHealthBootstrapVersion,
		"bootstrap_at":                   at.UTC(),
		"cutover_id":                     cutoverID,
		"legacy_state_reference":         mapping.LegacyStateReference,
		"legacy_alert_event_id":          mapping.LegacyAlertEventID,
		"legacy_alert_rule_state_id":     mapping.LegacyAlertRuleStateID,
		"legacy_fingerprint":             mapping.LegacyFingerprint,
		"legacy_dedup_key":               mapping.LegacyDedupKey,
		"dedup_key":                      mapping.LegacyDedupKey,
		"display_job_id":                 mapping.DisplayJobID,
		"internal_job_id":                mapping.InternalJobID,
		"cluster_code":                   mapping.ClusterCode,
		"last_matched_at":                mapping.LastMatchedAt,
		"legacy_last_fired_at":           mapping.LegacyLastFiredAt,
		"legacy_resolved_at":             mapping.LegacyResolvedAt,
		"legacy_pending_since":           mapping.LegacyPendingSince,
		"legacy_first_matched_at":        mapping.LegacyFirstMatchedAt,
		"legacy_last_evaluated_at":       mapping.LegacyLastEvaluatedAt,
		"legacy_fired_at":                mapping.LegacyFiredAt,
		"legacy_rule_state_resolved_at":  mapping.LegacyRuleStateResolvedAt,
		"bootstrap_last_notification_at": mapping.LastNotificationAt,
		"bootstrap_cooldown_until":       mapping.CooldownUntil,
		"bootstrap_pending_retry_at":     mapping.PendingRetryAt,
		"bootstrap_pending_retry":        mapping.PendingRetry,
		"cooldown_seconds":               mapping.CooldownSeconds,
		"notification_provenance":        mapping.NotificationProvenance,
		"notification_provenance_reason": mapping.NotificationProvenanceReason,
		"notification_evidence":          mapping.NotificationEvidence,
	}
	if strings.TrimSpace(stateGeneration) != "" {
		data["state_generation"] = stateGeneration
	}
	if strings.TrimSpace(baselineHash) != "" {
		data["baseline_hash"] = baselineHash
	}
	return data
}

func jobHealthBaselineGeneration(mappings []JobHealthLegacyStateMapping) (string, string) {
	// The baseline must represent cutover-relevant semantics, not evaluator
	// bookkeeping timestamps. LastEvaluatedAt/LastFiredAt can advance on every
	// legacy pass while lifecycle, cooldown, dedup and notification provenance
	// remain unchanged; including them would create a new generation on every
	// natural cycle and invalidate Stage-A health evidence.
	type stableMapping struct {
		ExtensionKey                 string     `json:"extension_key"`
		RuleKey                      string     `json:"rule_key"`
		ClusterID                    uint       `json:"cluster_id"`
		ClusterCode                  string     `json:"cluster_code"`
		ObjectType                   string     `json:"object_type"`
		DisplayJobID                 string     `json:"display_job_id"`
		InternalJobID                string     `json:"internal_job_id,omitempty"`
		ObjectKey                    string     `json:"object_key"`
		LegacyState                  string     `json:"legacy_state"`
		ProjectedState               string     `json:"projected_state"`
		LegacyAlertEventID           uint       `json:"legacy_alert_event_id,omitempty"`
		LegacyAlertRuleStateID       uint       `json:"legacy_alert_rule_state_id,omitempty"`
		LegacyStateReference         string     `json:"legacy_state_reference"`
		LegacyEventStatus            string     `json:"legacy_event_status,omitempty"`
		LegacyFingerprint            string     `json:"legacy_fingerprint,omitempty"`
		LastNotificationAt           *time.Time `json:"last_notification_at,omitempty"`
		CooldownUntil                *time.Time `json:"cooldown_until,omitempty"`
		PendingRetryAt               *time.Time `json:"pending_retry_at,omitempty"`
		PendingRetry                 bool       `json:"pending_retry"`
		CooldownSeconds              int64      `json:"cooldown_seconds"`
		NotificationSequence         int64      `json:"notification_sequence"`
		LegacyDedupKey               string     `json:"legacy_dedup_key"`
		LegacyStateEvidenceConflict  string     `json:"legacy_state_evidence_conflict,omitempty"`
		NotificationProvenance       string     `json:"notification_provenance"`
		NotificationProvenanceReason string     `json:"notification_provenance_reason,omitempty"`
	}
	stable := make([]stableMapping, 0, len(mappings))
	for _, mapping := range mappings {
		stable = append(stable, stableMapping{
			ExtensionKey: mapping.ExtensionKey, RuleKey: mapping.RuleKey, ClusterID: mapping.ClusterID,
			ClusterCode: mapping.ClusterCode, ObjectType: mapping.ObjectType, DisplayJobID: mapping.DisplayJobID,
			InternalJobID: mapping.InternalJobID, ObjectKey: mapping.ObjectKey, LegacyState: mapping.LegacyState,
			ProjectedState: mapping.ProjectedState, LegacyAlertEventID: mapping.LegacyAlertEventID,
			LegacyAlertRuleStateID: mapping.LegacyAlertRuleStateID, LegacyStateReference: mapping.LegacyStateReference,
			LegacyEventStatus: mapping.LegacyEventStatus, LegacyFingerprint: mapping.LegacyFingerprint,
			LastNotificationAt: mapping.LastNotificationAt, CooldownUntil: mapping.CooldownUntil,
			PendingRetryAt: mapping.PendingRetryAt, PendingRetry: mapping.PendingRetry,
			CooldownSeconds: mapping.CooldownSeconds, NotificationSequence: mapping.NotificationSequence,
			LegacyDedupKey: mapping.LegacyDedupKey, LegacyStateEvidenceConflict: mapping.LegacyStateEvidenceConflict,
			NotificationProvenance: mapping.NotificationProvenance, NotificationProvenanceReason: mapping.NotificationProvenanceReason,
		})
	}
	data, err := json.Marshal(stable)
	if err != nil {
		return "", ""
	}
	hash := sha256.Sum256(data)
	baselineHash := hex.EncodeToString(hash[:])
	return baselineHash, "job-health-generation-" + baselineHash[:24]
}

// ReconcileJobHealthExtensionToLegacy copies only state semantics and the
// durable cooldown boundary back to the legacy rows. It never sends a
// notification and never deletes/frees extension state. Rollback callers must
// keep the extension state frozen after this reconciliation.
type JobHealthReconcileReport struct {
	Examined              int      `json:"examined"`
	EventsUpdated         int      `json:"events_updated"`
	RuleStatesUpdated     int      `json:"rule_states_updated"`
	CooldownsSeeded       int      `json:"cooldowns_seeded"`
	ExtensionStatesFrozen int      `json:"extension_states_frozen"`
	PendingRetryCount     int      `json:"pending_retry_count"`
	Unreconciled          []string `json:"unreconciled,omitempty"`
	Ambiguous             []string `json:"ambiguous,omitempty"`
}

// jobHealthLegacyReferenceIndex is built from the legacy rows themselves. It
// is intentionally separate from the extension-state payload: states written
// after the initial bootstrap do not necessarily carry the legacy IDs, while
// the legacy rule/event identity is stable across the cutover.
type jobHealthLegacyReferenceIndex struct {
	eventsByIdentity        map[string][]models.AlertEvent
	ruleStatesByIdentity    map[string][]models.AlertRuleState
	eventsByFingerprint     map[string][]models.AlertEvent
	ruleStatesByFingerprint map[string][]models.AlertRuleState
}

type jobHealthLegacyReferenceMatch struct {
	event *models.AlertEvent
	state *models.AlertRuleState
}

func newJobHealthLegacyReferenceIndex() jobHealthLegacyReferenceIndex {
	return jobHealthLegacyReferenceIndex{
		eventsByIdentity:        map[string][]models.AlertEvent{},
		ruleStatesByIdentity:    map[string][]models.AlertRuleState{},
		eventsByFingerprint:     map[string][]models.AlertEvent{},
		ruleStatesByFingerprint: map[string][]models.AlertRuleState{},
	}
}

func buildJobHealthLegacyReferenceIndex(rules []models.AlertRule, events []models.AlertEvent, states []models.AlertRuleState) jobHealthLegacyReferenceIndex {
	index := newJobHealthLegacyReferenceIndex()
	rulesByID := make(map[uint]models.AlertRule, len(rules))
	for _, rule := range rules {
		rulesByID[rule.ID] = rule
	}
	for _, event := range events {
		rule, ok := rulesByID[event.AlertRuleID]
		if !ok {
			continue
		}
		displayID := firstJSONText(event.Labels, "job_id", "display_job_id", "array_display_id")
		identity := legacyJobIdentity(event.ClusterID, event.Labels, displayID)
		key := jobHealthCutoverObjectKey(event.ClusterID, rule, identity.DisplayJobID)
		if key == "" {
			continue
		}
		index.eventsByIdentity[key] = append(index.eventsByIdentity[key], event)
		if event.Fingerprint != "" {
			index.eventsByFingerprint[jobHealthLegacyFingerprintKey(event.ClusterID, rule, event.Fingerprint)] = append(index.eventsByFingerprint[jobHealthLegacyFingerprintKey(event.ClusterID, rule, event.Fingerprint)], event)
		}
	}
	for _, state := range states {
		rule, ok := rulesByID[state.AlertRuleID]
		if !ok {
			continue
		}
		clusterID := pointerUintValue(state.ClusterID)
		identity := legacyJobIdentity(clusterID, state.Labels, state.SubjectKey)
		key := jobHealthCutoverObjectKey(clusterID, rule, identity.DisplayJobID)
		if key == "" {
			continue
		}
		index.ruleStatesByIdentity[key] = append(index.ruleStatesByIdentity[key], state)
		if state.Fingerprint != "" {
			index.ruleStatesByFingerprint[jobHealthLegacyFingerprintKey(clusterID, rule, state.Fingerprint)] = append(index.ruleStatesByFingerprint[jobHealthLegacyFingerprintKey(clusterID, rule, state.Fingerprint)], state)
		}
	}
	return index
}

func loadJobHealthLegacyReferenceIndex(ctx context.Context, db *gorm.DB) (jobHealthLegacyReferenceIndex, error) {
	index := newJobHealthLegacyReferenceIndex()
	if db == nil {
		return index, fmt.Errorf("job health legacy reference database is required")
	}
	keys := []string{"job-health-idle-window-ratio", "job-health-overloaded-sustained"}
	var rules []models.AlertRule
	if err := db.WithContext(ctx).Where("key IN ? OR definition_key IN ?", keys, keys).Find(&rules).Error; err != nil {
		return index, err
	}
	if len(rules) == 0 {
		return index, nil
	}
	ruleIDs := make([]uint, 0, len(rules))
	for _, rule := range rules {
		ruleIDs = append(ruleIDs, rule.ID)
	}
	var events []models.AlertEvent
	if err := db.WithContext(ctx).Where("alert_rule_id IN ?", ruleIDs).Find(&events).Error; err != nil {
		return index, err
	}
	var states []models.AlertRuleState
	if err := db.WithContext(ctx).Where("alert_rule_id IN ?", ruleIDs).Find(&states).Error; err != nil {
		return index, err
	}
	return buildJobHealthLegacyReferenceIndex(rules, events, states), nil
}

func jobHealthLegacyFingerprintKey(clusterID uint, rule models.AlertRule, fingerprint string) string {
	return fmt.Sprintf("%d:%s:%s", clusterID, ruleKey(rule), strings.TrimSpace(fingerprint))
}

func resolveUniqueLegacyEvent(rows []models.AlertEvent) (*models.AlertEvent, bool) {
	if len(rows) != 1 {
		return nil, len(rows) > 1
	}
	row := rows[0]
	return &row, false
}

func resolveUniqueLegacyRuleState(rows []models.AlertRuleState) (*models.AlertRuleState, bool) {
	if len(rows) != 1 {
		return nil, len(rows) > 1
	}
	row := rows[0]
	return &row, false
}

// resolveJobHealthLegacyReference returns a unique match only. An absent
// reference is never repaired by choosing the newest row: duplicate identity
// matches are reported as ambiguous so a rollback cannot join two array tasks.
func (index jobHealthLegacyReferenceIndex) resolveJobHealthLegacyReference(state models.ExtensionState) (jobHealthLegacyReferenceMatch, string, bool) {
	rule := models.AlertRule{Key: state.RuleKey, DefinitionKey: state.RuleKey}
	identity := legacyJobIdentity(state.ClusterID, cutoverJSON(state.Data["evidence"]), state.ObjectKey)
	key := jobHealthCutoverObjectKey(state.ClusterID, rule, identity.DisplayJobID)
	fingerprint := firstJSONText(state.Data, "legacy_fingerprint", "fingerprint")
	events := index.eventsByIdentity[key]
	ruleStates := index.ruleStatesByIdentity[key]
	if fingerprint != "" {
		fingerprintKey := jobHealthLegacyFingerprintKey(state.ClusterID, rule, fingerprint)
		if candidates := index.eventsByFingerprint[fingerprintKey]; len(candidates) > 0 {
			events = candidates
		}
		if candidates := index.ruleStatesByFingerprint[fingerprintKey]; len(candidates) > 0 {
			ruleStates = candidates
		}
	}
	event, eventAmbiguous := resolveUniqueLegacyEvent(events)
	ruleState, ruleStateAmbiguous := resolveUniqueLegacyRuleState(ruleStates)
	if eventAmbiguous || ruleStateAmbiguous {
		return jobHealthLegacyReferenceMatch{}, "ambiguous identity/fingerprint match", true
	}
	if event == nil && ruleState == nil {
		reference := "identity:" + key
		if fingerprint != "" {
			reference += ",fingerprint:" + fingerprint
		}
		return jobHealthLegacyReferenceMatch{}, reference, false
	}
	return jobHealthLegacyReferenceMatch{event: event, state: ruleState}, "", false
}

func fallbackLegacyStateActive(extensionState models.ExtensionState, match jobHealthLegacyReferenceMatch) bool {
	stateName := strings.ToLower(strings.TrimSpace(fmt.Sprint(extensionState.Data["state"])))
	active := stateName == "firing" || stateName == "active" || stateName == "cooldown"
	// A fallback match is allowed to use the durable legacy lifecycle boundary.
	// This is important for rearmed extension rows whose current payload has no
	// legacy IDs: a resolved legacy event/false rule state must not be revived
	// into a new firing event during rollback.
	if match.event != nil && strings.EqualFold(strings.TrimSpace(match.event.Status), "resolved") {
		return false
	}
	if match.state != nil && !match.state.ConditionMet {
		return false
	}
	return active
}

func ReconcileJobHealthExtensionToLegacy(ctx context.Context, db *gorm.DB, now time.Time) (JobHealthReconcileReport, error) {
	if db == nil {
		return JobHealthReconcileReport{}, fmt.Errorf("job health reconciliation database is required")
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	var states []models.ExtensionState
	if err := db.WithContext(ctx).Where("extension_key = ? AND object_type = ?", JobHealthCutoverExtensionKey, jobHealthObjectType).Find(&states).Error; err != nil {
		return JobHealthReconcileReport{}, err
	}
	report := JobHealthReconcileReport{Unreconciled: []string{}}
	legacyIndex, err := loadJobHealthLegacyReferenceIndex(ctx, db)
	if err != nil {
		return JobHealthReconcileReport{}, err
	}
	err = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		for _, extensionState := range states {
			report.Examined++
			legacyEventID := uintFromJSON(extensionState.Data["legacy_alert_event_id"])
			legacyRuleStateID := uintFromJSON(extensionState.Data["legacy_alert_rule_state_id"])
			var event models.AlertEvent
			var ruleState models.AlertRuleState
			eventFound := false
			ruleStateFound := false
			fallbackMatched := false
			if legacyEventID > 0 {
				if err := tx.First(&event, legacyEventID).Error; err == nil {
					eventFound = true
				} else if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
			}
			if !eventFound {
				// A state created by the common Runtime after the initial bootstrap
				// carries the legacy-compatible event reference inside the finding
				// evidence. Use it for rollback when the object first appeared
				// during the extension-owned stage. Historical objects may only have
				// an AlertRuleState reference; that is also a valid baseline and must
				// not be treated as an instruction to invent an AlertEvent.
				evidence := cutoverJSON(extensionState.Data["evidence"])
				if evidenceEventID := uintFromJSON(evidence["event_id"]); evidenceEventID > 0 {
					legacyEventID = evidenceEventID
					if err := tx.First(&event, legacyEventID).Error; err == nil {
						eventFound = true
					} else if !errors.Is(err, gorm.ErrRecordNotFound) {
						return err
					}
				}
			}
			if !eventFound && legacyRuleStateID > 0 {
				if err := tx.First(&ruleState, legacyRuleStateID).Error; err == nil {
					ruleStateFound = true
				} else if !errors.Is(err, gorm.ErrRecordNotFound) {
					return err
				}
			}
			if !eventFound && !ruleStateFound {
				match, reference, ambiguous := legacyIndex.resolveJobHealthLegacyReference(extensionState)
				if ambiguous {
					report.Ambiguous = append(report.Ambiguous, fmt.Sprintf("state=%s has ambiguous legacy reference (%s)", extensionState.ObjectKey, reference))
					continue
				}
				if match.event != nil {
					event = *match.event
					eventFound = true
				}
				if match.state != nil {
					ruleState = *match.state
					ruleStateFound = true
				}
				if !eventFound && !ruleStateFound {
					report.Unreconciled = append(report.Unreconciled, fmt.Sprintf("state=%s has no resolvable legacy reference (%s)", extensionState.ObjectKey, reference))
					continue
				}
				fallbackMatched = true
			}
			active := fallbackMatched && (eventFound || ruleStateFound)
			if fallbackMatched {
				match := jobHealthLegacyReferenceMatch{}
				if eventFound {
					match.event = &event
				}
				if ruleStateFound {
					match.state = &ruleState
				}
				active = fallbackLegacyStateActive(extensionState, match)
			} else {
				stateName := strings.ToLower(strings.TrimSpace(fmt.Sprint(extensionState.Data["state"])))
				active = stateName == "firing" || stateName == "active" || stateName == "cooldown"
			}
			updates := map[string]any{"updated_at": now.UTC()}
			if active {
				updates["status"] = "firing"
				updates["resolved_at"] = nil
			} else {
				updates["status"] = "resolved"
				resolvedAt := event.ResolvedAt
				if !eventFound && ruleState.ResolvedAt != nil {
					resolvedAt = ruleState.ResolvedAt
				}
				if resolvedAt == nil {
					resolvedAt = &now
				}
				updates["resolved_at"] = resolvedAt
			}
			if eventFound {
				if err := tx.Model(&models.AlertEvent{}).Where("id = ?", event.ID).Updates(updates).Error; err != nil {
					return err
				}
				report.EventsUpdated++
			}
			fingerprint := strings.TrimSpace(fmt.Sprint(extensionState.Data["legacy_fingerprint"]))
			if fingerprint == "" && eventFound {
				fingerprint = event.Fingerprint
			}
			if fingerprint == "" && ruleStateFound {
				fingerprint = ruleState.Fingerprint
			}
			if fingerprint != "" {
				stateUpdates := map[string]any{"condition_met": active, "updated_at": now.UTC()}
				if active {
					stateUpdates["resolved_at"] = nil
				} else {
					resolvedAt := &now
					if ruleStateFound && ruleState.ResolvedAt != nil {
						resolvedAt = ruleState.ResolvedAt
					}
					stateUpdates["resolved_at"] = resolvedAt
				}
				stateQuery := tx.Model(&models.AlertRuleState{}).Where("fingerprint = ?", fingerprint)
				if ruleStateFound {
					stateQuery = tx.Model(&models.AlertRuleState{}).Where("id = ?", ruleState.ID)
				}
				updated := stateQuery.Updates(stateUpdates)
				if updated.Error != nil {
					return updated.Error
				}
				if updated.RowsAffected > 0 {
					report.RuleStatesUpdated++
				}
			}
			if extensionState.LastNotificationAt != nil {
				clusterCode := strings.TrimSpace(fmt.Sprint(extensionState.Data["cluster_code"]))
				if clusterCode == "" {
					var cluster models.Cluster
					if err := tx.Select("code").First(&cluster, extensionState.ClusterID).Error; err == nil {
						clusterCode = strings.TrimSpace(cluster.Code)
					}
				}
				if clusterCode == "" {
					clusterCode = fmt.Sprintf("cluster-%d", extensionState.ClusterID)
				}
				ruleKey := strings.TrimSpace(extensionState.RuleKey)
				cooldownKey := jobHealthLegacyDedupKey(clusterCode, extensionState.ObjectKey, ruleKey)
				expires := extensionState.LastNotificationAt.Add(jobHealthDefaultCooldown(extensionState))
				if exactBoundary := persistedBootstrapCooldownUntil(extensionState.Data); exactBoundary != nil {
					expires = *exactBoundary
				}
				cooldown := models.AutomationNotificationCooldown{CooldownKey: cooldownKey, ExpiresAt: expires}
				if err := tx.Where("cooldown_key = ?", cooldownKey).Assign(cooldown).FirstOrCreate(&cooldown).Error; err != nil {
					return err
				}
				report.CooldownsSeeded++
			}
			if extensionState.NextRetryAt != nil {
				report.PendingRetryCount++
			}
			// Keep the extension rows as an auditable, immutable cutover
			// baseline after rollback. They are intentionally not deleted or
			// returned to the live runtime namespace; the owner fence has already
			// moved back to legacy. Explicit metadata makes that freeze visible to
			// later diagnostics and prevents a future operator from mistaking these
			// rows for current extension-owned state.
			frozenData := cloneJSONB(extensionState.Data)
			frozenData["cutover_state_frozen"] = true
			frozenData["cutover_frozen_at"] = now.UTC()
			frozenData["cutover_frozen_reason"] = "rollback"
			if fallbackMatched && !active {
				frozenData["state"] = "rearmed"
				frozenData["cutover_reconciled_state"] = "rearmed"
			}
			if err := tx.Model(&models.ExtensionState{}).Where("id = ?", extensionState.ID).Updates(map[string]any{
				"data": frozenData, "version": gorm.Expr("version + 1"), "updated_at": now.UTC(),
			}).Error; err != nil {
				return err
			}
			report.ExtensionStatesFrozen++
		}
		if len(report.Unreconciled) > 0 || len(report.Ambiguous) > 0 {
			return fmt.Errorf("legacy reconciliation has %d unresolved object(s)", len(report.Unreconciled)+len(report.Ambiguous))
		}
		return nil
	})
	return report, err
}

func jobHealthDefaultCooldown(state models.ExtensionState) time.Duration {
	if raw := state.Data["cooldown_seconds"]; raw != nil {
		if seconds, ok := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(raw)), 10, 64); ok == nil && seconds > 0 {
			return time.Duration(seconds) * time.Second
		}
	}
	return 7 * 24 * time.Hour
}

type pendingJobHealthRun struct {
	EventID      uint
	ClusterID    uint
	DisplayJobID string
	WaitingUntil *time.Time
}

func loadPendingJobHealthRuns(ctx context.Context, db *gorm.DB) ([]pendingJobHealthRun, error) {
	var runs []models.AutomationWorkflowRun
	if err := db.WithContext(ctx).Where("trigger_type IN ? AND status IN ?", []string{"alert_event", "retry"}, []string{"pending", "running", "waiting"}).Find(&runs).Error; err != nil {
		return nil, err
	}
	result := make([]pendingJobHealthRun, 0, len(runs))
	for _, run := range runs {
		if run.Input == nil && run.Context == nil {
			continue
		}
		input := run.Input
		if input == nil {
			input = models.JSONB{}
		}
		contextValue := run.Context
		if contextValue == nil {
			contextValue = models.JSONB{}
		}
		eventID := uintFromJSON(input["alert_event_id"])
		if eventID == 0 {
			eventID = uintFromJSON(contextValue["trigger.alert_event_id"])
		}
		clusterID := uintFromJSON(input["cluster_id"])
		if clusterID == 0 {
			clusterID = uintFromJSON(contextValue["trigger.cluster_id"])
		}
		jobID := firstJSONText(input, "job_id")
		if jobID == "" {
			jobID = firstJSONText(contextValue, "trigger.job_id")
		}
		result = append(result, pendingJobHealthRun{EventID: eventID, ClusterID: clusterID, DisplayJobID: jobID, WaitingUntil: run.WaitingUntil})
	}
	return result, nil
}

func buildJobHealthStateMapping(candidate *jobHealthLegacyCandidate, clusterCodes map[uint]string, cooldowns map[string]models.AutomationNotificationCooldown, deliveries map[string][]models.AlertNotificationDelivery, pendingRuns []pendingJobHealthRun, now time.Time, cooldown time.Duration) JobHealthLegacyStateMapping {
	identity := candidateIdentity(candidate)
	clusterCode := clusterCodes[identity.ClusterID]
	if clusterCode == "" {
		clusterCode = fmt.Sprintf("cluster-%d", identity.ClusterID)
	}
	mapping := JobHealthLegacyStateMapping{
		ExtensionKey: JobHealthCutoverExtensionKey, RuleKey: ruleKey(candidate.rule), ClusterID: identity.ClusterID,
		ClusterCode: clusterCode, ObjectType: jobHealthObjectType, DisplayJobID: identity.DisplayJobID,
		InternalJobID: identity.InternalJobID, ObjectKey: identity.DisplayJobID,
		LegacyState: "resolved", ProjectedState: "rearmed",
		LegacyDedupKey: jobHealthLegacyDedupKey(clusterCode, identity.DisplayJobID, ruleKey(candidate.rule)),
	}
	if candidate.event != nil {
		mapping.LegacyAlertEventID = candidate.event.ID
		mapping.LegacyFingerprint = candidate.event.Fingerprint
		mapping.LegacyEventStatus = candidate.event.Status
		mapping.LegacyLastFiredAt = timePointer(candidate.event.LastFiredAt)
		mapping.LegacyResolvedAt = candidate.event.ResolvedAt
		mapping.LegacyStateReference = fmt.Sprintf("event:%d", candidate.event.ID)
	}
	if candidate.state != nil {
		mapping.LegacyAlertRuleStateID = candidate.state.ID
		if mapping.LegacyStateReference == "" {
			mapping.LegacyStateReference = fmt.Sprintf("rule_state:%d", candidate.state.ID)
		}
		if mapping.LegacyFingerprint == "" {
			mapping.LegacyFingerprint = candidate.state.Fingerprint
		}
		mapping.LastMatchedAt = candidate.state.LastMatchedAt
		mapping.LegacyPendingSince = candidate.state.PendingSince
		mapping.LegacyFirstMatchedAt = candidate.state.FirstMatchedAt
		mapping.LegacyLastEvaluatedAt = candidate.state.LastEvaluatedAt
		mapping.LegacyFiredAt = candidate.state.FiredAt
		mapping.LegacyRuleStateResolvedAt = candidate.state.ResolvedAt
		if mapping.LegacyResolvedAt == nil && candidate.state.ResolvedAt != nil {
			mapping.LegacyResolvedAt = candidate.state.ResolvedAt
		}
	}
	// AlertEvent is the legacy notification/runtime boundary. AlertRuleState
	// is retained as evidence, but a stale condition_met value must not revive
	// an event that the legacy dispatcher already considers resolved. Conversely,
	// a firing event remains active even if the auxiliary rule-state row has not
	// caught up yet. Record the disagreement separately from the mapped state so
	// cutover diagnostics do not confuse stale evidence with an Extension state
	// transition mismatch.
	if candidate.event != nil {
		if strings.EqualFold(strings.TrimSpace(candidate.event.Status), "firing") {
			mapping.LegacyState = "firing"
			mapping.ProjectedState = "firing"
			if candidate.state != nil && !candidate.state.ConditionMet {
				mapping.LegacyStateEvidenceConflict = "event_firing_but_rule_state_condition_not_met"
			}
		} else if candidate.state != nil && candidate.state.ConditionMet {
			mapping.LegacyStateEvidenceConflict = "rule_state_condition_met_but_event_not_firing"
		}
	} else if candidate.state != nil && candidate.state.ConditionMet {
		mapping.LegacyState = "firing"
		mapping.ProjectedState = "firing"
	}
	if mapping.LastMatchedAt == nil && candidate.event != nil && !candidate.event.LastFiredAt.IsZero() {
		mapping.LastMatchedAt = timePointer(candidate.event.LastFiredAt)
	}
	if mapping.LegacyState == "resolved" && mapping.LegacyStateReference == "" {
		mapping.Ambiguities = append(mapping.Ambiguities, "legacy_state_reference_missing")
	}

	if rows := deliveries[mapping.LegacyDedupKey]; len(rows) > 0 {
		successCount := 0
		for _, row := range rows {
			if !strings.EqualFold(strings.TrimSpace(row.Status), "success") {
				continue
			}
			successCount++
			at := row.CreatedAt
			if row.SentAt != nil {
				at = *row.SentAt
			}
			if mapping.LastNotificationAt == nil || at.After(*mapping.LastNotificationAt) {
				mapping.LastNotificationAt = timePointer(at)
			}
		}
		mapping.NotificationSequence = int64(successCount)
	}
	if row, ok := cooldowns[mapping.LegacyDedupKey]; ok {
		mapping.CooldownUntil = timePointer(row.ExpiresAt)
		if cooldown > 0 {
			at := row.ExpiresAt.Add(-cooldown)
			if mapping.LastNotificationAt == nil || at.After(*mapping.LastNotificationAt) {
				mapping.LastNotificationAt = timePointer(at)
			}
		}
	}
	for _, run := range pendingRuns {
		matched := mapping.LegacyAlertEventID > 0 && run.EventID == mapping.LegacyAlertEventID
		if !matched && run.ClusterID == mapping.ClusterID && strings.TrimSpace(run.DisplayJobID) == mapping.DisplayJobID {
			matched = true
		}
		if !matched {
			continue
		}
		if mapping.PendingRetryAt == nil || (run.WaitingUntil != nil && run.WaitingUntil.Before(*mapping.PendingRetryAt)) {
			mapping.PendingRetryAt = run.WaitingUntil
		}
		mapping.PendingRetry = true
	}
	mapping.CooldownSeconds = int64(cooldown / time.Second)
	if mapping.CooldownUntil == nil && mapping.LastNotificationAt != nil && cooldown > 0 {
		until := mapping.LastNotificationAt.Add(cooldown)
		mapping.CooldownUntil = timePointer(until)
	}
	_, cooldownPresent := cooldowns[mapping.LegacyDedupKey]
	mapping.NotificationProvenance, mapping.NotificationProvenanceReason, mapping.NotificationEvidence = classifyJobHealthNotificationProvenance(
		deliveries[mapping.LegacyDedupKey], cooldownPresent, mapping.PendingRetry,
	)
	mapping.LegacyNotificationAllowed = mapping.LegacyState == "firing" && (mapping.CooldownUntil == nil || !mapping.CooldownUntil.After(now)) && mapping.PendingRetryAt == nil
	mapping.ProjectedNotificationOK = mapping.LegacyNotificationAllowed
	mapping.ExtensionStateKey = canonicalStateKey(extensions.StateKey{ExtensionKey: JobHealthCutoverExtensionKey, RuleKey: mapping.RuleKey, ClusterID: mapping.ClusterID, ObjectType: jobHealthObjectType, ObjectKey: mapping.DisplayJobID})
	return mapping
}

func candidateIdentity(candidate *jobHealthLegacyCandidate) jobHealthIdentityWithCluster {
	// The small wrapper keeps the identity calculation in one place while
	// retaining cluster_id as a separate StateKey field.
	labels := models.JSONB{}
	clusterID := uint(0)
	if candidate.event != nil {
		labels = cloneJSONB(candidate.event.Labels)
		clusterID = candidate.event.ClusterID
	}
	if candidate.state != nil {
		for key, value := range candidate.state.Labels {
			labels[key] = value
		}
		if clusterID == 0 {
			clusterID = pointerUintValue(candidate.state.ClusterID)
		}
	}
	raw := firstJSONText(labels, "job_id", "display_job_id", "array_display_id")
	if raw == "" && candidate.state != nil {
		raw = candidate.state.SubjectKey
	}
	identity := jobmonitoring.CanonicalJobIdentity(raw, labels)
	return jobHealthIdentityWithCluster{ClusterID: clusterID, JobIdentity: identity}
}

func legacyJobIdentity(clusterID uint, labels models.JSONB, fallback string) jobHealthIdentityWithCluster {
	raw := firstJSONText(labels, "job_id", "display_job_id", "array_display_id")
	if raw == "" {
		raw = strings.TrimSpace(fallback)
	}
	return jobHealthIdentityWithCluster{ClusterID: clusterID, JobIdentity: jobmonitoring.CanonicalJobIdentity(raw, labels)}
}

func jobHealthCutoverObjectKey(clusterID uint, rule models.AlertRule, displayJobID string) string {
	if clusterID == 0 || strings.TrimSpace(displayJobID) == "" || ruleKey(rule) == "" {
		return ""
	}
	return fmt.Sprintf("%d:%s:%s", clusterID, ruleKey(rule), strings.TrimSpace(displayJobID))
}

func jobHealthBootstrapRuleKeys(config models.JSONB) []string {
	query := cutoverJSON(config["query"])
	values := cutoverStringList(query["rule_keys"])
	if len(values) == 0 {
		values = []string{"job-health-idle-window-ratio", "job-health-overloaded-sustained"}
	}
	return values
}

func jobHealthBootstrapCooldown(config models.JSONB) time.Duration {
	policy := cutoverJSON(config["policy"])
	seconds := int64FromJSON(policy["cooldown_seconds"])
	if seconds <= 0 {
		seconds = 7 * 24 * 60 * 60
	}
	return time.Duration(seconds) * time.Second
}

func jobHealthLegacyDedupKey(clusterCode, displayJobID, rule string) string {
	return fmt.Sprintf("automation:cooldown:job-health-email:v1:%s:%s:%s", strings.TrimSpace(clusterCode), strings.TrimSpace(displayJobID), strings.TrimSpace(rule))
}

func ruleKey(rule models.AlertRule) string {
	if value := strings.TrimSpace(rule.DefinitionKey); value != "" {
		return value
	}
	return strings.TrimSpace(rule.Key)
}

func pointerUintValue(value *uint) uint {
	if value == nil {
		return 0
	}
	return *value
}

func cloneJSONB(value models.JSONB) models.JSONB {
	result := models.JSONB{}
	for key, item := range value {
		result[key] = item
	}
	return result
}

func cutoverJSON(raw any) models.JSONB {
	switch value := raw.(type) {
	case models.JSONB:
		return value
	case map[string]any:
		return models.JSONB(value)
	default:
		return models.JSONB{}
	}
}

func cutoverStringList(raw any) []string {
	values := []string{}
	switch value := raw.(type) {
	case []string:
		values = append(values, value...)
	case []any:
		for _, item := range value {
			values = append(values, fmt.Sprint(item))
		}
	case string:
		values = strings.Split(value, ",")
	}
	result := []string{}
	seen := map[string]struct{}{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || value == "<nil>" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func firstJSONText(value models.JSONB, keys ...string) string {
	for _, key := range keys {
		text := strings.TrimSpace(fmt.Sprint(value[key]))
		if text != "" && text != "<nil>" && text != "null" {
			return text
		}
	}
	return ""
}

func int64FromJSON(value any) int64 {
	parsed, err := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(value)), 10, 64)
	if err == nil {
		return parsed
	}
	return 0
}

func uintFromJSON(value any) uint {
	parsed, err := strconv.ParseUint(strings.TrimSpace(fmt.Sprint(value)), 10, 64)
	if err != nil {
		return 0
	}
	return uint(parsed)
}

func timePointer(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	result := value.UTC()
	return &result
}

func newCutoverID(now time.Time) string {
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err != nil {
		return fmt.Sprintf("cutover-%d", now.UnixNano())
	}
	return "cutover-" + now.UTC().Format("20060102T150405.000000000Z") + "-" + hex.EncodeToString(buffer)
}
