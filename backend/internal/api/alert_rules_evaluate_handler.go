package api

import (
	"context"
	"net/http"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/jobmonitoring"
	"ops-platform/backend/internal/models"

	"github.com/gin-gonic/gin"
)

func EvaluateAlertRules(c *gin.Context) {
	result, err := EvaluateAlertRulesNow(c.Request.Context(), DefaultAlertEvaluationOptions())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, result)
}

func EvaluateAlertRulesNow(ctx context.Context, options AlertEvaluationOptions) (AlertEvaluationResult, error) {
	if err := syncAlertRuleConfigProjection(); err != nil {
		return AlertEvaluationResult{}, err
	}
	result := AlertEvaluationResult{}

	var clusters []models.Cluster
	if err := database.DB.Find(&clusters).Error; err != nil {
		return AlertEvaluationResult{}, err
	}

	now := time.Now()
	if evaluatedAt, ok := jobmonitoring.EvaluationTime(ctx); ok {
		now = evaluatedAt
	}
	resolvedDisabled, err := resolveDisabledAlertRules(now)
	if err != nil {
		return AlertEvaluationResult{}, err
	}
	result.Resolved += resolvedDisabled
	activeFingerprints := map[string]struct{}{}
	matchedFingerprints := map[string]struct{}{}
	evaluatedRuleIDs := map[uint]struct{}{}
	if options.EvaluatePromQL {
		for _, cluster := range clusters {
			if !alertClusterAllowed(cluster, options.ClusterCodes) {
				continue
			}
			clusterResult := evaluateClusterAlertRules(ctx, cluster, now, activeFingerprints, matchedFingerprints, evaluatedRuleIDs, options)
			result.Evaluated += clusterResult.Evaluated
			result.Firing += clusterResult.Firing
			result.Errors += clusterResult.Errors
		}
	}
	if options.EvaluateVariable {
		variableResult := evaluateVariableAlertRules(now, activeFingerprints, matchedFingerprints, evaluatedRuleIDs, options)
		result.Evaluated += variableResult.Evaluated
		result.Firing += variableResult.Firing
		result.Errors += variableResult.Errors
		jobWindowResult := evaluateJobIdleWindowAlertRules(now, activeFingerprints, matchedFingerprints, evaluatedRuleIDs, options)
		result.Evaluated += jobWindowResult.Evaluated
		result.Firing += jobWindowResult.Firing
		result.Errors += jobWindowResult.Errors
	}

	var activeEvents []models.AlertEvent
	if err := database.DB.Where("status IN ?", []string{"firing", "acknowledged"}).Find(&activeEvents).Error; err == nil {
		for _, event := range activeEvents {
			if _, evaluated := evaluatedRuleIDs[event.AlertRuleID]; !evaluated {
				continue
			}
			if _, ok := activeFingerprints[event.Fingerprint]; ok {
				continue
			}
			statusBefore := event.Status
			event.Status = "resolved"
			event.ResolvedAt = &now
			if err := database.DB.Save(&event).Error; err == nil {
				_ = appendAlertEventHistory(event, "resolved", statusBefore, event.Status, "", now)
				result.Resolved++
			}
		}
	}
	resetInactiveAlertRuleStates(evaluatedRuleIDs, matchedFingerprints, now)

	return result, nil
}

func resolveDisabledAlertRules(now time.Time) (int, error) {
	var disabledRuleIDs []uint
	if err := database.DB.Model(&models.AlertRule{}).Where("enabled = ?", false).Pluck("id", &disabledRuleIDs).Error; err != nil {
		return 0, err
	}
	if len(disabledRuleIDs) == 0 {
		return 0, nil
	}

	var events []models.AlertEvent
	if err := database.DB.Where("alert_rule_id IN ? AND status IN ?", disabledRuleIDs, []string{"firing", "acknowledged"}).Find(&events).Error; err != nil {
		return 0, err
	}
	resolved := 0
	for _, event := range events {
		statusBefore := event.Status
		event.Status = "resolved"
		event.ResolvedAt = &now
		if err := database.DB.Save(&event).Error; err != nil {
			return resolved, err
		}
		if err := appendAlertEventHistory(event, "resolved", statusBefore, event.Status, "rule disabled", now); err != nil {
			return resolved, err
		}
		resolved++
	}
	if err := database.DB.Model(&models.AlertRuleState{}).
		Where("alert_rule_id IN ? AND condition_met = ?", disabledRuleIDs, true).
		Updates(map[string]any{
			"condition_met":     false,
			"pending_since":     nil,
			"fired_at":          nil,
			"resolved_at":       now,
			"last_evaluated_at": now,
		}).Error; err != nil {
		return resolved, err
	}
	return resolved, nil
}

func alertClusterAllowed(cluster models.Cluster, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	_, ok := allowed[cluster.Code]
	return ok
}
