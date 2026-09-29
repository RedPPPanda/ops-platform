package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"ops-platform/backend/internal/api"
	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/extensions"
	"ops-platform/backend/internal/extensions/builtin"
	extensionruntime "ops-platform/backend/internal/extensions/runtime"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"
)

// evaluateConfiguredExtension is the generic scheduler entry point for
// Provider-based extensions. The task owns scheduling and platform capability
// assembly; the selected Provider owns only domain evaluation/formatting.
func evaluateConfiguredExtension(ctx context.Context, config models.JSONB) (taskRunResult, error) {
	extensionKey := taskSectionString(config, "extension_key", "")
	if extensionKey == "" {
		return taskRunResult{}, fmt.Errorf("extension_key is required")
	}
	mode, modeErr := extensions.ParseExecutionMode(taskSectionString(config, "execution_mode", "legacy"))
	if modeErr != nil {
		return taskRunResult{}, modeErr
	}
	dryRun := taskSectionBool(taskSection(config, "policy"), "dry_run", false)
	if ownershipErr := extensionruntime.ValidateExtensionCutoverExecution(ctx, database.DB, extensionKey, mode, dryRun); ownershipErr != nil {
		return taskRunResult{}, fmt.Errorf("extension ownership fence: %w", ownershipErr)
	}
	shadowEnabled := taskSectionBool(taskSection(config, "shadow"), "enabled", false)
	shadowRequired := shadowEnabled || mode == extensions.ExecutionModeShadow || mode == extensions.ExecutionModeActive
	registry := builtin.NewProviderRegistry()
	runtime := extensionruntime.New(database.DB, api.NewExtensionNotificationSender(database.DB))
	now := time.Now().UTC()
	if observedAt, ok := jobmonitoring.EvaluationTime(ctx); ok {
		now = observedAt
	}
	var legacyBoundary *jobHealthLegacyEvaluationBoundary
	if extensionKey == extensionruntime.JobHealthCutoverExtensionKey && shadowRequired {
		boundary, ready, reason, barrierErr := jobHealthShadowBarrier(ctx)
		if barrierErr != nil {
			return taskRunResult{}, fmt.Errorf("job health legacy snapshot barrier: %w", barrierErr)
		}
		if !ready {
			if reason == "database_unavailable" {
				return taskRunResult{}, fmt.Errorf("job health legacy snapshot barrier: database is unavailable")
			}
			return deferredJobHealthShadowResult(extensionKey, reason, boundary), nil
		}
		legacyBoundary = &boundary
		// Use the legacy evaluator's logical start as the shared evaluation
		// instant. This task may have waited for the evaluator to finish, but
		// using the task's own time would expose samples committed after the
		// legacy query and recreate a lifecycle mismatch.
		if !boundary.LastStartedAt.IsZero() {
			now = boundary.LastStartedAt
		}
	}
	// Shadow mode is intentionally read-only against the active state
	// namespace. Legacy and active keep the existing one-time compatibility
	// migration because active mode must continue from extension_states rather
	// than rebuild cooldown or notification history.
	if mode != extensions.ExecutionModeShadow {
		if err := extensionruntime.MigrateLegacyAlertStates(ctx, database.DB, now, 15*time.Minute); err != nil {
			return taskRunResult{}, fmt.Errorf("migrate legacy alert state: %w", err)
		}
	}
	evaluationRequest := extensions.EvaluationRequest{
		ExtensionKey: extensionKey,
		Config:       config,
		Now:          now,
		Snapshot:     extensions.NewEvaluationSnapshot(extensionKey, now),
		Runtime:      runtime,
	}
	if legacyBoundary != nil {
		evaluationRequest.Snapshot = legacyBoundary.snapshot(extensionKey, now)
	}
	engine := extensions.NewEngine(registry, runtime)
	var report extensions.EvaluationReport
	var err error
	shadowDetails := models.JSONB{}
	var diagnosticSupplements []extensions.ShadowSupplementResult
	notificationComparisonPhase := "legacy_only"
	if shadowRequired {
		shadowDetails["execution_mode"] = mode.String()
		shadowDetails["evaluation_id"] = evaluationRequest.Snapshot.ID
		shadowDetails["evaluated_at"] = evaluationRequest.Snapshot.EvaluatedAt
		shadowDetails["snapshot_cutoff"] = evaluationRequest.Snapshot.SnapshotCutoff
		prepared, prepareErr := engine.PrepareRequest(evaluationRequest)
		if prepareErr != nil {
			return taskRunResult{}, prepareErr
		}
		shadowResult, shadowErr := extensions.NewShadowEngine(registry).Evaluate(ctx, prepared)
		if legacyBoundary != nil {
			stable, reason, stabilityErr := jobHealthLegacyEvaluationBoundaryStable(ctx, *legacyBoundary)
			if stabilityErr != nil {
				return taskRunResult{}, fmt.Errorf("job health legacy snapshot stability check: %w", stabilityErr)
			}
			if !stable {
				return deferredJobHealthShadowResult(extensionKey, reason, *legacyBoundary), nil
			}
		}
		if shadowErr != nil {
			shadowDetails["status"] = "failed"
			shadowDetails["error"] = shadowErr.Error()
			if runtime.Logger != nil {
				runtime.Logger.Event(ctx, "EXTENSION_SHADOW_FAILED", shadowErr.Error(), models.JSONB{"extension_key": extensionKey})
			}
			shadowSummary := extensions.ShadowValidationSummary{
				ExtensionKey: extensionKey,
				RuleKey:      "shadow-evaluation",
				ComparedAt:   now,
				Clusters:     []extensions.ShadowClusterStats{{ClusterID: 0, EvaluationCount: 1}},
			}
			var classified *extensions.ShadowEvaluationError
			if errors.As(shadowErr, &classified) && classified.Side == extensions.ShadowErrorLegacy {
				shadowSummary.AddError(0, extensions.ShadowErrorLegacy)
			} else {
				shadowSummary.AddError(0, extensions.ShadowErrorShadow)
			}
			shadowErrorText := strings.ToLower(shadowErr.Error())
			if strings.Contains(shadowErrorText, "prometheus") || strings.Contains(shadowErrorText, "query") {
				shadowSummary.AddQueryFailure(0)
			}
			persistExtensionShadowValidation(ctx, runtime, shadowSummary, extensionKey)
			if mode == extensions.ExecutionModeShadow || mode == extensions.ExecutionModeActive {
				// Both non-legacy modes fail closed: a failed comparison must not
				// produce an active State/Notification side effect.
				report = extensions.EvaluationReport{}
				err = shadowErr
			} else {
				// Legacy mode keeps the existing safety behavior: shadow failures
				// never disable the current live provider path.
				report, err = engine.EvaluateAndNotify(ctx, evaluationRequest)
			}
		} else {
			diagnosticSupplements = append(diagnosticSupplements, shadowResult.Supplements...)
			notificationComparisonPhase = extensions.ShadowComparisonPhasePreSend
			shadowDetails["status"] = "ok"
			shadowDetails["stats"] = shadowResult.Stats
			shadowPhaseErrorCount := 0
			if persistErr := extensions.PersistShadowResult(ctx, runtime.State, shadowResult); persistErr != nil {
				shadowPhaseErrorCount++
				shadowDetails["persist_error"] = persistErr.Error()
				if runtime.Logger != nil {
					runtime.Logger.Event(ctx, "EXTENSION_SHADOW_PERSIST_FAILED", persistErr.Error(), models.JSONB{"extension_key": extensionKey})
				}
			} else {
				shadowDetails["persisted"] = true
			}
			if len(shadowResult.Supplements) > 0 {
				supplementDetails := make([]models.JSONB, 0, len(shadowResult.Supplements))
				for _, supplement := range shadowResult.Supplements {
					detail := models.JSONB{
						"key":              supplement.Key,
						"comparison_phase": supplement.ComparisonPhase,
						"compared_at":      supplement.ComparedAt,
						"records":          len(supplement.Records),
						"stats":            supplement.Stats,
					}
					if persistErr := extensions.PersistShadowSupplementResult(ctx, runtime.State, extensionKey, supplement); persistErr != nil {
						// Node-risk supplements are diagnostic-only. Keep legacy/active
						// OOM delivery behavior unchanged when their isolated state
						// namespace cannot be written; surface the failure in run details.
						detail["persist_error"] = persistErr.Error()
						if runtime.Logger != nil {
							runtime.Logger.Event(ctx, "EXTENSION_SHADOW_SUPPLEMENT_PERSIST_FAILED", persistErr.Error(), models.JSONB{
								"extension_key": extensionKey, "supplement_key": supplement.Key,
							})
						}
					} else {
						detail["persisted"] = true
					}
					supplementDetails = append(supplementDetails, detail)
				}
				shadowDetails["supplements"] = supplementDetails
			}
			if mismatches := extensionShadowStatCount(shadowResult.Stats, "mismatches"); mismatches > 0 {
				shadowDetails["mismatch_objects"] = shadowMismatchObjectDiagnostics(shadowResult.Objects)
				if runtime.Logger != nil {
					runtime.Logger.Event(ctx, "EXTENSION_SHADOW_MISMATCH", "extension shadow comparison mismatch", models.JSONB{
						"extension_key": extensionKey, "rule_key": shadowResult.RuleKey, "mismatches": mismatches,
						"categories": shadowResult.Stats["mismatch_categories"],
						"objects":    shadowMismatchObjectDiagnostics(shadowResult.Objects),
					})
				}
			}

			stateDetails := models.JSONB{}
			var stateShadowResult *extensions.StateShadowEvaluationResult
			var notificationShadowResult *extensions.NotificationShadowResult
			var stateShadowErr, notificationShadowErr error
			stateShadowValue, stateShadowErr := extensions.NewStateShadowEngine().Evaluate(ctx, prepared, shadowResult)
			if stateShadowErr != nil {
				shadowPhaseErrorCount++
				stateDetails["status"] = "failed"
				stateDetails["error"] = stateShadowErr.Error()
				if runtime.Logger != nil {
					runtime.Logger.Event(ctx, "EXTENSION_STATE_SHADOW_FAILED", stateShadowErr.Error(), models.JSONB{"extension_key": extensionKey, "rule_key": shadowResult.RuleKey})
				}
			} else {
				stateShadowResultCopy := stateShadowValue
				stateShadowResult = &stateShadowResultCopy
				stateDetails["status"] = "ok"
				stateDetails["stats"] = stateShadowResult.Stats
				if persistErr := extensions.PersistStateShadowResult(ctx, runtime.State, *stateShadowResult); persistErr != nil {
					shadowPhaseErrorCount++
					stateDetails["persist_error"] = persistErr.Error()
					if runtime.Logger != nil {
						runtime.Logger.Event(ctx, "EXTENSION_STATE_SHADOW_PERSIST_FAILED", persistErr.Error(), models.JSONB{"extension_key": extensionKey, "rule_key": shadowResult.RuleKey})
					}
				} else {
					stateDetails["persisted"] = true
				}
				if mismatches := extensionShadowStatCount(stateShadowResult.Stats, "mismatches"); mismatches > 0 && runtime.Logger != nil {
					stateDetails["mismatch_objects"] = stateShadowMismatchDiagnostics(stateShadowResult.Objects)
					runtime.Logger.Event(ctx, "EXTENSION_STATE_SHADOW_MISMATCH", "extension state shadow comparison mismatch", models.JSONB{
						"extension_key": extensionKey, "rule_key": shadowResult.RuleKey, "mismatches": mismatches,
						"categories": stateShadowResult.Stats["mismatch_categories"],
						"objects":    stateShadowMismatchDiagnostics(stateShadowResult.Objects),
					})
				}

				notificationDetails := models.JSONB{}
				notificationShadowValue, notificationErr := extensions.NewNotificationShadowEngine(registry).Evaluate(ctx, prepared, shadowResult, *stateShadowResult)
				notificationShadowErr = notificationErr
				if notificationShadowErr != nil {
					shadowPhaseErrorCount++
					notificationDetails["status"] = "failed"
					notificationDetails["error"] = notificationShadowErr.Error()
					if runtime.Logger != nil {
						runtime.Logger.Event(ctx, "EXTENSION_NOTIFICATION_SHADOW_FAILED", notificationShadowErr.Error(), models.JSONB{"extension_key": extensionKey, "rule_key": shadowResult.RuleKey})
					}
				} else {
					notificationShadowResult = &notificationShadowValue
					notificationDetails["status"] = "ok"
					notificationDetails["stats"] = notificationShadowResult.Stats
					if persistErr := extensions.PersistNotificationShadowResult(ctx, runtime.State, *notificationShadowResult); persistErr != nil {
						shadowPhaseErrorCount++
						notificationDetails["persist_error"] = persistErr.Error()
						if runtime.Logger != nil {
							runtime.Logger.Event(ctx, "EXTENSION_NOTIFICATION_SHADOW_PERSIST_FAILED", persistErr.Error(), models.JSONB{"extension_key": extensionKey, "rule_key": shadowResult.RuleKey})
						}
					} else {
						notificationDetails["persisted"] = true
					}
					if mismatches := extensionShadowStatCount(notificationShadowResult.Stats, "mismatches"); mismatches > 0 && runtime.Logger != nil {
						notificationDetails["mismatch_groups"] = notificationShadowMismatchDiagnostics(notificationShadowResult.Groups)
						runtime.Logger.Event(ctx, "EXTENSION_NOTIFICATION_SHADOW_MISMATCH", "extension notification shadow comparison mismatch", models.JSONB{
							"extension_key": extensionKey, "rule_key": shadowResult.RuleKey, "mismatches": mismatches,
							"categories": notificationShadowResult.Stats["mismatch_categories"],
							"groups":     notificationShadowMismatchDiagnostics(notificationShadowResult.Groups),
						})
					}
				}
				stateDetails["notification"] = notificationDetails
			}
			shadowDetails["state"] = stateDetails
			if summary, summaryErr := extensions.BuildShadowValidationSummary(shadowResult, stateShadowResult, notificationShadowResult); summaryErr != nil {
				if runtime.Logger != nil {
					runtime.Logger.Event(ctx, "EXTENSION_SHADOW_SUMMARY_FAILED", summaryErr.Error(), models.JSONB{"extension_key": extensionKey, "rule_key": shadowResult.RuleKey})
				}
			} else {
				for index := 0; index < shadowPhaseErrorCount; index++ {
					summary.AddError(0, extensions.ShadowErrorShadow)
				}
				persistExtensionShadowValidation(ctx, runtime, summary, extensionKey)
			}
			switch mode {
			case extensions.ExecutionModeShadow:
				// Shadow mode may persist only its separate diagnostic namespaces.
				// It never claims extension_states and never calls the sender.
				report = shadowOnlyEvaluationReport(shadowResult)
			case extensions.ExecutionModeActive:
				if shadowPhaseErrorCount > 0 {
					err = fmt.Errorf("active extension %s shadow phase had %d error(s); live side effects were blocked", extensionKey, shadowPhaseErrorCount)
					break
				}
				if safetyErr := validateActiveShadowGate(shadowResult, stateShadowResult, notificationShadowResult); safetyErr != nil {
					err = safetyErr
					break
				}
				activeResult, activeErr := buildActiveEvaluationResult(shadowResult, stateShadowResult)
				if activeErr != nil {
					err = activeErr
					break
				}
				// Rule/state shadow decisions drive this result. The legacy Finding
				// is retained only as the already-compared compatibility envelope,
				// including the production fingerprint and notification evidence.
				report, err = engine.NotifyResult(ctx, prepared, activeResult)
			case extensions.ExecutionModeLegacy:
				// Legacy mode remains the default and keeps the current provider
				// result as the sole live State/Notification input. In development
				// dry-run, the already-built legacy notification shadow plan is the
				// side-effect-free notification decision; it never claims active
				// state or invokes a sender.
				if dryRun {
					if notificationShadowResult != nil {
						report = dryRunNotificationReport(prepared, shadowResult.LegacyResult, *notificationShadowResult)
					} else {
						// Dry-run is fail-closed even if the diagnostic plan could not
						// be built. Never fall back to the live sender from a dry-run
						// task.
						report = extensions.EvaluationReport{Findings: len(shadowResult.LegacyResult.Findings), Quality: shadowResult.LegacyResult.Quality, DryRun: true}
						if notificationShadowErr != nil {
							err = notificationShadowErr
						}
					}
				} else {
					report, err = engine.NotifyResult(ctx, prepared, shadowResult.LegacyResult)
				}
			}
		}
	} else {
		report, err = engine.EvaluateAndNotify(ctx, evaluationRequest)
	}
	persistExtensionNotificationOutcomes(ctx, runtime, report.NotificationOutcomes, extensionKey, notificationComparisonPhase)
	if len(diagnosticSupplements) > 0 {
		if diagnosticErr := persistExtensionShadowSupplementObservations(ctx, extensionKey, diagnosticSupplements, now, err); diagnosticErr != nil {
			shadowDetails["diagnostic_persist_error"] = diagnosticErr.Error()
			if runtime.Logger != nil {
				runtime.Logger.Event(ctx, "EXTENSION_SHADOW_DIAGNOSTIC_PERSIST_FAILED", diagnosticErr.Error(), models.JSONB{"extension_key": extensionKey})
			}
		}
	}
	if err != nil {
		return taskRunResult{}, err
	}
	if retention := extensionStateRetention(config); retention > 0 {
		if cleaner, ok := runtime.State.(extensions.StateRetentionStore); ok {
			// Shadow mode must not clean the active namespace as an incidental
			// side effect. Its diagnostics use separate extension-key suffixes.
			if mode != extensions.ExecutionModeShadow {
				if err := cleaner.Cleanup(ctx, extensionKey, now.Add(-retention), extensionStateCleanupBatch(config)); err != nil {
					return taskRunResult{}, fmt.Errorf("cleanup extension state: %w", err)
				}
			}
			if shadowRequired {
				for _, shadowKey := range []string{
					extensions.ShadowExtensionKey(extensionKey),
					extensions.StateShadowExtensionKey(extensionKey),
					extensions.NotificationShadowExtensionKey(extensionKey),
				} {
					if err := cleaner.Cleanup(ctx, shadowKey, now.Add(-retention), extensionStateCleanupBatch(config)); err != nil {
						return taskRunResult{}, fmt.Errorf("cleanup shadow extension state %s: %w", shadowKey, err)
					}
				}
			}
		}
		if shadowRequired {
			if summaryCleaner, ok := runtime.ShadowValidation.(extensions.ShadowValidationRetentionStore); ok {
				if err := summaryCleaner.CleanupShadowValidation(ctx, extensionKey, now.Add(-retention), extensionStateCleanupBatch(config)); err != nil {
					return taskRunResult{}, fmt.Errorf("cleanup shadow validation summary: %w", err)
				}
			}
		}
		if outcomeCleaner, ok := runtime.NotificationOutcomes.(extensions.NotificationOutcomeRetentionStore); ok {
			if err := outcomeCleaner.CleanupNotificationOutcomes(ctx, extensionKey, now.Add(-retention), extensionStateCleanupBatch(config)); err != nil {
				return taskRunResult{}, fmt.Errorf("cleanup notification outcomes: %w", err)
			}
		}
	}
	details := models.JSONB{"extension_key": extensionKey, "findings": report.Findings, "eligible": report.Eligible, "sent": report.Sent, "failed": report.Failed, "cooldown_skipped": report.CooldownSkipped, "retry_skipped": report.RetrySkipped, "notification_outcomes": len(report.NotificationOutcomes)}
	details["would_send"] = report.WouldSend
	details["notification_dry_run"] = report.DryRun
	if shadowRequired {
		details["shadow"] = shadowDetails
	}
	details["execution_mode"] = mode.String()
	return taskRunResult{
		Message: fmt.Sprintf("extension=%s findings=%d eligible=%d sent=%d failed=%d cooldown=%d retry=%d", extensionKey, report.Findings, report.Eligible, report.Sent, report.Failed, report.CooldownSkipped, report.RetrySkipped),
		Details: details,
	}, nil
}

func deferredJobHealthShadowResult(extensionKey, reason string, boundary jobHealthLegacyEvaluationBoundary) taskRunResult {
	details := models.JSONB{
		"extension_key": extensionKey,
		"deferred":      true,
		"reason":        reason,
		"snapshot_cutoff": func() any {
			if boundary.LastFinishedAt.IsZero() {
				return nil
			}
			return boundary.LastFinishedAt.UTC()
		}(),
	}
	return taskRunResult{
		Status:  "skipped",
		Message: fmt.Sprintf("extension=%s shadow comparison deferred: %s", extensionKey, reason),
		Details: details,
	}
}

// shadowMismatchObjectDiagnostics keeps the durable task details useful when
// a comparison drifts. The full shadow result remains in the diagnostic state
// namespace; this compact projection is intentionally limited to mismatches
// so a normal run does not write hundreds of object records into the task
// status row.
func shadowMismatchObjectDiagnostics(objects []extensions.ShadowObjectComparison) []models.JSONB {
	result := make([]models.JSONB, 0)
	for _, object := range objects {
		if !object.Mismatch {
			continue
		}
		result = append(result, models.JSONB{
			"rule_key":               object.RuleKey,
			"object_type":            object.ObjectType,
			"object_identity":        object.ObjectIdentity,
			"legacy_object_identity": object.LegacyObjectIdentity,
			"legacy_result":          object.LegacyResult,
			"rule_result":            object.RuleResult,
			"legacy_state":           object.LegacyState,
			"legacy_observed_at":     object.LegacyObservedAt,
			"rule_source_timestamp":  object.RuleSourceTimestamp,
			"rule_observed_at":       object.RuleObservedAt,
			"data_quality":           object.DataQuality,
			"legacy_quality":         object.LegacyQuality,
			"evaluation_quality":     object.EvaluationQuality,
			"mismatch_categories":    object.MismatchCategories,
			"mismatch_reasons":       object.MismatchReasons,
		})
	}
	return result
}

func stateShadowMismatchDiagnostics(objects []extensions.StateShadowObjectComparison) []models.JSONB {
	result := make([]models.JSONB, 0)
	for _, object := range objects {
		if !object.Mismatch {
			continue
		}
		result = append(result, models.JSONB{
			"rule_key":              object.RuleKey,
			"object_type":           object.ObjectType,
			"object_identity":       object.ObjectIdentity,
			"previous_state":        object.PreviousState,
			"shadow_previous_state": object.ShadowPreviousState,
			"legacy_next_state":     object.LegacyNextState,
			"shadow_next_state":     object.ShadowNextState,
			"legacy_should_notify":  object.LegacyShouldNotify,
			"shadow_should_notify":  object.ShadowShouldNotify,
			"legacy_cooldown_until": object.LegacyCooldownUntil,
			"shadow_cooldown_until": object.ShadowCooldownUntil,
			"legacy_dedup_key":      object.LegacyDedupKey,
			"shadow_dedup_key":      object.ShadowDedupKey,
			"transition_reason":     object.TransitionReason,
			"mismatch_categories":   object.MismatchCategories,
			"mismatch_reasons":      object.MismatchReasons,
		})
	}
	return result
}

func notificationShadowMismatchDiagnostics(groups []extensions.NotificationPlanComparison) []models.JSONB {
	result := make([]models.JSONB, 0)
	for _, group := range groups {
		if !group.Mismatch {
			continue
		}
		result = append(result, models.JSONB{
			"group_key":           group.GroupKey,
			"legacy":              group.Legacy,
			"shadow":              group.Shadow,
			"mismatch_categories": group.MismatchCategories,
			"mismatch_reasons":    group.MismatchReasons,
		})
	}
	return result
}

func shadowOnlyEvaluationReport(result extensions.ShadowEvaluationResult) extensions.EvaluationReport {
	return extensions.EvaluationReport{
		Findings: len(result.RuleResult.Matches),
		Quality:  result.ObservationQuality,
	}
}

func dryRunNotificationReport(request extensions.EvaluationRequest, result extensions.EvaluationResult, shadow extensions.NotificationShadowResult) extensions.EvaluationReport {
	report := extensions.EvaluationReport{
		Findings: len(result.Findings),
		Quality:  result.Quality,
		DryRun:   true,
	}
	for _, group := range shadow.Groups {
		if len(group.Legacy.IncludedObjects) == 0 {
			continue
		}
		report.WouldSend++
		report.Eligible += len(group.Legacy.IncludedObjects)
		report.NotificationOutcomes = append(report.NotificationOutcomes, extensions.NotificationOutcome{
			ExtensionKey:      request.ExtensionKey,
			RuleKey:           shadow.RuleKey,
			ComparisonPhase:   extensions.ShadowComparisonPhasePreSend,
			ComparedAt:        request.Snapshot.EvaluatedAt.UTC(),
			OutcomeAt:         time.Now().UTC(),
			ClusterID:         group.Legacy.ClusterID,
			GroupKey:          group.GroupKey,
			IdempotencyKey:    fmt.Sprintf("dry-run:%s:%s", request.ExtensionKey, group.GroupKey),
			FindingKeys:       append([]string(nil), group.Legacy.DedupIdentities...),
			PreparationStatus: "success",
			SenderCalled:      false,
			DeliveryStatus:    "dry_run",
		})
	}
	return report
}

// validateActiveShadowGate is deliberately fail-closed. Active mode is a
// migration bridge, not a second best-effort delivery path: the common rule,
// pre-send state decision, and notification plan must all agree before the
// existing active State/Notification Runtime is allowed to claim anything.
func validateActiveShadowGate(condition extensions.ShadowEvaluationResult, state *extensions.StateShadowEvaluationResult, notification *extensions.NotificationShadowResult) error {
	if condition.ComparisonPhase != extensions.ShadowComparisonPhasePreSend {
		return fmt.Errorf("active extension requires condition shadow phase %q, got %q", extensions.ShadowComparisonPhasePreSend, condition.ComparisonPhase)
	}
	if mismatches := extensionShadowStatCount(condition.Stats, "mismatches"); mismatches > 0 {
		return fmt.Errorf("active extension blocked by %d condition shadow mismatch(es)", mismatches)
	}
	if state == nil {
		return fmt.Errorf("active extension blocked because state shadow result is unavailable")
	}
	if state.ComparisonPhase != extensions.ShadowComparisonPhasePreSend {
		return fmt.Errorf("active extension requires state shadow phase %q, got %q", extensions.ShadowComparisonPhasePreSend, state.ComparisonPhase)
	}
	if mismatches := extensionShadowStatCount(state.Stats, "mismatches"); mismatches > 0 {
		return fmt.Errorf("active extension blocked by %d pre-send state shadow mismatch(es)", mismatches)
	}
	if notification == nil {
		return fmt.Errorf("active extension blocked because notification shadow result is unavailable")
	}
	if notification.ComparisonPhase != extensions.ShadowComparisonPhasePreSend {
		return fmt.Errorf("active extension requires notification shadow phase %q, got %q", extensions.ShadowComparisonPhasePreSend, notification.ComparisonPhase)
	}
	if mismatches := extensionShadowStatCount(notification.Stats, "mismatches"); mismatches > 0 {
		return fmt.Errorf("active extension blocked by %d notification plan shadow mismatch(es)", mismatches)
	}
	for _, cluster := range condition.ClusterStats {
		if cluster.HasFatalQuality() || cluster.ShadowErrorCount > 0 || cluster.LegacyErrorCount > 0 {
			return fmt.Errorf("active extension blocked by condition data/error counts for cluster %d", cluster.ClusterID)
		}
	}
	for _, quality := range condition.ObservationQuality {
		if strings.TrimSpace(quality.Status) != "" && !strings.EqualFold(strings.TrimSpace(quality.Status), extensions.DataQualityOK) {
			if extensions.IsObjectScopedQuality(quality.Scope) {
				continue
			}
			return fmt.Errorf("active extension blocked by observation quality %q", quality.Status)
		}
	}
	return nil
}

// buildActiveEvaluationResult turns a pre-send shadow comparison into the
// one result consumed by the existing Engine. The decision fields come from
// Rule/State shadow. LegacyFinding is only the compatibility envelope for the
// already-equivalent formatter evidence and production dedup fingerprint; it
// never determines whether the object is firing or eligible.
func buildActiveEvaluationResult(condition extensions.ShadowEvaluationResult, state *extensions.StateShadowEvaluationResult) (extensions.EvaluationResult, error) {
	if state == nil {
		return extensions.EvaluationResult{}, fmt.Errorf("active evaluation requires state shadow result")
	}
	stateByObject := make(map[string]extensions.StateShadowObjectComparison, len(state.Objects))
	for _, item := range state.Objects {
		stateByObject[item.ObjectIdentity.Key] = item
	}
	findings := make([]extensions.Finding, 0, len(condition.Objects))
	for _, object := range condition.Objects {
		stateObject, ok := stateByObject[object.ObjectIdentity.Key]
		if !ok {
			return extensions.EvaluationResult{}, fmt.Errorf("active evaluation state shadow object is missing for %s", object.ObjectIdentity.Key)
		}
		if object.LegacyFinding == nil {
			// A rule-only object cannot safely enter the production Runtime
			// until its formatter-compatible evidence has been compared.
			if object.RuleResult {
				return extensions.EvaluationResult{}, fmt.Errorf("active evaluation has no compatibility finding for rule object %s", object.ObjectIdentity.Key)
			}
			continue
		}
		// ObjectIdentity.Key is the public, descriptor-derived identity used by
		// the Rule/Shadow joins. The production StateKey may intentionally use
		// the legacy provider's canonical object key (for example JobID rather
		// than the descriptor hash). Preserve that exact StateKey boundary and
		// do not conflate the two identity layers.
		if object.LegacyStateKey.ObjectKey != "" && object.LegacyStateKey.ObjectKey != object.LegacyFinding.Identity.ObjectKey {
			return extensions.EvaluationResult{}, fmt.Errorf("active evaluation legacy state identity differs for %s", object.ObjectIdentity.Key)
		}
		if stateObject.LegacyStateKey.ObjectKey != "" && stateObject.LegacyStateKey.ObjectKey != object.LegacyFinding.Identity.ObjectKey {
			return extensions.EvaluationResult{}, fmt.Errorf("active evaluation state shadow identity differs for %s", object.ObjectIdentity.Key)
		}

		// GPFS emits a non-notifying below-threshold finding so the common
		// Runtime can observe rearm. OOM emits only current risk objects, so
		// absent/non-matching OOM objects are not synthesized here; such an OOM
		// object has no LegacyFinding in condition.Objects.
		finding := *object.LegacyFinding
		notify := stateObject.ShadowShouldNotify
		finding.Notify = &notify
		if strings.TrimSpace(stateObject.ShadowNextState) != "" {
			finding.State = stateObject.ShadowNextState
		}
		if object.RuleResult {
			for _, match := range condition.RuleResult.Matches {
				if match.ObjectIdentity.Key == object.ObjectIdentity.Key && !match.ObservedAt.IsZero() {
					finding.ObservedAt = match.ObservedAt
					break
				}
			}
		}
		findings = append(findings, finding)
	}
	return extensions.EvaluationResult{
		Findings: findings,
		Quality:  condition.ObservationQuality,
		Stats:    condition.RuleResult.Stats,
	}, nil
}

func persistExtensionShadowValidation(ctx context.Context, runtime extensions.Runtime, summary extensions.ShadowValidationSummary, extensionKey string) {
	if runtime.ShadowValidation == nil {
		if runtime.Logger != nil {
			runtime.Logger.Event(ctx, "EXTENSION_SHADOW_SUMMARY_UNAVAILABLE", "shadow validation store is unavailable", models.JSONB{"extension_key": extensionKey})
		}
		return
	}
	if err := runtime.ShadowValidation.RecordShadowValidation(ctx, summary); err != nil && runtime.Logger != nil {
		runtime.Logger.Event(ctx, "EXTENSION_SHADOW_SUMMARY_PERSIST_FAILED", err.Error(), models.JSONB{"extension_key": extensionKey, "rule_key": summary.RuleKey})
	}
}

func persistExtensionNotificationOutcomes(ctx context.Context, runtime extensions.Runtime, outcomes []extensions.NotificationOutcome, extensionKey, comparisonPhase string) {
	if len(outcomes) == 0 || runtime.NotificationOutcomes == nil {
		return
	}
	for index := range outcomes {
		if strings.TrimSpace(outcomes[index].ExtensionKey) == "" {
			outcomes[index].ExtensionKey = extensionKey
		}
		if strings.TrimSpace(outcomes[index].ComparisonPhase) == "" {
			outcomes[index].ComparisonPhase = comparisonPhase
		}
	}
	if err := runtime.NotificationOutcomes.RecordNotificationOutcomes(ctx, outcomes); err != nil && runtime.Logger != nil {
		runtime.Logger.Event(ctx, "EXTENSION_NOTIFICATION_OUTCOME_PERSIST_FAILED", err.Error(), models.JSONB{
			"extension_key": extensionKey, "outcomes": len(outcomes),
		})
	}
}

func extensionShadowStatCount(stats models.JSONB, key string) int {
	if stats == nil {
		return 0
	}
	switch value := stats[key].(type) {
	case int:
		return value
	case int8:
		return int(value)
	case int16:
		return int(value)
	case int32:
		return int(value)
	case int64:
		return int(value)
	case float64:
		return int(value)
	case float32:
		return int(value)
	default:
		return 0
	}
}

func extensionStateRetention(config models.JSONB) time.Duration {
	policy := taskSection(config, "policy")
	if seconds := taskSectionInt(policy, "cleanup_retention_seconds", 0); seconds > 0 {
		return time.Duration(seconds) * time.Second
	}
	sink := taskSection(config, "sink")
	if strings.EqualFold(taskSectionString(sink, "target", ""), "extension_states") {
		if seconds := taskSectionInt(sink, "ttl_seconds", 0); seconds > 0 {
			return time.Duration(seconds) * time.Second
		}
	}
	return 0
}

func extensionStateCleanupBatch(config models.JSONB) int {
	policy := taskSection(config, "policy")
	if batch := taskSectionInt(policy, "cleanup_batch_size", 0); batch > 0 {
		return batch
	}
	return 5000
}
