package api

import (
	"strings"

	"ops-platform/backend/internal/models"
)

func sanitizeJobArchiveCurrentReasons(items []models.JobCurrent) {
	for index := range items {
		if jobArchiveReasonShouldClear(items[index].Reason, items[index].State, items[index].Values) {
			items[index].Reason = ""
			clearJobArchiveReasonValues(items[index].Values)
		}
	}
}

func sanitizeJobArchiveHistoryReasons(items []models.JobHistory) {
	for index := range items {
		if jobArchiveReasonShouldClear(items[index].Reason, items[index].FinalState, items[index].Values) {
			items[index].Reason = ""
			clearJobArchiveReasonValues(items[index].Values)
		}
	}
}

func sanitizeJobArchiveEventReasons(items []models.JobEvent) {
	for index := range items {
		if jobArchiveReasonShouldClear(items[index].Reason, items[index].ToState, items[index].Values) {
			items[index].Reason = ""
			clearJobArchiveReasonValues(items[index].Values)
		}
	}
}

func jobArchiveReasonShouldClear(reason string, state string, values models.JSONB) bool {
	reasonNodes := expandSlurmNodeList(reason)
	if len(reasonNodes) == 0 {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(state), "running") {
		return true
	}
	if jobReasonLooksLikeNodeList(reason) {
		return true
	}
	return jobArchiveReasonNodesMatchValues(reasonNodes, values)
}

func jobArchiveReasonIsNodeList(reason string, values models.JSONB) bool {
	reasonNodes := expandSlurmNodeList(reason)
	if len(reasonNodes) == 0 {
		return false
	}
	return jobArchiveReasonNodesMatchValues(reasonNodes, values)
}

func jobArchiveReasonNodesMatchValues(reasonNodes []string, values models.JSONB) bool {
	nodeValues := jobArchiveNodeValues(values)
	if len(nodeValues) == 0 {
		return false
	}
	relation := defaultJobMonitoringNodeRelationConfig()
	nodeIndex := map[string]struct{}{}
	for _, node := range nodeValues {
		for _, candidate := range normalizeJobNodeCandidates(node, relation.Normalizers) {
			if candidate != "" {
				nodeIndex[candidate] = struct{}{}
			}
		}
	}
	if len(nodeIndex) == 0 {
		return false
	}
	for _, node := range reasonNodes {
		matched := false
		for _, candidate := range normalizeJobNodeCandidates(node, relation.Normalizers) {
			if _, ok := nodeIndex[candidate]; ok {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

func clearJobArchiveReasonValues(values models.JSONB) {
	if values == nil {
		return
	}
	for _, key := range []string{"reason", "job.reason"} {
		delete(values, key)
	}
}

func jobArchiveNodeValues(values models.JSONB) []string {
	for _, key := range []string{"nodes", "job.nodes"} {
		if nodes := splitNodeNamesFromAny(values[key]); len(nodes) > 0 {
			return nodes
		}
	}
	return nil
}
