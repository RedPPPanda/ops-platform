package api

import (
	"fmt"
	"time"

	"ops-platform/backend/internal/database"
	"ops-platform/backend/internal/models"

	"gorm.io/gorm"
)

func updateAlertRuleState(rule models.AlertRule, sample models.PlatformVariableSample, fingerprint string, matched bool, now time.Time) (models.AlertRuleState, bool, error) {
	var state models.AlertRuleState
	err := database.DB.Where("fingerprint = ?", fingerprint).First(&state).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return state, false, err
	}
	if err == gorm.ErrRecordNotFound && !matched {
		return state, false, nil
	}
	if err == gorm.ErrRecordNotFound {
		state = models.AlertRuleState{
			AlertRuleID: rule.ID,
			VariableID:  rule.VariableID,
			Fingerprint: fingerprint,
			ClusterID:   sample.ClusterID,
			NodeID:      sample.NodeID,
			SubjectType: sample.SubjectType,
			SubjectKey:  sample.SubjectKey,
			Labels:      ensureJSONB(sample.Labels),
		}
	}
	state.LastEvaluatedAt = &now
	state.ClusterID = sample.ClusterID
	state.NodeID = sample.NodeID
	state.SubjectType = sample.SubjectType
	state.SubjectKey = sample.SubjectKey
	state.Labels = ensureJSONB(sample.Labels)
	if matched {
		if !state.ConditionMet || state.PendingSince == nil {
			pendingSince := now
			state.PendingSince = &pendingSince
		}
		if state.FirstMatchedAt == nil {
			firstMatchedAt := now
			state.FirstMatchedAt = &firstMatchedAt
		}
		state.ConditionMet = true
		state.LastMatchedAt = &now
		state.ResolvedAt = nil
	} else {
		state.ConditionMet = false
		state.PendingSince = nil
		state.FiredAt = nil
		state.ResolvedAt = &now
	}
	if state.ID == 0 {
		if err := database.DB.Create(&state).Error; err != nil {
			return state, false, err
		}
	} else if err := database.DB.Save(&state).Error; err != nil {
		return state, false, err
	}
	if !matched || state.PendingSince == nil {
		return state, false, nil
	}
	return state, rule.ForSeconds <= 0 || now.Sub(*state.PendingSince) >= time.Duration(rule.ForSeconds)*time.Second, nil
}

func updateMetricAlertRuleState(rule models.AlertRule, clusterID uint, nodeID *uint, hostname string, labels map[string]string, fingerprint string, now time.Time) (models.AlertRuleState, bool, error) {
	var state models.AlertRuleState
	err := database.DB.Where("fingerprint = ?", fingerprint).First(&state).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return state, false, err
	}
	if err == gorm.ErrRecordNotFound {
		state = models.AlertRuleState{
			AlertRuleID: rule.ID,
			Fingerprint: fingerprint,
		}
	}
	subjectType := "cluster"
	subjectKey := fmt.Sprint(clusterID)
	if hostname != "" {
		subjectType = "node"
		subjectKey = hostname
	}
	clusterIDCopy := clusterID
	state.ClusterID = &clusterIDCopy
	state.NodeID = nodeID
	state.SubjectType = subjectType
	state.SubjectKey = subjectKey
	state.Labels = ensureJSONB(stringMapToJSONB(labels))
	state.LastEvaluatedAt = &now
	if !state.ConditionMet || state.PendingSince == nil {
		pendingSince := now
		state.PendingSince = &pendingSince
	}
	if state.FirstMatchedAt == nil {
		firstMatchedAt := now
		state.FirstMatchedAt = &firstMatchedAt
	}
	state.ConditionMet = true
	state.LastMatchedAt = &now
	state.ResolvedAt = nil
	if state.ID == 0 {
		if err := database.DB.Create(&state).Error; err != nil {
			return state, false, err
		}
	} else if err := database.DB.Save(&state).Error; err != nil {
		return state, false, err
	}
	if state.PendingSince == nil {
		return state, false, nil
	}
	return state, rule.ForSeconds <= 0 || now.Sub(*state.PendingSince) >= time.Duration(rule.ForSeconds)*time.Second, nil
}

func updateGenericAlertRuleState(rule models.AlertRule, clusterID *uint, nodeID *uint, subjectType string, subjectKey string, labels models.JSONB, fingerprint string, matched bool, now time.Time) (models.AlertRuleState, bool, error) {
	var state models.AlertRuleState
	err := database.DB.Where("fingerprint = ?", fingerprint).First(&state).Error
	if err != nil && err != gorm.ErrRecordNotFound {
		return state, false, err
	}
	if err == gorm.ErrRecordNotFound && !matched {
		return state, false, nil
	}
	if err == gorm.ErrRecordNotFound {
		state = models.AlertRuleState{
			AlertRuleID: rule.ID,
			Fingerprint: fingerprint,
		}
	}
	state.ClusterID = clusterID
	state.NodeID = nodeID
	state.SubjectType = subjectType
	state.SubjectKey = subjectKey
	state.Labels = ensureJSONB(labels)
	state.LastEvaluatedAt = &now
	if matched {
		if !state.ConditionMet || state.PendingSince == nil {
			pendingSince := now
			state.PendingSince = &pendingSince
		}
		if state.FirstMatchedAt == nil {
			firstMatchedAt := now
			state.FirstMatchedAt = &firstMatchedAt
		}
		state.ConditionMet = true
		state.LastMatchedAt = &now
		state.ResolvedAt = nil
	} else {
		state.ConditionMet = false
		state.PendingSince = nil
		state.FiredAt = nil
		state.ResolvedAt = &now
	}
	if state.ID == 0 {
		if err := database.DB.Create(&state).Error; err != nil {
			return state, false, err
		}
	} else if err := database.DB.Save(&state).Error; err != nil {
		return state, false, err
	}
	if !matched || state.PendingSince == nil {
		return state, false, nil
	}
	return state, rule.ForSeconds <= 0 || now.Sub(*state.PendingSince) >= time.Duration(rule.ForSeconds)*time.Second, nil
}

func resetInactiveAlertRuleStates(evaluatedRuleIDs map[uint]struct{}, matchedFingerprints map[string]struct{}, now time.Time) {
	if len(evaluatedRuleIDs) == 0 {
		return
	}
	var states []models.AlertRuleState
	if err := database.DB.Where("condition_met = ? AND alert_rule_id IN ?", true, alertRuleIDKeys(evaluatedRuleIDs)).Find(&states).Error; err != nil {
		return
	}
	for _, state := range states {
		if _, ok := matchedFingerprints[state.Fingerprint]; ok {
			continue
		}
		state.ConditionMet = false
		state.PendingSince = nil
		state.FiredAt = nil
		state.ResolvedAt = &now
		state.LastEvaluatedAt = &now
		_ = database.DB.Save(&state).Error
	}
}

func alertRuleIDKeys(values map[uint]struct{}) []uint {
	result := make([]uint, 0, len(values))
	for id := range values {
		result = append(result, id)
	}
	return result
}

func stringMapToJSONB(values map[string]string) models.JSONB {
	result := models.JSONB{}
	for key, value := range values {
		result[key] = value
	}
	return result
}
